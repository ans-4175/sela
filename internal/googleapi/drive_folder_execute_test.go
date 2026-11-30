package googleapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
)

func TestFolderTrashOnePatchDriftAndReadback(t *testing.T) {
	for _, scenario := range []string{"success", "drift", "readback-failure"} {
		t.Run(scenario, func(t *testing.T) {
			patched := false
			writes := 0
			lists := 0
			c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
				switch {
				case r.Method == "GET" && r.URL.Path == "/drive/v3/files/root1":
					trash := "false"
					if patched {
						trash = "true"
					}
					return reply(200, `{"id":"root1","name":"folder","mimeType":"application/vnd.google-apps.folder","version":"1","parents":["p1"],"trashed":`+trash+`,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canTrash":true}}`), nil
				case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1":
					return reply(200, `{"id":"p1","name":"parent","mimeType":"application/vnd.google-apps.folder","version":"1","trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{}}`), nil
				case r.Method == "GET" && r.URL.Path == "/drive/v3/files":
					lists++
					f := treeFile("a", "root1", "text/plain")
					if scenario == "drift" && lists > 1 {
						f["name"] = "changed"
					}
					return treeReply(map[string]any{"files": []any{f}}), nil
				case r.Method == "GET" && r.URL.Path == "/drive/v3/files/a":
					if scenario == "readback-failure" {
						return reply(503, `{}`), nil
					}
					return reply(200, `{"id":"a","name":"a","mimeType":"text/plain","version":"2","parents":["root1"],"trashed":true,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{}}`), nil
				case r.Method == "PATCH" && r.URL.Path == "/drive/v3/files/root1":
					b, _ := io.ReadAll(r.Body)
					if string(b) != `{"trashed":true}` {
						t.Fatal("unsafe mutation payload", string(b))
					}
					writes++
					patched = true
					return reply(200, `{"id":"root1"}`), nil
				default:
					t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
					return nil, nil
				}
			})})
			ctx := context.Background()
			before, err := c.DriveChangeMetadata(ctx, "root1")
			if err != nil {
				t.Fatal(err)
			}
			parent, err := c.DriveChangeMetadata(ctx, "p1")
			if err != nil {
				t.Fatal(err)
			}
			contents, err := c.DriveFolderContents(ctx, "root1")
			if err != nil {
				t.Fatal(err)
			}
			plan := consumedDrivePlan(t, accounts.Account{Name: "personal", Email: "person@example.test"}, "drive.trash", actions.DriveChange{Before: before, SourceParent: &parent, FolderContents: &contents})
			result, err := c.DrivePerformChange(ctx, plan)
			switch scenario {
			case "success":
				var v map[string]any
				if err != nil || writes != 1 || json.Unmarshal(result, &v) != nil || v["readback_verified"] != true {
					t.Fatal(string(result), err, writes)
				}
			case "drift":
				if err == nil || writes != 0 {
					t.Fatal("drift not blocked", err, writes)
				}
			default:
				if err == nil || writes != 1 || !strings.Contains(string(result), "change_response_received") {
					t.Fatal("readback not unknown", string(result), err, writes)
				}
			}
		})
	}
}
