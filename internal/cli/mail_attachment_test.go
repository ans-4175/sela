//go:build darwin || linux

package cli

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/localstore"
	"golang.org/x/oauth2/google"
)

func TestMailAttachmentRejectsInvalidInputBeforeCredentials(t *testing.T) {
	a, _, store := fixture(t)
	for _, args := range [][]string{
		{"mail", "attachment", "--account", "missing", "--id", "m1", "--part", "1"},
		{"mail", "attachment", "--account", "missing", "--id", "m1", "--part", "1", "--out", "relative.pdf"},
		{"mail", "attachment", "--account", "missing", "--id", "m1", "--part", "1", "--out", "/tmp/a/../b.pdf"},
		{"mail", "attachment", "--account", "missing", "--id", "m1", "--part", "1", "--out", "/"},
		{"mail", "attachment", "--account", "missing", "--id", "../m1", "--part", "1", "--out", "/tmp/b.pdf"},
		{"mail", "attachment", "--account", "missing", "--id", "m1", "--part", "../1", "--out", "/tmp/b.pdf"},
		{"mail", "attachment", "--account", "missing", "--id", "m1", "--out", "/tmp/b.pdf"},
		{"mail", "attachment", "--account", "missing", "--id", "m1", "--part", "1", "--out", "/tmp/b.pdf", "--force"},
	} {
		if err := a.Run(context.Background(), args); err == nil || strings.Contains(err.Error(), "account alias") {
			t.Fatal("invalid input reached account", args, err)
		}
	}
	if store.calls != 0 {
		t.Fatal("invalid input reached credentials")
	}
}

func TestMailAttachmentSavesExactBytesOnce(t *testing.T) {
	ctx := context.Background()
	app, out, _ := fixture(t)
	if err := accounts.Add(ctx, app.RegistryPath, accounts.Account{Name: "personal", Email: "person@example.test"}); err != nil {
		t.Fatal(err)
	}
	app.Credentials = &validFixtureCredential{}
	clientJSON := json.RawMessage(`{"installed":{"client_id":"synthetic","client_secret":"SYNTHETIC_SECRET","auth_uri":"` + google.Endpoint.AuthURL + `","token_uri":"` + google.Endpoint.TokenURL + `","redirect_uris":["http://localhost"]}}`)
	dir, _, _ := app.paths()
	if err := localstore.Write(filepath.Join(dir, "personal.json"), Connection{Ready: true, Client: clientJSON}); err != nil {
		t.Fatal(err)
	}
	content := "synthetic invoice bytes"
	reads, attachmentCalls := 0, 0
	oldTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = oldTransport })
	http.DefaultTransport = markReadTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" {
			t.Fatal("unexpected write", r.Method)
		}
		body, status := `{}`, 200
		switch {
		case strings.Contains(r.URL.Path, "userinfo"):
			body = `{"email":"person@example.test","verified_email":true}`
		case strings.HasSuffix(r.URL.Path, "/messages/m1") && r.URL.Query().Get("format") == "full":
			reads++
			body = `{"id":"m1","payload":{"mimeType":"multipart/mixed","parts":[{"partId":"0","mimeType":"text/plain","body":{"size":2}},{"partId":"1","mimeType":"application/pdf","filename":"invoice.pdf","body":{"attachmentId":"FRESH-` + fmt.Sprint(reads) + `","size":` + fmt.Sprint(len(content)) + `}}]}}`
		case strings.HasPrefix(r.URL.Path, "/gmail/v1/users/me/messages/m1/attachments/FRESH-"):
			if r.URL.Path != "/gmail/v1/users/me/messages/m1/attachments/FRESH-"+fmt.Sprint(reads) {
				t.Fatal("stale attachment ID used", r.URL.String())
			}
			attachmentCalls++
			body = `{"size":` + fmt.Sprint(len(content)) + `,"data":"` + base64.RawURLEncoding.EncodeToString([]byte(content)) + `"}`
		default:
			status = 404
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	targetDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(targetDir, "invoice.pdf")
	command := []string{"mail", "attachment", "--account", "personal", "--id", "m1", "--part", "1", "--out", target}
	out.Reset()
	if err = app.Run(ctx, command); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(target)
	info, _ := os.Stat(target)
	sum := sha256.Sum256([]byte(content))
	var result map[string]json.RawMessage
	if json.Unmarshal(out.Bytes(), &result) != nil || string(saved) != content || info.Mode().Perm() != 0600 || reads != 1 || attachmentCalls != 1 {
		t.Fatal("attachment not saved privately", err, info, reads, attachmentCalls)
	}
	for key, want := range map[string]string{
		"message_id": `"m1"`, "part": `"1"`, "filename": `"invoice.pdf"`, "mime_type": `"application/pdf"`,
		"bytes": fmt.Sprint(len(content)), "sha256": `"` + fmt.Sprintf("%x", sum) + `"`, "output": `"` + target + `"`, "untrusted_remote_data": "true",
	} {
		if string(result[key]) != want {
			t.Fatal("result contract", key, string(result[key]), want)
		}
	}
	if _, ok := result["attachment_id"]; ok {
		t.Fatal("unstable attachment ID leaked into the result")
	}
	if err = app.Run(ctx, command); err == nil || !strings.Contains(err.Error(), "already exists") || reads != 1 || attachmentCalls != 1 {
		t.Fatal("second download did not stop before any request", err, reads, attachmentCalls)
	}
	if saved, _ = os.ReadFile(target); string(saved) != content {
		t.Fatal("existing output changed")
	}
	link := filepath.Join(targetDir, "link")
	if err = os.Symlink(targetDir, link); err != nil {
		t.Fatal(err)
	}
	if err = app.Run(ctx, []string{"mail", "attachment", "--account", "personal", "--id", "m1", "--part", "1", "--out", filepath.Join(link, "other.pdf")}); err == nil || !strings.Contains(err.Error(), "unsafe or inaccessible output directory") || attachmentCalls != 2 {
		t.Fatal("symlinked output directory accepted", err, attachmentCalls)
	}
	dangling := filepath.Join(targetDir, "dangling.pdf")
	if err = os.Symlink(filepath.Join(targetDir, "absent.pdf"), dangling); err != nil {
		t.Fatal(err)
	}
	if err = app.Run(ctx, []string{"mail", "attachment", "--account", "personal", "--id", "m1", "--part", "1", "--out", dangling}); err == nil || !strings.Contains(err.Error(), "already exists") || attachmentCalls != 2 {
		t.Fatal("dangling symlink output accepted", err, attachmentCalls)
	}
	for part, want := range map[string]string{"9": "not part of this message", "0": "not an attachment"} {
		other := filepath.Join(targetDir, "other.pdf")
		if err = app.Run(ctx, []string{"mail", "attachment", "--account", "personal", "--id", "m1", "--part", part, "--out", other}); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatal("wrong part accepted", part, err)
		}
		if _, err = os.Stat(other); !os.IsNotExist(err) || attachmentCalls != 2 {
			t.Fatal("refused download left a file or reached the attachment request", err, attachmentCalls)
		}
	}
}
