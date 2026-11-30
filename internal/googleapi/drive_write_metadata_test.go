package googleapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestDriveChangeMetadataPreservesMissingCapabilities(t *testing.T) {
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.Host != "www.googleapis.com" || r.URL.Path != "/drive/v3/files/id1" || !strings.Contains(r.URL.Query().Get("fields"), "canUntrash") {
			t.Fatal("invalid metadata request", r.Method, r.URL.String())
		}
		return reply(200, `{"id":"id1","name":"fixture","mimeType":"text/plain","version":"12","parents":["p1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canRename":true}}`), nil
	})})
	got, err := c.DriveChangeMetadata(context.Background(), "id1")
	if err != nil || calls != 1 || got.Trashed == nil || *got.Trashed || got.CanRename == nil || !*got.CanRename || got.CanTrash != nil {
		t.Fatal(got, err)
	}
}
func TestDriveChangeMetadataRefusesMissingStateAndRedacts(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
	}{
		{200, `{"id":"id1","name":"fixture","owners":[{"emailAddress":"owner@example.test"}],"capabilities":{}}`},
		{403, `{"error":{"message":"SYNTHETIC_SECRET"}}`},
	} {
		c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(*http.Request) (*http.Response, error) { return reply(tc.status, tc.body), nil })})
		_, err := c.DriveChangeMetadata(context.Background(), "id1")
		if err == nil || strings.Contains(err.Error(), "SYNTHETIC_SECRET") {
			t.Fatal("missing state or unredacted error")
		}
	}
}
