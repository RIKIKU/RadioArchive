#!/bin/sh
# The combined test stack (SPEC.md A34, A35; ADR 0066): RadioArchive, with
# its own database, beside a real PagerArchive release on one host, as
# docs/deploy.md's "Beside PagerArchive: on its host" sets it up and as
# production runs it:
#   - PagerArchive from its pinned release, its files and image checked
#     against their attestations as the radio's own upgrade checks its own,
#     with a .env for pager.example.test and auth.example.test, Mailpit for
#     its mail, RADIOARCHIVE_URL and LOOK_COOKIE_DOMAIN set, and the
#     radio's blueprint in its deploy/authentik/blueprints.d/;
#   - its compose.override.yaml puts its Authentik on the shared network
#     with the radio's RA_* settings, as step 2 of the guide says;
#   - the radio from this checkout's release files and image, with
#     deploy/release/compose.combined.yaml in COMPOSE_FILE, signing in
#     through PagerArchive's Authentik.
# Then the checks: both apps answer, Authentik applied the radio's
# blueprint (back-channel logout), on the shared network `api` is
# PagerArchive's alone and radioarchive-api is the radio's, and both
# back-channel endpoints answer Authentik. Then, in a browser
# (web/tests/a34-a35.combined.spec.ts): PagerArchive's first admin and two
# invited users enrol as PagerArchive's own pages have them, a user who
# isn't PagerArchive's is refused, A34 and A35, and PagerArchive's own
# sign-out with the radio on the network.
#
#   sh scripts/ci/e2e-combined.sh [playwright arguments]
#
# The browser reaches pager.example.test, radio.example.test and
# auth.example.test through a small proxy on the host (the edge,
# testing/edgeproxy) as its HTTP proxy: a cookie shared on example.test
# needs real names, not addresses. The radio's API reaches Authentik
# through the same edge, from its container, as it reaches it at its public
# address in production.
#
# Settings, all optional:
#   PA_RELEASE            PagerArchive's release (v1.29.0: the first whose
#                         API is pagerarchive-api to Authentik)
#   RA_COMBINED_NAME      the prefix of the run's compose projects, network
#                         (ra-comb)
#   RA_COMBINED_PORT      the first of six loopback ports (18700): the edge,
#                         Mailpit, the radio's API, PagerArchive's API, its
#                         Authentik and the radio's database
#   RA_IMAGE              the radio's image, already built (else built here)
#   RA_PLAYWRIGHT_IMAGE   Playwright's image (CI); else web/'s own Playwright
#   RA_SHOTS              a folder for the pull request's screenshots
#   RA_COMBINED_KEEP=1    leave the stack up afterwards
# Leaves its logs in .e2e-combined/logs.
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd)
work=$repo/.e2e-combined
tools=$repo/.e2e-combined-tools
PA_RELEASE=${PA_RELEASE:-v1.29.0}
PA_REPO=RIKIKU/PagerArchive
name=${RA_COMBINED_NAME:-ra-comb}
port=${RA_COMBINED_PORT:-18700}
edge_port=$port mail_port=$((port + 1)) ra_port=$((port + 2)) pa_port=$((port + 3)) ak_port=$((port + 4)) db_port=$((port + 5))
network=$name-archive
start=$(date +%s)
if ! command -v go >/dev/null && [ -x /usr/local/go/bin/go ]; then PATH=$PATH:/usr/local/go/bin; fi
fail() { echo "e2e-combined.sh: FAIL: $*" >&2; exit 1; }
say() { echo "--- $* ($(($(date +%s) - start)) s)"; }

pa() { (cd "$work/pa" && docker compose -p "$name-pa" "$@"); }
ra() { (cd "$work/radio" && docker compose -p "$name-radio" "$@"); }
# through <url> [curl arguments]: the URL by its name, through the edge.
through() {
	u=$1
	shift
	curl -fsS --max-time 30 -x "http://127.0.0.1:$edge_port" "$@" "$u"
}
# wait_for <seconds> <what> <command...>: every wait is bounded.
wait_for() {
	secs=$1 what=$2
	shift 2
	end=$(($(date +%s) + secs))
	until "$@" >/dev/null 2>&1; do
		[ "$(date +%s)" -lt "$end" ] || fail "$what wasn't ready after $secs s"
		sleep 2
	done
}

# no_backlog: Authentik's worker has had nothing due, or running, for 3 s.
no_backlog() {
	idle=0 end=$(($(date +%s) + 600))
	while [ $idle -lt 3 ]; do
		due=$(pa exec -T db psql -U postgres -d authentik -Atc \
			"SELECT count(*) FROM authentik_tasks_task WHERE state IN ('queued', 'consumed', 'running') AND (eta IS NULL OR eta <= now())" 2>/dev/null) || due=""
		if [ "$due" = 0 ]; then idle=$((idle + 1)); else idle=0; fi
		[ "$(date +%s)" -lt "$end" ] || fail "Authentik's worker still had ${due:-some} tasks after 600 s"
		sleep 1
	done
}

cleanup() {
	rc=$?
	mkdir -p "$work/logs"
	pa logs --no-color >"$work/logs/pagerarchive.log" 2>&1 || true
	ra logs --no-color >"$work/logs/radioarchive.log" 2>&1 || true
	[ -z "${edge_pid:-}" ] || [ "${RA_COMBINED_KEEP:-}" = 1 ] || kill "$edge_pid" 2>/dev/null || true
	if [ "$rc" != 0 ]; then
		echo "e2e-combined.sh: the last of the logs (all in .e2e-combined/logs):" >&2
		ra logs --no-color --tail 60 api radioarchive-api >&2 2>&1 || true
		pa logs --no-color --tail 60 api authentik-server authentik-worker >&2 2>&1 || true
	fi
	if [ "${RA_COMBINED_KEEP:-}" != 1 ]; then
		ra down --volumes --remove-orphans >/dev/null 2>&1 || true
		pa down --volumes --remove-orphans >/dev/null 2>&1 || true
		docker network rm "$network" >/dev/null 2>&1 || true
	fi
	exit "$rc"
}

# A run before this one, left up or stopped part way.
if [ -d "$work/radio" ]; then ra down --volumes --remove-orphans >/dev/null 2>&1 || true; fi
if [ -d "$work/pa" ]; then pa down --volumes --remove-orphans >/dev/null 2>&1 || true; fi
[ ! -f "$work/edge.pid" ] || kill "$(cat "$work/edge.pid")" 2>/dev/null || true
docker network rm "$network" >/dev/null 2>&1 || true
# The containers' files (backups) may be another user's: remove them as root.
[ ! -d "$work" ] || docker run --rm -v "$work:/w" busybox:1.37.0 sh -c 'rm -rf /w/* /w/.[!.]*' >/dev/null 2>&1 || true
rm -rf "$work"
mkdir -p "$work/pa" "$work/radio" "$work/release" "$work/logs" "$tools"
trap cleanup EXIT
trap 'exit 130' INT TERM

s() { head -c 48 /dev/urandom | base64 | tr -d '/+=\n' | cut -c1-32; }
run=$(s | tr 'A-Z' 'a-z' | cut -c1-8)
owner=owner-$run@example.test
outsider=outsider-$run@example.test

# ── PagerArchive's release, checked ────────────────────────────────────────
# As the radio's automatic upgrade checks its own (deploy/auto-upgrade): a
# pinned GitHub CLI and jq, each checked against its published checksum
# (the versions are the upgrade script's), and each file's and the image's
# attestation from GitHub's API, verified as PagerArchive's docs/deploy.md
# ("Checking the files") says: built by its ci.yml on main, on GitHub's own
# runners, from the commit the release's tag names.
pin() { sed -n "s/^$1=//p" "$repo/deploy/auto-upgrade/auto-upgrade.sh"; }
gh_version=$(pin RA_GH_VERSION) gh_sha=$(pin RA_GH_SHA256) jq_version=$(pin RA_JQ_VERSION) jq_sha=$(pin RA_JQ_SHA256)
fetch_pinned() {
	[ -f "$2" ] && [ "$(sha256sum "$2" | cut -d' ' -f1)" = "$3" ] && return 0
	curl -fsSL --max-time 300 -o "$2.partial" "$1"
	[ "$(sha256sum "$2.partial" | cut -d' ' -f1)" = "$3" ] || { rm -f "$2.partial"; fail "$1 isn't the pinned file"; }
	mv -f "$2.partial" "$2"
}
fetch_pinned "https://github.com/jqlang/jq/releases/download/jq-$jq_version/jq-linux-amd64" "$tools/jq-$jq_version" "$jq_sha"
chmod 755 "$tools/jq-$jq_version"
JQ=$tools/jq-$jq_version
gh_tgz=$tools/gh_${gh_version}_linux_amd64.tar.gz
fetch_pinned "https://github.com/cli/cli/releases/download/v$gh_version/gh_${gh_version}_linux_amd64.tar.gz" "$gh_tgz" "$gh_sha"
rm -rf "$tools/gh" && mkdir -p "$tools/gh"
tar -xzf "$gh_tgz" -C "$tools/gh" --strip-components=2 "gh_${gh_version}_linux_amd64/bin/gh"
GH=$tools/gh/gh
# GitHub's API needs no token for a public repository's attestations; CI's
# own token, when there is one, only spares the anonymous rate limit.
api() {
	tok=${GH_TOKEN:-${GITHUB_TOKEN:-}}
	if [ -n "$tok" ]; then
		curl -fsSL --max-time 60 -H "Accept: application/vnd.github+json" -H "Authorization: Bearer $tok" "https://api.github.com/repos/$PA_REPO$1"
	else
		curl -fsSL --max-time 60 -H "Accept: application/vnd.github+json" "https://api.github.com/repos/$PA_REPO$1"
	fi
}
echo "$PA_RELEASE" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$' || fail "PA_RELEASE must be a release's tag, vX.Y.Z"
commit=$(api "/commits/$PA_RELEASE" | "$JQ" -r .sha)
echo "$commit" | grep -Eq '^[0-9a-f]{40}$' || fail "no commit for PagerArchive $PA_RELEASE"
# attested <subject> <sha256:digest>
attested() {
	api "/attestations/$2" | "$JQ" -c '.attestations[].bundle' >"$work/bundles.jsonl"
	[ -s "$work/bundles.jsonl" ] || fail "no attestation for $1"
	GH_CONFIG_DIR=$tools/gh-config GH_NO_UPDATE_NOTIFIER=1 GH_PROMPT_DISABLED=1 GH_TOKEN='' GITHUB_TOKEN='' \
		"$GH" attestation verify "$1" --repo "$PA_REPO" --signer-workflow "$PA_REPO/.github/workflows/ci.yml" \
		--source-ref refs/heads/main --source-digest "$commit" --deny-self-hosted-runners --bundle "$work/bundles.jsonl" >/dev/null ||
		fail "the attestation of $1 doesn't verify"
	echo "ok: $1 is PagerArchive $PA_RELEASE's, attested"
}
cd "$work/pa"
for f in compose.yaml env.example pagerarchive-config.tar.gz; do
	curl -fsSL --max-time 300 -o "$f" "https://github.com/$PA_REPO/releases/download/$PA_RELEASE/$f"
	[ "$f" = env.example ] || attested "$f" "sha256:$(sha256sum "$f" | cut -d' ' -f1)"
done
pa_image=ghcr.io/rikiku/pagerarchive:${PA_RELEASE#v}
docker pull -q "$pa_image" >/dev/null
pa_digest=$(docker image inspect -f '{{range .RepoDigests}}{{println .}}{{end}}' "$pa_image" | grep '^ghcr.io/rikiku/pagerarchive@' | head -n 1)
[ -n "$pa_digest" ] || fail "no digest for $pa_image"
attested "oci://$pa_digest" "${pa_digest#*@}"
tar -xzf pagerarchive-config.tar.gz
say "PagerArchive $PA_RELEASE's files and image are checked"

# ── The radio's release files and image, from this checkout ────────────────
sh "$repo/scripts/ci/release-assets.sh" 0.0.0 "$work/release" >/dev/null
if [ -z "${RA_IMAGE:-}" ]; then
	RA_IMAGE=radioarchive-combined:$name
	docker build -q --build-arg VERSION=0.0.0 -t "$RA_IMAGE" "$repo" >/dev/null
fi
say "the radio's image is $RA_IMAGE"

# ── The shared network, and the edge ───────────────────────────────────────
docker network create "$network" >/dev/null
# The edge listens on loopback, for the browser and the checks, and on the
# Docker host's bridge address, which a container reaches as
# host.docker.internal (host-gateway), for the radio's API.
gw=$(docker network inspect bridge -f '{{(index .IPAM.Config 0).Gateway}}')
[ -n "$gw" ] || fail "no address for Docker's bridge"
go build -C "$repo" -o "$work/edgeproxy" ./testing/edgeproxy
"$work/edgeproxy" -listen "127.0.0.1:$edge_port" -listen "$gw:$edge_port" \
	-route "radio.example.test=127.0.0.1:$ra_port" -route "pager.example.test=127.0.0.1:$pa_port" \
	-route "auth.example.test=127.0.0.1:$ak_port" -route "mail.example.test=127.0.0.1:$mail_port" \
	>"$work/logs/edge.log" 2>&1 &
edge_pid=$!
echo "$edge_pid" >"$work/edge.pid"

# ── PagerArchive, as its operator sets it up beside the radio ──────────────
oidc_secret=$(s)$(s) ra_api_token=$(s)$(s)
sed -e "s#^APP_URL=.*#APP_URL=http://pager.example.test#" -e "s#^AUTHENTIK_URL=.*#AUTHENTIK_URL=http://auth.example.test#" \
	-e "s#^ALLOWED_EMAIL_DOMAINS=.*#ALLOWED_EMAIL_DOMAINS=example.test#" -e "s#^INITIAL_ADMIN_EMAIL=.*#INITIAL_ADMIN_EMAIL=$owner#" \
	-e "s#^TZ=.*#TZ=UTC#" -e "s#^POSTGRES_PASSWORD=.*#POSTGRES_PASSWORD=$(s)#" \
	-e "s#^PAGERARCHIVE_DB_PASSWORD=.*#PAGERARCHIVE_DB_PASSWORD=$(s)#" -e "s#^AUTHENTIK_DB_PASSWORD=.*#AUTHENTIK_DB_PASSWORD=$(s)#" \
	-e "s#^AUTHENTIK_SECRET_KEY=.*#AUTHENTIK_SECRET_KEY=$(s)$(s)#" -e "s#^AUTHENTIK_METRICS_DB_PASSWORD=.*#AUTHENTIK_METRICS_DB_PASSWORD=$(s)#" \
	-e "s#^AUTHENTIK_API_TOKEN=.*#AUTHENTIK_API_TOKEN=$(s)$(s)#" -e "s#^OIDC_CLIENT_SECRET=.*#OIDC_CLIENT_SECRET=$(s)$(s)#" \
	-e "s#^AUTHENTIK_ADMIN_EMAIL=.*#AUTHENTIK_ADMIN_EMAIL=authentik-admin-$run@example.test#" \
	-e "s#^AUTHENTIK_ADMIN_PASSWORD=.*#AUTHENTIK_ADMIN_PASSWORD=$(s)#" \
	-e "s#^SMTP_HOST=.*#SMTP_HOST=mailpit#" -e "s#^SMTP_PORT=.*#SMTP_PORT=1025#" -e "s#^SMTP_USE_TLS=.*#SMTP_USE_TLS=false#" \
	-e "s#^SMTP_FROM=.*#SMTP_FROM=PagerArchive <pager@example.test>#" \
	env.example >.env
cat >>.env <<EOF
API_BIND=127.0.0.1:$pa_port
AUTHENTIK_BIND=127.0.0.1:$ak_port
RADIOARCHIVE_URL=http://radio.example.test
RADIOARCHIVE_GROUP=radioarchive-preview
LOOK_COOKIE_DOMAIN=example.test
# The radio's, for its blueprint in this Authentik (the radio's
# OIDC_CLIENT_SECRET and AUTHENTIK_API_TOKEN).
RA_OIDC_CLIENT_SECRET=$oidc_secret
RA_AUTHENTIK_API_TOKEN=$ra_api_token
EOF
chmod 600 .env
# The operator's override: the image checked above, a mail catcher for this
# run, and the guide's step 2, Authentik on the shared network with the
# radio's settings.
cat >compose.override.yaml <<EOF
x-radioarchive: &radioarchive
  networks: [default, archive]
  environment:
    RA_APP_URL: http://radio.example.test
    RA_OIDC_CLIENT_SECRET: \${RA_OIDC_CLIENT_SECRET:?set RA_OIDC_CLIENT_SECRET in .env}
    RA_AUTHENTIK_API_TOKEN: \${RA_AUTHENTIK_API_TOKEN:?set RA_AUTHENTIK_API_TOKEN in .env}
    RA_BACKCHANNEL_LOGOUT_URL: http://radioarchive-api:8080/auth/backchannel-logout
    RA_PAGERARCHIVE_GROUP: pagerarchive-users
services:
  authentik-server: *radioarchive
  authentik-worker: *radioarchive
  api:
    image: $pa_digest
  mailpit:
    image: axllent/mailpit:v1.31.5
    environment:
      MP_SMTP_AUTH_ACCEPT_ANY: "true"
      MP_SMTP_AUTH_ALLOW_INSECURE: "true"
    ports:
      - "127.0.0.1:$mail_port:8025"
networks:
  archive:
    name: $network
    external: true
EOF
mkdir -p deploy/authentik/blueprints.d
pa up -d --wait --wait-timeout 600
# PagerArchive's own blueprint is applied before the radio's is there, as on
# a host where PagerArchive already runs. With both there from Authentik's
# first start, the radio's can go in before PagerArchive's does (whose first
# try can fail, and is made again a minute later): its providers then get no
# sign-in flow, and keep none, as Authentik applies a file again only when
# it changes (ADR 0078, #266).
wait_for 300 "PagerArchive's sign-in flow" through "http://auth.example.test/api/v3/flows/executor/pagerarchive-authentication/?query=" -o /dev/null
no_backlog
say "PagerArchive is up, with its sign-in flow"
# The guide's step 3: the radio's blueprint, and only that one, then both of
# Authentik's containers recreated. The worker is stopped first, so it doesn't
# start applying the file as it's copied, and get cut off.
pa stop authentik-worker
tar -xzf "$work/release/radioarchive-config.tar.gz" -C "$work/release" deploy/authentik/blueprints/radioarchive.yaml
cp "$work/release/deploy/authentik/blueprints/radioarchive.yaml" deploy/authentik/blueprints.d/
chmod -R a+rX deploy/authentik/blueprints.d
pa up -d --force-recreate --wait --wait-timeout 600 authentik-server authentik-worker
say "Authentik is up again, with the radio's blueprint"

# ── The radio, beside it ───────────────────────────────────────────────────
cd "$work/radio"
cp "$work/release/compose.yaml" "$work/release/env.example" .
tar -xzf "$work/release/radioarchive-config.tar.gz"
sed -e "s#^APP_URL=.*#APP_URL=http://radio.example.test#" -e "s#^AUTHENTIK_URL=.*#AUTHENTIK_URL=http://auth.example.test#" \
	-e "s#^INITIAL_ADMIN_EMAIL=.*#INITIAL_ADMIN_EMAIL=$owner#" -e "s#^LISTENER_SIGNUP=.*#LISTENER_SIGNUP=false#" -e "s#^TZ=.*#TZ=UTC#" \
	-e "s#^POSTGRES_PASSWORD=.*#POSTGRES_PASSWORD=$(s)#" -e "s#^METRICS_TOKEN=.*#METRICS_TOKEN=$(s)#" \
	-e "s#^OIDC_CLIENT_SECRET=.*#OIDC_CLIENT_SECRET=$oidc_secret#" -e "s#^AUTHENTIK_API_TOKEN=.*#AUTHENTIK_API_TOKEN=$ra_api_token#" \
	-e "s#^AUTHENTIK_DB_PASSWORD=.*#AUTHENTIK_DB_PASSWORD=$(s)#" -e "s#^AUTHENTIK_SECRET_KEY=.*#AUTHENTIK_SECRET_KEY=$(s)$(s)#" \
	-e "s#^AUTHENTIK_ADMIN_PASSWORD=.*#AUTHENTIK_ADMIN_PASSWORD=$(s)#" -e "s#^SMTP_HOST=.*#SMTP_HOST=unused-$(s | cut -c1-8).example.test#" \
	env.example >.env
cat >>.env <<EOF
COMPOSE_FILE=compose.yaml:deploy/release/compose.combined.yaml:compose.override.yaml
PAGERARCHIVE_URL=http://pager.example.test
LOOK_COOKIE_DOMAIN=example.test
ARCHIVE_NETWORK=$network
API_BIND=127.0.0.1:$ra_port
# Authentik's public address is the edge's on this host: the API reaches it
# there, by its name (Host), as a browser does.
AUTHENTIK_INTERNAL_URL=http://host.docker.internal:$edge_port
BACKUP_UID=$(id -u)
BACKUP_GID=$(id -g)
LIMIT_REQUESTS=100000
LIMIT_PLAYBACK=100000
LIMIT_LIVE_PER_CLIENT=100000
LIMIT_LIVE_TOTAL=100000
EOF
chmod 600 .env
# This run's own changes: the image built here, the way to the edge, and the
# database's port for the test fixture.
cat >compose.override.yaml <<EOF
services:
  api:
    image: $RA_IMAGE
    extra_hosts: ["host.docker.internal:host-gateway"]
  db:
    ports:
      - "127.0.0.1:$db_port:5432"
EOF
services=$(ra config --services | sort | tr '\n' ' ')
[ "$services" = "api backup db radioarchive-api " ] || fail "the radio's services beside PagerArchive are: $services"
ra up -d --wait --wait-timeout 300
say "the radio is up"

# ── Ready ──────────────────────────────────────────────────────────────────
wait_for 120 "the radio, through the edge" through http://radio.example.test/healthz
wait_for 120 "PagerArchive, through the edge" through http://pager.example.test/healthz
echo "ok: both apps answer at their names"
# Authentik applies blueprints after it answers: wait for the flows and the
# radio's provider they make, then for its worker to have no backlog, so
# the first code email goes at once (as PagerArchive's own stack checks do).
for flow in pagerarchive-authentication pagerarchive-enrolment; do
	wait_for 300 "Authentik's $flow flow" through "http://auth.example.test/api/v3/flows/executor/$flow/?query=" -o /dev/null
	through "http://auth.example.test/if/flow/$flow/" -o /dev/null || true
done
wait_for 300 "Authentik's RadioArchive provider" through http://auth.example.test/application/o/radioarchive/.well-known/openid-configuration -o /dev/null
no_backlog
say "Authentik has PagerArchive's flows and the radio's provider, and no backlog"

# ── The harness's checks ───────────────────────────────────────────────────
# The radio's blueprint, applied in PagerArchive's Authentik: its provider
# is told of sign-outs by back-channel, at the radio's name on the network,
# for as long as a radio session lasts.
akshell() { pa exec -T authentik-worker ak shell -c "$1" 2>/dev/null | grep -F 'e2e-combined.sh:' || true; }
provider=$(akshell "
from authentik.providers.oauth2.models import OAuth2Provider
p = OAuth2Provider.objects.get(name='RadioArchive')
print('e2e-combined.sh:', p.logout_method, p.logout_uri, p.access_token_validity)
")
echo "$provider"
[ "$provider" = "e2e-combined.sh: backchannel http://radioarchive-api:8080/auth/backchannel-logout days=30" ] ||
	fail "the radio's provider in PagerArchive's Authentik isn't the blueprint's: $provider"
echo "ok: the radio's provider has logout_method=backchannel, to radioarchive-api"
# All three of the radio's providers name PagerArchive's sign-in flow, the
# blueprint's default (ADR 0078), so a sign-in never lands on Authentik's
# default flow while a server process holds an old brand.
flows=$(akshell "
from authentik.providers.oauth2.models import OAuth2Provider
for n in ['RadioArchive', 'RadioArchive PowerShell', 'RadioArchive Android']:
    f = OAuth2Provider.objects.get(name=n).authentication_flow
    print('e2e-combined.sh:', n, f.slug if f else None)
")
echo "$flows"
[ "$flows" = "e2e-combined.sh: RadioArchive pagerarchive-authentication
e2e-combined.sh: RadioArchive PowerShell pagerarchive-authentication
e2e-combined.sh: RadioArchive Android pagerarchive-authentication" ] ||
	fail "the radio's providers don't all name PagerArchive's sign-in flow: $flows"
echo "ok: the radio's three providers name pagerarchive-authentication"

# On both of Authentik's networks, `api` is PagerArchive's API alone, and
# radioarchive-api is the radio's forwarder.
cid_of() { docker inspect -f "{{(index .NetworkSettings.Networks \"$2\").IPAddress}}" "$1"; }
pa_api_ip=$(cid_of "$(pa ps -q api)" "$name-pa_default")
fwd_ip=$(cid_of "$(ra ps -q radioarchive-api)" "$network")
hosts_of() { pa exec -T authentik-worker getent hosts "$1" | awk '{print $1}' | sort -u | tr '\n' ' '; }
[ "$(hosts_of api)" = "$pa_api_ip " ] || fail "from PagerArchive's authentik-worker, api is $(hosts_of api)(PagerArchive's API is $pa_api_ip)"
[ "$(hosts_of pagerarchive-api)" = "$pa_api_ip " ] || fail "from PagerArchive's authentik-worker, pagerarchive-api is $(hosts_of pagerarchive-api)"
[ "$(hosts_of radioarchive-api)" = "$fwd_ip " ] || fail "from PagerArchive's authentik-worker, radioarchive-api is '$(hosts_of radioarchive-api)' (the radio's forwarder is $fwd_ip)"
echo "ok: from PagerArchive's authentik-worker, api is one address, PagerArchive's ($pa_api_ip), and radioarchive-api is the radio's ($fwd_ip)"

# Both back-channel endpoints answer Authentik, and refuse a token that
# isn't one (docs/deploy.md, step 6); the forwarder passes nothing else.
post() {
	pa exec -T authentik-worker python -c "import sys, urllib.request as u
try: print(u.urlopen(u.Request(sys.argv[1], data=b'logout_token=x' if sys.argv[2] == 'POST' else None)).status)
except Exception as e: print(getattr(e, 'code', e))" "$1" "$2" 2>/dev/null | tr -d '\r'
}
[ "$(post http://radioarchive-api:8080/auth/backchannel-logout POST)" = 400 ] || fail "the radio's back-channel endpoint, from Authentik: $(post http://radioarchive-api:8080/auth/backchannel-logout POST)"
[ "$(post http://pagerarchive-api:8080/auth/backchannel-logout POST)" = 400 ] || fail "PagerArchive's back-channel endpoint, from Authentik: $(post http://pagerarchive-api:8080/auth/backchannel-logout POST)"
[ "$(post http://radioarchive-api:8080/healthz GET)" = 404 ] || fail "the forwarder passes more than the back-channel endpoint"
echo "ok: from Authentik, both back-channel endpoints refuse a token that isn't one; the forwarder passes nothing else"

# Nothing of the radio's but its forwarder is on the shared network.
on_net=$(docker network inspect "$network" -f '{{range .Containers}}{{.Name}} {{end}}' | tr ' ' '\n' | grep -v '^$' | sort | tr '\n' ' ')
echo "$on_net" | tr ' ' '\n' | grep "^$name-radio-" | grep -qv "radioarchive-api" && fail "more of the radio's than its forwarder on $network: $on_net"
echo "ok: on the shared network: $on_net"

# The radio's accounts service account in PagerArchive's Authentik (ADR
# 0033, amended 2026-12-14, after a security review): its group has the
# role that views and changes users and not the one that deletes them,
# which isn't there, nor is the earlier role that held all three. With its
# token, a person's user can be read but not deleted: the radio never
# deletes the shared Authentik's users, and a leaked token can't either.
roles=$(akshell "
from authentik.core.models import Group
from authentik.rbac.models import Role
print('e2e-combined.sh:', sorted(r.name for r in Group.objects.get(name='RadioArchive accounts').roles.all()),
    sorted(Role.objects.filter(name__in=['RadioArchive accounts', 'RadioArchive deletes users']).values_list('name', flat=True)))
")
[ "$roles" = "e2e-combined.sh: ['RadioArchive switches users'] []" ] ||
	fail "the radio's accounts service account's roles in PagerArchive's Authentik: $roles"
victim=$(akshell "
from authentik.core.models import User
u = User.objects.create(username='radio-cannot-delete-$run', name='Kept Person', path='users/elsewhere')
print('e2e-combined.sh:', u.pk)
" | sed 's/^e2e-combined.sh: //')
[ -n "$victim" ] || fail "couldn't make the user the radio's token mustn't delete"
as_radio() { curl -sS --max-time 30 -o /dev/null -w '%{http_code}' -x "http://127.0.0.1:$edge_port" -X "$1" -H "Authorization: Bearer $ra_api_token" "http://auth.example.test/api/v3/core/users/$victim/"; }
[ "$(as_radio GET)" = 200 ] || fail "the radio's token can't read a user in PagerArchive's Authentik: $(as_radio GET)"
[ "$(as_radio DELETE)" = 403 ] || fail "the radio's token deleting a user in PagerArchive's Authentik: $(as_radio DELETE), want 403"
kept=$(akshell "
from authentik.core.models import User
print('e2e-combined.sh:', User.objects.filter(pk=$victim).exists())
User.objects.filter(pk=$victim).delete()
")
[ "$kept" = "e2e-combined.sh: True" ] || fail "the radio's token deleted a user in PagerArchive's Authentik"
echo "ok: in PagerArchive's Authentik the radio's token reads users and can't delete them"

# ── For the browser: the fixture, a user who isn't PagerArchive's, a token ─
cd "$repo"
pg_password=$(sed -n 's/^POSTGRES_PASSWORD=//p' "$work/radio/.env")
go run ./testing/webfixture "postgres://radioarchive:$pg_password@127.0.0.1:$db_port/radioarchive?sslmode=disable" >/dev/null
# A made-up Authentik user outside pagerarchive-users, as one of another
# app's would be; and a token of Authentik's own admin, made up for this
# run, with which a test reads and revokes Authentik's sessions and groups
# as an Authentik admin would.
admin_token=$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')
made=$(akshell "
from authentik.core.models import Group, Token, TokenIntents, User
u = User.objects.create(username='$outsider', email='$outsider', name='Outside Person', path='users/elsewhere', attributes={'email_proven': '$outsider'})
u.set_password('correct horse ${outsider%@*} staple')
u.save()
assert not Group.objects.filter(name='pagerarchive-users', users=u).exists()
Token.objects.update_or_create(identifier='e2e-combined-admin', defaults={'user': User.objects.get(username='akadmin'),
    'intent': TokenIntents.INTENT_API, 'key': '$admin_token', 'expiring': False})
print('e2e-combined.sh: made', u.pk)
")
[ -n "$made" ] || fail "couldn't make the user outside PagerArchive, or the run's admin token"
say "the fixture, a user outside PagerArchive and the run's admin token are made"

# ── A34 and A35, in a browser ──────────────────────────────────────────────
# Mailpit and Authentik's API by their names too: Playwright gives every
# request context of the tests the edge as its proxy.
export RA_COMBINED_PROXY="http://127.0.0.1:$edge_port" RA_MAILPIT_URL=http://mail.example.test \
	RA_AUTHENTIK_API=http://auth.example.test RA_AUTHENTIK_ADMIN_TOKEN="$admin_token" \
	RA_OWNER_EMAIL="$owner" RA_OUTSIDER_EMAIL="$outsider"
cd "$repo/web"
rc=0
if [ -n "${RA_PLAYWRIGHT_IMAGE:-}" ]; then
	[ -z "${RA_SHOTS:-}" ] || mkdir -p "$RA_SHOTS"
	docker run --rm --network host --ipc=host --user "$(id -u):$(id -g)" -e HOME=/tmp \
		-e RA_COMBINED_PROXY -e RA_MAILPIT_URL -e RA_AUTHENTIK_API -e RA_AUTHENTIK_ADMIN_TOKEN -e RA_OWNER_EMAIL -e RA_OUTSIDER_EMAIL \
		-e RA_SHOTS -e CI -v "$repo:$repo" ${RA_SHOTS:+-v "$RA_SHOTS:$RA_SHOTS"} -w "$repo/web" "$RA_PLAYWRIGHT_IMAGE" \
		sh -c '[ -f node_modules/.package-lock.json ] || npm ci --no-fund --no-audit >/dev/null; npx playwright test -c playwright.combined.config.ts "$@"' sh "$@" || rc=$?
else
	npx playwright test -c playwright.combined.config.ts "$@" || rc=$?
fi
[ "$rc" = 0 ] || fail "A34 and A35 in the browser"

# The claim was in every token the radio was given.
if ra logs --no-color api 2>&1 | grep -qF 'no pagerarchive_user claim'; then
	fail "a token had no pagerarchive_user claim: the blueprint's mapping isn't applied in PagerArchive's Authentik"
fi
say "e2e-combined.sh: the combined stack's checks, A34 and A35 passed"
