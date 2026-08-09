#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
INPUT="${1:?seed tar.gz is required}"
OUTPUT_DIR="${2:-${REPO_ROOT}/out/release}"
VERSION="$(tr -d '\r\n' <"${REPO_ROOT}/VERSION")"
SEED_SOURCE_VERSION="1.0.2"
LOCK_FILE="${REPO_ROOT}/release-inputs/gramsrv-official-seed-${SEED_SOURCE_VERSION}.lock"
WORK_DIR="${OUTPUT_DIR}/.gramsrv-official-seed-${VERSION}.verify"

source "${LOCK_FILE}"
actual_size="$(stat -c '%s' "${INPUT}")"
actual_hash="$(sha256sum "${INPUT}" | awk '{print $1}')"
if [[ "$(basename "${INPUT}")" != "${filename}" || "${actual_size}" != "${size}" || "${actual_hash}" != "${package_sha256}" ]]; then
  echo "Seed package does not match the locked ${SEED_SOURCE_VERSION} release input." >&2
  exit 1
fi
if tar -tzf "${INPUT}" | grep -E '(^/|(^|/)\.\.(/|$))' >/dev/null; then
  echo "Seed archive contains an unsafe path." >&2
  exit 1
fi

rm -rf "${WORK_DIR}"
mkdir -p "${WORK_DIR}"
trap 'rm -rf "${WORK_DIR}"' EXIT
tar -xzf "${INPUT}" -C "${WORK_DIR}"
seed_root="${WORK_DIR}/sticker-seed"
if [[ ! -f "${seed_root}/SHA256SUMS" ]]; then
  echo "Seed archive is missing sticker-seed/SHA256SUMS." >&2
  exit 1
fi
if [[ "$(wc -l <"${seed_root}/SHA256SUMS" | tr -d ' ')" != "${manifest_entries}" ]]; then
  echo "Seed manifest entry count mismatch." >&2
  exit 1
fi
actual_manifest_hash="$(sha256sum "${seed_root}/SHA256SUMS" | awk '{print $1}')"
if [[ "${actual_manifest_hash}" != "${manifest_sha256}" ]]; then
  echo "Seed manifest hash mismatch." >&2
  exit 1
fi
(cd "${seed_root}" && sha256sum -c --quiet SHA256SUMS)

TELESRV_REAL_STICKER_SEED_DIR="${seed_root}" TELESRV_REAL_STICKER_SEED_MAX_SETS=3 \
  go -C "${REPO_ROOT}" test ./internal/app/files -run '^TestSeedMediaFromRealExport$' -count=1 -v \
  | tee "${WORK_DIR}/seed-import.log" >&2
grep -F "seed stats: reactions=${reactions} sets=${sets} docs=${documents} blobs=${blobs}" "${WORK_DIR}/seed-import.log" >/dev/null
"${REPO_ROOT}/scripts/release/scan-secrets.sh" "${seed_root}" >&2

mkdir -p "${OUTPUT_DIR}"
output_filename="gramsrv-official-seed-${VERSION}.tar.gz"
cp "${INPUT}" "${OUTPUT_DIR}/${output_filename}.new"
mv "${OUTPUT_DIR}/${output_filename}.new" "${OUTPUT_DIR}/${output_filename}"
copied_hash="$(sha256sum "${OUTPUT_DIR}/${output_filename}" | awk '{print $1}')"
[[ "${copied_hash}" == "${package_sha256}" ]]
echo "${OUTPUT_DIR}/${output_filename}"
