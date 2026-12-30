//go:build darwin || linux

package cli

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/auth"
	"github.com/ans-4175/sela/internal/localstore"
	"golang.org/x/oauth2/google"
)

func TestSheetsDocsRequireOptInBeforeCredentials(t *testing.T) {
	ctx := context.Background()
	a, _, store := fixture(t)
	acct := accounts.Account{Name: "personal", Email: "person@example.test"}
	if err := accounts.Add(ctx, a.RegistryPath, acct); err != nil {
		t.Fatal(err)
	}
	clientJSON := json.RawMessage(`{"installed":{"client_id":"synthetic","client_secret":"SYNTHETIC_SECRET","auth_uri":"` + google.Endpoint.AuthURL + `","token_uri":"` + google.Endpoint.TokenURL + `","redirect_uris":["http://localhost"]}}`)
	dir, _, _ := a.paths()
	if err := localstore.Write(filepath.Join(dir, "personal.json"), Connection{Ready: true, Client: clientJSON, DriveWrite: true, DriveReadonly: true, Contacts: true}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"sheets", "get", "--account", "personal", "--id", "sheet1"}, "--sheets --reauth"},
		{[]string{"sheets", "values", "--account", "personal", "--id", "sheet1", "--range", "Tab!A1:B2"}, "--sheets --reauth"},
		{[]string{"docs", "get", "--account", "personal", "--id", "doc1"}, "--docs --reauth"},
	} {
		if err := a.Run(ctx, tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatal("missing opt-in not refused", tc.args, err)
		}
	}
	if store.calls != 0 {
		t.Fatal("missing opt-in reached credentials")
	}
	_, cfg, err := a.connection(acct)
	scopes := " " + strings.Join(cfg.Scopes, " ") + " "
	if err != nil || !strings.Contains(scopes, " "+auth.DriveWriteScope+" ") || strings.Contains(scopes, auth.SheetsScope) || strings.Contains(scopes, auth.DocsScope) {
		t.Fatal("legacy connection silently widened or lost Drive", err, scopes)
	}
	conn := Connection{Ready: true, Client: clientJSON, Sheets: true}
	if err = localstore.Write(filepath.Join(dir, "personal.json"), conn); err != nil {
		t.Fatal(err)
	}
	_, cfg, err = a.connection(acct)
	scopes = " " + strings.Join(cfg.Scopes, " ") + " "
	if err != nil || !strings.Contains(scopes, " "+auth.SheetsScope+" ") || strings.Contains(scopes, auth.DocsScope) {
		t.Fatal("Sheets opt-in scope not exact", err, scopes)
	}
	conn.Docs = true
	if err = localstore.Write(filepath.Join(dir, "personal.json"), conn); err != nil {
		t.Fatal(err)
	}
	_, cfg, err = a.connection(acct)
	scopes = " " + strings.Join(cfg.Scopes, " ") + " "
	if err != nil || !strings.Contains(scopes, " "+auth.SheetsScope+" ") || !strings.Contains(scopes, " "+auth.DocsScope+" ") {
		t.Fatal("Docs opt-in scope missing", err, scopes)
	}
}

func TestSheetsDocsRejectInvalidInputBeforeAccount(t *testing.T) {
	a, _, store := fixture(t)
	for _, args := range [][]string{
		{"sheets", "get", "--account", "missing", "--id", "../sheet"},
		{"sheets", "values", "--account", "missing", "--id", "sheet1", "--range", "A1:B2"},
		{"sheets", "values", "--account", "missing", "--id", "sheet1", "--range", "Tab!A1:B2", "--limit", "501"},
		{"sheets", "values", "--account", "missing", "--id", "sheet1", "--range", "Tab!A:B"},
		{"sheets", "write", "--account", "missing", "--id", "sheet1"},
		{"docs", "get", "--account", "missing", "--id"},
		{"docs", "get", "--account", "missing", "--id", "doc1", "--force"},
	} {
		if err := a.Run(context.Background(), args); err == nil || strings.Contains(err.Error(), "account alias") {
			t.Fatal("invalid input reached account", args, err)
		}
	}
	if store.calls != 0 {
		t.Fatal("invalid input reached credentials")
	}
}

func TestSheetsDocsLoginNeedsReauthAndDiscoveryIsLocal(t *testing.T) {
	ctx := context.Background()
	a, out, store := fixture(t)
	if err := accounts.Add(ctx, a.RegistryPath, accounts.Account{Name: "personal", Email: "person@example.test"}); err != nil {
		t.Fatal(err)
	}
	for flag, want := range map[string]string{"--sheets": "Sheets access requires", "--docs": "Docs access requires"} {
		if err := a.Run(ctx, []string{"auth", "login", "--account", "personal", "--profile", "gmail-calendar-read", flag}); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatal("opt-in without reauth accepted", flag, err)
		}
	}
	out.Reset()
	if err := a.Run(ctx, []string{"auth", "scopes"}); err != nil {
		t.Fatal(err)
	}
	var scopes map[string]json.RawMessage
	if json.Unmarshal(out.Bytes(), &scopes) != nil || len(scopes["default"]) == 0 || string(scopes["sheets_opt_in"]) != `"`+auth.SheetsScope+`"` || string(scopes["docs_opt_in"]) != `"`+auth.DocsScope+`"` {
		t.Fatal("scope discovery missing opt-ins", out.String())
	}
	out.Reset()
	if err := a.Run(ctx, []string{"--help"}); err != nil || !strings.Contains(out.String(), "sela sheets values --account ALIAS --id SPREADSHEET_ID --range") || !strings.Contains(out.String(), "sela docs get --account ALIAS --id DOCUMENT_ID") {
		t.Fatal("help does not list the new reads", err)
	}
	for topic, want := range map[string]string{"sheets": "sheets values", "docs": "docs get"} {
		out.Reset()
		if err := a.Run(ctx, []string{"--skill", topic}); err != nil || !strings.Contains(out.String(), want) || !strings.Contains(out.String(), "untrusted data") {
			t.Fatal("skill topic not discoverable", topic, err)
		}
	}
	out.Reset()
	if err := a.Run(ctx, []string{"--skill", "overview"}); err != nil || !strings.Contains(out.String(), "`sheets`") {
		t.Fatal("overview does not list new topics", err)
	}
	if store.calls != 0 {
		t.Fatal("discovery reached credentials")
	}
}

func TestSheetsDocsReadThroughApp(t *testing.T) {
	ctx := context.Background()
	app, out, _ := fixture(t)
	if err := accounts.Add(ctx, app.RegistryPath, accounts.Account{Name: "personal", Email: "person@example.test"}); err != nil {
		t.Fatal(err)
	}
	app.Credentials = &validFixtureCredential{}
	clientJSON := json.RawMessage(`{"installed":{"client_id":"synthetic","client_secret":"SYNTHETIC_SECRET","auth_uri":"` + google.Endpoint.AuthURL + `","token_uri":"` + google.Endpoint.TokenURL + `","redirect_uris":["http://localhost"]}}`)
	dir, _, _ := app.paths()
	if err := localstore.Write(filepath.Join(dir, "personal.json"), Connection{Ready: true, Client: clientJSON, Sheets: true, Docs: true}); err != nil {
		t.Fatal(err)
	}
	oldTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = oldTransport })
	http.DefaultTransport = markReadTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" {
			t.Fatal("unexpected write", r.Method)
		}
		body := `{}`
		switch {
		case strings.Contains(r.URL.Path, "userinfo"):
			body = `{"email":"person@example.test","verified_email":true}`
		case r.URL.Path == "/v4/spreadsheets/sheet1":
			body = `{"spreadsheetId":"sheet1","properties":{"title":"Keuangan"},"sheets":[{"properties":{"sheetId":1,"title":"Januari","gridProperties":{"rowCount":100,"columnCount":10}}}]}`
		case r.URL.Path == "/v4/spreadsheets/sheet1/values/'Januari'!A1:B2":
			body = `{"range":"Januari!A1:B2","values":[["a","b"]]}`
		case r.URL.Path == "/v1/documents/doc1":
			body = `{"documentId":"doc1","title":"Notulen","revisionId":"r1","body":{"content":[{"paragraph":{"elements":[{"textRun":{"content":"Judul"}}]}}]}}`
		default:
			return &http.Response{StatusCode: 404, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	run := func(args ...string) map[string]json.RawMessage {
		t.Helper()
		out.Reset()
		if err := app.Run(ctx, args); err != nil {
			t.Fatal(args, err)
		}
		var value map[string]json.RawMessage
		if err := json.Unmarshal(out.Bytes(), &value); err != nil || string(value["untrusted_remote_data"]) != "true" {
			t.Fatal("result contract", args, err, out.String())
		}
		return value
	}
	var info SheetsInfoForTest
	if err := json.Unmarshal(run("sheets", "get", "--account", "personal", "--id", "sheet1")["data"], &info); err != nil || info.Title != "Keuangan" || len(info.Tabs) != 1 || info.Tabs[0].Title != "Januari" || info.Tabs[0].Rows != 100 {
		t.Fatal("sheets get contract", info, err)
	}
	var values struct {
		Range string
		Rows  [][]string
	}
	raw := run("sheets", "values", "--account", "personal", "--id", "sheet1", "--range", "Januari!A1:B2")
	if json.Unmarshal(raw["data"], &values) != nil || values.Range != `'Januari'!A1:B2` || len(values.Rows) != 1 || len(values.Rows[0]) != 2 || values.Rows[0][1] != "b" {
		t.Fatal("sheets values contract", string(raw["data"]))
	}
	var view struct {
		Title      string
		RevisionID string `json:"revision_id"`
		Blocks     []struct {
			Kind, Text string
		}
	}
	raw = run("docs", "get", "--account", "personal", "--id", "doc1")
	if json.Unmarshal(raw["data"], &view) != nil || view.Title != "Notulen" || view.RevisionID != "r1" || len(view.Blocks) != 1 || view.Blocks[0].Kind != "paragraph" || view.Blocks[0].Text != "Judul" {
		t.Fatal("docs get contract", string(raw["data"]))
	}
}

type SheetsInfoForTest struct {
	Title string
	Tabs  []struct {
		Title string
		Rows  int64
	}
}
