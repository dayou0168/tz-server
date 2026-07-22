#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
SEED_INPUT="${1:?seed input is required}"
OUTPUT_DIR="${2:-${REPO_ROOT}/out/release}"

mkdir -p "${OUTPUT_DIR}"
rm -f "${OUTPUT_DIR}/tz-server-$(cat "${REPO_ROOT}/VERSION")-linux-amd64.tar.gz" \
  "${OUTPUT_DIR}/gramsrv-official-seed-$(cat "${REPO_ROOT}/VERSION").tar.gz" \
  "${OUTPUT_DIR}/SHA256SUMS.txt"
server_archive="$("${REPO_ROOT}/scripts/release/build-linux-amd64.sh" "${OUTPUT_DIR}")"
seed_archive="$("${REPO_ROOT}/scripts/release/package-seed.sh" "${SEED_INPUT}" "${OUTPUT_DIR}")"
"${REPO_ROOT}/scripts/release/verify-release.sh" "${server_archive}"
"${REPO_ROOT}/scripts/release/scan-secrets.sh" "${OUTPUT_DIR}"
(cd "${OUTPUT_DIR}" && sha256sum "$(basename "${server_archive}")" "$(basename "${seed_archive}")" | sort -k2 >SHA256SUMS.txt)
cat "${OUTPUT_DIR}/SHA256SUMS.txt"
