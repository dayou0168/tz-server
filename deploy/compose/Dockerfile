# syntax=docker/dockerfile:1.7

FROM node:22-bookworm-slim AS admin-ui
WORKDIR /src/cmd/telesrv-admin/web
COPY cmd/telesrv-admin/web/package.json cmd/telesrv-admin/web/package-lock.json ./
RUN npm ci
COPY cmd/telesrv-admin/web/ ./
RUN npm run build

FROM golang:1.25-bookworm AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=admin-ui /src/cmd/telesrv-admin/web/dist ./cmd/telesrv-admin/web/dist

ARG TZ_VERSION=dev
ARG TZ_COMMIT=unknown
ARG TZ_BRANCH=container
ARG TZ_BUILD_TIME=unknown
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
      -mod=readonly -trimpath -buildvcs=false \
      -ldflags="-s -w -X main.version=${TZ_VERSION} -X main.gitCommit=${TZ_COMMIT} -X main.gitBranch=${TZ_BRANCH} -X main.gitTreeState=clean -X main.buildTime=${TZ_BUILD_TIME}" \
      -o /out/telesrv ./cmd/telesrv && \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
      -mod=readonly -trimpath -buildvcs=false \
      -ldflags="-s -w -X main.version=${TZ_VERSION} -X main.gitCommit=${TZ_COMMIT} -X main.buildTime=${TZ_BUILD_TIME}" \
      -o /out/telesrv-admin ./cmd/telesrv-admin

FROM debian:bookworm-slim AS runtime
ARG TZ_VERSION=dev
ARG TZ_COMMIT=unknown
LABEL org.opencontainers.image.title="TZ gramsrv" \
      org.opencontainers.image.version="${TZ_VERSION}" \
      org.opencontainers.image.revision="${TZ_COMMIT}" \
      org.opencontainers.image.source="https://github.com/dayou0168/tz-server"

RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates curl ffmpeg tzdata && \
    rm -rf /var/lib/apt/lists/* && \
    groupadd --gid 10001 gramsrv && \
    useradd --uid 10001 --gid 10001 --home-dir /var/lib/gramsrv --shell /usr/sbin/nologin gramsrv && \
    install -d -o 10001 -g 10001 -m 0750 \
      /var/lib/gramsrv/blobs \
      /var/lib/gramsrv/maptiles \
      /var/lib/gramsrv/livestream \
      /var/lib/gramsrv/sticker-seed

WORKDIR /opt/gramsrv
COPY --from=builder --chown=0:0 /out/telesrv /out/telesrv-admin /opt/gramsrv/bin/
COPY --chown=0:0 data/langpack /opt/gramsrv/data/langpack
COPY --chown=0:0 VERSION LICENSE /opt/gramsrv/
COPY --chown=0:0 deploy/compose/container-entrypoint.sh /usr/local/bin/tz-entrypoint
RUN chmod 0755 /opt/gramsrv/bin/telesrv /opt/gramsrv/bin/telesrv-admin /usr/local/bin/tz-entrypoint

USER 10001:10001
ENTRYPOINT ["/usr/local/bin/tz-entrypoint"]
CMD ["/opt/gramsrv/bin/telesrv"]
