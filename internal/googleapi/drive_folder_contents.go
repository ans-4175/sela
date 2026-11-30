package googleapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"

	"github.com/ans-4175/sela/internal/actions"
)

const folderMIME = "application/vnd.google-apps.folder"

// DriveFolderContents observes only accessible items; it cannot exclude hidden
// descendants or concurrent changes after enumeration.
func (c *Clients) DriveFolderContents(ctx context.Context, root string) (actions.DriveFolderContents, error) {
	out := actions.DriveFolderContents{Items: []actions.DriveFolderItem{}}
	if !ValidDriveID(root) || root == "root" || c.readDriveHTTP == nil {
		return out, errors.New("exact folder ID and Drive client required")
	}
	folders := []string{root}
	seen := map[string]bool{root: true}
	for len(folders) > 0 {
		parent := folders[0]
		folders = folders[1:]
		page := ""
		tokens := map[string]bool{}
		for {
			u := url.URL{Scheme: "https", Host: "www.googleapis.com", Path: "/drive/v3/files"}
			q := u.Query()
			q.Set("q", fmt.Sprintf("'%s' in parents", parent))
			q.Set("corpora", "user")
			q.Set("spaces", "drive")
			q.Set("includeItemsFromAllDrives", "false")
			q.Set("supportsAllDrives", "false")
			q.Set("pageSize", "100")
			q.Set("fields", "nextPageToken,incompleteSearch,files(id,name,mimeType,version,parents,trashed,explicitlyTrashed,driveId,owners(emailAddress))")
			if page != "" {
				q.Set("pageToken", page)
			}
			u.RawQuery = q.Encode()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
			if err != nil {
				return out, errors.New("cannot construct folder inventory")
			}
			res, err := c.readDriveHTTP.Do(req)
			if err != nil {
				return out, errors.New("folder inventory unavailable")
			}
			if res.StatusCode < 200 || res.StatusCode >= 300 {
				res.Body.Close()
				return out, errors.New("folder inventory rejected; response withheld")
			}
			var v struct {
				NextPageToken string `json:"nextPageToken"`
				Incomplete    bool   `json:"incompleteSearch"`
				Files         []struct {
					ID       string   `json:"id"`
					Name     string   `json:"name"`
					MIME     string   `json:"mimeType"`
					Version  string   `json:"version"`
					Parents  []string `json:"parents"`
					Trashed  *bool    `json:"trashed"`
					Explicit *bool    `json:"explicitlyTrashed"`
					DriveID  string   `json:"driveId"`
					Owners   []struct {
						Email string `json:"emailAddress"`
					} `json:"owners"`
				} `json:"files"`
			}
			decoder := json.NewDecoder(res.Body)
			err = decoder.Decode(&v)
			var extra any
			if err == nil && decoder.Decode(&extra) != io.EOF {
				err = errors.New("trailing response")
			}
			res.Body.Close()
			if err != nil || v.Incomplete || v.Files == nil || len(v.Files) > 100 {
				return out, errors.New("folder inventory incomplete or invalid")
			}
			for _, item := range v.Files {
				if seen[item.ID] || len(item.Parents) != 1 || item.Parents[0] != parent || item.DriveID != "" || len(item.Owners) != 1 || item.Owners[0].Email == "" {
					return out, errors.New("folder inventory ambiguous or incomplete")
				}
				seen[item.ID] = true
				out.Items = append(out.Items, actions.DriveFolderItem{ID: item.ID, Name: item.Name, MIME: item.MIME, Version: item.Version, Parent: parent, Owner: item.Owners[0].Email, Trashed: item.Trashed, ExplicitlyTrashed: item.Explicit})
				if len(out.Items) > actions.DriveFolderDescendantLimit {
					return out, errors.New("folder exceeds 500 descendants; nothing attempted")
				}
				if item.MIME == folderMIME {
					folders = append(folders, item.ID)
				}
			}
			if v.NextPageToken == "" {
				break
			}
			if len(v.NextPageToken) > 2048 || tokens[v.NextPageToken] || len(v.Files) == 0 {
				return out, errors.New("folder inventory pagination incomplete")
			}
			tokens[v.NextPageToken] = true
			page = v.NextPageToken
		}
	}
	sort.Slice(out.Items, func(i, j int) bool { return out.Items[i].ID < out.Items[j].ID })
	if err := out.Validate(root); err != nil {
		return out, err
	}
	return out, nil
}
