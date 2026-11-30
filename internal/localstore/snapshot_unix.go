//go:build darwin || linux

package localstore

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

const SnapshotMaxBytes int64 = 50_000_000

var snapshotIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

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
func CreateSnapshot(dir, path string) (SnapshotRef, error) {
	var ref SnapshotRef
	src, err := openSnapshotInput(path)
	if err != nil {
		return ref, err
	}
	defer src.Close()
	if err = Dir(dir); err != nil {
		return ref, err
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return ref, errors.New("cannot generate snapshot id")
	}
	ref.ID = hex.EncodeToString(id[:])
	dstPath := filepath.Join(dir, ref.ID+".bin")
	fd, err := unix.Open(dstPath, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return SnapshotRef{}, errors.New("cannot create private snapshot")
	}
	f := os.NewFile(uintptr(fd), dstPath)
	success := false
	defer func() {
		f.Close()
		if !success {
			os.Remove(dstPath)
		}
	}()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(src, SnapshotMaxBytes+1))
	if err != nil || n > SnapshotMaxBytes {
		return SnapshotRef{}, errors.New("input unavailable or exceeds snapshot limit")
	}
	if f.Sync() != nil || f.Close() != nil {
		return SnapshotRef{}, errors.New("cannot persist snapshot")
	}
	d, err := os.Open(dir)
	if err != nil {
		return SnapshotRef{}, errors.New("cannot open snapshot directory")
	}
	err = d.Sync()
	d.Close()
	if err != nil {
		return SnapshotRef{}, errors.New("cannot sync snapshot directory")
	}
	ref.Size = n
	ref.SHA256 = hex.EncodeToString(h.Sum(nil))
	success = true
	return ref, nil
}
func ReadSnapshot(dir string, ref SnapshotRef) ([]byte, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	f, err := open(filepath.Join(dir, ref.ID+".bin"), unix.O_RDONLY)
	if err != nil {
		return nil, errors.New("snapshot unavailable or unsafe")
	}
	defer f.Close()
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
