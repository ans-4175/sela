package cli

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/localstore"
	"github.com/ans-4175/sela/internal/plans"
	"strings"
	"time"
)

func isSheetsWriteAction(action string) bool {
	return strings.HasPrefix(action, "sheets.") && action != "sheets.read"
}

func isDocsWriteAction(action string) bool {
	return strings.HasPrefix(action, "docs.") && action != "docs.read"
}

func isDriveWriteAction(action string) bool {
	switch action {
	case "drive.rename", "drive.move", "drive.trash", "drive.restore", "drive.mkdir", "drive.upload", "drive.share-grant", "drive.share-role", "drive.share-revoke":
		return true
	}
	return false
}

func (a *App) planCommand(ctx context.Context, cmd string, account accounts.Account, id string, approval plans.ChatApproval) error {
	store, e := a.planStore()
	if e != nil {
		return e
	}
	p, e := store.Load(ctx, id)
	if e != nil {
		return e
	}
	if p.Scope.Account != account {
		return errors.New("plan account mismatch")
	}
	if cmd == "show" {
		return encode(a.Out, p)
	}
	if cmd == "approve" {
		if e = store.Approve(ctx, id, account, approval); e != nil {
			return e
		}
		p, e = store.Load(ctx, id)
		if e != nil {
			return e
		}
		return encode(a.Out, p)
	}
	if p.State != "approved" || p.AttemptedAt != nil || !time.Now().Before(p.Scope.Expires) {
		return errors.New("plan must be approved, unattempted and unexpired before credential/API access")
	}
	if p.Scope.Action == "mail.mark-read" || p.Scope.Action == "mail.trash" || p.Scope.Action == "mail.trash-batch" {
		conn, _, err := a.connection(account)
		if err != nil {
			return err
		}
		if !conn.MailModify {
			return errors.New("mail mutation requires explicit --mail-modify consent; nothing attempted")
		}
	}
	if p.Scope.Action == "contacts.create" || p.Scope.Action == "contacts.update" {
		if err := a.requireContacts(account); err != nil {
			return err
		}
	}
	if isSheetsWriteAction(p.Scope.Action) || isDocsWriteAction(p.Scope.Action) {
		if err := a.requireSheetsDocs(account, p.Scope.Action); err != nil {
			return err
		}
	}
	var lease *localstore.SnapshotLease
	if isDriveWriteAction(p.Scope.Action) {
		conn, _, err := a.connection(account)
		if err != nil {
			return err
		}
		if !conn.DriveWrite {
			return errors.New("Drive write requires explicit --drive-write consent; nothing attempted")
		}
		if p.Scope.Action == "drive.upload" {
			var create actions.DriveCreatePlan
			if json.Unmarshal(p.Scope.Payload, &create) != nil || create.Validate(account, p.Scope.Action) != nil || create.Snapshot == nil {
				return errors.New("invalid upload plan; nothing attempted")
			}
			snapshots, err := a.driveSnapshots()
			if err != nil {
				return err
			}
			lease, err = snapshots.Acquire(ctx, *create.Snapshot)
			if err != nil {
				return err
			}
			defer lease.Release()
		}
	}
	client, conn, e := a.client(ctx, account)
	if e != nil {
		return e
	}
	if (p.Scope.Action == "mail.mark-read" || p.Scope.Action == "mail.trash" || p.Scope.Action == "mail.trash-batch") && !conn.MailModify {
		return errors.New("mail mutation requires explicit --mail-modify consent; nothing attempted")
	}
	if (p.Scope.Action == "contacts.create" || p.Scope.Action == "contacts.update") && !conn.Contacts {
		return errors.New("contacts consent changed; nothing attempted")
	}
	if isDriveWriteAction(p.Scope.Action) && !conn.DriveWrite {
		return errors.New("Drive write consent changed; nothing attempted")
	}
	if (p.Scope.Action == "calendar.create" || p.Scope.Action == "calendar.update" || p.Scope.Action == "calendar.delete") && !conn.CalendarWrite {
		return errors.New("calendar write profile was not explicitly consented; nothing attempted")
	}
	if isSheetsWriteAction(p.Scope.Action) && !conn.Sheets || isDocsWriteAction(p.Scope.Action) && !conn.Docs || p.Scope.Action == "docs.create" && !conn.DriveWrite {
		return errors.New("Sheets/Docs consent changed; nothing attempted")
	}
	if p.Scope.Action == "mail.trash-batch" {
		// Expiry bounds in-flight reads/writes as well as the start of each item.
		// A deadline during a provider call leaves that claimed item unknown.
		batchCtx, cancel := context.WithDeadline(ctx, p.Scope.Expires)
		defer cancel()
		result, err := store.ExecuteTrashBatch(batchCtx, id, account, func(batch actions.TrashBatch, index int) error {
			_, err := client.TrashBatchItem(batchCtx, batch, index)
			return err
		})
		if err != nil {
			return err
		}
		return encode(a.Out, result)
	}
	result, e := store.Execute(ctx, id, account, func(p plans.Plan) (json.RawMessage, error) {
		if p.Scope.Action == "drive.upload" {
			if lease == nil {
				return nil, errors.New("upload snapshot lease missing")
			}
			return client.DrivePerformCreate(ctx, p, lease.Data)
		}
		if p.Scope.Action == "drive.mkdir" {
			return client.DrivePerformCreate(ctx, p, nil)
		}
		if p.Scope.Action == "drive.rename" || p.Scope.Action == "drive.move" || p.Scope.Action == "drive.trash" || p.Scope.Action == "drive.restore" {
			return client.DrivePerformChange(ctx, p)
		}
		if p.Scope.Action == "drive.share-grant" || p.Scope.Action == "drive.share-role" || p.Scope.Action == "drive.share-revoke" {
			return client.DrivePerformShare(ctx, p)
		}
		return client.Perform(ctx, p)
	})
	if e != nil {
		return e
	}
	return encode(a.Out, result)
}
