package googleapi

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
)

func TestDriveLinkGrantUsesNonDiscoverableExplicitPermission(t *testing.T) {
	granted := false
	writes := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/id1":
			return reply(200, `{"id":"id1","name":"fixture","mimeType":"text/plain","version":"12","parents":["p1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canShare":true}}`), nil
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1":
			return reply(200, `{"id":"p1","name":"parent","mimeType":"application/vnd.google-apps.folder","version":"2","trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{}}`), nil
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1/permissions":
			return reply(200, `{"permissions":[]}`), nil
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/id1/permissions":
			if granted {
				return reply(200, `{"permissions":[{"id":"anyone1","type":"anyone","role":"reader","allowFileDiscovery":false,"permissionDetails":[{"permissionType":"file","inherited":false,"role":"reader"}]}]}`), nil
			}
			return reply(200, `{"permissions":[]}`), nil
		case r.Method == "POST" && r.URL.Path == "/drive/v3/files/id1/permissions":
			writes++
			b, _ := io.ReadAll(r.Body)
			if string(b) != `{"allowFileDiscovery":false,"role":"reader","type":"anyone"}` || r.URL.Query().Has("sendNotificationEmail") || r.URL.Query().Has("transferOwnership") {
				t.Fatal("unsafe link permission")
			}
			granted = true
			return reply(200, `{"id":"anyone1"}`), nil
		default:
			t.Fatal("unexpected request", r.Method, r.URL.Path)
			return nil, nil
		}
	})})
	before, err := c.DriveChangeMetadata(context.Background(), "id1")
	if err != nil {
		t.Fatal(err)
	}
	parent, err := c.DriveChangeMetadata(context.Background(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	no := false
	change := actions.DriveShareChange{Before: before, SourceParent: &parent, Permissions: []actions.DrivePermission{}, PermissionsComplete: true, ParentPermissions: []actions.DrivePermission{}, ParentPermissionsComplete: true, PrincipalType: "anyone", Role: "reader", AllowFileDiscovery: &no, LinkApprovalRequired: true, LinkApprovalStatement: "I approve anyone with this link reading this exact file"}
	plan := consumedDrivePlan(t, accounts.Account{Name: "personal", Email: "person@example.test"}, "drive.share-grant", change)
	if _, err = c.DrivePerformShare(context.Background(), plan); err != nil || writes != 1 {
		t.Fatal(err, writes)
	}
}
