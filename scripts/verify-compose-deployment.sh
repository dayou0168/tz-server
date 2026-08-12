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
grep -Fq './state/official-gifts:/var/lib/gramsrv/official-gifts:ro' "${compose_source}"

baota_source="${COMPOSE_ROOT}/baota-compose.yml"
grep -Fq '/www/docker/tz-server/server_rsa.pem:/config/server_rsa.pem:ro' "${baota_source}"
grep -Fq 'network_mode: host' "${baota_source}"
grep -Fq 'PUBLIC_HOST: "tg.tianze8.cc"' "${baota_source}"
grep -Fq 'PUBLIC_APP_SCHEME: "tz"' "${baota_source}"
grep -Fq 'PUBLIC_APP_NAME: "TZ"' "${baota_source}"
grep -Fq 'BRAND_PRODUCT_USERNAME: "tianze"' "${baota_source}"
grep -Fq 'ADMIN_PASSWORD: "替换为管理后台密码"' "${baota_source}"
grep -Fq 'tz_server_data:/var/lib/tz-server' "${baota_source}"
test "$(grep -c '^    image:' "${baota_source}")" -eq 1

grep -Fq 'USER 10001:10001' "${COMPOSE_ROOT}/Dockerfile"
! grep -Eq 'COPY .*\.(pem|key)' "${COMPOSE_ROOT}/Dockerfile"
bash -n "${COMPOSE_ROOT}/all-in-one-entrypoint.sh"
grep -Fq 'export TELESRV_PUBLIC_BASE_URL="https://${PUBLIC_HOST}"' "${COMPOSE_ROOT}/all-in-one-entrypoint.sh"
grep -Fq 'export TELESRV_PUBLIC_APP_SCHEME="${PUBLIC_APP_SCHEME}"' "${COMPOSE_ROOT}/all-in-one-entrypoint.sh"
grep -Fq 'export TELESRV_BRAND_PRODUCT_NAME="${PUBLIC_APP_NAME}"' "${COMPOSE_ROOT}/all-in-one-entrypoint.sh"
grep -Fq 'export TELESRV_BRAND_IOS_APP_NAME="${PUBLIC_APP_NAME} iOS"' "${COMPOSE_ROOT}/all-in-one-entrypoint.sh"
grep -Fq 'export TELESRV_OFFICIAL_GIFTS_DIR="${data_dir}/official-gifts"' "${COMPOSE_ROOT}/all-in-one-entrypoint.sh"
grep -Fq '/out/giftfetch' "${COMPOSE_ROOT}/Dockerfile"

echo "TZ production Compose static verification passed."
