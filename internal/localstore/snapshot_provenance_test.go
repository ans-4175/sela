//go:build darwin || linux

package localstore

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const provMarker = "prov-marker-7f3a"

func provInput(t *testing.T, f snapFixture, data string) (string, time.Time) {
	t.Helper()
	dir := filepath.Join(f.root, provMarker)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "report-"+provMarker+".pdf")
	if err := os.WriteFile(p, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	mt := time.Date(2026, 11, 29, 8, 30, 0, 0, time.UTC)
	if err := os.Chtimes(p, mt, mt); err != nil {
		t.Fatal(err)
	}
	return p, mt
}

func noMarker(t *testing.T, what string, v any) {
	t.Helper()
	var s string
	switch x := v.(type) {
	case error:
		if x == nil {
			return
		}
		s = x.Error()
	case string:
		s = x
	default:
		b, _ := json.Marshal(v)
		s = string(b) + fmt.Sprintf("%+v", v)
	}
	if strings.Contains(s, provMarker) {
		t.Fatalf("%s leaked source path: %s", what, s)
	}
}

func TestSnapshotProvenanceIsAdvisoryCaptureTime(t *testing.T) {
	ctx := context.Background()
	f := newSnapFixture(t)
	src, mt := provInput(t, f, "approved-bytes")
	ref, err := f.store.Create(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	created := *f.now
	if err = os.WriteFile(src, []byte("edited after preview"), 0600); err != nil {
		t.Fatal(err)
	}
	moved := src + ".moved"
	if err = os.Rename(src, moved); err != nil {
		t.Fatal(err)
	}
	os.Remove(moved)

	lease, err := f.store.Acquire(ctx, ref)
	if err != nil {
		t.Fatal("acquire depended on the original source", err)
	}
	if string(lease.Data) != "approved-bytes" {
		t.Fatal("lease did not carry the captured bytes")
	}
	p, err := lease.Provenance()
	if err != nil || p.SourcePath != src || !p.CapturedAt.Equal(created) || p.SourceMtime == nil || !p.SourceMtime.Equal(mt) {
		t.Fatalf("unexpected provenance %+v %v", p, err)
	}
	*p.SourceMtime = time.Time{}
	if again, _ := lease.Provenance(); again.SourceMtime.IsZero() {
		t.Fatal("caller mutated lease provenance")
	}
	if err = f.store.Retain(ctx, lease, created.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if p2, _ := lease.Provenance(); p2.SourcePath != src {
		t.Fatal("retention dropped provenance")
	}
	var m snapshotMeta
	if Read(f.path(ref.ID, ".meta"), &m) != nil || m.SourcePath != src {
		t.Fatal("retain rewrote metadata without provenance")
	}

	noMarker(t, "snapshot ref", ref)
	var keys map[string]any
	b, _ := json.Marshal(ref)
	json.Unmarshal(b, &keys)
	if len(keys) != 3 || keys["id"] == nil || keys["sha256"] == nil || keys["size"] == nil {
		t.Fatal("SnapshotRef shape changed", string(b))
	}
	noMarker(t, "lease value", *lease)

	for _, ext := range []string{".meta", ".bin"} {
		info, err := os.Lstat(f.path(ref.ID, ext))
		if err != nil || info.Mode().Perm() != 0600 || !info.Mode().IsRegular() {
			t.Fatal(ext, "not a private regular file", err)
		}
	}
	if info, err := os.Lstat(f.store.Dir); err != nil || info.Mode().Perm() != 0700 {
		t.Fatal("snapshot dir not private", err)
	}
	lease.Release()
	if _, err = lease.Provenance(); err == nil {
		t.Fatal("provenance after release")
	}
	var nilLease *SnapshotLease
	if _, err = nilLease.Provenance(); err == nil {
		t.Fatal("nil lease provenance")
	}
}

func TestSnapshotLegacyMetadataProvenanceFailsClosed(t *testing.T) {
	ctx := context.Background()
	f := newSnapFixture(t)
	src, _ := provInput(t, f, "legacy")
	ref, err := f.store.Create(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	var m snapshotMeta
	Read(f.path(ref.ID, ".meta"), &m)
	m.SourcePath, m.SourceMtime = "", nil
	if err = Write(f.path(ref.ID, ".meta"), m); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(f.path(ref.ID, ".meta"))
	if bytes.Contains(raw, []byte("source_")) {
		t.Fatal("legacy fixture still has provenance fields")
	}
	lease, err := f.store.Acquire(ctx, ref)
	if err != nil {
		t.Fatal("legacy snapshot not usable for lifecycle", err)
	}
	defer lease.Release()
	if err = f.store.Retain(ctx, lease, f.now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err = lease.Provenance(); err == nil {
		t.Fatal("legacy provenance not fail closed")
	}
	noMarker(t, "legacy provenance error", err)
}

func TestSnapshotMalformedProvenanceIsStrictAndRedacted(t *testing.T) {
	ctx := context.Background()
	zero := time.Time{}
	mt := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	cases := map[string]func(m *snapshotMeta){
		"relative path":      func(m *snapshotMeta) { m.SourcePath = provMarker + "/x" },
		"unclean path":       func(m *snapshotMeta) { m.SourcePath = "/tmp/" + provMarker + "/../x" },
		"control char":       func(m *snapshotMeta) { m.SourcePath = "/tmp/" + provMarker + "\n/x" },
		"oversized path":     func(m *snapshotMeta) { m.SourcePath = "/" + provMarker + strings.Repeat("a", snapshotSourcePathMax) },
		"mtime without path": func(m *snapshotMeta) { m.SourcePath, m.SourceMtime = "", &mt },
		"zero mtime":         func(m *snapshotMeta) { m.SourceMtime = &zero },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := newSnapFixture(t)
			src, _ := provInput(t, f, "strict")
			ref, err := f.store.Create(ctx, src)
			if err != nil {
				t.Fatal(err)
			}
			var m snapshotMeta
			Read(f.path(ref.ID, ".meta"), &m)
			mutate(&m)
			if err = Write(f.path(ref.ID, ".meta"), m); err != nil {
				t.Fatal(err)
			}
			lease, err := f.store.Acquire(ctx, ref)
			if err == nil {
				lease.Release()
				t.Fatal("malformed provenance accepted")
			}
			noMarker(t, "acquire error", err)
			_, err = f.store.Read(ctx, ref)
			noMarker(t, "read error", err)
			*f.now = f.now.Add(SnapshotMaxRetention + time.Hour)
			res, err := f.store.Cleanup(ctx)
			if err != nil || len(res.Removed) != 0 || len(res.Skipped) != 1 || !exists(f.path(ref.ID, ".bin")) {
				t.Fatalf("malformed metadata snapshot removed or unreported: %+v %v", res, err)
			}
			noMarker(t, "cleanup report", res)
		})
	}
}

func TestSnapshotSourcePathNeverInErrorsOrReports(t *testing.T) {
	ctx := context.Background()
	f := newSnapFixture(t)
	src, _ := provInput(t, f, "fixture")
	dir := filepath.Dir(src)
	link := filepath.Join(dir, "link-"+provMarker)
	os.Symlink(src, link)
	hard := filepath.Join(dir, "hard-"+provMarker)
	big := filepath.Join(dir, "big-"+provMarker)
	fh, _ := os.Create(big)
	fh.Truncate(SnapshotMaxBytes + 1)
	fh.Close()
	for name, p := range map[string]string{"symlink": link, "missing": filepath.Join(dir, "missing-"+provMarker), "oversized": big, "relative": provMarker, "directory": dir} {
		_, err := f.store.Create(ctx, p)
		if err == nil {
			t.Fatal(name, "accepted")
		}
		noMarker(t, name+" create error", err)
	}
	os.Link(src, hard)
	_, err := f.store.Create(ctx, src)
	if err == nil {
		t.Fatal("hardlinked input accepted")
	}
	noMarker(t, "hardlink create error", err)
	os.Remove(hard)

	ref, err := f.store.Create(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(f.path(ref.ID, ".bin"), []byte("tampered"), 0600)
	_, err = f.store.Acquire(ctx, ref)
	noMarker(t, "tampered acquire error", err)
	_, err = f.store.Read(ctx, ref)
	noMarker(t, "tampered read error", err)

	ok, err := f.store.Create(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	*f.now = f.now.Add(time.Hour)
	res, err := f.store.Cleanup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	noMarker(t, "cleanup report", res)
	if exists(f.path(ok.ID, ".bin")) || exists(f.path(ok.ID, ".meta")) {
		t.Fatal("cleanup behavior changed for provenance snapshots")
	}
}
