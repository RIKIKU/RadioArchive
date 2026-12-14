#!/bin/sh
# Listeners' sign-in (SPEC.md A33, ADR 0009) in a real browser against the
# compose stack: the API's image built from this checkout, its database
# with the test fixture's setup, Authentik with the blueprints, and Mailpit
# catching the sign-up codes. Authentik's own pages are used, as a person
# would. Then the silent sign-in check (R103; ADR 0066): the API again,
# with PAGERARCHIVE_URL set, and web/silent-tests (RA_SILENT=0 skips it),
# which also check that only PagerArchive's users and radio admins are
# admitted there (ADR 0066), as testing/oauthprobe -radio does for the
# app's and the module's tokens.
#
#   sh scripts/ci/e2e-signin.sh [playwright arguments]
#
# Uses .env, or writes one with fresh made-up secrets (scripts/dev-env.sh).
# COMPOSE_PROJECT_NAME and the ports in .env keep it apart from other
# stacks on the host. Runs Playwright with web/'s dependencies, or, with
# RA_PLAYWRIGHT_IMAGE set (CI), in that Playwright image on the host's
# network.
set -eu
cd "$(dirname "$0")/../.."

[ -f .env ] || sh scripts/dev-env.sh > .env
set -a
. ./.env
set +a

# wait_for <seconds> <what> <command...>: every wait is bounded, so what
# never starts fails the run in minutes, naming itself.
wait_for() {
	secs=$1 what=$2
	shift 2
	end=$(($(date +%s) + secs))
	until "$@" >/dev/null 2>&1; do
		[ "$(date +%s)" -lt "$end" ] || { echo "e2e-signin.sh: $what wasn't ready after $secs s" >&2; return 1; }
		sleep 2
	done
}

docker compose up -d --build --wait --wait-timeout 600
# Authentik answers before its blueprints are applied: wait for the radio's
# provider, which they make. (The API holds no Authentik token: saved
# settings are in its own database, ADR 0021.)
wait_for 300 "Authentik's radioarchive provider" \
	curl -fsS "$AUTHENTIK_URL/application/o/radioarchive/.well-known/openid-configuration"
wait_for 120 "the API" curl -fsS "$APP_URL/healthz"
# Authentik's first pages after a start are slow; load them once first.
for flow in radioarchive-authentication radioarchive-signup; do
	curl -fsS -o /dev/null "$AUTHENTIK_URL/if/flow/$flow/" || true
	curl -fsS -o /dev/null "$AUTHENTIK_URL/api/v3/flows/executor/$flow/?query=" || true
done

# The test fixture's setup, once the API has migrated the database.
go run ./testing/webfixture "postgres://radioarchive:$POSTGRES_PASSWORD@127.0.0.1:$DB_PORT/radioarchive?sslmode=disable"

# The accounts service account (ADR 0033): the blueprint made it, with the
# stack's AUTHENTIK_API_TOKEN as its key, a service account in no superuser
# group; the API's old account, group, role and token stay removed. Its
# group has two roles (amended 2026-12-14): viewing and changing users, and,
# this being the radio's own Authentik, deleting them; the earlier single
# role is gone.
wait_for 120 "the accounts service account's token" \
	curl -fsS -H "Authorization: Bearer $AUTHENTIK_API_TOKEN" "$AUTHENTIK_URL/api/v3/core/users/?username=radioarchive-accounts"
docker compose exec -T authentik-server ak shell -c "
from authentik.core.models import Group, Token, User
from authentik.rbac.models import Role
u = User.objects.get(username='radioarchive-accounts')
assert u.type == 'service_account' and not u.is_superuser, 'the accounts service account'
perms = lambda name: sorted(p.permission.codename for p in Role.objects.get(name=name).rolemodelpermission_set.all())
assert perms('RadioArchive switches users') == ['change_user', 'view_user'], 'the switching role'
assert perms('RadioArchive deletes users') == ['delete_user'], 'the deleting role'
assert sorted(r.name for r in Group.objects.get(name='RadioArchive accounts').roles.all()) == ['RadioArchive deletes users', 'RadioArchive switches users'], 'the group'
assert not Role.objects.filter(name='RadioArchive accounts').exists(), 'the earlier single role'
assert not User.objects.filter(username='radioarchive-api').exists(), 'the old user'
assert not Group.objects.filter(name='RadioArchive API').exists(), 'the old group'
assert not Role.objects.filter(name='RadioArchive API').exists(), 'the old role'
assert not Token.objects.filter(identifier='radioarchive-api').exists(), 'the old token'
print('e2e-signin.sh: the accounts service account is as the blueprint says; the old one is gone')
" 2>/dev/null | grep -F 'e2e-signin.sh:' || { echo "e2e-signin.sh: the accounts service account isn't as the blueprint says" >&2; exit 1; }

# The radio's three providers name the standalone sign-in flow (ADR 0078),
# compose.yaml's RA_AUTHENTICATION_FLOW, not the brand's by default.
docker compose exec -T authentik-server ak shell -c "
from authentik.providers.oauth2.models import OAuth2Provider
for n in ['RadioArchive', 'RadioArchive PowerShell', 'RadioArchive Android']:
    f = OAuth2Provider.objects.get(name=n).authentication_flow
    assert f is not None and f.slug == 'radioarchive-authentication', n + ' names ' + (f.slug if f else 'no flow')
print('e2e-signin.sh: the three providers name radioarchive-authentication')
" 2>/dev/null | grep -F 'e2e-signin.sh:' || { echo "e2e-signin.sh: the radio's providers don't all name radioarchive-authentication" >&2; exit 1; }

# A token of Authentik's own admin, made up afresh for this run, with which
# a test revokes a user's Authentik session, as an Authentik admin would,
# to see back-channel logout end the radio's session too (ADR 0066).
admin_token=$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')
docker compose exec -T authentik-server ak shell -c "
from authentik.core.models import Token, TokenIntents, User
Token.objects.update_or_create(identifier='e2e-signin-admin', defaults={'user': User.objects.get(username='akadmin'),
    'intent': TokenIntents.INTENT_API, 'key': '$admin_token', 'expiring': False})
print('e2e-signin.sh: made the run\'s admin token')
" 2>/dev/null | grep -F 'e2e-signin.sh:' || { echo "e2e-signin.sh: couldn't make the run's admin token" >&2; exit 1; }

# The first admin's address (ADR 0025), which one test signs up with, the
# accounts token, with which a test reads Authentik's own answer about a
# user it disabled, and the run's admin token.
export RA_URL="$APP_URL" RA_AUTHENTIK_URL="$AUTHENTIK_URL" RA_MAILPIT_URL="http://localhost:$MAILPIT_PORT" \
	RA_INITIAL_ADMIN_EMAIL="${INITIAL_ADMIN_EMAIL:-}" RA_AUTHENTIK_API_TOKEN="$AUTHENTIK_API_TOKEN" RA_AUTHENTIK_ADMIN_TOKEN="$admin_token"
# pw <config> [playwright arguments]: Playwright with web/'s dependencies,
# or in RA_PLAYWRIGHT_IMAGE (CI), which installs them once.
pw() {
	cfg=$1
	shift
	if [ -n "${RA_PLAYWRIGHT_IMAGE:-}" ]; then
		docker run --rm --network host --ipc=host -e RA_URL -e RA_AUTHENTIK_URL -e RA_MAILPIT_URL -e RA_INITIAL_ADMIN_EMAIL -e RA_AUTHENTIK_API_TOKEN -e RA_AUTHENTIK_ADMIN_TOKEN -e RA_PA_ADMIN \
			-e RA_SHOTS -e CI -e HOME=/root -v "$PWD/..:/w" -w /w/web "$RA_PLAYWRIGHT_IMAGE" \
			sh -c '[ -f node_modules/.package-lock.json ] || npm ci --no-fund --no-audit; cfg=$1; shift; npx playwright test -c "$cfg" "$@"' sh "$cfg" "$@"
	else
		npx playwright test -c "$cfg" "$@"
	fi
}

# api_token_unlogged: the token is in no line the API logged (ADR 0033).
api_token_unlogged() {
	if docker compose logs api 2>&1 | grep -qF "$AUTHENTIK_API_TOKEN"; then
		echo "e2e-signin.sh: the API's log holds the Authentik API token" >&2
		exit 1
	fi
}

cd web
rc=0
pw playwright.signin.config.ts "$@" || rc=$?
cd ..
api_token_unlogged

# The silent sign-in check (R103; ADR 0066) beside PagerArchive: the API
# again, with PAGERARCHIVE_URL set (a made-up address: the check needs
# only the setting), against the same Authentik. Then back as it was, for
# the steps after this. RA_SILENT=0 skips it.
if [ "${RA_SILENT:-1}" != 0 ]; then
	# Beside PagerArchive, only its users and radio admins (R103, R107; ADR
	# 0066). Made up for this run in Authentik's shell: the group
	# pagerarchive-users, a member, a user outside it, and a radio admin
	# outside it, whose account row says admin, as a promotion leaves it.
	# The tests make more users of their own (makeUser). Only the API is
	# restarted, so Authentik keeps offering sign-up, which the other tests
	# here use; that the radio's own Authentik offers none beside
	# PagerArchive is checked on the blueprint's policies below.
	run=$(head -c 6 /dev/urandom | od -An -tx1 | tr -d ' \n')
	pa_member="pa-member-$run@example.test" pa_other="pa-other-$run@example.test" pa_admin="pa-admin-$run@example.test"
	pw_of() { echo "correct horse ${1%@*} staple"; }
	users=$(docker compose exec -T authentik-server ak shell -c "
import os
from authentik.core.models import Group, User
from authentik.policies.expression.models import ExpressionPolicy
from authentik.policies.types import PolicyRequest
g = Group.objects.get_or_create(name='pagerarchive-users')[0]
for email, member in (('$pa_member', True), ('$pa_other', False), ('$pa_admin', False)):
    u = User.objects.create(username=email, email=email, name='Made Up', path='users/radioarchive', attributes={'email_proven': email})
    u.set_password('correct horse ' + email.split('@')[0] + ' staple')
    u.save()
    if member:
        u.groups.add(g)
    print('e2e-signin.sh: user', email, u.pk)
def signup():
    req = PolicyRequest(User.objects.get(username='akadmin'))
    return [ExpressionPolicy.objects.get(name=n).passes(req).passing for n in ('radioarchive-signup-on', 'radioarchive-signup-off')]
assert signup() == [True, False], 'sign-up is on in the standalone stack'
os.environ['RA_PAGERARCHIVE_URL'] = 'http://pager.example.test'
assert signup() == [False, True], 'sign-up is still on beside PagerArchive'
print('e2e-signin.sh: beside PagerArchive the radio\'s Authentik offers no sign-up, whatever LISTENER_SIGNUP says')
" 2>/dev/null | grep -F 'e2e-signin.sh:') || { echo "e2e-signin.sh: couldn't make the PagerArchive users, or sign-up isn't off beside PagerArchive" >&2; exit 1; }
	echo "$users" | grep -F 'offers no sign-up' || { echo "e2e-signin.sh: sign-up isn't off beside PagerArchive" >&2; exit 1; }
	pk_of() { echo "$users" | awk -v e="$1" '$2 == "user" && $3 == e { print $4 }'; }
	admin_pk=$(pk_of "$pa_admin") other_pk=$(pk_of "$pa_other")
	[ -n "$admin_pk" ] && [ -n "$other_pk" ] || { echo "e2e-signin.sh: no IDs for the PagerArchive users" >&2; exit 1; }
	psql() { docker compose exec -T db psql -v ON_ERROR_STOP=1 -tA -U radioarchive radioarchive -c "$1"; }
	psql "INSERT INTO accounts (issuer, subject, name, email, role, status, first_signed_in_at, last_signed_in_at)
		VALUES ('$AUTHENTIK_URL/application/o/radioarchive/', '$admin_pk', 'Made Up', '$pa_admin', 'admin', 'active', now(), now())" >/dev/null
	export RA_PA_ADMIN="$pa_admin"

	PAGERARCHIVE_URL=http://pager.example.test docker compose up -d --wait --wait-timeout 120 api
	wait_for 120 "the API, beside PagerArchive" curl -fsS "$APP_URL/healthz"
	cd web
	pw playwright.silent.config.ts || rc=$?
	cd ..
	# The app's and the module's tokens, from Authentik itself: a member's
	# app token works, a non-member's two are refused, and the admin's
	# work (testing/oauthprobe -radio).
	probe() { go run ./testing/oauthprobe -authentik "$AUTHENTIK_URL" -email "$2" -password "$(pw_of "$2")" -radio "$APP_URL" -expect-radio "$1" || rc=1; }
	probe member "$pa_member"
	probe non-member "$pa_other"
	probe admin "$pa_admin"
	# Refused, in the browser or with its tokens: no account row.
	if [ "$(psql "SELECT count(*) FROM accounts WHERE subject = '$other_pk'")" != 0 ]; then
		echo "e2e-signin.sh: a refused non-member has an account row" >&2
		rc=1
	fi
	# The setting the API ignores says so; the claim was in every token.
	if ! docker compose logs api 2>&1 | grep -qF 'LISTENER_SIGNUP=true is ignored beside PagerArchive'; then
		echo "e2e-signin.sh: the API didn't warn that LISTENER_SIGNUP is ignored beside PagerArchive" >&2
		rc=1
	fi
	if docker compose logs api 2>&1 | grep -qF 'no pagerarchive_user claim'; then
		echo "e2e-signin.sh: a token had no pagerarchive_user claim: the blueprint's mapping isn't applied" >&2
		rc=1
	fi
	api_token_unlogged
	PAGERARCHIVE_URL= docker compose up -d --wait --wait-timeout 120 api
	wait_for 120 "the API, standalone again" curl -fsS "$APP_URL/healthz"
fi
exit "$rc"
