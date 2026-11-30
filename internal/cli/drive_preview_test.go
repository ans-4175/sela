//go:build darwin || linux

package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/localstore"
	"github.com/ans-4175/sela/internal/plans"
)

type fakeDrivePreview struct {
	files      map[string]actions.DriveBefore
	candidates []actions.DriveCandidate
	incomplete bool
	perms      []actions.DrivePermission
}

func (f *fakeDrivePreview) DriveChangeMetadata(_ context.Context, id string) (actions.DriveBefore, error) {
	return f.files[id], nil
}
func (f *fakeDrivePreview) DriveFolderContents(context.Context, string) (actions.DriveFolderContents, error) {
	return actions.DriveFolderContents{Items: []actions.DriveFolderItem{}}, nil
}
func (f *fakeDrivePreview) DriveResolveFolder(_ context.Context, id string) (actions.DriveBefore, error) {
	if id == "root" {
		id = "p1"
	}
	return f.files[id], nil
}
func (f *fakeDrivePreview) DrivePermissionsSnapshot(context.Context, string) ([]actions.DrivePermission, error) {
	return f.perms, nil
}
func (f *fakeDrivePreview) DriveCreateCandidates(context.Context, string, string) ([]actions.DriveCandidate, bool, error) {
	return f.candidates, f.incomplete, nil
}
func bp(b bool) *bool { return &b }
func drivePreviewFixture() (*fakeDrivePreview, accounts.Account) {
	parent := actions.DriveBefore{ID: "p1", Name: "parent", MIME: "application/vnd.google-apps.folder", Version: "4", Trashed: bp(false), CanAddChildren: bp(true), Owner: "owner@example.test"}
	file := actions.DriveBefore{ID: "id1", Name: "original", MIME: "text/plain", Version: "2", Parents: []string{"p1"}, Trashed: bp(false), CanRename: bp(true), CanShare: bp(true), Owner: "owner@example.test"}
	return &fakeDrivePreview{files: map[string]actions.DriveBefore{"p1": parent, "id1": file}, candidates: []actions.DriveCandidate{}, perms: []actions.DrivePermission{}}, accounts.Account{Name: "personal", Email: "person@example.test"}
}
func TestDrivePreviewCreatesExactPreparedPlans(t *testing.T) {
	a, out, _ := fixture(t)
	fake, acct := drivePreviewFixture()
	ctx := context.Background()
	if err := a.drivePreviewWithClient(ctx, acct, "rename", actions.DriveWriteInput{ID: "id1", Name: "new"}, fake); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Plan plans.Plan `json:"plan"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.Plan.State != "prepared" || result.Plan.Scope.Action != "drive.rename" {
		t.Fatal(out.String(), err)
	}
	var change actions.DriveChange
	if json.Unmarshal(result.Plan.Scope.Payload, &change) != nil || change.NewName != "new" {
		t.Fatal("incorrect rename plan")
	}
	out.Reset()
	link := actions.DriveWriteInput{ID: "id1", PrincipalType: "anyone", Role: "reader", LinkApprovalStatement: "Share file id1 with anyone with the link as reader"}
	if err := a.drivePreviewWithClient(ctx, acct, "share-grant", link, fake); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"link_approval_statement"`) || !strings.Contains(out.String(), `"allow_file_discovery": false`) {
		t.Fatal("link preview omitted user request or non-indexable permission", out.String())
	}
	if strings.Contains(out.String(), "requires separate explicit approval") || !strings.Contains(out.String(), "exposure cannot be recalled") {
		t.Fatal("incorrect link consent warning", out.String())
	}
}
func TestDriveFolderTrashPreviewBindsContents(t *testing.T) {
	a, out, _ := fixture(t)
	fake, acct := drivePreviewFixture()
	folder := fake.files["id1"]
	folder.MIME = "application/vnd.google-apps.folder"
	folder.CanTrash = bp(true)
	fake.files["id1"] = folder
	if err := a.drivePreviewWithClient(context.Background(), acct, "trash", actions.DriveWriteInput{ID: "id1"}, fake); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Plan plans.Plan `json:"plan"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	var change actions.DriveChange
	if err := json.Unmarshal(result.Plan.Scope.Payload, &change); err != nil || change.FolderContents == nil || change.FolderContents.Items == nil {
		t.Fatal("missing folder snapshot", err)
	}
	before := result.Plan.Hash
	change.FolderContents.Items = append(change.FolderContents.Items, actions.DriveFolderItem{ID: "child"})
	payload, _ := json.Marshal(change)
	result.Plan.Scope.Payload = payload
	if plans.Digest(result.Plan.Scope) == before {
		t.Fatal("folder contents not bound to plan hash")
	}
}
func TestDriveUploadPreviewBindsDuplicatesAndImmutableSnapshot(t *testing.T) {
	a, out, _ := fixture(t)
	fake, acct := drivePreviewFixture()
	ctx := context.Background()
	root := filepath.Dir(filepath.Dir(a.RegistryPath))
	input := filepath.Join(root, "input.txt")
	if err := os.WriteFile(input, []byte("synthetic approved bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	fake.candidates = []actions.DriveCandidate{{ID: "dup1", Name: "fixture.txt", MIME: "text/plain", Version: "3", Parent: "p1"}}
	in := actions.DriveWriteInput{DestinationID: "p1", Name: "fixture.txt", MIME: "text/plain", SourcePath: input}
	if err := a.drivePreviewWithClient(ctx, acct, "upload", in, fake); err != nil {
		t.Fatal(err)
	}
	var first struct {
		PlanCreated bool                    `json:"plan_created"`
		Hash        string                  `json:"duplicate_review_hash"`
		Snapshot    *localstore.SnapshotRef `json:"snapshot"`
		Provenance  struct {
			SourcePath string `json:"source_path"`
		} `json:"source_provenance_advisory"`
	}
	if err := json.Unmarshal(out.Bytes(), &first); err != nil || first.PlanCreated || len(first.Hash) != 64 || first.Snapshot == nil || first.Provenance.SourcePath != input {
		t.Fatal("duplicate gate failed", out.String(), err)
	}
	if strings.Contains(out.String(), "synthetic approved bytes") {
		t.Fatal("snapshot content disclosed")
	}
	if err := os.WriteFile(input, []byte("changed after preview"), 0600); err != nil {
		t.Fatal(err)
	}
	in.SourcePath = ""
	in.Snapshot = first.Snapshot
	in.DuplicateReviewHash = first.Hash
	in.DuplicateDecisionStatement = "Create a separate synthetic file"
	out.Reset()
	fake.candidates = []actions.DriveCandidate{{ID: "dup2", Name: "fixture.txt", MIME: "text/plain", Version: "3", Parent: "p1"}}
	if err := a.drivePreviewWithClient(ctx, acct, "upload", in, fake); err != nil || !strings.Contains(out.String(), `"plan_created": false`) {
		t.Fatal("changed duplicates bypassed review", err, out.String())
	}
	fake.candidates = []actions.DriveCandidate{{ID: "dup1", Name: "fixture.txt", MIME: "text/plain", Version: "3", Parent: "p1"}}
	out.Reset()
	if err := a.drivePreviewWithClient(ctx, acct, "upload", in, fake); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Plan plans.Plan `json:"plan"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.Plan.State != "prepared" || result.Plan.Scope.Action != "drive.upload" {
		t.Fatal(out.String(), err)
	}
	if strings.Contains(string(result.Plan.Scope.Payload), input) {
		t.Fatal("advisory source path became part of plan hash")
	}
	if !strings.Contains(out.String(), input) {
		t.Fatal("capture-time source provenance missing")
	}
	if strings.Contains(out.String(), "synthetic approved bytes") || strings.Contains(out.String(), "changed after preview") {
		t.Fatal("file content leaked in plan")
	}
	snaps, err := a.driveSnapshots()
	if err != nil {
		t.Fatal(err)
	}
	lease, err := snaps.Acquire(ctx, *first.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	if string(lease.Data) != "synthetic approved bytes" {
		t.Fatal("plan did not bind immutable input")
	}
}
