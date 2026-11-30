//go:build darwin || linux

package localstore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

const SnapshotMaxBytes int64 = 50_000_000

// SnapshotPendingTTL is the initial deadline; Retain can extend it up to SnapshotMaxRetention after creation.
// The cap bounds a paused preview for UX only; it is not a retry window and nothing extends it automatically.
const (
	SnapshotPendingTTL   = 30 * time.Minute
	SnapshotMaxRetention = 2 * time.Hour
	snapshotKind         = "sela.drive-upload-snapshot.v1"
	snapshotSpaceMargin  = 1 << 20
)

var snapshotIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

// snapshotBeforeCommit is a test seam invoked after the partial snapshot is written, before the commit lock.
var snapshotBeforeCommit func()

var errSnapshotMeta = errors.New("snapshot metadata missing, invalid or mismatched; nothing attempted")

type SnapshotRef struct {
	ID     string `json:"id"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

func (r SnapshotRef) Validate() error {
	if !snapshotIDPattern.MatchString(r.ID) || len(r.SHA256) != 64 || strings.Trim(r.SHA256, "0123456789abcdef") != "" || r.Size < 0 || r.Size > SnapshotMaxBytes {
		return errors.New("invalid snapshot reference")
	}
	return nil
}

type snapshotMeta struct {
	Kind        string     `json:"kind"`
	ID          string     `json:"id"`
	SHA256      string     `json:"sha256"`
	Size        int64      `json:"size"`
	Created     time.Time  `json:"created"`
	RetainUntil time.Time  `json:"retain_until"`
	SourcePath  string     `json:"source_path,omitempty"`
	SourceMtime *time.Time `json:"source_mtime,omitempty"`
}

func (m snapshotMeta) ref() SnapshotRef { return SnapshotRef{ID: m.ID, SHA256: m.SHA256, Size: m.Size} }

const snapshotSourcePathMax = 4096

func validSourcePath(p string) bool {
	if len(p) > snapshotSourcePathMax || !utf8.ValidString(p) || !filepath.IsAbs(p) || filepath.Clean(p) != p || p == "/" {
		return false
	}
	for _, r := range p {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// provenanceValid accepts legacy metadata without provenance; present fields must be well formed.
func (m snapshotMeta) provenanceValid() bool {
	if m.SourcePath == "" {
		return m.SourceMtime == nil
	}
	return validSourcePath(m.SourcePath) && (m.SourceMtime == nil || !m.SourceMtime.IsZero())
}

// SnapshotProvenance is advisory capture-time context for previews only. It is not part of
// SnapshotRef or any plan hash, proves nothing about the source now, and is never used to reopen it.
type SnapshotProvenance struct {
	SourcePath  string     `json:"source_path"`
	CapturedAt  time.Time  `json:"captured_at"`
	SourceMtime *time.Time `json:"source_mtime,omitempty"`
}

// SnapshotStore keeps private upload snapshots referenced by plans as an immutable SnapshotRef.
//
// A deadline alone never proves a snapshot is safe for an active plan. Caller contract:
//   - Duplicate-review preview: hold a lease (Acquire) while calling Retain; if Acquire or Retain fails,
//     the snapshot may already be gone: fail closed and require a fresh preview.
//   - Plan creation: hold a lease while creating the plan, then Retain(lease, plan.Scope.Expires+margin)
//     before Release. If Retain fails, do not present or approve the plan; a prepared plan stays no-write.
//   - Execution: Acquire before plans.Execute and hold the lease until Execute returns. Cleanup skips
//     leased snapshots even after their deadline. Upload only lease.Data, never the original path.
//   - An unknown outcome keeps the SHA-256 in the plan ledger; bytes are not extended and become eligible
//     for cleanup at the existing deadline.
//
// Lock order: plans.lock (if held) -> .snapshots.lock -> per-file flocks. Snapshot methods never take
// plans.lock, and per-file flocks are only tried non-blocking, so no operation waits while holding one.
type SnapshotStore struct {
	Dir string
	Now func() time.Time
}

func (s SnapshotStore) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}
func (s SnapshotStore) file(id, ext string) string { return filepath.Join(s.Dir, id+ext) }
func (s SnapshotStore) locked(ctx context.Context, fn func() error) error {
	return WithLock(ctx, filepath.Join(s.Dir, ".snapshots.lock"), fn)
}
func (s SnapshotStore) meta(id string) (snapshotMeta, error) {
	var m snapshotMeta
	if err := Read(s.file(id, ".meta"), &m); err != nil {
		return m, err
	}
	if m.Kind != snapshotKind || m.ID != id || m.ref().Validate() != nil || m.Created.IsZero() || m.RetainUntil.Before(m.Created) || m.RetainUntil.After(m.Created.Add(SnapshotMaxRetention)) || !m.provenanceValid() {
		return m, errSnapshotMeta
	}
	return m, nil
}
func (s SnapshotStore) matching(ref SnapshotRef) (snapshotMeta, error) {
	if err := ref.Validate(); err != nil {
		return snapshotMeta{}, err
	}
	m, err := s.meta(ref.ID)
	if err != nil || m.ref() != ref {
		return m, errSnapshotMeta
	}
	return m, nil
}

func openSnapshotInput(path string) (*os.File, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return nil, errors.New("input requires a clean absolute file path")
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, ErrUnsafe
	}
	defer func() { unix.Close(fd) }()
	for _, part := range strings.Split(strings.TrimPrefix(filepath.Dir(path), "/"), "/") {
		if part == "" {
			continue
		}
		next, e := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if e != nil {
			return nil, ErrUnsafe
		}
		unix.Close(fd)
		fd = next
	}
	raw, err := unix.Openat(fd, filepath.Base(path), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("cannot open input safely")
	}
	f := os.NewFile(uintptr(raw), path)
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, ErrUnsafe
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || stat.Nlink != 1 || stat.Uid != uint32(os.Getuid()) || info.Size() > SnapshotMaxBytes {
		f.Close()
		return nil, errors.New("input must be an owned, regular, single-link file within the size limit")
	}
	return f, nil
}

// snapshotSpace is advisory: free space can change before or during the copy, so ENOSPC is still handled.
func snapshotSpace(dir string, size int64) error {
	var st unix.Statfs_t
	if unix.Statfs(dir, &st) != nil {
		return nil
	}
	if uint64(st.Bavail)*uint64(st.Bsize) < uint64(size)+snapshotSpaceMargin {
		return errors.New("snapshot storage likely full; nothing created")
	}
	return nil
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// discard removes leftovers of a failed create and reports whether removal was confirmed and synced.
func discard(dir string, paths ...string) bool {
	ok := true
	for _, p := range paths {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			ok = false
		}
	}
	return syncDir(dir) == nil && ok
}

// createFailure claims "nothing created" only when rollback was confirmed; never includes paths or content.
func createFailure(reason string, rolledBack bool) error {
	if rolledBack {
		return errors.New(reason + "; nothing created")
	}
	return errors.New(reason + "; possible orphan snapshot left for cleanup")
}

// Create copies the exact input bytes into a private 0600 snapshot. The partial file is flocked while
// written; metadata and the final rename are committed under the directory lock.
func (s SnapshotStore) Create(ctx context.Context, path string) (SnapshotRef, error) {
	var ref SnapshotRef
	if !validSourcePath(path) {
		return ref, errors.New("input requires a clean absolute UTF-8 path without control characters within the length limit; nothing created")
	}
	src, err := openSnapshotInput(path)
	if err != nil {
		return ref, err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return ref, ErrUnsafe
	}
	if err = Dir(s.Dir); err != nil {
		return ref, err
	}
	if err = snapshotSpace(s.Dir, info.Size()); err != nil {
		return ref, err
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return ref, errors.New("cannot generate snapshot id")
	}
	ref.ID = hex.EncodeToString(id[:])
	part, bin, metaPath := s.file(ref.ID, ".part"), s.file(ref.ID, ".bin"), s.file(ref.ID, ".meta")
	var f *os.File
	entered := false
	err = s.locked(ctx, func() error {
		entered = true
		fd, e := unix.Open(part, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
		if e != nil {
			return errors.New("cannot create private snapshot; nothing created")
		}
		if unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB) != nil {
			unix.Close(fd)
			return createFailure("cannot lock private snapshot", discard(s.Dir, part))
		}
		f = os.NewFile(uintptr(fd), part)
		return nil
	})
	if err != nil {
		if !entered {
			return SnapshotRef{}, errors.New("cannot acquire snapshot lock; nothing created")
		}
		return SnapshotRef{}, err
	}
	// Removal happens while the partial file is still flocked, so cleanup cannot race the rollback.
	abort := func(reason string) (SnapshotRef, error) {
		ok := discard(s.Dir, part)
		f.Close()
		return SnapshotRef{}, createFailure(reason, ok)
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(src, SnapshotMaxBytes+1))
	if errors.Is(err, unix.ENOSPC) || errors.Is(err, unix.EDQUOT) {
		return abort("snapshot storage full")
	}
	if err != nil || n > SnapshotMaxBytes || n != info.Size() {
		return abort("input unavailable, changed or exceeds snapshot limit")
	}
	if f.Sync() != nil {
		return abort("cannot persist snapshot")
	}
	ref.Size = n
	ref.SHA256 = hex.EncodeToString(h.Sum(nil))
	now := s.now()
	m := snapshotMeta{Kind: snapshotKind, ID: ref.ID, SHA256: ref.SHA256, Size: n, Created: now, RetainUntil: now.Add(SnapshotPendingTTL), SourcePath: path}
	if mt := info.ModTime().UTC(); !mt.IsZero() {
		m.SourceMtime = &mt
	}
	if snapshotBeforeCommit != nil {
		snapshotBeforeCommit()
	}
	entered = false
	err = s.locked(ctx, func() error {
		entered = true
		for _, p := range []string{bin, metaPath} {
			if _, e := os.Lstat(p); !errors.Is(e, os.ErrNotExist) {
				return createFailure("snapshot collision", discard(s.Dir, part))
			}
		}
		if Write(metaPath, m) != nil {
			return createFailure("cannot persist snapshot metadata", discard(s.Dir, part, metaPath))
		}
		if os.Rename(part, bin) != nil {
			return createFailure("cannot commit snapshot", discard(s.Dir, part, metaPath))
		}
		if syncDir(s.Dir) != nil {
			return createFailure("cannot sync snapshot directory", discard(s.Dir, bin, metaPath))
		}
		return nil
	})
	if err != nil && !entered {
		// Only the partial file is ours here; .bin/.meta were never written by this create.
		return abort("cannot acquire snapshot commit lock")
	}
	f.Close()
	if err != nil {
		return SnapshotRef{}, err
	}
	return ref, nil
}

func (s SnapshotStore) readVerified(f *os.File, ref SnapshotRef) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(f, ref.Size+1))
	if err != nil || int64(len(data)) != ref.Size {
		return nil, errors.New("snapshot missing, changed or oversized")
	}
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != ref.SHA256 {
		return nil, errors.New("snapshot digest mismatch")
	}
	return data, nil
}

// Read verifies metadata, length and digest for inspection. Execution must use Acquire.
func (s SnapshotStore) Read(ctx context.Context, ref SnapshotRef) ([]byte, error) {
	var data []byte
	err := s.locked(ctx, func() error {
		if _, err := s.matching(ref); err != nil {
			return err
		}
		f, err := open(s.file(ref.ID, ".bin"), unix.O_RDONLY)
		if err != nil {
			return errors.New("snapshot unavailable or unsafe")
		}
		defer f.Close()
		data, err = s.readVerified(f, ref)
		return err
	})
	return data, err
}

// Retain extends (never shortens) an unexpired snapshot's deadline. It requires the caller's live lease,
// so the snapshot cannot be cleaned between verification and the new deadline being recorded.
func (s SnapshotStore) Retain(ctx context.Context, lease *SnapshotLease, until time.Time) error {
	if lease == nil || lease.f == nil || lease.dir != s.Dir {
		return errors.New("snapshot retention requires an active lease from this store")
	}
	ref := lease.Ref
	return s.locked(ctx, func() error {
		m, err := s.matching(ref)
		if err != nil {
			return err
		}
		now := s.now()
		if now.Before(m.Created) || !now.Before(m.RetainUntil) {
			return errors.New("snapshot expired or future-dated; create a fresh preview")
		}
		until = until.UTC()
		if !until.After(now) || until.After(m.Created.Add(SnapshotMaxRetention)) {
			return errors.New("snapshot retention outside the allowed window")
		}
		current, err := os.Lstat(s.file(ref.ID, ".bin"))
		held, herr := lease.f.Stat()
		if err != nil || herr != nil || !os.SameFile(current, held) {
			return errors.New("snapshot replaced or missing; create a fresh preview")
		}
		if !until.After(m.RetainUntil) {
			return nil
		}
		m.RetainUntil = until
		return Write(s.file(ref.ID, ".meta"), m)
	})
}

// SnapshotLease holds verified bytes plus a shared flock that keeps cleanup away until Release.
// Acquire before plans.Execute so a missing or tampered snapshot never consumes the one attempt.
type SnapshotLease struct {
	Ref        SnapshotRef
	Data       []byte `json:"-"`
	f          *os.File
	dir        string
	provenance *SnapshotProvenance
}

// String and GoString keep snapshot bytes and source paths out of formatted output.
func (l SnapshotLease) String() string {
	return fmt.Sprintf("SnapshotLease{id:%s size:%d active:%t}", l.Ref.ID, l.Ref.Size, l.f != nil)
}
func (l SnapshotLease) GoString() string { return l.String() }

// Provenance returns the advisory capture-time source recorded with the leased snapshot.
// Legacy snapshots without a recorded source fail closed; show a fresh preview instead.
func (l *SnapshotLease) Provenance() (SnapshotProvenance, error) {
	if l == nil || l.f == nil {
		return SnapshotProvenance{}, errors.New("snapshot provenance requires an active lease")
	}
	if l.provenance == nil {
		return SnapshotProvenance{}, errors.New("snapshot provenance unavailable; create a fresh preview")
	}
	p := *l.provenance
	if p.SourceMtime != nil {
		mt := *p.SourceMtime
		p.SourceMtime = &mt
	}
	return p, nil
}

func (l *SnapshotLease) Release() {
	if l == nil || l.f == nil {
		return
	}
	unix.Flock(int(l.f.Fd()), unix.LOCK_UN)
	l.f.Close()
	l.f = nil
	l.Data = nil
	l.provenance = nil
}

func (s SnapshotStore) Acquire(ctx context.Context, ref SnapshotRef) (*SnapshotLease, error) {
	var lease *SnapshotLease
	err := s.locked(ctx, func() error {
		m, err := s.matching(ref)
		if err != nil {
			return err
		}
		now := s.now()
		if now.Before(m.Created) || !now.Before(m.RetainUntil) {
			return errors.New("snapshot expired or future-dated; create a fresh preview")
		}
		f, err := open(s.file(ref.ID, ".bin"), unix.O_RDONLY)
		if err != nil {
			return errors.New("snapshot unavailable or unsafe")
		}
		if unix.Flock(int(f.Fd()), unix.LOCK_SH|unix.LOCK_NB) != nil {
			f.Close()
			return errors.New("snapshot busy; nothing attempted")
		}
		data, err := s.readVerified(f, ref)
		if err != nil {
			f.Close()
			return err
		}
		lease = &SnapshotLease{Ref: ref, Data: data, f: f, dir: s.Dir}
		if m.SourcePath != "" {
			lease.provenance = &SnapshotProvenance{SourcePath: m.SourcePath, CapturedAt: m.Created, SourceMtime: m.SourceMtime}
		}
		return nil
	})
	return lease, err
}

func CreateSnapshot(dir, path string) (SnapshotRef, error) {
	return SnapshotStore{Dir: dir}.Create(context.Background(), path)
}
func ReadSnapshot(dir string, ref SnapshotRef) ([]byte, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	return SnapshotStore{Dir: dir}.Read(context.Background(), ref)
}
