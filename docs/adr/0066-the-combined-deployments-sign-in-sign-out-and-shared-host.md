---
status: accepted (2026-11-30, by the implementer; protocol and design choices are delegated, and the owner made the decisions marked "owner")
---

# 66. The combined deployment's sign-in, sign-out and shared host

Date: 2026-11-30

> **Amended 2026-12-14 after a security review.** "ADR 0033 stands as it is" below took for granted that its deletion was already off beside PagerArchive; it wasn't. With `PAGERARCHIVE_URL` and `AUTHENTIK_API_TOKEN` both set, a radio admin's **Delete account** deleted the person's user in PagerArchive's Authentik. Now deleting beside PagerArchive never reaches Authentik, and the radio's blueprint gives its accounts service account no permission to delete users there ([ADR 0033](0033-disabling-enabling-and-deleting-accounts.md)'s amendment). Disabling in either app still disables in both (R107).

M7 puts RadioArchive beside PagerArchive (R102-R107). [Issue #128](https://github.com/RIKIKU/RadioArchive/issues/128) left three questions open: how the radio knows a PagerArchive user, what `email_proven` holds, and how a sign-out or a deactivation in one app reaches the other. PagerArchive's coordinator settled PagerArchive's side on 2026-11-30, and all ten items of [PagerArchive#106](https://github.com/RIKIKU/PagerArchive/issues/106) are released (v1.21.0-v1.28.0). This ADR records the radio's side to match. It amends R103, R105, R106 and R107. [ADR 0033](0033-disabling-enabling-and-deleting-accounts.md) (disabling) and [ADR 0056](0056-the-app-switcher-and-the-shared-look.md) (switcher and look) stand as they are.

## Summary

| Part | Choice |
|---|---|
| **Who may sign in, combined** | A PagerArchive user, or a radio admin. The radio's own Authentik blueprint maps a boolean claim `pagerarchive_user`: true when the user is in the Authentik group `pagerarchive-users` (`RA_PAGERARCHIVE_GROUP`, that by default). The radio checks it only when `PAGERARCHIVE_URL` is set; standalone ignores it |
| **Radio admins** | Always admitted, with or without the claim (owner, 2026-11-30), so a group change can never lock an admin out and the operator account keeps working |
| **`email_proven`** | Unchanged: the proven address itself, as PagerArchive's enrolment sets it (the confirmed email device's address, else the invitation's fixed email) and as the radio's standalone sign-up sets it. The radio says `email_verified` only while it matches the user's current email, ignoring case |
| **Sign-out and deactivation** | OIDC Back-Channel Logout 1.0. The radio's own endpoint, `POST /auth/backchannel-logout`, is its browser provider's `logout_uri`, with `logout_method: backchannel`. The apps never call each other: Authentik sends every logout token |
| **Silent sign-in** | Started by the page, once per browser session, behind a marker cookie the page must read back; a failure returns quietly, signed out. Never on a sign-in the user starts |
| **The host's network** | The radio joins an external `archive` network, never PagerArchive's default one, and nothing on `archive` is named `api` |
| **Databases** | Separate, always (owner). RadioArchive keeps its own Postgres and its own backups in every deployment |
| **"Disabled elsewhere"** | Not shown, for now (owner). Each app shows only its own account status |

## Recognising a PagerArchive user

PagerArchive puts every user it enrols in `pagerarchive-users`, and its API adds earlier users at every start; service accounts are never added. It leaves the claim's name and shape to the radio.

- The radio's blueprint (`radioarchive.yaml`) adds a scope mapping `radioarchive-pagerarchive-user` on scope `profile`, returning `{"pagerarchive_user": <member of the group>}`. It's attached to all three of the radio's providers: the browser's, the PowerShell module's and the Android app's. Authentik puts mapped claims in the ID token and in its JWT access tokens.
- With `PAGERARCHIVE_URL` set, a sign-in whose token lacks `pagerarchive_user: true` is refused unless the account is a radio admin. A browser sign-in gets a refusal page and no account row; a silent check returns signed out, with no page. The app's bearer token ([ADR 0052](0052-the-android-apps-bearer-token-on-the-account.md)) gets `401 invalid_token` and the module's `403`.
- A missing claim (the mapping not applied) counts as false, so it fails closed for everyone but admins, and the server logs the hint once.
- A user taken out of the group without being deactivated keeps an open radio session until it ends. Deactivation ends it at once (below). Listening is public anyway.
- Admission (`pagerarchive-users`) and the preview gate (`radioarchive-preview`, PagerArchive's switcher group) are separate. While in preview, both apply.
- **As built** (S3, 2026-11-30):
  - **The mapping** reads `RA_PAGERARCHIVE_GROUP` as each token is made (both compose files pass `PAGERARCHIVE_GROUP`, default `pagerarchive-users`) and asks for direct membership, `Group.objects.filter(name=…, users=user)`: Authentik 2026.8 deprecates `User.ak_groups`. `scripts/oauth-probe.sh` showed the claim in the ID token and the access token of all three clients, so the app's and the module's tokens are checked by their own claim, not by the account's row.
  - **The order:** the account's row is read first. A radio admin (role admin) is admitted; a disabled account is refused as disabled, as before; anyone else needs `pagerarchive_user: true`. A claim that isn't a JSON boolean counts as false.
  - **The answers:** the browser goes to `/?signin=not_pagerarchive`, whose notice reads "RadioArchive here is for PagerArchive's users. Listening works as before.", logged at info; a silent check goes back to its return path, logged at debug. No row either way. The app's token gets `401 invalid_token`, and no row; the module's `403 not_pagerarchive_user`.
  - **The first admin** must be admitted too: `INITIAL_ADMIN_EMAIL` promotes only at a sign-in that gets that far, so beside PagerArchive the first admin is a PagerArchive user.
  - **No enrolment beside PagerArchive** (owner, 2026-11-30: a radio account comes only from a PagerArchive invitation). The paths, each closed with `PAGERARCHIVE_URL` set: the radio's own Authentik's sign-up flow and its "Sign up" link (`radioarchive-standalone.yaml`'s policies read `RA_PAGERARCHIVE_URL` and refuse, whatever `LISTENER_SIGNUP` says, and the API warns at start when `LISTENER_SIGNUP=true`); a browser's first sign-in and the app's first token, which make a row (only once admitted); `INITIAL_ADMIN_EMAIL` (above). The module never makes a row, and the radio has no invitations or "invite listener" of its own. Standalone keeps self sign-up as before.

### Why a claim, not a policy or a lookup

- **An Authentik policy binding** on the radio's application shows Authentik's own "Permission denied" page instead of returning an OIDC error. A non-member's silent check would then strand them on an Authentik page, which breaks "listening is never blocked". It would also need a binding per client.
- **Authentik's managed `groups` claim** hands the radio every group a user is in when it needs one bit, and its content can change between Authentik versions.
- **An Authentik API lookup per sign-in** adds a network call to every sign-in, and makes the user-admin token a sign-in dependency.

### Why admins are always admitted

The owner, 2026-11-30. An admin is a role in the radio's own database (R55), not in Authentik. A rule that let a group change lock out the last admin, or the operator's own account, which isn't a PagerArchive user, would leave nobody able to fix it from the radio.

## Back-channel logout

Authentik 2026.8 sends a signed `logout+jwt` about a second after end-session, after a deactivation and after an admin revokes a session (#128). It carries `iss`, `aud`, `sub`, the ID token's `sid` and `events`, and no `nonce`.

- **The endpoint:** `POST /auth/backchannel-logout`, form field `logout_token`, body at most 16 KiB, `Cache-Control: no-store`. It's server to server: no cookie, and exempt from the same-origin check. It answers 200, 400 `invalid_request` (the reason logged, fixed text), or 503 when the provider's keys can't be fetched.
- **Its checks, as PagerArchive's:** the signature by the provider's keys, `iss`, `aud` (the browser client's ID), `exp`, `iat` present, `events` an object holding `http://schemas.openid.net/event/backchannel-logout` as an object, a `sub` or a `sid`, and no `nonce`.
- **What ends:** `sub` with `sid` ends that Authentik session's radio sessions only; the radio keeps each session's `sid` from the ID token at sign-in. `sub` alone ends all the account's sessions. `sid` alone answers 200 and ends nothing: a bare `sid` can't be tied to an account, and Authentik always sends `sub`. No listening socket is closed; live listening is public.
- **The provider:** `logout_method: backchannel`, `logout_uri` from `RA_BACKCHANNEL_LOGOUT_URL` (the standalone default is the radio's `api` service on its own network; combined, the radio's unique name on `archive`, below), and `access_token_validity` at least the radio's session length, 30 days. PagerArchive's provider uses 30 days too.
  - **Why the long access token:** Authentik sends a logout token only to a client still holding an unexpired access token from that session. At 5 minutes, a sign-out an hour later would never reach the radio. The radio never keeps or uses the browser's access token, so the longer life gives nothing away.
- **Who causes what:** PagerArchive deactivates a user: Authentik ends their sessions and tells the radio. A radio admin disables one (ADR 0033): `is_active=false` in Authentik, which tells PagerArchive. A radio sign-out goes to Authentik's end-session (built), which tells PagerArchive.
- **Standalone too:** revoking a session in the radio's own Authentik ends it in the radio.

No shared-secret fallback: Authentik signs every token, and a second path would be a second thing to secure.

## Silent sign-in

R103's `prompt=none` check, the radio's own (PagerArchive has its own, with a `pa_silent` cookie).

- **When:** with `PAGERARCHIVE_URL` set, no signed-in account, and no `ra_silent` cookie. The page's root layout does it before it reads `fireground`, share or call parameters.
- **How:** the page writes a session cookie `ra_silent=1; Path=/; SameSite=Lax` and reads it back. Only if the read-back succeeds does it go to `/auth/signin?silent=1&return=<path and query>`. The server adds `prompt=none` and seals "silent" into the attempt.
- **A failure is quiet:** any `?error=` back from Authentik, a failed code exchange, or a refused account returns to the return path signed out, with no failure page, logged at debug.
- **No loops:** blocked cookies mean no read-back, so no check. A sign-in the user starts is never silent. Never on `/auth/*`, `/.well-known/*`, the API or a bearer request.
- **Listening is never blocked:** a signed-out radio still lists and plays, and the return path keeps the link's parameters, so a fireground link survives the hop and adds its channels once.
- **As built** (S2, 2026-11-30): the page under the frame waits for the account's answer, 3 s at most, so a link's parameters are read once, after the hop; a slower answer, or listening already started, means no hop. Not over a sign-in's or sign-out's own return (`?signin=`, `?signed_out=`). Standalone, the server treats `silent=1` as an ordinary sign-in. A silent failure logs `login_required` and Authentik's other errors at debug; a failed exchange or a disabled account keeps its usual log line. The Secure flag is added on https.

### Why the page starts it, not the server

The server can't tell whether the browser kept the marker. With cookies blocked, a redirect on the server's page response would loop for good. The cost is one fetch of the account before the hop: a brief first paint, then the redirect.

## The shared host's network

Agreed with PagerArchive's coordinator, 2026-11-30.

- Compose registers a service's name as a DNS alias on every network the service joins. The radio's `api` on PagerArchive's default network would make `api` there two containers. PagerArchive's `logout_uri` is `http://api:8080/...`, so some of its logout tokens would land at the radio and be refused (wrong `aud`), and PagerArchive's sessions wouldn't end. The same holds on any network both apps' services share.
- **So:** the radio never joins PagerArchive's default network. One external network, `archive`, links them. **Nothing named `api` is on `archive`:** the radio's service there has a unique name (such as `radioarchive`), and its `logout_uri` uses that name. How (renaming the service in the combined overlay, or a separate uniquely named service on `archive` with `api` kept off it) is the overlay's to decide (S5), because renaming touches every script and doc that says `api`.
- PagerArchive's Authentik server and worker join `archive`, so Authentik reaches the radio's endpoint. PagerArchive adds its own `pagerarchive-api` alias and moves its `logout_uri` to it.
- **PagerArchive's files are PagerArchive's.** Its `compose.yaml` stays untouched (R105). A change to its operator files on a host, such as Authentik joining `archive` or the radio's `RA_*` blueprint settings reaching its Authentik, is made by PagerArchive's side. The radio creates the network and documents what PagerArchive's side needs.
- The radio's blueprint goes in PagerArchive's `deploy/authentik/blueprints.d/` (its #106 item 4), or is applied by hand. `radioarchive-standalone.yaml` never goes there.
- **As built** (S5, 2026-11-30):
  - **The overlay** is `deploy/release/compose.combined.yaml`, in the configuration archive. `.env` names it in `COMPOSE_FILE`, so every `docker compose` in the folder reads it, the automatic upgrade's too, with no change to that script. An `include` can't override the release's services, so it isn't one.
  - **A forwarder, not a rename.** `api` stays `api`, off `archive`. A separate `radioarchive-api` service (`nginx:1.28.0-alpine`, read-only) is on `archive` and the radio's network. It forwards only `POST /auth/backchannel-logout` and answers 404 to everything else. It reaches the API by an alias only the radio's network has (`radioarchive-api-direct`), looked up per request, so a recreated API is found again. Renaming `api` would have touched the upgrade script, the CI scripts and the docs, and would have put the whole API on `archive`. Combined, `RA_BACKCHANNEL_LOGOUT_URL` is `http://radioarchive-api:8080/auth/backchannel-logout`, set in PagerArchive's Authentik.
  - **The Authentik-only settings stay required.** Compose checks each file's `${X:?}` before an overlay applies, and for services whose profile is off too, so an overlay can't relax them. A nested default (`${X:-${SWITCH:?…}}`) works on Compose 5.7, but older Compose evaluates it eagerly and broke standalone installs in CI. So combined `.env` gives them random, unused values. The release's `compose.yaml` is unchanged.
  - **The backup** gets `BACKUP_AUTHENTIK=false`: it dumps only the radio's own database. `db` still makes the unused `authentik` database, with a role that has no password. The upgrade's fingerprint reads that database.

## Databases stay separate, always

The owner, 2026-11-30: "why would we join the two databases? to me they are separate applications and there would be significant disadvantages to joining them."

- RadioArchive keeps its own Postgres (`postgres:18`) and its own nightly backups and restore check (R89) in every deployment: on the PagerArchive host as on the recorder host.
- No `setup-db` command. PagerArchive's `BACKUP_EXTRA_DATABASES` and its backup-state volume aren't used.
- The apps fail, upgrade and restore independently. The radio's auto-upgrade backs up and rolls back its own database, as it does alone, and takes the host-wide upgrade lock (built) so the two never upgrade at once.
- In the combined deployment Authentik is PagerArchive's, so PagerArchive's backup covers it and the radio's covers only its own database.
- The cost, accepted: two Postgres servers and two backup sets on one host.

## No "disabled elsewhere" view

The owner, 2026-11-30: not now. The radio's Accounts page shows the radio's own status. A user deactivated in PagerArchive is locked out of both by Authentik and loses their radio sessions by back-channel; the radio doesn't show that state. It can be added later from Authentik's `is_active`.

## Consequences

- The radio's blueprint changes (the claim mapping, the back-channel settings, the 30-day access token). The access token change is applied to an existing Authentik when the release that needs it is installed, with release notes saying so.
- Once admission is checked, a deployment with `PAGERARCHIVE_URL` set refuses non-admins until the claim mapping is applied in its Authentik. That release's notes start with its upgrade steps.
- Silent sign-in goes live on any deployment with `PAGERARCHIVE_URL` set at its next upgrade.
- The combined test stack (A34, A35) runs the radio with its own database beside a real PagerArchive, on `archive`, as production does.
