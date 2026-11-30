package googleapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
)

func TestDriveShareRoleAndRevokeOneExactPermission(t *testing.T) {
	for _, action := range []string{"drive.share-role", "drive.share-revoke"} {
		t.Run(action, func(t *testing.T) {
			role := "reader"
			exists := true
			writes := 0
			c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
				switch {
				case r.Method == "GET" && r.URL.Path == "/drive/v3/files/id1":
					return reply(200, `{"id":"id1","name":"fixture","mimeType":"text/plain","version":"12","parents":["parent1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canShare":true}}`), nil
				case r.Method == "GET" && r.URL.Path == "/drive/v3/files/parent1":
					return reply(200, `{"id":"parent1","name":"parent","mimeType":"application/vnd.google-apps.folder","version":"3","trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{}}`), nil
				case r.Method == "GET" && r.URL.Path == "/drive/v3/files/parent1/permissions":
					return reply(200, `{"permissions":[]}`), nil
				case r.Method == "GET" && r.URL.Path == "/drive/v3/files/id1/permissions":
					if !exists {
						return reply(200, `{"permissions":[]}`), nil
					}
					return reply(200, fmt.Sprintf(`{"permissions":[{"id":"perm1","type":"user","emailAddress":"recipient@example.test","role":"%s","permissionDetails":[{"permissionType":"file","inherited":false,"role":"%s"}]}]}`, role, role)), nil
				case r.Method == "PATCH" && r.URL.Path == "/drive/v3/files/id1/permissions/perm1":
					writes++
					b, _ := io.ReadAll(r.Body)
					if action != "drive.share-role" || string(b) != `{"role":"writer"}` || r.URL.Query().Has("transferOwnership") {
						t.Fatal("wrong permission change")
					}
					role = "writer"
					return reply(200, `{"id":"perm1"}`), nil
				case r.Method == "DELETE" && r.URL.Path == "/drive/v3/files/id1/permissions/perm1":
					writes++
					if action != "drive.share-revoke" {
						t.Fatal("unexpected revoke")
					}
					exists = false
					return reply(204, ""), nil
				default:
					t.Fatal("unexpected request", r.Method, r.URL.Path)
					return nil, nil
				}
			})})
			before, err := c.DriveChangeMetadata(context.Background(), "id1")
			if err != nil {
				t.Fatal(err)
			}
			parent, err := c.DriveChangeMetadata(context.Background(), "parent1")
			if err != nil {
				t.Fatal(err)
			}
			perms, err := c.DrivePermissionsSnapshot(context.Background(), "id1")
			if err != nil {
				t.Fatal(err)
			}
			p := actions.DriveShareChange{Before: before, SourceParent: &parent, Permissions: perms, PermissionsComplete: true, ParentPermissions: []actions.DrivePermission{}, ParentPermissionsComplete: true, PermissionID: "perm1"}
			if action == "drive.share-role" {
				p.Role = "writer"
			}
			plan := consumedDrivePlan(t, accounts.Account{Name: "personal", Email: "person@example.test"}, action, p)
			if _, err = c.DrivePerformShare(context.Background(), plan); err != nil || writes != 1 {
				t.Fatal(err, writes)
			}
		})
	}
}
