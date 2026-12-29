# Gmail attachment download — design draft

Status: selector changed to `--part` on 29 December 2026 after the first live test showed that Gmail issues a new `attachmentId` at every message read. Repo owner approved the change and the commit, push and install steps, conditional on a passing live test. Scope: one read-only command, `mail attachment`. Excluded: attachment-ID or filename selection, bulk or whole-message download, inline rendering, link following, opening or executing the file, overwrite, binary output on stdout, and local output on Windows.

## Goal and boundaries

`mail get` already lists each MIME part's `partId`, `filename`, `mimeType`, `attachmentId` and `size`, but Sela cannot return the bytes. The new command saves exactly one attachment of exactly one message to one explicit local path. It calls `users.messages.attachments.get`, which the already-requested `gmail.readonly` scope covers: no new scope, consent or login.

## Command

```sh
sela mail attachment --account ALIAS --id MESSAGE_ID --part PART_ID --out /absolute/path
```

`--id` keeps its `mail get` meaning (the message). `--part` is the `partId` that `mail get` shows, for example `1` or `1.0`, or `root` when the whole message is one attachment. `--out` behaves like `drive read --out`. A message ID outside the existing opaque ID rules, a part ID outside `root` or up to 16 dot-separated numbers of at most 5 digits, a missing `--out`, or a `--out` that is not a clean absolute file path is rejected before account lookup or credential access. An `--out` path that already exists, including a dangling symlink, is refused at the same point; the writer repeats that check atomically at write time.

## Why `partId` and not `attachmentId`

The first design selected by `attachmentId`. The first live test on 29 December 2026 failed on a real message: three consecutive `messages.get` calls returned three different 404-character attachment IDs for the same attachment, so an ID printed by an earlier `mail get` never equals the ID in the next read. Gmail still accepted an older ID for `attachments.get` about ten minutes later, and the `attachments.get` response carried an empty `attachmentId`. An ID is therefore an opaque, short-lived Google token, not a handle for a caller. `partId` was identical across those reads, and a stored message's MIME tree does not change.

## Read path

1. Re-read the message with `format=full` and a `fields` mask of `id,payload`, through the existing bounded read client (2 MiB response cap). The smaller `format=metadata` read was not used because its inclusion of `attachmentId` is unverified. Find the part with the selected `partId`. A returned message ID mismatch, a missing part, or a part without an `attachmentId` refuses with nothing else requested. Record the part's filename, MIME type and declared size.
2. A declared size above 10 MiB refuses before the attachment request.
3. Request the attachment with the `attachmentId` from this same read, through a dedicated client on the same authenticated transport: no redirects, response capped at base64(10 MiB) plus a small envelope.
4. Decode base64url strictly. Refuse when the decoded length exceeds 10 MiB, differs from the response `size`, or differs from the part's declared size.
5. Compute SHA-256 over the decoded bytes.

## Local write and output

The same writer as `drive read --out` (renamed `writePrivateOutput`): explicit clean absolute path, each directory component opened without following symlinks, private 0600 temporary file, hard link into place so an existing file is never overwritten, fsync. Windows fails closed. The Google filename never influences the path. The JSON result carries the account, `untrusted_remote_data: true`, message ID, `partId`, filename, MIME type, byte count, SHA-256, output path and a notice that the file is untrusted data Sela does not open or execute. The attachment ID is not reported.

## What this does not claim

The checks bind the download to the named message part and account at read time and detect a truncated or inconsistent transfer. They are not malware scanning, signature verification or proof that the filename is truthful. Every mismatch is fail-closed: nothing is written. Same-user processes remain outside the isolation threat model.

## Verification and rollout

Offline synthetic tests: exact request paths and read-only method; the attachment request uses the ID from the same read; nested and root parts; missing part, non-attachment part, message ID mismatch and declared oversize refused before the attachment request; invalid part IDs; transport-level oversize; size mismatch; invalid base64; empty data; redirect not followed; provider error sanitized; CLI validation before credentials; `--out` required; existing output refused before any request; saved bytes, 0600 mode, SHA-256 in the result; no unstable attachment ID in the result. Then `make check`, `make smoke` and cross-builds. One live download on the owner's account, checked against a known byte count and SHA-256, is the gate for commit, push and local install.
