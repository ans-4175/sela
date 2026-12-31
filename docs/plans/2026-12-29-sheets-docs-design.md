# Google Sheets and Google Docs — design

Status: owner decisions taken on 29 December 2026 (one consent flag per product; a broad administrative operation set; reads ship before writes). Phase 1 (reads) merged to `main` on 30 December 2026 with live evidence recorded in the README. Phase 2 (writes) is implemented; on 30 December 2026 one owner-approved live write of each action passed read-back on a new test spreadsheet and a new test document, except Docs `add-table-rows`, which has offline tests only (the test document had no table). A third step, added the same day at the owner's request, widened formatting for real administrative work: Sheets explicit `numbers`, `formulas`, `font_family`, `row_height`, `merge`, dropdown `validate` and `conditional-format`; Docs `create`, `layout` (paper, margins, default font), per-paragraph style on insert (alignment, indent, spacing, border, page break before), any Google font and small caps. All of these passed one live write each. Three API facts learned live: a Docs list preset must be a current enum name, a conditional rule rejects `underline` and an empty `textFormat`, and a formula stored through `formulaValue` keeps its leading `=`. A fourth one surfaced in review: Docs `lineSpacing` is a percentage of normal (100 is normal), so Sela sends the caller's percent unchanged; the first letter rendered with collapsed lines because 1.15 was sent instead of 115. One implementation detail learned in phase 2: the plan store re-indents JSON on disk, so snapshots are compared structurally, not byte for byte. Scope: bounded reads and plan-bound writes for Google Sheets and Google Docs under the rules that already govern Gmail, Calendar, Contacts and Drive.

## Goal

Today Sela can only export a Sheet to CSV (first tab) and a Doc to text or PDF through Drive. It cannot change a cell or a paragraph. This design makes Sela usable for administrative work: read part of a sheet, keep a ledger or tracker current, build a new spreadsheet with the right tabs and formatting, add sections and table rows to a running document, fix a phrase everywhere, and make both look right. Files hold the user's data, so every write keeps the existing rule: preview an exact snapshot, the agent records real chat consent, execute once, read back, never retry an unknown outcome.

## Consent and console preparation

One opt-in per product, both requiring `--reauth`:

| Flag | Google scope | What Sela exposes |
|---|---|---|
| `--sheets` | `spreadsheets` | all reads; writes only through plans |
| `--docs` | `documents` | all reads; writes only through plans |

Connection files record two new booleans, default false, so existing connections never gain access silently. A command that needs an opt-in refuses before credential access and names the flag. At Google these scopes permit deleting and sharing every spreadsheet and document; Sela exposes none of that, and the setup guide says so. A token that already carries the full Drive scope would be accepted by these APIs, but Sela does not reuse Drive consent: consent is per purpose.

Console steps for the owner, in the Sela Cloud project: enable **Google Sheets API** and **Google Docs API** under APIs & Services → Library; declare `https://www.googleapis.com/auth/spreadsheets` and `https://www.googleapis.com/auth/documents` in the Google Auth Platform data-access list; then repeat the login with every existing opt-in preserved, for example `--profile gmail-calendar-write --mail-modify --calendar-freebusy --contacts --drive-write --sheets --docs --reauth`.

## Delivery

1. **Reads and consent.** The two flags, connection state, `sheets get`, `sheets read`, `docs read`, `--skill sheets`, `--skill docs`, help, overview, setup guide. Reviewed and merged on its own, with one live read per product as limited evidence.
2. **Writes.** `sheets preview --action …` and `docs preview --action …` with the existing `plan show` / `plan approve` / `plan execute`. Reviewed separately, with one owner-approved live write per product.

## Google Sheets

### Reads (phase 1)

- `sela sheets get --account ALIAS --id SPREADSHEET_ID` returns the title and the tabs with `sheetId`, title, grid size, frozen rows and columns. No cell data.
- `sela sheets read --account ALIAS --id SPREADSHEET_ID --range 'Tab!A1:F50'` returns one explicit block as rows of strings, formatted as Sheets shows them. Bounds: one tab, an explicit A1 block (no whole columns or rows), at most 500 rows and 50 columns per call, each cell cut at 2,000 characters with a flag. Formulas are not returned, only their results.
- `sela sheets read --account ALIAS --id SPREADSHEET_ID --tab Januari [--start-row N]` reads the used area of one named tab through a window of rows: it looks the tab up in the metadata, reads the first columns of rows `start-row` to `start-row + limit - 1`, drops trailing empty rows and columns, and reports `used_range`. `limit_reached` means the window was filled and more rows may exist; `columns_cut` means the tab is wider than 50 columns. Exactly one of `--range` or `--tab` is accepted.

### Writes (phase 2), input JSON outside the repo

- `sheets preview --action create` — `{"title":"Keuangan 2027","tabs":["Januari","Februari"],"rows":{"tab":"Januari","values":[[…],[…]]}}` creates one new spreadsheet with the given tabs and writes an optional first block. Nothing existing is touched. The result names the new spreadsheet ID and URL.
- `sheets preview --action add-tab` — `{"spreadsheet_id":"…","title":"Maret","rows":200,"columns":10}` adds one tab to an existing spreadsheet. Refuses if a tab with that title already exists.
- `sheets preview --action set` — `{"spreadsheet_id":"…","range":"Tab!B2:D4","values":[[…],[…],[…]]}` replaces one rectangular block. The block must lie inside the tab's grid, at most 500 rows, 50 columns and 10,000 characters per cell. Values are always sent with `RAW`, so nothing becomes a formula; a cell that starts with `=` stays text. Empty strings clear cells. The preview stores `before` and `after` and a count of non-empty cells replaced.
- `sheets preview --action append` — `{"spreadsheet_id":"…","range":"Tab!A:C","values":[[…],[…]]}` adds rows after the last row of that table (`INSERT_ROWS`, `RAW`). Append never overwrites, so the preview shows the last five existing rows for context. At most 500 rows and 50 columns per plan.
- `sheets preview --action format` — `{"spreadsheet_id":"…","range":"Tab!A1:C1","cells":{"bold":true,"background_color":"#D9EAD3","h_align":"CENTER","number_format":"#,##0"},"columns":{"width_pixels":140},"freeze":{"rows":1}}` applies an allow-list of formatting to one block: bold, italic, underline, strikethrough, font size (1–400), text color and background color as `#RRGGBB`, horizontal and vertical alignment, wrap, number format pattern (at most 255 characters, entered raw), column width in pixels (1–1024), frozen rows and columns (0–100). Sela builds the Google field mask from these keys only; callers never supply a mask. Borders, merged cells, data validation, conditional formatting, charts, images, notes and named ranges are excluded.

Execution for every action: re-read what the preview saw (`before` block, last rows, tab list, or nothing for `create`), refuse if it changed, send one request, read back and require equality with the approved result. Sheets has no revision precondition, so a change landing between the re-read and the write on `set` or `format` can be overwritten; the plan and the skill say so. `append` and `create` cannot overwrite anything.

Not included: deleting tabs, spreadsheets, rows or columns, inserting rows in the middle, moving or copying tabs, formulas (`USER_ENTERED` is never used), sorting, filters, protections, macros, whole-column ranges, and writes without a named tab.

## Google Docs

### Read (phase 1)

- `sela docs read --account ALIAS --id DOCUMENT_ID` returns the title, `revision_id`, the number of tabs (only the default tab is read) and `blocks` in document order: a paragraph block carries its named `style` (`NORMAL_TEXT`, `TITLE`, `SUBTITLE`, `HEADING_1` to `HEADING_6`), `list` (`bullet` or `numbered`), its exact `text` and the `links` destinations of its runs, never followed; a table block carries `rows` of cell strings. Images appear as `[image]`, footnotes as `[footnote]`. Bounds: at most 5,000 blocks and 200,000 characters, beyond which `truncated` is true and `omitted_blocks` counts the rest. Drive's text export stays available; this read keeps the structure and the revision ID that previews need.

### Writes (phase 2), input JSON outside the repo

- `docs preview --action insert` — `{"document_id":"…","at":{"end":true},"paragraphs":[{"style":"HEADING_2","text":"Ringkasan"},{"style":"BULLET","text":"…"}]}` or `"at":{"after_text":"an exact full paragraph"}`. Callers never pass indices. The anchor is resolved from a fresh read: `end` is the last body paragraph; `after_text` must match exactly one paragraph by its full text. Styles: `NORMAL_TEXT`, `TITLE`, `SUBTITLE`, `HEADING_1` to `HEADING_6`, `BULLET`, `NUMBERED`. Optional per-paragraph text formatting uses the same allow-list as `format`. At most 200 paragraphs and 100,000 characters per plan, no control characters.
- `docs preview --action replace-all` — `{"document_id":"…","find":"old phrase","replace":"new phrase","match_case":true}`. Exact, never a regular expression. The preview stores the occurrence count; zero or more than 100 refuses, `find` is at least two characters.
- `docs preview --action format` — `{"document_id":"…","targets":[{"paragraph":"an exact full paragraph","substring":"one phrase in it","style":{"bold":true,"font_size":12}}]}`. A target is one paragraph matched by its full, unique text, with an optional substring that must occur exactly once in that paragraph. Paragraph formatting: named style, alignment (`START`, `CENTER`, `END`, `JUSTIFIED`), line spacing (100–300%), space above and below (0–100 pt). Text formatting: bold, italic, underline, strikethrough, font size (1–400), text color and background color as `#RRGGBB`, font family from a fixed list (Arial, Calibri, Cambria, Comic Sans MS, Courier New, Georgia, Impact, Roboto, Times New Roman, Trebuchet MS, Verdana). At most 50 targets per plan.
- `docs preview --action add-table-rows` — `{"document_id":"…","table":"first cell text of the table's first row","count":3,"values":[["a","b"],["c","d"],["e","f"]]}`. The table is found by the exact text of its first cell, which must be unique among tables. Rows are added at the end of that table with one cell per column; each value is plain text written with the table's existing column count. At most 50 rows per plan.

One live document on 29 December 2026 returned an empty `revision_id`; a document without a revision ID cannot be preconditioned, so writes to it are refused rather than weakened. Execution for every Docs action: re-read the document, refuse if `revision_id` changed or a resolved anchor no longer resolves, send one `batchUpdate` with `requiredRevisionId` set to the previewed revision so Google itself rejects a concurrent edit, then read back the affected paragraphs, cells or occurrences and require equality. A mismatch is `unknown`, never retried.

Not included: deleting content, creating documents or tables, removing table rows, images, comments, headers, footers, footnotes, tabs other than the default, regex search, moving sections, hyperlinks, page settings, and sharing (which stays in Drive).

## Plan, approval and execution model

Both products reuse the 15-minute immutable plan store and `plan show` / `plan approve` / `plan execute` with no change for the user. A payload carries the account, the file ID, the file title read at preview time, the exact write, the `before` context and a SHA-256 over all of it; the plan hash covers that payload. `Perform` gains `sheets.create`, `sheets.add-tab`, `sheets.set`, `sheets.append`, `sheets.format`, `docs.insert`, `docs.replace-all`, `docs.format`, `docs.add-table-rows`. Each follows precheck → one write → read-back → `succeeded`, or `unknown` with what is known for reconciliation. A refused precheck consumes the plan and reports `failed`; nothing is retried automatically.

## Tests and evidence

Offline with synthetic transports before any review: exact request paths, query options (`RAW`, `INSERT_ROWS`, `requiredRevisionId`), field masks built only from allow-listed keys, read-only methods on reads; validation of IDs, ranges, blocks, anchors, colors, sizes and counts; opt-in gating before credentials; `before`/`after` snapshots and tamper rejection; precheck refusal on changed revision or changed cells; read-back verification; provider errors sanitized and recorded as `unknown`. Help, `--skill sheets`, `--skill docs`, the overview capability list, the setup guide's two new optional sections and `README` ship with the matching phase. Live evidence is one bounded read per product in phase 1 and one owner-approved write per action family in phase 2, recorded as limited evidence, never as broad assurance.
