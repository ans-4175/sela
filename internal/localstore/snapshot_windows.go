//go:build windows

package localstore

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const SnapshotMaxBytes int64 = 50_000_000

const (
	SnapshotPendingTTL   = 30 * time.Minute
	SnapshotMaxRetention = 2 * time.Hour
)

var errSnapshotWindows = errors.New("Windows private snapshot storage is not enabled")

type SnapshotRef struct {
	ID     string `json:"id"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

func (SnapshotRef) Validate() error { return errSnapshotWindows }

type SnapshotStore struct {
	Dir string
	Now func() time.Time
}
type SnapshotLease struct {
	Ref  SnapshotRef
	Data []byte `json:"-"`
}

func (l SnapshotLease) String() string {
	return fmt.Sprintf("SnapshotLease{id:%s size:%d active:false}", l.Ref.ID, l.Ref.Size)
}
func (l SnapshotLease) GoString() string { return l.String() }

type SnapshotProvenance struct {
	SourcePath  string     `json:"source_path"`
	CapturedAt  time.Time  `json:"captured_at"`
	SourceMtime *time.Time `json:"source_mtime,omitempty"`
}
type SnapshotSkip struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}
type SnapshotCleanup struct {
	Removed    []string       `json:"removed"`
	Retained   int            `json:"retained"`
	Skipped    []SnapshotSkip `json:"skipped"`
	Incomplete bool           `json:"incomplete"`
}

func (*SnapshotLease) Release() {}
func (*SnapshotLease) Provenance() (SnapshotProvenance, error) {
	return SnapshotProvenance{}, errSnapshotWindows
}
func (SnapshotStore) Create(context.Context, string) (SnapshotRef, error) {
	return SnapshotRef{}, errSnapshotWindows
}
func (SnapshotStore) Read(context.Context, SnapshotRef) ([]byte, error) {
	return nil, errSnapshotWindows
}
func (SnapshotStore) Retain(context.Context, *SnapshotLease, time.Time) error {
	return errSnapshotWindows
}
func (SnapshotStore) Acquire(context.Context, SnapshotRef) (*SnapshotLease, error) {
	return nil, errSnapshotWindows
}
func (SnapshotStore) Cleanup(context.Context) (SnapshotCleanup, error) {
	return SnapshotCleanup{}, errSnapshotWindows
}
func CreateSnapshot(string, string) (SnapshotRef, error) {
	return SnapshotRef{}, errSnapshotWindows
}
func ReadSnapshot(string, SnapshotRef) ([]byte, error) {
	return nil, errSnapshotWindows
}
