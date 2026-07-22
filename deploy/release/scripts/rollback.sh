#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "${SCRIPT_DIR}/common.sh"

backup=""
restore_database=false
while [[ $# -gt 0 ]]; do
  case "$1" in
    --backup) backup="${2:-}"; shift 2 ;;
    --restore-database) restore_database=true; shift ;;
    *) echo "Unknown argument: $1" >&2; exit 2 ;;
  esac
done

require_root
if [[ -z "${backup}" ]]; then
  backup="$(find "${INSTALL_ROOT}/backups" -mindepth 1 -maxdepth 1 -type d -print | sort | tail -n1)"
fi
if [[ -z "${backup}" || ! -f "${backup}/previous-target" ]]; then
  echo "Rollback backup not found." >&2
  exit 1
fi
previous_target="$(cat "${backup}/previous-target")"
if [[ ! -x "${previous_target}/bin/telesrv" ]]; then
  echo "Previous release is unavailable: ${previous_target}" >&2
  exit 1
fi

if [[ "${restore_database}" == true ]]; then
  if [[ ! -s "${backup}/gramsrv.dump" ]]; then
    echo "Database dump is unavailable: ${backup}/gramsrv.dump" >&2
    exit 1
  fi
  systemctl stop gramsrv-admin.service gramsrv.service
  set -a
  source "${CONFIG_ROOT}/deps.env"
  set +a
  compose exec -T postgres pg_restore --clean --if-exists -U "${POSTGRES_USER}" -d "${POSTGRES_DB}" <"${backup}/gramsrv.dump"
fi

switch_current "${previous_target}"
systemctl restart gramsrv.service gramsrv-admin.service
"${INSTALL_ROOT}/current/deploy/scripts/health-check.sh" --wait 180
echo "Rolled back to ${previous_target}."
