package googleapi

import (
	"context"
	"net/http"
	"testing"
)

func TestDriveRootAliasResolvesBeforePlan(t *testing.T) {
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" {
			t.Fatal("unexpected write")
		}
		if r.URL.Path == "/drive/v3/files/root" {
			return reply(200, `{"id":"actualRoot1"}`), nil
		}
		if r.URL.Path == "/drive/v3/files/actualRoot1" {
			return reply(200, `{"id":"actualRoot1","name":"My Drive","mimeType":"application/vnd.google-apps.folder","version":"2","trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canAddChildren":true}}`), nil
		}
		t.Fatal("unexpected path", r.URL.Path)
		return nil, nil
	})})
	f, err := c.DriveResolveFolder(context.Background(), "root")
	if err != nil || f.ID != "actualRoot1" || calls != 2 {
		t.Fatal(f, err, calls)
	}
}
