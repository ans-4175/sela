package googleapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestDrivePermissionsPaginateAndPreserveProvenance(t *testing.T) {
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.Path != "/drive/v3/files/id1/permissions" || r.URL.Query().Get("pageSize") != "100" {
			t.Fatal("invalid permission request")
		}
		if calls == 1 {
			return reply(200, `{"nextPageToken":"p2","permissions":[{"id":"z","type":"anyone","role":"reader","allowFileDiscovery":false}]}`), nil
		}
		if r.URL.Query().Get("pageToken") != "p2" {
			t.Fatal("missing page")
		}
		return reply(200, `{"permissions":[{"id":"a","type":"user","emailAddress":"person@example.test","role":"reader","permissionDetails":[{"permissionType":"file","inherited":false,"role":"reader"}]}]}`), nil
	})})
	p, err := c.DrivePermissionsSnapshot(context.Background(), "id1")
	if err != nil || calls != 2 || len(p) != 2 || p[0].ID != "a" || p[0].Inherited == nil || *p[0].Inherited || p[1].Inherited != nil {
		t.Fatal(p, err, calls)
	}
}
func TestDrivePermissionsIncompleteAndErrorsFailClosed(t *testing.T) {
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(*http.Request) (*http.Response, error) {
		calls++
		return reply(200, `{"nextPageToken":"more","permissions":[{"id":"x","type":"user","role":"reader"}]}`), nil
	})})
	if _, err := c.DrivePermissionsSnapshot(context.Background(), "id1"); err == nil {
		t.Fatal("repeated permission accepted")
	}
	if calls != 2 {
		t.Fatal("unexpected count", calls)
	}
	c, _ = NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(*http.Request) (*http.Response, error) { return reply(403, `{"message":"SYNTHETIC_SECRET"}`), nil })})
	if _, err := c.DrivePermissionsSnapshot(context.Background(), "id1"); err == nil || strings.Contains(err.Error(), "SYNTHETIC_SECRET") {
		t.Fatal("unsafe error", err)
	}
}
