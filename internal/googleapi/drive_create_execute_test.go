//go:build darwin || linux

package googleapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/localstore"
)

func createClientForTest(t *testing.T, data []byte, badLocation bool) (*Clients, *int, *int) {
	t.Helper()
	post, put := 0, 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1":
			return reply(200, `{"id":"p1","name":"folder","mimeType":"application/vnd.google-apps.folder","version":"3","parents":["root1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canAddChildren":true}}`), nil
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1/permissions":
			return reply(200, `{"permissions":[]}`), nil
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files":
			return reply(200, `{"files":[]}`), nil
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/new1":
			return reply(200, `{"id":"new1","name":"fixture.txt","mimeType":"text/plain","version":"1","parents":["p1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{}}`), nil
		case r.Method == "POST" && r.URL.Path == "/upload/drive/v3/files":
			if !r.Close {
				t.Fatal("upload request permits connection reuse")
			}
			post++
			if r.URL.Query().Get("uploadType") == "resumable" {
				if r.Header.Get("X-Upload-Content-Length") == "" || r.Header.Get("X-Upload-Content-Type") != "text/plain" {
					t.Fatal("missing upload headers")
				}
				res := reply(200, "")
				if badLocation {
					res.Header.Set("Location", "https://evil.example/upload/drive/v3/files?upload_id=SYNTHETIC_SECRET")
				} else {
					res.Header.Set("Location", "https://www.googleapis.com/upload/drive/v3/files?upload_id=SYNTHETIC_SECRET")
				}
				return res, nil
			}
			if r.URL.Query().Get("uploadType") != "multipart" || !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/related;") {
				t.Fatal("wrong multipart")
			}
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), string(data)) {
				t.Fatal("snapshot bytes missing")
			}
			return reply(200, `{"id":"new1"}`), nil
		case r.Method == "PUT" && r.URL.Path == "/upload/drive/v3/files":
			if !r.Close {
				t.Fatal("upload request permits connection reuse")
			}
			put++
			b, _ := io.ReadAll(r.Body)
			if len(b) != len(data) {
				t.Fatal("incorrect upload size")
			}
			return reply(200, `{"id":"new1"}`), nil
		default:
			t.Fatal("unexpected request", r.Method, r.URL.Path)
			return nil, nil
		}
	})})
	return c, &post, &put
}
func driveCreatePlanForTest(t *testing.T, c *Clients, data []byte) (actions.DriveCreatePlan, accounts.Account) {
	t.Helper()
	d, err := c.DriveChangeMetadata(context.Background(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(data)
	return actions.DriveCreatePlan{Destination: d, DestinationPermissions: []actions.DrivePermission{}, PermissionsComplete: true, Name: "fixture.txt", MIME: "text/plain", Snapshot: &localstore.SnapshotRef{ID: strings.Repeat("a", 32), SHA256: hex.EncodeToString(h[:]), Size: int64(len(data))}, Candidates: []actions.DriveCandidate{}}, accounts.Account{Name: "personal", Email: "person@example.test"}
}
func TestDriveCreateMultipartAndSinglePut(t *testing.T) {
	for _, size := range []int{32, multipartLimit, multipartLimit + 1} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			data := []byte(strings.Repeat("x", size))
			c, post, put := createClientForTest(t, data, false)
			p, a := driveCreatePlanForTest(t, c, data)
			plan := consumedDrivePlan(t, a, "drive.upload", p)
			out, err := c.DrivePerformCreate(context.Background(), plan, data)
			if err != nil {
				t.Fatal(err)
			}
			var result map[string]any
			if json.Unmarshal(out, &result) != nil || result["file_id"] != "new1" || *post != 1 || (size > multipartLimit && *put != 1) || (size <= multipartLimit && *put != 0) {
				t.Fatal("incorrect single-attempt upload", *post, *put)
			}
		})
	}
}
func TestDriveResumableFailuresNeverRetryOrLeakSession(t *testing.T) {
	for _, failAt := range []string{"init", "put", "redirect"} {
		t.Run(failAt, func(t *testing.T) {
			data := []byte(strings.Repeat("x", multipartLimit+1))
			posts, puts := 0, 0
			c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
				switch {
				case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1":
					return reply(200, `{"id":"p1","name":"folder","mimeType":"application/vnd.google-apps.folder","version":"3","parents":["root1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canAddChildren":true}}`), nil
				case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1/permissions":
					return reply(200, `{"permissions":[]}`), nil
				case r.Method == "GET" && r.URL.Path == "/drive/v3/files":
					return reply(200, `{"files":[]}`), nil
				case r.Method == "POST" && r.URL.Path == "/upload/drive/v3/files":
					posts++
					if failAt == "init" {
						return reply(503, `{"error":"SYNTHETIC_SECRET"}`), nil
					}
					res := reply(200, "")
					res.Header.Set("Location", "https://www.googleapis.com/upload/drive/v3/files?upload_id=SYNTHETIC_SECRET")
					return res, nil
				case r.Method == "PUT" && r.URL.Path == "/upload/drive/v3/files":
					puts++
					if failAt == "redirect" {
						res := reply(307, "")
						res.Header.Set("Location", "https://evil.example/leak")
						return res, nil
					}
					return reply(503, `{"error":"SYNTHETIC_SECRET"}`), nil
				default:
					t.Fatal("unexpected/retried request", r.Method, r.URL.Host, r.URL.Path)
					return nil, nil
				}
			})})
			p, a := driveCreatePlanForTest(t, c, data)
			plan := consumedDrivePlan(t, a, "drive.upload", p)
			_, err := c.DrivePerformCreate(context.Background(), plan, data)
			if err == nil || strings.Contains(err.Error(), "SYNTHETIC_SECRET") || posts != 1 || (failAt == "init" && puts != 0) || (failAt != "init" && puts != 1) {
				t.Fatal("unsafe failure/retry", err, posts, puts)
			}
		})
	}
}
func TestDriveCreateReadbackFailureReturnsKnownIDForReconciliation(t *testing.T) {
	data := []byte("fixture")
	posts := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1":
			return reply(200, `{"id":"p1","name":"folder","mimeType":"application/vnd.google-apps.folder","version":"3","parents":["root1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canAddChildren":true}}`), nil
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1/permissions":
			return reply(200, `{"permissions":[]}`), nil
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files":
			return reply(200, `{"files":[]}`), nil
		case r.Method == "POST":
			posts++
			return reply(200, `{"id":"new1"}`), nil
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/new1":
			return reply(503, `{"error":"SYNTHETIC_SECRET"}`), nil
		default:
			t.Fatal("unexpected request", r.Method, r.URL.Path)
			return nil, nil
		}
	})})
	p, a := driveCreatePlanForTest(t, c, data)
	plan := consumedDrivePlan(t, a, "drive.upload", p)
	receipt, err := c.DrivePerformCreate(context.Background(), plan, data)
	if err == nil || posts != 1 || !strings.Contains(string(receipt), `"file_id":"new1"`) || strings.Contains(string(receipt), "SYNTHETIC_SECRET") {
		t.Fatal("missing or unsafe receipt", string(receipt), err, posts)
	}
}
func TestDriveCreateRecheckNewDuplicateDoesNotWrite(t *testing.T) {
	posts := 0
	data := []byte("fixture")
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1":
			return reply(200, `{"id":"p1","name":"folder","mimeType":"application/vnd.google-apps.folder","version":"3","parents":["root1"],"trashed":false,"owners":[{"emailAddress":"owner@example.test"}],"capabilities":{"canAddChildren":true}}`), nil
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files/p1/permissions":
			return reply(200, `{"permissions":[]}`), nil
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files":
			return reply(200, `{"files":[{"id":"dup1","name":"fixture.txt","mimeType":"text/plain","version":"1","parents":["p1"]}]}`), nil
		case r.Method == "POST":
			posts++
			return reply(200, `{"id":"new1"}`), nil
		default:
			t.Fatal("unexpected request", r.Method, r.URL.Path)
			return nil, nil
		}
	})})
	p, a := driveCreatePlanForTest(t, c, data)
	plan := consumedDrivePlan(t, a, "drive.upload", p)
	if _, err := c.DrivePerformCreate(context.Background(), plan, data); err == nil || posts != 0 {
		t.Fatal("duplicate drift reached write", err, posts)
	}
}
func TestDriveCreateBadSessionAndChangedSnapshotFailClosed(t *testing.T) {
	data := []byte(strings.Repeat("x", multipartLimit+1))
	c, post, put := createClientForTest(t, data, true)
	p, a := driveCreatePlanForTest(t, c, data)
	plan := consumedDrivePlan(t, a, "drive.upload", p)
	_, err := c.DrivePerformCreate(context.Background(), plan, data)
	if err == nil || strings.Contains(err.Error(), "SYNTHETIC_SECRET") || *post != 1 || *put != 0 {
		t.Fatal("unsafe session or leaked secret", err, *post, *put)
	}
	data[0] = 'y'
	_, err = c.DrivePerformCreate(context.Background(), plan, data)
	if err == nil || *post != 1 || *put != 0 {
		t.Fatal("changed snapshot sent", err)
	}
}
