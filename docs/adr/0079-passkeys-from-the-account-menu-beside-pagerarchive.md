---
status: accepted (2026-12-10; the owner's decisions on passkeys, the rest by the implementer; adding amended 2026-12-10)
---

# 79. Passkeys from the account menu, beside PagerArchive

Date: 2026-12-10

> **Amended 2026-12-10 after the owner's report from production.** Add a passkey linked straight to the setup flow, and the owner got Authentik's "Request has been denied. Flow does not apply to current user." The flow needs an Authentik session, and the radio's session outlives Authentik's: the shared flow's login stage keeps Authentik's session for the browser session only, unless "remember me" is ticked, while the radio's lasts 30 days from its last use. So someone signed in to the radio with no Authentik session was refused.
>
> Add a passkey now opens the radio's own hop, `APP_URL/passkeys/add`, and `passkeys.add` in the account answer is that address. The hop redirects to the radio's sign-in, `/auth/signin`, coming back to a second hop, `/passkeys/setup`. Authentik's authorize step passes straight through with a live session (the radio's providers use implicit consent) and asks the person to sign in without one. Signed in, `/passkeys/setup` redirects to the setup flow with `return=APP_URL/passkeys`. It never starts a sign-in itself, so nothing loops: signed out, it's the Passkeys page. The hop takes an optional `return`, a local path kept as sign-in keeps its return, and `/passkeys` by default. The Android app opens `APP_URL/passkeys/add?return=/` in a Custom Tab and comes back to `APP_URL/`. Both hops are outside `/auth` because a sign-in's return never leads under `/auth`. Standalone, both are the Passkeys page, which says passkeys aren't available.
>
> Two other fixes were ruled out. Passing `next=` to the setup flow doesn't help: Authentik's denied handling reads `next` from the flow executor's API request, not from the flow's address, so it still denies (tried). Linking to the shared sign-in flow with `next=` would make people who are signed in to Authentik sign in again, since that flow applies to anyone. Neither changes PagerArchive's flows, which are PagerArchive's to change.
>
> Where the summary's **Adding** and **How the page learns it** rows name the setup flow as `add`, that no longer holds. The rest stands.

The owner decided on 2026-12-09 that passkeys are passwordless, optional and added from Profile. The password stays for everyone, and the emailed-code reset restores password access if a passkey is lost ([#252](https://github.com/RIKIKU/RadioArchive/issues/252)). PagerArchive adds them to the shared sign-in flow, `pagerarchive-authentication`, with Authentik 2026.11's WebAuthn on its identification stage. Its Profile gets a **Passkeys** section linking to a small setup flow on Authentik and to Authentik's list of the user's passkeys (PagerArchive's ADR 0059, its pull request #150). The radio's three providers already name that flow (ADR 0078), so radio sign-in gets passkeys with it. This is R137, checked by A69.

## Summary

| Part | Choice |
|---|---|
| **Where** | A **Passkeys** row in the account menu, after My requests and before Sign out, opening the radio's own **Passkeys** page, `/passkeys`. The radio has no profile page; that page stands in for PagerArchive's Profile section |
| **What** | PagerArchive's Profile section, word for word and in its look, on the page: its help, **Add a passkey** and **See or remove your passkeys** as secondary buttons, and the hint about the email field. Signed out, the page offers sign-in back to it; signed in with no passkeys (standalone, reached by its address), it says they aren't available here |
| **Adding** | `AUTHENTIK_URL/if/flow/pagerarchive-passkey-setup/?return=…`, in the same tab |
| **Coming back** | To the Passkeys page: `return` is `APP_URL/passkeys`, set by the server |
| **Removing** | `AUTHENTIK_URL/if/user/settings/credentials`, Authentik 2026.11's list of the user's MFA devices |
| **When it shows** | Only with `PAGERARCHIVE_URL` set, and only to a signed-in account. No new setting |
| **How the page learns it** | `GET /api/v1/account` carries `passkeys: {add, manage}` for a signed-in account in the combined deployment; standalone or signed out, the field is absent |

## Why

- **`PAGERARCHIVE_URL` is the switch.** The section only makes sense where the sign-in flow has passkeys, and that's PagerArchive's flow. `PAGERARCHIVE_URL` already means "beside PagerArchive, signing in through its Authentik": it turns on the silent check and admits only PagerArchive's users (ADR 0066). Two other switches were considered:
  - `RA_SIGN_IN_BLUEPRINT` or `RA_AUTHENTICATION_FLOW` (ADR 0078) are Authentik's settings, read by the blueprint when it's applied, not the API's. The API never sees them.
  - A new explicit setting, `PASSKEYS`, defaulting off. It's one more line on production for something `PAGERARCHIVE_URL` already says. It would allow passkeys standalone, but the radio's own flow has none.
  
  The cost is ordering: a radio release with this must not reach a deployment before PagerArchive's setup flow does. Until then, **Add a passkey** would open a flow that doesn't exist. That's a release-note rule (docs/deploy.md), not a setting kept forever.
- **The server builds the links.** The API already has `AUTHENTIK_URL` and `APP_URL`. Building the links there keeps the flow's slug and the credentials path in one place (`account.PasskeyURLs`). It also gives the Android app, which reads the same answer with its token, links it can open from its Settings without knowing Authentik's paths (the app's own issue).
- **A page, not the menu.** The first try put the whole section in the account menu. It made the menu taller than a 720 px screen, so the dock covered its last rows (Sign out among them), and the owner wants menus short and calm. One row in the menu and a page of its own keeps the menu as it was, plus a row, and gives the section PagerArchive's look exactly. It's also a fixed place for the setup flow to come back to.
- **Coming back to the page.** PagerArchive's flow follows `return` only to the site of an exact redirect URI of a provider signing in with its flow. The radio's browser provider's redirect URI is `APP_URL/auth/callback`, exact, so `APP_URL/passkeys` qualifies with nothing to configure.
- **Not in the account answer when signed out.** The pages are for an account's own passkeys, and the setup flow needs an Authentik session.
- **No list of passkeys in the radio.** As in PagerArchive (its ADR 0059, decision 4), Authentik already lists, renames and deletes them. A list in the radio would need an Authentik permission the radio's service account doesn't have.
- **Glossary.** Passkey is Authentik's and the browser's word, not the radio's domain, so it isn't added to GLOSSARY.md.

## Consequences

- No migration, no new setting. A release with this is a minor version.
- Production has `PAGERARCHIVE_URL` set, so the Passkeys row appears with the upgrade. Upgrade the radio only after PagerArchive's release with passkeys is live in the shared Authentik.
- A standalone deployment shows nothing new.
- The Android app can show the same links from `passkeys` in the account answer; that's tracked in its repository.
