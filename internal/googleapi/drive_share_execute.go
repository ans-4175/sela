package googleapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/plans"
)

// DrivePerformShare requires a durably consumed exact plan; access outcomes can differ
// from direct permission changes because inheritance and groups are not enumerated.
func (c *Clients) DrivePerformShare(ctx context.Context, p plans.Plan) (json.RawMessage, error) {
	if p.State != "executing" || p.AttemptedAt == nil || p.ApprovedAt == nil || p.Approval == nil || p.Approval.Method != "agent_attested_chat" || p.Approval.Validate() != nil || p.Approval.PlanHash != p.Hash || p.Hash != plans.Digest(p.Scope) || p.Scope.Account.Validate() != nil || p.Scope.Expires.Sub(p.Scope.Created) != 15*time.Minute || !time.Now().Before(p.Scope.Expires) {
		return nil, errors.New("invalid, unapproved or expired consumed plan")
	}
	switch p.Scope.Action {
	case "drive.share-grant", "drive.share-role", "drive.share-revoke":
	default:
		return nil, errors.New("unsupported Drive permission action")
	}
	var change actions.DriveShareChange
	d := json.NewDecoder(bytes.NewReader(p.Scope.Payload))
	d.DisallowUnknownFields()
	if d.Decode(&change) != nil {
		return nil, errors.New("invalid Drive sharing payload")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return nil, errors.New("invalid Drive sharing payload")
	}
	if err := change.Validate(p.Scope.Action); err != nil {
		return nil, err
	}
	bounded, cancel := context.WithDeadline(ctx, p.Scope.Expires)
	defer cancel()
	if err := c.DriveShareRecheck(bounded, p.Scope.Action, change); err != nil {
		return nil, err
	}
	if bounded.Err() != nil || !time.Now().Before(p.Scope.Expires) {
		return nil, errors.New("Drive plan expired before request")
	}
	u := url.URL{Scheme: "https", Host: "www.googleapis.com", Path: "/drive/v3/files/" + change.Before.ID + "/permissions"}
	q := u.Query()
	q.Set("supportsAllDrives", "false")
	var method string
	payload := map[string]any{}
	permissionID := change.PermissionID
	switch p.Scope.Action {
	case "drive.share-grant":
		method = http.MethodPost
		q.Set("fields", "id")
		payload["type"] = change.PrincipalType
		payload["role"] = change.Role
		if change.PrincipalType == "anyone" {
			payload["allowFileDiscovery"] = false
		} else {
			payload["emailAddress"] = change.PrincipalEmail
			q.Set("sendNotificationEmail", strconv.FormatBool(*change.Notify))
		}
	case "drive.share-role":
		method = http.MethodPatch
		u.Path += "/" + permissionID
		q.Set("fields", "id")
		payload["role"] = change.Role
	case "drive.share-revoke":
		method = http.MethodDelete
		u.Path += "/" + permissionID
	}
	u.RawQuery = q.Encode()
	var body io.Reader
	if method != http.MethodDelete {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, errors.New("invalid permission payload")
		}
		body = bytes.NewReader(b)
	}
	res, err := c.driveCreateRequest(bounded, method, &u, body, "application/json", nil)
	if err != nil {
		return nil, errors.New("Drive permission outcome unknown; response withheld")
	}
	if res == nil || res.Body == nil {
		return nil, errors.New("Drive permission outcome unknown")
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		res.Body.Close()
		return nil, fmt.Errorf("Drive permission request rejected or unknown (HTTP %d); response withheld", res.StatusCode)
	}
	if method == http.MethodDelete {
		res.Body.Close()
	} else {
		var result struct {
			ID string `json:"id"`
		}
		dec := json.NewDecoder(res.Body)
		err = dec.Decode(&result)
		if err == nil {
			var x any
			if dec.Decode(&x) != io.EOF {
				err = errors.New("trailing data")
			}
		}
		res.Body.Close()
		if err != nil || !ValidDriveID(result.ID) || (permissionID != "" && permissionID != result.ID) {
			return nil, errors.New("Drive permission response ambiguous; reconcile")
		}
		permissionID = result.ID
	}
	receipt := driveUnknownReceipt(change.Before.ID, permissionID, "permission_response_received")
	after, err := c.DrivePermissionsSnapshot(bounded, change.Before.ID)
	if err != nil {
		return receipt, errors.New("Drive permission readback unavailable; reconcile")
	}
	var found *actions.DrivePermission
	for i := range after {
		if after[i].ID == permissionID {
			found = &after[i]
			break
		}
	}
	if p.Scope.Action == "drive.share-revoke" {
		if found != nil {
			return receipt, errors.New("Drive permission readback differs; reconcile")
		}
	} else {
		if found == nil || found.Role != change.Role || found.Inherited == nil || *found.Inherited || found.DetailRole != found.Role {
			return receipt, errors.New("Drive permission readback differs or direct provenance is unknown; reconcile")
		}
		if p.Scope.Action == "drive.share-role" {
			var old *actions.DrivePermission
			for i := range change.Permissions {
				if change.Permissions[i].ID == permissionID {
					old = &change.Permissions[i]
					break
				}
			}
			if old == nil || found.Type != old.Type || !strings.EqualFold(found.Email, old.Email) {
				return receipt, errors.New("Drive permission principal changed; reconcile")
			}
		}
		if p.Scope.Action == "drive.share-grant" {
			if found.Type != change.PrincipalType || (found.Type != "anyone" && !strings.EqualFold(found.Email, change.PrincipalEmail)) || (found.Type == "anyone" && (found.AllowFileDiscovery == nil || *found.AllowFileDiscovery)) {
				return receipt, errors.New("Drive permission readback differs; reconcile")
			}
		}
	}
	return json.Marshal(map[string]any{"file_id": change.Before.ID, "permission_id": permissionID, "action": p.Scope.Action, "provider_write_succeeded": true, "direct_permission_readback_verified": true, "warning": "Group or inherited access can differ; concurrent permission changes are not locked."})
}
