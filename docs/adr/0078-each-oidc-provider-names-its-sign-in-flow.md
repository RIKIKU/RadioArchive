---
status: accepted (2026-12-09, by the implementer; protocol and design choices are delegated)
---

# 78. Each OIDC provider names its sign-in flow

Date: 2026-12-09

The shared Authentik of the combined deployment is planned to move from 2026.8 to 2026.11 (not yet approved or live; production runs 2026.8). Two of its changes reach the radio's OIDC clients ([#250](https://github.com/RIKIKU/RadioArchive/issues/250)):

1. **Sign-in flow.** Authentik 2026.11 keeps each server process's brand in memory. For a while after the brand changes (a new install, a test stack), a provider that names no `authentication_flow` can send a sign-in to Authentik's *default* authentication flow instead of the brand's. PagerArchive's providers now name their flow, and its guide says an app signing in through its Authentik names `pagerarchive-authentication` ([PagerArchive#149](https://github.com/RIKIKU/PagerArchive/pull/149)).
2. **Back-channel logout.** Authentik 2026.11 sends the logout token to every client that signed in during the Authentik session, including clients whose access token has expired. 2026.8 skipped those. So there are more logout tokens, never fewer.

This ADR amends R103 and [ADR 0066](0066-the-combined-deployments-sign-in-sign-out-and-shared-host.md)'s back-channel section.

## Summary

| Part | Choice |
|---|---|
| **Which providers** | All three in `deploy/authentik/blueprints/radioarchive.yaml`: the browser's, the PowerShell module's and the Android app's. Each sets `authentication_flow` to the flow with the deployment's slug |
| **Where the slug comes from** | `RA_AUTHENTICATION_FLOW`, read when the blueprint is applied, as its `RA_` siblings are. **Default `pagerarchive-authentication`**, PagerArchive's sign-in, for the combined deployment, where the radio's settings are set in PagerArchive's Authentik |
| **Standalone** | Both compose files (`compose.yaml`, `deploy/release/compose.yaml`) set `RA_AUTHENTICATION_FLOW` to `radioarchive-authentication`, `radioarchive-standalone.yaml`'s sign-in. `AUTHENTICATION_FLOW` in `.env` changes it; nobody needs to |
| **A slug that names no flow** | The `!Find` gives nothing, and the providers are left on the brand's flow, as before this change. An Authentik other than PagerArchive's (docs/deploy.md, "With an Authentik you already run") sets `RA_AUTHENTICATION_FLOW` to its own sign-in's slug |
| **The flow's blueprint first** | A `metaapplyblueprint` entry, not required, applies the blueprint that makes the flow before the providers: `RA_SIGN_IN_BLUEPRINT`, default `PagerArchive`; the standalone compose files set `RadioArchive standalone` |
| **Back-channel logout** | Unchanged: a token for a session or an account the radio no longer holds answers 200 and ends nothing, with one info line (`sessions_ended: 0`) and no warning. A test now says so |
| **`access_token_validity`** | The browser provider's stays `days=30` for now. It can be shortened once every Authentik the radio's blueprint is applied in runs 2026.11 or later; see below |

## Why

- **Named on the provider, not left to the brand.** The provider's own flow doesn't depend on which brand a server process has in memory, so a sign-in reaches the deployment's flow from the first minute of a new install. PagerArchive does the same for its own providers.
- **A setting, not a second blueprint.** `radioarchive.yaml` serves both deployments, and the flows differ. Naming `radioarchive-authentication` in it would break the rule that nothing in it names a flow of the standalone file, which is never loaded beside PagerArchive. Setting the flow from `radioarchive-standalone.yaml` would mean that file changing providers it doesn't own. A setting keeps the one file, as `RA_BACKCHANNEL_LOGOUT_URL` already does.
- **The combined default, not the standalone one.** The standalone compose files always pass the setting, so the blueprint's default matters only where they don't run: in PagerArchive's Authentik. With the default there, production's PagerArchive needs no new setting: copying the release's blueprint is enough.
- **A missing flow isn't an error.** `!Find` gives `null` for a slug that matches nothing, and a provider with no `authentication_flow` falls back to the brand's: the behaviour before this change. Failing the blueprint instead would leave the radio with no OIDC client at all in an Authentik whose sign-in has another name.
- **Order of applying: the flow's blueprint first.** Authentik applies the files under `/blueprints` in no fixed order, and only again when a file changes. A first combined test stack applied the radio's file before PagerArchive's had made `pagerarchive-authentication`. The apply succeeded with no flow, so nothing applied it again, and the providers kept no flow. So the radio's file now starts with Authentik's `authentik_blueprints.metaapplyblueprint` entry. It applies the blueprint named by `RA_SIGN_IN_BLUEPRINT` before the providers are made: `PagerArchive` by default, PagerArchive's blueprint's name, and `RadioArchive standalone` from the standalone compose files. The entry has `required: false`, so an Authentik without that blueprint (one you already run) applies the radio's file as before, and the providers fall back to the brand's flow. Tried on the pinned 2026.8:
  - The combined test stack names `pagerarchive-authentication` on all three providers.
  - Three fresh standalone stacks named `radioarchive-authentication` on all three providers, with no unique-constraint errors from the nested apply.
  - A fresh stack naming a blueprint that doesn't exist applied the radio's file successfully, with no flow on the providers.
  - The cost: each apply of the radio's file applies the sign-in blueprint again too. Blueprints are idempotent, so this repeats PagerArchive's own work and changes nothing.
  - The standalone and combined test stacks (`scripts/ci/e2e-signin.sh`, `scripts/ci/e2e-combined.sh`) check the flow on a fresh Authentik.

- **What the entry doesn't cover (added 2026-12-31, [#266](https://github.com/RIKIKU/RadioArchive/issues/266)).** It helps only if the other blueprint can be applied at that moment. If Authentik hasn't listed it yet, or it isn't valid yet, the entry does nothing and reports no error; the providers are made with no flow and keep none until the radio's file changes. On an Authentik's very first start, with both files there, this happened now and then in the combined test stack: PagerArchive's blueprint failed at its first try, the radio's was applied, and PagerArchive's went in a minute later. The stack now does what the guide says: PagerArchive runs first, then the radio's blueprint is copied in and Authentik recreated. A fresh standalone install starts with both files, so it could still happen there, though it hasn't been seen; its providers would then use the brand's flow, which is the same one. `required: true` isn't the answer: it covers only a blueprint that isn't listed, and an Authentik without the named one would never get the radio's providers.


## Back-channel logout under 2026.11

The endpoint (ADR 0066) already treats a logout token for something it doesn't hold as success. The store deletes the sessions matching the account and the Authentik session, and none matching is not an error. The answer is 200, and the line logged is the same info line as for a real ending, with `sessions_ended: 0`. `TestBackchannelLogoutNothingHeld` (`internal/account/backchannel_test.go`) checks a session it never held, an account with no sessions, and an account alone with none, each answering 200 with no warning or error logged and nothing else ended. At the radio's scale, one info line per logout token is not noise worth suppressing.

### `access_token_validity`

The browser provider's access token lasts 30 days only because Authentik 2026.8 sends a logout token just to clients still holding an unexpired access token from the session (ADR 0066). The radio never keeps or uses that access token: it signs in with the ID token and keeps its own session. Under 2026.11 the token's life no longer decides who is told, so it can be as short as the other clients' (5 or 10 minutes).

**Not yet.** Production's shared Authentik runs 2026.8, and so does the version this repository pins for standalone deployments (`ghcr.io/goauthentik/server:2026.8`). On 2026.8 a short access token would stop sign-outs reaching the radio once it expired. Shorten it in the release where both are true: the pinned Authentik is 2026.11 or later, and the combined deployment's Authentik (PagerArchive's) is too. That release's notes should say so, since the radio's blueprint is applied there by copying it.

## Considered

- **Only fixing the brand.** It's already right on production, but the problem is about what a server process remembers of the brand, so naming the brand's flow doesn't help.
- **No default, the setting required.** It would have made production's PagerArchive need a new line in its compose override before the next radio upgrade, for a value only one deployment uses.
- **Making the info line debug when nothing ended.** The line is useful when a sign-out didn't seem to reach the radio, and there are few of them.

## Consequences

- The radio's blueprint changes. On production, the next upgrade copies it into PagerArchive's Authentik as usual (docs/deploy.md, step 3); no setting is added there, since the default is PagerArchive's flow.
- A standalone deployment gets the setting from its compose file at its next upgrade.
- The 30-day access token stays until the Authentik versions above allow it to change.
