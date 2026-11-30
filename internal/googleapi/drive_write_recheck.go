package googleapi

import (
	"context"
	"errors"
	"reflect"

	"github.com/ans-4175/sela/internal/actions"
)

// DriveShareRecheck compares the selected file and a complete direct-permission snapshot.
// It does not establish effective access or prevent races after the reads.
func (c *Clients) DriveShareRecheck(ctx context.Context, action string, plan actions.DriveShareChange) error {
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
	parent, err := c.DriveChangeMetadata(ctx, plan.SourceParent.ID)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(parent, *plan.SourceParent) {
		return errors.New("Drive parent changed since preview; create a fresh plan")
	}
	parentPermissions, err := c.DrivePermissionsSnapshot(ctx, plan.SourceParent.ID)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(parentPermissions, plan.ParentPermissions) {
		return errors.New("Drive parent permissions changed since preview; create a fresh plan")
	}
	permissions, err := c.DrivePermissionsSnapshot(ctx, plan.Before.ID)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(permissions, plan.Permissions) {
		return errors.New("Drive permissions changed since preview; create a fresh plan")
	}
	return nil
}

// DriveChangeRecheck detects observed drift, not concurrent changes after this read.
// The caller must enforce exact approval, consumed state and one mutation attempt.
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
	parent, err := c.DriveChangeMetadata(ctx, plan.SourceParent.ID)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(parent, *plan.SourceParent) {
		return errors.New("Drive source parent changed since preview; create a fresh plan")
	}
	if plan.FolderContents != nil {
		currentContents, err := c.DriveFolderContents(ctx, plan.Before.ID)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(currentContents, *plan.FolderContents) {
			return errors.New("Drive folder contents changed since preview; create a fresh plan")
		}
	}
	if plan.Destination != nil {
		dest, err := c.DriveChangeMetadata(ctx, plan.Destination.ID)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(dest, *plan.Destination) {
			return errors.New("Drive destination changed since preview; create a fresh plan")
		}
		targetPermissions, err := c.DrivePermissionsSnapshot(ctx, plan.Before.ID)
		if err != nil {
			return err
		}
		srcPermissions, err := c.DrivePermissionsSnapshot(ctx, plan.SourceParent.ID)
		if err != nil {
			return err
		}
		dstPermissions, err := c.DrivePermissionsSnapshot(ctx, plan.Destination.ID)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(targetPermissions, plan.TargetPermissions) || !reflect.DeepEqual(srcPermissions, plan.SourcePermissions) || !reflect.DeepEqual(dstPermissions, plan.DestinationPermissions) {
			return errors.New("Drive parent permissions changed since preview; create a fresh plan")
		}
	}
	return nil
}
