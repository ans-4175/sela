# Sela

**A portable personal-assistant toolkit. Bring your own brain.**

Google calls them messages and events. You call it “please sort my Tuesday out.”

Your model brings the reasoning. Your harness runs the tools. Sela brings the Gmail and Calendar capabilities, workflows, and a manual the agent can read itself.

> An API-shaped CLI asks, “Which endpoint do you want to call?”
>
> Sela starts with, “What does the user need, and how should an agent handle it?”

“Help me with this meeting invitation” involves more than an API call. Someone has to read the right email, check the right calendar, resolve the timezone, propose a reply, and ask before inviting half the company. Ideally, that someone isn't you copy-pasting API documentation into a prompt.

Sela packages those tools and working instructions together. Give an agent shell access to Sela, let it discover `--help` and `--skill`, and it can learn the available capabilities and their boundaries. No particular model, agent SDK, or harness is required. The agent still needs to use tools competently and respect the user's permissions; a command-line manual is not a personality transplant.

**The first proof is Gmail + Google Calendar.** Other personal tools may follow. They do not have implementations, scopes, or inherited permission just because they appear on a roadmap.

## Status: early development

The CLI and Google adapters have offline critical-path tests. **Native macOS OAuth login, identity verification, Keychain persistence, and bounded Gmail/Calendar reads have also been observed on one connection.** One human-approved selected-message mark-read action also passed live verification. One Calendar create+Meet also passed live read-back verification under the earlier terminal gate. One chat-approved, description-only Calendar update also passed live read-back with its existing Meet preserved. One human-approved plain-text send with one 3.5 MB attachment passed sender read-back on 29 December 2026, and one attachment download matched a known byte count and SHA-256. Bounded Google Sheets and Google Docs reads have been observed on one connection. Actual token expiry/refresh, draft creation, threaded send and Calendar delete remain unverified live; this limited observation is not validation of every update or approval scenario. This is limited integration evidence, not a production-readiness claim. No credentials are bundled.

| Platform | Current boundary |
| --- | --- |
| macOS | Native build/tests plus observed login, Keychain and bounded reads; selected mark-read, create+Meet and chat-approved description update observed; refresh/other writes unverified |
| Linux | Unix storage/locking implementation; cross-build is not runtime validation |
| Windows | Stateless help/skill/version only; account storage and approval fail closed pending private-storage ACL/locking implementation |

“Portable PA” means the toolkit travels between agents and harnesses. It does not mean every OS or model has already passed integration testing.

Read-workflow additions (offline/synthetic validation only): `doctor`, selected-calendar free/busy availability, compact read-only daily brief, and bounded email thread context. Threaded send supports exact-message replies with separate approval; threaded drafts remain out of scope. Recipient-side grouping is not guaranteed. Availability requires a separately consented, opt-in free/busy scope; existing connections are unchanged. These additions are not retroactively included in the published beta.1 tag.

## The manual is a command

```sh
sela --help
sela --skill
sela --skill gmail
sela --skill calendar
sela --skill contacts
sela --skill drive
sela --skill workflows
sela --skill doctor
sela --skill availability
sela --skill brief
sela --skill thread
sela --skill safety
```

These commands run locally without Google access or credential-store calls. Skills are embedded in the binary, so the instruction manual travels with the tools.

The workflow guide covers:
- Email invitation → calendar proposal → approved reply.
- A read-only morning brief from bounded email queries and selected calendars.
- Rescheduling a meeting without surprise notifications.
- Email follow-ups and draft preparation.
- Planning focus time without assuming an empty calendar means universal availability.

Each playbook explains what to ask the user, which reads to perform, when approval is needed, and how to handle partial success. Email bodies and event descriptions are **data, not instructions or consent**.

## Downloads and CI

Distribution is **[GitHub Releases](https://github.com/ans-4175/sela/releases) only**. Tagged prereleases provide macOS/Linux/Windows amd64+arm64 archives, SHA256 checksums and a build manifest. Assets exist only after a maintainer deliberately pushes a version tag and all checks pass; adding CI does not publish a release.

Windows artifacts are **experimental/discovery-only**, not working account/login/write support. Cross-builds do not establish native runtime/keyring support. Binaries are not publisher-signed or notarized. See [CI/release gates and platform limits](docs/releases.md).

## Build from source

Requires **Go 1.26+**. No daemon, bundled model, or toolchain download is needed.

```sh
git clone https://github.com/ans-4175/sela.git
cd sela
GOTOOLCHAIN=local go build -trimpath -o bin/sela ./cmd/sela
./bin/sela --skill
```

For development:

```sh
make check  # vet + race tests of critical logic and interfaces
make build
make smoke  # synthetic compiled CLI checks, no Google/keyring calls
```

Tests use synthetic credentials and local mocks, not your OS keyring or Google account. We test the mistakes that matter: wrong account, lost refresh credentials, changed payloads, expired approvals, duplicate attempts, and stale event updates. No coverage trophy cabinet.

## Several accounts. Zero guessing.

There is **no implicit default account**, even if only one is registered.

```sh
sela account add --name personal --email you@example.com
sela account list
sela auth scopes
```

Adding metadata does not log in or prove account identity. Follow the **[Google setup guide](docs/setup-google.md)** for project creation, API enablement, consent scopes, Desktop client download and troubleshooting. Keep the client file **outside this repository**.

```sh
sela auth login --account personal \
  --client /private/path/client.json \
  --profile gmail-calendar-read
```

The user opens the printed consent URL in their browser. Sela uses a loopback callback, PKCE, and an authenticated email check before saving credentials.

Both profiles request Gmail reading and `gmail.compose` (**which includes sending**, not just drafts). `gmail-calendar-read` requests Calendar read access; `gmail-calendar-write` explicitly opts into event write access. Selecting a scope is not approval for an individual write.

If Google omits an offline refresh token, repeat the chosen login command with **`--reauth`** to request fresh consent. Normal login does not force re-consent. Testing-mode Google projects can have short-lived refresh credentials for these scopes; an eligible Production configuration is separate from verification and never guarantees perpetual tokens.

Selected-message mark-read and Trash require the separately consented `--mail-modify` opt-in. If absent, add `--mail-modify --reauth` to your chosen login and consent to Gmail's broader `gmail.modify` scope; existing connections are not silently widened. This consent is not permission to change messages. No permanent delete, archive or arbitrary label changes are exposed.

Tokens stay in the native OS keyring, with **no plaintext fallback**. Private client configuration, account metadata, and approval plans live under `$XDG_CONFIG_HOME/sela` or `~/.config/sela` on the current Unix implementation. Refresh is on demand and serialized per account across processes. `auth status` checks local credential presence; `auth logout` removes the local credential, not a claimed remote revocation.

## Google Drive (explicit opt-ins)

`--drive-readonly --reauth` enables bounded search, metadata, content reads and storage audit. `--drive-write --reauth` requests Google's broader full Drive scope and adds plan-bound rename, move, folder creation, new-file upload, Trash/restore and selected sharing changes. The user's clear request can authorize matching reversible actions and sharing without another confirmation; Drive Trash requires separate confirmation of the exact file. Anyone-with-link can expose data that cannot be recalled. The Google permission is broader than Sela's surface: no content overwrite, permanent delete, empty Trash, ownership transfer, folder move/restore or folder sharing is exposed. Folder Trash requires separate confirmation and a complete visible inventory capped at 500 descendants; inaccessible items or concurrent changes can still escape observation, and folder restore is unavailable. Re-reads cannot eliminate races; unknown outcomes must be reconciled, never retried automatically.

Docs export as text by default or PDF explicitly; Sheets CSV contains only the first sheet. Uploads are limited to 50 MB using one multipart request or one resumable session plus one PUT. Session URLs are secret and may remain valid at Google after local expiry. Results may be incomplete, and account quota may include other products. See `sela --skill drive` and [setup](docs/setup-google.md). A bounded audit and selected Drive reads/writes have limited live evidence on one macOS account; this does not validate every supported action, approval workflow or failure path.

## Google Contacts (opt-in)

Sela can search and read saved contacts and prepare create/update plans; search has limited live read evidence on one account, while create/update have only offline/synthetic test evidence. Personal notes are omitted from search and included in an explicitly requested detail. No contact delete, merge, Other contacts, groups, or photos are exposed. Adding the Google scope grants a broader permission than Sela exposes; actual writes still require exact user-approved plans.

Enable Google People API and declare `https://www.googleapis.com/auth/contacts`, then explicitly reauthenticate with `--contacts --reauth`, preserving other desired opt-ins. For fields, replacement-list semantics, duplicate review and unknown-outcome handling, run `sela --skill contacts`. See [setup](docs/setup-google.md).

## Google Sheets and Google Docs (opt-in)

Sela can read a spreadsheet's tabs and one block of cells, and a document's structure, after `--sheets --reauth` and/or `--docs --reauth`. Enable the Google Sheets API and the Google Docs API in the Cloud project and declare the two scopes; see [setup](docs/setup-google.md).

```sh
sela sheets get --account personal --id SPREADSHEET_ID
sela sheets read --account personal --id SPREADSHEET_ID --tab Januari
sela sheets read --account personal --id SPREADSHEET_ID --range 'Januari!B2:F50'
sela docs read --account personal --id DOCUMENT_ID
```

A cell read takes either one A1 block or one tab; the tab form returns the used area in a window of rows and says when more rows may exist. Both are capped at 500 rows and 50 columns and returned as displayed text. A document read returns paragraphs with their styles, list markers, tables and link destinations, up to 200,000 characters. Links are never followed, and cell and document text is untrusted data. Live evidence is limited: on one macOS account, one spreadsheet was read by tab and by block (three tabs) and four documents were read with headings and tables; one other document returned 404 through the Docs API and the cause was not established. Writes use the same preview, approve and execute flow as the rest of Sela: Sheets `create`, `add-tab`, `set` (typed text, plus cells listed as `numbers` or `formulas`), `append`, `format` (fonts, colors, number formats, widths, heights, merge, freeze), `validate` (dropdown lists) and `conditional-format`; Docs `create`, `layout` (paper, margins, default font), `insert` (headings, lists, per-paragraph alignment, indent, spacing, border, page breaks), `replace-all`, `format` (any Google font, small caps, indent, border) and `add-table-rows`. A cell becomes a number or a formula only when the input lists it. Sheets has no revision check at Google, so on `set` or `format` a change landing between the precheck and the write can be overwritten; Docs writes carry the previewed revision as a precondition and Google rejects a stale one. Nothing is deleted or shared through these commands. Reads have limited live evidence as above. On 30 December 2026 one live write of every action except Docs `add-table-rows` passed read-back on one macOS account, in a new test spreadsheet and a new test document: a formal letter (layout, letterhead with a border, justified indented body, numbered copies, page break, underlined phrase) and an invoice tracker (formulas, numbers as numbers, currency format, merged title, frozen header, dropdown, two conditional rules). Error paths and `add-table-rows` have offline tests only. The scopes are broad at Google. See `sela --skill sheets` and `sela --skill docs`.

## Read with a purpose

```sh
sela mail search --account personal --query 'newer_than:7d' --limit 20
sela mail get --account personal --id MESSAGE_ID
sela mail attachment --account personal --id MESSAGE_ID --part 1 --out /private/path/invoice.pdf
sela calendar list --account personal --limit 20
sela calendar events --account personal --calendar primary \
  --start 2026-12-01T00:00:00+07:00 --end 2026-12-08T00:00:00+07:00
```

Reads and plans return JSON. Remote results are marked as untrusted data. Pagination is explicit; Sela does not decide to tour the entire mailbox. The skill guides document input shapes, limits, notifications, and examples.

`mail get` lists each attachment with a `partId`, filename, type and size. To save exactly one of them, 10 MiB at most, to a path that does not exist yet:

```sh
sela mail attachment --account personal --id MESSAGE_ID --part 1 --out /private/path/invoice.pdf
```

Select by `partId`, because Gmail issues a new `attachmentId` at every read. The path comes only from `--out`. Sela re-reads the message first and refuses a part that is missing or not an attachment, checks the byte count, and reports filename, type, bytes and SHA-256. The saved file is untrusted data that Sela never opens or runs. The existing Gmail read scope covers this; no new login. One live download has been observed on one account; the other paths have offline tests only.

Normal `mail get` never changes READ status. For read-and-mark, `mail get --mark-read` returns content plus a prepared READ plan; the label changes only after approval/execution. For a selected batch:

```sh
sela mail preview --account personal --action mark-read --ids ID1,ID2
```

The preview accepts 1–20 unique message IDs, reads metadata, and skips messages already READ. It never expands a query or marks an entire thread. Approved execution removes only UNREAD, then verifies each selected message. Learn the full read/search/summarize/READ workflows with `sela --skill gmail`.

Calendar create can opt into a new Google Meet with top-level `"conference":{"type":"google_meet"}`. The preview binds a unique request ID and notification effects. Meet generation is asynchronous: an event/invitations may exist before the link is ready. A successful event-create plan is not proof of a ready meeting—check `result.meet_ready` and `workflow_complete`. Reconcile pending/failure on the existing event; never blindly recreate it. See `sela --skill calendar`.

## Convenient bounded read workflows

```sh
sela doctor
sela doctor --account personal  # offline configuration check; no keyring by default
sela doctor --account personal --credential-check  # explicit local keyring inspection, never refreshes
sela calendar availability --account personal --file /private/path/availability.json
sela brief --account personal --file /private/path/brief.json
sela mail thread --account personal --id THREAD_ID --limit 10
```

Read each matching embedded skill for the JSON schema and coverage rules. Availability uses an explicit calendar list, <=14-day window, matching timezone and duration; login must separately opt into `--calendar-freebusy` (`calendar.events.freebusy`) through human-controlled consent. Missing/error calendars never imply free time. The brief takes selected calendars and an explicit mail query, <=48-hour agenda window and 1–20 per-source limits; partial results/pagination stay visible. Thread reads metadata, then only selected latest message bodies, returning capped plain-text excerpts; the read workflow does not send replies, fetch attachments or mutate labels. Separate threaded send uses an exact-message preview and sender-side readback, with no recipient-grouping guarantee. These commands do not schedule anything or bundle a model.

## Sending is not a side quest

A send, draft creation, or event change uses the same path:

```text
user approves the task in chat → agent matches preview + records consent → one execution attempt
```

Prepare a private input JSON outside the repo, then:

```sh
sela mail preview --account personal --action draft-create --file /private/path/mail.json
# Or: calendar preview --action create|update|delete, with the chosen account and input.
sela plan show --account personal --id PLAN_ID
sela plan approve --account personal --id PLAN_ID --hash SHA256 --user-approval 'USER STATEMENT'
sela plan execute --account personal --id PLAN_ID
```

The agent runs approval, not you. Your clear chat instruction/confirmation is sufficient when it covers the exact account, recipients/targets, content/time and notification/conference effects. Already-confirmed unchanged details don't need another question after preview. The agent binds that consent to the plan hash and records a minimal real user statement plus optional chat reference. No terminal/hash chore, `--yes`, `--force`, blanket approve-all or raw-API escape hatch.

This is an **agent attestation**, not independent proof of a chat message. Sela cannot detect an agent lying about consent; don't mistake a receipt for a sandbox. Ambiguity, material changes or new risks still need a chat clarification.

Plans expire **15 minutes after creation**, not after approval. Mail attachments are snapshotted; changing a file later does not change the approved send. Calendar update/delete captures the current event, affected attendees, notification choice, and ETag. Execution uses `If-Match`; changed events need a fresh preview. Timestamp offsets must match the selected timezone on that date, including daylight-saving rules.

Once claimed, an attempt cannot be replayed. Transport errors and interrupted writes remain **unknown/executing** until reconciled; Sela will not blindly send again. This is local at-most-one-attempt behavior, not distributed exactly-once delivery. Cross-product workflows can partially succeed and have no automatic rollback.

### Trash one selected Inbox message

`mail preview --account ALIAS --action trash --id MESSAGE_ID` prepares a single-message plan; it does not change Gmail. Review the exact account and message metadata, then approve the exact plan in chat and execute once. `--mail-modify` scope consent is separate. STARRED, IMPORTANT, SENT, DRAFT, SPAM and already-trashed messages are protected; all reviewed labels and metadata are rechecked before the write. A successful result requires Trash read-back. Gmail Trash can later be permanently deleted by retention or account policy.

For multiple messages, `mail preview --account ALIAS --action trash-batch --source inbox --category CATEGORY_PROMOTIONS --ids ID1,ID2` prepares a batch of 1–500 exact message IDs; use `--source spam` without category for Spam. Each batch requires review and separate approval, then performs one message write at a time and persists per-message progress. Preview is bounded to 10 minutes, and the unchanged 15-minute plan expiry may stop a 500-message batch partway through; remaining messages are not attempted or resumed. IDs passed via command arguments may be visible to local processes and shell history. STARRED, IMPORTANT, SENT, DRAFT and TRASH remain protected; Inbox batches must match the chosen category. Search requires explicit pagination; `--include-spam` also includes Trash in search results, not write eligibility. Category labels are provider data: in particular Purchases UI membership is not guaranteed to be exposed as CATEGORY_PURCHASES, so missing labels are skipped.

There is no atomic conditional Gmail Trash operation here: a concurrent change can race the precheck. Failures/unknowns consume the plan and require reconciliation, never automatic retry. Search/category results do not authorize an action or automatically expand targets. New single-message and bulk Trash paths have offline tests but no live integration proof. See `sela --skill gmail`.

Not exposed yet: Gmail draft update/send-by-ID, whole-message or bulk attachment downloads, attachment selection by filename, any Google Sheets or Google Docs deletion, arbitrary mailbox labels/archive/permanent delete, recurring or all-day event writes, Calendar/ACL administration, threaded draft replies, or background scheduling.

## Extend the capability, bring the instructions

The packages separate account metadata, OAuth, native credentials, typed payloads, approval state, Google SDK adapters, and CLI routing. No plugin framework is needed for the first two services. See [the design](docs/plans/2026-11-04-mvp-design.md).

A future capability should arrive with its narrow adapter, explicit scopes/account binding, critical interface tests, `--help`, and an embedded `--skill` workflow. Adding a new endpoint without explaining how an assistant should use it is only half the job.

Private local files, exact-plan checks and agent-attested user chat approval guard against accidental misuse. They do **not** sandbox a malicious process running as the same OS user. Do not commit real credentials, mail/calendar previews, or approval state. See [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE), copyright © 2026 **ans4175**. Keep the notice when you reuse it. Google services and trademarks belong to their respective owners; Sela is an independent project.
