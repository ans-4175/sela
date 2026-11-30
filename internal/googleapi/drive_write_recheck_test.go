package googleapi

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/ans-4175/sela/internal/actions"
)

func TestDriveShareRecheckRejectsPermissionDriftWithoutWrite(t *testing.T) {
	role := "reader"
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" {
			t.Fatal("unexpected write")
		}
		if r.URL.Path == "/drive/v3/files/id1" {
			return reply(200, `{"id":"id1","name":"fixture","mimeType":"text/plain","version":"12","parents":["p1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canShare":true}}`), nil
		}
		if r.URL.Path == "/drive/v3/files/p1" {
			return reply(200, `{"id":"p1","name":"parent","mimeType":"application/vnd.google-apps.folder","version":"2","trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{}}`), nil
		}
		if r.URL.Path == "/drive/v3/files/p1/permissions" {
			return reply(200, `{"permissions":[]}`), nil
		}
		if r.URL.Path == "/drive/v3/files/id1/permissions" {
			return reply(200, fmt.Sprintf(`{"permissions":[{"id":"p1","type":"user","emailAddress":"person@example.test","role":"%s","permissionDetails":[{"permissionType":"file","inherited":false,"role":"%s"}]}]}`, role, role)), nil
		}
		t.Fatal("unexpected path", r.URL.Path)
		return nil, nil
	})})
	before, err := c.DriveChangeMetadata(context.Background(), "id1")
	if err != nil {
		t.Fatal(err)
	}
	perms, err := c.DrivePermissionsSnapshot(context.Background(), "id1")
	if err != nil {
		t.Fatal(err)
	}
	parent, err := c.DriveChangeMetadata(context.Background(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	p := actions.DriveShareChange{Before: before, SourceParent: &parent, Permissions: perms, PermissionsComplete: true, ParentPermissions: []actions.DrivePermission{}, ParentPermissionsComplete: true, PermissionID: "p1", Role: "writer"}
	if err = c.DriveShareRecheck(context.Background(), "drive.share-role", p); err != nil {
		t.Fatal(err)
	}
	role = "commenter"
	if err = c.DriveShareRecheck(context.Background(), "drive.share-role", p); err == nil {
		t.Fatal("permission drift accepted")
	}
	if calls != 11 {
		t.Fatal("unexpected calls", calls)
	}
}
func TestDriveChangeRecheckRejectsDriftWithoutWrite(t *testing.T) {
	version := "12"
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" {
			t.Fatal("unexpected write")
		}
		if r.URL.Path == "/drive/v3/files/p1" {
			return reply(200, `{"id":"p1","name":"parent","mimeType":"application/vnd.google-apps.folder","version":"2","trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{}}`), nil
		}
		return reply(200, fmt.Sprintf(`{"id":"id1","name":"fixture","mimeType":"text/plain","version":"%s","parents":["p1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canRename":true}}`, version)), nil
	})})
	before, err := c.DriveChangeMetadata(context.Background(), "id1")
	if err != nil {
		t.Fatal(err)
	}
	parent, err := c.DriveChangeMetadata(context.Background(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	p := actions.DriveChange{Before: before, SourceParent: &parent, NewName: "new"}
	if err = c.DriveChangeRecheck(context.Background(), "drive.rename", p); err != nil {
		t.Fatal(err)
	}
	version = "13"
	if err = c.DriveChangeRecheck(context.Background(), "drive.rename", p); err == nil {
		t.Fatal("drift accepted")
	}
	if calls != 5 {
		t.Fatal("unexpected calls", calls)
	}
	if err = c.DriveChangeRecheck(context.Background(), "drive.delete", p); err == nil || calls != 5 {
		t.Fatal("unsupported action caused call")
	}
}
