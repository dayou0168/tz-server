#!/usr/bin/env bash
set -euo pipefail

PACKAGE_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
INSTALL_ROOT="${GRAMSRV_INSTALL_ROOT:-/opt/gramsrv}"
CONFIG_ROOT="${GRAMSRV_CONFIG_ROOT:-/etc/gramsrv}"
STATE_ROOT="${GRAMSRV_STATE_ROOT:-/var/lib/gramsrv}"

require_root() {
  if [[ "${EUID}" -ne 0 ]]; then
    echo "This command must run as root." >&2
    exit 1
  fi
}

require_command() {
  command -v "$1" >/dev/null 2>&1 || {
    echo "Required command not found: $1" >&2
    exit 1
  }
}

release_version() {
  tr -d '\r\n' <"${PACKAGE_ROOT}/VERSION"
}

release_commit() {
  awk -F= '$1 == "commit" {print $2}' "${PACKAGE_ROOT}/BUILD-METADATA" | head -n1
}

release_target() {
  local commit
  commit="$(release_commit)"
  printf '%s/releases/%s-%s\n' "${INSTALL_ROOT}" "$(release_version)" "${commit:0:12}"
}

random_hex() {
  openssl rand -hex "$1"
}

install_release_tree() {
  local target
  target="$(release_target)"
  install -d -m 0755 "${INSTALL_ROOT}/releases"
  if [[ -d "${target}" ]]; then
    printf '%s\n' "${target}"
    return
  fi
  if [[ -e "${target}.new" ]]; then
    echo "Incomplete release directory already exists: ${target}.new" >&2
    exit 1
  fi
  install -d -m 0755 "${target}.new"
  cp -a "${PACKAGE_ROOT}/." "${target}.new/"
  chmod 0755 "${target}.new/bin/telesrv" "${target}.new/bin/telesrv-admin" "${target}.new/deploy/scripts/"*.sh
  mv "${target}.new" "${target}"
  printf '%s\n' "${target}"
}

switch_current() {
  local target="$1"
  ln -sfn "${target}" "${INSTALL_ROOT}/current.new"
  mv -Tf "${INSTALL_ROOT}/current.new" "${INSTALL_ROOT}/current"
}

compose() {
  docker compose --env-file "${CONFIG_ROOT}/deps.env" -f "${INSTALL_ROOT}/deps/docker-compose.yml" "$@"
}

install_units() {
  install -m 0644 "${PACKAGE_ROOT}/deploy/systemd/gramsrv.service" /etc/systemd/system/gramsrv.service
  install -m 0644 "${PACKAGE_ROOT}/deploy/systemd/gramsrv-admin.service" /etc/systemd/system/gramsrv-admin.service
  install -m 0644 "${PACKAGE_ROOT}/deploy/systemd/gramsrv-deps.service" /etc/systemd/system/gramsrv-deps.service
  systemctl daemon-reload
}
