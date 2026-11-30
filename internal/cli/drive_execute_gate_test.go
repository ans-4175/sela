//go:build darwin || linux

package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/localstore"
	"github.com/ans-4175/sela/internal/plans"
	"golang.org/x/oauth2/google"
)

func TestDriveExecutionGateAndTamperedSnapshotBeforeCredentials(t *testing.T) {
	a, _, creds := fixture(t)
	ctx := context.Background()
	acct := accounts.Account{Name: "personal", Email: "person@example.test"}
	if err := accounts.Add(ctx, a.RegistryPath, acct); err != nil {
		t.Fatal(err)
	}
	client := json.RawMessage(`{"installed":{"client_id":"synthetic.apps.googleusercontent.com","client_secret":"SYNTHETIC_SECRET","auth_uri":"` + google.Endpoint.AuthURL + `","token_uri":"` + google.Endpoint.TokenURL + `","redirect_uris":["http://localhost"]}}`)
	path := filepath.Join(filepath.Dir(a.RegistryPath), "connections", "personal.json")
	conn := Connection{Ready: true, Client: client, DriveReadonly: true}
	if err := localstore.Write(path, conn); err != nil {
		t.Fatal(err)
	}
	store, err := a.planStore()
	if err != nil {
		t.Fatal(err)
	}
	p, err := store.Create(ctx, acct, "drive.rename", map[string]any{"fixture": true})
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Approve(ctx, p.Scope.ID, acct, plans.ChatApproval{PlanHash: p.Hash, UserStatement: "I approve synthetic rename"}); err != nil {
		t.Fatal(err)
	}
	if err = a.Run(ctx, []string{"plan", "execute", "--account", "personal", "--id", p.Scope.ID}); err == nil || creds.calls != 0 {
		t.Fatal("scope gate failed", err)
	}
	conn.DriveWrite = true
	if err = localstore.Write(path, conn); err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(filepath.Dir(a.RegistryPath))
	src := filepath.Join(root, "source.txt")
	if err = os.WriteFile(src, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	snapshots, err := a.driveSnapshots()
	if err != nil {
		t.Fatal(err)
	}
	ref, err := snapshots.Create(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	dest := actions.DriveBefore{ID: "p1", Name: "parent", MIME: "application/vnd.google-apps.folder", Version: "1", Trashed: bp(false), CanAddChildren: bp(true), Owner: "owner@example.test"}
	payload := actions.DriveCreatePlan{Destination: dest, DestinationPermissions: []actions.DrivePermission{}, PermissionsComplete: true, Name: "file.txt", MIME: "text/plain", Snapshot: &ref, Candidates: []actions.DriveCandidate{}}
	p, err = store.Create(ctx, acct, "drive.upload", payload)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Approve(ctx, p.Scope.ID, acct, plans.ChatApproval{PlanHash: p.Hash, UserStatement: "I approve synthetic upload"}); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(snapshots.Dir, ref.ID+".bin"), []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = a.Run(ctx, []string{"plan", "execute", "--account", "personal", "--id", p.Scope.ID}); err == nil || creds.calls != 0 {
		t.Fatal("tampered snapshot reached credential access", err)
	}
	state, err := store.Load(ctx, p.Scope.ID)
	if err != nil || state.State != "approved" || state.AttemptedAt != nil {
		t.Fatal("snapshot failure consumed plan", state.State, err)
	}
}
