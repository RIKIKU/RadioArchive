---
status: proposed
---

# 82. Features being tried out, and the speaker's links

Date: 2026-12-31

[Issue #274](https://github.com/RIKIKU/RadioArchive/issues/274). `SPEC.md` R143-R143g, A75-A79; migration 00037.

**The owner's decisions.** On 2026-12-17 the owner chose, for both apps, one reusable "Who can see this?" setting inside each app for features being tried out, not a hosted flag service; PagerArchive built it first (its ADR 0070, public). On 2026-12-31 the owner chose Play on a speaker (ADR 0081, issue #267) as the radio's first feature behind it, starting at **Chosen testers**, released with the setting. Everything else here is the builder's (Claude's), and is proposed.

This amends [ADR 0081](0081-a-listening-set-as-one-stream-for-speakers.md): the stream is a public listener as before, but while the feature isn't for everyone it opens only for a link that carries a token.

## Summary

| Part | Choice |
|---|---|
| **Choices** | Off (nobody, admins included), Admins, Chosen testers (admins and the accounts chosen), Everyone (every listener, signed in or not) |
| **Declared** | `internal/features`: `Declared`, each with a key, name, description and starting choice. The page only sets who sees them |
| **Tables** | `feature_access` (one row once changed; none is the declared start) and `feature_testers` (feature, account), in the radio's own database. Nothing is shared with PagerArchive |
| **Testers** | Accounts by issuer and subject. A foreign key deletes them with the account; a trigger drops them when it's disabled |
| **Admins** | An admin is one *now*: the session's role and status on that request, or the account's row as a link opens |
| **Hidden** | `GET /api/v1/account` names only what's open; its routes answer `http.NotFound`, as the mux does for a route that isn't there |
| **Unreadable** | Off, logged, after at most 2 s; the account and every other route carry on. The Features page answers 500 rather than guess |
| **Audit** | Kind `feature`, thing the key: `access` before and after; `tester` with the account's subject, named when read |
| **Speaker's link** | `?token=`: the expiry and the account's subject, HMAC-SHA-256 (128 bits kept), key derived from the OIDC client secret with HKDF |
| **Lifetime** | 7 days; checked once, as the stream opens, with the account's access then |
| **At Everyone** | No token needed or given; any link opens |

## Why a setting inside the app

PagerArchive's ADR 0070 has the owner's reasons, which hold here: no new service to run or depend on, nobody's identity told to a third party, and nothing beyond "a few people, then everyone" is needed. The two apps never share a database (the combined deployment's rule), so the radio has its own copy, in the same shape and words, so an admin of both finds the same page.

## The shape, as PagerArchive's

The four choices, the declared features, admins always among the testers, testers kept whatever the choice, a feature open for good taken out of the code and its rows deleted at the next start, and the page's look all follow ADR 0070. What differs:

- **Everyone includes signed-out listeners.** PagerArchive's users all sign in; the radio is public (P3). A feature for everyone is one the radio would have without the setting, so it's everyone's.
- **No service accounts.** The radio has none; the PowerShell module signs in as an admin (ADR 0028) and sees what an admin sees, testers included.
- **No background work.** Nothing the radio does without a request needs a feature yet, so there's no SQL helper like PagerArchive's `feature_open` and no separate connections: each read has its own 2 s limit, so an unwell database makes the feature Off quickly rather than holding up the request.
- **Tester entries in the audit log hold the account's subject alone**, named when the log is read, or "deleted user" (ADR 0080). PagerArchive logs them to its log by user ID.

## The speaker's links

### The problem

A speaker (Cast, AirPlay, DLNA) fetches the stream's URL by itself, with no cookie or header (ADR 0081). A cookie check can't tell a tester's speaker from anyone's. Without something in the link, the stream would either answer anyone, which isn't "hidden", or nobody, which isn't "for testers".

### The token

`GET /api/v1/account/speaker-link`, an account route, gives a listener the feature is open to a token; the page puts it in the stream link as `token=`. It's:

```
base64url( expiry (8 bytes, Unix seconds, big-endian) || account subject || HMAC-SHA-256(key, "speaker" || 0 || expiry || subject)[:16] )
```

- **Signed, not stored.** The server keeps nothing per link, so there's no table to grow or clean, and a link works on any replica.
- **The key** is derived from `OIDC_CLIENT_SECRET` with HKDF (info `radioarchive speaker links v1`), as the sign-in cookie's key is (ADR 0009). There's no new setting or secret to keep. Rotating the client secret stops every link; a listener's page asks for a new one when it next opens. With sign-in off there's no key and no account, so the stream opens only at Everyone.
- **The feature's key is signed in**, so a token for this feature opens no other.
- **128 bits of MAC** keep the link short (about 50 characters for a typical subject), well under the 8 KB a request line may be.
- **The subject is in the clear.** It's Authentik's user ID, opaque, already in the radio's URLs for admins. It isn't a name or an address. Encrypting it would hide nothing that matters and add a second primitive.

### Checked once, as the stream opens

The server's gate in front of the stream (`server.WithStreamGate`) reads the feature's choice: at Everyone it opens; at Off it never does; otherwise it checks the token's signature and expiry, then reads the account named: it must exist, be active, and the feature be open to it now (an admin for Admins; an admin or a tester for Chosen testers). It reads the token from the URL and nothing else of the request: public routes still never see cookies (P3).

It's checked only as the stream opens. A stream never ends by itself and a speaker playing shouldn't be cut off by a change on the Features page; a speaker that reconnects (a network drop, a restart, Safari letting go after a pause) opens it again and is checked again.

**So when a tester loses access**, their links stop at once for the next opening, because the account is checked, and in any case at their expiry. The account check is the stronger guarantee; the expiry bounds a link that has got about while its tester is still one.

### The lifetime: 7 days

- A speaker left playing over a weekend reconnects after its network drops without anyone pressing anything.
- A link copied into a player's own app (Copy stream link, the DLNA case) keeps working for a week, then needs copying again from the page, which asks for a fresh token once a day before expiry.
- A link that has been passed on works for at most a week, and only while its tester still is one.
- Shorter (a day) would make copied links fail overnight, in the middle of testing; longer would only lengthen what a passed-on link is good for.

### Never logged

- The API logs no request URLs. The gate and the account route log nothing about tokens; the account route's answer is `no-store`. `TestIntegrationFeaturesSpeaker` checks no log line holds one.
- The production proxy's stream location already has `access_log off` (ADR 0081), as the address holds the listening set. A deployment without that location logs the address, token included, as the privacy policy says of any address.

### Hidden means no trace

A stream that may not open, and the speaker-link route for someone it isn't open to, answer `http.NotFound`, exactly as a route that isn't there: the same status, headers and body, for GET and HEAD, before any limit counts it (a route that isn't there isn't limited either). What can't be hidden: the repository is public, and another method on the route answers 405, as for any route.

### At Everyone

The link needs no token and the speaker-link route gives none (`{"token": null}`). A link with a token still opens. Back to Chosen testers, a tokenless link stops at its next opening.

## Considered options

| Decision | Rejected | Why |
|---|---|---|
| Proof in the link | A random token kept in the database per link | A table to grow, clean and back up, for what a signature does without state |
| Proof in the link | The listener's session ID in the URL | A session is a sign-in; a link is pasted into other apps and devices |
| Proof in the link | Hide the stream behind an unguessable path | Can't be taken back from one tester without changing it for all |
| Checking | At every write to the stream | Would cut off a playing speaker; the owner wants it never to stop (ADR 0081) |
| Checking | The signature alone, not the account | A tester taken off would keep a working link for up to 7 days |
| Key | A new `SPEAKER_LINK_SECRET` | One more secret for the operator, for no gain over HKDF from the client secret |
| Lifetime | 24 hours | Copied links fail overnight during testing |
| Lifetime | 30 days or none | A link passed on works too long |
| Everyone | Everyone signed in, as PagerArchive | The radio is public; the stream was everyone's before the setting |

## How each choice is verified

- `internal/features`: `TestLinks` (expiry to the second, every byte, another key, another feature), `TestNoGate`, `TestAccessValid`; against a database, `TestIntegrationGate` (each choice for an admin, two listeners and someone signed out; another feature's testers; the list; the audit entries, testers named when read and "deleted user", the entries holding subjects only), `TestIntegrationGateAccounts` (disabled, enabled, demoted, links), `TestIntegrationGateLeftOver` (prune, nothing declared, unreadable).
- `cmd/radioarchive`: `TestIntegrationFeaturesSpeaker` (A75, A76: through the binary with a real sign-in: what's answered as a route that doesn't exist, GET and HEAD; a playing stream not cut off; no token in the logs), `TestIntegrationFeaturesUnreadable` (A77), the admin routes, the binary's routes and the audit harness's probes.
- `web/tests/features.spec.ts`: A78 and A79 in the browser, `@live` as the setting is the whole radio's.
- **Not verified**: a real speaker opening a link with a token (none was available, as for ADR 0081).

## Consequences

- An upgrade needs nothing done and no new setting: migration 00037 adds two empty tables and a trigger. The speaker starts at Chosen testers with nobody chosen, so only admins see it until an admin chooses.
- Any later feature uses this: `docs/features.md` is the recipe.
- The Android app, if it hands the stream to Cast, asks for the same token.
