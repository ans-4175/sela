//go:build windows

package localstore

import "errors"

const SnapshotMaxBytes int64 = 50_000_000

type SnapshotRef struct {
	ID     string `json:"id"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

func (SnapshotRef) Validate() error {
	return errors.New("Windows private snapshot storage is not enabled")
}
func CreateSnapshot(string, string) (SnapshotRef, error) {
	return SnapshotRef{}, errors.New("Windows private snapshot storage is not enabled")
}
func ReadSnapshot(string, SnapshotRef) ([]byte, error) {
	return nil, errors.New("Windows private snapshot storage is not enabled")
}
