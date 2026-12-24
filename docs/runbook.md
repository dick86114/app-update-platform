# Operations Runbook (quick reference)

The full deployment, backup and rollback runbook lives in
[`deploy/README.md`](../deploy/README.md). This page is a quick reference for
day-to-day operations.

## Build & test locally

```bash
cd server
go test ./...          # unit + httptest integration tests
go vet ./...
go build ./cmd/dist-publisher
```

## Run locally (loopback only)

```bash
export DIST_DATA_DIR="$(mktemp -d)"
export DIST_BASE_URL="http://127.0.0.1:8081"
export DIST_TOKENS="mytoken=$(printf '%s' 'dev-token-mytoken' | sha256sum | awk '{print $1}')"
export DIST_PRODUCT_NAMES="mytoken=MyToken"
export DIST_SERVE_STATIC=true   # local only: serve /manifests, /files, /p
# Optional management console (/admin + /api/v1/admin):
export DIST_ADMIN_TOKEN_SHA256="$(printf '%s' 'dev-admin-password' | sha256sum | awk '{print $1}')"
export DIST_ADMIN_STATIC_DIR="$PWD/../admin-web/dist"   # built admin SPA (index.html + assets/)
go run ./cmd/dist-publisher
```

Without `DIST_ADMIN_TOKEN_SHA256`, admin API calls return
`503 admin_not_configured` and `/admin` shows an installation hint page;
publishing and static reads are unaffected.

On macOS use `shasum -a 256` instead of `sha256sum`.

## Docker Compose (deployment)

Full details:
[`deploy/README.md` section 4.1](../deploy/README.md#41-docker-compose-deployment-alternative-to-sections-34).

```bash
# one-time
sudo install -d -m 755 -o 10001 -g 10001 /srv/app-dist   # container runs as UID/GID 10001
install -m 600 deploy/dist-publisher.env.example deploy/dist-publisher.env
# edit deploy/dist-publisher.env: DIST_BASE_URL, DIST_TOKENS, DIST_PRODUCT_NAMES
# optional admin console: DIST_ADMIN_TOKEN_SHA256=<sha256 of admin password>
#   printf '%s' 'your-admin-password' | sha256sum | awk '{print $1}'   # macOS: shasum -a 256
#   only the hash goes in the env file; never commit/log the plaintext.

# build / start / update (rebuilds image; host /srv/app-dist is preserved)
DIST_IMAGE_VERSION="$(git describe --tags --always --dirty)" \
  docker compose -f deploy/docker-compose.yml up -d --build
docker compose -f deploy/docker-compose.yml ps            # Up ... (healthy)
docker compose -f deploy/docker-compose.yml logs --tail=100 dist-publisher

# stop / remove container (keeps host data directory and env file)
docker compose -f deploy/docker-compose.yml down

# roll back to an image tag built earlier
DIST_IMAGE_TAG=v0.0.1 docker compose -f deploy/docker-compose.yml up -d --no-build
```

- The image builds `admin-web/` with Node 22 and bakes the SPA into
  `/usr/local/share/dist-admin` (`DIST_ADMIN_STATIC_DIR` default). Compose
  loads `env_file` wholesale, so `DIST_ADMIN_TOKEN_SHA256` and
  `DIST_ADMIN_STATIC_DIR` pass through without editing
  `deploy/docker-compose.yml`.
- Upgrade from a published image: update `deploy/dist-publisher.env` first,
  then pull and recreate, and sign in at `https://<domain>/admin`:

  ```bash
  DIST_IMAGE_REPO="<DOCKERHUB_USERNAME>/app-update-platform" DIST_IMAGE_TAG="<version>" \
    docker compose -f deploy/docker-compose.yml pull && \
  DIST_IMAGE_REPO="<DOCKERHUB_USERNAME>/app-update-platform" DIST_IMAGE_TAG="<version>" \
    docker compose -f deploy/docker-compose.yml up -d --force-recreate
  ```

- Backups: `/srv/app-dist/profiles/` (product profile JSON) and
  `/srv/app-dist/public/p/<product>/assets/` (uploaded icons) live in the
  data directory — include both in the data-directory backup.

- Compose loads `deploy/dist-publisher.env` (600, gitignored) and overrides
  `DIST_LISTEN_ADDR=0.0.0.0:8081` and `DIST_DATA_DIR=/srv/app-dist` inside the
  container; the host port is published on `127.0.0.1:${DIST_HOST_PORT:-8081}`
  only. Optional overrides: `DIST_HOST_DATA_DIR`, `DIST_HOST_PORT`,
  `DIST_IMAGE_REPO`, `DIST_IMAGE_TAG`, `DIST_IMAGE_VERSION` (shell env or
  `deploy/.env`). `DIST_IMAGE_REPO` defaults to the local-build placeholder
  `app-update-platform/dist-publisher`; `DIST_IMAGE_TAG` defaults to `latest`.
- After editing `deploy/dist-publisher.env`, recreate the container:
  `docker compose -f deploy/docker-compose.yml up -d --force-recreate`
  (`restart` does not reload `env_file`).
- OpenResty: keep `deploy/openresty/app-dist.conf` (static alias from
  `/srv/app-dist` + `/api/` proxy to `127.0.0.1:8081`), or set
  `DIST_SERVE_STATIC=true` in the env file and reverse-proxy the whole
  `download.<main-domain>` host to the container (see `deploy/README.md`
  section 4.1.4).

## Docker Hub publish & pull

`.github/workflows/docker-publish.yml` publishes a multi-arch image
(`linux/amd64` + `linux/arm64`) to Docker Hub on `v*` tag pushes or manual
`workflow_dispatch` (input `version`). Image name:
`<DOCKERHUB_USERNAME>/app-update-platform:<version>` (+ `latest` for stable
versions only; prerelease `X.Y.Z-*` never updates `latest`).

- Required GitHub repository secrets (Settings → Secrets and variables →
  Actions): `DOCKERHUB_USERNAME` (Docker Hub username) and `DOCKERHUB_TOKEN`
  (Docker Hub Access Token with **Read & Write** permission). The `prepare`
  job fails with a clear `::error::` annotation if either is missing; no
  username or token is hardcoded in the repository.
- Publish:
  ```bash
  git tag v0.1.0 && git push origin v0.1.0    # version = tag minus leading v
  ```
  or GitHub → Actions → **Docker publish** → **Run workflow** → `version`
  (e.g. `0.1.0` or `1.2.3-rc.1`; a leading `v` is stripped).
- The `test` job (`go vet ./...` + `go test -race -count=1 ./...`) gates the
  build; each architecture is pushed by digest and merged into a multi-arch
  manifest, then verified with `docker buildx imagetools inspect`.
- Pull and deploy on the ECS (compose keeps local `--build` too):

  ```bash
  DIST_IMAGE_REPO="<DOCKERHUB_USERNAME>/app-update-platform" DIST_IMAGE_TAG="<version>" \
    docker compose -f deploy/docker-compose.yml pull
  DIST_IMAGE_REPO="<DOCKERHUB_USERNAME>/app-update-platform" DIST_IMAGE_TAG="<version>" \
    docker compose -f deploy/docker-compose.yml up -d --no-build --force-recreate
  ```

  The `--force-recreate` reloads `deploy/dist-publisher.env` (for example a
  newly added `DIST_ADMIN_TOKEN_SHA256`); after upgrading, verify
  `https://download.<main-domain>/admin` login and `/api/v1/health`.

  `DIST_IMAGE_REPO` defaults to the placeholder
  `app-update-platform/dist-publisher` (local build only); always set it to
  `<DOCKERHUB_USERNAME>/app-update-platform` when pulling from Docker Hub, and
  pin `DIST_IMAGE_TAG` to an explicit version. Full details:
  [`deploy/README.md` section 4.2](../deploy/README.md#42-docker-hub-image-publishing-and-pull-based-deployment).

## Publish

```bash
export DIST_BASE_URL="https://download.<main-domain>"
export DIST_TOKEN="<plaintext token>"          # prefer env over --token

scripts/publish-dist.sh \
  --product mytoken --platform mac --channel stable --version 6.5.8 \
  --arch arm64 --file ./MyToken-6.5.8-arm64.dmg \
  --notes-file ./release-notes.md \
  --release-page-url "https://github.com/dick86114/MyToken/releases/tag/v6.5.8"
```

- Exit codes: `0` ok, `2` usage, `3` auth, `4` conflict, `5` rejected,
  `6` server error, `7` network.
- Re-running identical content is idempotent (`HTTP 200`); different content
  for an existing version returns `409` — use `--allow-replace true` only when
  intentionally replacing a version. Replacing the content of the version
  currently referenced by `latest.json` requires a non-historical publish (so
  `latest.json` is updated atomically with the files); `--historical true`
  combined with `--allow-replace true` on a version referenced by any
  `latest.json` returns `409 latest_version_conflict` and changes nothing.
  `--historical true` + `--allow-replace true` is allowed for versions no
  `latest.json` references (or when the content is identical).
- The same script is wrapped by the composite action
  `actions/publish-dist/action.yml`.

## Release history index (`history.json`)

Each channel directory also serves a public static history index at
`/manifests/<product>/<platform>/<channel>/history.json` (`application/json`,
`Cache-Control: no-cache`, no authentication; schema in
[`docs/protocol.md` §3.1](protocol.md#31-release-history-index-historyjson)).
It is rebuilt after every publish, rollback, release PATCH, profile update and
icon change, and contains releases sorted semver-descending (max 100, no
assets).

Upgrading to **0.2.1** automatically backfills `history.json` for existing
`manifests/<product>/<platform>/<channel>` directories on startup (for example
versions 6.5.8 and 6.5.9 already published), so no re-publish is needed. A
failure in one directory is logged (`failed to backfill history index`) and
never blocks startup. `history.json` only lists versions synchronized to the
distribution platform; older GitHub-only versions remain available on GitHub.

Verify after upgrading or publishing:

```bash
curl -fsS -o /dev/null -w '%{http_code} %{content_type}\n' \
  "$DIST_BASE_URL/manifests/mytoken/mac/stable/history.json"   # 200 application/json
curl -fsS -D - -o /dev/null \
  "$DIST_BASE_URL/manifests/mytoken/android/stable/history.json" | grep -i '^cache-control'   # no-cache
curl -fsS "$DIST_BASE_URL/manifests/mytoken/mac/stable/history.json" | head -c 400
```

## Rollback to a previous version

```bash
curl -fsS -H "Authorization: Bearer $DIST_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"product":"mytoken","platform":"mac","channel":"stable","version":"6.5.7"}' \
  "$DIST_BASE_URL/api/v1/rollback"
```

This atomically points `latest.json` at the existing
`versions/6.5.7.json` and regenerates `/p/mytoken/`.

## Management console (`/admin`) and admin API

Enable the management API by setting `DIST_ADMIN_TOKEN_SHA256` to the SHA-256
of the admin password (never store the plaintext in the env file, repository
or logs; only the 64-character lowercase hex hash goes in):

```bash
printf '%s' 'your-admin-password' | sha256sum | awk '{print $1}'   # macOS: shasum -a 256
```

Restart the service after adding it (`systemctl restart dist-publisher`, or
`docker compose -f deploy/docker-compose.yml up -d --force-recreate`). Serve
the built admin SPA from `DIST_ADMIN_STATIC_DIR` (default
`/usr/local/share/dist-admin`; the integration image copies `admin-web/dist`
there) and proxy `/admin` to `127.0.0.1:8081` in OpenResty
(`deploy/openresty/app-dist.conf`). Sessions are in memory, so a restart logs
everyone out.

Docker Compose upgrade steps: update `deploy/dist-publisher.env` first (add
`DIST_ADMIN_TOKEN_SHA256`), then `docker compose -f deploy/docker-compose.yml
pull && docker compose -f deploy/docker-compose.yml up -d --force-recreate`,
and verify by opening `https://download.<main-domain>/admin` and signing in
with the plaintext password.

Quick curl smoke (cookie jar in a temp file):

```bash
BASE="http://127.0.0.1:8081"   # or https://download.<main-domain>
JAR="$(mktemp)"
curl -fsS -c "$JAR" -H 'Content-Type: application/json' \
  -d '{"token":"your-admin-password"}' "$BASE/api/v1/admin/login"
curl -fsS -b "$JAR" "$BASE/api/v1/admin/session"
curl -fsS -b "$JAR" "$BASE/api/v1/admin/products"
curl -fsS -b "$JAR" "$BASE/api/v1/admin/products/mytoken/releases"
# Edit product profile -> regenerates /p/<product>/
curl -fsS -b "$JAR" -X PUT -H 'Content-Type: application/json' \
  -d '{"name":"MyToken","tagline":"...","websiteURL":"https://github.com/dick86114/MyToken","releasesURL":"https://github.com/dick86114/MyToken/releases"}' \
  "$BASE/api/v1/admin/products/mytoken/profile"
# Upload icon (PNG/JPEG <= 512 KiB) / remove it
curl -fsS -b "$JAR" -F 'file=@./icon.png' "$BASE/api/v1/admin/products/mytoken/icon"
curl -fsS -b "$JAR" -X DELETE "$BASE/api/v1/admin/products/mytoken/icon"
# Edit notes / displayName / rename a file (old URL stays valid)
curl -fsS -b "$JAR" -X PATCH -H 'Content-Type: application/json' \
  -d '{"notes":"new notes","assets":[{"arch":"arm64","filename":"MyToken-6.5.8-arm64.dmg","displayName":"macOS · Apple Silicon (arm64)"}]}' \
  "$BASE/api/v1/admin/products/mytoken/releases/mac/stable/6.5.8"
# Manual publish (multipart, same response as POST /api/v1/publish)
curl -fsS -b "$JAR" -F platform=mac -F channel=stable -F version=6.5.8 -F arch=arm64 \
  -F notes='release notes' -F file=@./MyToken-6.5.8-arm64.dmg \
  "$BASE/api/v1/admin/products/mytoken/publish"
# Rollback / set current
curl -fsS -b "$JAR" -H 'Content-Type: application/json' \
  -d '{"platform":"mac","channel":"stable","version":"6.5.7"}' \
  "$BASE/api/v1/admin/products/mytoken/rollback"
```

Admin scripts may also authenticate with `Authorization: Bearer <admin
password>` instead of the session cookie. Login failures are rate-limited per
IP (10 failures / 5 minutes → `429 rate_limited`). `/admin` is proxied to Go
by `deploy/openresty/app-dist.conf`; `/api/` allows all methods and Go
validates each endpoint. Icons are served from `/p/<product>/assets/icon-*`
with immutable caching.

Products can come from `DIST_TOKENS` (`source: "env"`) or from the registry at
`/srv/app-dist/products/<product>.json` (`source: "registry"`, mode 0600,
hashes only). Registry tokens are shown once and take effect immediately:

```bash
# Add a product -> 201 {"product","token","profile"}; save the token now (shown only once)
curl -fsS -b "$JAR" -H 'Content-Type: application/json' \
  -d '{"product":"newapp","name":"New App","tagline":"...","websiteURL":"https://example.com"}' \
  "$BASE/api/v1/admin/products"
# Rotate a registry product token -> old token stops working immediately
curl -fsS -b "$JAR" -X POST "$BASE/api/v1/admin/products/newapp/token/rotate"
# Env-managed products cannot be rotated here: 409 env_managed_product (edit DIST_TOKENS + restart)

# Retention policy (defaults: keepVersions=5, keepDays=0=off, autoCleanup=true)
curl -fsS -b "$JAR" "$BASE/api/v1/admin/products/mytoken/retention"
curl -fsS -b "$JAR" -X PUT -H 'Content-Type: application/json' \
  -d '{"keepVersions":10,"keepDays":30,"autoCleanup":true}' \
  "$BASE/api/v1/admin/products/mytoken/retention"
# Storage usage, cleanup preview/execute, version deletion and orphan sweep
curl -fsS -b "$JAR" "$BASE/api/v1/admin/products/mytoken/storage"
curl -fsS -b "$JAR" -H 'Content-Type: application/json' -d '{"dryRun":true}' \
  "$BASE/api/v1/admin/products/mytoken/cleanup"
curl -fsS -b "$JAR" -H 'Content-Type: application/json' -d '{"dryRun":false}' \
  "$BASE/api/v1/admin/products/mytoken/cleanup"
curl -fsS -b "$JAR" -X DELETE "$BASE/api/v1/admin/products/mytoken/releases/mac/6.5.7"
#   (version delete route: /releases/{platform}/{version}; latest versions -> 409 version_is_latest)
curl -fsS -b "$JAR" -H 'Content-Type: application/json' -d '{"dryRun":true}' \
  "$BASE/api/v1/admin/products/mytoken/sweep"
# Usage analytics (days 1-365, default 30): totals, daily, versions, adoption,
# retention, funnel, downloads/checks, telemetry summary (aggregates only)
curl -fsS -b "$JAR" "$BASE/api/v1/admin/products/mytoken/analytics?days=30"
# Simulate an anonymous heartbeat (public, JSON <= 4 KiB, 120/min/IP -> 429)
curl -fsS -o /dev/null -w '%{http_code}\n' -H 'Content-Type: application/json' \
  -d '{"schemaVersion":1,"product":"mytoken","platform":"mac","installId":"11111111-1111-4111-8111-111111111111","appVersion":"6.6.0","versionCode":0,"arch":"arm64","osVersion":"26.1","locale":"zh-CN"}' \
  "$BASE/api/v1/telemetry"   # 204
```

Analytics data lives under `/srv/app-dist/analytics/` (mode 0700, files 0600):

- `installs/<product>.json` — hashed install records (`installKey =
  sha256(installId)[:32]`); records whose `lastSeen` is older than **365 days**
  are pruned at startup and on every heartbeat upsert.
- `daily/<product>/<YYYY-MM-DD>.json` — UTC+8 daily aggregates (active map,
  update events, download/check counters); files older than the **400-day**
  retention window (including today) are removed at startup.

No plaintext IP, `User-Agent` or `installId` is written to these files; logs
for `/api/v1/telemetry`, `/files/` and `/manifests/` omit the remote address.
Server-side download and update-check counters are recorded **only when
`DIST_SERVE_STATIC=true`** (Go serves `/files/` and `/manifests/`); with the
default `false` (OpenResty serves static paths directly) those two rankings
stay empty and no OpenResty log-based counter is configured. Heartbeat-driven
metrics work in both modes. Analytics write failures only log and never affect
downloads, update checks, publish or cleanup.

Automatic cleanup runs once at startup and after every publish for products
with `autoCleanup=true`; versions outside the policy (newest `keepVersions`,
within `keepDays` when enabled, or referenced by any channel's latest) are
removed from `manifests/` and `files/`. Cleanup/deletion runs under the
per-product lock, rejects symlinks/out-of-root paths, and never deletes a
version referenced by any channel's `latest.json`.

## Health & logs

```bash
curl -fsS http://127.0.0.1:8081/api/v1/health       # on the ECS host
sudo journalctl -u dist-publisher -n 100 --no-pager  # logs contain no tokens
sudo systemctl restart dist-publisher                # after env changes

# Docker Compose
docker compose -f deploy/docker-compose.yml ps
docker compose -f deploy/docker-compose.yml logs -n 100 dist-publisher
docker compose -f deploy/docker-compose.yml up -d --force-recreate   # after env changes
```

## Token rotation

For registry products created in the console/API, rotate from the management
console or `POST /api/v1/admin/products/{product}/token/rotate`: the new token
is returned once, only its SHA-256 hash is stored in
`/srv/app-dist/products/<product>.json`, and the old token stops working
immediately (no restart needed). Update the CI secret (`DIST_PUBLISH_TOKEN`)
with the new plaintext token.

For env-managed products (`DIST_TOKENS`), the API returns
`409 env_managed_product`; rotate through the environment instead:

1. Generate new token + hash: `printf '%s' "$NEW_TOKEN" | sha256sum`.
2. Update `DIST_TOKENS` in `/etc/app-dist/dist-publisher.env` (mode 600).
   Docker Compose: `deploy/dist-publisher.env`.
3. `sudo systemctl restart dist-publisher`.
   Docker Compose: `docker compose -f deploy/docker-compose.yml up -d --force-recreate`.
4. Update the GitHub Actions secret (`DIST_PUBLISH_TOKEN`).
5. Confirm publish works and the old token gets `401`.

## Backup & rollback (summary)

- Back up `/srv/app-dist/manifests`, `/srv/app-dist/profiles`,
  `/srv/app-dist/products` (registry token hashes, mode 600),
  `/srv/app-dist/settings` (retention policies), `/srv/app-dist/analytics`
  (anonymous usage aggregates/hashed installs; 365/400-day self-pruning) and
  `/srv/app-dist/public` daily (profiles hold product names/taglines/links and
  icon references; uploaded icons live under `public/p/<product>/assets/`),
  `/srv/app-dist/files` periodically, and `/etc/app-dist/dist-publisher.env`
  root-only.
- **Analytics note**: `analytics/installs/` keeps install records for 365 days
  and `analytics/daily/` keeps UTC+8 daily files for 400 days; both are
  recreated automatically if missing. Download/update-check counters require
  `DIST_SERVE_STATIC=true`; when `false` only heartbeat-based metrics are
  populated. Backup failures or restoring `analytics/` never break publishing,
  downloads or update checks.
- **Retention warning**: automatic cleanup (default on: keep newest 5 versions
  plus any channel's latest; optional `keepDays`) deletes older version
  manifests and installers from `/srv/app-dist/manifests` and
  `/srv/app-dist/files` at startup and after every publish. Archive older
  versions in your backup pipeline, or raise `keepVersions`/`keepDays` / set
  `autoCleanup=false` via `PUT /api/v1/admin/products/{product}/retention`
  before relying on old installers.
- Deployment rollback: remove `app-dist.conf` from the OpenResty include dir,
  `openresty -t && openresty -s reload`, then `systemctl disable --now
  dist-publisher`; keep `/srv/app-dist` for inspection. Docker Compose:
  `docker compose -f deploy/docker-compose.yml down` keeps `/srv/app-dist` and
  `deploy/dist-publisher.env`; roll back by starting a previous image tag
  (`DIST_IMAGE_TAG=... up -d --no-build`, pulling a previous published tag
  with `DIST_IMAGE_REPO=<DOCKERHUB_USERNAME>/app-update-platform` first, or
  rebuild from an older commit).
- See [`deploy/README.md`](../deploy/README.md) for exact commands.

## Related documents

- [`docs/protocol.md`](protocol.md) — manifest schema, public + management
  API, error codes, URL rules, landing page rules, security model.
- [`deploy/README.md`](../deploy/README.md) — reconnaissance, installation,
  OpenResty/systemd setup, backup, rollback.
