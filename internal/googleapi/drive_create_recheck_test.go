package googleapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
)

func TestDriveCreateRecheckRejectsChangedDuplicateSet(t *testing.T) {
	duplicate := false
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" {
			t.Fatal("unexpected write")
		}
		switch r.URL.Path {
		case "/drive/v3/files/p1":
			return reply(200, `{"id":"p1","name":"folder","mimeType":"application/vnd.google-apps.folder","version":"3","parents":["root1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canAddChildren":true}}`), nil
		case "/drive/v3/files/p1/permissions":
			return reply(200, `{"permissions":[]}`), nil
		case "/drive/v3/files":
			if duplicate {
				return reply(200, `{"files":[{"id":"f1","name":"fixture","mimeType":"text/plain","version":"1","parents":["p1"]}]}`), nil
			}
			return reply(200, `{"files":[]}`), nil
		default:
			t.Fatal("unexpected path", r.URL.Path)
			return nil, nil
		}
	})})
	dest, err := c.DriveChangeMetadata(context.Background(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	candidates, incomplete, err := c.DriveCreateCandidates(context.Background(), "p1", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	a := accounts.Account{Name: "personal", Email: "person@example.test"}
	p := actions.DriveCreatePlan{Destination: dest, DestinationPermissions: []actions.DrivePermission{}, PermissionsComplete: true, Name: "fixture", MIME: "application/vnd.google-apps.folder", Candidates: candidates, Incomplete: incomplete}
	if err = c.DriveCreateRecheck(context.Background(), a, "drive.mkdir", p); err != nil {
		t.Fatal(err)
	}
	duplicate = true
	if err = c.DriveCreateRecheck(context.Background(), a, "drive.mkdir", p); err == nil {
		t.Fatal("new duplicate ignored")
	}
	if calls != 8 {
		t.Fatal("unexpected call count", calls)
	}
}
