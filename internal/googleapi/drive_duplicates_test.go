package googleapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestDriveSameNameCanonicalAndPartial(t *testing.T) {
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || !strings.Contains(r.URL.Query().Get("q"), `name = 'O\'Brien'`) || !strings.Contains(r.URL.Query().Get("q"), `'p1' in parents`) {
			t.Fatal("bad duplicate query")
		}
		return reply(200, `{"nextPageToken":"next","incompleteSearch":true,"files":[{"id":"z","name":"O'Brien","mimeType":"text/plain","version":"3","parents":["p1"]},{"id":"a","name":"O'Brien","mimeType":"text/plain","version":"4","parents":["p1"]}]}`), nil
	})})
	out, err := c.DriveSameName(context.Background(), "p1", "O'Brien")
	if err == nil {
		t.Fatal("expected repeated IDs on next page to fail closed", out)
	}
}
func TestDriveSameNameSortsCandidatesAndSignalsIncomplete(t *testing.T) {
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(*http.Request) (*http.Response, error) {
		calls++
		return reply(200, `{"incompleteSearch":true,"files":[{"id":"z","name":"same","version":"3","parents":["p1"]},{"id":"a","name":"same","version":"4","parents":["p1"]}]}`), nil
	})})
	out, err := c.DriveSameName(context.Background(), "p1", "same")
	if err != nil || calls != 1 || !out.Incomplete || len(out.Files) != 2 || out.Files[0].Id != "a" {
		t.Fatal(out, err)
	}
}
func TestDriveSameNameRejectsInconsistentProvider(t *testing.T) {
	for _, body := range []string{`{"files":[{"id":"id1","name":"different","version":"3","parents":["p1"]}]}`, `{"files":[{"id":"id1","name":"same","version":"3","parents":["other"]}]}`, `{"files":[{"id":"id1","name":"same","parents":["p1"]}]}`} {
		c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(*http.Request) (*http.Response, error) { return reply(200, body), nil })})
		if _, err := c.DriveSameName(context.Background(), "p1", "same"); err == nil {
			t.Fatal("inconsistent duplicate accepted")
		}
	}
}
