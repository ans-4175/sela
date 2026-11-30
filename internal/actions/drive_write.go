package actions

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var driveWriteID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
var driveVersion = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)

const driveFolderMIME = "application/vnd.google-apps.folder"

type DriveBefore struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	MIME               string   `json:"mime_type"`
	Version            string   `json:"version"`
	Parents            []string `json:"parents"`
	Trashed            *bool    `json:"trashed"`
	DriveID            string   `json:"drive_id,omitempty"`
	CanRename          *bool    `json:"can_rename,omitempty"`
	CanMoveWithinDrive *bool    `json:"can_move_within_drive,omitempty"`
	CanAddChildren     *bool    `json:"can_add_children,omitempty"`
	CanTrash           *bool    `json:"can_trash,omitempty"`
	CanUntrash         *bool    `json:"can_untrash,omitempty"`
	Size               *int64   `json:"size,omitempty"`
	QuotaBytes         *int64   `json:"quota_bytes,omitempty"`
	Owner              string   `json:"owner,omitempty"`
}
type DriveChange struct {
	Before       DriveBefore  `json:"before"`
	NewName      string       `json:"new_name,omitempty"`
	RemoveParent string       `json:"remove_parent,omitempty"`
	Destination  *DriveBefore `json:"destination,omitempty"`
}

func driveName(s string) bool {
	if !utf8.ValidString(s) || strings.TrimSpace(s) == "" || len(s) > 1024 {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func isTrue(v *bool) bool { return v != nil && *v }
func (f DriveBefore) valid() error {
	if !driveWriteID.MatchString(f.ID) || !driveName(f.Name) || strings.TrimSpace(f.MIME) == "" || f.MIME == "application/vnd.google-apps.shortcut" || strings.TrimSpace(f.Owner) == "" || !driveVersion.MatchString(f.Version) || f.Trashed == nil || f.DriveID != "" {
		return errors.New("incomplete, shared-drive or invalid target snapshot")
	}
	if len(f.Parents) != 1 || !driveWriteID.MatchString(f.Parents[0]) {
		return errors.New("ambiguous or unavailable parent; nothing attempted")
	}
	if f.Size != nil && *f.Size < 0 || f.QuotaBytes != nil && *f.QuotaBytes < 0 {
		return errors.New("invalid file size")
	}
	return nil
}
func (p DriveChange) Validate(action string) error {
	if err := p.Before.valid(); err != nil {
		return err
	}
	switch action {
	case "drive.rename":
		if *p.Before.Trashed || !isTrue(p.Before.CanRename) || !driveName(p.NewName) || p.NewName == p.Before.Name || p.RemoveParent != "" || p.Destination != nil {
			return errors.New("invalid or unauthorized rename snapshot")
		}
	case "drive.move":
		if *p.Before.Trashed || !isTrue(p.Before.CanMoveWithinDrive) || p.NewName != "" || p.Destination == nil || p.RemoveParent != p.Before.Parents[0] {
			return errors.New("invalid or unauthorized move snapshot")
		}
		d := p.Destination
		if !driveWriteID.MatchString(d.ID) || d.ID == p.Before.ID || d.ID == p.RemoveParent || !driveName(d.Name) || d.MIME != driveFolderMIME || !driveVersion.MatchString(d.Version) || d.Trashed == nil || *d.Trashed || d.DriveID != "" || !isTrue(d.CanAddChildren) {
			return errors.New("invalid or inaccessible destination snapshot")
		}
	case "drive.trash":
		if *p.Before.Trashed || p.Before.MIME == driveFolderMIME || !isTrue(p.Before.CanTrash) || p.NewName != "" || p.RemoveParent != "" || p.Destination != nil {
			return errors.New("invalid or unauthorized trash snapshot")
		}
	case "drive.restore":
		if !*p.Before.Trashed || p.Before.MIME == driveFolderMIME || !isTrue(p.Before.CanUntrash) || p.NewName != "" || p.RemoveParent != "" || p.Destination != nil {
			return errors.New("invalid or unauthorized restore snapshot")
		}
	default:
		return errors.New("unsupported Drive mutation")
	}
	return nil
}
