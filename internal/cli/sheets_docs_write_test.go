//go:build darwin || linux

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/localstore"
	"golang.org/x/oauth2/google"
)

func writeApp(t *testing.T, flags Connection, transport http.RoundTripper) (*App, *bytes.Buffer) {
	t.Helper()
	ctx := context.Background()
	app, out, _ := fixture(t)
	if err := accounts.Add(ctx, app.RegistryPath, accounts.Account{Name: "personal", Email: "person@example.test"}); err != nil {
		t.Fatal(err)
	}
	app.Credentials = &validFixtureCredential{}
	clientJSON := json.RawMessage(`{"installed":{"client_id":"synthetic","client_secret":"SYNTHETIC_SECRET","auth_uri":"` + google.Endpoint.AuthURL + `","token_uri":"` + google.Endpoint.TokenURL + `","redirect_uris":["http://localhost"]}}`)
	dir, _, _ := app.paths()
	flags.Ready, flags.Client = true, clientJSON
	if err := localstore.Write(filepath.Join(dir, "personal.json"), flags); err != nil {
		t.Fatal(err)
	}
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = transport
	return app, out
}

var inputFileCount int

func writeInput(t *testing.T, dir, body string) string {
	t.Helper()
	inputFileCount++
	path := filepath.Join(dir, "input-"+strconv.Itoa(inputFileCount)+".json")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func sheetMetadataJSON() string {
	return `{"spreadsheetId":"sheet1","spreadsheetUrl":"https://docs.google.com/spreadsheets/d/sheet1","properties":{"title":"Keuangan"},"sheets":[{"properties":{"sheetId":1,"title":"Januari","gridProperties":{"rowCount":100,"columnCount":10}}}]}`
}

func TestSheetsDocsPreviewRefuseWithoutConsentOrWithBadInput(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	app, _, store := fixture(t)
	if err := accounts.Add(ctx, app.RegistryPath, accounts.Account{Name: "personal", Email: "person@example.test"}); err != nil {
		t.Fatal(err)
	}
	clientJSON := json.RawMessage(`{"installed":{"client_id":"synthetic","client_secret":"SYNTHETIC_SECRET","auth_uri":"` + google.Endpoint.AuthURL + `","token_uri":"` + google.Endpoint.TokenURL + `","redirect_uris":["http://localhost"]}}`)
	connDir, _, _ := app.paths()
	if err := localstore.Write(filepath.Join(connDir, "personal.json"), Connection{Ready: true, Client: clientJSON}); err != nil {
		t.Fatal(err)
	}
	file := writeInput(t, dir, `{"spreadsheet_id":"sheet1","range":"Januari!B2","values":[["a"]]}`)
	docsFile := writeInput(t, dir, `{"document_id":"doc1","at":{"end":true},"paragraphs":[{"text":"x"}]}`)
	for _, args := range [][]string{
		{"sheets", "preview", "--account", "personal", "--action", "set", "--file", file},
		{"docs", "preview", "--account", "personal", "--action", "insert", "--file", docsFile},
	} {
		if err := app.Run(ctx, args); err == nil || !strings.Contains(err.Error(), "--reauth") {
			t.Fatal("missing consent not refused", args, err)
		}
	}
	if err := app.Run(ctx, []string{"docs", "preview", "--account", "personal", "--action", "insert", "--file", filepath.Join(dir, "absent.json")}); err == nil || !strings.Contains(err.Error(), "cannot open") {
		t.Fatal("absent input accepted", err)
	}
	if store.calls != 0 {
		t.Fatal("preview without consent reached credentials")
	}
	transport := markReadTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"email":"person@example.test","verified_email":true}`
		if !strings.Contains(r.URL.Path, "userinfo") {
			if strings.Contains(r.URL.Path, "/values/") {
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"range":"Januari!B2:B2","values":[["old"]]}`))}, nil
			}
			body = sheetMetadataJSON()
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	app, out := writeApp(t, Connection{Sheets: true, Docs: true}, transport)
	for _, args := range [][]string{
		{"sheets", "preview", "--account", "personal", "--action", "set", "--file", filepath.Join(dir, "absent.json")},
		{"sheets", "preview", "--account", "personal", "--action", "delete", "--file", file},
		{"sheets", "preview", "--account", "personal", "--action", "set"},
	} {
		out.Reset()
		if err := app.Run(ctx, args); err == nil {
			t.Fatal("invalid preview accepted", args)
		}
	}
	bad := writeInput(t, dir, `{"spreadsheet_id":"sheet1","range":"Januari!B2","values":[["a"]],"force":true}`)
	if err := app.Run(ctx, []string{"sheets", "preview", "--account", "personal", "--action", "set", "--file", bad}); err == nil {
		t.Fatal("unknown input field accepted")
	}
	out.Reset()
	if err := app.Run(ctx, []string{"sheets", "preview", "--account", "personal", "--action", "set", "--file", file}); err != nil {
		t.Fatal(err)
	}
	var preview struct {
		Plan   struct{ State string } `json:"plan"`
		Review struct {
			NonEmpty int `json:"non_empty_cells_replaced"`
		} `json:"review"`
	}
	if json.Unmarshal([]byte(out.String()), &preview) != nil || preview.Plan.State != "prepared" || preview.Review.NonEmpty != 1 || !strings.Contains(out.String(), "Preview only") {
		t.Fatal("preview contract", out.String())
	}
}

func TestSheetsWritePlanLifecycleThroughApp(t *testing.T) {
	ctx := context.Background()
	current := `{"range":"Januari!B2:B2","values":[["old"]]}`
	puts := 0
	transport := markReadTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == "PUT" {
			puts++
			current = `{"range":"Januari!B2:B2","values":[["new"]]}`
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"updatedRange":"Januari!B2:B2"}`))}, nil
		}
		body := `{"email":"person@example.test","verified_email":true}`
		switch {
		case strings.Contains(r.URL.Path, "/values/"):
			body = current
		case strings.HasPrefix(r.URL.Path, "/v4/spreadsheets/"):
			body = sheetMetadataJSON()
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	app, out := writeApp(t, Connection{Sheets: true}, transport)
	dir := t.TempDir()
	file := writeInput(t, dir, `{"spreadsheet_id":"sheet1","range":"Januari!B2","values":[["new"]]}`)
	run := func(args ...string) map[string]json.RawMessage {
		t.Helper()
		out.Reset()
		if err := app.Run(ctx, args); err != nil {
			t.Fatal(args, err)
		}
		var value map[string]json.RawMessage
		if json.Unmarshal([]byte(out.String()), &value) != nil {
			t.Fatal("not JSON", out.String())
		}
		return value
	}
	plan := func(args ...string) (string, string) {
		t.Helper()
		value := run(args...)
		var p struct {
			Scope struct{ ID string } `json:"scope"`
			Hash  string              `json:"sha256"`
		}
		json.Unmarshal(value["plan"], &p)
		return p.Scope.ID, p.Hash
	}
	id, hash := plan("sheets", "preview", "--account", "personal", "--action", "set", "--file", file)
	current = `{"range":"Januari!B2:B2","values":[["someone else"]]}`
	run("plan", "approve", "--account", "personal", "--id", id, "--hash", hash, "--user-approval", "Synthetic approval for the fixture block")
	out.Reset()
	if err := app.Run(ctx, []string{"plan", "execute", "--account", "personal", "--id", id}); err == nil || !strings.Contains(err.Error(), "nothing written (precheck_refused): the block changed since the preview") || puts != 0 {
		t.Fatal("stale plan executed", err, puts)
	}
	shown := run("plan", "show", "--account", "personal", "--id", id)
	var after struct {
		State  string
		Result struct {
			Stage    string
			Verified bool
		} `json:"result"`
	}
	shownRaw, _ := json.Marshal(shown)
	json.Unmarshal(shownRaw, &after)
	if after.State != "unknown" || after.Result.Stage != "precheck_refused" {
		t.Fatal("refused plan not recorded", after)
	}
	id, hash = plan("sheets", "preview", "--account", "personal", "--action", "set", "--file", file)
	run("plan", "approve", "--account", "personal", "--id", id, "--hash", hash, "--user-approval", "Synthetic approval for the fixture block")
	done := run("plan", "execute", "--account", "personal", "--id", id)
	doneRaw, _ := json.Marshal(done)
	json.Unmarshal(doneRaw, &after)
	if after.State != "succeeded" || puts != 1 {
		t.Fatal("approved plan not executed", after, puts)
	}
}

func TestDocsWritePlanLifecycleThroughApp(t *testing.T) {
	ctx := context.Background()
	doc := `{"documentId":"doc1","title":"t","revisionId":"r1","body":{"content":[{"startIndex":1,"endIndex":6,"paragraph":{"elements":[{"startIndex":1,"endIndex":6,"textRun":{"content":"Judul"}}],"paragraphStyle":{"namedStyleType":"NORMAL_TEXT"}}}],"endIndex":6}}`
	after := `{"documentId":"doc1","title":"t","revisionId":"r2","body":{"content":[{"startIndex":1,"endIndex":6,"paragraph":{"elements":[{"startIndex":1,"endIndex":6,"textRun":{"content":"Judul"}}],"paragraphStyle":{"namedStyleType":"NORMAL_TEXT"}}},{"startIndex":6,"endIndex":12,"paragraph":{"elements":[{"startIndex":6,"endIndex":12,"textRun":{"content":"Baru"}}],"paragraphStyle":{"namedStyleType":"HEADING_1"}}}],"endIndex":12}}`
	batches := 0
	transport := markReadTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == "POST" {
			batches++
			doc = after
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"documentId":"doc1"}`))}, nil
		}
		body := `{"email":"person@example.test","verified_email":true}`
		if r.URL.Path == "/v1/documents/doc1" {
			body = doc
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	app, out := writeApp(t, Connection{Docs: true}, transport)
	file := writeInput(t, t.TempDir(), `{"document_id":"doc1","at":{"end":true},"paragraphs":[{"text":"Baru","style":"HEADING_1"}]}`)
	run := func(args ...string) map[string]json.RawMessage {
		t.Helper()
		out.Reset()
		if err := app.Run(ctx, args); err != nil {
			t.Fatal(args, err)
		}
		var value map[string]json.RawMessage
		json.Unmarshal([]byte(out.String()), &value)
		return value
	}
	if err := app.Run(ctx, []string{"docs", "preview", "--account", "personal", "--action", "insert", "--file", file}); err != nil {
		t.Fatal(err)
	}
	var p struct {
		Plan struct {
			Scope struct{ ID string } `json:"scope"`
			Hash  string              `json:"sha256"`
		} `json:"plan"`
		Review struct{ Anchor string } `json:"review"`
	}
	if json.Unmarshal([]byte(out.String()), &p) != nil || p.Plan.Hash == "" || p.Review.Anchor != "end" {
		t.Fatal("docs preview contract", out.String())
	}
	run("plan", "approve", "--account", "personal", "--id", p.Plan.Scope.ID, "--hash", p.Plan.Hash, "--user-approval", "Synthetic approval for the fixture paragraph")
	done := run("plan", "execute", "--account", "personal", "--id", p.Plan.Scope.ID)
	var result struct {
		State  string
		Result struct{ Verified bool } `json:"result"`
	}
	doneRaw, _ := json.Marshal(done)
	json.Unmarshal(doneRaw, &result)
	if result.State != "succeeded" || !result.Result.Verified || batches != 1 {
		t.Fatal("docs plan not executed", result, batches)
	}
}

func TestDocsCreateNeedsDriveWriteConsentBeforeCredentials(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	file := writeInput(t, dir, `{"title":"Surat"}`)
	app, _, store := fixture(t)
	if err := accounts.Add(ctx, app.RegistryPath, accounts.Account{Name: "personal", Email: "person@example.test"}); err != nil {
		t.Fatal(err)
	}
	clientJSON := json.RawMessage(`{"installed":{"client_id":"synthetic","client_secret":"SYNTHETIC_SECRET","auth_uri":"` + google.Endpoint.AuthURL + `","token_uri":"` + google.Endpoint.TokenURL + `","redirect_uris":["http://localhost"]}}`)
	connDir, _, _ := app.paths()
	if err := localstore.Write(filepath.Join(connDir, "personal.json"), Connection{Ready: true, Client: clientJSON, Docs: true}); err != nil {
		t.Fatal(err)
	}
	if err := app.Run(ctx, []string{"docs", "preview", "--account", "personal", "--action", "create", "--file", file}); err == nil || !strings.Contains(err.Error(), "--drive-write") {
		t.Fatal("document creation without Drive consent accepted", err)
	}
	validateFile := writeInput(t, dir, `{"spreadsheet_id":"sheet1","range":"Tab!A1:A5","list":["a"]}`)
	if err := app.Run(ctx, []string{"sheets", "preview", "--account", "personal", "--action", "validate", "--file", validateFile}); err == nil || !strings.Contains(err.Error(), "--sheets --reauth") {
		t.Fatal("validate without Sheets consent accepted", err)
	}
	if store.calls != 0 {
		t.Fatal("consent checks reached credentials")
	}
	out := &bytes.Buffer{}
	app.Out = out
	if err := app.Run(ctx, []string{"--help"}); err != nil || !strings.Contains(out.String(), "conditional-format") || !strings.Contains(out.String(), "create|layout|insert") {
		t.Fatal("help does not list the new actions", err)
	}
	for topic, want := range map[string]string{"sheets": "formulas", "sheets ": "conditional-format", "docs": "default_font", "docs ": "page_break_before"} {
		out.Reset()
		if err := app.Run(ctx, []string{"--skill", strings.TrimSpace(topic)}); err != nil || !strings.Contains(out.String(), want) {
			t.Fatal("skill does not explain the new feature", topic, want)
		}
	}
}
