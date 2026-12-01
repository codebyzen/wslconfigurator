// Package catalog knows where to get minimal root filesystems that can be
// imported into WSL, and how to download and verify them.
package catalog

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Image is something that can be turned into a local rootfs tarball.
type Image struct {
	Title   string // e.g. "Debian 13 trixie (slim)"
	Note    string // shown under the title
	Size    string // human readable size hint, may be empty
	Systemd bool   // image ships systemd
	Source  string // source id, see Sources

	// Prepare downloads the image into cacheDir and returns a path that can
	// be passed to `wsl --import`, plus whether the file is a temporary
	// derivative that can be deleted after import.
	Prepare func(ctx context.Context, cacheDir string, p Progress) (file string, temp bool, err error)
}

// Progress receives status updates while preparing an image.
type Progress interface {
	Status(msg string)
	Bytes(done, total int64)
}

// Source is a group of images.
type Source struct {
	ID    string
	Title string
	Desc  string
	List  func(ctx context.Context) ([]Image, error)
}

var httpClient = &http.Client{Timeout: 0}

const userAgent = "wslconfigurator/1.0"

func get(ctx context.Context, url string, hdr http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return resp, nil
}

func getText(ctx context.Context, url string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := get(ctx, url, nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return string(b), err
}

// Sources returns all image sources in display order.
func Sources() []Source {
	return []Source{
		{
			ID:    "docker",
			Title: "Minimal base images (Docker Hub official)",
			Desc:  "Smallest practical bases, 4-70 MB download: Debian slim, Ubuntu, Fedora, Alma/Rocky minimal, Arch, openSUSE, Kali... No systemd, no GUI - like a netinstall core.",
			List:  dockerImages,
		},
		{
			ID:    "alpine",
			Title: "Alpine Linux mini root filesystem (alpinelinux.org)",
			Desc:  "Official ~4 MB tarball, musl + busybox + apk.",
			List:  alpineImages,
		},
		{
			ID:    "ubuntu-base",
			Title: "Ubuntu Base (cdimage.ubuntu.com)",
			Desc:  "Canonical's official minimal rootfs (~30 MB) used to build containers.",
			List:  ubuntuBaseImages,
		},
		{
			ID:    "lxc",
			Title: "linuxcontainers.org images (50+ distributions)",
			Desc:  "Small system images with an init system (systemd/openrc), 30-150 MB. Good when you want systemd services.",
			List:  lxcImages,
		},
	}
}

// ---------------------------------------------------------------- Alpine

func alpineImages(ctx context.Context) ([]Image, error) {
	const base = "https://dl-cdn.alpinelinux.org/alpine/latest-stable/releases/x86_64/"
	txt, err := getText(ctx, base+"latest-releases.yaml")
	if err != nil {
		return nil, err
	}
	// The YAML is a list of maps; parse the minirootfs entry by hand.
	var file, sha, size, ver string
	inMini := false
	sc := bufio.NewScanner(strings.NewReader(txt))
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(l, "-") {
			inMini = false
		}
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(strings.TrimPrefix(k, "- ")), strings.TrimSpace(v)
		if k == "flavor" {
			inMini = v == "alpine-minirootfs"
		}
		if !inMini {
			continue
		}
		switch k {
		case "file":
			file = v
		case "sha256":
			sha = v
		case "size":
			size = v
		case "version":
			ver = v
		}
	}
	if file == "" {
		return nil, fmt.Errorf("minirootfs not found in latest-releases.yaml")
	}
	var n int64
	fmt.Sscan(size, &n)
	url := base + file
	return []Image{{
		Title:  "Alpine " + ver + " minirootfs",
		Note:   url,
		Size:   human(n),
		Source: "alpine",
		Prepare: func(ctx context.Context, dir string, p Progress) (string, bool, error) {
			f, err := Download(ctx, url, nil, sha, dir, file, p)
			return f, false, err
		},
	}}, nil
}

// ----------------------------------------------------------- Ubuntu Base

var (
	hrefDirRe = regexp.MustCompile(`href="(\d+\.\d+(?:\.\d+)?)/"`)
	ubFileRe  = regexp.MustCompile(`ubuntu-base-[0-9.]+-base-amd64\.tar\.gz`)
)

func ubuntuBaseImages(ctx context.Context) ([]Image, error) {
	const base = "https://cdimage.ubuntu.com/ubuntu-base/releases/"
	txt, err := getText(ctx, base)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var vers []string
	for _, m := range hrefDirRe.FindAllStringSubmatch(txt, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			vers = append(vers, m[1])
		}
	}
	sort.Slice(vers, func(i, j int) bool { return versionLess(vers[j], vers[i]) })
	var out []Image
	for _, v := range vers {
		v := v
		if versionLess(v, "20.04") {
			continue
		}
		lts := ""
		if strings.HasSuffix(strings.SplitN(v, ".", 3)[1], "04") && (v[0]-'0')%2 == 0 {
			lts = " LTS"
		}
		out = append(out, Image{
			Title:  "Ubuntu Base " + v + lts,
			Note:   base + v + "/release/",
			Size:   "~30 MB",
			Source: "ubuntu-base",
			Prepare: func(ctx context.Context, dir string, p Progress) (string, bool, error) {
				rel := base + v + "/release/"
				idx, err := getText(ctx, rel)
				if err != nil {
					return "", false, err
				}
				files := ubFileRe.FindAllString(idx, -1)
				if len(files) == 0 {
					return "", false, fmt.Errorf("no amd64 tarball in %s", rel)
				}
				sort.Slice(files, func(i, j int) bool { return versionLess(files[i], files[j]) })
				file := files[len(files)-1]
				sha := ""
				if sums, err := getText(ctx, rel+"SHA256SUMS"); err == nil {
					sha = findSum(sums, file)
				}
				f, err := Download(ctx, rel+file, nil, sha, dir, file, p)
				return f, false, err
			},
		})
	}
	return out, nil
}

// ------------------------------------------------------ linuxcontainers

func lxcImages(ctx context.Context) ([]Image, error) {
	const base = "https://images.linuxcontainers.org"
	txt, err := getText(ctx, base+"/meta/1.0/index-system")
	if err != nil {
		return nil, err
	}
	var out []Image
	for _, l := range strings.Split(txt, "\n") {
		f := strings.Split(strings.TrimSpace(l), ";")
		if len(f) < 6 || f[2] != "amd64" || f[3] != "default" {
			continue
		}
		distro, rel, date, path := f[0], f[1], f[4], f[5]
		if distro == "busybox" || distro == "openwrt" || distro == "nixos" {
			continue // not usable as a general WSL distro
		}
		dir := base + path
		out = append(out, Image{
			Title:   distro + " " + rel,
			Note:    dir + "rootfs.tar.xz  (build " + date + ")",
			Size:    "30-150 MB",
			Systemd: distro != "alpine" && distro != "devuan" && distro != "voidlinux" && distro != "slackware" && distro != "gentoo",
			Source:  "lxc",
			Prepare: func(ctx context.Context, cache string, p Progress) (string, bool, error) {
				sha := ""
				if sums, err := getText(ctx, dir+"SHA256SUMS"); err == nil {
					sha = findSum(sums, "rootfs.tar.xz")
				}
				name := fmt.Sprintf("lxc-%s-%s-%s.tar.xz", distro, rel, strings.NewReplacer(":", "", "_", "").Replace(date))
				f, err := Download(ctx, dir+"rootfs.tar.xz", nil, sha, cache, name, p)
				return f, false, err
			},
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("index is empty")
	}
	return out, nil
}

// ------------------------------------------------------------- helpers

func findSum(sums, file string) string {
	for _, l := range strings.Split(sums, "\n") {
		f := strings.Fields(l)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == file {
			return f[0]
		}
	}
	return ""
}

// versionLess compares dotted numeric versions embedded in strings.
func versionLess(a, b string) bool {
	na, nb := numParts(a), numParts(b)
	for i := 0; i < len(na) && i < len(nb); i++ {
		if na[i] != nb[i] {
			return na[i] < nb[i]
		}
	}
	return len(na) < len(nb)
}

var numRe = regexp.MustCompile(`\d+`)

func numParts(s string) []int {
	var r []int
	for _, m := range numRe.FindAllString(s, -1) {
		var n int
		fmt.Sscan(m, &n)
		r = append(r, n)
	}
	return r
}

func human(n int64) string {
	if n <= 0 {
		return ""
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

// Human formats a byte count.
func Human(n int64) string {
	if n == 0 {
		return "0 B"
	}
	return human(n)
}
