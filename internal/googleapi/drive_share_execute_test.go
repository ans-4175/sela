package googleapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
)

func TestDriveShareGrantExplicitOneAttemptAndReadback(t *testing.T) {
	granted := false
	posts := 0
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
				return reply(200, `{"permissions":[{"id":"p1","type":"user","emailAddress":"recipient@example.test","role":"reader","permissionDetails":[{"permissionType":"file","inherited":false,"role":"reader"}]}]}`), nil
			}
			return reply(200, `{"permissions":[]}`), nil
		case r.Method == "POST" && r.URL.Path == "/drive/v3/files/id1/permissions":
			if !r.Close {
				t.Fatal("permission mutation permits connection reuse")
			}
			posts++
			if r.URL.Query().Get("sendNotificationEmail") != "false" || r.URL.Query().Has("transferOwnership") {
				t.Fatal("unexpected notification or ownership option")
			}
			b, _ := io.ReadAll(r.Body)
			if string(b) != `{"emailAddress":"recipient@example.test","role":"reader","type":"user"}` {
				t.Fatal("incorrect permission payload", string(b))
			}
			granted = true
			return reply(200, `{"id":"p1"}`), nil
		default:
			t.Fatal("unexpected request", r.Method, r.URL.Path)
			return nil, nil
		}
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
	notify := false
	payload := actions.DriveShareChange{Before: before, SourceParent: &parent, Permissions: perms, PermissionsComplete: true, ParentPermissions: []actions.DrivePermission{}, ParentPermissionsComplete: true, PrincipalType: "user", PrincipalEmail: "recipient@example.test", Role: "reader", Notify: &notify}
	plan := consumedDrivePlan(t, accounts.Account{Name: "personal", Email: "person@example.test"}, "drive.share-grant", payload)
	out, err := c.DrivePerformShare(context.Background(), plan)
	if err != nil || posts != 1 || !strings.Contains(string(out), `"direct_permission_readback_verified":true`) {
		t.Fatal(string(out), err, posts)
	}
}
func TestDriveShareReadbackFailurePreservesPermissionID(t *testing.T) {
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
				return reply(503, `{"error":"SYNTHETIC_SECRET"}`), nil
			}
			return reply(200, `{"permissions":[]}`), nil
		case r.Method == "POST":
			writes++
			granted = true
			return reply(200, `{"id":"perm1"}`), nil
		default:
			t.Fatal("unexpected request")
			return nil, nil
		}
	})})
	before, _ := c.DriveChangeMetadata(context.Background(), "id1")
	parent, _ := c.DriveChangeMetadata(context.Background(), "p1")
	notify := false
	change := actions.DriveShareChange{Before: before, SourceParent: &parent, Permissions: []actions.DrivePermission{}, PermissionsComplete: true, ParentPermissions: []actions.DrivePermission{}, ParentPermissionsComplete: true, PrincipalType: "user", PrincipalEmail: "recipient@example.test", Role: "reader", Notify: &notify}
	plan := consumedDrivePlan(t, accounts.Account{Name: "personal", Email: "person@example.test"}, "drive.share-grant", change)
	receipt, err := c.DrivePerformShare(context.Background(), plan)
	if err == nil || writes != 1 || !strings.Contains(string(receipt), `"permission_id":"perm1"`) || strings.Contains(string(receipt), "SYNTHETIC_SECRET") {
		t.Fatal("unsafe receipt", string(receipt), err, writes)
	}
}
func TestDriveShareProviderFailureNeverRetriesOrLeaks(t *testing.T) {
	writes := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/id1":
			return reply(200, `{"id":"id1","name":"fixture","mimeType":"text/plain","version":"12","parents":["p1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canShare":true}}`), nil
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1":
			return reply(200, `{"id":"p1","name":"parent","mimeType":"application/vnd.google-apps.folder","version":"2","trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{}}`), nil
		case r.Method == "GET" && (r.URL.Path == "/drive/v3/files/id1/permissions" || r.URL.Path == "/drive/v3/files/p1/permissions"):
			return reply(200, `{"permissions":[]}`), nil
		case r.Method == "POST":
			writes++
			return reply(503, `{"error":"SYNTHETIC_SECRET"}`), nil
		default:
			t.Fatal("unexpected request")
			return nil, nil
		}
	})})
	before, _ := c.DriveChangeMetadata(context.Background(), "id1")
	parent, _ := c.DriveChangeMetadata(context.Background(), "p1")
	notify := false
	p := actions.DriveShareChange{Before: before, SourceParent: &parent, Permissions: []actions.DrivePermission{}, PermissionsComplete: true, ParentPermissions: []actions.DrivePermission{}, ParentPermissionsComplete: true, PrincipalType: "user", PrincipalEmail: "recipient@example.test", Role: "reader", Notify: &notify}
	plan := consumedDrivePlan(t, accounts.Account{Name: "personal", Email: "person@example.test"}, "drive.share-grant", p)
	_, err := c.DrivePerformShare(context.Background(), plan)
	if err == nil || writes != 1 || strings.Contains(err.Error(), "SYNTHETIC_SECRET") {
		t.Fatal("unsafe provider failure", err, writes)
	}
}
func TestDriveShareGrantRequiresExactLinkDecision(t *testing.T) {
	f := actions.DriveBefore{ID: "id1", Name: "fixture", MIME: "text/plain", Version: "1", Parents: []string{"p1"}, Owner: "owner@example.test"}
	no := false
	yes := true
	f.Trashed = &no
	f.CanShare = &yes
	parent := actions.DriveBefore{ID: "p1", Name: "parent", MIME: "application/vnd.google-apps.folder", Version: "1", Trashed: &no}
	payload := actions.DriveShareChange{Before: f, SourceParent: &parent, Permissions: []actions.DrivePermission{}, PermissionsComplete: true, ParentPermissions: []actions.DrivePermission{}, ParentPermissionsComplete: true, PrincipalType: "anyone", Role: "reader", AllowFileDiscovery: &no, LinkApprovalRequired: true}
	p := consumedDrivePlan(t, accounts.Account{Name: "personal", Email: "person@example.test"}, "drive.share-grant", payload)
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("unapproved link reached network")
		return nil, nil
	})})
	if _, err := c.DrivePerformShare(context.Background(), p); err == nil {
		t.Fatal("missing link statement accepted")
	}
}
