package googleapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestDriveReadFormatsAndBounds(t *testing.T) {
	tests := []struct{ mime, format, wantURL, wantType, warning string }{
		{"application/vnd.google-apps.document", "", "/drive/v3/files/id1/export", "text/plain", ""},
		{"application/vnd.google-apps.document", "pdf", "/drive/v3/files/id1/export", "application/pdf", ""},
		{"application/vnd.google-apps.spreadsheet", "csv", "/drive/v3/files/id1/export", "text/csv", "first sheet"},
		{"application/pdf", "download", "/drive/v3/files/id1", "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.mime+tc.format, func(t *testing.T) {
			calls := 0
			c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "GET" {
					t.Fatal("unexpected write")
				}
				if calls == 1 {
					return reply(200, `{"id":"id1","mimeType":"`+tc.mime+`","capabilities":{"canDownload":true}}`), nil
				}
				if r.URL.Path != tc.wantURL || r.URL.Query().Get("mimeType") != tc.wantType {
					t.Fatal(r.URL.String())
				}
				return reply(200, "synthetic"), nil
			})})
			out, err := c.DriveRead(context.Background(), "id1", tc.format)
			if err != nil || calls != 2 || string(out.Data) != "synthetic" || !strings.Contains(out.Warning, tc.warning) {
				t.Fatal(out, err, calls)
			}
		})
	}
}
func TestDriveReadRejectsUnsupportedTypesAndFormats(t *testing.T) {
	tests := []struct{ mime, format string }{
		{"application/vnd.google-apps.presentation", ""}, {"application/vnd.google-apps.shortcut", "download"}, {"application/vnd.google-apps.spreadsheet", ""}, {"application/vnd.google-apps.document", "csv"}, {"application/pdf", ""},
	}
	for _, tc := range tests {
		calls := 0
		c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(*http.Request) (*http.Response, error) {
			calls++
			return reply(200, `{"id":"id1","mimeType":"`+tc.mime+`","capabilities":{"canDownload":true}}`), nil
		})})
		if _, err := c.DriveRead(context.Background(), "id1", tc.format); err == nil || calls != 1 {
			t.Fatal("unsupported format reached content request", tc, err, calls)
		}
	}
}
func TestDriveReadRejectsRedirect(t *testing.T) {
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return reply(200, `{"id":"id1","mimeType":"application/vnd.google-apps.document","capabilities":{"canDownload":true}}`), nil
		}
		res := reply(302, "")
		res.Header.Set("Location", "https://untrusted.example.test/steal")
		return res, nil
	})})
	if _, err := c.DriveRead(context.Background(), "id1", ""); err == nil || calls != 2 {
		t.Fatal("redirect followed", err, calls)
	}
}
func TestDriveReadBlocksUnauthorizedAndOversized(t *testing.T) {
	for _, tc := range []struct {
		metadata, body string
		count          int
	}{
		{`{"id":"id1","mimeType":"application/vnd.google-apps.document","capabilities":{"canDownload":false}}`, "", 1},
		{`{"id":"id1","mimeType":"application/vnd.google-apps.document","capabilities":{"canDownload":true}}`, strings.Repeat("x", driveTextMax+1), 2},
	} {
		calls := 0
		c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(*http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return reply(200, tc.metadata), nil
			}
			return reply(200, tc.body), nil
		})})
		if out, err := c.DriveRead(context.Background(), "id1", ""); err == nil || len(out.Data) != 0 || calls != tc.count {
			t.Fatal("read accepted", err, calls)
		}
	}
}
