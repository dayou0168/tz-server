#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
OUTPUT_DIR="${1:-${REPO_ROOT}/out/release}"
VERSION="$(tr -d '\r\n' <"${REPO_ROOT}/VERSION")"
PACKAGE_NAME="tz-server-${VERSION}-linux-amd64"
SOURCE_DATE_EPOCH="${SOURCE_DATE_EPOCH:-$(git -C "${REPO_ROOT}" log -1 --format=%ct)}"
COMMIT="${GITHUB_SHA:-$(git -C "${REPO_ROOT}" rev-parse HEAD)}"
BRANCH="${GITHUB_REF_NAME:-$(git -C "${REPO_ROOT}" branch --show-current)}"
# Admin dist is rebuilt below and may only differ by checkout line endings.
if git -C "${REPO_ROOT}" diff --quiet --ignore-submodules HEAD -- . ':(exclude)cmd/telesrv-admin/web/dist/**' && \
   [[ -z "$(git -C "${REPO_ROOT}" ls-files --others --exclude-standard)" ]]; then
  DEFAULT_TREE_STATE=clean
else
  DEFAULT_TREE_STATE=dirty
fi
TREE_STATE="${TREE_STATE:-${DEFAULT_TREE_STATE}}"
BUILD_TIME="$(date -u -d "@${SOURCE_DATE_EPOCH}" +%Y-%m-%dT%H:%M:%SZ)"
WORK_DIR="${OUTPUT_DIR}/.${PACKAGE_NAME}.work"
STAGE="${WORK_DIR}/${PACKAGE_NAME}"

for command_name in go npm tar gzip sha256sum; do
  command -v "${command_name}" >/dev/null 2>&1 || {
    echo "Required command not found: ${command_name}" >&2
    exit 1
  }
done
if ! tar --version | head -n1 | grep -q 'GNU tar'; then
  echo "GNU tar is required for reproducible release archives." >&2
  exit 1
fi

rm -rf "${WORK_DIR}"
mkdir -p "${STAGE}/bin" "${STAGE}/config" "${STAGE}/data" \
  "${STAGE}/deploy/scripts" "${STAGE}/deploy/systemd" "${STAGE}/deploy/nginx"

pushd "${REPO_ROOT}/cmd/telesrv-admin/web" >/dev/null
npm ci >&2
npm run build >&2
popd >/dev/null

ldflags_core="-s -w -X main.version=${VERSION} -X main.gitCommit=${COMMIT} -X main.gitBranch=${BRANCH} -X main.gitTreeState=${TREE_STATE} -X main.buildTime=${BUILD_TIME}"
ldflags_admin="-s -w -X main.version=${VERSION} -X main.gitCommit=${COMMIT} -X main.buildTime=${BUILD_TIME}"
pushd "${REPO_ROOT}" >/dev/null
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -mod=readonly -trimpath -buildvcs=false -ldflags "${ldflags_core}" -o "${STAGE}/bin/telesrv" ./cmd/telesrv
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -mod=readonly -trimpath -buildvcs=false -ldflags "${ldflags_admin}" -o "${STAGE}/bin/telesrv-admin" ./cmd/telesrv-admin
popd >/dev/null

cp "${REPO_ROOT}/VERSION" "${REPO_ROOT}/LICENSE" "${STAGE}/"
cp "${REPO_ROOT}/README.md" "${REPO_ROOT}/README.zh-CN.md" "${REPO_ROOT}/CHANGELOG.md" "${STAGE}/"
cp -a "${REPO_ROOT}/docs" "${STAGE}/docs"
cp "${REPO_ROOT}/deploy/release/env.example" "${STAGE}/config/gramsrv.env.example"
cp "${REPO_ROOT}/deploy/release/deps.env.example" "${STAGE}/config/deps.env.example"
cp "${REPO_ROOT}/deploy/release/docker-compose.yml" "${STAGE}/deploy/docker-compose.yml"
cp -a "${REPO_ROOT}/deploy/release/systemd/." "${STAGE}/deploy/systemd/"
cp -a "${REPO_ROOT}/deploy/release/nginx/." "${STAGE}/deploy/nginx/"
cp -a "${REPO_ROOT}/deploy/release/scripts/." "${STAGE}/deploy/scripts/"
cp "${REPO_ROOT}/release-inputs/gramsrv-official-seed-${VERSION}.lock" "${STAGE}/deploy/seed.lock"
cp -a "${REPO_ROOT}/deploy/migrations" "${STAGE}/deploy/migrations"
cp -a "${REPO_ROOT}/data/langpack" "${STAGE}/data/langpack"
chmod 0755 "${STAGE}/bin/telesrv" "${STAGE}/bin/telesrv-admin" "${STAGE}/deploy/scripts/"*.sh

cat >"${STAGE}/BUILD-METADATA" <<EOF
version=${VERSION}
commit=${COMMIT}
branch=${BRANCH}
tree_state=${TREE_STATE}
source_date_epoch=${SOURCE_DATE_EPOCH}
build_time=${BUILD_TIME}
goos=linux
goarch=amd64
schema_version=96
EOF

pushd "${STAGE}" >/dev/null
find . -type f ! -name MANIFEST.sha256 -print0 | sort -z | xargs -0 sha256sum >MANIFEST.sha256
popd >/dev/null

mkdir -p "${OUTPUT_DIR}"
archive="${OUTPUT_DIR}/${PACKAGE_NAME}.tar.gz"
tar --sort=name --mtime="@${SOURCE_DATE_EPOCH}" --clamp-mtime --owner=0 --group=0 --numeric-owner --format=gnu -C "${WORK_DIR}" -cf - "${PACKAGE_NAME}" \
  | gzip -n -9 >"${archive}.new"
mv "${archive}.new" "${archive}"
rm -rf "${WORK_DIR}"
echo "${archive}"
