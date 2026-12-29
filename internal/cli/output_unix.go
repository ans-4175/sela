//go:build darwin || linux

package cli

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func writePrivateOutput(path string, data []byte) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return errors.New("output must be an explicit clean absolute file path")
	}
	name := filepath.Base(path)
	if name == "." || name == ".." {
		return errors.New("invalid output filename")
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return errors.New("cannot open output directory")
	}
	defer func() { unix.Close(fd) }()
	for _, part := range strings.Split(strings.TrimPrefix(filepath.Dir(path), "/"), "/") {
		if part == "" {
			continue
		}
		next, e := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if e != nil {
			return errors.New("unsafe or inaccessible output directory")
		}
		unix.Close(fd)
		fd = next
	}
	var suffix [16]byte
	if _, err = rand.Read(suffix[:]); err != nil {
		return errors.New("cannot create output")
	}
	tmp := ".sela-download-" + hex.EncodeToString(suffix[:])
	raw, err := unix.Openat(fd, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return errors.New("cannot create private output")
	}
	defer unix.Unlinkat(fd, tmp, 0)
	f := os.NewFile(uintptr(raw), tmp)
	n, err := f.Write(data)
	if err != nil || n != len(data) {
		f.Close()
		return errors.New("cannot write complete output")
	}
	if f.Sync() != nil {
		f.Close()
		return errors.New("cannot persist output")
	}
	if f.Close() != nil {
		return errors.New("cannot close output")
	}
	if err = unix.Linkat(fd, tmp, fd, name, 0); err != nil {
		return errors.New("output exists or cannot be created; nothing overwritten")
	}
	if err = unix.Unlinkat(fd, tmp, 0); err != nil {
		return errors.New("output created but temporary cleanup failed; inspect directory before retry")
	}
	if err = unix.Fsync(fd); err != nil {
		return errors.New("output created but directory sync failed; inspect path before retry")
	}
	return nil
}
