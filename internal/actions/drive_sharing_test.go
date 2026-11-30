package actions

import "testing"

func shareBase() DriveShareChange {
	f := driveFixture()
	f.CanShare = boolp(true)
	parent := &DriveBefore{ID: "parent1", Name: "parent", MIME: driveFolderMIME, Version: "5", Trashed: boolp(false)}
	return DriveShareChange{Before: f, SourceParent: parent, Permissions: []DrivePermission{}, PermissionsComplete: true, ParentPermissions: []DrivePermission{}, ParentPermissionsComplete: true}
}
func TestDriveShareGrantExplicitAndDuplicateSafe(t *testing.T) {
	p := shareBase()
	p.PrincipalType = "user"
	p.PrincipalEmail = "person@example.test"
	p.Role = "reader"
	p.Notify = boolp(false)
	if err := p.Validate("drive.share-grant"); err != nil {
		t.Fatal(err)
	}
	p.Permissions = []DrivePermission{{ID: "p1", Type: "user", Email: "PERSON@example.test", Role: "reader"}}
	if err := p.Validate("drive.share-grant"); err == nil {
		t.Fatal("duplicate principal accepted")
	}
	p.Permissions[0].Email = ""
	if err := p.Validate("drive.share-grant"); err == nil {
		t.Fatal("hidden principal accepted")
	}
	p.Permissions = []DrivePermission{}
	p.PrincipalType = "anyone"
	p.PrincipalEmail = ""
	p.Notify = nil
	p.AllowFileDiscovery = boolp(false)
	p.LinkApprovalRequired = true
	p.LinkApprovalStatement = "I approve link access for this exact file"
	if err := p.Validate("drive.share-grant"); err != nil {
		t.Fatal(err)
	}
	p.LinkApprovalRequired = false
	if err := p.Validate("drive.share-grant"); err == nil {
		t.Fatal("link review bypassed")
	}
	p.LinkApprovalRequired = true
	p.AllowFileDiscovery = boolp(true)
	if err := p.Validate("drive.share-grant"); err == nil {
		t.Fatal("public indexing enabled")
	}
}
func TestDrivePermissionChangesFailClosed(t *testing.T) {
	p := shareBase()
	p.Permissions = []DrivePermission{{ID: "p1", Type: "user", Email: "person@example.test", Role: "reader", DetailRole: "reader", Inherited: boolp(false)}}
	p.PermissionID = "p1"
	p.Role = "writer"
	if err := p.Validate("drive.share-role"); err != nil {
		t.Fatal(err)
	}
	p.Permissions[0].Inherited = nil
	if err := p.Validate("drive.share-role"); err == nil {
		t.Fatal("unknown inheritance accepted")
	}
	p.Permissions[0].Inherited = boolp(true)
	if err := p.Validate("drive.share-role"); err == nil {
		t.Fatal("inherited permission accepted")
	}
	p.Permissions[0].Inherited = boolp(false)
	p.Permissions[0].Role = "owner"
	if err := p.Validate("drive.share-role"); err == nil {
		t.Fatal("owner modified")
	}
	p.Permissions[0].Role = "organizer"
	if err := p.Validate("drive.share-role"); err == nil {
		t.Fatal("unsupported privileged permission modified")
	}
	p.Permissions[0].Role = "reader"
	p.Role = "owner"
	if err := p.Validate("drive.share-role"); err == nil {
		t.Fatal("ownership transfer accepted")
	}
	p.Role = ""
	p.PermissionsComplete = false
	if err := p.Validate("drive.share-revoke"); err == nil {
		t.Fatal("partial permission view accepted")
	}
	p.PermissionsComplete = true
	p.Before.MIME = driveFolderMIME
	if err := p.Validate("drive.share-revoke"); err == nil {
		t.Fatal("folder descendant impact ignored")
	}
}
