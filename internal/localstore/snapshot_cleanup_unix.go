//go:build darwin || linux

package localstore

import (
	"context"
	"errors"
	"os"
	"regexp"
	"sort"
	"time"

	"golang.org/x/sys/unix"
)

const (
	snapshotPartMinAge = time.Hour
	snapshotScanLimit  = 10_000
)

var snapshotFilePattern = regexp.MustCompile(`^([a-f0-9]{32})\.(bin|meta|part)$`)

type SnapshotSkip struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// SnapshotCleanup never contains file content. Skipped entries are left on disk for explicit review.
type SnapshotCleanup struct {
	Removed    []string       `json:"removed"`
	Retained   int            `json:"retained"`
	Skipped    []SnapshotSkip `json:"skipped"`
	Incomplete bool           `json:"incomplete"`
}

// removeLocked unlinks path only if it is still the owned 0600 regular file we opened and no
// other open file description holds a flock on it (an active lease or an in-progress create).
func removeLocked(path string, minAge time.Duration, now time.Time) (bool, string) {
	f, err := open(path, unix.O_RDONLY)
	if err != nil {
		return false, "unverifiable file; not removed"
	}
	defer f.Close()
	if unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		return false, "in use; not removed"
	}
	defer unix.Flock(int(f.Fd()), unix.LOCK_UN)
	opened, err := f.Stat()
	if err != nil {
		return false, "unverifiable file; not removed"
	}
	if minAge > 0 && now.Sub(opened.ModTime()) < minAge {
		return false, "recent partial snapshot; not removed"
	}
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(opened, current) || os.Remove(path) != nil {
		return false, "file changed during cleanup; not removed"
	}
	return true, ""
}

// Cleanup removes expired, unleased snapshots and crash leftovers it can verify as its own.
// Unexpired snapshots are treated as referenced; leased ones as in flight. Unknown names are ignored.
func (s SnapshotStore) Cleanup(ctx context.Context) (SnapshotCleanup, error) {
	out := SnapshotCleanup{Removed: []string{}, Skipped: []SnapshotSkip{}}
	err := s.locked(ctx, func() error {
		entries, err := os.ReadDir(s.Dir)
		if err != nil {
			return errors.New("cannot list snapshot directory")
		}
		type group struct{ bin, meta, part bool }
		groups := map[string]*group{}
		seen := 0
		for _, e := range entries {
			m := snapshotFilePattern.FindStringSubmatch(e.Name())
			if m == nil {
				continue
			}
			if seen++; seen > snapshotScanLimit {
				out.Incomplete = true
				break
			}
			g := groups[m[1]]
			if g == nil {
				g = &group{}
				groups[m[1]] = g
			}
			switch m[2] {
			case "bin":
				g.bin = true
			case "meta":
				g.meta = true
			case "part":
				g.part = true
			}
		}
		ids := make([]string, 0, len(groups))
		for id := range groups {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		now := s.now()
		skip := func(id, reason string) { out.Skipped = append(out.Skipped, SnapshotSkip{ID: id, Reason: reason}) }
		changed := false
		for _, id := range ids {
			if ctx.Err() != nil {
				out.Incomplete = true
				break
			}
			g := groups[id]
			if g.part {
				if ok, why := removeLocked(s.file(id, ".part"), snapshotPartMinAge, now); ok {
					g.part, changed = false, true
					if !g.bin && !g.meta {
						out.Removed = append(out.Removed, id)
					}
				} else {
					skip(id, why)
				}
			}
			m, merr := s.meta(id)
			switch {
			case g.bin && merr != nil:
				skip(id, "snapshot without valid metadata; not removed")
			case g.bin && now.Before(m.Created):
				skip(id, "future-dated snapshot; not removed")
			case g.bin && now.Before(m.RetainUntil):
				out.Retained++
			case g.bin:
				info, err := os.Lstat(s.file(id, ".bin"))
				if err != nil || info.Size() != m.Size {
					skip(id, "snapshot size does not match metadata; not removed")
					continue
				}
				ok, why := removeLocked(s.file(id, ".bin"), 0, now)
				if !ok {
					skip(id, why)
					continue
				}
				changed = true
				if ok, why = removeLocked(s.file(id, ".meta"), 0, now); !ok {
					skip(id, "metadata "+why)
				}
				out.Removed = append(out.Removed, id)
			case g.meta && g.part:
				skip(id, "metadata waits for partial snapshot")
			case g.meta && merr != nil:
				skip(id, "invalid metadata without snapshot; not removed")
			case g.meta:
				if ok, why := removeLocked(s.file(id, ".meta"), 0, now); ok {
					changed = true
					out.Removed = append(out.Removed, id)
				} else {
					skip(id, why)
				}
			}
		}
		if changed && syncDir(s.Dir) != nil {
			return errors.New("cannot sync snapshot directory after cleanup")
		}
		return nil
	})
	return out, err
}
