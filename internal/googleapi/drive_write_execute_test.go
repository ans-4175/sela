package googleapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/plans"
)

func consumedDrivePlan(t *testing.T, a accounts.Account, action string, payload any) plans.Plan {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	s := plans.Scope{ID: strings.Repeat("a", 32), Account: a, Action: action, Payload: data, Created: now, Expires: now.Add(15 * time.Minute)}
	p := plans.Plan{Scope: s, Hash: plans.Digest(s), State: "executing", ApprovedAt: &now, AttemptedAt: &now}
	p.Approval = &plans.ApprovalRecord{Method: "agent_attested_chat", ChatApproval: plans.ChatApproval{PlanHash: p.Hash, UserStatement: "I approve this exact synthetic action"}}
	return p
}
func TestDrivePerformRenameExactlyOnePatchAndReadback(t *testing.T) {
	name := "old"
	version := "1"
	patches := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		if r.Method == "PATCH" {
			if !r.Close {
				t.Fatal("mutation permits connection reuse")
			}
			patches++
			if r.URL.Path != "/drive/v3/files/id1" {
				t.Fatal("wrong target")
			}
			b, _ := io.ReadAll(r.Body)
			if string(b) != `{"name":"new"}` {
				t.Fatal("incorrect patch", string(b))
			}
			name = "new"
			version = "2"
			return reply(200, `{"id":"id1"}`), nil
		}
		if r.Method != "GET" {
			t.Fatal("unexpected method")
		}
		if r.URL.Path == "/drive/v3/files/p1" {
			return reply(200, `{"id":"p1","name":"parent","mimeType":"application/vnd.google-apps.folder","version":"4","trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{}}`), nil
		}
		return reply(200, fmt.Sprintf(`{"id":"id1","name":"%s","mimeType":"text/plain","version":"%s","parents":["p1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canRename":true}}`, name, version)), nil
	})})
	before, err := c.DriveChangeMetadata(context.Background(), "id1")
	if err != nil {
		t.Fatal(err)
	}
	parent, err := c.DriveChangeMetadata(context.Background(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	p := consumedDrivePlan(t, accounts.Account{Name: "personal", Email: "person@example.test"}, "drive.rename", actions.DriveChange{Before: before, SourceParent: &parent, NewName: "new"})
	out, err := c.DrivePerformChange(context.Background(), p)
	if err != nil || patches != 1 || !strings.Contains(string(out), `"readback_verified":true`) {
		t.Fatal(string(out), err, patches)
	}
}
func TestDrivePerformRejectsUnapprovedDriftAndNoRetry(t *testing.T) {
	version := "1"
	patches := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		if r.Method == "PATCH" {
			patches++
			return reply(503, `{"error":"SYNTHETIC_SECRET"}`), nil
		}
		if r.URL.Path == "/drive/v3/files/p1" {
			return reply(200, `{"id":"p1","name":"parent","mimeType":"application/vnd.google-apps.folder","version":"4","trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{}}`), nil
		}
		return reply(200, fmt.Sprintf(`{"id":"id1","name":"old","mimeType":"text/plain","version":"%s","parents":["p1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canRename":true}}`, version)), nil
	})})
	before, _ := c.DriveChangeMetadata(context.Background(), "id1")
	parent, _ := c.DriveChangeMetadata(context.Background(), "p1")
	p := consumedDrivePlan(t, accounts.Account{Name: "personal", Email: "person@example.test"}, "drive.rename", actions.DriveChange{Before: before, SourceParent: &parent, NewName: "new"})
	unapproved := p
	unapproved.State = "prepared"
	if _, err := c.DrivePerformChange(context.Background(), unapproved); err == nil || patches != 0 {
		t.Fatal("unapproved write")
	}
	version = "2"
	if _, err := c.DrivePerformChange(context.Background(), p); err == nil || patches != 0 {
		t.Fatal("drift write")
	}
	version = "1"
	_, err := c.DrivePerformChange(context.Background(), p)
	if err == nil || patches != 1 || strings.Contains(err.Error(), "SYNTHETIC_SECRET") {
		t.Fatal("write retry or secret", err, patches)
	}
}
