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

func TestResumableUnknownNeverPersistsSessionOrRetries(t *testing.T) {
	a, out, _ := fixture(t)
	ctx := context.Background()
	acct := accounts.Account{Name: "personal", Email: "person@example.test"}
	posts, puts := 0, 0
	c, _ := googleapi.NewWithHTTP(ctx, &http.Client{Transport: driveRT(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1":
			return driveReply(200, `{"id":"p1","name":"folder","mimeType":"application/vnd.google-apps.folder","version":"3","parents":["root1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canAddChildren":true}}`), nil
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1/permissions":
			return driveReply(200, `{"permissions":[]}`), nil
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files":
			return driveReply(200, `{"files":[]}`), nil
		case r.Method == "POST" && r.URL.Path == "/upload/drive/v3/files":
			posts++
			res := driveReply(200, "")
			res.Header.Set("Location", "https://www.googleapis.com/upload/drive/v3/files?upload_id=UPLOAD_SESSION_SECRET")
			return res, nil
		case r.Method == "PUT" && r.URL.Path == "/upload/drive/v3/files":
			puts++
			return driveReply(503, `{"error":"UPLOAD_SESSION_SECRET"}`), nil
		default:
			t.Fatal("unexpected request", r.Method, r.URL.Path)
			return nil, nil
		}
	})})
	root := filepath.Dir(filepath.Dir(a.RegistryPath))
	src := filepath.Join(root, "large.bin")
	if err := os.WriteFile(src, []byte(strings.Repeat("x", 5_000_001)), 0600); err != nil {
		t.Fatal(err)
	}
	in := actions.DriveWriteInput{DestinationID: "p1", Name: "large.bin", MIME: "application/octet-stream", SourcePath: src}
	if err := a.drivePreviewWithClient(ctx, acct, "upload", in, c); err != nil {
		t.Fatal(err)
	}
	var preview struct {
		Plan plans.Plan `json:"plan"`
	}
	if err := json.Unmarshal(out.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	var payload actions.DriveCreatePlan
	if err := json.Unmarshal(preview.Plan.Scope.Payload, &payload); err != nil || payload.Snapshot == nil {
		t.Fatal(err)
	}
	store, err := a.planStore()
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Approve(ctx, preview.Plan.Scope.ID, acct, plans.ChatApproval{PlanHash: preview.Plan.Hash, UserStatement: "I approve this synthetic upload"}); err != nil {
		t.Fatal(err)
	}
	snapshots, err := a.driveSnapshots()
	if err != nil {
		t.Fatal(err)
	}
	lease, err := snapshots.Acquire(ctx, *payload.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	perform := func(p plans.Plan) (json.RawMessage, error) { return c.DrivePerformCreate(ctx, p, lease.Data) }
	result, err := store.Execute(ctx, preview.Plan.Scope.ID, acct, perform)
	if err == nil || result.State != "unknown" || posts != 1 || puts != 1 || strings.Contains(err.Error(), "UPLOAD_SESSION_SECRET") {
		t.Fatal("unsafe outcome", result.State, err, posts, puts)
	}
	if _, err = store.Execute(ctx, preview.Plan.Scope.ID, acct, perform); err == nil || posts != 1 || puts != 1 {
		t.Fatal("automatic retry")
	}
	ledger, err := os.ReadFile(filepath.Join(store.Dir, preview.Plan.Scope.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ledger), "UPLOAD_SESSION_SECRET") || strings.Contains(out.String(), "UPLOAD_SESSION_SECRET") {
		t.Fatal("session URL leaked to local state or output")
	}
}
