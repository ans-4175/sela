package actions

import "testing"

func boolp(v bool) *bool { return &v }
func driveFixture() DriveBefore {
	return DriveBefore{ID: "file1", Name: "fixture", MIME: "text/plain", Version: "12", Parents: []string{"parent1"}, Trashed: boolp(false), CanRename: boolp(true), CanMoveWithinDrive: boolp(true), CanTrash: boolp(true), Owner: "owner@example.test"}
}
func TestDriveChangeValidationFailsClosed(t *testing.T) {
	f := driveFixture()
	if err := (DriveChange{Before: f, NewName: "new"}).Validate("drive.rename"); err != nil {
		t.Fatal(err)
	}
	dst := DriveBefore{ID: "parent2", Name: "dest", MIME: driveFolderMIME, Version: "4", Trashed: boolp(false), CanAddChildren: boolp(true)}
	if err := (DriveChange{Before: f, RemoveParent: "parent1", Destination: &dst}).Validate("drive.move"); err != nil {
		t.Fatal(err)
	}
	if err := (DriveChange{Before: f}).Validate("drive.trash"); err != nil {
		t.Fatal(err)
	}
	f.Trashed = boolp(true)
	f.CanUntrash = boolp(true)
	if err := (DriveChange{Before: f}).Validate("drive.restore"); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		p      DriveChange
		action string
	}{
		{DriveChange{Before: driveFixture(), NewName: ""}, "drive.rename"},
		{DriveChange{Before: driveFixture(), NewName: "fixture"}, "drive.rename"},
		{DriveChange{Before: driveFixture(), RemoveParent: "wrong", Destination: &dst}, "drive.move"},
		{DriveChange{Before: driveFixture()}, "drive.restore"},
		{DriveChange{Before: driveFixture()}, "drive.delete"},
	}
	folder := driveFixture()
	folder.MIME = driveFolderMIME
	cases = append(cases, struct {
		p      DriveChange
		action string
	}{DriveChange{Before: folder}, "drive.trash"})
	ambiguous := driveFixture()
	ambiguous.Parents = []string{"parent1", "parent2"}
	cases = append(cases, struct {
		p      DriveChange
		action string
	}{DriveChange{Before: ambiguous, NewName: "new"}, "drive.rename"})
	noCap := driveFixture()
	noCap.CanTrash = nil
	cases = append(cases, struct {
		p      DriveChange
		action string
	}{DriveChange{Before: noCap}, "drive.trash"})
	shared := driveFixture()
	shared.DriveID = "shared1"
	cases = append(cases, struct {
		p      DriveChange
		action string
	}{DriveChange{Before: shared, NewName: "new"}, "drive.rename"})
	for _, tc := range cases {
		if err := tc.p.Validate(tc.action); err == nil {
			t.Fatal("invalid action accepted", tc.action)
		}
	}
}
