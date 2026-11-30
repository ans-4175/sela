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

const drivePermissionFields = "nextPageToken,permissions(id,type,emailAddress,domain,role,allowFileDiscovery,pendingOwner,permissionDetails(permissionType,inherited,inheritedFrom,role))"

type permissionResponse struct {
	NextPageToken string `json:"nextPageToken"`
	Permissions   []struct {
		ID                 string `json:"id"`
		Type               string `json:"type"`
		Email              string `json:"emailAddress"`
		Domain             string `json:"domain"`
		Role               string `json:"role"`
		AllowFileDiscovery *bool  `json:"allowFileDiscovery"`
		PendingOwner       *bool  `json:"pendingOwner"`
		Details            []struct {
			Type      string `json:"permissionType"`
			Role      string `json:"role"`
			Inherited *bool  `json:"inherited"`
			From      string `json:"inheritedFrom"`
		} `json:"permissionDetails"`
	} `json:"permissions"`
}

// DrivePermissionsSnapshot returns a complete, bounded view or fails closed.
// A nil Inherited field denotes unknown or mixed provenance, never direct access.
func (c *Clients) DrivePermissionsSnapshot(ctx context.Context, id string) ([]actions.DrivePermission, error) {
	if !ValidDriveID(id) || id == "root" {
		return nil, errors.New("explicit exact Drive item ID required")
	}
	if c.readDriveHTTP == nil {
		return nil, errors.New("Drive permission client unavailable")
	}
	out := []actions.DrivePermission{}
	seen := map[string]bool{}
	page := ""
	for n := 0; n < 3; n++ {
		u := url.URL{Scheme: "https", Host: "www.googleapis.com", Path: "/drive/v3/files/" + id + "/permissions"}
		q := u.Query()
		q.Set("fields", drivePermissionFields)
		q.Set("pageSize", "100")
		q.Set("supportsAllDrives", "false")
		if page != "" {
			q.Set("pageToken", page)
		}
		u.RawQuery = q.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, errors.New("invalid permission request")
		}
		res, err := c.readDriveHTTP.Do(req)
		if err != nil {
			return nil, errors.New("Drive permission request failed; response withheld")
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			res.Body.Close()
			return nil, fmt.Errorf("Google API rejected request (HTTP %d); response content withheld", res.StatusCode)
		}
		var p permissionResponse
		d := json.NewDecoder(res.Body)
		err = d.Decode(&p)
		if err == nil {
			var extra any
			if d.Decode(&extra) != io.EOF {
				err = errors.New("trailing data")
			}
		}
		res.Body.Close()
		if err != nil || p.Permissions == nil || len(p.Permissions) > 100 {
			return nil, errors.New("invalid Drive permission response; withheld")
		}
		for _, v := range p.Permissions {
			if !ValidDriveID(v.ID) || seen[v.ID] || v.Type == "" || v.Role == "" {
				return nil, errors.New("invalid or duplicate permission; review unavailable")
			}
			seen[v.ID] = true
			var inherited *bool
			detailRole := ""
			if len(v.Details) == 1 && v.Details[0].Type == "file" && v.Details[0].Inherited != nil {
				detailRole = v.Details[0].Role
				value := *v.Details[0].Inherited
				inherited = &value
			}
			out = append(out, actions.DrivePermission{ID: v.ID, Type: v.Type, Email: v.Email, Domain: v.Domain, Role: v.Role, Inherited: inherited, DetailRole: detailRole, AllowFileDiscovery: v.AllowFileDiscovery, PendingOwner: v.PendingOwner})
		}
		page = p.NextPageToken
		if page == "" {
			sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
			return out, nil
		}
		if len(page) > 2048 || len(p.Permissions) == 0 {
			return nil, errors.New("incomplete Drive permission snapshot; nothing attempted")
		}
	}
	return nil, errors.New("Drive permissions exceed review limit; nothing attempted")
}
