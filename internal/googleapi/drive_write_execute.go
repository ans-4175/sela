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
	"time"

	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/plans"
)

// DrivePerformChange expects a durably consumed exact plan. It performs one PATCH
// after read-only drift checks. Reads and PATCH are not an atomic transaction.
func (c *Clients) DrivePerformChange(ctx context.Context, p plans.Plan) (json.RawMessage, error) {
	if p.State != "executing" || p.AttemptedAt == nil || p.ApprovedAt == nil || p.Approval == nil || p.Approval.Method != "agent_attested_chat" || p.Approval.Validate() != nil || p.Approval.PlanHash != p.Hash || p.Hash != plans.Digest(p.Scope) || p.Scope.Account.Validate() != nil || p.Scope.Expires.Sub(p.Scope.Created) != 15*time.Minute || !time.Now().Before(p.Scope.Expires) {
		return nil, errors.New("invalid, unapproved or expired consumed plan")
	}
	switch p.Scope.Action {
	case "drive.rename", "drive.move", "drive.trash", "drive.restore":
	default:
		return nil, errors.New("unsupported Drive change")
	}
	var change actions.DriveChange
	d := json.NewDecoder(bytes.NewReader(p.Scope.Payload))
	d.DisallowUnknownFields()
	if d.Decode(&change) != nil {
		return nil, errors.New("invalid Drive change payload")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return nil, errors.New("invalid Drive change payload")
	}
	if err := change.Validate(p.Scope.Action); err != nil {
		return nil, err
	}
	bounded, cancel := context.WithDeadline(ctx, p.Scope.Expires)
	defer cancel()
	if err := c.DriveChangeRecheck(bounded, p.Scope.Action, change); err != nil {
		return nil, err
	}
	if bounded.Err() != nil || !time.Now().Before(p.Scope.Expires) {
		return nil, errors.New("Drive plan expired before request")
	}
	u := url.URL{Scheme: "https", Host: "www.googleapis.com", Path: "/drive/v3/files/" + change.Before.ID}
	q := u.Query()
	q.Set("fields", "id")
	q.Set("supportsAllDrives", "false")
	payload := map[string]any{}
	switch p.Scope.Action {
	case "drive.rename":
		payload["name"] = change.NewName
	case "drive.move":
		q.Set("addParents", change.Destination.ID)
		q.Set("removeParents", change.RemoveParent)
	case "drive.trash":
		payload["trashed"] = true
	case "drive.restore":
		payload["trashed"] = false
	}
	u.RawQuery = q.Encode()
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, errors.New("invalid Drive change payload")
	}
	req, err := http.NewRequestWithContext(bounded, http.MethodPatch, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("cannot construct Drive change")
	}
	req.Header.Set("Content-Type", "application/json")
	if c.writeDriveHTTP == nil {
		return nil, errors.New("Drive client unavailable")
	}
	req.Close = true
	res, err := c.writeDriveHTTP.Do(req)
	if err != nil {
		return nil, errors.New("Drive write outcome unknown; response withheld")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("Drive write rejected or unknown (HTTP %d); response withheld", res.StatusCode)
	}
	var result struct {
		ID string `json:"id"`
	}
	decoder := json.NewDecoder(res.Body)
	if decoder.Decode(&result) != nil || result.ID != change.Before.ID {
		return nil, errors.New("Drive write response ambiguous; reconcile")
	}
	if decoder.Decode(&extra) != io.EOF {
		return nil, errors.New("Drive write response ambiguous; reconcile")
	}
	receipt := driveUnknownReceipt(change.Before.ID, "", "change_response_received")
	after, err := c.DriveChangeMetadata(bounded, change.Before.ID)
	if err != nil {
		return receipt, errors.New("Drive write readback unavailable; reconcile")
	}
	if after.Owner != change.Before.Owner || after.DriveID != "" || after.Trashed == nil || len(after.Parents) != 1 {
		return receipt, errors.New("Drive readback identity, ownership or location differs; reconcile")
	}
	switch p.Scope.Action {
	case "drive.rename":
		if after.Name != change.NewName || *after.Trashed || after.Parents[0] != change.Before.Parents[0] {
			return receipt, errors.New("Drive readback differs; reconcile")
		}
	case "drive.move":
		if *after.Trashed || after.Parents[0] != change.Destination.ID {
			return receipt, errors.New("Drive readback differs; reconcile")
		}
	case "drive.trash":
		if !*after.Trashed || after.Parents[0] != change.Before.Parents[0] {
			return receipt, errors.New("Drive readback differs; reconcile")
		}
	case "drive.restore":
		if *after.Trashed || after.Parents[0] != change.Before.Parents[0] {
			return receipt, errors.New("Drive readback differs; reconcile")
		}
	}
	if change.FolderContents != nil {
		for _, item := range change.FolderContents.Items {
			child, err := c.DriveChangeMetadata(bounded, item.ID)
			if err != nil || child.ID != item.ID || child.Owner != item.Owner || child.Trashed == nil || !*child.Trashed || len(child.Parents) != 1 || child.Parents[0] != item.Parent {
				return receipt, errors.New("folder contents readback incomplete or changed; reconcile")
			}
		}
	}
	return json.Marshal(map[string]any{"file_id": result.ID, "action": p.Scope.Action, "provider_write_succeeded": true, "readback_verified": true, "warning": "Readback and preflight do not prevent concurrent changes; folder results cover only observed descendants."})
}
