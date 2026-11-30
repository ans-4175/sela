package googleapi

import (
	"context"
	"errors"
	"reflect"

	"github.com/ans-4175/sela/internal/actions"
)

// DriveChangeRecheck detects observed drift, not concurrent changes after this read.
// A caller must still enforce exact approval, consumed state and one mutation attempt.
func (c *Clients) DriveChangeRecheck(ctx context.Context, action string, plan actions.DriveChange) error {
	if err := plan.Validate(action); err != nil {
		return err
	}
	current, err := c.DriveChangeMetadata(ctx, plan.Before.ID)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(current, plan.Before) {
		return errors.New("Drive target changed since preview; create a fresh plan")
	}
	if plan.Destination != nil {
		dest, err := c.DriveChangeMetadata(ctx, plan.Destination.ID)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(dest, *plan.Destination) {
			return errors.New("Drive destination changed since preview; create a fresh plan")
		}
	}
	return nil
}
