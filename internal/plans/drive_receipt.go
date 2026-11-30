package plans

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
)

var driveReceiptID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

type DriveUnknownReceipt struct {
	FileID       string `json:"file_id"`
	PermissionID string `json:"permission_id,omitempty"`
	Stage        string `json:"stage"`
}

func (r DriveUnknownReceipt) Validate(action string) error {
	if !driveReceiptID.MatchString(r.FileID) || r.FileID == "root" {
		return errors.New("invalid Drive receipt")
	}
	switch action {
	case "drive.mkdir", "drive.upload":
		if r.Stage != "create_response_received" || r.PermissionID != "" {
			return errors.New("invalid create receipt")
		}
	case "drive.rename", "drive.move", "drive.trash", "drive.restore":
		if r.Stage != "change_response_received" || r.PermissionID != "" {
			return errors.New("invalid change receipt")
		}
	case "drive.share-grant", "drive.share-role", "drive.share-revoke":
		if r.Stage != "permission_response_received" || !driveReceiptID.MatchString(r.PermissionID) {
			return errors.New("invalid permission receipt")
		}
	default:
		return errors.New("unsupported Drive receipt")
	}
	return nil
}
func safeDriveUnknownReceipt(action string, payload, data json.RawMessage) json.RawMessage {
	if len(data) == 0 || len(data) > 2048 {
		return nil
	}
	var r DriveUnknownReceipt
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil || r.Validate(action) != nil {
		return nil
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return nil
	}
	switch action {
	case "drive.rename", "drive.move", "drive.trash", "drive.restore", "drive.share-grant", "drive.share-role", "drive.share-revoke":
		var target struct {
			Before struct {
				ID string `json:"id"`
			} `json:"before"`
			PermissionID string `json:"permission_id"`
		}
		if json.Unmarshal(payload, &target) != nil || target.Before.ID != r.FileID {
			return nil
		}
		if (action == "drive.share-role" || action == "drive.share-revoke") && target.PermissionID != r.PermissionID {
			return nil
		}
	}
	out, err := json.Marshal(r)
	if err != nil {
		return nil
	}
	return out
}
