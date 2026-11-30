package googleapi

import (
	"context"
	"net/http"
	"testing"
)

func TestDriveTrashListIsReadOnlyAndRejectsOutOfScope(t *testing.T) {
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Query().Get("q") != "trashed = true" || r.URL.Query().Get("pageSize") != "5" {
			t.Fatal("incorrect trash listing")
		}
		return reply(200, `{"files":[{"id":"a","trashed":true},{"id":"b","trashed":false},{"id":"c","trashed":true,"driveId":"shared"}]}`), nil
	})})
	out, err := c.DriveTrashList(context.Background(), "", 5)
	if err != nil || len(out.Files) != 1 || out.Files[0].Id != "a" || out.SkippedOutOfScope != 2 || !out.Incomplete || !out.TrashOnly {
		t.Fatal(out, err)
	}
}
