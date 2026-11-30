//go:build darwin || linux

package actions

import (
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/localstore"
)

func createDestination() DriveBefore {
	return DriveBefore{ID: "parent1", Name: "folder", MIME: driveFolderMIME, Version: "4", Trashed: boolp(false), CanAddChildren: boolp(true), Owner: "owner@example.test"}
}
func TestDriveCreateExactDuplicateDecisionBinding(t *testing.T) {
	a := accounts.Account{Name: "personal", Email: "person@example.test"}
	p := DriveCreatePlan{Destination: createDestination(), DestinationPermissions: []DrivePermission{}, PermissionsComplete: true, Name: "fixture.txt", MIME: "text/plain", Snapshot: &localstore.SnapshotRef{ID: strings.Repeat("a", 32), SHA256: strings.Repeat("b", 64), Size: 1}, Candidates: []DriveCandidate{}}
	if err := p.Validate(a, "drive.upload"); err != nil {
		t.Fatal(err)
	}
	p.Candidates = []DriveCandidate{{ID: "f1", Name: "fixture.txt", MIME: "text/plain", Version: "2", Parent: "parent1"}}
	if err := p.Validate(a, "drive.upload"); err == nil {
		t.Fatal("duplicate decision bypassed")
	}
	p.ReviewHash, _ = p.DuplicateReviewHash(a, "drive.upload")
	p.DuplicateDecision = true
	p.DuplicateDecisionStatement = "I approve a separate synthetic file"
	if err := p.Validate(a, "drive.upload"); err != nil {
		t.Fatal(err)
	}
	p.Name = "changed.txt"
	if err := p.Validate(a, "drive.upload"); err == nil {
		t.Fatal("changed name accepted")
	}
	p.Name = "fixture.txt"
	p.Snapshot.Size = 2
	if err := p.Validate(a, "drive.upload"); err == nil {
		t.Fatal("changed snapshot accepted")
	}
	p.Snapshot.Size = 1
	if err := p.Validate(accounts.Account{Name: "other", Email: "other@example.test"}, "drive.upload"); err == nil {
		t.Fatal("account drift accepted")
	}
}
func TestDriveCreateRejectsUnsortedAndChangedCandidateData(t *testing.T) {
	a := accounts.Account{Name: "personal", Email: "person@example.test"}
	p := DriveCreatePlan{Destination: createDestination(), DestinationPermissions: []DrivePermission{}, PermissionsComplete: true, Name: "fixture", MIME: driveFolderMIME, Candidates: []DriveCandidate{{ID: "z", Name: "fixture", MIME: "text/plain", Version: "1", Parent: "parent1"}, {ID: "a", Name: "fixture", MIME: "text/plain", Version: "1", Parent: "parent1"}}, DuplicateDecision: true, DuplicateDecisionStatement: "Create a separate synthetic folder"}
	p.ReviewHash, _ = p.DuplicateReviewHash(a, "drive.mkdir")
	if err := p.Validate(a, "drive.mkdir"); err == nil {
		t.Fatal("unstable candidate ordering accepted")
	}
	p.Candidates[0], p.Candidates[1] = p.Candidates[1], p.Candidates[0]
	p.ReviewHash, _ = p.DuplicateReviewHash(a, "drive.mkdir")
	if err := p.Validate(a, "drive.mkdir"); err != nil {
		t.Fatal(err)
	}
	p.Candidates[0].Version = "2"
	if err := p.Validate(a, "drive.mkdir"); err == nil {
		t.Fatal("changed duplicate set accepted")
	}
}
func TestDriveCreateIncompleteAndWorkspaceConversionFailClosed(t *testing.T) {
	a := accounts.Account{Name: "personal", Email: "person@example.test"}
	p := DriveCreatePlan{Destination: createDestination(), DestinationPermissions: []DrivePermission{}, PermissionsComplete: true, Name: "fixture", MIME: driveFolderMIME, Candidates: []DriveCandidate{}, Incomplete: true}
	if err := p.Validate(a, "drive.mkdir"); err == nil {
		t.Fatal("partial duplicate search accepted")
	}
	p.ReviewHash, _ = p.DuplicateReviewHash(a, "drive.mkdir")
	p.DuplicateDecision = true
	p.DuplicateDecisionStatement = "Create a separate synthetic folder"
	if err := p.Validate(a, "drive.mkdir"); err != nil {
		t.Fatal(err)
	}
	p.Snapshot = &localstore.SnapshotRef{ID: strings.Repeat("a", 32), SHA256: strings.Repeat("b", 64), Size: 1}
	if err := p.Validate(a, "drive.upload"); err == nil {
		t.Fatal("Workspace conversion accepted")
	}
}
