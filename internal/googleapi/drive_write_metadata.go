package googleapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/ans-4175/sela/internal/actions"
)

const driveChangeFields = "id,name,mimeType,version,parents,trashed,driveId,size,quotaBytesUsed,owners(emailAddress),capabilities(canRename,canMoveItemWithinDrive,canAddChildren,canTrash,canUntrash,canShare)"

type driveChangeJSON struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	MIME       string   `json:"mimeType"`
	Version    string   `json:"version"`
	Parents    []string `json:"parents"`
	Trashed    *bool    `json:"trashed"`
	DriveID    string   `json:"driveId"`
	Size       *int64   `json:"size,string"`
	QuotaBytes *int64   `json:"quotaBytesUsed,string"`
	Owners     []struct {
		Email string `json:"emailAddress"`
	} `json:"owners"`
	Capabilities *struct {
		CanRename  *bool `json:"canRename"`
		CanMove    *bool `json:"canMoveItemWithinDrive"`
		CanAdd     *bool `json:"canAddChildren"`
		CanTrash   *bool `json:"canTrash"`
		CanUntrash *bool `json:"canUntrash"`
		CanShare   *bool `json:"canShare"`
	} `json:"capabilities"`
}

// DriveChangeMetadata is a fixed, read-only metadata request that preserves
// absent booleans; zero-valued SDK fields cannot prove that Google returned them.
func (c *Clients) DriveChangeMetadata(ctx context.Context, id string) (actions.DriveBefore, error) {
	var out actions.DriveBefore
	if !ValidDriveID(id) || id == "root" {
		return out, errors.New("explicit exact Drive item ID required")
	}
	if c.readDriveHTTP == nil {
		return out, errors.New("Drive metadata client unavailable")
	}
	u := url.URL{Scheme: "https", Host: "www.googleapis.com", Path: "/drive/v3/files/" + id}
	q := u.Query()
	q.Set("fields", driveChangeFields)
	q.Set("supportsAllDrives", "false")
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return out, errors.New("invalid metadata request")
	}
	res, err := c.readDriveHTTP.Do(req)
	if err != nil {
		return out, errors.New("Drive metadata request failed; response withheld")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return out, fmt.Errorf("Google API rejected request (HTTP %d); response content withheld", res.StatusCode)
	}
	var v driveChangeJSON
	decoder := json.NewDecoder(res.Body)
	if err = decoder.Decode(&v); err != nil {
		return out, errors.New("invalid Drive metadata; response withheld")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return out, errors.New("invalid Drive metadata; response withheld")
	}
	if v.ID != id || v.Trashed == nil || v.Capabilities == nil || len(v.Owners) != 1 || v.Owners[0].Email == "" {
		return out, errors.New("incomplete or mismatched Drive metadata; nothing attempted")
	}
	out = actions.DriveBefore{ID: v.ID, Name: v.Name, MIME: v.MIME, Version: v.Version, Parents: v.Parents, Trashed: v.Trashed, DriveID: v.DriveID, Size: v.Size, QuotaBytes: v.QuotaBytes, Owner: v.Owners[0].Email, CanRename: v.Capabilities.CanRename, CanMoveWithinDrive: v.Capabilities.CanMove, CanAddChildren: v.Capabilities.CanAdd, CanTrash: v.Capabilities.CanTrash, CanUntrash: v.Capabilities.CanUntrash, CanShare: v.Capabilities.CanShare}
	return out, nil
}
