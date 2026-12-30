#!/bin/sh
# Writes a .env for the development and test stack (compose.yaml) to
# stdout, with fresh random secrets: no secret is ever committed.
#
#   sh scripts/dev-env.sh > .env
#
# The ports can be chosen, so several stacks can share a host:
#
#   API_PORT=18161 AUTHENTIK_PORT=19161 MAILPIT_PORT=18261 DB_PORT=55461 sh scripts/dev-env.sh
set -eu

secret() { head -c 64 /dev/urandom | base64 | tr -d '/+=\n' | cut -c1-"$1"; }

api=${API_PORT:-8080}
ak=${AUTHENTIK_PORT:-9000}
cat <<EOF
# Made-up settings for a throwaway development or test stack, written by
# scripts/dev-env.sh. Never use them for a deployment.
API_PORT=$api
AUTHENTIK_PORT=$ak
MAILPIT_PORT=${MAILPIT_PORT:-8025}
DB_PORT=${DB_PORT:-5432}
APP_URL=http://localhost:$api
AUTHENTIK_URL=http://localhost:$ak
POSTGRES_PASSWORD=$(secret 32)
AUTHENTIK_DB_PASSWORD=$(secret 32)
AUTHENTIK_SECRET_KEY=$(secret 60)
AUTHENTIK_ADMIN_EMAIL=akadmin@example.test
AUTHENTIK_ADMIN_PASSWORD=$(secret 24)
OIDC_CLIENT_SECRET=$(secret 60)
AUTHENTIK_API_TOKEN=$(secret 60)
METRICS_TOKEN=$(secret 40)
# The backup folder's files are this user's, so the tests can read them.
BACKUP_UID=$(id -u)
BACKUP_GID=$(id -g)
LISTENER_SIGNUP=${LISTENER_SIGNUP:-true}
INITIAL_ADMIN_EMAIL=${INITIAL_ADMIN_EMAIL:-owner-$(secret 8 | tr 'A-Z' 'a-z')@example.test}
# The test stack raises the heavy-use limits (SPEC.md section 6.11): its
# tests all come from one address. Remove these to try the defaults.
LIMIT_REQUESTS=${LIMIT_REQUESTS:-100000}
LIMIT_PLAYBACK=${LIMIT_PLAYBACK:-100000}
LIMIT_LIVE_PER_CLIENT=${LIMIT_LIVE_PER_CLIENT:-100000}
LIMIT_LIVE_TOTAL=${LIMIT_LIVE_TOTAL:-100000}
LIMIT_ZIPS_PER_CLIENT=${LIMIT_ZIPS_PER_CLIENT:-100000}
LIMIT_ZIPS_TOTAL=${LIMIT_ZIPS_TOTAL:-100000}
LIMIT_STREAMS_PER_CLIENT=${LIMIT_STREAMS_PER_CLIENT:-100000}
LIMIT_STREAMS_TOTAL=${LIMIT_STREAMS_TOTAL:-100000}
LIMIT_ZIP_SPEED=${LIMIT_ZIP_SPEED:-100000}
LIMIT_ZIP_SPEED_TOTAL=${LIMIT_ZIP_SPEED_TOTAL:-100000}
EOF
