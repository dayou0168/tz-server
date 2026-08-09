#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
COMPOSE_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
BACKUP_ROOT="${1:-${COMPOSE_ROOT}/backups}"

if [[ -L "${BACKUP_ROOT}" ]]; then
  echo "Refusing to use a symlinked backup directory: ${BACKUP_ROOT}" >&2
  exit 1
fi
install -d -m 0700 "${BACKUP_ROOT}"
BACKUP_ROOT="$(cd "${BACKUP_ROOT}" && pwd)"
timestamp="$(date -u +%Y%m%dT%H%M%SZ)"
work="${BACKUP_ROOT}/.tz-backup-${timestamp}.work"
archive="${BACKUP_ROOT}/tz-gramsrv-${timestamp}.tar.gz"
[[ ! -e "${work}" && ! -L "${work}" && ! -e "${archive}" && ! -L "${archive}" ]] || {
  echo "Backup target already exists or is a symlink." >&2
  exit 1
}
install -d -m 0700 "${work}"
cleanup() {
  if [[ -d "${work}" && ! -L "${work}" && "${work}" == "${BACKUP_ROOT}/.tz-backup-"* ]]; then
    rm -rf -- "${work}"
  fi
}
trap cleanup EXIT

cd "${COMPOSE_ROOT}"
docker compose exec -T postgres pg_dump -U gramsrv -d gramsrv --format=custom >"${work}/postgres.dump"
docker compose exec -T redis sh -ec 'redis-cli -a "$REDIS_PASSWORD" --no-auth-warning SAVE >/dev/null; tar -C /data -czf - .' >"${work}/redis-data.tar.gz"
tar -C "${COMPOSE_ROOT}" -czf "${work}/state.tar.gz" state
install -m 0600 .env "${work}/runtime.env"
install -m 0600 secrets/server_rsa.pem "${work}/server_rsa.pem"
install -m 0644 secrets/server_rsa.pub "${work}/server_rsa.pub"
(cd "${work}" && sha256sum postgres.dump redis-data.tar.gz state.tar.gz runtime.env server_rsa.pem server_rsa.pub >SHA256SUMS)
tar -C "${work}" -czf "${archive}" .
chmod 0600 "${archive}"
cleanup
trap - EXIT

echo "Sensitive disaster-recovery backup created: ${archive}"
echo "Move it to encrypted off-server storage."
