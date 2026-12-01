package catalog

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

type ent struct {
	name, body string
	dir        bool
}

func writeLayer(t *testing.T, path string, ents []ent) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, e := range ents {
		h := &tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.body)), Typeflag: tar.TypeReg}
		if e.dir {
			h = &tar.Header{Name: e.name + "/", Mode: 0o755, Typeflag: tar.TypeDir}
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if !e.dir {
			io.WriteString(tw, e.body)
		}
	}
	tw.Close()
	gz.Close()
	f.Close()
}

func TestMergeLayers(t *testing.T) {
	dir := t.TempDir()
	l1 := filepath.Join(dir, "l1.tar.gz")
	l2 := filepath.Join(dir, "l2.tar.gz")
	writeLayer(t, l1, []ent{
		{name: "./etc", dir: true},
		{name: "./etc/keep", body: "old"},
		{name: "./etc/replaced", body: "old"},
		{name: "./etc/gone", body: "x"},
		{name: "./var", dir: true},
		{name: "./var/cache", dir: true},
		{name: "./var/cache/a", body: "a"},
		{name: "./opt", dir: true},
		{name: "./opt/sub", dir: true},
		{name: "./opt/sub/file", body: "f"},
	})
	writeLayer(t, l2, []ent{
		{name: "etc", dir: true},
		{name: "etc/replaced", body: "new"},
		{name: "etc/.wh.gone"},
		{name: "var/cache", dir: true},
		{name: "var/cache/.wh..wh..opq"},
		{name: "var/cache/b", body: "b"},
		{name: "opt/.wh.sub"},
	})
	out := filepath.Join(dir, "out.tar")
	if err := mergeLayers([]string{l1, l2}, out); err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(out)
	defer f.Close()
	tr := tar.NewReader(f)
	got := map[string]string{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(tr)
		got[normPath(h.Name)] = string(b)
	}
	want := map[string]string{
		"etc": "", "etc/keep": "old", "etc/replaced": "new",
		"var": "", "var/cache": "", "var/cache/b": "b", "opt": "",
	}
	var keys []string
	for k := range got {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(got) != len(want) {
		t.Fatalf("got entries %v", keys)
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("%s: got %q (present=%v), want %q; all=%v", k, g, ok, v, keys)
		}
	}
}
