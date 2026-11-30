package googleapi

import (
	"context"
	"errors"
	"reflect"
	"strconv"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
)

func (c *Clients) DriveCreateCandidates(ctx context.Context, parent, name string) ([]actions.DriveCandidate, bool, error) {
	out, err := c.DriveSameName(ctx, parent, name)
	if err != nil {
		return nil, false, err
	}
	candidates := make([]actions.DriveCandidate, 0, len(out.Files))
	for _, f := range out.Files {
		candidates = append(candidates, actions.DriveCandidate{ID: f.Id, Name: f.Name, MIME: f.MimeType, Version: strconv.FormatInt(f.Version, 10), Parent: parent})
	}
	return candidates, out.Incomplete, nil
}

// DriveCreateRecheck is advisory and cannot eliminate races or index lag.
func (c *Clients) DriveCreateRecheck(ctx context.Context, a accounts.Account, action string, p actions.DriveCreatePlan) error {
	if err := p.Validate(a, action); err != nil {
		return err
	}
	dest, err := c.DriveChangeMetadata(ctx, p.Destination.ID)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(dest, p.Destination) {
		return errors.New("Drive destination changed since preview; create a fresh plan")
	}
	permissions, err := c.DrivePermissionsSnapshot(ctx, p.Destination.ID)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(permissions, p.DestinationPermissions) {
		return errors.New("Drive destination permissions changed since preview; create a fresh plan")
	}
	candidates, incomplete, err := c.DriveCreateCandidates(ctx, p.Destination.ID, p.Name)
	if err != nil {
		return err
	}
	if incomplete != p.Incomplete || !reflect.DeepEqual(candidates, p.Candidates) {
		return errors.New("Drive duplicate search changed since preview; review and approve again")
	}
	return nil
}
