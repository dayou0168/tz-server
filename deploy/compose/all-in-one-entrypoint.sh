#!/bin/bash
set -Eeuo pipefail

data_dir=/var/lib/tz-server
secrets_dir="${data_dir}/secrets"
postgres_dir="${data_dir}/postgres"
redis_dir="${data_dir}/redis"
rsa_source=/config/server_rsa.pem
rsa_target="${secrets_dir}/server_rsa.pem"
firebase_source=/config/firebase-service-account.json
firebase_target="${secrets_dir}/firebase-service-account.json"

: "${SERVER_NAME:=tztg.tianze8.cc}"
: "${PUBLIC_HOST:=${SERVER_NAME}}"
: "${PUBLIC_APP_SCHEME:=tz}"
: "${PUBLIC_APP_NAME:=TZ}"
: "${BRAND_PRODUCT_USERNAME:=tianze}"
: "${ADVERTISE_IP:=107.148.229.136}"
: "${ADMIN_PASSWORD:?ADMIN_PASSWORD is required}"

case "${ADMIN_PASSWORD}" in
  *替换*) echo '请先替换 ADMIN_PASSWORD。' >&2; exit 1 ;;
esac

install -d -m 0755 "${data_dir}"
install -d -o 0 -g 10001 -m 0750 "${secrets_dir}"
install -d -o 10001 -g 10001 -m 0750 \
  "${data_dir}/blobs" "${data_dir}/maptiles" "${data_dir}/livestream" \
  "${data_dir}/official-gifts"
install -d -o postgres -g postgres -m 0700 "${postgres_dir}"
install -d -o redis -g redis -m 0750 "${redis_dir}"

[[ -s "${rsa_source}" ]] || {
  echo "找不到旧 RSA 私钥：${rsa_source}" >&2
  exit 1
}
openssl rsa -in "${rsa_source}" -check -noout >/dev/null

rsa_public_fingerprint() {
  openssl pkey -in "$1" -pubout -outform DER 2>/dev/null |
    openssl dgst -sha256 -r | awk '{print $1}'
}

source_rsa_fingerprint="$(rsa_public_fingerprint "${rsa_source}")"
if [[ -e "${rsa_target}" ]]; then
  openssl rsa -in "${rsa_target}" -check -noout >/dev/null
  target_rsa_fingerprint="$(rsa_public_fingerprint "${rsa_target}")"
  [[ "${source_rsa_fingerprint}" == "${target_rsa_fingerprint}" ]] || {
    echo '挂载的 RSA 私钥与数据卷中的现有私钥不同，已拒绝启动。' >&2
    exit 1
  }
fi

# telesrv parses PKCS#1 only. OpenSSL 3 may create PKCS#8 even when using
# `genrsa`, so normalize the encoding while preserving the exact RSA key.
rsa_temp="$(mktemp "${secrets_dir}/server_rsa.pem.tmp.XXXXXX")"
trap 'rm -f "${rsa_temp:-}"' EXIT
openssl rsa -in "${rsa_source}" -traditional -out "${rsa_temp}" >/dev/null 2>&1
chown 10001:10001 "${rsa_temp}"
chmod 0400 "${rsa_temp}"
mv -f "${rsa_temp}" "${rsa_target}"
trap - EXIT

if [[ -s "${firebase_source}" ]]; then
  install -o 10001 -g 10001 -m 0400 "${firebase_source}" "${firebase_target}"
fi

openssl rsa -in "${rsa_target}" -RSAPublicKey_out \
  -out "${secrets_dir}/server_rsa.pub" >/dev/null 2>&1
chown 10001:10001 "${secrets_dir}/server_rsa.pub"
chmod 0444 "${secrets_dir}/server_rsa.pub"

secret() {
  local name bytes path
  name="$1"
  bytes="$2"
  path="${secrets_dir}/${name}"
  if [[ ! -s "${path}" ]]; then
    openssl rand -hex "${bytes}" >"${path}"
    chmod 0400 "${path}"
  fi
  cat "${path}"
}

postgres_password="$(secret postgres_password 24)"
redis_password="$(secret redis_password 24)"
admin_api_token="$(secret admin_api_token 32)"
admin_session_key="$(secret admin_session_key 32)"
turn_secret="$(secret turn_secret 32)"

pg_bindir="$(dirname "$(find /usr/lib/postgresql -type f -name postgres -print -quit)")"
[[ -x "${pg_bindir}/postgres" ]] || {
  echo '找不到 PostgreSQL 服务端程序。' >&2
  exit 1
}
if [[ ! -s "${postgres_dir}/PG_VERSION" ]]; then
  password_file="$(mktemp)"
  trap 'rm -f "${password_file:-}"' EXIT
  printf '%s\n' "${postgres_password}" >"${password_file}"
  chown postgres:postgres "${password_file}"
  runuser -u postgres -- "${pg_bindir}/initdb" \
    -D "${postgres_dir}" --username=gramsrv --pwfile="${password_file}" \
    --auth-local=trust --auth-host=scram-sha-256 >/dev/null
  runuser -u postgres -- "${pg_bindir}/pg_ctl" -D "${postgres_dir}" \
    -o '-c listen_addresses=127.0.0.1 -p 15432' -w start >/dev/null
  runuser -u postgres -- "${pg_bindir}/createdb" \
    -h /var/run/postgresql -p 15432 -U gramsrv -O gramsrv gramsrv
  runuser -u postgres -- "${pg_bindir}/pg_ctl" -D "${postgres_dir}" -m fast -w stop >/dev/null
  rm -f "${password_file}"
  trap - EXIT
fi

export TELESRV_LISTEN=0.0.0.0:2398
export TELESRV_ADVERTISE_IP="${ADVERTISE_IP}"
export TELESRV_DC=2
export TELESRV_RSA_KEY="${rsa_target}"
if [[ -n "${FIREBASE_PROJECT_ID:-}" ]]; then
  [[ -s "${firebase_target}" ]] || {
    echo "FIREBASE_PROJECT_ID 已配置，但找不到 ${firebase_source}" >&2
    exit 1
  }
  export TELESRV_FIREBASE_PROJECT_ID="${FIREBASE_PROJECT_ID}"
  export TELESRV_FIREBASE_CREDENTIALS_FILE="${firebase_target}"
fi
export TELESRV_POSTGRES_DSN="postgres://gramsrv:${postgres_password}@127.0.0.1:15432/gramsrv?sslmode=disable"
export TELESRV_REDIS_ADDR=127.0.0.1:16379
export TELESRV_REDIS_PASSWORD="${redis_password}"
export TELESRV_ADMIN_API_ADDR=127.0.0.1:2399
export TELESRV_ADMIN_API_TOKEN="${admin_api_token}"
export TELESRV_ADMIN_UI_ADDR=127.0.0.1:2600
export TELESRV_ADMIN_UI_PASSWORD="${ADMIN_PASSWORD}"
export TELESRV_ADMIN_SESSION_KEY="${admin_session_key}"
export TELESRV_PUBLIC_BASE_URL="https://${PUBLIC_HOST}"
export TELESRV_PUBLIC_WEB_BASE_URL="https://${PUBLIC_HOST}"
export TELESRV_PUBLIC_APP_SCHEME="${PUBLIC_APP_SCHEME}"
export TELESRV_PUBLIC_APP_NAME="${PUBLIC_APP_NAME}"
export TELESRV_BRAND_PRODUCT_NAME="${PUBLIC_APP_NAME}"
export TELESRV_BRAND_PRODUCT_USERNAME="${BRAND_PRODUCT_USERNAME}"
export TELESRV_BRAND_DESKTOP_APP_NAME="${PUBLIC_APP_NAME} Desktop"
export TELESRV_BRAND_ANDROID_APP_NAME="${PUBLIC_APP_NAME} Android"
export TELESRV_BRAND_IOS_APP_NAME="${PUBLIC_APP_NAME} iOS"
export TELESRV_BRAND_MACOS_APP_NAME="${PUBLIC_APP_NAME} macOS"
export TELESRV_BRAND_WEB_A_APP_NAME="${PUBLIC_APP_NAME} Web A"
export TELESRV_BRAND_WEB_K_APP_NAME="${PUBLIC_APP_NAME} Web K"
export TELESRV_BRAND_PREMIUM_NAME="${PUBLIC_APP_NAME} Premium"
export TELESRV_BRAND_STARS_NAME="${PUBLIC_APP_NAME} Stars"
export TELESRV_PUBLIC_LINK_WEB_ADDR=127.0.0.1:2401
export TELESRV_PASSKEY_RP_ID="${SERVER_NAME}"
export TELESRV_REGISTRATION_MODE=precreated_only
export TELESRV_LANGPACK_SEED_DIR=/opt/gramsrv/data/langpack
export TELESRV_STICKER_SEED_DIR=/opt/gramsrv/data/sticker-seed
export TELESRV_OFFICIAL_GIFTS_DIR="${data_dir}/official-gifts"
export TELESRV_BLOB_DIR="${data_dir}/blobs"
export TELESRV_MAPTILE_CACHE_DIR="${data_dir}/maptiles"
export TELESRV_SFU_ENABLE=true
export TELESRV_SFU_UDP_PORT=12399
export TELESRV_SFU_ADVERTISE_IP="${ADVERTISE_IP}"
export TELESRV_TURN_ENABLE=true
export TELESRV_TURN_UDP_PORT=12400
export TELESRV_TURN_ADVERTISE_IP="${ADVERTISE_IP}"
export TELESRV_TURN_SECRET="${turn_secret}"
export TELESRV_TURN_RELAY_MIN_PORT=12500
export TELESRV_TURN_RELAY_MAX_PORT=12999
export TELESRV_LIVESTREAM_RTMP_ADDR=127.0.0.1:2400
export TELESRV_LIVESTREAM_FFMPEG_PATH=/usr/bin/ffmpeg
export TELESRV_LIVESTREAM_WORK_DIR="${data_dir}/livestream"
export TZ=UTC

export TZ_POSTGRES_DIR="${postgres_dir}"
export TZ_POSTGRES_BINDIR="${pg_bindir}"
export TZ_REDIS_DIR="${redis_dir}"
export TZ_REDIS_PASSWORD="${redis_password}"

echo "TZ 服务端正在启动：${SERVER_NAME} (${ADVERTISE_IP})"
exec "$@"
