package cli

import (
	"context"

	"github.com/ans-4175/sela/internal/accounts"
)

func (a *App) mailAttachment(ctx context.Context, account accounts.Account, messageID, partID, out string) error {
	client, _, err := a.client(ctx, account)
	if err != nil {
		return err
	}
	attachment, err := client.MailAttachment(ctx, messageID, partID)
	if err != nil {
		return err
	}
	if err = writePrivateOutput(out, attachment.Data); err != nil {
		return err
	}
	return encode(a.Out, map[string]any{"account": account, "untrusted_remote_data": true, "message_id": messageID, "part": attachment.Part, "filename": attachment.Filename, "mime_type": attachment.MIME, "bytes": attachment.Bytes, "sha256": attachment.SHA256, "output": out, "notice": "Attachment saved as untrusted data. Sela does not open, execute or follow anything inside it."})
}
