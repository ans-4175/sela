//go:build darwin || linux

package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/auth"
	"github.com/ans-4175/sela/internal/localstore"
	"golang.org/x/oauth2/google"
	people "google.golang.org/api/people/v1"
)

func TestContactsOptInAndDiscovery(t *testing.T) {
	a, _, store := fixture(t)
	ctx := context.Background()
	acct := accounts.Account{Name: "personal", Email: "person@example.test"}
	if err := accounts.Add(ctx, a.RegistryPath, acct); err != nil {
		t.Fatal(err)
	}
	cfg := json.RawMessage(`{"installed":{"client_id":"synthetic.apps.googleusercontent.com","client_secret":"SYNTHETIC_SECRET","auth_uri":"` + google.Endpoint.AuthURL + `","token_uri":"` + google.Endpoint.TokenURL + `","redirect_uris":["http://localhost"]}}`)
	path := filepath.Join(filepath.Dir(a.RegistryPath), "connections", "personal.json")
	if err := localstore.Write(path, Connection{Ready: true, Client: cfg, CalendarFreeBusy: true}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"contacts", "search", "--account", "personal", "--query", "Ann"}, {"contacts", "get", "--account", "personal", "--id", "people/c1"}} {
		if err := a.Run(ctx, args); err == nil || !strings.Contains(err.Error(), "--contacts") {
			t.Fatal(args, err)
		}
	}
	if store.calls != 0 {
		t.Fatal("contacts gate opened credentials")
	}
	conn, c, err := a.connection(acct)
	if err != nil || conn.Contacts || !conn.CalendarFreeBusy || strings.Contains(strings.Join(c.Scopes, " "), auth.ContactsScope) {
		t.Fatal("legacy connection widened", err)
	}
	conn.Contacts = true
	if err = localstore.Write(path, conn); err != nil {
		t.Fatal(err)
	}
	_, c, err = a.connection(acct)
	if err != nil || !strings.Contains(strings.Join(c.Scopes, " "), auth.ContactsScope) || !strings.Contains(strings.Join(c.Scopes, " "), auth.CalendarFreeBusyScope) {
		t.Fatal("opt-ins not preserved", err)
	}
	if err = a.Run(ctx, []string{"--skill", "contacts"}); err != nil {
		t.Fatal("skill not discoverable", err)
	}
}

type fakeContacts struct {
	candidates []*people.Person
	before     *people.Person
}

func (f fakeContacts) SearchContacts(context.Context, string, int64) ([]*people.Person, error) {
	return f.candidates, nil
}
func (f fakeContacts) Contact(context.Context, string, string) (*people.Person, error) {
	return f.before, nil
}
func (f fakeContacts) DuplicateCandidates(context.Context, actions.ContactFields) ([]*people.Person, error) {
	return f.candidates, nil
}

func TestContactPreviewDuplicateGateAndSingletons(t *testing.T) {
	a, out, _ := fixture(t)
	ctx := context.Background()
	acct := accounts.Account{Name: "personal", Email: "person@example.test"}
	input := actions.ContactInput{Fields: actions.ContactFields{Name: &actions.ContactName{Given: "Ann"}}}
	fake := fakeContacts{candidates: []*people.Person{{ResourceName: "people/c1"}}}
	if err := a.contactsWithClient(ctx, acct, fake, "preview", "", "", "create", input, 20, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"plan_created": false`) {
		t.Fatal("duplicate gate did not stop", out.String())
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(a.RegistryPath), "plans")); !os.IsNotExist(err) {
		t.Fatal("plan persisted before duplicate decision")
	}
	var review struct {
		Hash string `json:"duplicate_review_hash"`
	}
	if json.Unmarshal(out.Bytes(), &review) != nil || len(review.Hash) != 64 {
		t.Fatal("missing review binding")
	}
	out.Reset()
	changed := fakeContacts{candidates: []*people.Person{{ResourceName: "people/c2"}}}
	if err := a.contactsWithClient(ctx, acct, changed, "preview", "", "", "create", input, 20, review.Hash); err != nil || !strings.Contains(out.String(), `"plan_created": false`) {
		t.Fatal("changed candidate bypassed decision", err)
	}
	out.Reset()
	if err := a.contactsWithClient(ctx, acct, fake, "preview", "", "", "create", input, 20, review.Hash); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"duplicate_decision": true`) || !strings.Contains(out.String(), `"prepared"`) {
		t.Fatal("decision not bound in plan", out.String())
	}
	for _, bad := range []*people.Person{{Names: []*people.Name{{}, {}}}, {Biographies: []*people.Biography{{}, {}}}} {
		name := &actions.ContactName{Given: "A"}
		note := "x"
		update := actions.ContactInput{ResourceName: "people/c1", Fields: actions.ContactFields{Name: name, Notes: &note}}
		if err := a.contactsWithClient(ctx, acct, fakeContacts{before: bad}, "preview", "", "", "update", update, 20, ""); err == nil || !strings.Contains(err.Error(), "singleton") {
			t.Fatal("singleton violation accepted", err)
		}
	}
}

func TestContactsInvalidInputDoesNotReachCredentials(t *testing.T) {
	a, _, store := fixture(t)
	for _, args := range [][]string{{"contacts", "search", "--account", "missing", "--query", ""}, {"contacts", "search", "--account", "missing", "--query", "X", "--limit", "31"}, {"contacts", "get", "--account", "missing", "--id", "../bad"}} {
		if err := a.Run(context.Background(), args); err == nil || strings.Contains(err.Error(), "account alias") {
			t.Fatal(args, err)
		}
	}
	if store.calls != 0 {
		t.Fatal("invalid input reached credentials")
	}
	if _, err := os.Stat(filepath.Dir(a.RegistryPath)); !os.IsNotExist(err) {
		t.Fatal("invalid contact read created state")
	}
}
