package cli

import (
	"context"
	"errors"
	"strings"

	"github.com/ans-4175/sela/internal/accounts"
)

func (a *App) driveCommand(ctx context.Context, account accounts.Account, cmd, query, folder, id, page, before, format, out string, limit int64) error {
	conn, _, err := a.connection(account)
	if err != nil {
		return err
	}
	if !conn.DriveReadonly {
		return errors.New("Drive requires explicit --drive-readonly --reauth and Google consent; nothing attempted")
	}
	client, conn, err := a.client(ctx, account)
	if err != nil {
		return err
	}
	if !conn.DriveReadonly {
		return errors.New("Drive consent changed; nothing attempted")
	}
	switch cmd {
	case "search":
		result, err := client.DriveSearchBefore(ctx, query, folder, page, before, limit)
		if err != nil {
			return err
		}
		return encode(a.Out, map[string]any{"account": account, "untrusted_remote_data": true, "data": result})
	case "list":
		result, err := client.DriveListFolder(ctx, folder, page, before, limit)
		if err != nil {
			return err
		}
		return encode(a.Out, map[string]any{"account": account, "untrusted_remote_data": true, "data": result})
	case "get":
		result, err := client.DriveMetadata(ctx, id)
		if err != nil {
			return err
		}
		return encode(a.Out, map[string]any{"account": account, "untrusted_remote_data": true, "data": result})
	case "trash-list":
		result, err := client.DriveTrashList(ctx, page, limit)
		if err != nil {
			return err
		}
		return encode(a.Out, map[string]any{"account": account, "untrusted_remote_data": true, "data": result, "warning": "Trash may be permanently cleared by retention policies; listing does not guarantee recovery."})
	case "permissions":
		file, err := client.DriveMetadata(ctx, id)
		if err != nil {
			return err
		}
		permissions, err := client.DrivePermissionsSnapshot(ctx, id)
		if err != nil {
			return err
		}
		return encode(a.Out, map[string]any{"account": account, "untrusted_remote_data": true, "file": file, "permissions": permissions, "warning": "Permission snapshots can contain private identities. Inherited or group access may be unknown; do not infer complete effective access."})
	case "audit":
		quota, err := client.DriveQuota(ctx)
		if err != nil {
			return err
		}
		largest, err := client.DriveLargestBefore(ctx, page, before, limit)
		if err != nil {
			return err
		}
		return encode(a.Out, map[string]any{"account": account, "untrusted_remote_data": true, "quota": quota, "largest_accessible_files": largest, "warning": "Shared files may not consume this account's quota; this is not a complete accounting."})
	case "read":
		content, err := client.DriveRead(ctx, id, format)
		if err != nil {
			return err
		}
		if out != "" {
			if err = writePrivateOutput(out, content.Data); err != nil {
				return err
			}
			return encode(a.Out, map[string]any{"account": account, "untrusted_remote_data": true, "file": content.File, "mime_type": content.MIME, "bytes": len(content.Data), "warning": content.Warning, "output": out})
		}
		if !strings.HasPrefix(content.MIME, "text/") {
			return errors.New("binary download requires explicit --out; no local file created")
		}
		return encode(a.Out, map[string]any{"account": account, "untrusted_remote_data": true, "file": content.File, "mime_type": content.MIME, "warning": content.Warning, "content": string(content.Data)})
	}
	return errors.New("unsupported Drive operation")
}
