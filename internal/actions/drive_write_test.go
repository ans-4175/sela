package actions

import (
	"encoding/json"
	"testing"
)

func boolp(v bool) *bool { return &v }
func driveFixture() DriveBefore {
	return DriveBefore{ID: "file1", Name: "fixture", MIME: "text/plain", Version: "12", Parents: []string{"parent1"}, Trashed: boolp(false), CanRename: boolp(true), CanMoveWithinDrive: boolp(true), CanTrash: boolp(true), Owner: "owner@example.test"}
}
func TestDriveChangeValidationFailsClosed(t *testing.T) {
	f := driveFixture()
	parent := &DriveBefore{ID: "parent1", Name: "parent", MIME: driveFolderMIME, Version: "5", Trashed: boolp(false)}
	if err := (DriveChange{Before: f, SourceParent: parent, NewName: "new"}).Validate("drive.rename"); err != nil {
		t.Fatal(err)
	}
	dst := DriveBefore{ID: "parent2", Name: "dest", MIME: driveFolderMIME, Version: "4", Trashed: boolp(false), CanAddChildren: boolp(true)}
	move := DriveChange{Before: f, SourceParent: parent, RemoveParent: "parent1", Destination: &dst, TargetPermissions: []DrivePermission{}, SourcePermissions: []DrivePermission{}, DestinationPermissions: []DrivePermission{}, PermissionsComplete: true}
	b, _ := json.Marshal(move)
	var roundtrip DriveChange
	if err := json.Unmarshal(b, &roundtrip); err != nil {
		t.Fatal(err)
	}
	if err := roundtrip.Validate("drive.move"); err != nil {
		t.Fatal(err)
	}
	if err := (DriveChange{Before: f, SourceParent: parent}).Validate("drive.trash"); err != nil {
		t.Fatal(err)
	}
	f.Trashed = boolp(true)
	f.CanUntrash = boolp(true)
	if err := (DriveChange{Before: f, SourceParent: parent}).Validate("drive.restore"); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		p      DriveChange
		action string
	}{
		{DriveChange{Before: driveFixture(), SourceParent: parent, NewName: ""}, "drive.rename"},
		{DriveChange{Before: driveFixture(), SourceParent: parent, NewName: "fixture"}, "drive.rename"},
		{DriveChange{Before: driveFixture(), SourceParent: parent, RemoveParent: "wrong", Destination: &dst, TargetPermissions: []DrivePermission{}, SourcePermissions: []DrivePermission{}, DestinationPermissions: []DrivePermission{}, PermissionsComplete: true}, "drive.move"},
		{DriveChange{Before: driveFixture(), SourceParent: parent}, "drive.restore"},
		{DriveChange{Before: driveFixture(), SourceParent: parent}, "drive.delete"},
	}
	folder := driveFixture()
	folder.MIME = driveFolderMIME
	cases = append(cases, struct {
		p      DriveChange
		action string
	}{DriveChange{Before: folder, SourceParent: parent}, "drive.trash"})
	ambiguous := driveFixture()
	ambiguous.Parents = []string{"parent1", "parent2"}
	cases = append(cases, struct {
		p      DriveChange
		action string
	}{DriveChange{Before: ambiguous, SourceParent: parent, NewName: "new"}, "drive.rename"})
	noCap := driveFixture()
	noCap.CanTrash = nil
	cases = append(cases, struct {
		p      DriveChange
		action string
	}{DriveChange{Before: noCap, SourceParent: parent}, "drive.trash"})
	shared := driveFixture()
	shared.DriveID = "shared1"
	cases = append(cases, struct {
		p      DriveChange
		action string
	}{DriveChange{Before: shared, SourceParent: parent, NewName: "new"}, "drive.rename"})
	for _, tc := range cases {
		if err := tc.p.Validate(tc.action); err == nil {
			t.Fatal("invalid action accepted", tc.action)
		}
	}
}
