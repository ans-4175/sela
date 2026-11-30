//go:build darwin || linux

package localstore

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

type snapFixture struct {
	root  string
	store SnapshotStore
	now   *time.Time
}

func newSnapFixture(t *testing.T) snapFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	f := snapFixture{root: root, now: &now}
	f.store = SnapshotStore{Dir: filepath.Join(root, "snapshots"), Now: func() time.Time { return *f.now }}
	return f
}
func (f snapFixture) input(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(f.root, name)
	if err := os.WriteFile(p, data, 0600); err != nil {
		t.Fatal(err)
	}
	return p
}
func (f snapFixture) create(t *testing.T, data string) SnapshotRef {
	t.Helper()
	ref, err := f.store.Create(context.Background(), f.input(t, "in-"+data, []byte(data)))
	if err != nil {
		t.Fatal(err)
	}
	return ref
}
func (f snapFixture) path(id, ext string) string { return filepath.Join(f.store.Dir, id+ext) }
func exists(p string) bool                       { _, err := os.Lstat(p); return err == nil }

func TestSnapshotSizeBoundary(t *testing.T) {
	f := newSnapFixture(t)
	for _, tc := range []struct {
		size int64
		ok   bool
	}{{0, true}, {SnapshotMaxBytes, true}, {SnapshotMaxBytes + 1, false}} {
		p := filepath.Join(f.root, "sparse")
		os.Remove(p)
		fh, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			t.Fatal(err)
		}
		if err = fh.Truncate(tc.size); err != nil {
			t.Fatal(err)
		}
		fh.Close()
		ref, err := f.store.Create(context.Background(), p)
		if (err == nil) != tc.ok {
			t.Fatalf("size %d: ok=%v err=%v", tc.size, tc.ok, err)
		}
		if !tc.ok && strings.Contains(err.Error(), "possible orphan") {
			t.Fatal("clean refusal reported as orphan", err)
		}
		if tc.ok && (ref.Size != tc.size || ref.Validate() != nil) {
			t.Fatal("bad ref", ref)
		}
	}
	matches, _ := filepath.Glob(filepath.Join(f.store.Dir, "*.part"))
	if len(matches) != 0 {
		t.Fatal("rejected input left a partial snapshot", matches)
	}
}

func TestSnapshotMissingOrTamperedFailsClosed(t *testing.T) {
	ctx := context.Background()
	cases := map[string]func(f snapFixture, ref *SnapshotRef){
		"missing bin":    func(f snapFixture, ref *SnapshotRef) { os.Remove(f.path(ref.ID, ".bin")) },
		"missing meta":   func(f snapFixture, ref *SnapshotRef) { os.Remove(f.path(ref.ID, ".meta")) },
		"bin content":    func(f snapFixture, ref *SnapshotRef) { os.WriteFile(f.path(ref.ID, ".bin"), []byte("evil!!!!"), 0600) },
		"bin truncated":  func(f snapFixture, ref *SnapshotRef) { os.Truncate(f.path(ref.ID, ".bin"), 3) },
		"bin perms":      func(f snapFixture, ref *SnapshotRef) { os.Chmod(f.path(ref.ID, ".bin"), 0644) },
		"meta perms":     func(f snapFixture, ref *SnapshotRef) { os.Chmod(f.path(ref.ID, ".meta"), 0644) },
		"dir perms":      func(f snapFixture, ref *SnapshotRef) { os.Chmod(f.store.Dir, 0755) },
		"ref digest":     func(f snapFixture, ref *SnapshotRef) { ref.SHA256 = strings.Repeat("0", 64) },
		"ref size":       func(f snapFixture, ref *SnapshotRef) { ref.Size++ },
		"ref unknown id": func(f snapFixture, ref *SnapshotRef) { ref.ID = strings.Repeat("a", 32) },
		"bin hardlink": func(f snapFixture, ref *SnapshotRef) {
			os.Link(f.path(ref.ID, ".bin"), filepath.Join(f.root, "extra-link"))
		},
		"bin symlink": func(f snapFixture, ref *SnapshotRef) {
			alt := filepath.Join(f.root, "alt")
			os.WriteFile(alt, []byte("approved"), 0600)
			os.Remove(f.path(ref.ID, ".bin"))
			os.Symlink(alt, f.path(ref.ID, ".bin"))
		},
		"meta digest": func(f snapFixture, ref *SnapshotRef) {
			var m snapshotMeta
			Read(f.path(ref.ID, ".meta"), &m)
			m.SHA256 = strings.Repeat("b", 64)
			Write(f.path(ref.ID, ".meta"), m)
		},
		"meta kind": func(f snapFixture, ref *SnapshotRef) {
			var m snapshotMeta
			Read(f.path(ref.ID, ".meta"), &m)
			m.Kind = "other"
			Write(f.path(ref.ID, ".meta"), m)
		},
		"meta over-retained": func(f snapFixture, ref *SnapshotRef) {
			var m snapshotMeta
			Read(f.path(ref.ID, ".meta"), &m)
			m.RetainUntil = m.Created.Add(SnapshotMaxRetention + time.Second)
			Write(f.path(ref.ID, ".meta"), m)
		},
	}
	for name, tamper := range cases {
		t.Run(name, func(t *testing.T) {
			f := newSnapFixture(t)
			ref := f.create(t, "approved")
			tamper(f, &ref)
			if lease, err := f.store.Acquire(ctx, ref); err == nil {
				lease.Release()
				t.Fatal("acquired tampered snapshot")
			}
			if _, err := f.store.Read(ctx, ref); err == nil {
				t.Fatal("read tampered snapshot")
			}
			if err := f.store.Retain(ctx, nil, f.now.Add(10*time.Minute)); err == nil {
				t.Fatal("retained without lease")
			}
		})
	}
}

func TestSnapshotLeaseRetentionAndExpiry(t *testing.T) {
	ctx := context.Background()
	f := newSnapFixture(t)
	ref := f.create(t, "approved")
	lease, err := f.store.Acquire(ctx, ref)
	if err != nil || string(lease.Data) != "approved" {
		t.Fatal(err)
	}
	created := *f.now
	if f.store.Retain(ctx, lease, created.Add(-time.Minute)) == nil {
		t.Fatal("past retention accepted")
	}
	if f.store.Retain(ctx, lease, created.Add(SnapshotMaxRetention+time.Second)) == nil {
		t.Fatal("retention beyond hard cap accepted")
	}
	if err = f.store.Retain(ctx, lease, created.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err = f.store.Retain(ctx, lease, created.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var m snapshotMeta
	if Read(f.path(ref.ID, ".meta"), &m) != nil || !m.RetainUntil.Equal(created.Add(time.Hour)) {
		t.Fatal("retention shortened or not extended", m.RetainUntil)
	}
	other := SnapshotStore{Dir: filepath.Join(f.root, "other"), Now: f.store.Now}
	if other.Retain(ctx, lease, created.Add(90*time.Minute)) == nil {
		t.Fatal("lease from another store accepted")
	}
	lease.Release()
	lease.Release()
	if f.store.Retain(ctx, lease, created.Add(90*time.Minute)) == nil {
		t.Fatal("released lease accepted for retention")
	}
	*f.now = created.Add(time.Hour)
	if lease, err = f.store.Acquire(ctx, ref); err == nil {
		lease.Release()
		t.Fatal("expired snapshot acquired")
	}
	*f.now = created.Add(-time.Second)
	if lease, err = f.store.Acquire(ctx, ref); err == nil {
		lease.Release()
		t.Fatal("future-dated snapshot acquired")
	}
}

func TestSnapshotRetainWithLeaseFailsClosed(t *testing.T) {
	ctx := context.Background()
	cases := map[string]func(f snapFixture, ref SnapshotRef){
		"bin removed": func(f snapFixture, ref SnapshotRef) { os.Remove(f.path(ref.ID, ".bin")) },
		"bin replaced": func(f snapFixture, ref SnapshotRef) {
			alt := filepath.Join(f.store.Dir, "alt")
			os.WriteFile(alt, []byte("approved"), 0600)
			os.Rename(alt, f.path(ref.ID, ".bin"))
		},
		"meta removed": func(f snapFixture, ref SnapshotRef) { os.Remove(f.path(ref.ID, ".meta")) },
		"meta tampered": func(f snapFixture, ref SnapshotRef) {
			var m snapshotMeta
			Read(f.path(ref.ID, ".meta"), &m)
			m.Size++
			Write(f.path(ref.ID, ".meta"), m)
		},
		"meta symlink": func(f snapFixture, ref SnapshotRef) {
			alt := filepath.Join(f.root, "meta-copy")
			data, _ := os.ReadFile(f.path(ref.ID, ".meta"))
			os.WriteFile(alt, data, 0600)
			os.Remove(f.path(ref.ID, ".meta"))
			os.Symlink(alt, f.path(ref.ID, ".meta"))
		},
		"deadline passed while leased": func(f snapFixture, ref SnapshotRef) { *f.now = f.now.Add(SnapshotPendingTTL) },
	}
	for name, tamper := range cases {
		t.Run(name, func(t *testing.T) {
			f := newSnapFixture(t)
			ref := f.create(t, "approved")
			lease, err := f.store.Acquire(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			defer lease.Release()
			tamper(f, ref)
			if f.store.Retain(ctx, lease, f.now.Add(10*time.Minute)) == nil {
				t.Fatal("retention accepted after", name)
			}
		})
	}
}

func TestSnapshotCreateFailureClaims(t *testing.T) {
	if err := createFailure("x", true); !strings.HasSuffix(err.Error(), "nothing created") {
		t.Fatal(err)
	}
	if err := createFailure("x", false); strings.Contains(err.Error(), "nothing created") || !strings.Contains(err.Error(), "possible orphan") {
		t.Fatal(err)
	}
	f := newSnapFixture(t)
	if err := Dir(f.store.Dir); err != nil {
		t.Fatal(err)
	}
	gone := f.path(strings.Repeat("e", 32), ".part")
	if !discard(f.store.Dir, gone) {
		t.Fatal("absent file should count as removed")
	}
	stuck := f.path(strings.Repeat("f", 32), ".part")
	os.WriteFile(stuck, []byte("partial"), 0600)
	os.Chmod(f.store.Dir, 0500)
	defer os.Chmod(f.store.Dir, 0700)
	if discard(f.store.Dir, stuck) {
		t.Fatal("failed unlink reported as rolled back")
	}
}

func TestSnapshotCleanupRespectsActiveInflightAndReferenced(t *testing.T) {
	ctx := context.Background()
	f := newSnapFixture(t)
	start := *f.now
	referenced := f.create(t, "referenced")
	inflight := f.create(t, "inflight")
	expired := f.create(t, "expired")
	held, err := f.store.Acquire(ctx, referenced)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.store.Retain(ctx, held, start.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	held.Release()
	lease, err := f.store.Acquire(ctx, inflight)
	if err != nil {
		t.Fatal(err)
	}
	*f.now = start.Add(SnapshotPendingTTL - time.Second)
	res, err := f.store.Cleanup(ctx)
	if err != nil || len(res.Removed) != 0 || res.Retained != 3 {
		t.Fatalf("active snapshots touched: %+v %v", res, err)
	}
	*f.now = start.Add(SnapshotPendingTTL)
	res, err = f.store.Cleanup(ctx)
	if err != nil || len(res.Removed) != 1 || res.Removed[0] != expired.ID || res.Retained != 1 {
		t.Fatalf("unexpected cleanup: %+v %v", res, err)
	}
	if exists(f.path(expired.ID, ".bin")) || exists(f.path(expired.ID, ".meta")) {
		t.Fatal("expired snapshot not removed")
	}
	if len(res.Skipped) != 1 || res.Skipped[0].ID != inflight.ID || !strings.Contains(res.Skipped[0].Reason, "in use") {
		t.Fatalf("in-flight snapshot not protected: %+v", res.Skipped)
	}
	if !bytes.Equal(lease.Data, []byte("inflight")) || !exists(f.path(inflight.ID, ".bin")) {
		t.Fatal("in-flight snapshot removed")
	}
	lease.Release()
	res, err = f.store.Cleanup(ctx)
	if err != nil || len(res.Removed) != 1 || res.Removed[0] != inflight.ID {
		t.Fatalf("released snapshot not cleaned: %+v %v", res, err)
	}
	*f.now = start.Add(time.Hour)
	if res, _ = f.store.Cleanup(ctx); len(res.Removed) != 1 || res.Removed[0] != referenced.ID {
		t.Fatalf("referenced snapshot not cleaned after retention: %+v", res)
	}
}

func TestSnapshotCleanupOnlyRemovesVerifiablyOwnedFiles(t *testing.T) {
	ctx := context.Background()
	f := newSnapFixture(t)
	start := *f.now
	noMeta := f.create(t, "no-meta")
	os.Remove(f.path(noMeta.ID, ".meta"))
	badMeta := f.create(t, "bad-meta")
	os.WriteFile(f.path(badMeta.ID, ".meta"), []byte(`{"kind":"x"}`), 0600)
	resized := f.create(t, "resized")
	os.WriteFile(f.path(resized.ID, ".bin"), []byte("resized-and-longer"), 0600)
	future := f.create(t, "future")
	var m snapshotMeta
	Read(f.path(future.ID, ".meta"), &m)
	m.Created, m.RetainUntil = start.Add(5*time.Hour), start.Add(5*time.Hour+time.Minute)
	Write(f.path(future.ID, ".meta"), m)
	outside := f.input(t, "outside", []byte("not ours"))
	linkID := strings.Repeat("c", 32)
	os.Symlink(outside, f.path(linkID, ".bin"))
	planLike := f.path(strings.Repeat("d", 32), ".json")
	os.WriteFile(planLike, []byte("{}"), 0600)
	other := filepath.Join(f.store.Dir, "notes.txt")
	os.WriteFile(other, []byte("keep"), 0600)

	*f.now = start.Add(3 * time.Hour)
	res, err := f.store.Cleanup(ctx)
	if err != nil || len(res.Removed) != 0 {
		t.Fatalf("removed unverifiable files: %+v %v", res, err)
	}
	for _, p := range []string{f.path(noMeta.ID, ".bin"), f.path(badMeta.ID, ".bin"), f.path(resized.ID, ".bin"), f.path(future.ID, ".bin"), f.path(linkID, ".bin"), outside, planLike, other, filepath.Join(f.store.Dir, ".snapshots.lock")} {
		if !exists(p) {
			t.Fatal("cleanup removed", p)
		}
	}
	if len(res.Skipped) != 5 {
		t.Fatalf("skips not reported: %+v", res.Skipped)
	}
	data, _ := json.Marshal(res)
	for _, secret := range []string{"no-meta", "bad-meta", "resized", "not ours"} {
		if bytes.Contains(data, []byte(secret)) {
			t.Fatal("cleanup report leaked content")
		}
	}
}

func TestSnapshotCrashOrphanRecovery(t *testing.T) {
	ctx := context.Background()
	f := newSnapFixture(t)
	if err := Dir(f.store.Dir); err != nil {
		t.Fatal(err)
	}
	start := *f.now
	stale, recent, busy := strings.Repeat("1", 32), strings.Repeat("2", 32), strings.Repeat("3", 32)
	for _, id := range []string{stale, recent, busy} {
		if err := os.WriteFile(f.path(id, ".part"), []byte("partial"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	old := start.Add(-2 * time.Hour)
	os.Chtimes(f.path(stale, ".part"), old, old)
	os.Chtimes(f.path(busy, ".part"), old, old)
	os.Chtimes(f.path(recent, ".part"), start, start)
	holder, err := os.OpenFile(f.path(busy, ".part"), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if err = unix.Flock(int(holder.Fd()), unix.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	crashed := f.create(t, "crashed-before-rename")
	os.Rename(f.path(crashed.ID, ".bin"), f.path(crashed.ID, ".part"))
	os.Chtimes(f.path(crashed.ID, ".part"), old, old)
	metaOnly := f.create(t, "meta-only")
	os.Remove(f.path(metaOnly.ID, ".bin"))

	res, err := f.store.Cleanup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if exists(f.path(stale, ".part")) || exists(f.path(crashed.ID, ".part")) || exists(f.path(crashed.ID, ".meta")) || exists(f.path(metaOnly.ID, ".meta")) {
		t.Fatalf("crash leftovers not recovered: %+v", res)
	}
	if !exists(f.path(recent, ".part")) || !exists(f.path(busy, ".part")) {
		t.Fatal("in-progress partial snapshot removed")
	}
	if len(res.Removed) != 3 {
		t.Fatalf("unexpected removals: %+v", res)
	}
}

func TestSnapshotConcurrentCreateAndCleanup(t *testing.T) {
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := SnapshotStore{Dir: filepath.Join(root, "snapshots")}
	stop := make(chan struct{})
	var cleaners sync.WaitGroup
	for i := 0; i < 2; i++ {
		cleaners.Add(1)
		go func() {
			defer cleaners.Done()
			for {
				select {
				case <-stop:
					return
				default:
					if _, err := s.Cleanup(ctx); err != nil {
						t.Error(err)
						return
					}
				}
			}
		}()
	}
	refs := make([]SnapshotRef, 16)
	var creators sync.WaitGroup
	for i := range refs {
		creators.Add(1)
		go func(i int) {
			defer creators.Done()
			p := filepath.Join(root, "input-"+string(rune('a'+i)))
			if err := os.WriteFile(p, bytes.Repeat([]byte{byte(i)}, 4096*(i+1)), 0600); err != nil {
				t.Error(err)
				return
			}
			ref, err := s.Create(ctx, p)
			if err != nil {
				t.Error(err)
			}
			refs[i] = ref
		}(i)
	}
	creators.Wait()
	close(stop)
	cleaners.Wait()
	for i, ref := range refs {
		lease, err := s.Acquire(ctx, ref)
		if err != nil || len(lease.Data) != 4096*(i+1) {
			t.Fatal("snapshot lost during concurrent cleanup", i, err)
		}
		lease.Release()
	}
	if matches, _ := filepath.Glob(filepath.Join(s.Dir, "*.part")); len(matches) != 0 {
		t.Fatal("partials left behind", matches)
	}
}

func snapshotFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if snapshotFilePattern.MatchString(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

func TestSnapshotCreateCommitLockFailureReportsRollback(t *testing.T) {
	cases := map[string]struct {
		before   func(f snapFixture, cancel context.CancelFunc)
		orphaned bool
	}{
		"context cancelled": {before: func(_ snapFixture, cancel context.CancelFunc) { cancel() }},
		"lock unavailable": {before: func(f snapFixture, _ context.CancelFunc) {
			lock := filepath.Join(f.store.Dir, ".snapshots.lock")
			os.Remove(lock)
			os.Symlink(filepath.Join(f.root, "elsewhere"), lock)
		}},
		"cancelled and rollback blocked": {orphaned: true, before: func(f snapFixture, cancel context.CancelFunc) {
			cancel()
			os.Chmod(f.store.Dir, 0500)
		}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newSnapFixture(t)
			keep := f.create(t, "unrelated")
			before := snapshotFiles(t, f.store.Dir)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			snapshotBeforeCommit = func() { tc.before(f, cancel) }
			defer func() { snapshotBeforeCommit = nil }()
			_, err := f.store.Create(ctx, f.input(t, "pending", []byte("pending-bytes")))
			os.Chmod(f.store.Dir, 0700)
			lock := filepath.Join(f.store.Dir, ".snapshots.lock")
			if info, e := os.Lstat(lock); e == nil && info.Mode()&os.ModeSymlink != 0 {
				os.Remove(lock)
			}
			if err == nil {
				t.Fatal("create succeeded without commit lock")
			}
			after := snapshotFiles(t, f.store.Dir)
			if tc.orphaned {
				if strings.Contains(err.Error(), "nothing created") || !strings.Contains(err.Error(), "possible orphan") {
					t.Fatal("unconfirmed rollback misreported:", err)
				}
				var orphan string
				for _, name := range after {
					if strings.HasSuffix(name, ".part") {
						orphan = strings.TrimSuffix(name, ".part")
					}
				}
				if len(after) != len(before)+1 || orphan == "" {
					t.Fatal("expected exactly one reported partial orphan", before, after)
				}
				held, aerr := f.store.Acquire(context.Background(), keep)
				if aerr != nil {
					t.Fatal("unrelated snapshot affected", aerr)
				}
				defer held.Release()
				*f.now = time.Now().UTC().Add(2 * time.Hour)
				res, cerr := f.store.Cleanup(context.Background())
				if cerr != nil || exists(f.path(orphan, ".part")) || strings.Join(res.Removed, ",") != orphan || !exists(f.path(keep.ID, ".bin")) {
					t.Fatalf("orphan not recoverable by cleanup: %+v %v", res, cerr)
				}
				return
			}
			if !strings.HasSuffix(err.Error(), "nothing created") {
				t.Fatal("confirmed rollback not reported:", err)
			}
			if strings.Join(after, ",") != strings.Join(before, ",") {
				t.Fatal("unreported orphan or foreign file touched", before, after)
			}
			lease, err := f.store.Acquire(context.Background(), keep)
			if err != nil || string(lease.Data) != "unrelated" {
				t.Fatal("unrelated snapshot affected", err)
			}
			lease.Release()
		})
	}
}
