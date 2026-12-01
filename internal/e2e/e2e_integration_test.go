//go:build integration

// End-to-end test against the real WSL. Creates temporary distributions
// named wslcfg-test-* under $WSLCFG_TEST_DIR and removes them afterwards.
//
//	WSLCFG_TEST_DIR=C:\tmp\wslcfg go test -tags integration -v -timeout 60m ./internal/e2e/
package e2e

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wslconfigurator/internal/catalog"
	"wslconfigurator/internal/setup"
	"wslconfigurator/internal/wsl"
)

type tp struct{ t *testing.T }

func (p tp) Status(s string)         { p.t.Log("status:", s) }
func (p tp) Bytes(done, total int64) {}

func TestE2E(t *testing.T) {
	root := os.Getenv("WSLCFG_TEST_DIR")
	if root == "" {
		t.Skip("WSLCFG_TEST_DIR not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Minute)
	defer cancel()

	cases := []struct {
		id  string
		img func() (catalog.Image, error)
	}{
		{"docker-alpine", func() (catalog.Image, error) { return catalog.DockerImage("alpine", "latest", "", ""), nil }},
		{"docker-ubuntu2604", func() (catalog.Image, error) { return catalog.DockerImage("ubuntu", "26.04", "", ""), nil }},
		{"docker-rocky10min", func() (catalog.Image, error) {
			return catalog.DockerImage("rockylinux/rockylinux", "10-minimal", "", ""), nil
		}},
		{"alpine-official", func() (catalog.Image, error) { return firstOf(ctx, "alpine", "") }},
		{"ubuntu-base", func() (catalog.Image, error) { return firstOf(ctx, "ubuntu-base", "24.04") }},
		{"lxc-debian", func() (catalog.Image, error) { return firstOf(ctx, "lxc", "debian trixie") }},
	}
	if only := os.Getenv("WSLCFG_TEST_ONLY"); only != "" {
		var keep = cases[:0]
		for _, c := range cases {
			if strings.Contains(only, c.id) {
				keep = append(keep, c)
			}
		}
		cases = keep
	}

	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			name := "wslcfg-test-" + c.id
			dir := filepath.Join(root, name)
			img, err := c.img()
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("image: %s (%s)", img.Title, img.Note)
			_ = wsl.Unregister(ctx, name)
			defer func() {
				_ = wsl.Unregister(ctx, name)
				_ = wsl.RemoveLeftovers(dir)
				_ = wsl.RemoveLeftovers(dir + "-moved")
			}()

			file, temp, err := img.Prepare(ctx, catalog.CacheDir(), tp{t})
			if err != nil {
				t.Fatal("prepare:", err)
			}
			if temp {
				defer os.Remove(file)
			}
			if err := wsl.Import(ctx, name, dir, file, 2, func(l string) { t.Log("import:", l) }); err != nil {
				t.Fatal("import:", err)
			}
			o := setup.Options{User: "tester", Sudo: true, Tools: true}
			if err := setup.Run(ctx, name, o, func(l string) { t.Log("setup:", l) }); err != nil {
				t.Fatal("setup:", err)
			}
			who, err := wsl.Run(ctx, "-d", name, "--", "whoami")
			if err != nil || strings.TrimSpace(who) != "tester" {
				t.Fatalf("default user: %q %v", who, err)
			}
			conf, _ := wsl.Run(ctx, "-d", name, "-u", "root", "--", "cat", "/etc/wsl.conf", "/etc/sudoers.d/90-wsl-tester")
			t.Logf("wsl.conf + sudoers:\n%s", conf)
			if _, err := wsl.Run(ctx, "-d", name, "--", "sh", "-c", "command -v sudo"); err != nil {
				t.Log("sudo not installed (no network inside WSL?) - skipping sudo/curl checks")
			} else {
				if out, err := wsl.Run(ctx, "-d", name, "--", "sudo", "-n", "true"); err != nil {
					t.Fatalf("sudo: %q %v", out, err)
				}
				if out, err := wsl.Run(ctx, "-d", name, "--", "curl", "-sSI", "-m", "15", "https://deb.debian.org/"); err != nil && os.Getenv("WSLCFG_TEST_OFFLINE") == "" {
					t.Fatalf("network/curl: %q %v", out, err)
				}
			}
			used, total, err := wsl.InsideUsage(ctx, name)
			t.Logf("inside usage: %d / %d (%v)", used, total, err)

			ds, _ := wsl.List(ctx)
			var d wsl.Distro
			for _, x := range ds {
				if x.Name == name {
					d = x
				}
			}
			if d.Name == "" {
				t.Fatal("not listed")
			}
			t.Logf("vhd: %s size=%d ondisk=%d", d.VhdPath, d.FileSize, d.OnDisk)

			if c.id == "docker-alpine" {
				// export + move + sparse only once, they are image independent
				exp := filepath.Join(root, name+".tar.gz")
				defer os.Remove(exp)
				if err := wsl.Export(ctx, name, exp, "tar.gz", func(l string) { t.Log("export:", l) }); err != nil {
					t.Fatal("export:", err)
				}
				fi, _ := os.Stat(exp)
				t.Logf("exported %d bytes", fi.Size())
				allowB := os.Getenv("WSLCFG_TEST_SHUTDOWN") != ""
				allow := wsl.AllowShutdown(allowB)
				if err := wsl.Move(ctx, d, dir+"-moved", allow, func(l string) { t.Log("move:", l) }); errors.Is(err, wsl.ErrDiskBusy) && !allowB {
					t.Log("move skipped: disk busy and WSLCFG_TEST_SHUTDOWN not set")
				} else if err != nil {
					t.Fatal("move:", err)
				} else {
					ds, _ = wsl.List(ctx)
					for _, x := range ds {
						if x.Name == name && !strings.EqualFold(filepath.Clean(x.BasePath), dir+"-moved") {
							t.Fatalf("base path after move: %s", x.BasePath)
						}
					}
					t.Log("moved OK")
				}
				if err := wsl.SetSparse(ctx, name, true, allow); err != nil && !(errors.Is(err, wsl.ErrDiskBusy) && !allowB) {
					t.Fatal("sparse:", err)
				}
				// re-import the export under another name to verify the backup
				name2 := name + "-restored"
				defer func() { _ = wsl.Unregister(ctx, name2); _ = wsl.RemoveLeftovers(dir + "-restored") }()
				if err := wsl.Import(ctx, name2, dir+"-restored", exp, 2, nil); err != nil {
					t.Fatal("re-import:", err)
				}
				who, _ := wsl.Run(ctx, "-d", name2, "--", "whoami")
				if strings.TrimSpace(who) != "tester" {
					t.Fatalf("restored default user %q", who)
				}
			}
			if err := wsl.Unregister(ctx, name); err != nil {
				t.Fatal("unregister:", err)
			}
		})
	}
}

func firstOf(ctx context.Context, src, contains string) (catalog.Image, error) {
	for _, s := range catalog.Sources() {
		if s.ID != src {
			continue
		}
		imgs, err := s.List(ctx)
		if err != nil {
			return catalog.Image{}, err
		}
		for _, im := range imgs {
			if strings.Contains(strings.ToLower(im.Title), contains) {
				return im, nil
			}
		}
		return catalog.Image{}, os.ErrNotExist
	}
	return catalog.Image{}, os.ErrNotExist
}
