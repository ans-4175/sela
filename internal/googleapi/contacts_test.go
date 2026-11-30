package googleapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/plans"
	people "google.golang.org/api/people/v1"
)

func TestContactSearchWarmupAndNoNotes(t *testing.T) {
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != "/v1/people:searchContacts" || strings.Contains(r.URL.Query().Get("readMask"), "biographies") {
			t.Error("invalid path or private notes in search", r.URL.Path)
		}
		q := r.URL.Query().Get("query")
		if calls == 1 && q != "" || calls == 2 && q != "ann" {
			t.Error("incorrect warmup/search sequence", q)
		}
		return reply(200, `{"results":[{"person":{"resourceName":"people/c1","names":[{"givenName":"Ann"}],"biographies":[{"value":"PRIVATE_NOTE"}]}}]}`), nil
	})})
	got, err := c.SearchContacts(context.Background(), "ann", 10)
	if err != nil || len(got) != 1 || calls != 2 {
		t.Fatal(got, err, calls)
	}
	if len(got[0].Biographies) != 0 {
		t.Fatal("provider returned private notes in search output")
	}
	if _, err = c.SearchContacts(context.Background(), "", 10); err == nil || calls != 2 {
		t.Fatal("invalid query reached provider")
	}
}
func TestContactCreateSendsOneExactPerson(t *testing.T) {
	emails := []string{"one@example.test"}
	notes := "synthetic context"
	fields := actions.ContactFields{Name: &actions.ContactName{Given: "Ann", Family: "Example"}, Emails: &emails, Notes: &notes}
	payload, _ := json.Marshal(actions.ContactPlan{Fields: fields, DuplicateCandidates: json.RawMessage(`[]`)})
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || r.URL.Path != "/v1/people:createContact" {
			t.Fatal("unexpected create path", r.Method, r.URL.Path)
		}
		var body people.Person
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body.Names) != 1 || len(body.Biographies) != 1 || body.Biographies[0].Value != notes || len(body.EmailAddresses) != 1 {
			t.Fatal("incorrect create body")
		}
		return reply(200, `{"resourceName":"people/new1","metadata":{"sources":[{"type":"CONTACT","id":"new1","etag":"e1"}]}}`), nil
	})})
	out, err := c.Perform(context.Background(), plans.Plan{Scope: plans.Scope{Action: "contacts.create", Payload: payload}})
	if err != nil || calls != 1 || !strings.Contains(string(out), `"source_etag":"e1"`) {
		t.Fatal(string(out), err, calls)
	}
}
func TestContactUpdateMaskSourceETagAndNoRetryOnPrecondition(t *testing.T) {
	emails := []string{"new@example.test", "other@example.test"}
	notes := "private test context"
	f := actions.ContactFields{Emails: &emails, Notes: &notes}
	payload, _ := json.Marshal(actions.ContactPlan{ResourceName: "people/c1", Fields: f, Before: json.RawMessage(`{"emailAddresses":[{"value":"old@example.test"}]}`), SourceID: "c1", SourceETag: "old-etag"})
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "PATCH" || r.URL.Path != "/v1/people/c1:updateContact" {
			t.Error(r.Method, r.URL.Path)
		}
		if r.URL.Query().Get("updatePersonFields") != "emailAddresses,biographies" {
			t.Error("mask", r.URL.RawQuery)
		}
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Metadata struct {
				Sources []struct{ Type, Id, Etag string }
			}
			EmailAddresses []struct{ Value string }
			Biographies    []struct{ Value string }
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		if len(body.Metadata.Sources) != 1 || body.Metadata.Sources[0].Etag != "old-etag" || body.Metadata.Sources[0].Type != "CONTACT" {
			t.Fatal("missing exact contact source etag")
		}
		if len(body.EmailAddresses) != 2 || len(body.Biographies) != 1 || body.Biographies[0].Value != notes {
			t.Fatal("affected lists not fully bound")
		}
		return reply(400, `{"error":{"code":400,"status":"FAILED_PRECONDITION","message":"private provider response"}}`), nil
	})})
	_, err := c.Perform(context.Background(), plans.Plan{Scope: plans.Scope{Action: "contacts.update", Payload: payload}})
	if err == nil || strings.Contains(err.Error(), "private provider") || calls != 1 {
		t.Fatal("drift not refused or retried", err, calls)
	}
}
func TestContactClearFieldsUsesExplicitEmptyArrays(t *testing.T) {
	emails := []string{}
	phones := []string{}
	orgs := []actions.ContactOrganization{}
	notes := ""
	payload, _ := json.Marshal(actions.ContactPlan{ResourceName: "people/c1", Fields: actions.ContactFields{Emails: &emails, Phones: &phones, Organizations: &orgs, Notes: &notes}, Before: json.RawMessage(`{}`), SourceID: "c1", SourceETag: "e"})
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"emailAddresses", "phoneNumbers", "organizations", "biographies"} {
			v, ok := body[key].([]any)
			if !ok || len(v) != 0 {
				t.Fatalf("%s not explicit empty array: %#v", key, body[key])
			}
		}
		if r.URL.Query().Get("updatePersonFields") != "emailAddresses,phoneNumbers,organizations,biographies" {
			t.Fatal("invalid clear mask")
		}
		return reply(200, `{"resourceName":"people/c1","metadata":{"sources":[{"type":"CONTACT","id":"c1","etag":"new"}]}}`), nil
	})})
	if _, err := c.Perform(context.Background(), plans.Plan{Scope: plans.Scope{Action: "contacts.update", Payload: payload}}); err != nil {
		t.Fatal(err)
	}
}
func TestContactUpdateReturnsNewSourceETag(t *testing.T) {
	phones := []string{"081234"}
	fields := actions.ContactFields{Phones: &phones}
	payload, _ := json.Marshal(actions.ContactPlan{ResourceName: "people/c1", Fields: fields, Before: json.RawMessage(`{}`), SourceID: "c1", SourceETag: "old"})
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		return reply(200, `{"resourceName":"people/c1","metadata":{"sources":[{"type":"CONTACT","id":"c1","etag":"fresh"}]}}`), nil
	})})
	out, err := c.Perform(context.Background(), plans.Plan{Scope: plans.Scope{Action: "contacts.update", Payload: payload}})
	if err != nil || !strings.Contains(string(out), `"source_etag":"fresh"`) {
		t.Fatal(string(out), err)
	}
}
func TestContactReadRejectsChangedResourceOrNonContact(t *testing.T) {
	for _, body := range []string{`{"resourceName":"people/c2","metadata":{"sources":[{"type":"CONTACT","id":"c2","etag":"e"}]}}`, `{"resourceName":"people/c1","metadata":{"sources":[{"type":"PROFILE","id":"x","etag":"e"}]}}`} {
		c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(*http.Request) (*http.Response, error) { return reply(200, body), nil })})
		if _, err := c.Contact(context.Background(), "people/c1", ""); err == nil {
			t.Fatal("wrong or non-contact resource accepted")
		}
	}
}
func TestContactSourceAmbiguityFailsClosed(t *testing.T) {
	if _, _, err := ContactSource(&people.Person{Metadata: &people.PersonMetadata{Sources: []*people.Source{{Type: "CONTACT", Id: "1", Etag: "a"}, {Type: "CONTACT", Id: "2", Etag: "b"}}}}); err == nil {
		t.Fatal("ambiguous source accepted")
	}
}
