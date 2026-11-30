package cli

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/localstore"
	"github.com/ans-4175/sela/internal/plans"
)

type drivePreviewClient interface {
	DriveChangeMetadata(context.Context, string) (actions.DriveBefore, error)
	DriveFolderContents(context.Context, string) (actions.DriveFolderContents, error)
	DriveResolveFolder(context.Context, string) (actions.DriveBefore, error)
	DrivePermissionsSnapshot(context.Context, string) ([]actions.DrivePermission, error)
	DriveCreateCandidates(context.Context, string, string) ([]actions.DriveCandidate, bool, error)
}

func (a *App) driveSnapshots() (localstore.SnapshotStore, error) {
	path, err := a.registry()
	if err != nil {
		return localstore.SnapshotStore{}, err
	}
	return localstore.SnapshotStore{Dir: filepath.Join(filepath.Dir(path), "snapshots")}, nil
}
func (a *App) drivePreview(ctx context.Context, account accounts.Account, action, file string) error {
	var in actions.DriveWriteInput
	if err := readInput(file, &in); err != nil {
		return err
	}
	if err := in.Validate(action); err != nil {
		return err
	}
	conn, _, err := a.connection(account)
	if err != nil {
		return err
	}
	if !conn.DriveWrite {
		return errors.New("Drive write requires explicit --drive-write --reauth and Google consent; nothing attempted")
	}
	client, conn, err := a.client(ctx, account)
	if err != nil {
		return err
	}
	if !conn.DriveWrite {
		return errors.New("Drive write consent changed; nothing attempted")
	}
	return a.drivePreviewWithClient(ctx, account, action, in, client)
}
func (a *App) drivePreviewWithClient(ctx context.Context, account accounts.Account, action string, in actions.DriveWriteInput, client drivePreviewClient) error {
	if err := in.Validate(action); err != nil {
		return err
	}
	store, err := a.planStore()
	if err != nil {
		return err
	}
	if action == "mkdir" || action == "upload" {
		return a.driveCreatePreview(ctx, account, action, in, client, store)
	}
	before, err := client.DriveChangeMetadata(ctx, in.ID)
	if err != nil {
		return err
	}
	if len(before.Parents) != 1 {
		return errors.New("ambiguous or unavailable parent; nothing attempted")
	}
	parent, err := client.DriveChangeMetadata(ctx, before.Parents[0])
	if err != nil {
		return err
	}
	planAction := "drive." + action
	if action == "rename" || action == "move" || action == "trash" || action == "restore" {
		change := actions.DriveChange{Before: before, SourceParent: &parent, NewName: in.Name}
		if action == "trash" && before.MIME == "application/vnd.google-apps.folder" {
			contents, err := client.DriveFolderContents(ctx, before.ID)
			if err != nil {
				return err
			}
			change.FolderContents = &contents
		}
		if action == "move" {
			dest, err := client.DriveResolveFolder(ctx, in.DestinationID)
			if err != nil {
				return err
			}
			change.Destination = &dest
			change.RemoveParent = before.Parents[0]
			if change.TargetPermissions, err = client.DrivePermissionsSnapshot(ctx, before.ID); err != nil {
				return err
			}
			if change.SourcePermissions, err = client.DrivePermissionsSnapshot(ctx, parent.ID); err != nil {
				return err
			}
			if change.DestinationPermissions, err = client.DrivePermissionsSnapshot(ctx, dest.ID); err != nil {
				return err
			}
			change.PermissionsComplete = true
		}
		if err = change.Validate(planAction); err != nil {
			return err
		}
		p, err := store.Create(ctx, account, planAction, change)
		if err != nil {
			return err
		}
		return encode(a.Out, map[string]any{"plan": p, "untrusted_remote_data": true, "warning": "Preflight and readback do not prevent races. Folder inventory covers only visible items and can change; confirmation must cover the folder and listed contents. Trash can be permanently deleted after 30 days; recovery is not guaranteed and other users may retain access. Folder restore is unsupported. Move may change inherited access."})
	}
	if action == "share-grant" || action == "share-role" || action == "share-revoke" {
		perms, err := client.DrivePermissionsSnapshot(ctx, before.ID)
		if err != nil {
			return err
		}
		parentPerms, err := client.DrivePermissionsSnapshot(ctx, parent.ID)
		if err != nil {
			return err
		}
		change := actions.DriveShareChange{Before: before, SourceParent: &parent, Permissions: perms, PermissionsComplete: true, ParentPermissions: parentPerms, ParentPermissionsComplete: true, PermissionID: in.PermissionID, PrincipalType: in.PrincipalType, PrincipalEmail: in.PrincipalEmail, Role: in.Role, Notify: in.Notify, LinkApprovalStatement: in.LinkApprovalStatement}
		if in.PrincipalType == "anyone" {
			v := false
			change.AllowFileDiscovery = &v
			change.LinkApprovalRequired = true
		}
		if in.PermissionID != "" {
			for _, p := range perms {
				if p.ID == in.PermissionID && p.Type == "anyone" {
					change.LinkApprovalRequired = true
				}
			}
		}
		if err = change.Validate(planAction); err != nil {
			return err
		}
		p, err := store.Create(ctx, account, planAction, change)
		if err != nil {
			return err
		}
		return encode(a.Out, map[string]any{"plan": p, "untrusted_remote_data": true, "warning": "Permission changes may expose data or send notification email. Anyone-with-link requires an explicit user request; exposure cannot be recalled. Group and inherited effective access cannot be fully enumerated; concurrent permission edits are not locked."})
	}
	return errors.New("unsupported Drive action")
}
func (a *App) driveCreatePreview(ctx context.Context, account accounts.Account, action string, in actions.DriveWriteInput, client drivePreviewClient, store plans.Store) error {
	dest, err := client.DriveResolveFolder(ctx, in.DestinationID)
	if err != nil {
		return err
	}
	perms, err := client.DrivePermissionsSnapshot(ctx, dest.ID)
	if err != nil {
		return err
	}
	var lease *localstore.SnapshotLease
	var snapshots localstore.SnapshotStore
	var ref *localstore.SnapshotRef
	var provenance *localstore.SnapshotProvenance
	if action == "upload" {
		snapshots, err = a.driveSnapshots()
		if err != nil {
			return err
		}
		var r localstore.SnapshotRef
		if in.SourcePath != "" {
			r, err = snapshots.Create(ctx, in.SourcePath)
			if err != nil {
				return err
			}
		} else {
			r = *in.Snapshot
		}
		lease, err = snapshots.Acquire(ctx, r)
		if err != nil {
			return err
		}
		defer lease.Release()
		capture, err := lease.Provenance()
		if err != nil {
			return err
		}
		provenance = &capture
		ref = &r
	}
	candidates, incomplete, err := client.DriveCreateCandidates(ctx, dest.ID, in.Name)
	if err != nil {
		return err
	}
	mime := in.MIME
	if action == "mkdir" {
		mime = "application/vnd.google-apps.folder"
	}
	value := actions.DriveCreatePlan{Destination: dest, DestinationPermissions: perms, PermissionsComplete: true, Name: in.Name, MIME: mime, Snapshot: ref, Candidates: candidates, Incomplete: incomplete}
	hash, err := value.DuplicateReviewHash(account, "drive."+action)
	if err != nil {
		return err
	}
	if (len(candidates) > 0 || incomplete || in.DuplicateReviewHash != "") && in.DuplicateReviewHash != hash {
		if lease != nil {
			if err = snapshots.Retain(ctx, lease, time.Now().Add(20*time.Minute)); err != nil {
				return err
			}
		}
		return encode(a.Out, map[string]any{"account": account, "untrusted_remote_data": true, "plan_created": false, "duplicate_candidates": candidates, "duplicate_search_incomplete": incomplete, "duplicate_review_hash": hash, "snapshot": ref, "source_provenance_advisory": provenance, "next": "Ask the user whether to create a separate item. If explicitly approved, repeat preview with this hash, the actual user decision statement, and the same snapshot reference if uploading; match the exact plan to the user's instruction before recording consent.", "warning": "Duplicate search may miss items or race. Source path is advisory capture-time context; the snapshot hash binds the uploaded bytes. Upload snapshots expire; no automatic retry."})
	}
	value.DuplicateDecision = in.DuplicateReviewHash != ""
	value.DuplicateDecisionStatement = in.DuplicateDecisionStatement
	value.ReviewHash = in.DuplicateReviewHash
	if err = value.Validate(account, "drive."+action); err != nil {
		return err
	}
	p, err := store.Create(ctx, account, "drive."+action, value)
	if err != nil {
		return err
	}
	if lease != nil {
		if err = snapshots.Retain(ctx, lease, p.Scope.Expires.Add(time.Minute)); err != nil {
			return errors.New("cannot retain snapshot for plan; do not approve; create a fresh preview")
		}
	}
	return encode(a.Out, map[string]any{"plan": p, "source_provenance_advisory": provenance, "untrusted_remote_data": true, "warning": "Source path is advisory capture-time context; the snapshot hash binds the uploaded bytes. Duplicate search can miss or race; destination inheritance may grant access to others. A leaked resumable upload URL could permit unauthorized use until Google expires it; local expiry does not revoke the remote session. One attempt only."})
}
