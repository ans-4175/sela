package cli

import (
	"context"
	"errors"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
)

type mailParentClient interface {
	MailParent(context.Context, string) (actions.MailParent, error)
}

func (a *App) mailPreviewWithClient(ctx context.Context, account accounts.Account, action string, in actions.MailInput, client mailParentClient) error {
	if action != "send" && action != "draft-create" {
		return errors.New("unsupported mail preview")
	}
	var payload actions.Mail
	var err error
	if in.ReplyToMessage != "" {
		if action != "send" || client == nil {
			return errors.New("threaded draft or unavailable parent")
		}
		parent, e := client.MailParent(ctx, in.ReplyToMessage)
		if e != nil {
			return e
		}
		payload, err = actions.BuildThreadMail(account, in, parent)
	} else {
		payload, err = actions.BuildMail(account, in)
	}
	if err != nil {
		return err
	}
	kind := "mail.send"
	if action == "draft-create" {
		kind = "draft.create"
	}
	store, err := a.planStore()
	if err != nil {
		return err
	}
	p, err := store.Create(ctx, account, kind, payload)
	if err != nil {
		return err
	}
	return encode(a.Out, p)
}
