package googleapi

import (
	"context"
	"errors"

	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
)

func (c *Clients) DriveMetadata(ctx context.Context, id string) (*drive.File, error) {
	if !ValidDriveID(id) {
		return nil, errors.New("exact Drive file ID required")
	}
	file, err := c.readDrive.Files.Get(id).Fields(googleapi.Field(driveFields)).Context(ctx).Do()
	if err != nil {
		return nil, safe(err)
	}
	if file == nil || file.Id != id {
		return nil, errors.New("Drive returned unexpected file identity")
	}
	if file.Trashed || file.DriveId != "" {
		return nil, errors.New("Drive item is trashed or in a shared drive; outside v1 coverage")
	}
	return sanitizeDriveFile(file), nil
}
