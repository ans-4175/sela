package googleapi

import (
	"context"
	"errors"

	"github.com/ans-4175/sela/internal/actions"
)

// DriveResolveFolder translates the account-bound root alias to an exact ID
// before a mutation plan is created; plans never store the alias as a target.
func (c *Clients) DriveResolveFolder(ctx context.Context, id string) (actions.DriveBefore, error) {
	if !ValidDriveID(id) {
		return actions.DriveBefore{}, errors.New("explicit folder ID required")
	}
	if id == "root" {
		r, err := c.readDrive.Files.Get("root").Fields("id").Context(ctx).Do()
		if err != nil {
			return actions.DriveBefore{}, safe(err)
		}
		if r == nil || !ValidDriveID(r.Id) || r.Id == "root" {
			return actions.DriveBefore{}, errors.New("cannot resolve exact root folder ID")
		}
		id = r.Id
	}
	return c.DriveChangeMetadata(ctx, id)
}
