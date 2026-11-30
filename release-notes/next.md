### Upgrade steps

**Beside PagerArchive (`PAGERARCHIVE_URL` set): upgrade by hand, and only after step 1.** From this release, only PagerArchive's users and radio admins can sign in. The radio learns who PagerArchive's users are from a new claim, `pagerarchive_user`, which the radio's Authentik blueprint adds. **Until the new blueprint is applied in the Authentik the radio signs in with, every non-admin is refused**: in the browser, in the Android app and in the PowerShell module. Because these notes start with "Upgrade steps", automatic upgrades won't take this release. Don't run `auto-upgrade.sh retry` on it before step 1 is done.

1. Apply this release's `deploy/authentik/blueprints/radioarchive.yaml` in that Authentik. It adds the scope mapping `radioarchive-pagerarchive-user` to the radio's three providers.
   - In PagerArchive's Authentik, this is done on PagerArchive's side: through its `deploy/authentik/blueprints.d/`, or by hand.
   - If PagerArchive's users' group isn't `pagerarchive-users`, set `RA_PAGERARCHIVE_GROUP` in that Authentik's environment first.
   - Set `RA_BACKCHANNEL_LOGOUT_URL` there too (docs/deploy.md, "Beside PagerArchive: on its host").
2. Check that everyone who should keep using the radio is in `pagerarchive-users` or is a radio admin. PagerArchive adds its users to that group at each start. Radio admins are always let in, with or without the group.
3. Upgrade. To use the new combined overlay, `deploy/release/compose.combined.yaml`, follow docs/deploy.md, "Beside PagerArchive: on its host".

**Standalone (no `PAGERARCHIVE_URL`): nothing to do.** The radio ignores the claim and sign-up works as before. The radio's own Authentik containers are recreated so they load the changed blueprints.

### What's new beside PagerArchive

- **Sign-in is for PagerArchive's users.** Anyone else who signs in comes back to the Listen page with "RadioArchive here is for PagerArchive's users." and gets no radio account. Listening stays open to everyone.
  - Their silent check returns quietly.
  - The app's token gets `401 invalid_token`, and the module's gets `403 not_pagerarchive_user`.
- **No sign-up.** A radio account comes only from a PagerArchive invitation. `LISTENER_SIGNUP` is ignored, with a warning at start if it says `true`.
- **The first admin must be a PagerArchive user.** This is the radio's first admin, set by `INITIAL_ADMIN_EMAIL`.
- **Leaving the group:** someone taken out of the group keeps a session they already have until it ends. Deactivating them in PagerArchive ends it at once.
- **A combined overlay, `deploy/release/compose.combined.yaml`.** It switches the radio's own Authentik off and keeps the radio's own database and backups. It puts a single forwarder, `radioarchive-api`, on the shared `archive` network, and that forwarder passes Authentik's logout tokens, and nothing else, to the radio.
