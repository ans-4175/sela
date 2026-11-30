//go:build darwin || linux

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/googleapi"
	"github.com/ans-4175/sela/internal/plans"
)

type driveRT func(*http.Request) (*http.Response, error)

func (f driveRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func driveReply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}
func TestDrivePreviewApprovalLedgerAndSingleAttempt(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			a, out, _ := fixture(t)
			ctx := context.Background()
			acct := accounts.Account{Name: "personal", Email: "person@example.test"}
			name := "old"
			version := 1
			patches := 0
			c, _ := googleapi.NewWithHTTP(ctx, &http.Client{Transport: driveRT(func(r *http.Request) (*http.Response, error) {
				switch {
				case r.Method == "GET" && r.URL.Path == "/drive/v3/files/id1":
					return driveReply(200, fmt.Sprintf(`{"id":"id1","name":"%s","mimeType":"text/plain","version":"%d","parents":["p1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canRename":true}}`, name, version)), nil
				case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1":
					return driveReply(200, `{"id":"p1","name":"parent","mimeType":"application/vnd.google-apps.folder","version":"2","trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{}}`), nil
				case r.Method == "PATCH" && r.URL.Path == "/drive/v3/files/id1":
					patches++
					if fail {
						return driveReply(503, `{"error":"SYNTHETIC_SECRET"}`), nil
					}
					name = "new"
					version = 2
					return driveReply(200, `{"id":"id1"}`), nil
				default:
					t.Fatal("unexpected API call", r.Method, r.URL.Path)
					return nil, nil
				}
			})})
			if err := a.drivePreviewWithClient(ctx, acct, "rename", actions.DriveWriteInput{ID: "id1", Name: "new"}, c); err != nil {
				t.Fatal(err)
			}
			var preview struct {
				Plan plans.Plan `json:"plan"`
			}
			if err := json.Unmarshal(out.Bytes(), &preview); err != nil {
				t.Fatal(err)
			}
			store, err := a.planStore()
			if err != nil {
				t.Fatal(err)
			}
			perform := func(p plans.Plan) (json.RawMessage, error) { return c.DrivePerformChange(ctx, p) }
			if _, err = store.Execute(ctx, preview.Plan.Scope.ID, acct, perform); err == nil || patches != 0 {
				t.Fatal("unapproved mutation")
			}
			const request = "Rename file id1 to new in my personal Drive"
			if err = store.Approve(ctx, preview.Plan.Scope.ID, acct, plans.ChatApproval{PlanHash: preview.Plan.Hash, UserStatement: request}); err != nil {
				t.Fatal(err)
			}
			result, err := store.Execute(ctx, preview.Plan.Scope.ID, acct, perform)
			if result.Approval == nil || result.Approval.UserStatement != request {
				t.Fatal("original request not retained")
			}
			if patches != 1 || fail && (err == nil || result.State != "unknown" || strings.Contains(err.Error(), "SYNTHETIC_SECRET")) || !fail && (err != nil || result.State != "succeeded") {
				t.Fatal("wrong result", result.State, err, patches)
			}
			if _, err = store.Execute(ctx, preview.Plan.Scope.ID, acct, perform); err == nil || patches != 1 {
				t.Fatal("plan retried")
			}
		})
	}
}
