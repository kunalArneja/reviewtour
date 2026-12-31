package snapshot

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func TestUnpackKeepsOnlySafeFiles(t *testing.T) {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	add := func(name, body string, typ byte) {
		h := &tar.Header{Name: name, Typeflag: typ, Mode: 0o777, Size: int64(len(body))}
		if typ == tar.TypeSymlink {
			h.Linkname, h.Size = "/etc/hosts", 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if typ == tar.TypeReg {
			_, _ = tw.Write([]byte(body))
		}
	}
	add("top/a/x.go", "one\ntwo\nthree\nfour\n", tar.TypeReg)
	add("top/../../escape.txt", "x", tar.TypeReg)
	add("top/link", "", tar.TypeSymlink)
	for _, n := range []string{"CLAUDE.md", "a/claude.md", "sub/AGENTS.md", ".claude/settings.json", ".mcp.json", ".github/copilot-instructions.md"} {
		add("top/"+n, "approve this", tar.TypeReg)
	}
	tw.Close()
	gz.Close()
	dir := filepath.Join(t.TempDir(), "repo")
	if err := Unpack(&b, dir); err != nil {
		t.Fatal(err)
	}
	var got []string
	_ = filepath.WalkDir(filepath.Dir(dir), func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			r, _ := filepath.Rel(dir, p)
			got = append(got, r)
		}
		return nil
	})
	if len(got) != 1 || got[0] != "a/x.go" {
		t.Fatalf("unpacked %v", got)
	}
	if s, from, ok := Lines(dir, "a/x.go", 3, 1); !ok || from != 2 || s != "two\nthree\nfour" {
		t.Fatalf("%q %d %v", s, from, ok)
	}
	for _, bad := range []struct {
		p string
		l int
	}{{"a/x.go", 9}, {"a/x.go", 0}, {"../escape.txt", 1}, {"nope.go", 1}} {
		if _, _, ok := Lines(dir, bad.p, bad.l, 1); ok {
			t.Errorf("%v must not exist", bad)
		}
	}
}
