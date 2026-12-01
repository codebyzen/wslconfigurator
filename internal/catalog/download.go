package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// CacheDir returns the folder for downloaded images.
func CacheDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "wslconfigurator", "cache")
}

// Download fetches url into dir/name, verifying sha256 when given. A
// previously downloaded file with a matching checksum is reused.
func Download(ctx context.Context, url string, hdr http.Header, sha, dir, name string, p Progress) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if name == "" {
		name = path.Base(strings.SplitN(url, "?", 2)[0])
	}
	dst := filepath.Join(dir, name)
	sha = strings.ToLower(strings.TrimPrefix(sha, "sha256:"))

	if sha != "" {
		if _, err := os.Stat(dst); err == nil {
			p.Status("Verifying cached " + name)
			if got, err := fileSHA256(dst); err == nil && got == sha {
				p.Status("Using cached " + name)
				return dst, nil
			}
		}
	}

	p.Status("Downloading " + url)
	resp, err := get(ctx, url, hdr)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	tmp := dst + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	total := resp.ContentLength
	var done int64
	buf := make([]byte, 256*1024)
	last := time.Now()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				f.Close()
				return "", err
			}
			h.Write(buf[:n])
			done += int64(n)
			if time.Since(last) > 150*time.Millisecond {
				p.Bytes(done, total)
				last = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			os.Remove(tmp)
			return "", rerr
		}
	}
	p.Bytes(done, total)
	if err := f.Close(); err != nil {
		return "", err
	}
	if sha != "" {
		got := hex.EncodeToString(h.Sum(nil))
		if got != sha {
			os.Remove(tmp)
			return "", fmt.Errorf("checksum mismatch for %s: expected %s, got %s", name, sha, got)
		}
		p.Status("SHA256 verified")
	} else {
		p.Status("No checksum published - skipped verification")
	}
	if err := os.Rename(tmp, dst); err != nil {
		return "", err
	}
	return dst, nil
}

func fileSHA256(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// CustomURL builds an image from an arbitrary URL.
func CustomURL(url, sha string) Image {
	return Image{
		Title:  url,
		Source: "url",
		Prepare: func(ctx context.Context, dir string, p Progress) (string, bool, error) {
			f, err := Download(ctx, url, nil, sha, dir, "", p)
			return f, false, err
		},
	}
}
