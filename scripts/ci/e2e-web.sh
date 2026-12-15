#!/bin/sh
# The browser tests (web/tests) against the binary, with the app built into
# it, and its database holding the test fixture's setup (issues #54, #59),
# with the recorder Bench's client connected, for the playback tests that
# play the fake recorder's calls (issue #58).
#
#   sh scripts/ci/e2e-web.sh [playwright arguments]
#
# With no arguments the tests run in all three browsers; CI runs one
# browser per job, with --project=chromium, firefox or webkit.
#
# Needs Go, a C compiler and libopus (the recorder client is cgo), Node with
# web/'s dependencies installed (npm ci), and Playwright's browsers. Firefox
# plays Web Audio only to a sound server, so where `pulseaudio` is installed
# and none runs, one is started (it plays to nothing). The database is a
# fresh postgres:18 started here with Docker, or, with no Docker (CI runs
# this in Playwright's image), an empty database as its owner in
# RA_E2E_DATABASE_URL.
#
# The tests run twice: first all but the playback tests, in parallel, then
# the playback tests (@live in their titles), one at a time, since they share
# the one recorder.
#
# The queue's tests (issue #60) also need the recorder healthy, then deaf
# (A27): while they run, a fake recorder sends Bench's client one healthy
# heartbeat every 2 s, as trunk-recorder would, unless the file named in
# RA_HEARTBEATS_HELD exists. The recorder notice comes 3 s after the
# recorder goes deaf (RECORDER_NOTICE_AFTER), not 2 min. They change
# talkgroups as an admin does with the fixture's command (RA_WEBFIXTURE),
# through the binary's admin API, signed in as the fixture's admin through
# a made-up Authentik (testing/fakeauthentik, ADR 0025).
#
# The Recent calls page's tests (issue #79) search made-up calls the
# fixture's command stores before the tests start; those that change a
# talkgroup, or store a call of their own (on RA_RECORDINGS), are @live
# too, so they run one at a time. The API runs in TZ=Australia/Melbourne.
#
# The call link's A16 test (issue #80) starts, ends and deletes a call of
# its own with the fixture's command, so it's @live as well.
#
# The basket's A19 test (issue #81) dates a call of its own and runs the
# nightly retention job, and another hides 1001 for a while, with the
# fixture's command: @live too.
#
# A shared conversation's tests (issue #82) that store calls of their own,
# hidden, ignored and deleted ones among them, are @live as well.
set -eu
cd "$(dirname "$0")/../.."

port=${RA_E2E_PORT:-18090}
lport=${RA_E2E_LIMITS_PORT:-18093}
cport=${RA_E2E_COMBINED_PORT:-18094}
akport=${RA_E2E_AUTHENTIK_PORT:-18091}
udp=${RA_E2E_UDP_PORT:-19890}
tmp=$(mktemp -d "${TMPDIR:-/tmp}/radioarchive-web.XXXXXX")
db=""
pid=""
lpid=""
cpid=""
ak=""
client=""
pulse=""
beats=""

cleanup() {
	rc=$?
	[ -z "$beats" ] || kill "$beats" 2>/dev/null || true
	[ -z "$client" ] || kill "$client" 2>/dev/null || true
	[ -z "$pulse" ] || pulseaudio --kill 2>/dev/null || true
	[ -z "$pid" ] || kill "$pid" 2>/dev/null || true
	[ -z "$lpid" ] || kill "$lpid" 2>/dev/null || true
	[ -z "$cpid" ] || kill "$cpid" 2>/dev/null || true
	[ -z "$ak" ] || kill "$ak" 2>/dev/null || true
	[ -z "$db" ] || docker rm -f -v "$db" >/dev/null 2>&1 || true
	if [ "$rc" -ne 0 ] && [ -f "$tmp/api.log" ]; then tail -n 50 "$tmp/api.log" >&2; fi
	if [ "$rc" -ne 0 ] && [ -f "$tmp/api-limits.log" ]; then tail -n 20 "$tmp/api-limits.log" >&2; fi
	if [ "$rc" -ne 0 ] && [ -f "$tmp/api-combined.log" ]; then tail -n 20 "$tmp/api-combined.log" >&2; fi
	if [ "$rc" -ne 0 ] && [ -f "$tmp/client.log" ]; then tail -n 50 "$tmp/client.log" >&2; fi
	rm -rf "$tmp"
}
trap cleanup EXIT

# wait_for <seconds> <what> <command...>: every wait is bounded, so what
# never starts fails the run in minutes, naming itself.
wait_for() {
	secs=$1 what=$2
	shift 2
	end=$(($(date +%s) + secs))
	until "$@" >/dev/null 2>&1; do
		[ "$(date +%s)" -lt "$end" ] || { echo "e2e-web.sh: $what wasn't ready after $secs s" >&2; return 1; }
		sleep 1
	done
}

if [ -n "${RA_E2E_DATABASE_URL:-}" ]; then
	DATABASE_URL=$RA_E2E_DATABASE_URL
else
	dbport=${RA_E2E_DB_PORT:-55490}
	db="radioarchive-e2e-web-$$"
	docker run -d --name "$db" -e POSTGRES_PASSWORD=test -p "127.0.0.1:$dbport:5432" postgres:18 >/dev/null
	wait_for 120 "the database" docker exec "$db" pg_isready -U postgres -h 127.0.0.1
	DATABASE_URL="postgres://postgres:test@127.0.0.1:$dbport/postgres?sslmode=disable"
fi

if command -v pulseaudio >/dev/null 2>&1 && ! pulseaudio --check 2>/dev/null; then
	if pulseaudio --daemonize --exit-idle-time=-1 2>/dev/null; then
		pulse=1
	else
		echo "e2e-web.sh: couldn't start pulseaudio; Firefox may play nothing" >&2
	fi
fi

(cd web && npm run build)
CGO_ENABLED=0 go build -trimpath -o "$tmp/radioarchive" ./cmd/radioarchive
CGO_ENABLED=0 go build -trimpath -o "$tmp/fakerecorder" ./testing/fakerecorder/cmd/fakerecorder
CGO_ENABLED=1 go build -trimpath -o "$tmp/radioarchive-client" ./cmd/radioarchive-client
CGO_ENABLED=0 go build -trimpath -o "$tmp/webfixture" ./testing/webfixture
CGO_ENABLED=0 go build -trimpath -o "$tmp/fakeauthentik" ./testing/fakeauthentik
mkdir -p "$tmp/recordings" "$tmp/media" "$tmp/queue"
# Sign-in is on, against a made-up Authentik that signs everyone in as the
# fixture's admin, INITIAL_ADMIN_EMAIL (ADR 0025): the fixture's command
# makes an admin's changes through the admin API with it. The browser tests
# themselves never sign in here; the real Authentik's sign-in is
# e2e-signin.sh's.
secret=made-up-e2e-web-client-secret-0123456789
admin_email=fixture-admin@example.test
# The Accounts page's tests (issue #105) disable, enable and delete people
# of their own; the made-up Authentik answers its users API for this token,
# as the radio's accounts service account reaches Authentik's (ADR 0033).
api_token=made-up-e2e-web-authentik-api-token-0123456789
"$tmp/fakeauthentik" -addr "127.0.0.1:$akport" -secret "$secret" -email "$admin_email" -api-token "$api_token" >"$tmp/authentik.log" 2>&1 &
ak=$!
# A good night's backup status, as the backup service writes it (ADR 0041):
# the admin pages show no backup alert unless a test makes the API say
# otherwise (backup.spec.ts).
now_s=$(date +%s)
cat >"$tmp/backup-status.json" <<JSON
{"database": "radioarchive", "since": $((now_s - 86400)), "last_night": "$(date +%F)", "last_run_at": $now_s,
 "last_run_ok": true, "running_since": 0, "last_good_at": $now_s, "last_good_night": "$(date +%F)",
 "last_good_bytes": 123456, "nights": 1, "error": ""}
JSON
# The deployment's time zone isn't the browsers' (UTC), so the Recent calls
# page's tests show its times are TZ's (section 13). Every test comes from
# 127.0.0.1, so the heavy-use limits are raised (SPEC.md section 6.11, ADR
# 0036). A made-up Grafana, so an admin's call links to its reception there
# (ADR 0073); nothing is ever fetched from it. Listeners' sockets are
# pinged every 4 s, not 30 s, so the live feed's silence tests (issue #241,
# ADR 0074) wait 6 s for a silent socket, not 45 s.
TZ=Australia/Melbourne DATABASE_URL=$DATABASE_URL LISTEN_ADDR="127.0.0.1:$port" RECORDINGS_DIR="$tmp/recordings" RECORDER_NOTICE_AFTER=3s LIVE_PING=4s \
	LIMIT_REQUESTS=100000 LIMIT_PLAYBACK=100000 LIMIT_LIVE_PER_CLIENT=100000 LIMIT_LIVE_TOTAL=100000 \
	LIMIT_ZIPS_PER_CLIENT=100000 LIMIT_ZIPS_TOTAL=100000 LIMIT_STREAMS_PER_CLIENT=100000 LIMIT_STREAMS_TOTAL=100000 LIMIT_ZIP_SPEED=100000 LIMIT_ZIP_SPEED_TOTAL=100000 \
	APP_URL="http://127.0.0.1:$port" AUTHENTIK_URL="http://127.0.0.1:$akport" OIDC_CLIENT_SECRET="$secret" INITIAL_ADMIN_EMAIL="$admin_email" \
	AUTHENTIK_API_TOKEN="$api_token" BACKUP_STATUS_FILE="$tmp/backup-status.json" GRAFANA_URL=https://grafana.example.test \
	"$tmp/radioarchive" serve >"$tmp/api.log" 2>&1 &
pid=$!
# Node, not curl: Playwright's image may have no curl.
wait_for 120 "the API" node -e "fetch(process.argv[1]).then((r) => process.exit(r.ok ? 0 : 1), () => process.exit(1))" \
	"http://127.0.0.1:$port/healthz"
# The recorder Bench and its key (R10), then the test fixture's setup with
# Bench attached, once the API has migrated the database.
key=$(DATABASE_URL=$DATABASE_URL "$tmp/radioarchive" recorder add Bench | grep -o 'rak_[A-Za-z0-9_-]*')
test -n "$key"
"$tmp/webfixture" "$DATABASE_URL" Bench

# Bench's recorder client, beside the fake recorder's "trunk-recorder".
# The Recorders page's A27 test (issue #111) drops its connection: while
# the file named in RA_CLIENT_HELD exists, the client is stopped, and it
# starts again once the file goes, as a client host back on the network
# would reconnect.
clientheld="$tmp/client-held"
(
	c=""
	trap '[ -z "$c" ] || kill "$c" 2>/dev/null; exit 0' TERM
	while :; do
		if [ -e "$clientheld" ]; then
			sleep 0.5
			continue
		fi
		SERVER_URL="http://127.0.0.1:$port" CLIENT_KEY="$key" UDP_ADDR="127.0.0.1:$udp" QUEUE_DIR="$tmp/queue" RECORDINGS_DIR="$tmp/media" \
			"$tmp/radioarchive-client" >>"$tmp/client.log" 2>&1 &
		c=$!
		while kill -0 "$c" 2>/dev/null && [ ! -e "$clientheld" ]; do sleep 0.5; done
		kill "$c" 2>/dev/null || true
		wait "$c" 2>/dev/null || true
	done
) &
client=$!
wait_for 60 "the recorder client's live connection" grep -q '"live connection open"' "$tmp/client.log"
# The archive the Recent calls page's tests search (issue #79): made-up
# calls as Bench's, with their recordings on the volume.
"$tmp/webfixture" "$DATABASE_URL" calls Bench "$tmp/recordings"
# The Recorders page's overlap (R13, issue #111): a second recorder, Ridge,
# on the same network, never connected, which recorded hidden 1003's three
# calls too.
DATABASE_URL=$DATABASE_URL "$tmp/radioarchive" recorder add Ridge >/dev/null
"$tmp/webfixture" "$DATABASE_URL" overlap Ridge Bench "$tmp/recordings"

fixtures=$(pwd)/testing/fakerecorder/testdata/fixtures

# trunk-recorder's heartbeat: healthy, every 2 s, unless held (above).
held="$tmp/heartbeats-held"
cat >"$tmp/heartbeat.json" <<'EOF'
{"boot_id": 6000, "epoch_ms": 0, "calls": {},
 "events": [{"at_ms": 0, "type": "heartbeat", "systems": [{"sys_num": 0, "short_name": "ex", "system_type": "p25", "decode_rate": 40}]}]}
EOF
(
	while :; do
		[ -e "$held" ] || "$tmp/fakerecorder" -scenario "$tmp/heartbeat.json" -addr "127.0.0.1:$udp" -fixtures "$fixtures" >/dev/null 2>&1 || true
		sleep 2
	done
) &
beats=$!
# The client relays it within its 5 s heartbeat: Bench is heard, not deaf.
sleep 6

cd web
# The admin pages' tests (issue #111) sign in through the made-up
# Authentik, as the fixture's admin or, with its person cookie, a listener.
export RA_AUTHENTIK_URL="http://127.0.0.1:$akport"
RA_URL="http://127.0.0.1:$port" npx playwright test --grep-invert '@live|@limits|@combined' --pass-with-no-tests "$@"
RA_URL="http://127.0.0.1:$port" RA_FAKERECORDER="$tmp/fakerecorder" RA_FIXTURES="$fixtures" RA_CLIENT_HELD="$clientheld" \
	RA_UDP_ADDR="127.0.0.1:$udp" RA_MEDIA="$tmp/media" RA_HEARTBEATS_HELD="$held" \
	RA_WEBFIXTURE="$tmp/webfixture" RA_DATABASE_URL="$DATABASE_URL" RA_RECORDINGS="$tmp/recordings" \
	npx playwright test --grep @live --workers=1 --pass-with-no-tests "$@"
# A20's browser half (issue #142): a binary of its own on the same
# database, at the default limits, behind 127.0.0.1 as its trusted proxy so
# each test is a client of its own by X-Forwarded-For, with zips sent at
# 1 KB/s so the tests' own are still being sent when the page asks for
# another. The radio being full is the whole radio's, so one at a time.
cd ..
TZ=Australia/Melbourne DATABASE_URL=$DATABASE_URL LISTEN_ADDR="127.0.0.1:$lport" RECORDINGS_DIR="$tmp/recordings" \
	TRUSTED_PROXY=127.0.0.1 LIMIT_ZIP_SPEED=0.001 "$tmp/radioarchive" serve >"$tmp/api-limits.log" 2>&1 &
lpid=$!
wait_for 120 "the limits' API" node -e "fetch(process.argv[1]).then((r) => process.exit(r.ok ? 0 : 1), () => process.exit(1))" \
	"http://127.0.0.1:$lport/healthz"
cd web
RA_URL="http://127.0.0.1:$lport" npx playwright test --grep @limits --workers=1 --pass-with-no-tests "$@"
# Beside PagerArchive (R102, R104; ADR 0056): a binary of its own on the
# same database with PAGERARCHIVE_URL and LOOK_COOKIE_DOMAIN set. A cookie
# needs a domain name, so the browsers reach it as radio.example.test with
# it as their HTTP proxy (RA_COMBINED_PROXY): Go's server reads the host
# from a proxy's absolute request.
cd ..
TZ=Australia/Melbourne DATABASE_URL=$DATABASE_URL LISTEN_ADDR="127.0.0.1:$cport" RECORDINGS_DIR="$tmp/recordings" \
	LIMIT_REQUESTS=100000 APP_URL="http://radio.example.test" PAGERARCHIVE_URL="http://pager.example.test/" LOOK_COOKIE_DOMAIN=example.test \
	"$tmp/radioarchive" serve >"$tmp/api-combined.log" 2>&1 &
cpid=$!
wait_for 120 "the combined API" node -e "fetch(process.argv[1]).then((r) => process.exit(r.ok ? 0 : 1), () => process.exit(1))" \
	"http://127.0.0.1:$cport/healthz"
cd web
RA_COMBINED_PROXY="http://127.0.0.1:$cport" npx playwright test --grep @combined --pass-with-no-tests "$@"
