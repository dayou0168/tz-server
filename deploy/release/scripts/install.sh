#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "${SCRIPT_DIR}/common.sh"

server_name=""
advertise_ip=""
start_services=true
seed_archive=""
install_dependencies=true

while [[ $# -gt 0 ]]; do
  case "$1" in
    --server-name) server_name="${2:-}"; shift 2 ;;
    --advertise-ip) advertise_ip="${2:-}"; shift 2 ;;
    --seed-archive) seed_archive="${2:-}"; shift 2 ;;
    --no-start) start_services=false; shift ;;
    --no-install-dependencies) install_dependencies=false; shift ;;
    *) echo "Unknown argument: $1" >&2; exit 2 ;;
  esac
done

require_root
if [[ "${install_dependencies}" == true ]] && \
   { ! command -v docker >/dev/null 2>&1 || ! docker compose version >/dev/null 2>&1 || \
     ! command -v nginx >/dev/null 2>&1 || ! command -v ffmpeg >/dev/null 2>&1 || ! command -v curl >/dev/null 2>&1; }; then
  "${SCRIPT_DIR}/bootstrap-ubuntu.sh"
fi
for command_name in openssl install sed awk docker systemctl; do
  require_command "${command_name}"
done
docker compose version >/dev/null

if [[ -L "${INSTALL_ROOT}/current" || -e "${INSTALL_ROOT}/current" ]]; then
  echo "${INSTALL_ROOT}/current already exists; use upgrade.sh." >&2
  exit 1
fi
if [[ ! "${server_name}" =~ ^[A-Za-z0-9.-]+$ ]]; then
  echo "--server-name must be a DNS name." >&2
  exit 2
fi
if [[ ! "${advertise_ip}" =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]]; then
  echo "--advertise-ip must be an IPv4 address." >&2
  exit 2
fi

if ! getent group gramsrv >/dev/null; then
  groupadd --system gramsrv
fi
if ! id gramsrv >/dev/null 2>&1; then
  useradd --system --gid gramsrv --home-dir "${STATE_ROOT}" --shell /usr/sbin/nologin gramsrv
fi
install -d -m 0755 "${INSTALL_ROOT}" "${INSTALL_ROOT}/deps" "${CONFIG_ROOT}"
install -d -o gramsrv -g gramsrv -m 0750 "${STATE_ROOT}" "${STATE_ROOT}/blobs" "${STATE_ROOT}/maptiles"

postgres_password="$(random_hex 24)"
redis_password="$(random_hex 24)"
admin_api_token="$(random_hex 32)"
admin_ui_password="$(random_hex 18)"
admin_session_key="$(random_hex 32)"
turn_secret="$(random_hex 32)"
dev_auth_code="$(printf '%05d' "$((16#$(random_hex 3) % 100000))")"

sed \
  -e "s/__POSTGRES_PASSWORD__/${postgres_password}/g" \
  -e "s/__REDIS_PASSWORD__/${redis_password}/g" \
  "${PACKAGE_ROOT}/config/deps.env.example" >"${CONFIG_ROOT}/deps.env"
sed \
  -e "s/__SERVER_NAME__/${server_name}/g" \
  -e "s/__ADVERTISE_IP__/${advertise_ip}/g" \
  -e "s/__POSTGRES_PASSWORD__/${postgres_password}/g" \
  -e "s/__REDIS_PASSWORD__/${redis_password}/g" \
  -e "s/__ADMIN_API_TOKEN__/${admin_api_token}/g" \
  -e "s/__ADMIN_UI_PASSWORD__/${admin_ui_password}/g" \
  -e "s/__ADMIN_SESSION_KEY__/${admin_session_key}/g" \
  -e "s/__TURN_SECRET__/${turn_secret}/g" \
  -e "s/__DEV_AUTH_CODE__/${dev_auth_code}/g" \
  "${PACKAGE_ROOT}/config/gramsrv.env.example" >"${CONFIG_ROOT}/gramsrv.env"
chown root:root "${CONFIG_ROOT}/deps.env"
chmod 0600 "${CONFIG_ROOT}/deps.env"
chown root:gramsrv "${CONFIG_ROOT}/gramsrv.env"
chmod 0640 "${CONFIG_ROOT}/gramsrv.env"

install -m 0644 "${PACKAGE_ROOT}/deploy/docker-compose.yml" "${INSTALL_ROOT}/deps/docker-compose.yml"
target="$(install_release_tree)"
switch_current "${target}"
install_units
if [[ -n "${seed_archive}" ]]; then
  "${INSTALL_ROOT}/current/deploy/scripts/install-seed.sh" "${seed_archive}"
fi

if command -v nginx >/dev/null 2>&1; then
  sed "s/__SERVER_NAME__/${server_name}/g" "${PACKAGE_ROOT}/deploy/nginx/gramsrv.conf" >/etc/nginx/sites-available/gramsrv.conf
  ln -sfn /etc/nginx/sites-available/gramsrv.conf /etc/nginx/sites-enabled/gramsrv.conf
  nginx -t
fi

if [[ "${start_services}" == true ]]; then
  systemctl enable --now gramsrv-deps.service
  systemctl enable --now gramsrv.service gramsrv-admin.service
  if command -v nginx >/dev/null 2>&1; then
    systemctl enable --now nginx
    systemctl reload nginx
  fi
  "${INSTALL_ROOT}/current/deploy/scripts/health-check.sh" --wait 180
fi

echo "Installed TZ gramsrv $(release_version) at ${target}."
echo "Runtime credentials are stored only in ${CONFIG_ROOT}."
