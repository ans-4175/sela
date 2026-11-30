package googleapi

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/ans-4175/sela/internal/actions"
)

func TestDriveChangeRecheckRejectsDriftWithoutWrite(t *testing.T) {
	version := "12"
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" {
			t.Fatal("unexpected write")
		}
		return reply(200, fmt.Sprintf(`{"id":"id1","name":"fixture","mimeType":"text/plain","version":"%s","parents":["p1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canRename":true}}`, version)), nil
	})})
	before, err := c.DriveChangeMetadata(context.Background(), "id1")
	if err != nil {
		t.Fatal(err)
	}
	p := actions.DriveChange{Before: before, NewName: "new"}
	if err = c.DriveChangeRecheck(context.Background(), "drive.rename", p); err != nil {
		t.Fatal(err)
	}
	version = "13"
	if err = c.DriveChangeRecheck(context.Background(), "drive.rename", p); err == nil {
		t.Fatal("drift accepted")
	}
	if calls != 3 {
		t.Fatal("unexpected calls", calls)
	}
	if err = c.DriveChangeRecheck(context.Background(), "drive.delete", p); err == nil || calls != 3 {
		t.Fatal("unsupported action caused call")
	}
}
