#!/usr/bin/env bash
set -euo pipefail

if [[ $# -eq 0 ]]; then
  echo "usage: scan-secrets.sh PATH..." >&2
  exit 2
fi

for root in "$@"; do
  [[ -e "${root}" ]] || { echo "Scan path not found: ${root}" >&2; exit 1; }
  bad_names="$(find "${root}" \
    \( -iname '*.session' -o -iname 'tdata' -o -iname '.env' -o -iname '*.pem' -o -iname '*.key' -o -iname '*auth*.json' \) \
    ! -iname '*.example' -print)"
  if [[ -n "${bad_names}" ]]; then
    echo "Secret-bearing filenames found under ${root}:" >&2
    printf '%s\n' "${bad_names}" >&2
    exit 1
  fi

  matches="$(grep -IRIlE \
    --exclude='*.example' --exclude='MANIFEST.sha256' --exclude='SHA256SUMS' \
    '(BEGIN ([A-Z]+ )?PRIVATE KEY|StringSession|api_hash["'"'"'[:space:]]*[:=][[:space:]]*[A-Fa-f0-9]{16,}|TELESRV_[A-Z0-9_]*(TOKEN|SECRET|PASSWORD|SESSION_KEY)=[A-Za-z0-9+/]{16,})' \
    "${root}" || true)"
  if [[ -n "${matches}" ]]; then
    echo "Possible embedded secrets found under ${root}:" >&2
    printf '%s\n' "${matches}" >&2
    exit 1
  fi
done

echo "secret_scan=clean"
