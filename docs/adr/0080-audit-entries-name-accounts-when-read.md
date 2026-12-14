---
status: accepted (2026-12-14, by the implementer, from a security review; the privacy policy decides it)
---

# 80. Audit entries name accounts when they're read

Date: 2026-12-14

A security review (2026-12-14) found that the audit log kept the name and email of an account after the account was deleted:

- **The deletion's own entry.** `store.DeleteAccount` recorded the account as it was, `name` and `email` among its fields, labelled with the name (or the email).
- **Earlier entries.** Role and status changes, and ending an account's sessions, labelled their entry with the account's name or email.

The audit log is append-only, and its entries are kept up to 730 days (R54). The privacy policy says a deletion removes the account's name and email within 30 days, and that the audit log keeps only "that your account was deleted". So the log broke the policy for up to two years after each deletion.

This ADR amends [ADR 0029](0029-the-audit-log.md) ("an account deleted later keeps its entries, with the name and email as they were") and [ADR 0033](0033-disabling-enabling-and-deleting-accounts.md) (the deletion's entry "keeping `name`, `email`, ..."). `SPEC.md` R54.

## Summary

| Part | Choice |
|---|---|
| **The deletion's entry** | Kind `account`, thing the account's subject, label `deleted user`, and the fields `role`, `status`, `sessions` and `saved_profile` as they were. Never `name` or `email` |
| **Other account entries** | Role and status changes, and ending sessions, store no label |
| **Reading** | `store.AuditEntries` names each account entry from the account as it is now: its name, else its email. An entry whose account is gone reads `deleted user`, as alias requests name a deleted account ([ADR 0077](0077-alias-requests.md)). One query for the page's account entries (`AuditAccountNames`), by the entry's issuer and the account's subject |
| **Entries already written** | Migration 00036 clears every account entry's label (`deleted user` for a deletion) and drops a deletion's `name` and `email` fields, the rest kept in order. It turns the table's `UPDATE` trigger off for that one statement, in its own transaction |
| **The admins who made changes** | Unchanged: an entry still keeps the admin's name and email as they were (ADR 0029), as an alias request keeps its reviewer's (ADR 0077) |
| **The privacy policy** | Says so: an administrator's own changes keep their name and email until the entries are deleted. Dated 14 December 2026 |

## Why

- **Read-time names, not redaction on deletion.** Redacting old entries when an account is deleted would need a second way through the append-only trigger, one the API itself takes on every deletion. A bug or a misuse there could then rewrite any entry. Naming the account when the entry is read needs no write at all. Nothing that a deletion must forget is ever stored, so no later path can miss some. This is how alias requests already name the person who asked: by issuer and subject, with "deleted user" once the account has gone.
- **An account's name is not what the entry records.** An account entry records what changed: a role, a status, sessions ended. The thing's key (the subject) is enough to find every entry about one account. The label was only for people reading the page. While the account exists its current name serves them better than an old one; once it's deleted, the policy says nobody should be able to read it.
- **The migration's one-off rewrite.** Entries written before this change already hold the names. They're kept up to two years, so leaving them would keep breaking the policy for that long. A migration runs as the table's owner, at startup, under goose's transaction, and turns the trigger off and on again around one `UPDATE` of account entries only. 00026's `Down` already does the same. Nothing in the API gains a way to change an entry.
- **The admins stay named.** The audit log exists to say who changed what. An admin's name on their own changes is the record itself. Admins are the deployment's operators, not listeners. The policy now says that an administrator's changes keep their name.

## Consequences

- A deleted account whose subject signs in again gets a new account row (ADR 0033), and its old entries are named by it again. It's the same person at the same identity provider, so nothing is disclosed to anyone else.
- The Audit log page shows the account's name as it is now, not as it was when the change was made. A renamed account's old entries show the new name.
- An account entry from another issuer (none today: admins change only accounts of their own issuer) would read `deleted user`.
- Tests: `internal/store/account_status_test.go` (`TestIntegrationDeleteAccount`: the deletion's fields and label, the account's earlier entries reading `deleted user`, nothing stored naming it), `internal/store/audit_test.go` (`TestIntegrationRoleChangesAudited`: no stored label, a rename read; `TestIntegrationAuditAccountNamesRemoved`: 00036 over entries written the old way), `cmd/radioarchive/audit_test.go` (the deletion's probe records `role`, not `email`), and the web fixture's account entry, named from the fixture's account.
