# Deploying RadioArchive

RadioArchive is two pieces on two kinds of host:

- **The server**: the API (with the listener and admin pages built into it), its PostgreSQL, Authentik for sign-in, and the nightly backup, in Docker Compose on a Linux PC (amd64), behind your own reverse proxy, which does TLS.
- **The recorder host**: trunk-recorder with RadioArchive's recorder plugin, beside the recorder client, which encodes calls to Opus and sends them to the server. amd64 or arm64; a Raspberry Pi 4 is enough. Each recorder is a host of its own.

This guide assumes you know Docker, Docker Compose and your reverse proxy. Commands run in the folder with the server's `compose.yaml` unless said otherwise.

- [Before you start](#before-you-start)
- [Install the server](#install-the-server)
- [The reverse proxy](#the-reverse-proxy)
- [The first admin and the setup](#the-first-admin-and-the-setup)
- [The recorder host](#the-recorder-host)
- [Your own changes](#your-own-changes)
- [Sizing the recordings volume](#sizing-the-recordings-volume)
- [Backups](#backups)
- [Upgrading](#upgrading)
- [Automatic upgrades](#automatic-upgrades)
- [Monitoring](#monitoring)
- [Beside PagerArchive](#beside-pagerarchive)
- [What's left to you](#whats-left-to-you)

## Before you start

You need:

- a Linux server with Docker and the Compose plugin, about 1 GB of memory for RadioArchive and Authentik, and disk for the recordings ([Sizing](#sizing-the-recordings-volume));
- two subdomains under one domain, pointing at your reverse proxy: one for the radio (`radio.example.org`) and one for its Authentik (`auth.example.org`);
- a mail server Authentik can send through, for listeners' sign-up codes;
- trunk-recorder's `config.json` for your system, on each recorder host.

## Install the server

1. Download a release's files into a folder of their own, and unpack the configuration archive there:

   ```sh
   mkdir radioarchive && cd radioarchive
   base=https://github.com/RIKIKU/RadioArchive/releases/latest/download
   curl -fLO $base/compose.yaml
   curl -fLO $base/env.example
   curl -fLO $base/radioarchive-config.tar.gz
   tar -xzf radioarchive-config.tar.gz
   ```

2. **Check the files** (optional, recommended). Each file and image of a release is attested by the release's run on GitHub. With the [GitHub CLI](https://cli.github.com/):

   ```sh
   gh attestation verify compose.yaml --repo RIKIKU/RadioArchive
   gh attestation verify radioarchive-config.tar.gz --repo RIKIKU/RadioArchive
   gh attestation verify oci://ghcr.io/rikiku/radioarchive:0.1 --repo RIKIKU/RadioArchive
   ```

3. Save `env.example` as `.env` and fill it in. Each secret is any long random string: `openssl rand -base64 36 | tr -d '/+='` makes one. Keep it readable by you only: `chmod 600 .env`. The settings are explained in the file. At least:
   - `APP_URL` and `AUTHENTIK_URL`, the two public addresses;
   - `INITIAL_ADMIN_EMAIL`, your own address: the first account to sign in with it becomes the first admin;
   - the secrets, Authentik's administrator (`akadmin`, for you as the operator, not a radio account), and `SMTP_*`;
   - `TZ`, your time zone;
   - `TRUSTED_PROXY`, once you know your proxy's address ([The reverse proxy](#the-reverse-proxy)).

4. Start it:

   ```sh
   docker compose up -d
   docker compose ps     # api, db, backup, authentik-server, authentik-worker
   curl -s http://127.0.0.1:8080/healthz    # ok
   ```

   The API applies its database migrations, then answers. Authentik takes a minute or two on its first start; listening never needs it.

Both published ports bind to `127.0.0.1` (`API_BIND`, `AUTHENTIK_BIND`): only your reverse proxy should reach them.

### With an Authentik you already run

RadioArchive can use an Authentik you already run in Docker on the same host, in place of its own. That's what it does beside PagerArchive, so follow [Beside PagerArchive: on its host](#beside-pagerarchive-on-its-host) with your Authentik in PagerArchive's place: the radio's overlay turns its own Authentik off, and one uniquely named service of the radio's joins a network your Authentik joins too. Leave `PAGERARCHIVE_URL` unset unless PagerArchive is there, and leave out `RA_PAGERARCHIVE_GROUP`. Set `RA_AUTHENTICATION_FLOW` there to the slug of your Authentik's sign-in flow: the radio's three providers name it ([ADR 0078](adr/0078-each-oidc-provider-names-its-sign-in-flow.md)). Set `RA_SIGN_IN_BLUEPRINT` to the name of the blueprint that makes that flow, if a blueprint does, so it's applied first; otherwise set it to an empty value. With `PAGERARCHIVE_URL` unset the radio deletes an account's Authentik user when an admin deletes the account, so set `RA_DELETE_USERS: "true"` there too if those users are the radio's to delete; without it the blueprint doesn't let the accounts service account delete anyone, and Authentik refuses a deletion, so nothing is deleted anywhere ([ADR 0033](adr/0033-disabling-enabling-and-deleting-accounts.md), amended 2026-12-14). Unset, they name PagerArchive's, `pagerarchive-authentication`, and with no flow of that name they use your brand's.

The first admin's Authentik user needs the `email_proven` attribute set to their address before they sign in ([ADR 0025](adr/0025-admin-accounts-roles-and-admin-sign-in.md)); otherwise `INITIAL_ADMIN_EMAIL` never matches a proven address. PagerArchive's invitations set it.

### Sign-out from Authentik

When an Authentik session ends, the radio's sessions from it end too, within a second or so: signing out of another app that uses the same Authentik, an admin revoking the session in Authentik, or the user being switched off there ([ADR 0066](adr/0066-the-combined-deployments-sign-in-sign-out-and-shared-host.md)). This is OIDC back-channel logout: Authentik posts a signed logout token to the API's `POST /auth/backchannel-logout`, which checks it and ends the sessions it names. The blueprint sets the radio's provider up for it, with `RA_BACKCHANNEL_LOGOUT_URL` as the address (standalone, `http://api:8080/auth/backchannel-logout`, the `api` service on the project's own network; `BACKCHANNEL_LOGOUT_URL` in `.env` changes it; [beside PagerArchive](#beside-pagerarchive-on-its-host), `http://radioarchive-api:8080/auth/backchannel-logout`, set in PagerArchive's Authentik). Authentik must reach that address directly. If it goes through your proxy, the sign-in gate must let `/auth/backchannel-logout` through ([Behind a sign-in gate](#behind-a-sign-in-gate)).

Authentik tells only clients still holding an unexpired access token from the session, so the radio's provider issues access tokens for 30 days, a radio session's length. The radio never keeps or uses them. Sessions signed in before the upgrade that added this aren't told; they end when they're signed out or expire.

## The reverse proxy

Your proxy terminates TLS and forwards each subdomain to its port. The release's archive has a working nginx example, `deploy/nginx/radioarchive.conf`. It:

- **turns buffering off and sets long read timeouts** for the listener's live WebSocket (`/api/v1/live`, open for hours) and for zips, which are built while they stream;
- does the same for **the speaker stream** (`/api/v1/stream.mp3`), a sound that never ends, sends it without chunks for older players, and **leaves it out of the access log**, since its address holds the listening set;
- **overwrites `X-Forwarded-For`** with the address that connected to nginx: `proxy_set_header X-Forwarded-For $remote_addr;`;
- **denies `/metrics`**, which only the monitoring stack reads, from inside;
- has an optional `limit_req`, commented out, in front of the API's own limits.

### TRUSTED_PROXY

RadioArchive limits heavy use per client (an IPv4 address, or an IPv6 /64). Behind a proxy every request comes from the proxy, so the API reads the client's address from `X-Forwarded-For`, but **only** for requests from the one address in `TRUSTED_PROXY`, and only the **last** address in it, the one your proxy wrote. Set `TRUSTED_PROXY` to your proxy's address as the API sees it, one exact address, never a range:

- nginx on the same host, the API's port on `127.0.0.1`: the Docker network's gateway, which `docker compose exec api` can't print (the image has no shell), so look it up: `docker network inspect radioarchive_default -f '{{(index .IPAM.Config 0).Gateway}}'`;
- a proxy container on a Docker network shared with the API: that container's address on it;
- a proxy on another host: its address.

Then `docker compose up -d`. Unset, every listener counts as one client and they share one set of limits.

Because the proxy overwrites the header, a listener can't send an address of their own and be counted as someone else.

### Behind another proxy (a chain)

If traffic passes through another proxy first (an edge host, a tunnel) before reaching the nginx in front of RadioArchive, the inner nginx (or SWAG) must restore the visitor's address before overwriting `X-Forwarded-For`. In its `http` or `server` block, trust only the forwarder in front of it, by its exact address:

```nginx
set_real_ip_from 192.0.2.10;      # the forwarder in front of this proxy
real_ip_header X-Forwarded-For;
real_ip_recursive on;
```

`$remote_addr` is then the visitor's address, and the example's `proxy_set_header X-Forwarded-For $remote_addr;` sends that to RadioArchive. `TRUSTED_PROXY` stays the inner proxy's address. If the inner proxy appended rather than overwrote, every visitor would count as the forwarder, one client, and hit the request limit almost at once.

**SWAG**: copy the example's two server blocks into `nginx/proxy-confs/radioarchive.subdomain.conf` (its `include` lines for SSL replace the commented `ssl_certificate` lines), and put the three `real_ip` lines in `nginx/site-confs/default.conf`'s `server` block, or in `nginx/nginx.conf`'s `http` block, when SWAG sits behind another proxy.
### Behind a sign-in gate

To keep the radio private for a while, for example behind Authentik's forward auth in your proxy, gate everything except:

- `/api/v1/recorder/`, which recorder clients reach with their client key and no browser;
- `/healthz`, if anything checks it from outside;
- `/.well-known/assetlinks.json`, if `ANDROID_APP_LINKS` is set ([Android App Links](#android-app-links)). Android fetches it with no sign-in and refuses a redirect, so a gate's redirect to its sign-in page breaks the app's links.
- `/api/v1/fireground/available`, only if PagerArchive reaches the radio through the gated proxy. It's better to give PagerArchive the radio's internal address instead ([PagerArchive's Listen links](#pagerarchives-listen-links)).

Everything else, the live socket and zips included, can sit behind the gate. So can the home-screen app's `/manifest.webmanifest`, `/apple-touch-icon.png` and `/icons/` (R127): the page asks for the manifest with its cookies, and Safari fetches the icon in the same signed-in session when a listener adds the radio to their Home Screen. A gate that signs people in to the same Authentik as the radio means one sign-in: the radio's own **Sign in** then completes without a second password. A recorder host on your network can skip the proxy and reach the API directly, through a port that serves only `/api/v1/recorder/`.

### Checking it

From outside: `https://radio.example.org/` opens the radio; `https://radio.example.org/metrics` answers 404; **Start listening** plays live calls once a recorder is attached.

## The first admin and the setup

1. Open the radio, choose **Sign in** in the account menu and sign up with `INITIAL_ADMIN_EMAIL`: Authentik emails a code. While no admin exists, that account becomes one. Admins promote others on **Admin → Accounts**.
2. Create your system on **Admin → Systems** (or import a whole setup with the PowerShell module, `Import-RadioArchiveSetup`). The module is on the PowerShell Gallery, published with each release: `Install-PSResource -Name RadioArchive` in PowerShell 7.6 or later, and `Update-PSResource -Name RadioArchive` after an upgrade. Its version is the release's.
3. Add each recorder, from the server's shell only. It prints the recorder's client key once:

   ```sh
   docker compose exec api radioarchive recorder add "North hill"
   ```

   Keep the key for the recorder host's `.env`. `recorder rotate-key` and `recorder retire` replace or revoke it.
4. Once the recorder has connected, attach its trunk-recorder `shortName` to your system on **Admin → Systems**. Until then its calls are rejected and counted.
5. Optionally, give calls their pictures on **Admin → Artwork** (ADR 0061): your agencies' logos (only ones you may use: a logo is its owner's trademark), and a GeoJSON file of regions, such as your fire service's districts from your state's open data, whose maps the server draws. Save the file in longitude and latitude (WGS 84, EPSG:4326), and enter the data's licence credit, such as CC BY's attribution: it's shown wherever a map is. The pictures and regions are in the database, so the nightly backup and the setup export have them.

## The recorder host

### With Docker

On the recorder host, in a folder of its own:

```sh
base=https://github.com/RIKIKU/RadioArchive/releases/latest/download
curl -fLO $base/recorder-compose.yaml
curl -fL -o .env $base/recorder-env.example
chmod 600 .env
mv recorder-compose.yaml compose.yaml
```

Fill in `.env`: `SERVER_URL` (the radio's public address) and `CLIENT_KEY` (from `recorder add`). Put your trunk-recorder `config.json` beside it, with `"captureDir": "/app/media"`, `"audioStreaming": true`, and the plugin in its `plugins`:

```json
"plugins": [
  { "name": "radioarchive", "library": "libradioarchive.so", "port": 9850 }
]
```

Then `docker compose up -d`. The image is trunk-recorder's official image of the release it was built against, with the plugin added. The client shares trunk-recorder's network (the plugin sends only to 127.0.0.1) and its media folder, uploads each finished call, and deletes trunk-recorder's file once the server has it. While the server can't be reached it keeps recordings on disk, for up to `QUEUE_MAX_AGE` (24 hours).

The client reads and deletes only regular files inside `RECORDINGS_DIR`, the folder the recorder writes its recordings in, as the client sees it (default `/app/media`, the `captureDir` above; several folders are separated by `:`). If your `captureDir` is somewhere else, set `RECORDINGS_DIR` in `.env` to match, or every recording is refused: the client logs `a recordings folder (RECORDINGS_DIR) isn't a directory` at start, and counts each refused `call_end` as malformed (`reason="filename"`). This came from a security review on 2026-12-14: the plugin's datagrams aren't authenticated, so without it any process on the recorder host could have the client upload or delete any file it can reach ([ADR 0002](adr/0002-recorder-protocol.md#the-recordings-folders)).

### For a recorder you share with another uploader

If trunk-recorder already feeds another site through another uploader plugin, you can add RadioArchive without changing what that recorder does. Leave `audioArchive` as it is (usually `false`) and give the plugin a `handoffDir` ([ADR 0045](adr/0045-the-handoff-directory.md)):

```json
{ "name": "radioarchive", "library": "libradioarchive.so", "port": 9850, "handoffDir": "/app/media/radioarchive-handoff" }
```

At each call's end the plugin hard-links the finished WAV into `handoffDir` under a name of its own and tells the client that name. trunk-recorder deletes or keeps its own file as it always did, and the other uploader sees nothing new. The client deletes only its link, once the server has the recording.

- `handoffDir` is an absolute path, as trunk-recorder sees it, **on the same mount as the recordings**: a hard link can't cross mounts, even two bind mounts of one disk. Put it inside the folder or volume that holds trunk-recorder's recordings (its `captureDir`, `/app/media` above, or trunk-recorder's working folder when `captureDir` isn't set). Create it before starting trunk-recorder, writable by trunk-recorder's user.
- The client must see the links at the same path, and be able to delete them. It doesn't need the rest of trunk-recorder's folder: mount just the hand-off folder, read-write, at the same path in the client, and set `RECORDINGS_DIR` to it (`RECORDINGS_DIR=/app/media/radioarchive-handoff` above). It must be the folder `handoffDir` names, or one above it.
- If a link fails, trunk-recorder's log says why (at most once a minute) and the plugin names trunk-recorder's own file, as without `handoffDir`. With `audioArchive` off that recording is lost to RadioArchive; nothing else changes.
- A link is deleted only by the client. If the client is stopped for long, or misses a call's end, links stay. A daily `find <the hand-off folder> -type f -mmin +1500 -delete` (25 hours, just over `QUEUE_MAX_AGE`) clears them.

### Without Docker

Each release also has the plugin (`libradioarchive-amd64.so`, `libradioarchive-arm64.so`) and the client (`radioarchive-client-amd64`, `radioarchive-client-arm64`), with `SHA256SUMS`:

```sh
sha256sum -c --ignore-missing SHA256SUMS
gh attestation verify libradioarchive-arm64.so --repo RIKIKU/RadioArchive
```

- The plugin goes in trunk-recorder's plugin folder (`/usr/local/lib/trunk-recorder/libradioarchive.so`); it must be built for the trunk-recorder release the release notes name. For a recorder you share with another uploader, see [above](#for-a-recorder-you-share-with-another-uploader).
- The client needs `libopus0`. Run it under systemd as the user that owns trunk-recorder's media folder, with `SERVER_URL`, `CLIENT_KEY` (or `CLIENT_KEY_FILE`), `QUEUE_DIR` and `RECORDINGS_DIR` (trunk-recorder's `captureDir`, or the plugin's `handoffDir`) set (`radioarchive-client` with no settings lists them). The client reads and deletes only files inside `RECORDINGS_DIR`.

### Upgrading a recorder

Recorder clients and the plugin are upgraded by hand. The server never refuses a client for its version, only for a protocol it doesn't speak, so upgrading the server first never stops recording. A client older than the server's minor version is flagged out of date on **Admin → Recorders**, and the **Recorder client out of date** alert fires until it's upgraded. (Until 2026-12-11 a client more than one minor version behind was refused; that stopped recording in production for about 11 hours.) With Docker, get the new release's `recorder-compose.yaml`, then `docker compose pull && docker compose up -d`.

**Upgrading past 2026-12-14 (security review): set `RECORDINGS_DIR` first** if the recorder's recordings aren't under `/app/media` as the client sees them: a `captureDir` elsewhere, a bare-metal install, or a client that mounts only the hand-off folder somewhere else. A client from before then read and deleted whatever file a `call_end` named; from this release it refuses anything outside `RECORDINGS_DIR`, so with the wrong folder no recording uploads (the live audio still does). Check the client's start-up log line `listening for the recorder plugin`, which lists `recordings_dirs`, and that the first call after the upgrade uploads. The plugin needs no change: the wire format is the same, so a new client works with an older plugin and an old client with a newer one.

## Your own changes

Put every change of your own in `compose.override.yaml`, next to `compose.yaml`: an upgrade replaces `compose.yaml` and `deploy/`, never the override or `.env`. For example, the recordings on a disk of their own:

```yaml
services:
  api:
    volumes:
      - /mnt/recordings:/var/lib/radioarchive/recordings
```

(the folder must be writable by uid 65532).

## Sizing the recordings volume

Recordings are Opus at about 12 kbit/s. A month's need is about

> **disk ≈ call-hours × 5.7 MB + calls × 2.1 KB**

and the volume should be that month's need × (retention days + 1) / 30 × 1.5. For example, 300 call-hours and 60,000 calls a month is about 1.8 GB a month; with 30 days' retention, give it 1.8 × 31 / 30 × 1.5 ≈ 2.8 GB.

Below `RECORDINGS_MIN_FREE` (5 %) free, the oldest recordings are deleted early, logged, counted and alerted as "retention shortened", but never one from the last day (`RECORDINGS_EARLY_DELETE_FLOOR`). Admins are warned at 15 % free.

## Backups

The `backup` service backs up both databases (only RadioArchive's [beside PagerArchive](#beside-pagerarchive-on-its-host), whose backup covers its own Authentik) every night at `BACKUP_AT` (04:00), into `BACKUP_DIR` (`./backups`), keeping `BACKUP_KEEP_DAYS` (14) nights. Each night's dumps are restored into a throwaway database and checked, table by table. The admin pages show an alert when the last backup failed or the last good one is over 36 hours old.

### What's in a backup

- RadioArchive's database: systems, talkgroups, units, groups, tags, attachments, recorders' key hashes (not the keys), settings, the audit log, accounts and signed-in listeners' saved settings. **Not** call data: calls, transmissions and rejected calls are left out.
- Authentik's database: listeners' and admins' sign-in.
- `NIGHT.setup.json`: the setup export, the file the PowerShell module imports.
- **Not the recordings.** They're kept for the retention period only, and aren't backed up.

**Keep these safe yourself**: they aren't in any backup.

- `.env` (the secrets: without `AUTHENTIK_SECRET_KEY` and the passwords, a restore can't sign anyone in);
- `compose.override.yaml`, if you made one;
- your trunk-recorder `config.json` and each recorder's `.env` (its client key).

Copy the backup folder off the host with your own tool; the files are readable by `BACKUP_UID`:`BACKUP_GID` only.

Back up at once: `docker compose exec backup radioarchive-backup now`. See the last runs: `docker compose exec backup radioarchive-backup status`.

### Restoring

Into an empty install (a new host, or after `docker compose down -v`, which deletes the databases **and the recordings volume**), with your `.env` and the backup folder in place:

```sh
docker compose up -d db
docker compose run --rm backup restore 2026-11-03
docker compose up -d
```

It refuses an install that isn't empty, and a night whose check failed unless you add `--unchecked`. Calls and recordings start again empty; recorders reconnect with their existing keys.

## Upgrading

Releases come out weekly when anything but the documentation changed, and straight away for a security fix. **A patch release** (0.1.0 to 0.1.1) needs only:

```sh
docker compose pull && docker compose up -d
```

Your `compose.yaml` names the minor version you have (`radioarchive:0.1`), so pulling keeps you on its patches. **A new minor or major version** comes with new files: download that release's `compose.yaml` and archive first, then pull and up.

```sh
base=https://github.com/RIKIKU/RadioArchive/releases/latest/download
curl -fLO $base/compose.yaml
curl -fL $base/radioarchive-config.tar.gz | tar -xz
docker compose pull && docker compose up -d
```

`.env` and `compose.override.yaml` stay as they are, and database migrations run when the API starts. Listeners' live connections drop while the API restarts and reconnect by themselves, catching up on what they missed. `docker compose exec api radioarchive version` says what's running. Before version 1.0.0 a release can break the upgrade; if so its release notes start with "Upgrade steps".

## Automatic upgrades

The server can upgrade itself every hour, with a backup first and a rollback if the upgrade fails. It's off until you switch it on:

```sh
deploy/auto-upgrade/auto-upgrade.sh enable     # hourly from your crontab
docker compose up -d                           # so the API reads its status
```

(`enable --systemd` uses a systemd user timer instead.) Each run takes the newest release in the same major version and:

1. **verifies** its files and image with `gh attestation verify` (a pinned GitHub CLI it fetches and checks);
2. **backs up**: the backup service's backup, kept aside in `backups/pre-upgrade/`, and copies of `compose.yaml`, `.env`, `compose.override.yaml` and `deploy/`;
3. **upgrades**: the new files, `pull`, `up -d`;
4. **checks**: the API answers as the new version, every service runs, your own `AUTO_UPGRADE_CHECK_URLS` answer, and, if at least 20 calls arrived in the 2 hours before, a call arrives within 30 minutes;
5. **rolls back** if any of that fails: the previous files and image, and the database from the backup if the new version changed it. That release is then marked failed and isn't tried again.

It never runs while a backup runs, or while another app on the host upgrades: it holds `/run/lock/archive-upgrade.lock`, which PagerArchive's upgrade takes too. A failed upgrade shows on the admin pages and as the "RadioArchive upgrade failed" alert. `deploy/auto-upgrade/auto-upgrade.sh status` says what it last did; `retry X.Y.Z` tries a failed release again; `clear` clears a run that stopped part way, once you've checked the install; `disable` switches it off. It never upgrades recorder hosts.

## Monitoring

RadioArchive exports metrics and ships alert rules and dashboards for the **shared monitoring stack** (Grafana Alloy, Prometheus, Loki, Grafana, and more), a site service that RadioArchive and PagerArchive both use ([ADR 0042](adr/0042-alerts-and-dashboards-in-the-shared-monitoring-stack.md)). Its files come from [PagerArchive's release](https://github.com/RIKIKU/PagerArchive/releases/latest) (v1.23.0 or later); run it beside PagerArchive, or on its own, as PagerArchive's `docs/monitoring.md` says.

1. Set `METRICS_TOKEN` in RadioArchive's `.env` (at least 16 characters).
2. Join RadioArchive's API to the stack's `monitoring` network, in `compose.override.yaml`:

   ```yaml
   services:
     api:
       networks:
         default:
         monitoring:
           aliases: [radioarchive]
   networks:
     monitoring:
       external: true
   ```

   then `docker compose up -d`. Keep `default`, or the API loses its database.
3. Copy RadioArchive's files into the stack's include folders (in the stack's folder):

   ```sh
   ra=/path/to/radioarchive/deploy/monitoring
   cp $ra/alloy.d/radioarchive.alloy include/alloy.d/
   printf '%s' "$METRICS_TOKEN" > include/alloy.d/radioarchive-metrics-token
   chmod 600 include/alloy.d/radioarchive-metrics-token
   cp $ra/alerts.d/radioarchive.yaml include/alerts.d/
   cp -R $ra/dashboards.d/RadioArchive include/dashboards.d/
   docker compose restart alloy grafana
   ```
4. Optionally, keep each call's reception (R128, [ADR 0073](adr/0073-each-calls-reception-in-loki.md)): set these in RadioArchive's `.env`, then `docker compose up -d`:

   ```sh
   OTLP_LOGS_ENDPOINT=http://alloy:4319/v1/logs
   GRAFANA_URL=https://grafana.example.org
   ```

   For each call a recorder concluded with its quality, the API then sends one log record to the stack's Alloy: the call's ID, the recorder and system, its decode errors and spikes, its seconds of audio and the recorder's tuning error. `radioarchive.alloy`'s own receiver (port 4319, on the `monitoring` network only; nothing publishes it) keeps exactly those and passes them to the stack's Loki, for as long as Loki keeps logs (7 days in PagerArchive's stack as released). An older call's link opens Explore and finds nothing. An admin's call page then has **Reception in Grafana**, which opens Grafana's Explore on that call's record: many decode errors say a recording's odd sound was reception; none, that it was in the transmission itself. `GRAFANA_URL` is the address admins open Grafana at; if its Loki data source's UID isn't `loki`, set `GRAFANA_LOKI_DATASOURCE`. Listeners never see the link, and the API tells only admins where Grafana is. The records need the recorder's plugin and client to be releases that send each call's quality (ADR 0069). The API never waits for Alloy: records queue (1,024 at most) and go in batches every 2 seconds; a full queue drops them, and a send that fails loses its batch, both counted in `radioarchive_reception_records_total`.

Grafana then has a **RadioArchive** folder with four dashboards and the alert rules, which go to the stack's default notification policy. **Recorder hosts** (`recorder-hosts.json`) is for sizing a recorder host: each host's cores busy, load and memory against the calls its recorder is decoding at once, and a table of cores busy by calls active over the last 7 days (R125, [ADR 0067](adr/0067-recorder-host-cpu-and-calls-active.md)). **Recorders** (`recorders.json`) also shows how well each recorder hears, per system: decode errors per second of audio, the share of calls decoded without an error, its tuning error, and the calls it missed (no recorder free, too few for a talkgroup's priority, or no source covering the frequency) and heard encrypted (R126, [ADR 0069](adr/0069-recorder-call-quality.md)); these need the recorder's plugin and client to be releases that send them. Each recorder client reports its host over its own connection, so remote sites need nothing more; a host shows once its client is a release that sends it. The dashboard picks its data source from a variable, so it works with a Prometheus of any UID. The rules: recorder disconnected or deaf for 2 minutes, quiet (where set), calls from an unattached recorder system, recordings missing, live delay over 2 s (p95, with at least 5 calls over 2 s in 10 minutes), the recordings disk and retention shortened or the volume full, a client's queue over an hour old, the API unreachable, backups failing, an upgrade failed, and the radio full for 10 minutes. Thresholds are each rule's `params:`. Copy the files again after an upgrade that changes them.

Nothing exported, metric or reception record, names a talkgroup or a unit, or holds a listener's address.

## Beside PagerArchive

RadioArchive can run beside PagerArchive, each on its own subdomain of one parent domain, such as `radio.example.org` and `pager.example.org` (`SPEC.md` section 6.15, [ADR 0056](adr/0056-the-app-switcher-and-the-shared-look.md)). Two settings in `.env`, each unset standalone, then `docker compose up -d` to recreate `api`:

- **`PAGERARCHIVE_URL`**: PagerArchive's public address, such as `https://pager.example.org`. The top bar then shows the app switcher, **Pager**, before the account menu, on desktops and phones, opening PagerArchive in the same tab; PagerArchive's own `RADIOARCHIVE_URL` gives it the switcher back. Everyone who can reach the radio sees it, so a sign-in gate in front of the radio ([Behind a sign-in gate](#behind-a-sign-in-gate)) decides who. `PAGERARCHIVE_NAME` renames it (`Pager` unless set). A value that isn't an absolute `http` or `https` URL stops the API at start, naming it.
- **`LOOK_COOKIE_DOMAIN`**: the parent domain, such as `example.org`, set to the same value as PagerArchive's. The look (Harbour or Console) and the colour theme (light, dark or Auto) chosen in either app then show in both: both read one `look` and one `theme` cookie on that domain for every page's first paint. Sharing the theme needs a PagerArchive that shares it too. A look or theme chosen in the radio before this is carried into the shared cookies on the browser's next radio page. Signed in, a change is still saved to the radio account too, and one chosen in PagerArchive since wins over the radio account's. `APP_URL`'s host must be in the domain, or the API stops at start saying so.

For example, for `radio.example.org` (its `APP_URL`) beside `pager.example.org`:

```sh
PAGERARCHIVE_URL=https://pager.example.org
LOOK_COOKIE_DOMAIN=example.org
```

### PagerArchive's Listen links

PagerArchive's **Listen** button links only to fireground channels the radio can play. Its server reads them from the radio's `GET /api/v1/fireground/available` (`SPEC.md` R124):

```json
{"channels":[41,508],"as_of":"2026-12-01T09:30:00Z"}
```

`channels` is the fireground channel numbers of public talkgroups the radio has heard within the last 30 days of receiving time (a recorder outage stops the clock), ascending; `as_of` is when that was worked out, in UTC. A channel never heard is never there, even with Always show set, and nor is a hidden, ignored, delayed or unknown one. A fireground link to a channel not listed says "This channel isn't available". The path needs no sign-in or token and is publicly cacheable for a minute (`Cache-Control: public, max-age=60`).

PagerArchive asks from its server, never the browser, at the address its `RADIOARCHIVE_INTERNAL_URL` names: the radio's API on a Docker network both apps' containers join, such as `http://radioarchive:8080` on the network your reverse proxy shares with them, if the API is on it under that name. That request never passes a sign-in gate in front of the radio, so nothing here changes for it. If PagerArchive must use the radio's public address instead, let `/api/v1/fireground/available` through the gate ([Behind a sign-in gate](#behind-a-sign-in-gate)). Its requests count against the public API's limits as one client; PagerArchive caches the list for a few minutes, far below them.

### Only PagerArchive's users

With `PAGERARCHIVE_URL` set, the radio is for PagerArchive's users ([ADR 0066](adr/0066-the-combined-deployments-sign-in-sign-out-and-shared-host.md)). Listening stays open to everyone; signing in doesn't:

- **Who can sign in:** a user in the Authentik group `pagerarchive-users`, which PagerArchive's invitations put every user in, or a radio admin, with or without the group. The radio's blueprint maps the membership into a claim, `pagerarchive_user`, on all three of the radio's providers (the browser's, the PowerShell module's and the Android app's). `PAGERARCHIVE_GROUP` in `.env` names another group; in PagerArchive's Authentik, set `RA_PAGERARCHIVE_GROUP` there instead.
- **Anyone else** is refused, and gets no radio account: the browser comes back to the Listen page saying "RadioArchive here is for PagerArchive's users."; the silent check returns quietly, signed out; the app's token gets `401 invalid_token`; the module's gets `403 not_pagerarchive_user`.
- **Apply the blueprint first.** The claim comes from the blueprint's `radioarchive-pagerarchive-user` mapping. Until it's applied in the Authentik the radio uses, no token carries the claim, so everyone but radio admins is refused, and the API logs once that the mapping is missing. The radio's own Authentik applies it when the release recreates it; in PagerArchive's Authentik, apply the release's `radioarchive.yaml` there.
- **The first admin** must be one of PagerArchive's users too: `INITIAL_ADMIN_EMAIL` is only read for a sign-in that's admitted. Once an account is a radio admin, leaving the group doesn't lock it out.
- **No sign-up.** A radio account comes only from a PagerArchive invitation. `LISTENER_SIGNUP` is ignored, and the API warns at start if it says `true`; the radio's own Authentik, if you run it, offers no "Sign up" while `PAGERARCHIVE_URL` is set. The radio has no invitations of its own.
- Someone taken out of the group keeps a radio session they already have until it ends; deactivating them in PagerArchive ends it at once ([Sign-out from Authentik](#sign-out-from-authentik)). So do sessions signed in before the upgrade that added this.

### Passkeys

With `PAGERARCHIVE_URL` set, a signed-in person's account menu has a **Passkeys** row, opening the radio's Passkeys page, worded as PagerArchive's Profile ([ADR 0079](adr/0079-passkeys-from-the-account-menu-beside-pagerarchive.md)). **Add a passkey** opens the radio's `APP_URL/passkeys/add`, which goes through the radio's own sign-in first and then on to PagerArchive's setup flow on Authentik, `AUTHENTIK_URL/if/flow/pagerarchive-passkey-setup/`, which comes back to that page. The setup flow needs an Authentik session, which ends with the browser unless "remember me" was ticked while the radio's lasts, so the sign-in comes first: Authentik passes straight through it with a live session and asks the person to sign in without one. **See or remove your passkeys** opens Authentik's `AUTHENTIK_URL/if/user/settings/credentials`. Nothing to set: the setup flow comes back only to a site with an exact redirect URI on a provider that signs in with `pagerarchive-authentication`, and the radio's browser provider is one. Signing in with a passkey is the shared flow's, so the radio gets it with no change of its own. A passkey belongs to Authentik's host name, so one serves both apps.

PagerArchive's release with passkeys (its setup flow) must be in its Authentik before a radio release with this one: until then, **Add a passkey** opens a flow that isn't there. Standalone, with `PAGERARCHIVE_URL` unset, there's no Passkeys row: the radio's own sign-in flow has no passkeys.

### Beside PagerArchive: on its host

On PagerArchive's host the radio uses **PagerArchive's Authentik**, and keeps **its own database and backups** (`SPEC.md` R105, R106; [ADR 0066](adr/0066-the-combined-deployments-sign-in-sign-out-and-shared-host.md)). The two are separate Compose projects in separate folders. They meet on one external Docker network, `archive`, so that Authentik can post the radio's logout tokens to it. The release's overlay, `deploy/release/compose.combined.yaml` (in the configuration archive, so upgrades update it), does the radio's part:

- it turns the release's own `authentik-server` and `authentik-worker` off. The API reaches PagerArchive's Authentik at `AUTHENTIK_URL`, its public address, as browsers do;
- the backup leaves out the radio's empty `authentik` database, because PagerArchive's backup covers its own Authentik;
- it adds one small service, **`radioarchive-api`**, on `archive` and the radio's own network. It forwards `POST /auth/backchannel-logout` to the API and answers 404 to everything else.

**Nothing else of the radio's is on `archive`.** Compose makes a service's name a DNS alias on every network the service joins, and PagerArchive's Authentik reaches its own database and services by the names `api`, `db`, `backup`, `authentik-server` and `authentik-worker`. On `archive`, the radio's `api` or `db` would answer for PagerArchive's. So the radio's `api`, `db` and `backup` stay off it, and only the uniquely named `radioarchive-api` joins.

The steps, in this order. **PagerArchive's files are its operator's.** Steps 2 and 3 are changes to PagerArchive's `compose.override.yaml` and `deploy/authentik/blueprints.d/`, made by whoever runs PagerArchive. PagerArchive's `compose.yaml` stays untouched.

1. **The network**, once per host:

   ```sh
   docker network create archive
   ```

2. **PagerArchive's Authentik joins `archive` and gets the radio's settings.** In PagerArchive's `compose.override.yaml` (merge it with what's there):

   ```yaml
   x-radioarchive: &radioarchive
     networks: [default, archive]
     environment:
       RA_APP_URL: https://radio.example.org
       RA_OIDC_CLIENT_SECRET: ${RA_OIDC_CLIENT_SECRET:?set RA_OIDC_CLIENT_SECRET in .env}
       RA_BACKCHANNEL_LOGOUT_URL: http://radioarchive-api:8080/auth/backchannel-logout
       RA_PAGERARCHIVE_GROUP: pagerarchive-users
   services:
     authentik-server: *radioarchive
     authentik-worker: *radioarchive
   networks:
     archive:
       external: true
   ```

   `RA_OIDC_CLIENT_SECRET` is the radio's `OIDC_CLIENT_SECRET`, in PagerArchive's `.env`. Keep `default`, or Authentik loses its database. Add `RA_AUTHENTIK_API_TOKEN` (the radio's `AUTHENTIK_API_TOKEN`) only if you want the blueprint's accounts service account. Without it, a radio admin disabling an account changes the radio only, and the admin pages say so. Its token can view users and switch them off and on, never delete them: don't set `RA_DELETE_USERS` here, and beside PagerArchive the radio deletes only its own account, profile and sessions, leaving the person's PagerArchive sign-in as it is ([ADR 0033](adr/0033-disabling-enabling-and-deleting-accounts.md), amended 2026-12-14 after a security review). PagerArchive's own `api` should be reached by its `pagerarchive-api` alias, not `api`, with its `logout_uri` moved to that alias ([PagerArchive#134](https://github.com/RIKIKU/PagerArchive/pull/134)). Nothing of the radio's is named `api` on `archive`, so that change is a safeguard, not a precondition. The radio's three providers name PagerArchive's sign-in flow, `pagerarchive-authentication`, unless `RA_AUTHENTICATION_FLOW` names another ([ADR 0078](adr/0078-each-oidc-provider-names-its-sign-in-flow.md)), and the radio's blueprint applies PagerArchive's first (`RA_SIGN_IN_BLUEPRINT`, `PagerArchive` unless set), so a new install finds the flow: leave both out.

3. **The radio's blueprint, in PagerArchive's Authentik.** Copy the release's `deploy/authentik/blueprints/radioarchive.yaml`, and only that one, into PagerArchive's `deploy/authentik/blueprints.d/` (PagerArchive v1.23.0 or later). Never copy `radioarchive-standalone.yaml`: it's the standalone sign-up and brand. Then, in PagerArchive's folder:

   ```sh
   chmod -R a+rX deploy/authentik/blueprints.d
   docker compose up -d authentik-server authentik-worker   # recreated with step 2's settings
   ```

   Its `radioarchive-pagerarchive-user` mapping puts the `pagerarchive_user` claim in tokens. **Apply it before the radio runs a release that checks the claim** ([Only PagerArchive's users](#only-pagerarchives-users)): until then, everyone but radio admins is refused. Re-apply it when a radio release changes it: copy it again and recreate both.

4. **The radio's `.env`**, from `env.example` as for a standalone install, with the overlay named and these settings:

   ```sh
   COMPOSE_FILE=compose.yaml:deploy/release/compose.combined.yaml:compose.override.yaml
   APP_URL=https://radio.example.org
   AUTHENTIK_URL=https://auth.example.org        # PagerArchive's Authentik
   OIDC_CLIENT_SECRET=...                        # as RA_OIDC_CLIENT_SECRET in step 2
   POSTGRES_PASSWORD=...
   PAGERARCHIVE_URL=https://pager.example.org
   LOOK_COOKIE_DOMAIN=example.org
   INITIAL_ADMIN_EMAIL=you@example.org           # one of PagerArchive's users
   ```

   - **The override in `COMPOSE_FILE`:** leave `compose.override.yaml` out if you have none. With `COMPOSE_FILE` set, Compose reads only the files it names, so name the override there when you have one. Every `docker compose` in the folder then reads all of them, and so does the [automatic upgrade](#automatic-upgrades).
   - **The Authentik-only settings** (`AUTHENTIK_SECRET_KEY`, `AUTHENTIK_DB_PASSWORD`, `AUTHENTIK_ADMIN_*`, `SMTP_HOST`, `SMTP_FROM`) are unused, because the radio's own Authentik is off. `compose.yaml` still asks for them: Compose checks each file's required settings before an overlay applies. Give them random values like the other secrets, so a mistake never starts an Authentik with a known password.
   - **`AUTHENTIK_API_TOKEN`:** the accounts service account's token, if you set `RA_AUTHENTIK_API_TOKEN` in step 2. Otherwise give it a random value too, and in `compose.override.yaml` give the API none:

     ```yaml
     services:
       api:
         environment:
           AUTHENTIK_API_TOKEN: ""
     ```

   - **The override** otherwise keeps only your site's own changes, such as the [monitoring network](#monitoring) or the recordings' disk.

5. **Start it**, or recreate it if it was running:

   ```sh
   docker compose config --services   # api, db, backup, radioarchive-api, and your override's
   docker compose up -d
   docker compose ps
   ```

6. **Check that Authentik reaches the radio**, from PagerArchive's folder:

   ```sh
   docker compose exec authentik-worker python -c "import urllib.request as u
   try: u.urlopen(u.Request('http://radioarchive-api:8080/auth/backchannel-logout', data=b'logout_token=x'))
   except Exception as e: print(e)"
   ```

   It prints `HTTP Error 400: Bad Request`: the radio refused a token that isn't one. A name error means Authentik isn't on `archive`. Then sign in to PagerArchive and to the radio, and sign out of PagerArchive: the radio's page is signed out on its next load.

**Restoring** works as standalone ([Restoring](#restoring)): the radio's backup has only its own database. **Undo:** remove `COMPOSE_FILE` from `.env` to run standalone again, with its own Authentik's settings filled in for real.

## Android App Links

With the RadioArchive Android app installed, a link to the radio, such as PagerArchive's **Listen** link, can open in the app instead of the browser. Android checks that the host allows it by fetching `https://radio.example.org/.well-known/assetlinks.json` ([ADR 0058](adr/0058-android-app-links.md)). Set `ANDROID_APP_LINKS` in `.env` to the app's package name, a colon, and its signing certificate's SHA-256 fingerprint, then `docker compose up -d`:

```sh
ANDROID_APP_LINKS=io.github.rikiku.radioarchive:15:75:26:74:5E:C7:11:23:68:1E:1D:2C:2A:2D:BF:49:C3:1E:83:4B:C7:8B:0B:BF:95:7D:56:0A:60:FA:A8:CB
```

More fingerprints follow after a comma or a semicolon, such as Play App Signing's beside the upload key's; a later `package:fingerprint` names another app. The file is served as `application/json`, cacheable for an hour. Unset, the path answers 404. A value that isn't one stops the API at start, naming the setting.

**The path must be reachable without any sign-in gate.** Android fetches it anonymously, at install and now and then after, and treats a redirect or a sign-in page as a failure: it then opens the links in the browser. If the radio is behind a gate ([Behind a sign-in gate](#behind-a-sign-in-gate)), exempt exactly `/.well-known/assetlinks.json`, and nothing else under `/.well-known/`. Check it from outside the network with `curl -i https://radio.example.org/.well-known/assetlinks.json`: it must answer `200` with the JSON, not a `302`.

## Network speakers

**Play on a speaker** on the Listen page gives a link that a network speaker plays by itself ([ADR 0081](adr/0081-a-listening-set-as-one-stream-for-speakers.md)). For that:

- **The speaker must reach the radio at that address**, with a certificate it trusts. A name only your own devices resolve may not work: many Cast devices ask a public DNS server, whatever your network says. A speaker can't sign in, so behind a [sign-in gate](#behind-a-sign-in-gate) it gets the sign-in page, unless you exempt exactly `/api/v1/stream.mp3`, which makes that path public.
- **Streams have their own limits**, beside live listening's: `LIMIT_STREAMS_PER_CLIENT` (4) and `LIMIT_STREAMS_TOTAL` (16). Each takes about 64 kbit/s of your upload. Every speaker in one home counts as one client.
- **A proxy of your own** must not buffer the path. nginx doesn't, whatever its settings, as the API asks it not to; the example also keeps it out of the access log.

## What's left to you

RadioArchive limits heavy use itself, but leaves these to your deployment: TLS, connection floods and DDoS, blocking by country, fail2ban and firewalling. The nginx example's `limit_req` is a start.
