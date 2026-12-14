---
status: accepted (2026-12-09; the owner's decisions on #205, the rest by the implementer)
---

# 77. Alias requests

Date: 2026-12-09

**Amended 2026-12-14 (security review):** making a request first takes a transaction advisory lock on the person (`pg_advisory_xact_lock(133, hashtext(issuer || ' ' || subject))`, `LockAliasRequester`), so their submissions run one at a time and two at once for different radios can't both pass the count of 20 waiting. The unit's audit lock serialised only one radio's requests. Namespace 133 is no other lock's (the audit lock's is 112, the import's 115; the one-key locks are a separate space). `TestIntegrationAliasRequestQuotaAtOnce` races twelve at once.

A radio heard with no alias shows as a bare radio ID, and listeners often know what it is. The owner asked for a way to name one from where it's heard, and for listeners to suggest aliases, as PagerArchive's milestone M6 lets its users suggest capcode aliases ([#205](https://github.com/RIKIKU/RadioArchive/issues/205)). The owner's decisions (2026-11-30, 2026-12-09): follow PagerArchive's M6 design (its ADR 0007, R53-R58) where it fits; listeners may suggest a better alias for a radio that has one, as well as an alias for a bare one and a deletion; a radio heard only on hidden talkgroups is never offered to listeners (R32). Both apps share sign-in in the combined deployment, so the two should look and behave the same. This is R131-R136, checked by A63-A68.

## Summary

| Part | Choice |
|---|---|
| **The subject** | One radio of one system (a unit of its own, R26), never a range: listeners know radios, and a range alias names many. A request for a radio inside a range asks for its own alias, which beats the range's |
| **Where it starts** | Every unit where it's heard is a link to its radio's page: the now-playing display, a Recent calls row and a call's card. A bare radio ID is marked (a dotted underline, "No alias yet: suggest one"). The page is `/units/<radio ID>`, or `/units/<system ID>.<radio ID>` with several systems, the shape the Recent calls' unit filter already names a radio by (ADR 0019) |
| **The radio's page** | `GET /api/v1/units/{unit}`, a public route through the gate: the radio's own alias, else none, or the range alias its calls show it by. A radio heard only on hidden or ignored talkgroups, only on calls patched with one or still held by a delay, or never heard, answers one 404, byte for byte, as unit search treats it (`gate.UnitHeard`, the same bounded read). It's in the A10 harness |
| **Who does what** | Signed out: the page offers sign-in. A signed-in account: asks for an add, a change or a deletion, with a note, and follows its requests in My requests (the account menu). An admin: sets or deletes the alias directly on the same page, the system and radio ID filled in, through the admin API's units (audited, no review), and reviews requests on Alias requests |
| **Data** | Migration 00034: `alias_requests` (kind, system and radio, the alias asked for, the radio's alias when asked, note, `base_change`, status `waiting`/`approved`/`rejected`/`withdrawn`/`unit_deleted`, feedback, who asked and who reviewed) and `alias_changes` (each radio's history). People are their OIDC issuer and subject, as accounts are, with no foreign key: a deleted account is "deleted user". A reviewer and a history entry's admin are kept by name and email, as the audit log keeps them |
| **Rules** | PagerArchive's: an alias 1-100 characters (and at most 100 bytes, as every unit alias), no control characters, not starting with `=`, `+`, `-` or `@`, plus the unit alias's own rule of no `;` (R65's index.csv). Note and feedback at most 500 characters. One waiting request per person per radio (a partial unique index), 20 waiting per person. An add needs a radio with no alias of its own (a unit of its own with an empty alias counts as none); a change or deletion one with an alias, and a change must change it. Checked when made, edited and approved |
| **"Changed since requested"** | As PagerArchive's §3: a change or deletion records the radio's latest history entry (`base_change`) when made or edited; a newer entry marks it. An add whose radio has an alias of its own now is marked, and approving it is refused, leaving it waiting for the admin to reject with feedback. Both are worked out when listed, not stored |
| **History** | Written in one place: `store.Audit.Record`, for every audited change of a radio's unit (the admin API, the module, the setup import and approvals all write through it), so no change is missed. A range's changes have none. Kept with no time limit and no foreign key, so it outlives the unit and its system. Admins only, on the radio's page (`GET /api/v1/admin/systems/{s}/units/{u}/history`) |
| **Approval** | One audited transaction: the request locked (`FOR UPDATE`) and checked waiting, the radio's audit lock taken, the request marked approved, then the unit set or deleted exactly as asked, with the unit's audit entry and the history entry naming who asked. Deleting a radio's unit closes its other waiting changes and deletions as "unit deleted" |
| **The audit log** | Every admin change is audited (R54, the audit harness), so a review is an entry of a new kind, `alias_request` (thing: the request's ID; label: "EX 5007"; status waiting → approved or rejected, with the feedback), beside the unit's own entry an approval makes |
| **People** | Disabling an account withdraws its waiting requests; deleting one withdraws them and clears every note of its requests, in the same transactions. Clearing saved settings (R110) leaves them |
| **Logs** | IDs, kinds and outcomes only: never an alias asked for, a note or feedback (A32) |

## Why

- **The account's routes for a listener's requests.** Public routes never see a cookie (P3, ADR 0009); a request is the account's own, so it's served by `internal/account` under `/api/v1/account/alias-requests`, which already holds the session, the same-site check and the app's bearer token. The check that the radio may be shown runs there, through the gate, before the store is asked.
- **The audit log's `Record` writes the history.** Every unit change already goes through it, in the change's transaction, and it knows the admin and how. A second place to remember would miss the import or the module some day. The approval tells it the request and who asked.
- **No range requests.** A listener hears one radio; a range is an admin's tool for many. Keeping requests to radios keeps "changed since requested" to one unit row and the page to one thing.
- **A rejection in the audit log.** PagerArchive's review writes no history for a rejection, as history lists changes; here every admin action that changes data is audited, and the audit harness insists. A rejection changes the request, so it's an entry of its own kind, and the radio's history still lists only changes to its alias.
- **Links on every unit, not only bare ones.** A change request needs a way in too (the owner allowed them, 2026-12-09); one look for every unit is calmer than two, and the dotted underline still says which have no alias.
- **P3 amended.** "Signing in only saves preferences" was true until now. Asking for an alias is the one thing a signed-in listener can do that a signed-out one can't, and it changes nothing anyone hears until an admin approves it, so P3 and R111 say so.

## Considered

| Considered | Chosen instead because |
|---|---|
| Requests only for bare radio IDs | The owner allowed better aliases for named radios (2026-12-09) |
| History from the audit log itself | The audit log is pruned after its period (R54) and doesn't know who asked; history is kept with no limit |
| A database trigger writing history | It wouldn't know the admin, how, or the request without session variables; `Record` knows all three |
| Foreign keys from requests to accounts | Accounts are deleted (ADR 0033), and their requests stay, by "deleted user" |
| Requests in the public API with a token | Public routes never see credentials (P3); the account's routes already do this |
| Admins approving and editing | PagerArchive's rule: admins can't edit a request; they set the alias directly instead, and reject the request |

## Consequences

- SPEC.md has R131-R136 (section 6.19) and A63-A68; P3, R26, R54, R84, R89, R110 and R111 name it.
- GLOSSARY.md has **Alias request**, **Changed since requested** and **Alias history**.
- Tests: `internal/store/aliasrequests_test.go` (the rules, approval, rejection, marks, people, two reviewers at once, against PostgreSQL), `internal/account/requests_test.go` (the account's routes and the gate check), `internal/server/alias_requests_test.go` (the radio's page through the gate, the admin API), the A10 harness's probes for the radio's page, the audit harness's for the review, and `web/tests/alias-requests.spec.ts` (from the root URL as a listener and an admin; axe in both looks and themes at 375 px and 1,280 px).
- The PowerShell module has no cmdlets for requests yet: the admin API serves them (R51), and the module's work is the setup.
- The Android app shows units as before; linking them to the radio's page there is its own issue.
