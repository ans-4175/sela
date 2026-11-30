package googleapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestDriveSearchEscapesAndExcludesTrash(t *testing.T) {
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.Path != "/drive/v3/files" {
			t.Fatal("not readonly list", r.Method, r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("q") != `trashed = false and name contains 'O\'Brien'` || q.Get("corpora") != "user" || q.Get("pageSize") != "20" {
			t.Fatal("incorrect safe query", q)
		}
		return reply(200, `{"files":[{"id":"id1","name":"A","description":"sensitive-extra"}]}`), nil
	})})
	out, err := c.DriveSearch(context.Background(), "O'Brien", "", "", 20)
	if err != nil || calls != 1 || len(out.Files) != 1 || out.Files[0].Description != "" || !out.ExcludesTrashed {
		t.Fatal(out, err, calls)
	}
}
func TestDriveListSkipsOutOfScopeAndMarksIncomplete(t *testing.T) {
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(*http.Request) (*http.Response, error) {
		return reply(200, `{"files":[{"id":"ok"},{"id":"trash","trashed":true},{"id":"shared","driveId":"shared1"}]}`), nil
	})})
	got, err := c.DriveSearch(context.Background(), "x", "", "", 3)
	if err != nil || !got.Incomplete || got.SkippedOutOfScope != 2 || len(got.Files) != 1 || got.Files[0].Id != "ok" {
		t.Fatal(got, err)
	}
}
func TestDriveBeforeFilteringAndPageBudget(t *testing.T) {
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		q := r.URL.Query()
		if !strings.Contains(q.Get("q"), "modifiedTime < '2025-01-01T00:00:00Z'") || q.Get("orderBy") != "quotaBytesUsed desc" {
			t.Fatal(q)
		}
		return reply(200, `{"nextPageToken":"more","files":[{"id":"id1"}]}`), nil
	})})
	out, err := c.DriveLargestBefore(context.Background(), "", "2025-01-01T07:00:00+07:00", 200)
	if err != nil || calls != 3 || !out.Incomplete || out.NextPageToken != "more" {
		t.Fatal(out, err, calls)
	}
	if _, err = c.DriveLargestBefore(context.Background(), "", "invalid", 10); err == nil || calls != 3 {
		t.Fatal("bad date reached network")
	}
}
func TestDriveQuotaMissingValuesAreNotZeroClaims(t *testing.T) {
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Path != "/drive/v3/about" || !strings.Contains(r.URL.Query().Get("fields"), "storageQuota") {
			t.Fatal(r.URL.String())
		}
		return reply(200, `{"storageQuota":{"limit":"1000","usage":"500"}}`), nil
	})})
	q, err := c.DriveQuota(context.Background())
	if err != nil || q.Limit == nil || *q.Limit != 1000 || q.Usage == nil || *q.Usage != 500 || q.UsageInDrive != nil || q.UsageInDriveTrash != nil {
		t.Fatal(q, err)
	}
}
func TestDriveMetadataRejectsDifferentOrTrashedFile(t *testing.T) {
	for _, body := range []string{`{"id":"other"}`, `{"id":"id1","trashed":true}`} {
		c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) { return reply(200, body), nil })})
		if _, err := c.DriveMetadata(context.Background(), "id1"); err == nil {
			t.Fatal("incorrect metadata accepted")
		}
	}
}
func TestDriveLargestPartialAndBounds(t *testing.T) {
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		q := r.URL.Query()
		if !strings.Contains(q.Get("q"), "trashed = false") || !strings.Contains(q.Get("q"), "application/vnd.google-apps.folder") || q.Get("orderBy") != "quotaBytesUsed desc" || q.Get("pageSize") != "1" {
			t.Fatal(q)
		}
		return reply(200, `{"nextPageToken":"next","incompleteSearch":true,"files":[{"id":"id1","name":"A"}]}`), nil
	})})
	out, err := c.DriveLargest(context.Background(), "", 1)
	if err != nil || calls != 1 || !out.Incomplete || out.NextPageToken != "next" {
		t.Fatal(out, err, calls)
	}
	if _, err = c.DriveLargest(context.Background(), "", 201); err == nil || calls != 1 {
		t.Fatal("invalid limit called provider")
	}
}
