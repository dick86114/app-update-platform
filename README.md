# app-update-platform

General-purpose app update distribution platform: a small Go publish service
(static JSON pointers + installer files), a web management console
(`/admin`, built from `admin-web/`), a public download landing page (editorial
「方向 B」 design), OpenResty configuration templates, a systemd unit, a
Docker Compose deployment, a reusable composite GitHub Action and a publish
script.

The read path (update checks, downloads, landing pages, uploaded icons) is
served by OpenResty as static files; the Go service handles authenticated
writes, the management API/console (`/admin`) and health checks on
`127.0.0.1:8081`.

## Repository layout

```
server/                     Go publish service (standard library + skip2/go-qrcode)
  cmd/dist-publisher/       main binary
  internal/config/          env configuration, token SHA-256 map, limits
  internal/manifest/        schemaVersion 1 schema, validation, URL paths, semver
  internal/auth/            constant-time bearer token auth, product binding
  internal/admin/           admin token hash verification, in-memory sessions, login rate limiting
  internal/profile/         product profile storage/validation (<data>/profiles/<product>.json)
  internal/atomicfile/      temp + fsync + rename atomic file writes
  internal/publish/         publish/rollback service, admin API (products/tokens/profile/icon/releases/publish/rollback/retention/storage/cleanup/sweep/analytics), product registry, retention cleanup, history index, static serving, telemetry, HTTP API
  internal/landing/         static landing page renderer (direction B) + embedded QR PNG
admin-web/                  management console SPA (React + TypeScript + Vite, base /admin/)
Dockerfile                  multi-stage image (Go 1.22 static binary + Node 22 admin-web build → Alpine, UID 10001)
.dockerignore               build context whitelist (server/ + admin-web build inputs)
deploy/
  dist-publisher.env.example   config template (hashes only, placeholders)
  dist-publisher.service       systemd unit (user appdist, sandboxed)
  docker-compose.yml           hardened Docker Compose service (loopback port, /srv/app-dist)
  openresty/app-dist.conf      OpenResty server block template
  README.md                    deployment / backup / rollback runbook (systemd + Docker)
actions/publish-dist/action.yml  composite GitHub Action
scripts/publish-dist.sh          curl-based publish script (used by the action)
docs/protocol.md             manifest schema, API, error codes, security model
docs/runbook.md              quick operations reference
.github/workflows/ci.yml     go vet + go test -race + script syntax + Docker smoke
.github/workflows/docker-publish.yml  multi-arch Docker Hub publish (v* tags / manual)
```

## Local quick start

```bash
cd server
go test ./...
go vet ./...
```

Run the service locally with a temporary data directory and a test token
(`DIST_SERVE_STATIC=true` also serves `/manifests/`, `/files/` and `/p/` so
the whole flow can be exercised with curl; keep it false in production):

```bash
cd server
export DIST_DATA_DIR="$(mktemp -d)"
export DIST_BASE_URL="http://127.0.0.1:8081"
export DIST_TOKENS="mytoken=$(printf '%s' 'dev-token-mytoken' | sha256sum | awk '{print $1}')"
export DIST_PRODUCT_NAMES="mytoken=MyToken"
export DIST_SERVE_STATIC=true
# Optional management console + API (/admin, /api/v1/admin/*):
export DIST_ADMIN_TOKEN_SHA256="$(printf '%s' 'dev-admin-password' | sha256sum | awk '{print $1}')"
export DIST_ADMIN_STATIC_DIR="$PWD/../admin-web/dist"   # built admin SPA
go run ./cmd/dist-publisher
```

Then publish with the script (in another terminal):

```bash
export DIST_BASE_URL="http://127.0.0.1:8081"
export DIST_TOKEN="dev-token-mytoken"
scripts/publish-dist.sh --product mytoken --platform mac --version 6.5.8 \
  --arch arm64 --file ./MyToken-6.5.8-arm64.dmg --notes "First test release"
curl -s http://127.0.0.1:8081/manifests/mytoken/mac/stable/latest.json
curl -s http://127.0.0.1:8081/manifests/mytoken/mac/stable/history.json
curl -s http://127.0.0.1:8081/p/mytoken/
```

On macOS use `shasum -a 256` instead of `sha256sum`.

The management API uses a separate admin password whose SHA-256 hash is
`DIST_ADMIN_TOKEN_SHA256` (optional; when unset admin endpoints return
`503 admin_not_configured` and `/admin` shows an installation hint page).
Sign in with the plaintext password and a cookie jar:

```bash
curl -fsS -c /tmp/admin.jar -H 'Content-Type: application/json' \
  -d '{"token":"dev-admin-password"}' http://127.0.0.1:8081/api/v1/admin/login
curl -fsS -b /tmp/admin.jar http://127.0.0.1:8081/api/v1/admin/products/mytoken/releases
# Add a new product (token is shown once in the response; save it immediately):
curl -fsS -b /tmp/admin.jar -H 'Content-Type: application/json' \
  -d '{"product":"newapp","name":"New App"}' http://127.0.0.1:8081/api/v1/admin/products
# Rotate a registry product token (old token stops working immediately):
curl -fsS -b /tmp/admin.jar -X POST http://127.0.0.1:8081/api/v1/admin/products/newapp/token/rotate
```

See [`docs/protocol.md`](docs/protocol.md#5-management-api-apiv1admin) for the
full admin API (product creation/token rotation, profile/icon editing, release
patch/rename, manual publish, rollback, retention policy, storage usage,
cleanup, version deletion, sweep) and [`docs/runbook.md`](docs/runbook.md) for
curl examples.

## Products, publish tokens and storage cleanup

- **新增产品**：在管理后台「新增产品」（或 `POST /api/v1/admin/products`）生成发布令牌；也可继续用 `.env` 的 `DIST_TOKENS` 手动方式配置（改环境变量并重启）。
- **Product sources**: effective products are the union of `DIST_TOKENS`
  env-configured products (`source: "env"`, e.g. `mytoken`) and products added
  from the management console / `POST /api/v1/admin/products` (`source:
  "registry"`, stored at `<DataDir>/products/<product>.json`, mode `0600`).
  Adding a product generates a random publish token (64 lowercase hex) that is
  returned **once**; only its SHA-256 hash is stored. Registry products work
  with the public publish/rollback API, landing page and all admin endpoints
  immediately, without restarting the service.
- **Token rotation**: `POST /api/v1/admin/products/{product}/token/rotate`
  issues a new token (returned once) for registry products and invalidates the
  old token immediately. Env products are managed by `DIST_TOKENS` and return
  `409 env_managed_product` — edit the env file and restart instead.
- **Retention policy** (`GET/PUT /api/v1/admin/products/{product}/retention`,
  stored at `<DataDir>/settings/<product>.json`): defaults are `keepVersions=5`,
  `keepDays=0` (0 disables the time rule), `autoCleanup=true`, ranges
  `keepVersions` 1–100 and `keepDays` 0–3650. A version is kept when it is any
  channel's `latest.json`, or among the newest `keepVersions`, or (when
  `keepDays > 0`) published within the last `keepDays` days. Automatic cleanup
  runs at startup, after each publish, and via
  `POST .../cleanup` (`dryRun` preview supported); nothing referenced by a
  channel's `latest.json` is ever deleted.
- **Storage & manual cleanup**: `GET .../storage` reports installer usage
  (shared files counted once, `disk` from `statfs`),
  `DELETE .../releases/{platform}/{version}` deletes a non-latest version
  across all channels and rebuilds landing/history, and `POST .../sweep` removes
  unreferenced `files/<product>/<platform>/<version>/` directories.
- **Backup tip**: installer files and version manifests older than the
  retention policy are cleaned automatically (on startup and after publishes).
  To keep more history, raise `keepVersions`/`keepDays` or disable
  `autoCleanup`; include `profiles/`, `products/`, `settings/`, `public/`,
  `analytics/` and `manifests/` in backups (plus `files/` if you archive
  installers).

## Usage analytics (anonymous telemetry + server-side counters)

- **Public heartbeat endpoint** `POST /api/v1/telemetry` (JSON, body ≤ 4 KiB,
  `Cache-Control: no-store`, `204` success, per-IP in-memory limit 120/min →
  `429` + `Retry-After`). It accepts strictly validated anonymous device
  snapshots (`schemaVersion`, effective `product`, `platform`, `installId`,
  `appVersion`, `versionCode`, `arch`, optional `osVersion`/`locale`) and
  stores only `hex(sha256(installId))[:32]`. Clients (MyToken) send it only
  after the user opts in; active/version/retention metrics are therefore an
  opt-in device sample.
- **Server-side download and update-check counters** run only when
  `DIST_SERVE_STATIC=true` (Go `serveStatic` path): successful GETs of
  `/files/...` count downloads (`web` vs `app` by same-origin `Referer`,
  `HEAD`/`Range` excluded) and successful GETs of `.../latest.json` count
  update checks (`User-Agent: MyToken/<semver>` parsed, otherwise `unknown`),
  both deduplicated in memory for 10 minutes by hashed fingerprints. With the
  default `DIST_SERVE_STATIC=false`, OpenResty serves these static paths
  directly and Go cannot see them, so download/check counts stay empty in that
  mode (heartbeat-driven metrics still work).
- **Storage**: `<DataDir>/analytics/installs/<product>.json` (hashed install
  records, `lastSeen` older than **365 days** pruned at startup and on upsert)
  and `<DataDir>/analytics/daily/<product>/<YYYY-MM-DD>.json` (UTC+8 daily
  aggregates, **400-day** retention, expired files removed at startup). Files
  are written atomically under the per-product lock (`0600`, dirs `0700`);
  analytics write failures only log and never affect downloads, update checks,
  publish or cleanup.
- **Management API**: `GET /api/v1/admin/products/{product}/analytics?days=30`
  (`days` 1–365, admin auth, `Cache-Control: no-store`) returns totals, daily
  series, platform/arch/OS/locale segments, version distribution, adoption
  curves, stale versions, update events/frequency/latency percentiles, update
  funnel, retention cohorts, download/check rankings and telemetry summary.
  See [`docs/protocol.md` §5.13](docs/protocol.md#513-usage-analytics) and
  [§6.1](docs/protocol.md#61-anonymous-usage-telemetry-public) for fields and
  definitions.
- **Privacy & backups**: no plaintext IP, `User-Agent` or `installId` is
  written to disk; logs for telemetry and static read paths omit the remote
  address; management responses are aggregate-only. Back up
  `<DataDir>/analytics/` alongside `profiles/`, `products/`, `settings/` and
  `manifests/` (it is small and self-pruning; restore is optional and does not
  break other features).

## Release history index (`history.json`)

Every channel directory exposes a public read-only static history index at
`/manifests/<product>/<platform>/<channel>/history.json` (`application/json`,
`Cache-Control: no-cache`), rebuilt after every publish, rollback, release
PATCH, profile update and icon change. Upgrading to **0.2.1** automatically
generates `history.json` for existing data on startup — including versions
already synchronized before the upgrade — without re-publishing; a failure in
one directory is logged and does not block startup. The index lists only
versions synced to the distribution platform (semver descending, at most 100
entries, no assets); older GitHub-only versions remain on GitHub. Verify after
upgrading:

```bash
curl -fsS -o /dev/null -w '%{http_code}\n' \
  https://<domain>/manifests/mytoken/mac/stable/history.json   # 200
```

Schema and generation details: [`docs/protocol.md` §3.1](docs/protocol.md#31-release-history-index-historyjson).

## Docker Compose (alternative deployment)

A multi-stage root `Dockerfile` builds the static binary with
`golang:1.22-alpine`, builds the management SPA with `node:22-alpine`
(`admin-web/dist`, base `/admin/`) and copies it to
`/usr/local/share/dist-admin`; the final `alpine:3.20` image runs as non-root
UID/GID `10001` (`appdist`) and sets
`DIST_ADMIN_STATIC_DIR=/usr/local/share/dist-admin` by default.
`deploy/docker-compose.yml` runs it with a read-only root filesystem, dropped
capabilities, `no-new-privileges`, a loopback-only host port and the
`/srv/app-dist` data volume:

```bash
sudo install -d -m 755 -o 10001 -g 10001 /srv/app-dist
install -m 600 deploy/dist-publisher.env.example deploy/dist-publisher.env
# edit deploy/dist-publisher.env: DIST_BASE_URL, DIST_TOKENS, DIST_PRODUCT_NAMES
# optional admin console: DIST_ADMIN_TOKEN_SHA256=<sha256 of admin password>
docker compose -f deploy/docker-compose.yml up -d --build
curl -fsS http://127.0.0.1:8081/api/v1/health
```

Management console / admin API:

- Set `DIST_ADMIN_TOKEN_SHA256` in `deploy/dist-publisher.env` to the SHA-256 of
  the admin password (64 lowercase hex). Generate it with
  `printf '%s' 'your-admin-password' | sha256sum | awk '{print $1}'`
  (`shasum -a 256` on macOS). Put **only the hash** in the env file; never
  commit, log or store the plaintext password. Leave it unset to keep the admin
  API disabled (`503 admin_not_configured`).
- `DIST_ADMIN_STATIC_DIR` defaults to `/usr/local/share/dist-admin`, where the
  image already contains the built `admin-web` SPA; override it only if you
  mount the files elsewhere.
- Compose loads the entire `env_file`, so `DIST_ADMIN_TOKEN_SHA256` and
  `DIST_ADMIN_STATIC_DIR` pass through without editing
  `deploy/docker-compose.yml`.
- Product profiles (`/srv/app-dist/profiles/`), the product registry and
  retention settings (`/srv/app-dist/products/` `0600`, `/srv/app-dist/settings/`)
  and uploaded icons (`/srv/app-dist/public/p/<product>/assets/`) live in the
  data directory and must be included in backups. Older installers/manifests
  outside the retention policy are auto-cleaned (startup and after publish);
  raise `keepVersions`/`keepDays` or disable `autoCleanup` to retain more.

Upgrade from a published Docker Hub image: update `deploy/dist-publisher.env`
first, then pull and recreate the container so the new env file is loaded, and
sign in at `https://<domain>/admin`:

```bash
DIST_IMAGE_REPO="<DOCKERHUB_USERNAME>/app-update-platform" DIST_IMAGE_TAG="<version>" \
  docker compose -f deploy/docker-compose.yml pull && \
DIST_IMAGE_REPO="<DOCKERHUB_USERNAME>/app-update-platform" DIST_IMAGE_TAG="<version>" \
  docker compose -f deploy/docker-compose.yml up -d --force-recreate
# verify: https://<domain>/admin (management console login) and /api/v1/health
```

See [`deploy/README.md`](deploy/README.md#41-docker-compose-deployment-alternative-to-sections-34)
for the full Docker runbook, including the two OpenResty integration modes
(static `alias` + `/api/` proxy, or `DIST_SERVE_STATIC=true` with one reverse
proxy), updates, backup and rollback. The systemd binary deployment remains
supported.

## Docker Hub image publishing

[`.github/workflows/docker-publish.yml`](.github/workflows/docker-publish.yml)
builds the root `Dockerfile` for `linux/amd64` and `linux/arm64` and publishes
`<DOCKERHUB_USERNAME>/app-update-platform` to Docker Hub:

- **Secrets** (Settings → Secrets and variables → Actions):
  `DOCKERHUB_USERNAME` (Docker Hub username) and `DOCKERHUB_TOKEN` (Docker Hub
  Access Token with **Read & Write** permission). Nothing is hardcoded in the
  repository; missing secrets fail the `prepare` job with a clear `::error::`.
- **Triggers**: push a `v*` tag (`git tag v0.1.0 && git push origin v0.1.0`,
  version = tag minus leading `v`), or GitHub → **Actions** → **Docker
  publish** → **Run workflow** with a `version` input (`X.Y.Z` or
  `X.Y.Z-prerelease`).
- **Tags**: `<version>` always; `latest` only for stable versions. Prerelease
  versions containing `-` (e.g. `1.2.3-rc.1`) never update `latest`.
- **Gate**: the `test` job runs `go vet ./...` and `go test -race -count=1
  ./...` before `build`/`merge`; each architecture is pushed by digest and
  merged into a multi-arch manifest with `docker buildx imagetools create`.

Pull a published image and deploy it (local `--build` remains supported):

```bash
DIST_IMAGE_REPO="<DOCKERHUB_USERNAME>/app-update-platform" DIST_IMAGE_TAG="<version>" \
  docker compose -f deploy/docker-compose.yml pull
DIST_IMAGE_REPO="<DOCKERHUB_USERNAME>/app-update-platform" DIST_IMAGE_TAG="<version>" \
  docker compose -f deploy/docker-compose.yml up -d --no-build --force-recreate
```

`deploy/docker-compose.yml` resolves the image as
`${DIST_IMAGE_REPO:-app-update-platform/dist-publisher}:${DIST_IMAGE_TAG:-latest}`;
the default repository is a local-build placeholder. See
[`deploy/README.md`](deploy/README.md#42-docker-hub-image-publishing-and-pull-based-deployment)
for the full publish/pull runbook.

## Using the composite action (from a release workflow)

```yaml
- uses: dick86114/app-update-platform/actions/publish-dist@<ref>
  with:
    base-url: https://download.example.com
    token: ${{ secrets.DIST_PUBLISH_TOKEN }}
    product: mytoken
    platform: mac
    channel: stable
    version: 6.5.8
    arch: arm64
    file: build/dist/MyToken-6.5.8-arm64.dmg
    notes-file: release-notes.md
    release-page-url: https://github.com/dick86114/MyToken/releases/tag/v6.5.8
```

Inputs: `base-url`, `token`, `product`, `platform`, `channel`, `version`,
`version-code`, `arch`, `file`, `notes-file`, `mandatory`, `release-page-url`,
`timeout`, plus optional `historical` and `allow-replace`. Outputs:
`manifest-url`, `landing-url`, `http-status`. The token is passed via
environment/curl config only and is never logged.

## Documentation

- [`docs/protocol.md`](docs/protocol.md) — URL contract, manifest schema
  (including optional `assets[].displayName`), publish/rollback API, management
  API, anonymous telemetry and analytics API, error codes, landing page rules,
  security model.
- [`docs/runbook.md`](docs/runbook.md) — day-to-day operations quick reference.
- [`deploy/README.md`](deploy/README.md) — ECS deployment, OpenResty/systemd
  setup, Docker Compose deployment (section 4.1), backup and rollback runbook.

## Security notes

- This repository contains **no real tokens, keys, passwords, domains or
  certificates** — only placeholders such as `download.example.com` and
  `0000…0000` hashes.
- The server stores only SHA-256 hashes of publish tokens (env `DIST_TOKENS`
  or `<DataDir>/products/<product>.json`, mode `0600`) and the admin password
  (`DIST_ADMIN_TOKEN_SHA256`) and compares them in constant time; cross-product
  use is rejected with `403`. New/rotated registry tokens are shown once in the
  create/rotate response and are never logged or returned again; env tokens
  cannot be rotated through the API. Admin sessions are
  `HttpOnly; SameSite=Strict` cookies (plus `Secure` over HTTPS) kept in
  memory; login failures are rate-limited per IP. Profile/icon edits, release
  renames, retention changes, cleanup, sweep and version deletion are validated
  and run atomically under the per-product lock; old download URLs stay valid
  after a rename, and deletions never follow symlinks or remove any channel's
  latest version.
- All path segments are strictly validated (`^[a-z0-9][a-z0-9_-]{0,31}$`,
  semver, filename regex) and joined under the data root with traversal checks;
  cleanup/deletion additionally reject symbolic links in inspected paths.
- Uploads are streamed to temp files with size limits; failures clean up;
  manifests, pointers and landing pages are written atomically.
- Analytics is anonymous and aggregate-only: `POST /api/v1/telemetry` accepts
  only the validated anonymous fields, persists only a 32-hex-character SHA-256
  install-key prefix, and never writes plaintext `installId`, IP addresses or
  `User-Agent` values to disk. Rate-limit and dedupe keys exist only in memory
  as hashes (10-minute dedupe TTL); management analytics responses contain no
  install keys. Install records expire after 365 days and daily files after 400
  days.
- Only `127.0.0.1:8081` is bound; expose only 443 through OpenResty.
