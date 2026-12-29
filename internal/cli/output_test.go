//go:build darwin || linux

package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateOutputNoOverwriteOrSymlink(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "report.txt")
	if err = writePrivateOutput(target, []byte("synthetic")); err != nil {
		t.Fatal(err)
	}
	if err = writePrivateOutput(target, []byte("other")); err == nil {
		t.Fatal("overwrote existing")
	}
	b, err := os.ReadFile(target)
	if err != nil || string(b) != "synthetic" {
		t.Fatal("content changed")
	}
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("not private")
	}
	link := filepath.Join(dir, "link")
	if err = os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if err = writePrivateOutput(filepath.Join(link, "other"), []byte("x")); err == nil {
		t.Fatal("followed symlink directory")
	}
}
