# Drive folder Trash — approved design

Ans approved folder Trash with a complete paginated inventory of at most 500 descendants, a separate confirmation for the exact folder and contents, and a single folder mutation. Folder restore is not included. No permanent deletion, empty Trash, shared-drive writes, or automatic cleanup.

## Contract

- Inventory every visible descendant recursively, including nested folders and previously trashed items where Drive lists them. Include exact IDs, names, parent relationships, MIME types, observed versions, owners and trash status. Never follow shortcuts. Fail closed on malformed metadata, cycles, duplicate IDs, permission errors, `incompleteSearch`, page failures, or over 500 descendants. The selected folder does not count toward the 500. An empty folder is valid.
- Snapshot is part of the immutable, account-bound expiring plan and rendered for the user. Explicitly state the inventory is a bounded observation, not an atomic or provably complete snapshot of hidden/inaccessible items; contents can change after the final check. Warn that Trash is automatically deleted after 30 days, access can persist, and recovery is not guaranteed.
- The user separately confirms the exact folder and observed descendants after preview. Chat consent remains agent-attested; CLI cannot independently authenticate the chat or enforce display. OAuth consent is not action consent.
- Immediately before the mutation enumerate again and compare the canonical snapshot; missing, changed, added, inaccessible, incomplete, or too many items stops before sending the folder mutation. This reduces but cannot eliminate concurrent races. One PATCH sets only the selected folder `trashed=true`; never individually trash its children. The consumed plan is not retried on errors.
- Read back the folder and observed descendants. Do not claim a complete tree result solely from a successful folder response; if any observed descendant cannot be verified as trashed, return unknown and do not retry. Previously explicitly trashed items must not be treated as newly trashed by Sela. Because provider propagation and recovery semantics may differ, folder restoration and automatic rollback remain out of scope.

## Verification and deployment

Synthetic tests cover nested and empty inventories, pagination, cap and incompleteness failures, cycles/duplicates/malformed metadata, snapshot binding and drift, exact folder-only mutation, readback and unknown, single-attempt ledger, existing file Trash and folder restore refusal. No live Google reads or writes during implementation/review. Independently review the frozen commit before merge/install. Any later live folder Trash requires a separately displayed exact plan and user confirmation.

Google documentation: https://developers.google.com/workspace/drive/api/guides/delete — `trashed` can derive from a trashed parent; `explicitlyTrashed` distinguishes direct Trash. It does not establish that restoring a folder reliably restores every descendant.
