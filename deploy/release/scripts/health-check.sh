#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "${SCRIPT_DIR}/common.sh"

wait_seconds=0
if [[ "${1:-}" == "--wait" ]]; then
  wait_seconds="${2:-0}"
fi
deadline=$((SECONDS + wait_seconds))

check_once() {
  systemctl is-active --quiet gramsrv-deps.service
  systemctl is-active --quiet gramsrv.service
  systemctl is-active --quiet gramsrv-admin.service
  curl --fail --silent --show-error --max-time 5 http://127.0.0.1:2401/healthz | grep -qx ok
  curl --fail --silent --show-error --output /dev/null --max-time 5 http://127.0.0.1:2600/
  "${INSTALL_ROOT}/current/bin/telesrv" --version | grep -F "$(cat "${INSTALL_ROOT}/current/VERSION")" >/dev/null
  "${INSTALL_ROOT}/current/bin/telesrv-admin" --version | grep -F "$(cat "${INSTALL_ROOT}/current/VERSION")" >/dev/null
  set -a
  source "${CONFIG_ROOT}/deps.env"
  set +a
  schema="$(compose exec -T postgres psql -U "${POSTGRES_USER}" -d "${POSTGRES_DB}" -Atc "SELECT version::text || '|' || dirty::text FROM schema_migrations ORDER BY version DESC LIMIT 1")"
  [[ "${schema}" == "96|false" || "${schema}" == "96|f" ]]
}

until check_once; do
  if (( SECONDS >= deadline )); then
    echo "TZ gramsrv health check failed." >&2
    exit 1
  fi
  sleep 2
done

echo "TZ gramsrv healthy: version=$(cat "${INSTALL_ROOT}/current/VERSION") schema=96|false"
