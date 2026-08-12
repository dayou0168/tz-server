#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
COMPOSE_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
REPO_ROOT="$(cd "${COMPOSE_ROOT}/../.." && pwd)"
STATE_ROOT="${COMPOSE_ROOT}/state"
SECRETS_ROOT="${COMPOSE_ROOT}/secrets"
ENV_FILE="${COMPOSE_ROOT}/.env"

advertise_ip=""
public_host=""
rsa_key=""
seed_archive="${REPO_ROOT}/release-inputs/gramsrv-official-seed-$(tr -d '\r\n' <"${REPO_ROOT}/VERSION").tar.gz"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --advertise-ip) advertise_ip="${2:-}"; shift 2 ;;
    --public-host) public_host="${2:-}"; shift 2 ;;
    --rsa-key) rsa_key="${2:-}"; shift 2 ;;
    --seed-archive) seed_archive="${2:-}"; shift 2 ;;
    *) echo "Unknown argument: $1" >&2; exit 2 ;;
  esac
done

[[ "${EUID}" -eq 0 ]] || { echo "Run this script as root." >&2; exit 1; }
for command_name in docker openssl sha256sum tar install sed awk grep; do
  command -v "${command_name}" >/dev/null 2>&1 || {
    echo "Required command not found: ${command_name}" >&2
    exit 1
  }
done
docker compose version >/dev/null
[[ "${advertise_ip}" =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]] || {
  echo "--advertise-ip must be a public IPv4 address." >&2
  exit 2
}
[[ "${public_host}" =~ ^[A-Za-z0-9.-]+$ ]] || {
  echo "--public-host must be a DNS name." >&2
  exit 2
}
[[ -f "${rsa_key}" && ! -L "${rsa_key}" ]] || {
  echo "--rsa-key must point to a regular private-key file." >&2
  exit 2
}
[[ -f "${seed_archive}" && ! -L "${seed_archive}" ]] || {
  echo "Seed archive not found: ${seed_archive}" >&2
  exit 2
}
openssl rsa -in "${rsa_key}" -check -noout >/dev/null

for managed_path in "${STATE_ROOT}" "${SECRETS_ROOT}"; do
  if [[ -L "${managed_path}" ]]; then
    echo "Refusing to use symlinked managed path: ${managed_path}" >&2
    exit 1
  fi
done
install -d -m 0750 "${STATE_ROOT}" "${SECRETS_ROOT}"

target_key="${SECRETS_ROOT}/server_rsa.pem"
if [[ -e "${target_key}" ]]; then
  [[ -f "${target_key}" && ! -L "${target_key}" ]] || {
    echo "Existing RSA target is not a regular file: ${target_key}" >&2
    exit 1
  }
  source_hash="$(sha256sum "${rsa_key}" | awk '{print $1}')"
  target_hash="$(sha256sum "${target_key}" | awk '{print $1}')"
  [[ "${source_hash}" == "${target_hash}" ]] || {
    echo "A different RSA private key already exists; refusing to overwrite it." >&2
    exit 1
  }
else
  install -o 10001 -g 10001 -m 0400 "${rsa_key}" "${target_key}"
fi
target_public_key="${SECRETS_ROOT}/server_rsa.pub"
if [[ -L "${target_public_key}" ]]; then
  echo "Refusing to overwrite a symlinked RSA public-key target: ${target_public_key}" >&2
  exit 1
fi
openssl rsa -in "${target_key}" -RSAPublicKey_out -out "${target_public_key}" >/dev/null 2>&1
chown 10001:10001 "${target_key}" "${target_public_key}"
chmod 0400 "${target_key}"
chmod 0644 "${target_public_key}"

lock_file="${REPO_ROOT}/release-inputs/gramsrv-official-seed-$(tr -d '\r\n' <"${REPO_ROOT}/VERSION").lock"
[[ -f "${lock_file}" ]] || { echo "Seed lock not found: ${lock_file}" >&2; exit 1; }
expected_size="$(awk -F= '$1 == "size" {print $2}' "${lock_file}")"
expected_hash="$(awk -F= '$1 == "package_sha256" {print $2}' "${lock_file}")"
expected_manifest_hash="$(awk -F= '$1 == "manifest_sha256" {print $2}' "${lock_file}")"
expected_entries="$(awk -F= '$1 == "manifest_entries" {print $2}' "${lock_file}")"
actual_size="$(stat -c '%s' "${seed_archive}")"
actual_hash="$(sha256sum "${seed_archive}" | awk '{print $1}')"
[[ "${actual_size}" == "${expected_size}" && "${actual_hash}" == "${expected_hash}" ]] || {
  echo "Seed archive does not match the release lock." >&2
  exit 1
}
if tar -tzf "${seed_archive}" | grep -E '(^/|(^|/)\.\.(/|$))' >/dev/null; then
  echo "Seed archive contains an unsafe path." >&2
  exit 1
fi

sticker_target="${STATE_ROOT}/sticker-seed"
if [[ -L "${sticker_target}" ]]; then
  echo "Refusing to use a symlinked sticker seed: ${sticker_target}" >&2
  exit 1
fi
if [[ ! -e "${sticker_target}" ]]; then
  work="$(mktemp -d "${STATE_ROOT}/.seed.XXXXXXXX")"
  cleanup() {
    if [[ -n "${work:-}" && -d "${work}" && ! -L "${work}" && "${work}" == "${STATE_ROOT}/.seed."* ]]; then
      rm -rf -- "${work}"
    fi
  }
  trap cleanup EXIT
  tar -xzf "${seed_archive}" -C "${work}"
  seed_root="${work}/sticker-seed"
  [[ -f "${seed_root}/SHA256SUMS" && ! -L "${seed_root}/SHA256SUMS" ]]
  [[ "$(wc -l <"${seed_root}/SHA256SUMS" | tr -d ' ')" == "${expected_entries}" ]]
  [[ "$(sha256sum "${seed_root}/SHA256SUMS" | awk '{print $1}')" == "${expected_manifest_hash}" ]]
  (cd "${seed_root}" && sha256sum -c --quiet SHA256SUMS)
  chown -R 10001:10001 "${seed_root}"
  mv "${seed_root}" "${sticker_target}"
  cleanup
  trap - EXIT
elif [[ ! -f "${sticker_target}/SHA256SUMS" || -L "${sticker_target}" ]]; then
  echo "Existing sticker seed is incomplete or unsafe: ${sticker_target}" >&2
  exit 1
fi
[[ "$(wc -l <"${sticker_target}/SHA256SUMS" | tr -d ' ')" == "${expected_entries}" ]]
[[ "$(sha256sum "${sticker_target}/SHA256SUMS" | awk '{print $1}')" == "${expected_manifest_hash}" ]]
(cd "${sticker_target}" && sha256sum -c --quiet SHA256SUMS)

for state_dir in blobs maptiles livestream official-gifts; do
  if [[ -L "${STATE_ROOT}/${state_dir}" ]]; then
    echo "Refusing to use symlinked state directory: ${STATE_ROOT}/${state_dir}" >&2
    exit 1
  fi
  install -d -o 10001 -g 10001 -m 0750 "${STATE_ROOT}/${state_dir}"
done

if [[ -e "${ENV_FILE}" ]]; then
  echo "${ENV_FILE} already exists; refusing to overwrite runtime credentials." >&2
else
  postgres_password="$(openssl rand -hex 24)"
  redis_password="$(openssl rand -hex 24)"
  admin_api_token="$(openssl rand -hex 32)"
  admin_ui_password="$(openssl rand -hex 18)"
  admin_session_key="$(openssl rand -hex 32)"
  turn_secret="$(openssl rand -hex 32)"
  dev_auth_code="$(printf '%05d' "$((16#$(openssl rand -hex 3) % 100000))")"
  sed \
    -e "s|^TZ_PUBLIC_HOST=.*|TZ_PUBLIC_HOST=${public_host}|" \
    -e "s|^TZ_ADVERTISE_IP=.*|TZ_ADVERTISE_IP=${advertise_ip}|" \
    -e "s|^TZ_POSTGRES_PASSWORD=.*|TZ_POSTGRES_PASSWORD=${postgres_password}|" \
    -e "s|^TZ_REDIS_PASSWORD=.*|TZ_REDIS_PASSWORD=${redis_password}|" \
    -e "s|^TZ_ADMIN_API_TOKEN=.*|TZ_ADMIN_API_TOKEN=${admin_api_token}|" \
    -e "s|^TZ_ADMIN_UI_PASSWORD=.*|TZ_ADMIN_UI_PASSWORD=${admin_ui_password}|" \
    -e "s|^TZ_ADMIN_SESSION_KEY=.*|TZ_ADMIN_SESSION_KEY=${admin_session_key}|" \
    -e "s|^TZ_TURN_SECRET=.*|TZ_TURN_SECRET=${turn_secret}|" \
    -e "s|^TZ_DEV_AUTH_CODE=.*|TZ_DEV_AUTH_CODE=${dev_auth_code}|" \
    "${COMPOSE_ROOT}/.env.example" >"${ENV_FILE}"
  chmod 0600 "${ENV_FILE}"
fi

echo "Host preparation complete."
echo "Review ${ENV_FILE}, then run: docker compose -f ${COMPOSE_ROOT}/docker-compose.yml pull && docker compose -f ${COMPOSE_ROOT}/docker-compose.yml up -d"
