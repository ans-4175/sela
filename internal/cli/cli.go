package cli

import (
	"context"
	"errors"
	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/auth"
	"github.com/ans-4175/sela/internal/googleapi"
	"github.com/ans-4175/sela/internal/plans"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func (a *App) Run(ctx context.Context, args []string) error {
	if a.Out == nil {
		a.Out = io.Discard
	}
	if len(args) == 0 || (len(args) == 1 && (args[0] == "help" || args[0] == "--help")) {
		_, e := io.WriteString(a.Out, help)
		return e
	}
	if args[0] == "brief" || len(args) > 1 && (args[0] == "calendar" && args[1] == "availability" || args[0] == "mail" && args[1] == "thread") {
		return a.readWorkflow(ctx, args)
	}
	if args[0] == "doctor" {
		return a.doctor(ctx, args[1:])
	}
	if len(args) > 1 && args[0] == "drive" && args[1] == "cleanup-snapshots" {
		if len(args) != 2 {
			return errors.New("drive cleanup-snapshots takes no arguments")
		}
		s, err := a.driveSnapshots()
		if err != nil {
			return err
		}
		result, err := s.Cleanup(ctx)
		if err != nil {
			return err
		}
		return encode(a.Out, result)
	}
	if args[0] == "--skill" {
		return skill(a.Out, args[1:])
	}
	if len(args) == 1 && args[0] == "version" {
		return encode(a.Out, versionMetadata())
	}
	if len(args) < 2 {
		return errors.New("unknown command; use --help or --skill")
	}
	if args[0] == "account" {
		return a.accountCommand(ctx, args[1:])
	}
	if args[0] == "auth" && args[1] == "scopes" {
		if len(args) != 2 {
			return errors.New("auth scopes takes no arguments")
		}
		return encode(a.Out, map[string]any{"default": auth.Scopes(), "calendar_write_opt_in": auth.ProfileScopes(true, false), "mail_modify_opt_in": auth.MailModifyScope, "calendar_freebusy_opt_in": auth.CalendarFreeBusyScope, "contacts_opt_in": auth.ContactsScope, "drive_readonly_opt_in": auth.DriveReadonlyScope, "drive_write_opt_in": auth.DriveWriteScope, "sheets_opt_in": auth.SheetsScope, "docs_opt_in": auth.DocsScope, "granted": false})
	}
	alias, id, query, page, calendarID, start, end, file, action, profile, clientFile := "", "", "", "", "", "", "", "", "", "", ""
	limit := int64(20)
	reconsent, mailModify, markRead, freeBusy, contacts, driveReadonly, driveWrite, sheets, docs := false, false, false, false, false, false, false, false, false
	idsValue, source, category, block, tab := "", "", "", "", ""
	startRow := int64(1)
	includeSpam := false
	duplicatesHash := ""
	folder, format, output, before := "", "", "", ""
	part := ""
	if args[0] == "drive" {
		limit = 200
	}
	approval := plans.ChatApproval{}
	allowed := map[string]*string{"account": &alias}
	switch args[0] + " " + args[1] {
	case "auth login":
		allowed["client"] = &clientFile
		allowed["profile"] = &profile
	case "auth status", "auth logout":
	case "mail search":
		allowed["query"] = &query
		allowed["page"] = &page
	case "mail get", "draft get":
		allowed["id"] = &id
	case "mail attachment":
		allowed["id"] = &id
		allowed["part"] = &part
		allowed["out"] = &output
	case "mail preview":
		allowed["file"] = &file
		allowed["action"] = &action
		allowed["ids"] = &idsValue
		allowed["id"] = &id
		allowed["source"] = &source
		allowed["category"] = &category
	case "drive search":
		allowed["query"] = &query
		allowed["folder"] = &folder
		allowed["page"] = &page
		allowed["before"] = &before
	case "drive list":
		allowed["folder"] = &folder
		allowed["page"] = &page
		allowed["before"] = &before
	case "drive preview":
		allowed["file"] = &file
		allowed["action"] = &action
	case "sheets preview", "docs preview":
		allowed["file"] = &file
		allowed["action"] = &action
	case "drive get", "drive permissions":
		allowed["id"] = &id
	case "drive read":
		allowed["id"] = &id
		allowed["format"] = &format
		allowed["out"] = &output
	case "drive trash-list":
		allowed["page"] = &page
	case "drive audit":
		allowed["page"] = &page
		allowed["before"] = &before
	case "sheets get":
		allowed["id"] = &id
	case "sheets read":
		allowed["id"] = &id
		allowed["range"] = &block
		allowed["tab"] = &tab
	case "docs read":
		allowed["id"] = &id
	case "contacts search":
		allowed["query"] = &query
	case "contacts get":
		allowed["id"] = &id
	case "contacts preview":
		allowed["file"] = &file
		allowed["action"] = &action
		allowed["duplicates-hash"] = &duplicatesHash
	case "calendar preview":
		allowed["file"] = &file
		allowed["action"] = &action
	case "calendar list":
		allowed["page"] = &page
	case "calendar events":
		allowed["calendar"] = &calendarID
		allowed["start"] = &start
		allowed["end"] = &end
		allowed["page"] = &page
	case "calendar get":
		allowed["calendar"] = &calendarID
		allowed["id"] = &id
	case "plan show", "plan execute":
		allowed["id"] = &id
	case "plan approve":
		allowed["id"] = &id
		allowed["hash"] = &approval.PlanHash
		allowed["user-approval"] = &approval.UserStatement
		allowed["approval-ref"] = &approval.Reference
	default:
		return errors.New("unsupported command; no raw API/force/draft-send-by-ID/Calendar admin available")
	}
	numbers := map[string]*int64{}
	if args[1] == "search" || args[0] == "drive" && (args[1] == "audit" || args[1] == "list" || args[1] == "trash-list") || args[0] == "calendar" && (args[1] == "list" || args[1] == "events") {
		numbers["limit"] = &limit
	}
	booleans := map[string]*bool{}
	if args[0] == "auth" && args[1] == "login" {
		booleans["reauth"] = &reconsent
		booleans["mail-modify"] = &mailModify
		booleans["calendar-freebusy"] = &freeBusy
		booleans["contacts"] = &contacts
		booleans["drive-readonly"] = &driveReadonly
		booleans["drive-write"] = &driveWrite
		booleans["sheets"] = &sheets
		booleans["docs"] = &docs
	}
	if args[0] == "mail" && args[1] == "search" {
		booleans["include-spam"] = &includeSpam
	}
	if args[0] == "sheets" && args[1] == "read" {
		limit = 200
		numbers["limit"] = &limit
		numbers["start-row"] = &startRow
	}
	if args[0] == "mail" && args[1] == "get" {
		booleans["mark-read"] = &markRead
	}
	if e := parse(args[0]+" "+args[1], args[2:], allowed, numbers, booleans); e != nil {
		return e
	}
	if args[0] == "drive" {
		if err := googleapi.ValidateDriveBefore(before); err != nil {
			return err
		}
	}
	if args[0] == "plan" && args[1] == "approve" {
		if err := approval.Validate(); err != nil {
			return err
		}
	}
	var markIDs, batchIDs []string
	if args[0] == "mail" && args[1] == "preview" {
		if action != "trash-batch" && (source != "" || category != "") {
			return errors.New("--source and --category are only valid for trash-batch")
		}
		if action == "trash-batch" {
			if file != "" || id != "" {
				return errors.New("trash-batch requires --ids only, not --id or --file")
			}
			var err error
			if err = actions.ValidateTrashSource(source, category); err != nil {
				return err
			}
			if batchIDs, err = actions.ParseTrashBatchIDs(idsValue); err != nil {
				return err
			}
		} else if action == "trash" {
			if file != "" || idsValue != "" || actions.ValidateMessageIDs([]string{id}) != nil {
				return errors.New("trash requires exactly one --id, not --ids, --file, query or thread")
			}
		} else if id != "" {
			return errors.New("--id is only valid for trash preview")
		} else if action == "mark-read" {
			if file != "" {
				return errors.New("mark-read takes --ids only, not --file")
			}
			var err error
			markIDs, err = actions.ParseMessageIDs(idsValue)
			if err != nil {
				return err
			}
		} else if idsValue != "" {
			return errors.New("--ids is only valid with --action mark-read")
		}
	}
	// Reject invalid reads before opening credential storage or verifying Google identity.
	switch args[0] + " " + args[1] {
	case "mail search":
		if err := googleapi.ValidateSearch(query, limit); err != nil {
			return err
		}
	case "drive search":
		if err := googleapi.ValidateDriveSearch(query, folder, page, limit); err != nil {
			return err
		}
	case "drive list":
		if !googleapi.ValidDriveID(folder) || limit < 1 || limit > 200 {
			return errors.New("explicit valid folder ID and limit 1-200 required")
		}
	case "drive get", "drive read", "drive permissions":
		if !googleapi.ValidDriveID(id) {
			return errors.New("exact Drive file ID required")
		}
		if args[1] == "read" && format != "" && format != "text" && format != "pdf" && format != "csv" && format != "download" {
			return errors.New("invalid Drive read format")
		}
		if args[1] == "read" && (format == "pdf" || format == "download") && output == "" {
			return errors.New("binary format requires explicit --out")
		}
		if output != "" && (!filepath.IsAbs(output) || filepath.Clean(output) != output || output == "/") {
			return errors.New("output must be an explicit clean absolute file path")
		}
	case "drive audit", "drive trash-list":
		if limit < 1 || limit > 200 {
			return errors.New("Drive limit 1-200 required")
		}
	case "sheets preview":
		if action != "create" && action != "add-tab" && action != "set" && action != "append" && action != "format" && action != "validate" && action != "conditional-format" {
			return errors.New("sheets preview --action create|add-tab|set|append|format|validate|conditional-format required; no raw API or deletes")
		}
		if file == "" {
			return errors.New("explicit --file input required")
		}
	case "docs preview":
		if action != "insert" && action != "replace-all" && action != "format" && action != "add-table-rows" && action != "layout" && action != "create" {
			return errors.New("docs preview --action insert|replace-all|format|add-table-rows|layout|create required; no raw API, deletes or regex")
		}
		if file == "" {
			return errors.New("explicit --file input required")
		}
	case "sheets get", "sheets read", "docs read":
		if !googleapi.ValidDriveID(id) {
			return errors.New("exact spreadsheet or document ID required")
		}
		if args[0] == "sheets" && args[1] == "read" {
			if (block == "") == (tab == "") {
				return errors.New("sheets read needs exactly one of --range or --tab")
			}
			if limit < 1 || limit > googleapi.SheetsMaxRows {
				return errors.New("limit 1-500 required")
			}
			if tab == "" {
				if startRow != 1 {
					return errors.New("--start-row is only valid with --tab")
				}
				if _, _, _, err := googleapi.ValidateSheetsRange(block, limit); err != nil {
					return err
				}
			} else if err := googleapi.ValidateSheetsTab(tab); err != nil {
				return err
			} else if startRow < 1 || startRow > 10000000 {
				return errors.New("start row 1-10000000 required")
			}
		}
	case "contacts search":
		if err := googleapi.ValidateContactSearch(query, limit); err != nil {
			return err
		}
	case "contacts get":
		if !actions.ValidContactResource(id) {
			return errors.New("exact people/{id} contact resource required")
		}
	case "calendar events":
		if err := googleapi.ValidateEvents(calendarID, start, end, limit); err != nil {
			return err
		}
	case "calendar list":
		if limit < 1 || limit > 100 {
			return errors.New("limit 1-100 required")
		}
	case "mail get", "draft get", "calendar get":
		if strings.TrimSpace(id) == "" {
			return errors.New("explicit item ID required")
		}
		if markRead {
			if err := actions.ValidateMessageIDs([]string{id}); err != nil {
				return err
			}
		}
		if args[0] == "calendar" && strings.TrimSpace(calendarID) == "" {
			return errors.New("explicit calendar ID required")
		}
	case "mail attachment":
		if err := actions.ValidateMessageIDs([]string{id}); err != nil {
			return err
		}
		if !googleapi.ValidAttachmentPart(part) {
			return errors.New("exact message part ID required, for example 1 or 1.0 from mail get")
		}
		if output == "" {
			return errors.New("attachment download requires explicit --out; no local file created")
		}
		if !filepath.IsAbs(output) || filepath.Clean(output) != output || output == "/" {
			return errors.New("output must be an explicit clean absolute file path")
		}
		if _, e := os.Lstat(output); e == nil {
			return errors.New("output file already exists; nothing downloaded or overwritten")
		}
	}
	account, e := a.account(alias)
	if e != nil {
		return e
	}
	switch args[0] {
	case "auth":
		return a.authCommand(ctx, args[1], account, clientFile, profile, reconsent, mailModify, freeBusy, contacts, driveReadonly, driveWrite, sheets, docs)
	case "plan":
		return a.planCommand(ctx, args[1], account, id, approval)
	case "drive":
		if args[1] == "preview" {
			return a.drivePreview(ctx, account, action, file)
		}
		return a.driveCommand(ctx, account, args[1], query, folder, id, page, before, format, output, limit)
	case "sheets":
		if args[1] == "preview" {
			return a.sheetsPreview(ctx, account, action, file)
		}
		return a.sheetsCommand(ctx, account, args[1], id, block, tab, startRow, limit)
	case "docs":
		if args[1] == "preview" {
			return a.docsPreview(ctx, account, action, file)
		}
		return a.docsCommand(ctx, account, id)
	case "contacts":
		return a.contactsCommand(ctx, account, args[1], query, id, action, file, limit, duplicatesHash)
	case "mail":
		if args[1] == "attachment" {
			return a.mailAttachment(ctx, account, id, part, output)
		}
		if args[1] == "get" && markRead {
			return a.readAndPreview(ctx, account, id)
		}
		if args[1] == "preview" {
			if action == "mark-read" {
				return a.markReadPreview(ctx, account, markIDs)
			}
			if action == "trash" {
				return a.trashPreview(ctx, account, id)
			}
			if action == "trash-batch" {
				return a.trashBatchPreview(ctx, account, batchIDs, source, category)
			}
			if action != "send" && action != "draft-create" {
				return errors.New("mail preview --action send|draft-create|mark-read|trash required; draft update/send-by-ID unavailable")
			}
			var in actions.MailInput
			if e = readInput(file, &in); e != nil {
				return e
			}
			if in.ReplyToMessage != "" {
				if action != "send" {
					return errors.New("threaded drafts are not supported")
				}
				client, _, err := a.client(ctx, account)
				if err != nil {
					return err
				}
				return a.mailPreviewWithClient(ctx, account, action, in, client)
			}
			return a.mailPreviewWithClient(ctx, account, action, in, nil)
		}
	case "calendar":
		if args[1] == "preview" {
			return a.calendarPreview(ctx, account, action, file)
		}
	}
	client, _, e := a.client(ctx, account)
	if e != nil {
		return e
	}
	var response any
	switch args[0] + " " + args[1] {
	case "mail search":
		response, e = client.SearchWithSpam(ctx, query, limit, page, includeSpam)
	case "mail get":
		response, e = client.Message(ctx, id)
	case "draft get":
		response, e = client.Draft(ctx, id)
	case "calendar list":
		response, e = client.Calendars(ctx, limit, page)
	case "calendar events":
		response, e = client.Events(ctx, calendarID, start, end, limit, page)
	case "calendar get":
		response, e = client.Event(ctx, calendarID, id)
	}
	if e != nil {
		return e
	}
	return encode(a.Out, map[string]any{"account": account, "untrusted_remote_data": true, "data": response})
}
