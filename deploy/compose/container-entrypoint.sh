#!/bin/sh
set -eu

load_secret() {
  variable="$1"
  file_variable="${variable}_FILE"
  eval "file_path=\${${file_variable}:-}"
  eval "current_value=\${${variable}:-}"
  if [ -z "${current_value}" ] && [ -n "${file_path}" ]; then
    [ -f "${file_path}" ] && [ -r "${file_path}" ] || {
      echo "Secret file for ${variable} is unavailable: ${file_path}" >&2
      exit 1
    }
    value="$(cat "${file_path}")"
    [ -n "${value}" ] || { echo "Secret file for ${variable} is empty." >&2; exit 1; }
    export "${variable}=${value}"
  fi
}

load_secret TELESRV_POSTGRES_PASSWORD
load_secret TELESRV_REDIS_PASSWORD
load_secret TELESRV_ADMIN_API_TOKEN
load_secret TELESRV_ADMIN_UI_PASSWORD
load_secret TELESRV_ADMIN_SESSION_KEY
load_secret TELESRV_TURN_SECRET
load_secret TELESRV_DEV_AUTH_CODE

if [ -z "${TELESRV_POSTGRES_DSN:-}" ]; then
  : "${TELESRV_POSTGRES_PASSWORD:?PostgreSQL password is required}"
  postgres_addr="${TELESRV_POSTGRES_ADDR:-127.0.0.1:15432}"
  export TELESRV_POSTGRES_DSN="postgres://gramsrv:${TELESRV_POSTGRES_PASSWORD}@${postgres_addr}/gramsrv?sslmode=disable"
fi

exec "$@"
