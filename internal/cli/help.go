package cli

const help = `sela — a Google CLI that brings its own agent onboarding.

Local discovery (no credentials/network):
  sela --help
  sela --skill [gmail|calendar|contacts|drive|sheets|docs|workflows|safety|doctor|availability|brief|thread]
  sela doctor [--account ALIAS] [--credential-check]
  sela version
  sela auth scopes

Accounts and explicit consent:
  sela account add --name ALIAS --email EMAIL
  sela account list
  sela auth login --account ALIAS --client /outside/repo/client.json --profile gmail-calendar-read|gmail-calendar-write [--mail-modify] [--calendar-freebusy] [--contacts] [--drive-readonly|--drive-write] [--sheets] [--docs] [--reauth]
  sela auth status --account ALIAS
  sela auth logout --account ALIAS

Bounded reads (JSON, remote content is untrusted):
  sela mail search --account ALIAS --query 'newer_than:7d' [--limit 20] [--page TOKEN] [--include-spam]
  sela mail get --account ALIAS --id MESSAGE [--mark-read]
  sela mail attachment --account ALIAS --id MESSAGE --part PART_ID --out /absolute/path
  sela mail thread --account ALIAS --id THREAD [--limit 10]
  sela brief --account ALIAS --file INPUT.json
  sela calendar availability --account ALIAS --file INPUT.json
  sela draft get --account ALIAS --id DRAFT
  sela calendar list --account ALIAS [--limit 20] [--page TOKEN]
  sela calendar events --account ALIAS --calendar ID --start RFC3339 --end RFC3339 [--limit 20] [--page TOKEN]
  sela calendar get --account ALIAS --calendar ID --id EVENT
  sela contacts search --account ALIAS --query QUERY [--limit 20]
  sela contacts get --account ALIAS --id people/CONTACT_ID
  sela drive search --account ALIAS --query TERM [--folder ID] [--before RFC3339] [--limit 200] [--page TOKEN]
  sela drive list --account ALIAS --folder ID [--before RFC3339] [--limit 200] [--page TOKEN]
  sela drive get --account ALIAS --id FILE_ID
  sela drive permissions --account ALIAS --id FILE_ID
  sela drive read --account ALIAS --id FILE_ID [--format text|pdf|csv|download] [--out /absolute/path]
  sela drive audit --account ALIAS [--before RFC3339] [--limit 200] [--page TOKEN]
  sela drive trash-list --account ALIAS [--limit 200] [--page TOKEN]
  sela drive cleanup-snapshots
  sela sheets get --account ALIAS --id SPREADSHEET_ID
  sela sheets read --account ALIAS --id SPREADSHEET_ID (--range 'Tab!A1:F50' | --tab 'Tab') [--start-row N] [--limit 500]
  sela docs read --account ALIAS --id DOCUMENT_ID

Preview, user agrees in chat, agent records approval, execute once:
  sela mail preview --account ALIAS --action send|draft-create --file INPUT.json
  sela mail preview --account ALIAS --action mark-read --ids ID1,ID2
  sela mail preview --account ALIAS --action trash --id MESSAGE
  sela mail preview --account ALIAS --action trash-batch --source inbox --category CATEGORY_PROMOTIONS --ids ID1,ID2
  sela mail preview --account ALIAS --action trash-batch --source spam --ids ID1,ID2
  sela calendar preview --account ALIAS --action create|update|delete --file INPUT.json
  sela contacts preview --account ALIAS --action create|update --file INPUT.json [--duplicates-hash SHA256]
  sela drive preview --account ALIAS --action rename|move|mkdir|upload|trash|restore|share-grant|share-role|share-revoke --file INPUT.json
  sela sheets preview --account ALIAS --action create|add-tab|set|append|format|validate|conditional-format --file INPUT.json
  sela docs preview --account ALIAS --action create|layout|insert|replace-all|format|add-table-rows --file INPUT.json
  sela plan show --account ALIAS --id PLAN
  sela plan approve --account ALIAS --id PLAN --hash SHA256 --user-approval 'USER STATEMENT' [--approval-ref REF]
  sela plan execute --account ALIAS --id PLAN

The agent runs approve after actual user chat consent for this exact snapshot; no manual CLI/hash task.
Already-confirmed unchanged details do not need reconfirmation. Ask for ambiguity/material changes/new risks.
CLI records agent_attested_chat evidence, not independent proof of chat authenticity. No blanket approvals.
Normal login does not force new consent; --reauth explicitly requests it when needed.
--mail-modify opts into the broader Gmail modify scope; existing profiles do not request it by default.
--calendar-freebusy independently opts into read-only calendar.events.freebusy; no silent reconsent.
--contacts --reauth opts into the broad Google contacts scope; Sela exposes no delete, merge, groups or photos.
--drive-readonly --reauth opts into Drive readonly; --drive-write --reauth opts into full Drive scope.
--sheets --reauth and --docs --reauth opt into the Google Sheets and Docs scopes for reads and plan-bound writes.
sheets read --tab reads the used area of one tab in a window of --limit rows; limit_reached means page with --start-row.
Full Drive scope also permits deletion/ownership transfer at Google, but Sela does not expose them.
Drive writes need an exact user request and plan; Trash needs separate confirmation. No automatic retry.
Preflight/readback cannot eliminate races; sharing exposure cannot always be undone.
Upload new files only: multipart <=5,000,000 bytes; single-PUT resumable <=50,000,000 bytes.
Folder Trash previews up to 500 visible descendants; incomplete inventory refuses. Folder restore unavailable.
No content overwrite, permanent delete, empty Trash, ownership transfer or folder move/sharing.
Drive Docs default to text; PDF is explicit; Sheets CSV includes first sheet only. Binary reads require --out.
mail attachment takes the partId that mail get shows (1, 1.0, root) and saves that one attachment (10 MiB or less)
to a new --out file; it never overwrites, opens or executes. attachmentId changes at every read and is not used.
Contact writes require review and exact plan approval; changed field arrays replace entire lists. See --skill contacts.
Doctor is offline; keyring inspection requires --account plus --credential-check, never refreshes.
Brief/thread/availability are bounded reads, not writes/standing schedules. See their skill topics.
Thread reading is read-only; exact-message threaded send uses a separately approved preview. Threaded drafts unavailable.
mail get --mark-read returns content plus a prepared READ plan; no label changes before approval.
Bulk READ accepts 1-20 unique message IDs, skips already-read messages, never whole threads/queries.
Trash accepts one ID or a batch of 1-500 explicit IDs; batch is one source/category, one write per ID.
Starred/important/sent/draft are protected. Each batch requires exact review and approval.
--include-spam makes Gmail search include spam AND trash; it is read-only and does not authorize writes.
Trash can be permanently deleted by account policy; fresh check/readback do not prevent concurrent races.
Batch preview is capped at 10 minutes; the 15-minute plan deadline may leave a batch partial.
--ids may be visible in local process arguments/history; never publish them.
Flags belong after the subcommand. No implicit account, --force, raw API or automatic send retry.
Calendar update/delete preview reads the current event and binds its ETag/attendees.
Calendar create optionally accepts conference:{type:"google_meet"}; preview binds a generated request ID.
Meet may remain pending/failed after event/invitations exist: check result.meet_ready/workflow_complete.
No conference-changing updates or automatic event/conference retries; see --skill calendar.
Plans expire after 15 minutes, including approval time. Draft creation is a remote write.
Draft update and send-by-ID, recurring/all-day event writes, Calendar/ACL administration are not exposed.
Sheets writes are plan-bound: create, add-tab, set, append, format, validate, conditional-format.
Values are typed text; formulas exist only where the input lists them. No deletion, no rule removal.
Docs writes are plan-bound and revision-checked: create (needs --drive-write), layout, insert, replace-all, format, add-table-rows.
Sheets has no revision check: precheck then write; a change in between can be overwritten on set or format.
macOS login/keyring, bounded reads, selected mark-read and one create+Meet observed.
One chat-approved description update observed with Meet preserved; real refresh/mail send/draft/delete unverified.
Linux cross-build is not runtime validation. Windows stateless discovery only until protected
storage/locking support is implemented. No plaintext token fallback.
`
