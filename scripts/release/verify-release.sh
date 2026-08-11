#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
ARCHIVE="${1:?release tar.gz is required}"
if command -v cygpath >/dev/null 2>&1 && [[ "${ARCHIVE}" =~ ^[A-Za-z]:[/\\] ]]; then
  ARCHIVE="$(cygpath -u "${ARCHIVE}")"
fi
VERSION="$(tr -d '\r\n' <"${REPO_ROOT}/VERSION")"
PACKAGE_NAME="tz-server-${VERSION}-linux-amd64"
WORK_DIR="$(mktemp -d)"
trap 'rm -rf "${WORK_DIR}"' EXIT

if tar -tzf "${ARCHIVE}" | grep -E '(^/|(^|/)\.\.(/|$))' >/dev/null; then
  echo "Archive contains an unsafe path." >&2
  exit 1
fi
tar -xzf "${ARCHIVE}" -C "${WORK_DIR}"
root="${WORK_DIR}/${PACKAGE_NAME}"
for path in \
  bin/telesrv bin/telesrv-admin VERSION LICENSE README.md README.zh-CN.md CHANGELOG.md docs/release.zh-CN.md BUILD-METADATA MANIFEST.sha256 \
  config/gramsrv.env.example config/deps.env.example \
  deploy/docker-compose.yml deploy/systemd/gramsrv.service deploy/systemd/gramsrv-admin.service \
  deploy/systemd/gramsrv-deps.service deploy/nginx/gramsrv.conf \
  deploy/seed.lock deploy/scripts/bootstrap-ubuntu.sh deploy/scripts/install.sh deploy/scripts/install-seed.sh deploy/scripts/upgrade.sh deploy/scripts/rollback.sh deploy/scripts/health-check.sh \
  deploy/migrations/0179_admin_export_xlsx.up.sql; do
  [[ -e "${root}/${path}" ]] || { echo "Missing release path: ${path}" >&2; exit 1; }
done
(cd "${root}" && sha256sum -c MANIFEST.sha256 >/dev/null)
file "${root}/bin/telesrv" "${root}/bin/telesrv-admin" | grep -c 'ELF 64-bit LSB executable, x86-64' | grep -qx 2
if [[ "$(uname -s)" == Linux ]]; then
  "${root}/bin/telesrv" --version | grep -Fq "${VERSION}"
  "${root}/bin/telesrv-admin" --version | grep -Fq "${VERSION}"
fi
"${REPO_ROOT}/scripts/release/scan-secrets.sh" "${root}"
echo "release_structure=ok version=${VERSION}"
