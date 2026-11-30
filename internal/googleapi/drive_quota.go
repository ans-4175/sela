package googleapi

import (
	"context"
	"errors"
)

type DriveQuota struct {
	Limit             *int64 `json:"limit_bytes"`
	Usage             *int64 `json:"usage_bytes"`
	UsageInDrive      *int64 `json:"usage_in_drive_bytes"`
	UsageInDriveTrash *int64 `json:"usage_in_drive_trash_bytes"`
	Note              string `json:"note"`
}

func knownPositive(n int64) *int64 {
	if n <= 0 {
		return nil
	}
	return &n
}
func (c *Clients) DriveQuota(ctx context.Context) (DriveQuota, error) {
	var out DriveQuota
	about, err := c.readDrive.About.Get().Fields("storageQuota(limit,usage,usageInDrive,usageInDriveTrash)").Context(ctx).Do()
	if err != nil {
		return out, safe(err)
	}
	if about == nil || about.StorageQuota == nil {
		return out, errors.New("Drive quota unavailable")
	}
	q := about.StorageQuota
	out = DriveQuota{Limit: knownPositive(q.Limit), Usage: knownPositive(q.Usage), UsageInDrive: knownPositive(q.UsageInDrive), UsageInDriveTrash: knownPositive(q.UsageInDriveTrash), Note: "Null means unavailable, unlimited, or zero; account usage may include non-Drive data and cannot be inferred from listed files."}
	return out, nil
}
