#!/usr/bin/env bash
#
# Prepare the local Mattermost for the acceptance suite: wait for it to come
# up, create the first account — which Mattermost makes a system administrator
# because it is the first — and issue it a personal access token.
#
# Writes the credentials to .env, so `make testacc` picks them up with no
# further ceremony. Safe to run again: it reuses the account if it is there.

set -euo pipefail

PORT="${MATTERMOST_PORT:-8065}"
MAILPIT_PORT="${MAILPIT_PORT:-8025}"
URL="http://localhost:${PORT}"
ADMIN_USER="${MATTERMOST_ADMIN_USERNAME:-tfadmin}"
ADMIN_PASS="${MATTERMOST_ADMIN_PASSWORD:-Terraform-acceptance-1!}"
ADMIN_MAIL="${MATTERMOST_ADMIN_EMAIL:-tfadmin@example.com}"
ENV_FILE="${ENV_FILE:-.env}"

say() { printf '  %s\n' "$*"; }

say "waiting for ${URL} to answer"
for _ in $(seq 1 120); do
  if curl -fsS --max-time 3 "${URL}/api/v4/system/ping" >/dev/null 2>&1; then
    break
  fi
  sleep 2
done

if ! curl -fsS --max-time 3 "${URL}/api/v4/system/ping" >/dev/null 2>&1; then
  echo "mattermost did not come up at ${URL}" >&2
  exit 1
fi

version=$(curl -fsS -D- -o /dev/null "${URL}/api/v4/system/ping" \
  | tr -d '\r' | awk -F': ' '/^[Xx]-[Vv]ersion-[Ii]d/ {print $2}' | cut -d. -f1-3)
say "mattermost ${version:-unknown} is up"

# The first account created on an empty server is made a system administrator.
# A second run finds it already there, which is not an error.
curl -fsS -X POST "${URL}/api/v4/users" \
  -H 'Content-Type: application/json' \
  -d "{\"email\":\"${ADMIN_MAIL}\",\"username\":\"${ADMIN_USER}\",\"password\":\"${ADMIN_PASS}\"}" \
  >/dev/null 2>&1 && say "created the administrator ${ADMIN_USER}" \
  || say "administrator ${ADMIN_USER} already exists"

session=$(curl -fsS -D- -o /dev/null -X POST "${URL}/api/v4/users/login" \
  -H 'Content-Type: application/json' \
  -d "{\"login_id\":\"${ADMIN_USER}\",\"password\":\"${ADMIN_PASS}\"}" \
  | tr -d '\r' | awk -F': ' '/^[Tt]oken/ {print $2}')

if [ -z "${session}" ]; then
  echo "could not log in as ${ADMIN_USER}" >&2
  exit 1
fi

user_id=$(curl -fsS "${URL}/api/v4/users/me" -H "Authorization: Bearer ${session}" \
  | sed -n 's/.*"id":"\([a-z0-9]\{26\}\)".*/\1/p')

# A personal access token outlives the session, so the suite is not racing an
# expiry. Issuing one needs the role, which a fresh administrator lacks.
curl -fsS -X PUT "${URL}/api/v4/users/${user_id}/roles" \
  -H "Authorization: Bearer ${session}" -H 'Content-Type: application/json' \
  -d '{"roles":"system_admin system_user system_user_access_token"}' >/dev/null

token=$(curl -fsS -X POST "${URL}/api/v4/users/${user_id}/tokens" \
  -H "Authorization: Bearer ${session}" -H 'Content-Type: application/json' \
  -d '{"description":"terraform-provider-mattermost acceptance suite"}' \
  | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')

if [ -z "${token}" ]; then
  echo "could not issue a personal access token" >&2
  exit 1
fi

say "issued a personal access token"

# Answering /system/ping is not the same as being ready. Mattermost runs its
# advanced-permissions migration in the background after a first start, and
# until that finishes the channel moderation endpoints answer 501
# "required migrations have not yet completed". Waiting for it here keeps that
# from looking like a provider fault the first time the suite runs.
say "waiting for the permissions migration"

probe_team=$(curl -fsS -X POST "${URL}/api/v4/teams" \
  -H "Authorization: Bearer ${token}" -H 'Content-Type: application/json' \
  -d '{"name":"bootstrap-probe","display_name":"Bootstrap probe","type":"O"}' \
  | sed -n 's/.*"id":"\([a-z0-9]\{26\}\)".*/\1/p')

probe_channel=$(curl -fsS -X POST "${URL}/api/v4/channels" \
  -H "Authorization: Bearer ${token}" -H 'Content-Type: application/json' \
  -d "{\"team_id\":\"${probe_team}\",\"name\":\"bootstrap-probe\",\"display_name\":\"Bootstrap probe\",\"type\":\"O\"}" \
  | sed -n 's/.*"id":"\([a-z0-9]\{26\}\)".*/\1/p')

# Reading the moderations does not go through the scheme code that checks the
# migration, so it answers happily while a write still refuses. The probe has
# to be a write: this one sets a permission to the value it already has.
migrated=no
for _ in $(seq 1 90); do
  if curl -fsS -X PUT "${URL}/api/v4/channels/${probe_channel}/moderations/patch" \
       -H "Authorization: Bearer ${token}" -H 'Content-Type: application/json' \
       -d '[{"name":"create_post","roles":{"members":true}}]' >/dev/null 2>&1; then
    migrated=yes
    break
  fi
  sleep 2
done

curl -fsS -X DELETE "${URL}/api/v4/teams/${probe_team}?permanent=true" \
  -H "Authorization: Bearer ${token}" >/dev/null 2>&1 || true

if [ "${migrated}" != "yes" ]; then
  echo "the permissions migration did not finish; channel moderation will fail" >&2
  exit 1
fi

say "the permissions migration is done"

cat > "${ENV_FILE}" <<ENV
# Written by test/bootstrap.sh — a local Mattermost in Docker, not a real
# server. Re-run \`make up\` to recreate it; \`make down\` throws it away.
MATTERMOST_URL=${URL}
MATTERMOST_TOKEN=${token}
MATTERMOST_USERNAME=
MATTERMOST_PASSWORD=
MATTERMOST_MFA_TOKEN=
MATTERMOST_INSECURE=0
MATTERMOST_LICENSE_FILE=${MATTERMOST_LICENSE_FILE:-}
MATTERMOST_PLUGIN_URL=
MATTERMOST_LDAP_GROUP_DN=
# Mailpit catches the mail the server sends, so the guest invitation test can
# read the magic link out of the invitation instead of trusting the 200.
MATTERMOST_MAILBOX_URL=http://localhost:${MAILPIT_PORT}
ENV

say "wrote ${ENV_FILE}"
