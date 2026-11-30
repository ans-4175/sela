package googleapi

import (
	"context"
	"errors"

	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
)

type DriveTrashList struct {
	Files             []*drive.File `json:"files"`
	NextPageToken     string        `json:"next_page_token,omitempty"`
	Incomplete        bool          `json:"incomplete"`
	TrashOnly         bool          `json:"trash_only"`
	SkippedOutOfScope int           `json:"skipped_out_of_scope,omitempty"`
}

func (c *Clients) DriveTrashList(ctx context.Context, page string, limit int64) (DriveTrashList, error) {
	out := DriveTrashList{Files: []*drive.File{}, TrashOnly: true}
	if limit < 1 || limit > 200 || len(page) > 2048 {
		return out, errors.New("Drive limit 1-200 and valid page token required")
	}
	remaining := limit
	for pages := 0; remaining > 0 && pages < 3; pages++ {
		n := remaining
		if n > 100 {
			n = 100
		}
		result, err := c.readDrive.Files.List().Corpora("user").Spaces("drive").IncludeItemsFromAllDrives(false).SupportsAllDrives(false).Q("trashed = true").OrderBy("modifiedTime desc").PageSize(n).PageToken(page).Fields(googleapi.Field("nextPageToken,incompleteSearch,files(" + driveFields + ")")).Context(ctx).Do()
		if err != nil {
			return out, safe(err)
		}
		if result == nil || int64(len(result.Files)) > n {
			return out, errors.New("invalid Drive trash response")
		}
		for _, f := range result.Files {
			if f == nil || !f.Trashed || f.DriveId != "" {
				out.SkippedOutOfScope++
				out.Incomplete = true
				continue
			}
			out.Files = append(out.Files, sanitizeDriveFile(f))
		}
		out.Incomplete = out.Incomplete || result.IncompleteSearch
		remaining -= int64(len(result.Files))
		page = result.NextPageToken
		if page == "" {
			break
		}
		if len(result.Files) == 0 {
			out.Incomplete = true
			break
		}
	}
	out.NextPageToken = page
	if page != "" {
		out.Incomplete = true
	}
	return out, nil
}
