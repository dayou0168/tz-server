#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
COMPOSE_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${COMPOSE_ROOT}"

[[ -f .env ]] || { echo "Missing ${COMPOSE_ROOT}/.env" >&2; exit 1; }
set -a
source ./.env
set +a

docker compose ps
docker compose ps --status running --services | grep -qx postgres
docker compose ps --status running --services | grep -qx redis
docker compose ps --status running --services | grep -qx gramsrv
docker compose ps --status running --services | grep -qx gramsrv-admin
curl --fail --silent --show-error --max-time 5 http://127.0.0.1:2401/healthz | grep -qx ok
curl --fail --silent --show-error --output /dev/null --max-time 5 http://127.0.0.1:2600/

schema="$(docker compose exec -T postgres psql -U gramsrv -d gramsrv -Atc \
  "SELECT version::text || '|' || dirty::text FROM schema_migrations ORDER BY version DESC LIMIT 1")"
[[ "${schema}" == "96|false" || "${schema}" == "96|f" ]] || {
  echo "Unexpected schema state: ${schema}" >&2
  exit 1
}

fingerprint="${TZ_EXPECTED_RSA_FINGERPRINT:--7301018008593768652}"
docker compose logs --no-color gramsrv | grep -F "rsa_fingerprint" | grep -Fq "${fingerprint}" || {
  echo "Expected RSA fingerprint was not found in gramsrv logs: ${fingerprint}" >&2
  exit 1
}

echo "TZ Compose healthy: schema=${schema} rsa_fingerprint=${fingerprint}"
