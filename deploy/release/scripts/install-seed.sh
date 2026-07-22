#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "${SCRIPT_DIR}/common.sh"

archive="${1:?seed tar.gz is required}"
require_root
source "${PACKAGE_ROOT}/deploy/seed.lock"

actual_size="$(stat -c '%s' "${archive}")"
actual_hash="$(sha256sum "${archive}" | awk '{print $1}')"
if [[ "${actual_size}" != "${size}" || "${actual_hash}" != "${package_sha256}" ]]; then
  echo "Seed archive does not match the locked release input." >&2
  exit 1
fi
if tar -tzf "${archive}" | grep -E '(^/|(^|/)\.\.(/|$))' >/dev/null; then
  echo "Seed archive contains an unsafe path." >&2
  exit 1
fi

work="${STATE_ROOT}/.sticker-seed.new.$$"
install -d -o gramsrv -g gramsrv -m 0750 "${work}"
trap 'rm -rf "${work}"' EXIT
tar -xzf "${archive}" -C "${work}"
seed_root="${work}/sticker-seed"
[[ -f "${seed_root}/SHA256SUMS" ]]
[[ "$(wc -l <"${seed_root}/SHA256SUMS" | tr -d ' ')" == "${manifest_entries}" ]]
[[ "$(sha256sum "${seed_root}/SHA256SUMS" | awk '{print $1}')" == "${manifest_sha256}" ]]
(cd "${seed_root}" && sha256sum -c --quiet SHA256SUMS)
chown -R gramsrv:gramsrv "${seed_root}"

if [[ -e "${STATE_ROOT}/sticker-seed" ]]; then
  mv "${STATE_ROOT}/sticker-seed" "${STATE_ROOT}/sticker-seed.previous.$(date -u +%Y%m%dT%H%M%SZ)"
fi
mv "${seed_root}" "${STATE_ROOT}/sticker-seed"
echo "Installed locked official seed ${package_sha256}."
