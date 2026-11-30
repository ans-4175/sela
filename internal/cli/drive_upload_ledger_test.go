//go:build darwin || linux

package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/googleapi"
	"github.com/ans-4175/sela/internal/plans"
)

func TestDriveUploadPreviewApprovalLeaseAndOneAttempt(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "unknown"}[fail], func(t *testing.T) {
			a, out, _ := fixture(t)
			ctx := context.Background()
			acct := accounts.Account{Name: "personal", Email: "person@example.test"}
			writes := 0
			c, _ := googleapi.NewWithHTTP(ctx, &http.Client{Transport: driveRT(func(r *http.Request) (*http.Response, error) {
				switch {
				case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1":
					return driveReply(200, `{"id":"p1","name":"folder","mimeType":"application/vnd.google-apps.folder","version":"3","parents":["root1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canAddChildren":true}}`), nil
				case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1/permissions":
					return driveReply(200, `{"permissions":[]}`), nil
				case r.Method == "GET" && r.URL.Path == "/drive/v3/files":
					return driveReply(200, `{"files":[]}`), nil
				case r.Method == "POST" && r.URL.Path == "/upload/drive/v3/files":
					writes++
					if fail {
						return driveReply(503, `{"error":"SYNTHETIC_SECRET"}`), nil
					}
					return driveReply(200, `{"id":"new1"}`), nil
				case r.Method == "GET" && r.URL.Path == "/drive/v3/files/new1":
					return driveReply(200, `{"id":"new1","name":"fixture.txt","mimeType":"text/plain","version":"1","parents":["p1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{}}`), nil
				default:
					t.Fatal("unexpected request", r.Method, r.URL.Path)
					return nil, nil
				}
			})})
			root := filepath.Dir(filepath.Dir(a.RegistryPath))
			src := filepath.Join(root, "upload.txt")
			if err := os.WriteFile(src, []byte("PRIVATE_SYNTHETIC_CONTENT"), 0600); err != nil {
				t.Fatal(err)
			}
			input := actions.DriveWriteInput{DestinationID: "p1", Name: "fixture.txt", MIME: "text/plain", SourcePath: src}
			if err := a.drivePreviewWithClient(ctx, acct, "upload", input, c); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out.String(), "PRIVATE_SYNTHETIC_CONTENT") {
				t.Fatal("preview exposed content")
			}
			var preview struct {
				Plan plans.Plan `json:"plan"`
			}
			if err := json.Unmarshal(out.Bytes(), &preview); err != nil {
				t.Fatal(err)
			}
			var payload actions.DriveCreatePlan
			if err := json.Unmarshal(preview.Plan.Scope.Payload, &payload); err != nil || payload.Snapshot == nil {
				t.Fatal("missing snapshot", err)
			}
			s, err := a.planStore()
			if err != nil {
				t.Fatal(err)
			}
			snaps, err := a.driveSnapshots()
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.Execute(ctx, preview.Plan.Scope.ID, acct, func(p plans.Plan) (json.RawMessage, error) { return c.DrivePerformCreate(ctx, p, nil) }); err == nil || writes != 0 {
				t.Fatal("unapproved upload")
			}
			if err = s.Approve(ctx, preview.Plan.Scope.ID, acct, plans.ChatApproval{PlanHash: preview.Plan.Hash, UserStatement: "I approve this exact synthetic upload"}); err != nil {
				t.Fatal(err)
			}
			lease, err := snaps.Acquire(ctx, *payload.Snapshot)
			if err != nil {
				t.Fatal(err)
			}
			defer lease.Release()
			result, err := s.Execute(ctx, preview.Plan.Scope.ID, acct, func(p plans.Plan) (json.RawMessage, error) { return c.DrivePerformCreate(ctx, p, lease.Data) })
			if writes != 1 || fail && (err == nil || result.State != "unknown" || strings.Contains(err.Error(), "SYNTHETIC_SECRET")) || !fail && (err != nil || result.State != "succeeded") {
				t.Fatal("incorrect upload outcome", result.State, err, writes)
			}
			if _, err = s.Execute(ctx, preview.Plan.Scope.ID, acct, func(p plans.Plan) (json.RawMessage, error) { return c.DrivePerformCreate(ctx, p, lease.Data) }); err == nil || writes != 1 {
				t.Fatal("upload retried")
			}
		})
	}
}
