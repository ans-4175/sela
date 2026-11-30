package actions

import (
	"errors"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/ans-4175/sela/internal/localstore"
)

type DriveWriteInput struct {
	ID                         string                  `json:"id,omitempty"`
	Name                       string                  `json:"name,omitempty"`
	DestinationID              string                  `json:"destination_id,omitempty"`
	MIME                       string                  `json:"mime_type,omitempty"`
	SourcePath                 string                  `json:"source_path,omitempty"`
	Snapshot                   *localstore.SnapshotRef `json:"snapshot,omitempty"`
	DuplicateReviewHash        string                  `json:"duplicate_review_hash,omitempty"`
	DuplicateDecisionStatement string                  `json:"duplicate_decision_statement,omitempty"`
	PermissionID               string                  `json:"permission_id,omitempty"`
	PrincipalType              string                  `json:"principal_type,omitempty"`
	PrincipalEmail             string                  `json:"principal_email,omitempty"`
	Role                       string                  `json:"role,omitempty"`
	Notify                     *bool                   `json:"notify,omitempty"`
	LinkApprovalStatement      string                  `json:"link_approval_statement,omitempty"`
}

func hashOrEmpty(s string) bool {
	return s == "" || len(s) == 64 && strings.Trim(s, "0123456789abcdef") == ""
}
func (p DriveWriteInput) Validate(action string) error {
	if !utf8.ValidString(p.LinkApprovalStatement) || len(p.LinkApprovalStatement) > 4096 || !hashOrEmpty(p.DuplicateReviewHash) {
		return errors.New("invalid approval statement or duplicate review hash")
	}
	if p.DuplicateReviewHash != "" && !validLinkStatement(p.DuplicateDecisionStatement) || p.DuplicateReviewHash == "" && p.DuplicateDecisionStatement != "" {
		return errors.New("duplicate review hash requires the actual user decision statement")
	}
	createFields := p.DestinationID != "" || p.MIME != "" || p.SourcePath != "" || p.Snapshot != nil || p.DuplicateReviewHash != "" || p.DuplicateDecisionStatement != ""
	shareFields := p.PermissionID != "" || p.PrincipalType != "" || p.PrincipalEmail != "" || p.Role != "" || p.Notify != nil || p.LinkApprovalStatement != ""
	switch action {
	case "rename":
		if !driveWriteID.MatchString(p.ID) || !driveName(p.Name) || createFields || shareFields {
			return errors.New("rename requires exact id and new name only")
		}
	case "move":
		if !driveWriteID.MatchString(p.ID) || !driveWriteID.MatchString(p.DestinationID) || p.Name != "" || p.MIME != "" || p.SourcePath != "" || p.Snapshot != nil || p.DuplicateReviewHash != "" || shareFields {
			return errors.New("move requires exact id and destination_id only")
		}
	case "trash", "restore":
		if !driveWriteID.MatchString(p.ID) || p.Name != "" || createFields || shareFields {
			return errors.New("trash/restore requires exact id only")
		}
	case "mkdir":
		if p.ID != "" || !driveWriteID.MatchString(p.DestinationID) || !driveName(p.Name) || len(p.Name) > 512 || p.MIME != "" || p.SourcePath != "" || p.Snapshot != nil || shareFields {
			return errors.New("mkdir requires exact destination_id and name")
		}
	case "upload":
		if p.ID != "" || !driveWriteID.MatchString(p.DestinationID) || !driveName(p.Name) || len(p.Name) > 512 || !utf8MIME(p.MIME) || strings.HasPrefix(p.MIME, "application/vnd.google-apps.") || shareFields {
			return errors.New("upload requires destination_id, name and valid non-Workspace MIME")
		}
		if (p.SourcePath == "") == (p.Snapshot == nil) {
			return errors.New("upload requires exactly one source_path or existing snapshot")
		}
		if p.SourcePath != "" && (!filepath.IsAbs(p.SourcePath) || filepath.Clean(p.SourcePath) != p.SourcePath || p.SourcePath == "/") {
			return errors.New("upload source requires an explicit clean absolute path")
		}
		if p.Snapshot != nil && p.Snapshot.Validate() != nil {
			return errors.New("invalid snapshot reference")
		}
		if p.SourcePath != "" && p.DuplicateReviewHash != "" {
			return errors.New("duplicate review must use the existing snapshot, not reread the source")
		}
	case "share-grant":
		if !driveWriteID.MatchString(p.ID) || p.Name != "" || createFields || p.PermissionID != "" || !validShareRole(p.Role) {
			return errors.New("invalid share-grant input")
		}
		if p.PrincipalType == "user" || p.PrincipalType == "group" {
			if !validPermissionEmail(p.PrincipalEmail) || p.Notify == nil || p.LinkApprovalStatement != "" {
				return errors.New("named grant requires recipient and notification decision")
			}
		} else if p.PrincipalType == "anyone" {
			if p.PrincipalEmail != "" || p.Notify != nil || !validLinkStatement(p.LinkApprovalStatement) {
				return errors.New("link grant requires an explicit user request for link access")
			}
		} else {
			return errors.New("unsupported sharing principal")
		}
	case "share-role", "share-revoke":
		if !driveWriteID.MatchString(p.ID) || !driveWriteID.MatchString(p.PermissionID) || p.Name != "" || createFields || p.PrincipalType != "" || p.PrincipalEmail != "" || p.Notify != nil {
			return errors.New("permission change requires exact file and permission IDs")
		}
		if action == "share-role" && !validShareRole(p.Role) || action == "share-revoke" && p.Role != "" {
			return errors.New("invalid role for permission action")
		}
	default:
		return errors.New("unsupported Drive write action")
	}
	return nil
}
