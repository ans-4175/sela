package actions

import (
	"errors"
	"net/mail"
	"strings"
	"unicode/utf8"
)

type DrivePermission struct {
	ID                 string `json:"id"`
	Type               string `json:"type"`
	Email              string `json:"email,omitempty"`
	Domain             string `json:"domain,omitempty"`
	Role               string `json:"role"`
	Inherited          *bool  `json:"inherited"`
	DetailRole         string `json:"detail_role,omitempty"`
	AllowFileDiscovery *bool  `json:"allow_file_discovery,omitempty"`
	PendingOwner       *bool  `json:"pending_owner,omitempty"`
}
type DriveShareChange struct {
	Before                    DriveBefore       `json:"before"`
	SourceParent              *DriveBefore      `json:"source_parent"`
	Permissions               []DrivePermission `json:"permissions_before"`
	ParentPermissions         []DrivePermission `json:"parent_permissions_before"`
	ParentPermissionsComplete bool              `json:"parent_permissions_complete"`
	PermissionsComplete       bool              `json:"permissions_complete"`
	PermissionID              string            `json:"permission_id,omitempty"`
	PrincipalType             string            `json:"principal_type,omitempty"`
	PrincipalEmail            string            `json:"principal_email,omitempty"`
	Role                      string            `json:"role,omitempty"`
	AllowFileDiscovery        *bool             `json:"allow_file_discovery,omitempty"`
	Notify                    *bool             `json:"notify,omitempty"`
	LinkApprovalRequired      bool              `json:"link_approval_required,omitempty"`
	LinkApprovalStatement     string            `json:"link_approval_statement,omitempty"`
}

func validPermissionEmail(s string) bool {
	if !utf8.ValidString(s) || len(s) > 254 || strings.TrimSpace(s) != s || s == "" {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && a.Name == "" && strings.Contains(s, "@")
}
func validLinkStatement(s string) bool {
	return utf8.ValidString(s) && strings.TrimSpace(s) != "" && len(s) <= 4096
}
func validShareRole(s string) bool { return s == "reader" || s == "commenter" || s == "writer" }
func validatePermissionSnapshot(p []DrivePermission) error {
	if p == nil || len(p) > 300 {
		return errors.New("complete bounded permission snapshot required")
	}
	for i, x := range p {
		if !driveWriteID.MatchString(x.ID) || x.Type == "" || x.Role == "" || i > 0 && p[i-1].ID >= x.ID {
			return errors.New("permission snapshot must be valid and uniquely sorted")
		}
	}
	return nil
}
func (p DriveShareChange) Validate(action string) error {
	if err := p.Before.valid(); err != nil {
		return err
	}
	parent := p.SourceParent
	if parent == nil || parent.ID != p.Before.Parents[0] || !driveName(parent.Name) || parent.MIME != driveFolderMIME || !driveVersion.MatchString(parent.Version) || parent.Trashed == nil || parent.DriveID != "" {
		return errors.New("visible exact parent snapshot required")
	}
	if *p.Before.Trashed || !isTrue(p.Before.CanShare) || p.Before.MIME == driveFolderMIME {
		return errors.New("sharing requires a visible non-trashed non-folder target and canShare")
	}
	if !p.PermissionsComplete || !p.ParentPermissionsComplete {
		return errors.New("complete bounded file and parent permission snapshots required")
	}
	if err := validatePermissionSnapshot(p.ParentPermissions); err != nil {
		return err
	}
	if err := validatePermissionSnapshot(p.Permissions); err != nil {
		return err
	}
	ids := map[string]bool{}
	var selected *DrivePermission
	for i := range p.Permissions {
		x := &p.Permissions[i]
		if i > 0 && p.Permissions[i-1].ID >= x.ID {
			return errors.New("permission snapshot must be uniquely sorted")
		}
		if !driveWriteID.MatchString(x.ID) || ids[x.ID] || x.Type == "" || x.Role == "" {
			return errors.New("invalid or duplicate permission snapshot")
		}
		ids[x.ID] = true
		if x.ID == p.PermissionID {
			selected = x
		}
	}
	switch action {
	case "drive.share-grant":
		if p.PermissionID != "" || !validShareRole(p.Role) {
			return errors.New("invalid grant action")
		}
		switch p.PrincipalType {
		case "user", "group":
			if !validPermissionEmail(p.PrincipalEmail) || p.Notify == nil || p.AllowFileDiscovery != nil || p.LinkApprovalRequired || p.LinkApprovalStatement != "" {
				return errors.New("named grant requires explicit email, role and notification decision")
			}
		case "anyone":
			if p.PrincipalEmail != "" || p.Notify != nil || p.AllowFileDiscovery == nil || *p.AllowFileDiscovery || !p.LinkApprovalRequired || !validLinkStatement(p.LinkApprovalStatement) {
				return errors.New("link grant requires the user's explicit request and non-discoverable access")
			}
		default:
			return errors.New("unsupported sharing principal")
		}
		for _, x := range p.Permissions {
			if x.Type == p.PrincipalType && (x.Type == "anyone" || x.Email != "" && strings.EqualFold(x.Email, p.PrincipalEmail)) {
				return errors.New("matching permission already exists; review exact permission instead")
			}
			if x.Type == p.PrincipalType && (x.Type == "user" || x.Type == "group") && x.Email == "" {
				return errors.New("permission principal is hidden; duplicate check is incomplete")
			}
		}
	case "drive.share-role", "drive.share-revoke":
		if selected == nil || selected.Inherited == nil || *selected.Inherited || selected.DetailRole != selected.Role || !validShareRole(selected.Role) || isTrue(selected.PendingOwner) {
			return errors.New("direct non-owner permission must be visible")
		}
		if selected.Type != "user" && selected.Type != "group" && selected.Type != "anyone" {
			return errors.New("unsupported permission type")
		}
		if (selected.Type == "user" || selected.Type == "group") && !validPermissionEmail(selected.Email) {
			return errors.New("permission principal is hidden or invalid")
		}
		if selected.Type == "anyone" && selected.AllowFileDiscovery == nil {
			return errors.New("link discoverability unknown")
		}
		if selected.Type == "anyone" && action == "drive.share-role" && *selected.AllowFileDiscovery {
			return errors.New("indexed public links are not supported; revoke only")
		}
		if p.PrincipalType != "" || p.PrincipalEmail != "" || p.Notify != nil || p.AllowFileDiscovery != nil {
			return errors.New("unexpected permission-change fields")
		}
		if selected.Type == "anyone" {
			if !p.LinkApprovalRequired || !validLinkStatement(p.LinkApprovalStatement) {
				return errors.New("link change requires the user's explicit request")
			}
		} else if p.LinkApprovalRequired || p.LinkApprovalStatement != "" {
			return errors.New("unexpected link review")
		}
		if action == "drive.share-role" {
			if !validShareRole(p.Role) || p.Role == selected.Role {
				return errors.New("explicit different supported role required")
			}
		} else if p.Role != "" {
			return errors.New("revoke cannot set a role")
		}
	default:
		return errors.New("unsupported sharing mutation")
	}
	return nil
}
