//go:build darwin || linux

package cli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/auth"
	"github.com/ans-4175/sela/internal/localstore"
	"golang.org/x/oauth2/google"
)

func TestDriveWriteRequiresFreshConsentBeforeClientRead(t *testing.T) {
	a, _, store := fixture(t)
	ctx := context.Background()
	acct := accounts.Account{Name: "personal", Email: "person@example.test"}
	if err := accounts.Add(ctx, a.RegistryPath, acct); err != nil {
		t.Fatal(err)
	}
	err := a.Run(ctx, []string{"auth", "login", "--account", "personal", "--profile", "gmail-calendar-read", "--drive-write"})
	if err == nil || !strings.Contains(err.Error(), "--reauth") || store.calls != 0 {
		t.Fatal("write scope did not require fresh consent", err)
	}
}
func TestDriveRequiresOptInAndPreservesOtherScopes(t *testing.T) {
	a, _, store := fixture(t)
	ctx := context.Background()
	acct := accounts.Account{Name: "personal", Email: "person@example.test"}
	if err := accounts.Add(ctx, a.RegistryPath, acct); err != nil {
		t.Fatal(err)
	}
	cfg := json.RawMessage(`{"installed":{"client_id":"synthetic.apps.googleusercontent.com","client_secret":"SYNTHETIC_SECRET","auth_uri":"` + google.Endpoint.AuthURL + `","token_uri":"` + google.Endpoint.TokenURL + `","redirect_uris":["http://localhost"]}}`)
	path := filepath.Join(filepath.Dir(a.RegistryPath), "connections", "personal.json")
	conn := Connection{Ready: true, Client: cfg, CalendarWrite: true, MailModify: true, CalendarFreeBusy: true, Contacts: true}
	if err := localstore.Write(path, conn); err != nil {
		t.Fatal(err)
	}
	if err := a.Run(ctx, []string{"drive", "search", "--account", "personal", "--query", "invoice"}); err == nil || !strings.Contains(err.Error(), "--drive-readonly") {
		t.Fatal("missing scope gate", err)
	}
	if store.calls != 0 {
		t.Fatal("read credentials without Drive opt-in")
	}
	conn.DriveReadonly = true
	if err := localstore.Write(path, conn); err != nil {
		t.Fatal(err)
	}
	_, c, err := a.connection(acct)
	if err != nil {
		t.Fatal(err)
	}
	scopes := strings.Join(c.Scopes, " ")
	for _, s := range []string{auth.DriveReadonlyScope, auth.ContactsScope, auth.CalendarFreeBusyScope, auth.MailModifyScope} {
		if !strings.Contains(scopes, s) {
			t.Fatal("lost scope", s)
		}
	}
}
func TestDriveWriteConnectionRequiresReadEntitlementAndPreservesScopes(t *testing.T) {
	a, _, _ := fixture(t)
	acct := accounts.Account{Name: "personal", Email: "person@example.test"}
	cfg := json.RawMessage(`{"installed":{"client_id":"synthetic.apps.googleusercontent.com","client_secret":"SYNTHETIC_SECRET","auth_uri":"` + google.Endpoint.AuthURL + `","token_uri":"` + google.Endpoint.TokenURL + `","redirect_uris":["http://localhost"]}}`)
	path := filepath.Join(filepath.Dir(a.RegistryPath), "connections", "personal.json")
	conn := Connection{Ready: true, Client: cfg, Contacts: true, CalendarFreeBusy: true, DriveWrite: true}
	if err := localstore.Write(path, conn); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.connection(acct); err == nil {
		t.Fatal("invalid inconsistent connection accepted")
	}
	conn.DriveReadonly = true
	if err := localstore.Write(path, conn); err != nil {
		t.Fatal(err)
	}
	_, config, err := a.connection(acct)
	if err != nil {
		t.Fatal(err)
	}
	scopes := " " + strings.Join(config.Scopes, " ") + " "
	if !strings.Contains(scopes, " "+auth.DriveWriteScope+" ") || strings.Contains(scopes, " "+auth.DriveReadonlyScope+" ") || !strings.Contains(scopes, auth.ContactsScope) || !strings.Contains(scopes, auth.CalendarFreeBusyScope) {
		t.Fatal("incorrect requested scopes")
	}
}
func TestDriveInvalidInputBeforeCredentials(t *testing.T) {
	a, _, store := fixture(t)
	for _, args := range [][]string{{"drive", "get", "--account", "missing", "--id", "../bad"}, {"drive", "read", "--account", "missing", "--id", "id1", "--format", "pdf"}, {"drive", "search", "--account", "missing", "--query", "x\ny"}, {"drive", "audit", "--account", "missing", "--limit", "201"}, {"drive", "read", "--account", "missing", "--id", "id1", "--out", "relative"}} {
		if err := a.Run(context.Background(), args); err == nil || strings.Contains(err.Error(), "account alias") {
			t.Fatal("invalid input reached account", args, err)
		}
	}
	if store.calls != 0 {
		t.Fatal("invalid input reached credentials")
	}
}
