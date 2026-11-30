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

func TestDriveChangeTrashRestoreAndMoveOnePatch(t *testing.T) {
	for _, action := range []string{"drive.trash", "drive.restore", "drive.move"} {
		t.Run(action, func(t *testing.T) {
			isTrashed := action == "drive.restore"
			parent := "p1"
			patches := 0
			version := 1
			c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
				if r.Method == "PATCH" {
					patches++
					body, _ := io.ReadAll(r.Body)
					switch action {
					case "drive.trash":
						if string(body) != `{"trashed":true}` {
							t.Fatal("wrong trash body")
						}
						isTrashed = true
					case "drive.restore":
						if string(body) != `{"trashed":false}` {
							t.Fatal("wrong restore body")
						}
						isTrashed = false
					case "drive.move":
						if string(body) != "{}" || r.URL.Query().Get("removeParents") != "p1" || r.URL.Query().Get("addParents") != "p2" {
							t.Fatal("wrong move payload")
						}
						parent = "p2"
					}
					version++
					return reply(200, `{"id":"id1"}`), nil
				}
				if r.Method != "GET" {
					t.Fatal("unexpected destructive method", r.Method)
				}
				switch r.URL.Path {
				case "/drive/v3/files/id1":
					return reply(200, fmt.Sprintf(`{"id":"id1","name":"fixture","mimeType":"text/plain","version":"%d","parents":["%s"],"trashed":%t,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canTrash":true,"canUntrash":true,"canMoveItemWithinDrive":true}}`, version, parent, isTrashed)), nil
				case "/drive/v3/files/p1":
					return reply(200, `{"id":"p1","name":"source","mimeType":"application/vnd.google-apps.folder","version":"2","trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{}}`), nil
				case "/drive/v3/files/p2":
					return reply(200, `{"id":"p2","name":"dest","mimeType":"application/vnd.google-apps.folder","version":"2","trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canAddChildren":true}}`), nil
				case "/drive/v3/files/id1/permissions", "/drive/v3/files/p1/permissions", "/drive/v3/files/p2/permissions":
					return reply(200, `{"permissions":[]}`), nil
				default:
					t.Fatal("unexpected read path", r.URL.Path)
					return nil, nil
				}
			})})
			before, err := c.DriveChangeMetadata(context.Background(), "id1")
			if err != nil {
				t.Fatal(err)
			}
			source, err := c.DriveChangeMetadata(context.Background(), "p1")
			if err != nil {
				t.Fatal(err)
			}
			change := actions.DriveChange{Before: before, SourceParent: &source}
			if action == "drive.move" {
				dest, err := c.DriveChangeMetadata(context.Background(), "p2")
				if err != nil {
					t.Fatal(err)
				}
				change.Destination = &dest
				change.RemoveParent = "p1"
				change.TargetPermissions = []actions.DrivePermission{}
				change.SourcePermissions = []actions.DrivePermission{}
				change.DestinationPermissions = []actions.DrivePermission{}
				change.PermissionsComplete = true
			}
			plan := consumedDrivePlan(t, accounts.Account{Name: "personal", Email: "person@example.test"}, action, change)
			if _, err := c.DrivePerformChange(context.Background(), plan); err != nil || patches != 1 {
				t.Fatal(err, patches)
			}
		})
	}
}
