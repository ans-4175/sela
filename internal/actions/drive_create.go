package actions

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime"
	"strings"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/localstore"
)

type DriveCandidate struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	MIME    string `json:"mime_type"`
	Version string `json:"version"`
	Parent  string `json:"parent"`
}
type DriveCreatePlan struct {
	Destination                DriveBefore             `json:"destination"`
	DestinationPermissions     []DrivePermission       `json:"destination_permissions"`
	PermissionsComplete        bool                    `json:"permissions_complete"`
	Name                       string                  `json:"name"`
	MIME                       string                  `json:"mime_type"`
	Snapshot                   *localstore.SnapshotRef `json:"snapshot,omitempty"`
	Candidates                 []DriveCandidate        `json:"duplicate_candidates"`
	Incomplete                 bool                    `json:"duplicate_search_incomplete"`
	DuplicateDecision          bool                    `json:"duplicate_decision"`
	DuplicateDecisionStatement string                  `json:"duplicate_decision_statement,omitempty"`
	ReviewHash                 string                  `json:"duplicate_review_hash,omitempty"`
}

func (p DriveCreatePlan) DuplicateReviewHash(a accounts.Account, action string) (string, error) {
	data, err := json.Marshal(struct {
		Account                accounts.Account        `json:"account"`
		Action                 string                  `json:"action"`
		Destination            DriveBefore             `json:"destination"`
		DestinationPermissions []DrivePermission       `json:"destination_permissions"`
		PermissionsComplete    bool                    `json:"permissions_complete"`
		Name                   string                  `json:"name"`
		MIME                   string                  `json:"mime_type"`
		Snapshot               *localstore.SnapshotRef `json:"snapshot,omitempty"`
		Candidates             []DriveCandidate        `json:"candidates"`
		Incomplete             bool                    `json:"incomplete"`
	}{a, action, p.Destination, p.DestinationPermissions, p.PermissionsComplete, p.Name, p.MIME, p.Snapshot, p.Candidates, p.Incomplete})
	if err != nil {
		return "", errors.New("cannot bind duplicate review")
	}
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:]), nil
}
func (p DriveCreatePlan) Validate(a accounts.Account, action string) error {
	if a.Validate() != nil || !driveName(p.Name) || len(p.Name) > 512 || !utf8MIME(p.MIME) {
		return errors.New("invalid account, name or MIME type")
	}
	d := p.Destination
	if !driveWriteID.MatchString(d.ID) || d.ID == "root" || !driveName(d.Name) || d.MIME != driveFolderMIME || !driveVersion.MatchString(d.Version) || d.Trashed == nil || *d.Trashed || d.DriveID != "" || !isTrue(d.CanAddChildren) || strings.TrimSpace(d.Owner) == "" {
		return errors.New("invalid or inaccessible destination snapshot")
	}
	if !p.PermissionsComplete {
		return errors.New("complete destination permission snapshot required")
	}
	if err := validatePermissionSnapshot(p.DestinationPermissions); err != nil {
		return err
	}
	switch action {
	case "drive.mkdir":
		if p.MIME != driveFolderMIME || p.Snapshot != nil {
			return errors.New("folder creation cannot include uploaded content")
		}
	case "drive.upload":
		if strings.HasPrefix(p.MIME, "application/vnd.google-apps.") || p.Snapshot == nil || p.Snapshot.Validate() != nil {
			return errors.New("upload requires approved private snapshot and a non-Workspace MIME")
		}
	default:
		return errors.New("unsupported Drive create action")
	}
	if p.Candidates == nil || len(p.Candidates) > 200 {
		return errors.New("bounded duplicate snapshot required")
	}
	for i, c := range p.Candidates {
		if !driveWriteID.MatchString(c.ID) || !driveName(c.Name) || c.Name != p.Name || !utf8MIME(c.MIME) || !driveVersion.MatchString(c.Version) || c.Parent != d.ID || i > 0 && p.Candidates[i-1].ID >= c.ID {
			return errors.New("invalid duplicate candidate snapshot")
		}
	}
	h, err := p.DuplicateReviewHash(a, action)
	if err != nil {
		return err
	}
	if len(p.Candidates) > 0 || p.Incomplete {
		if !p.DuplicateDecision || !validLinkStatement(p.DuplicateDecisionStatement) || p.ReviewHash != h {
			return errors.New("duplicate candidates or incomplete search require exact user decision")
		}
	} else if p.DuplicateDecision != (p.ReviewHash != "") || p.DuplicateDecision && (p.ReviewHash != h || !validLinkStatement(p.DuplicateDecisionStatement)) || !p.DuplicateDecision && p.DuplicateDecisionStatement != "" {
		return errors.New("invalid duplicate decision")
	}
	return nil
}
func utf8MIME(s string) bool {
	if len(s) > 255 || s == "" || strings.TrimSpace(s) != s {
		return false
	}
	typ, params, err := mime.ParseMediaType(s)
	return err == nil && typ == s && len(params) == 0 && strings.Contains(s, "/")
}
