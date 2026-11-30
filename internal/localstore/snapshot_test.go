//go:build darwin || linux

package localstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnapshotImmutableDigestAndPermissions(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(root, "input")
	if err = os.WriteFile(input, []byte("approved"), 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "snapshots")
	ref, err := CreateSnapshot(dir, input)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(input, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadSnapshot(dir, ref)
	if err != nil || string(got) != "approved" {
		t.Fatal("snapshot changed with input", err)
	}
	target := filepath.Join(dir, ref.ID+".bin")
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("snapshot not private", err)
	}
	if err = os.WriteFile(target, []byte("malicious"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadSnapshot(dir, ref); err == nil {
		t.Fatal("tampered snapshot accepted")
	}
}
func TestSnapshotRejectsUnsafeInputs(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(root, "input")
	if err = os.WriteFile(input, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err = os.Symlink(input, link); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "snapshots")
	if _, err = CreateSnapshot(dir, link); err == nil {
		t.Fatal("followed source symlink")
	}
	hard := filepath.Join(root, "hard")
	if err = os.Link(input, hard); err != nil {
		t.Fatal(err)
	}
	if _, err = CreateSnapshot(dir, input); err == nil {
		t.Fatal("accepted hardlinked input")
	}
	if _, err = ReadSnapshot(dir, SnapshotRef{ID: "../bad", SHA256: strings.Repeat("a", 64)}); err == nil {
		t.Fatal("invalid snapshot id accepted")
	}
}
