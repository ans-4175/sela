package googleapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func treeFile(id, parent, mime string) map[string]any {
	return map[string]any{"id": id, "name": id, "mimeType": mime, "version": "1", "parents": []string{parent}, "trashed": false, "explicitlyTrashed": false, "owners": []map[string]string{{"emailAddress": "owner@example.test"}}}
}
func treeReply(v any) *http.Response { b, _ := json.Marshal(v); return reply(200, string(b)) }
func TestDriveFolderContentsPaginationAndNested(t *testing.T) {
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		if r.Method != "GET" || r.URL.Path != "/drive/v3/files" {
			t.Fatal("unexpected request")
		}
		switch {
		case q.Get("q") == "'root1' in parents" && q.Get("pageToken") == "":
			return treeReply(map[string]any{"nextPageToken": "p2", "files": []any{treeFile("a", "root1", folderMIME)}}), nil
		case q.Get("q") == "'root1' in parents" && q.Get("pageToken") == "p2":
			return treeReply(map[string]any{"files": []any{treeFile("c", "root1", "text/plain")}}), nil
		case q.Get("q") == "'a' in parents":
			return treeReply(map[string]any{"files": []any{treeFile("b", "a", "text/plain")}}), nil
		default:
			t.Fatal("unexpected folder query")
			return nil, nil
		}
	})})
	got, err := c.DriveFolderContents(context.Background(), "root1")
	if err != nil || len(got.Items) != 3 || got.Items[0].ID != "a" || got.Items[1].ID != "b" || got.Items[2].ID != "c" {
		t.Fatal(got, err)
	}
}
func TestDriveFolderContentsAccepts500AcrossPages(t *testing.T) {
	page := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		page++
		files := []any{}
		for i := 0; i < 100; i++ {
			files = append(files, treeFile(fmt.Sprintf("x%04d", (page-1)*100+i), "root1", "text/plain"))
		}
		v := map[string]any{"files": files}
		if page < 5 {
			v["nextPageToken"] = fmt.Sprintf("p%d", page)
		}
		return treeReply(v), nil
	})})
	got, err := c.DriveFolderContents(context.Background(), "root1")
	if err != nil || len(got.Items) != 500 || page != 5 {
		t.Fatal("exact limit rejected", len(got.Items), page, err)
	}
}
func TestDriveFolderContentsFailsClosed(t *testing.T) {
	for _, kind := range []string{"incomplete", "nil-files", "duplicate", "pagination-loop", "too-many", "missing-field"} {
		t.Run(kind, func(t *testing.T) {
			page := 0
			c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
				page++
				switch kind {
				case "incomplete":
					return treeReply(map[string]any{"incompleteSearch": true, "files": []any{}}), nil
				case "nil-files":
					return treeReply(map[string]any{}), nil
				case "duplicate":
					return treeReply(map[string]any{"files": []any{treeFile("a", "root1", "text/plain"), treeFile("a", "root1", "text/plain")}}), nil
				case "pagination-loop":
					return treeReply(map[string]any{"nextPageToken": "same", "files": []any{treeFile(fmt.Sprintf("x%d", page), "root1", "text/plain")}}), nil
				case "missing-field":
					f := treeFile("a", "root1", "text/plain")
					delete(f, "explicitlyTrashed")
					return treeReply(map[string]any{"files": []any{f}}), nil
				default:
					files := []any{}
					for i := 0; i < 100; i++ {
						files = append(files, treeFile(fmt.Sprintf("x%04d", (page-1)*100+i), "root1", "text/plain"))
					}
					return treeReply(map[string]any{"files": files, "nextPageToken": fmt.Sprintf("p%d", page)}), nil
				}
			})})
			_, err := c.DriveFolderContents(context.Background(), "root1")
			if err == nil || strings.Contains(err.Error(), "owner@example") {
				t.Fatal("incomplete inventory accepted or unsafe error", err)
			}
		})
	}
}
