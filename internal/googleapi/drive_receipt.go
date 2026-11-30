package googleapi

import (
	"encoding/json"

	"github.com/ans-4175/sela/internal/plans"
)

func driveUnknownReceipt(fileID, permissionID, stage string) json.RawMessage {
	b, _ := json.Marshal(plans.DriveUnknownReceipt{FileID: fileID, PermissionID: permissionID, Stage: stage})
	return b
}
