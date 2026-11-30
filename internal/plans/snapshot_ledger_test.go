//go:build darwin || linux

package plans

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ans-4175/sela/internal/localstore"
)

// Synthetic: snapshot leases are taken before Execute, so a bad snapshot never consumes the attempt,
// and cleanup sharing the plans directory never touches ledger files.
func TestSnapshotLeaseKeepsOneAttemptLedger(t *testing.T) {
	ctx := context.Background()
	s := store(t)
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	snaps := localstore.SnapshotStore{Dir: s.Dir, Now: s.Now}
	prepare := func(content string) (localstore.SnapshotRef, Plan) {
		in := filepath.Join(filepath.Dir(s.Dir), "input-"+content)
		if err := os.WriteFile(in, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		ref, err := snaps.Create(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		lease, err := snaps.Acquire(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		defer lease.Release()
		p, err := s.Create(ctx, fixture, "mail.send", map[string]any{"snapshot": ref})
		if err != nil {
			t.Fatal(err)
		}
		if err = snaps.Retain(ctx, lease, p.Scope.Expires.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		if err = s.Approve(ctx, p.Scope.ID, fixture, ChatApproval{PlanHash: p.Hash, UserStatement: "Synthetic user approval"}); err != nil {
			t.Fatal(err)
		}
		return ref, p
	}

	badRef, badPlan := prepare("tampered")
	if err := os.WriteFile(filepath.Join(s.Dir, badRef.ID+".bin"), []byte("TAMPERED"), 0600); err != nil {
		t.Fatal(err)
	}
	if lease, err := snaps.Acquire(ctx, badRef); err == nil {
		lease.Release()
		t.Fatal("tampered snapshot leased")
	}
	if p, err := s.Load(ctx, badPlan.Scope.ID); err != nil || p.State != "approved" || p.AttemptedAt != nil {
		t.Fatal("snapshot failure consumed or corrupted the plan", p.State, err)
	}

	ref, plan := prepare("approved")
	lease, err := snaps.Acquire(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	_, err = s.Execute(ctx, plan.Scope.ID, fixture, func(Plan) (json.RawMessage, error) {
		calls++
		if string(lease.Data) != "approved" {
			t.Fatal("perform did not receive approved bytes")
		}
		now = now.Add(2 * time.Hour)
		res, err := snaps.Cleanup(ctx)
		now = now.Add(-2 * time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range res.Removed {
			if id == ref.ID {
				t.Fatal("cleanup removed an in-flight snapshot")
			}
		}
		return json.RawMessage(`{"ok":true}`), nil
	})
	if err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
	if _, err = s.Execute(ctx, plan.Scope.ID, fixture, func(Plan) (json.RawMessage, error) { calls++; return nil, nil }); err == nil || calls != 1 {
		t.Fatal("attempted plan re-executed")
	}
	lease.Release()

	now = now.Add(2 * time.Hour)
	res, err := snaps.Cleanup(ctx)
	if err != nil || len(res.Removed) != 1 || res.Removed[0] != ref.ID {
		t.Fatalf("released snapshot not cleaned: %+v %v", res, err)
	}
	for _, id := range []string{badPlan.Scope.ID, plan.Scope.ID} {
		if _, err := os.Stat(filepath.Join(s.Dir, id+".json")); err != nil {
			t.Fatal("cleanup touched the plan ledger", err)
		}
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "plans.lock")); err != nil {
		t.Fatal("cleanup touched the plan lock", err)
	}
	if p, err := s.Load(ctx, plan.Scope.ID); err != nil || p.State != "succeeded" {
		t.Fatal("ledger changed by cleanup", p.State, err)
	}
}

func TestSnapshotRetainFailureKeepsPlanNoWrite(t *testing.T) {
	ctx := context.Background()
	s := store(t)
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	snaps := localstore.SnapshotStore{Dir: s.Dir, Now: s.Now}
	in := filepath.Join(filepath.Dir(s.Dir), "input-paused")
	if err := os.WriteFile(in, []byte("paused"), 0600); err != nil {
		t.Fatal(err)
	}
	ref, err := snaps.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(localstore.SnapshotPendingTTL)
	if _, err = snaps.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	if lease, err := snaps.Acquire(ctx, ref); err == nil {
		lease.Release()
		t.Fatal("cleaned snapshot leased after paused preview")
	}
	p, err := s.Create(ctx, fixture, "mail.send", map[string]any{"snapshot": ref})
	if err != nil {
		t.Fatal(err)
	}
	if err = snaps.Retain(ctx, nil, p.Scope.Expires); err == nil {
		t.Fatal("retention without lease accepted")
	}
	calls := 0
	if _, err = s.Execute(ctx, p.Scope.ID, fixture, func(Plan) (json.RawMessage, error) { calls++; return nil, nil }); err == nil || calls != 0 {
		t.Fatal("unapproved plan executed")
	}
	if got, err := s.Load(ctx, p.Scope.ID); err != nil || got.State != "prepared" || got.AttemptedAt != nil {
		t.Fatal("prepared plan changed", got.State, err)
	}
}

func TestSnapshotProvenanceOutsidePlanHash(t *testing.T) {
	ctx := context.Background()
	s := store(t)
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	snaps := localstore.SnapshotStore{Dir: filepath.Join(s.Dir, "snapshots"), Now: s.Now}
	const marker = "plan-prov-marker-91c2"
	srcDir := filepath.Join(filepath.Dir(s.Dir), marker)
	if err := os.MkdirAll(srcDir, 0700); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(srcDir, "upload.bin")
	if err := os.WriteFile(src, []byte("approved"), 0600); err != nil {
		t.Fatal(err)
	}
	ref, err := snaps.Create(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := snaps.Acquire(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	prov, err := lease.Provenance()
	if err != nil || prov.SourcePath != src {
		t.Fatal("preview provenance unavailable", err)
	}
	p, err := s.Create(ctx, fixture, "mail.send", map[string]any{"snapshot": ref})
	if err != nil {
		t.Fatal(err)
	}
	if err = snaps.Retain(ctx, lease, p.Scope.Expires.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	lease.Release()
	raw, _ := os.ReadFile(filepath.Join(s.Dir, p.Scope.ID+".json"))
	if bytes.Contains(raw, []byte(marker)) || bytes.Contains(p.Scope.Payload, []byte("source")) {
		t.Fatal("plan contains snapshot provenance")
	}
	if err = os.RemoveAll(srcDir); err != nil {
		t.Fatal(err)
	}
	if err = s.Approve(ctx, p.Scope.ID, fixture, ChatApproval{PlanHash: p.Hash, UserStatement: "Synthetic user approval"}); err != nil {
		t.Fatal(err)
	}
	exec, err := snaps.Acquire(ctx, ref)
	if err != nil {
		t.Fatal("execution depends on the original source path", err)
	}
	defer exec.Release()
	got, err := s.Execute(ctx, p.Scope.ID, fixture, func(pl Plan) (json.RawMessage, error) {
		if string(exec.Data) != "approved" {
			t.Fatal("execute bytes differ from snapshot")
		}
		return json.RawMessage(`{"ok":true}`), nil
	})
	if err != nil || got.State != "succeeded" || got.Hash != p.Hash || got.Hash != Digest(got.Scope) {
		t.Fatal("plan hash or state changed", err)
	}
}
