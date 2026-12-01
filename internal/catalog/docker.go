package catalog

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type dockerRef struct {
	repo, tag, title, note string
}

// Curated official base images. All of them are verified to be tiny,
// GUI-free and (except where noted) single-layer.
var dockerList = []dockerRef{
	{"library/debian", "trixie-slim", "Debian 13 trixie (slim)", "apt; ~30 MB"},
	{"library/debian", "bookworm-slim", "Debian 12 bookworm (slim)", "apt; ~28 MB"},
	{"library/ubuntu", "26.04", "Ubuntu 26.04 LTS (minimized)", "apt; ~42 MB; run `unminimize` for man pages"},
	{"library/ubuntu", "24.04", "Ubuntu 24.04 LTS (minimized)", "apt; ~30 MB; run `unminimize` for man pages"},
	{"library/ubuntu", "22.04", "Ubuntu 22.04 LTS (minimized)", "apt; ~30 MB"},
	{"library/fedora", "latest", "Fedora (latest)", "dnf; ~72 MB"},
	{"library/almalinux", "10-minimal", "AlmaLinux 10 minimal", "microdnf; ~31 MB"},
	{"library/almalinux", "9-minimal", "AlmaLinux 9 minimal", "microdnf; ~36 MB"},
	{"rockylinux/rockylinux", "10-minimal", "Rocky Linux 10 minimal", "microdnf; ~54 MB"},
	{"rockylinux/rockylinux", "9-minimal", "Rocky Linux 9 minimal", "microdnf; ~62 MB"},
	{"library/oraclelinux", "9-slim", "Oracle Linux 9 slim", "microdnf; ~47 MB"},
	{"library/amazonlinux", "2023", "Amazon Linux 2023", "dnf; ~55 MB"},
	{"library/archlinux", "latest", "Arch Linux (base)", "pacman; ~134 MB"},
	{"opensuse/leap", "16.0", "openSUSE Leap 16.0", "zypper; ~42 MB"},
	{"opensuse/tumbleweed", "latest", "openSUSE Tumbleweed", "zypper; ~44 MB"},
	{"kalilinux/kali-rolling", "latest", "Kali Linux rolling (core)", "apt; ~53 MB"},
	{"library/alpine", "latest", "Alpine (latest)", "apk; ~4 MB"},
}

func dockerImages(ctx context.Context) ([]Image, error) {
	var out []Image
	for _, r := range dockerList {
		out = append(out, DockerImage(r.repo, r.tag, r.title, r.note))
	}
	return out, nil
}

// DockerImage builds an Image for any Docker Hub repo:tag (amd64).
func DockerImage(repo, tag, title, note string) Image {
	if !strings.Contains(repo, "/") {
		repo = "library/" + repo
	}
	if title == "" {
		title = repo + ":" + tag
	}
	if note == "" {
		note = "docker.io/" + strings.TrimPrefix(repo, "library/") + ":" + tag
	} else {
		note = "docker.io/" + strings.TrimPrefix(repo, "library/") + ":" + tag + " - " + note
	}
	return Image{
		Title:  title,
		Note:   note,
		Source: "docker",
		Prepare: func(ctx context.Context, dir string, p Progress) (string, bool, error) {
			return pullDocker(ctx, repo, tag, dir, p)
		},
	}
}

// ParseDockerRef splits "repo:tag" (tag defaults to latest).
func ParseDockerRef(s string) (repo, tag string, err error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "docker.io/")
	if s == "" || strings.ContainsAny(s, " \\") {
		return "", "", fmt.Errorf("expected repo[:tag], e.g. debian:trixie-slim")
	}
	repo, tag = s, "latest"
	if i := strings.LastIndex(s, ":"); i > strings.LastIndex(s, "/") {
		repo, tag = s[:i], s[i+1:]
	}
	return repo, tag, nil
}

const (
	mtIndexOCI   = "application/vnd.oci.image.index.v1+json"
	mtListDocker = "application/vnd.docker.distribution.manifest.list.v2+json"
	mtManOCI     = "application/vnd.oci.image.manifest.v1+json"
	mtManDocker  = "application/vnd.docker.distribution.manifest.v2+json"
)

type descriptor struct {
	MediaType string `json:"mediaType"`
	Digest    string `json:"digest"`
	Size      int64  `json:"size"`
	Platform  *struct {
		Architecture string `json:"architecture"`
		OS           string `json:"os"`
		Variant      string `json:"variant"`
	} `json:"platform"`
}

type manifest struct {
	MediaType string       `json:"mediaType"`
	Manifests []descriptor `json:"manifests"`
	Layers    []descriptor `json:"layers"`
}

func dockerToken(ctx context.Context, repo string) (string, error) {
	resp, err := get(ctx, "https://auth.docker.io/token?service=registry.docker.io&scope=repository:"+repo+":pull", nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var t struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&t); err != nil {
		return "", err
	}
	return t.Token, nil
}

func fetchManifest(ctx context.Context, repo, ref string, hdr http.Header) (manifest, error) {
	var m manifest
	h := hdr.Clone()
	h.Set("Accept", strings.Join([]string{mtIndexOCI, mtListDocker, mtManOCI, mtManDocker}, ", "))
	resp, err := get(ctx, "https://registry-1.docker.io/v2/"+repo+"/manifests/"+ref, h)
	if err != nil {
		return m, err
	}
	defer resp.Body.Close()
	err = json.NewDecoder(resp.Body).Decode(&m)
	return m, err
}

func pullDocker(ctx context.Context, repo, tag, dir string, p Progress) (string, bool, error) {
	p.Status("Resolving docker.io/" + repo + ":" + tag)
	mctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	tok, err := dockerToken(mctx, repo)
	if err != nil {
		return "", false, fmt.Errorf("docker auth: %w", err)
	}
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer "+tok)
	m, err := fetchManifest(mctx, repo, tag, hdr)
	if err != nil {
		return "", false, err
	}
	if len(m.Manifests) > 0 {
		digest := ""
		for _, d := range m.Manifests {
			if d.Platform != nil && d.Platform.OS == "linux" && d.Platform.Architecture == "amd64" {
				digest = d.Digest
				break
			}
		}
		if digest == "" {
			return "", false, fmt.Errorf("image has no linux/amd64 variant")
		}
		if m, err = fetchManifest(mctx, repo, digest, hdr); err != nil {
			return "", false, err
		}
	}
	if len(m.Layers) == 0 {
		return "", false, fmt.Errorf("manifest has no layers")
	}

	safe := strings.NewReplacer("/", "_", ":", "_").Replace(repo + "_" + tag)
	var files []string
	for i, l := range m.Layers {
		if strings.Contains(l.MediaType, "zstd") {
			return "", false, fmt.Errorf("layer %d is zstd-compressed, which wsl --import does not support", i)
		}
		name := strings.TrimPrefix(l.Digest, "sha256:")[:16] + ".tar.gz"
		if len(m.Layers) > 1 {
			p.Status(fmt.Sprintf("Layer %d/%d", i+1, len(m.Layers)))
		}
		f, err := Download(ctx, "https://registry-1.docker.io/v2/"+repo+"/blobs/"+l.Digest, hdr, l.Digest, dir, "docker-"+safe+"-"+name, p)
		if err != nil {
			return "", false, err
		}
		files = append(files, f)
	}
	if len(files) == 1 {
		return files[0], false, nil
	}
	out := filepath.Join(dir, "docker-"+safe+"-merged.tar")
	p.Status(fmt.Sprintf("Merging %d layers", len(files)))
	if err := mergeLayers(files, out); err != nil {
		os.Remove(out)
		return "", false, fmt.Errorf("merge layers: %w", err)
	}
	return out, true, nil
}

// ------------------------------------------------------- layer merging

func normPath(p string) string {
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "/")
	return strings.TrimSuffix(p, "/")
}

type layerMask struct {
	present map[string]bool // paths that exist in upper layers (value: is dir)
	deleted map[string]bool // whited-out or replaced-by-non-dir: drop path and subtree
	opaque  map[string]bool // opaque dirs: drop all lower children
}

func newMask() *layerMask {
	return &layerMask{present: map[string]bool{}, deleted: map[string]bool{}, opaque: map[string]bool{}}
}

func (m *layerMask) clone() *layerMask {
	c := newMask()
	for k, v := range m.present {
		c.present[k] = v
	}
	for k := range m.deleted {
		c.deleted[k] = true
	}
	for k := range m.opaque {
		c.opaque[k] = true
	}
	return c
}

// hides reports whether an entry from a lower layer is hidden by upper layers.
func (m *layerMask) hides(p string) bool {
	// Same path in an upper layer wins. For dir-over-dir only the header is
	// dropped; the upper layer emits it, and lower children are kept.
	if _, ok := m.present[p]; ok {
		return true
	}
	for a := p; ; {
		if m.deleted[a] {
			return true
		}
		i := strings.LastIndex(a, "/")
		parent := ""
		if i >= 0 {
			parent = a[:i]
		}
		if m.opaque[parent] {
			return true
		}
		if i < 0 {
			return false
		}
		a = parent
	}
}

func openLayer(file string) (*tar.Reader, func(), error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, nil, err
	}
	br := bufio.NewReaderSize(f, 1<<20)
	var r io.Reader = br
	if magic, _ := br.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			f.Close()
			return nil, nil, err
		}
		r = gz
	}
	return tar.NewReader(r), func() { f.Close() }, nil
}

// mergeLayers flattens OCI layers (lowest first) into one tar, honouring
// whiteout (.wh.) and opaque (.wh..wh..opq) markers.
func mergeLayers(layers []string, out string) error {
	// Pass 1: build per-layer masks from the top down.
	masks := make([]*layerMask, len(layers))
	cur := newMask()
	for i := len(layers) - 1; i >= 0; i-- {
		masks[i] = cur.clone()
		tr, closeFn, err := openLayer(layers[i])
		if err != nil {
			return err
		}
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				closeFn()
				return err
			}
			p := normPath(h.Name)
			dir, base := "", p
			if j := strings.LastIndex(p, "/"); j >= 0 {
				dir, base = p[:j], p[j+1:]
			}
			switch {
			case base == ".wh..wh..opq":
				cur.opaque[dir] = true
			case strings.HasPrefix(base, ".wh."):
				t := strings.TrimPrefix(base, ".wh.")
				if dir != "" {
					t = dir + "/" + t
				}
				cur.deleted[t] = true
			default:
				isDir := h.Typeflag == tar.TypeDir
				if _, ok := cur.present[p]; !ok {
					cur.present[p] = isDir
				}
				if !isDir {
					cur.deleted[p] = true
				}
			}
		}
		closeFn()
	}

	// Pass 2: stream layers bottom-up, skipping hidden entries.
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	bw := bufio.NewWriterSize(f, 1<<20)
	tw := tar.NewWriter(bw)
	for i, file := range layers {
		mask := masks[i]
		tr, closeFn, err := openLayer(file)
		if err != nil {
			f.Close()
			return err
		}
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				closeFn()
				f.Close()
				return err
			}
			p := normPath(h.Name)
			base := p[strings.LastIndex(p, "/")+1:]
			if strings.HasPrefix(base, ".wh.") {
				continue
			}
			if p == "" || (i < len(layers)-1 && mask.hides(p)) {
				continue
			}
			if err := tw.WriteHeader(h); err != nil {
				closeFn()
				f.Close()
				return err
			}
			if h.Typeflag == tar.TypeReg || h.Typeflag == tar.TypeRegA {
				if _, err := io.Copy(tw, tr); err != nil {
					closeFn()
					f.Close()
					return err
				}
			}
		}
		closeFn()
	}
	if err := tw.Close(); err != nil {
		f.Close()
		return err
	}
	if err := bw.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
