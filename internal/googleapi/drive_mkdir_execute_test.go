package googleapi

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
)

func TestDriveMkdirOneApprovedPostAndReadback(t *testing.T) {
	posts := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1":
			return reply(200, `{"id":"p1","name":"parent","mimeType":"application/vnd.google-apps.folder","version":"2","trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canAddChildren":true}}`), nil
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1/permissions":
			return reply(200, `{"permissions":[]}`), nil
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files":
			return reply(200, `{"files":[]}`), nil
		case r.Method == "POST" && r.URL.Path == "/drive/v3/files":
			posts++
			b, _ := io.ReadAll(r.Body)
			if string(b) != `{"mimeType":"application/vnd.google-apps.folder","name":"New folder","parents":["p1"]}` {
				t.Fatal("incorrect folder body", string(b))
			}
			return reply(200, `{"id":"new1"}`), nil
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/new1":
			return reply(200, `{"id":"new1","name":"New folder","mimeType":"application/vnd.google-apps.folder","version":"1","parents":["p1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{}}`), nil
		default:
			t.Fatal("unexpected request", r.Method, r.URL.Path)
			return nil, nil
		}
	})})
	dest, err := c.DriveChangeMetadata(context.Background(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	a := accounts.Account{Name: "personal", Email: "person@example.test"}
	change := actions.DriveCreatePlan{Destination: dest, DestinationPermissions: []actions.DrivePermission{}, PermissionsComplete: true, Name: "New folder", MIME: "application/vnd.google-apps.folder", Candidates: []actions.DriveCandidate{}}
	p := consumedDrivePlan(t, a, "drive.mkdir", change)
	if _, err = c.DrivePerformCreate(context.Background(), p, nil); err != nil || posts != 1 {
		t.Fatal(err, posts)
	}
}
