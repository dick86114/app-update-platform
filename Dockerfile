# syntax=docker/dockerfile:1
#
# Multi-stage image for dist-publisher (app-update-platform).
# Build from the repository root:
#   docker build -t app-update-platform/dist-publisher:latest .
# or let deploy/docker-compose.yml build it:
#   docker compose -f deploy/docker-compose.yml up -d --build
#
# Stages:
#   build       Go 1.22 static binary (CGO_ENABLED=0)
#   admin-build Node 22 build of admin-web/ (Vite output, base /admin/)
#   runtime     Alpine with the binary and /usr/local/share/dist-admin
#
# VERSION is stamped into the binary (main.version), the startup log line and
# the OCI image label:
#   docker build --build-arg VERSION="$(git describe --tags --always)" ...

# ---- build stage -----------------------------------------------------------
FROM golang:1.22-alpine AS build

WORKDIR /src/server

# Cache module downloads separately from the source tree.
COPY server/go.mod server/go.sum ./
RUN go mod download

COPY server/ ./

ARG VERSION=dev
RUN CGO_ENABLED=0 go build \
      -trimpath \
      -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/dist-publisher ./cmd/dist-publisher

# ---- admin-web build stage -------------------------------------------------
# Builds the management SPA from source (admin-web/dist is never committed or
# sent in the build context). Output references hashed assets under
# /admin/assets/.
FROM node:22-alpine AS admin-build

WORKDIR /src/admin-web

# Cache npm dependencies separately from the source tree.
COPY admin-web/package.json admin-web/package-lock.json ./
RUN npm ci

COPY admin-web/ ./
RUN npm run build

# ---- runtime stage ---------------------------------------------------------
FROM alpine:3.20

ARG VERSION=dev

LABEL org.opencontainers.image.title="dist-publisher" \
      org.opencontainers.image.description="App update distribution platform publish API server" \
      org.opencontainers.image.source="https://github.com/dick86114/app-update-platform" \
      org.opencontainers.image.version="${VERSION}"

# Unprivileged runtime user (UID/GID 10001, matching the systemd "appdist"
# deployment). /srv/app-dist is the data root; it is created with this
# ownership so a fresh named volume inherits it. A host bind mount must be
# chowned to 10001:10001 on the host (see deploy/README.md section 4.1).
RUN addgroup -S -g 10001 appdist \
 && adduser -S -D -H -u 10001 -G appdist -h /srv/app-dist -s /sbin/nologin appdist \
 && mkdir -p /srv/app-dist \
 && chown 10001:10001 /srv/app-dist

COPY --from=build /out/dist-publisher /usr/local/bin/dist-publisher

# Built management console (admin-web/dist), served by dist-publisher at
# /admin/. Owned by appdist so the unprivileged runtime user can read it; it
# is baked into the image and only ever read (compatible with read_only: true).
COPY --from=admin-build --chown=10001:10001 /src/admin-web/dist /usr/local/share/dist-admin

# Container default: listen on all interfaces so a published port reaches the
# server; deploy/docker-compose.yml also sets these explicitly. Exposure is
# limited by binding the host port to 127.0.0.1 only (or by OpenResty).
# DIST_ADMIN_STATIC_DIR points at the admin SPA baked into the image above; it
# can be overridden at runtime if the files are mounted elsewhere.
ENV DIST_LISTEN_ADDR=0.0.0.0:8081 \
    DIST_DATA_DIR=/srv/app-dist \
    DIST_ADMIN_STATIC_DIR=/usr/local/share/dist-admin

USER 10001:10001
EXPOSE 8081

HEALTHCHECK --interval=15s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8081/api/v1/health >/dev/null || exit 1

ENTRYPOINT ["/usr/local/bin/dist-publisher"]
