package cli

import (
	"context"
	"errors"
	"strings"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/googleapi"
)

func (a *App) requireSheetsDocs(account accounts.Account, action string) error {
	conn, _, err := a.connection(account)
	if err != nil {
		return err
	}
	if strings.HasPrefix(action, "sheets.") && !conn.Sheets {
		return errors.New("Sheets writes require explicit --sheets --reauth and Google consent; nothing attempted")
	}
	if strings.HasPrefix(action, "docs.") && !conn.Docs {
		return errors.New("Docs writes require explicit --docs --reauth and Google consent; nothing attempted")
	}
	if action == "docs.create" && !conn.DriveWrite {
		return errors.New("creating a document also requires explicit --drive-write consent; nothing attempted")
	}
	return nil
}

const sheetsPreviewNotice = "Preview only. Match the plan to actual user chat consent, record approval with plan approve, then execute once. Sheets has no revision check: on set or format, a change landing between the precheck and the write can be overwritten. Values are stored as typed and never become formulas."

const docsPreviewNotice = "Preview only. Match the plan to actual user chat consent, record approval with plan approve, then execute once. Docs writes carry the previewed revision, so Google rejects them when the document changed in between."

func (a *App) sheetsPreview(ctx context.Context, account accounts.Account, action, file string) error {
	var plan actions.SheetsPlan
	var review map[string]any
	var prepare func(*googleapi.Clients) error
	var err error
	switch action {
	case "create":
		var in actions.SheetsCreateInput
		if err = readInput(file, &in); err != nil {
			return err
		}
		if err = in.Validate(); err != nil {
			return err
		}
		prepare = func(c *googleapi.Clients) error { plan, review, err = c.SheetsPreviewCreate(ctx, &in); return err }
	case "add-tab":
		var in actions.SheetsAddTabInput
		if err = readInput(file, &in); err != nil {
			return err
		}
		if err = in.Validate(); err != nil {
			return err
		}
		prepare = func(c *googleapi.Clients) error { plan, review, err = c.SheetsPreviewAddTab(ctx, &in); return err }
	case "set":
		var in actions.SheetsSetInput
		if err = readInput(file, &in); err != nil {
			return err
		}
		if err = in.Validate(); err != nil {
			return err
		}
		prepare = func(c *googleapi.Clients) error { plan, review, err = c.SheetsPreviewSet(ctx, &in); return err }
	case "append":
		var in actions.SheetsAppendInput
		if err = readInput(file, &in); err != nil {
			return err
		}
		if err = in.Validate(); err != nil {
			return err
		}
		prepare = func(c *googleapi.Clients) error { plan, review, err = c.SheetsPreviewAppend(ctx, &in); return err }
	case "format":
		var in actions.SheetsFormatInput
		if err = readInput(file, &in); err != nil {
			return err
		}
		if err = in.Validate(); err != nil {
			return err
		}
		prepare = func(c *googleapi.Clients) error { plan, review, err = c.SheetsPreviewFormat(ctx, &in); return err }
	case "validate":
		var in actions.SheetsValidateInput
		if err = readInput(file, &in); err != nil {
			return err
		}
		if err = in.Validate(); err != nil {
			return err
		}
		prepare = func(c *googleapi.Clients) error { plan, review, err = c.SheetsPreviewValidation(ctx, &in); return err }
	case "conditional-format":
		var in actions.SheetsConditionalInput
		if err = readInput(file, &in); err != nil {
			return err
		}
		if err = in.Validate(); err != nil {
			return err
		}
		prepare = func(c *googleapi.Clients) error { plan, review, err = c.SheetsPreviewConditional(ctx, &in); return err }
	default:
		return errors.New("sheets preview --action create|add-tab|set|append|format|validate|conditional-format required; no raw API or deletes")
	}
	if err = a.requireSheetsDocs(account, "sheets."+action); err != nil {
		return err
	}
	client, conn, err := a.client(ctx, account)
	if err != nil {
		return err
	}
	if !conn.Sheets {
		return errors.New("Sheets consent changed; nothing planned")
	}
	if err = prepare(client); err != nil {
		return err
	}
	store, err := a.planStore()
	if err != nil {
		return err
	}
	p, err := store.Create(ctx, account, "sheets."+action, plan)
	if err != nil {
		return err
	}
	return encode(a.Out, map[string]any{"account": account, "untrusted_remote_data": true, "plan": p, "review": review, "changed": false, "notice": sheetsPreviewNotice})
}

func (a *App) docsPreview(ctx context.Context, account accounts.Account, action, file string) error {
	var plan actions.DocsPlan
	var review map[string]any
	var prepare func(*googleapi.Clients) error
	var err error
	switch action {
	case "insert":
		var in actions.DocsInsertInput
		if err = readInput(file, &in); err != nil {
			return err
		}
		if err = in.Validate(); err != nil {
			return err
		}
		prepare = func(c *googleapi.Clients) error { plan, review, err = c.DocsPreviewInsert(ctx, &in); return err }
	case "replace-all":
		var in actions.DocsReplaceAllInput
		if err = readInput(file, &in); err != nil {
			return err
		}
		if err = in.Validate(); err != nil {
			return err
		}
		prepare = func(c *googleapi.Clients) error { plan, review, err = c.DocsPreviewReplaceAll(ctx, &in); return err }
	case "format":
		var in actions.DocsFormatInput
		if err = readInput(file, &in); err != nil {
			return err
		}
		if err = in.Validate(); err != nil {
			return err
		}
		prepare = func(c *googleapi.Clients) error { plan, review, err = c.DocsPreviewFormat(ctx, &in); return err }
	case "add-table-rows":
		var in actions.DocsAddTableRowsInput
		if err = readInput(file, &in); err != nil {
			return err
		}
		if err = in.Validate(); err != nil {
			return err
		}
		prepare = func(c *googleapi.Clients) error { plan, review, err = c.DocsPreviewAddTableRows(ctx, &in); return err }
	case "layout":
		var in actions.DocsLayoutInput
		if err = readInput(file, &in); err != nil {
			return err
		}
		if err = in.Validate(); err != nil {
			return err
		}
		prepare = func(c *googleapi.Clients) error { plan, review, err = c.DocsPreviewLayout(ctx, &in); return err }
	case "create":
		var in actions.DocsCreateInput
		if err = readInput(file, &in); err != nil {
			return err
		}
		if err = in.Validate(); err != nil {
			return err
		}
		prepare = func(c *googleapi.Clients) error { plan, review, err = c.DocsPreviewCreate(ctx, &in); return err }
	default:
		return errors.New("docs preview --action insert|replace-all|format|add-table-rows|layout|create required; no raw API, deletes or regex")
	}
	if err = a.requireSheetsDocs(account, "docs."+action); err != nil {
		return err
	}
	client, conn, err := a.client(ctx, account)
	if err != nil {
		return err
	}
	if !conn.Docs || action == "create" && !conn.DriveWrite {
		return errors.New("Docs consent changed; nothing planned")
	}
	if err = prepare(client); err != nil {
		return err
	}
	store, err := a.planStore()
	if err != nil {
		return err
	}
	p, err := store.Create(ctx, account, "docs."+action, plan)
	if err != nil {
		return err
	}
	return encode(a.Out, map[string]any{"account": account, "untrusted_remote_data": true, "plan": p, "review": review, "changed": false, "notice": docsPreviewNotice})
}
