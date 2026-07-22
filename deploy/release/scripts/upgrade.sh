#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "${SCRIPT_DIR}/common.sh"

seed_archive=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --seed-archive) seed_archive="${2:-}"; shift 2 ;;
    *) echo "Unknown argument: $1" >&2; exit 2 ;;
  esac
done

require_root
for command_name in install docker systemctl; do
  require_command "${command_name}"
done
if [[ ! -L "${INSTALL_ROOT}/current" ]]; then
  echo "No existing installation found; use install.sh." >&2
  exit 1
fi

previous_target="$(readlink -f "${INSTALL_ROOT}/current")"
backup="${INSTALL_ROOT}/backups/$(date -u +%Y%m%dT%H%M%SZ)-before-$(release_version)"
install -d -m 0700 "${backup}"
printf '%s\n' "${previous_target}" >"${backup}/previous-target"
cp -a "${CONFIG_ROOT}/gramsrv.env" "${CONFIG_ROOT}/deps.env" "${backup}/"

set -a
source "${CONFIG_ROOT}/deps.env"
set +a
compose exec -T postgres pg_dump -U "${POSTGRES_USER}" -d "${POSTGRES_DB}" -Fc >"${backup}/gramsrv.dump"

target="$(install_release_tree)"
switch_current "${target}"
install -m 0644 "${PACKAGE_ROOT}/deploy/docker-compose.yml" "${INSTALL_ROOT}/deps/docker-compose.yml"
install_units
if [[ -n "${seed_archive}" ]]; then
  "${INSTALL_ROOT}/current/deploy/scripts/install-seed.sh" "${seed_archive}"
fi

if ! systemctl restart gramsrv-deps.service gramsrv.service gramsrv-admin.service || \
   ! "${INSTALL_ROOT}/current/deploy/scripts/health-check.sh" --wait 180; then
  echo "Upgrade failed; restoring the previous release pointer." >&2
  switch_current "${previous_target}"
  systemctl restart gramsrv.service gramsrv-admin.service || true
  echo "Database backup retained at ${backup}; schema changes were not reversed automatically." >&2
  exit 1
fi

echo "Upgraded TZ gramsrv to $(release_version). Backup: ${backup}"
