#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
COMPOSE_ROOT="${REPO_ROOT}/deploy/compose"

for script in "${COMPOSE_ROOT}/scripts/"*.sh; do
  bash -n "${script}"
done
sh -n "${COMPOSE_ROOT}/container-entrypoint.sh"

docker compose \
  --env-file "${COMPOSE_ROOT}/.env.example" \
  -f "${COMPOSE_ROOT}/docker-compose.yml" \
  config --quiet

docker compose \
  -f "${COMPOSE_ROOT}/baota-compose.yml" \
  config --quiet

rendered="$(docker compose \
  --env-file "${COMPOSE_ROOT}/.env.example" \
  -f "${COMPOSE_ROOT}/docker-compose.yml" \
  config)"

grep -Fq 'network_mode: host' <<<"${rendered}"
! grep -Eq '0\.0\.0\.0:(2399|2401|2600|5432|6379|15432|16379)' <<<"${rendered}"

compose_source="${COMPOSE_ROOT}/docker-compose.yml"
grep -Fq 'image: ${TZ_IMAGE_REF:?set TZ_IMAGE_REF in .env}' "${compose_source}"
grep -Fq '127.0.0.1:${TZ_POSTGRES_HOST_PORT:-15432}:5432' "${compose_source}"
grep -Fq '127.0.0.1:${TZ_REDIS_HOST_PORT:-16379}:6379' "${compose_source}"
grep -Fq './secrets/server_rsa.pem:/run/secrets/server_rsa.pem:ro' "${compose_source}"

baota_source="${COMPOSE_ROOT}/baota-compose.yml"
grep -Fq '/www/docker/tz-server/server_rsa.pem:/input/server_rsa.pem:ro' "${baota_source}"
grep -Fq 'TELESRV_ADMIN_UI_PASSWORD_FILE: /run/secrets/admin_ui_password' "${baota_source}"
grep -Fq 'TELESRV_STICKER_SEED_DIR: /var/lib/gramsrv/seed/sticker-seed' "${baota_source}"
grep -Fq 'blob-data:/var/lib/gramsrv/blobs' "${baota_source}"
! grep -Eq '0\.0\.0\.0:(2399|2401|2600|5432|6379|15432|16379)' "${baota_source}"

grep -Fq 'USER 10001:10001' "${COMPOSE_ROOT}/Dockerfile"
! grep -Eq 'COPY .*\.(pem|key)' "${COMPOSE_ROOT}/Dockerfile"

echo "TZ production Compose static verification passed."
