package googleapi

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
)

var driveID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

func ValidDriveID(s string) bool { return driveID.MatchString(s) }

const driveFields = "id,name,mimeType,version,modifiedTime,size,quotaBytesUsed,parents,owners(displayName,emailAddress,me),ownedByMe,capabilities(canDownload),trashed,driveId"

type DriveList struct {
	Files             []*drive.File `json:"files"`
	NextPageToken     string        `json:"next_page_token,omitempty"`
	Incomplete        bool          `json:"incomplete"`
	ExcludesTrashed   bool          `json:"excludes_trashed"`
	Corpus            string        `json:"corpus"`
	SkippedOutOfScope int           `json:"skipped_out_of_scope,omitempty"`
}

func driveTerm(term string) (string, error) {
	if strings.TrimSpace(term) == "" || len(term) > 512 {
		return "", errors.New("explicit search term required (max 512 bytes)")
	}
	for _, r := range term {
		if unicode.IsControl(r) {
			return "", errors.New("search term cannot include control characters")
		}
	}
	s := strings.ReplaceAll(term, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	return s, nil
}
func sanitizeDriveFile(f *drive.File) *drive.File {
	if f == nil {
		return nil
	}
	owners := make([]*drive.User, 0, len(f.Owners))
	for _, o := range f.Owners {
		if o != nil {
			owners = append(owners, &drive.User{DisplayName: o.DisplayName, EmailAddress: o.EmailAddress, Me: o.Me})
		}
	}
	var capabilities *drive.FileCapabilities
	if f.Capabilities != nil {
		capabilities = &drive.FileCapabilities{CanDownload: f.Capabilities.CanDownload}
	}
	return &drive.File{Id: f.Id, Name: f.Name, MimeType: f.MimeType, Version: f.Version, ModifiedTime: f.ModifiedTime, Size: f.Size, QuotaBytesUsed: f.QuotaBytesUsed, Parents: f.Parents, Owners: owners, OwnedByMe: f.OwnedByMe, Capabilities: capabilities, Trashed: f.Trashed, DriveId: f.DriveId}
}
func (c *Clients) driveList(ctx context.Context, q, order, page string, limit int64) (DriveList, error) {
	out := DriveList{Files: []*drive.File{}, ExcludesTrashed: true, Corpus: "user"}
	if limit < 1 || limit > 200 || len(page) > 2048 {
		return out, errors.New("Drive limit 1-200 required")
	}
	remaining := limit
	for pages := 0; remaining > 0 && pages < 3; pages++ {
		n := remaining
		if n > 100 {
			n = 100
		}
		result, err := c.readDrive.Files.List().Corpora("user").Spaces("drive").IncludeItemsFromAllDrives(false).SupportsAllDrives(false).Q(q).OrderBy(order).PageSize(n).PageToken(page).Fields(googleapi.Field("nextPageToken,incompleteSearch,files(" + driveFields + ")")).Context(ctx).Do()
		if err != nil {
			return out, safe(err)
		}
		if result == nil {
			return out, errors.New("empty Drive response")
		}
		if int64(len(result.Files)) > n {
			return out, errors.New("Drive returned more files than requested")
		}
		for _, f := range result.Files {
			if f != nil {
				if f.Trashed || f.DriveId != "" {
					out.SkippedOutOfScope++
					out.Incomplete = true
					continue
				}
				out.Files = append(out.Files, sanitizeDriveFile(f))
			}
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
func ValidateDriveSearch(term, folder, page string, limit int64) error {
	if _, err := driveTerm(term); err != nil {
		return err
	}
	if folder != "" && !ValidDriveID(folder) {
		return errors.New("invalid folder ID")
	}
	if limit < 1 || limit > 200 || len(page) > 2048 {
		return errors.New("Drive limit 1-200 and valid page token required")
	}
	return nil
}
func driveBefore(q, before string) (string, error) {
	if before == "" {
		return q, nil
	}
	t, err := time.Parse(time.RFC3339, before)
	if err != nil {
		return "", errors.New("--before requires RFC3339 time")
	}
	return q + " and modifiedTime < '" + t.UTC().Format(time.RFC3339) + "'", nil
}
func ValidateDriveBefore(before string) error { _, err := driveBefore("", before); return err }
func (c *Clients) DriveSearch(ctx context.Context, term, folder, page string, limit int64) (DriveList, error) {
	return c.DriveSearchBefore(ctx, term, folder, page, "", limit)
}
func (c *Clients) DriveSearchBefore(ctx context.Context, term, folder, page, before string, limit int64) (DriveList, error) {
	if err := ValidateDriveSearch(term, folder, page, limit); err != nil {
		return DriveList{}, err
	}
	s, err := driveTerm(term)
	if err != nil {
		return DriveList{}, err
	}
	q := "trashed = false and name contains '" + s + "'"
	if folder != "" {
		if !ValidDriveID(folder) {
			return DriveList{}, errors.New("invalid folder ID")
		}
		q += fmt.Sprintf(" and '%s' in parents", folder)
	}
	q, err = driveBefore(q, before)
	if err != nil {
		return DriveList{}, err
	}
	return c.driveList(ctx, q, "modifiedTime desc", page, limit)
}

// DriveSameName is advisory: indexing, visibility and concurrent creates can miss duplicates.
func (c *Clients) DriveSameName(ctx context.Context, folder, name string) (DriveList, error) {
	if !ValidDriveID(folder) {
		return DriveList{}, errors.New("explicit valid folder ID required")
	}
	escaped, err := driveTerm(name)
	if err != nil {
		return DriveList{}, err
	}
	q := fmt.Sprintf("trashed = false and name = '%s' and '%s' in parents", escaped, folder)
	result, err := c.driveList(ctx, q, "name", "", 200)
	if err != nil {
		return DriveList{}, err
	}
	seen := map[string]bool{}
	for _, f := range result.Files {
		if !ValidDriveID(f.Id) || seen[f.Id] || f.Name != name || f.Version <= 0 || len(f.Parents) != 1 || f.Parents[0] != folder {
			return DriveList{}, errors.New("duplicate search returned inconsistent data; nothing attempted")
		}
		seen[f.Id] = true
	}
	sort.Slice(result.Files, func(i, j int) bool { return result.Files[i].Id < result.Files[j].Id })
	return result, nil
}
func (c *Clients) DriveListFolder(ctx context.Context, folder, page, before string, limit int64) (DriveList, error) {
	if !ValidDriveID(folder) {
		return DriveList{}, errors.New("explicit valid folder ID required")
	}
	q, err := driveBefore(fmt.Sprintf("trashed = false and '%s' in parents", folder), before)
	if err != nil {
		return DriveList{}, err
	}
	return c.driveList(ctx, q, "modifiedTime desc", page, limit)
}
func (c *Clients) DriveLargest(ctx context.Context, page string, limit int64) (DriveList, error) {
	return c.DriveLargestBefore(ctx, page, "", limit)
}
func (c *Clients) DriveLargestBefore(ctx context.Context, page, before string, limit int64) (DriveList, error) {
	q, err := driveBefore("trashed = false and mimeType != 'application/vnd.google-apps.folder'", before)
	if err != nil {
		return DriveList{}, err
	}
	return c.driveList(ctx, q, "quotaBytesUsed desc", page, limit)
}
