# dist-publisher Deployment & Rollback Runbook

This runbook installs the app update distribution platform on an Alibaba Cloud
ECS instance that already runs OpenResty. It contains **templates and
placeholders only** — replace `download.example.com`, certificate paths and
token hashes before running anything. No real secrets belong in this repository.

The deployment itself is a separate step (P5) and requires explicit owner
confirmation and access. The commands below are written to be safe to run in
the order shown:

1. Read-only reconnaissance (changes nothing).
2. Backups.
3. Additive installation (new files only; existing sites untouched).
4. Validation (`openresty -t`) and reload.
5. Verification and rollback plan.

Two deployment flavours are supported for the same Go service and the same
`/srv/app-dist` data directory:

- **systemd binary** (sections 3–4 + 5) — the original setup;
- **Docker Compose** (section 4.1) — hardened container built from the
  repository's root `Dockerfile`, with the same OpenResty template or a
  single reverse-proxy mode (`DIST_SERVE_STATIC=true`). The same image can
  also be pulled from Docker Hub instead of built locally (section 4.2).

Pick one per host; do not run both against the same `/srv/app-dist` and port
at the same time.

## 1. Architecture recap

```
Internet ──HTTPS──▶ OpenResty (443, server_name download.<main-domain>)
                     ├─ /manifests/  → static /srv/app-dist/manifests/   (no-cache, GET/HEAD)
                     ├─ /files/      → static /srv/app-dist/files/       (immutable, GET/HEAD)
                     ├─ /p/          → static /srv/app-dist/public/p/    (landing pages + /assets/icon-*)
                     ├─ /api/        → proxy_pass http://127.0.0.1:8081  (publish/rollback + /api/v1/admin/*, streamed)
                     ├─ /admin       → proxy_pass http://127.0.0.1:8081  (management SPA, DIST_ADMIN_STATIC_DIR)
                     └─ /            → 302 /p/<first-product>/
                                    dist-publisher (127.0.0.1:8081, user appdist)
                                      └─ writes /srv/app-dist/{files,manifests,profiles,products,settings,analytics,public,tmp}
```

The Go service is only reachable on loopback. Only 80/443 are exposed in the
security group; never open 8081.

Anonymous usage analytics adds `/srv/app-dist/analytics/` (mode 0700, files
0600): `installs/<product>.json` holds hashed install records (365-day
retention) and `daily/<product>/<YYYY-MM-DD>.json` holds UTC+8 daily aggregates
(400-day retention); both are logged-only on write failure and never block
downloads, update checks, publish or cleanup. Server-side download and
update-check counters (web/app download ranking, `MyToken/<semver>` update
checks) are only counted when Go serves `/files/` and `/manifests/`, i.e.
`DIST_SERVE_STATIC=true` (Docker Compose OpenResty option 2 / local dev).
With the default `false` (OpenResty serves static paths directly) these two
counters remain empty; heartbeat-based active/version/retention metrics still
work, and no OpenResty-side counter is configured.

With Docker Compose (section 4.1) the same picture holds: the container runs
as UID/GID `10001`, the host directory `/srv/app-dist` is bind-mounted as the
data root, and the container port `8081` is published only on host loopback
(`127.0.0.1:${DIST_HOST_PORT:-8081}`).

## 2. Read-only reconnaissance

Run these first and save the output to the change record. They do not modify
anything. Do **not** print private keys.

```bash
# OpenResty build, prefix and include directories
openresty -V 2>&1
openresty -T 2>/dev/null | grep -nE '^\s*(include|server_name|listen|ssl_certificate)' | head -80

# Where site configs live (common include dirs)
ls -la /usr/local/openresty/nginx/conf/ /usr/local/openresty/nginx/conf/conf.d/ 2>/dev/null

# Existing listeners and who owns 80/443
ss -ltnp | grep -E ':(80|443|8081)\b' || true

# Service manager and current state
systemctl status openresty --no-pager 2>/dev/null || systemctl status nginx --no-pager 2>/dev/null || true

# Disk space and data root state
df -h /srv / 2>/dev/null
ls -la /srv /srv/app-dist 2>/dev/null || true

# Existing certificate files (paths only, never cat the private key)
openresty -T 2>/dev/null | grep -E 'ssl_certificate(_key)?\s' | sed 's/^[[:space:]]*//'

# Firewall / security group hint (host firewall)
(iptables -S 2>/dev/null || nft list ruleset 2>/dev/null) | head -40 || true

# Go toolchain availability for building the binary (or build on a workstation)
go version 2>/dev/null || true
```

Decide and record:

- Which include directory is loaded by the `http {}` block (for `app-dist.conf`).
- Whether to reuse an existing wildcard/host certificate for
  `download.<main-domain>` or issue a new one with the existing ACME tooling.
- The exact `openresty` binary path and reload command (`openresty -s reload`
  or `systemctl reload openresty`).
- Free space under `/srv` (installers can be hundreds of MiB each).

## 3. Build the binary

Build on a workstation or CI (Linux amd64 or arm64 as appropriate):

```bash
cd server
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags "-s -w -X main.version=$(git describe --tags --always --dirty)" \
  -o dist-publisher ./cmd/dist-publisher
# arm64 hosts: GOARCH=arm64
sha256sum dist-publisher
```

Copy the binary to the ECS (e.g. `scp dist-publisher <user>@<ecs>:/tmp/`).

## 4. Prepare user, directories and configuration (ECS)

```bash
# Dedicated unprivileged system user
sudo useradd --system --home-dir /srv/app-dist --shell /usr/sbin/nologin appdist 2>/dev/null || true

# Data root: world-readable static output, writable only by appdist
sudo install -d -m 755 -o appdist -g appdist /srv/app-dist
sudo install -d -m 755 -o appdist -g appdist /srv/app-dist/files /srv/app-dist/manifests /srv/app-dist/profiles /srv/app-dist/public /srv/app-dist/public/p
sudo install -d -m 700 -o appdist -g appdist /srv/app-dist/tmp /srv/app-dist/products /srv/app-dist/settings /srv/app-dist/analytics

# Config directory and env file (root-owned, mode 600; systemd reads it as root)
sudo install -d -m 755 /etc/app-dist
sudo install -m 600 -o root -g root deploy/dist-publisher.env.example /etc/app-dist/dist-publisher.env
```

Generate a per-product token and its hash. Keep the plaintext token only in the
GitHub Actions secret (`DIST_PUBLISH_TOKEN`); put only the hash in the env file.

```bash
TOKEN="$(openssl rand -hex 32)"
printf '%s' "$TOKEN" | sha256sum | awk '{print $1}'   # -> paste into DIST_TOKENS
# Store $TOKEN in the GitHub repository secret now; do not write it to a file.
```

Edit `/etc/app-dist/dist-publisher.env`:

- `DIST_BASE_URL=https://download.<main-domain>`
- `DIST_TOKENS=mytoken=<sha256-of-token>` (one entry per product, comma separated)
- `DIST_PRODUCT_NAMES=mytoken=MyToken` (optional initial display name)
- `DIST_ADMIN_TOKEN_SHA256=<sha256-of-admin-password>` (optional; enables
  `/admin` and `/api/v1/admin/*`; generate with
  `printf '%s' 'your-admin-password' | sha256sum | awk '{print $1}'` —
  `shasum -a 256` on macOS; only the hash goes in the env file, never the
  plaintext in the repository or logs; leave unset to keep the management API
  disabled)
- `DIST_ADMIN_STATIC_DIR` (optional, default `/usr/local/share/dist-admin`;
  directory with the built admin SPA `index.html` + `assets/`)
- Leave `DIST_SERVE_STATIC` unset/false in production.

Install the binary and systemd unit:

```bash
sudo install -m 755 -o root -g root dist-publisher /usr/local/bin/dist-publisher
sudo install -m 644 deploy/dist-publisher.service /etc/systemd/system/dist-publisher.service
sudo systemctl daemon-reload
sudo systemctl enable --now dist-publisher
```

Verify the service:

```bash
systemctl status dist-publisher --no-pager
journalctl -u dist-publisher -n 50 --no-pager
ss -ltnp | grep 8081            # must show 127.0.0.1:8081 only
curl -fsS http://127.0.0.1:8081/api/v1/health   # {"status":"ok"}
```

If it fails to start, check: env file permissions/syntax, `/srv/app-dist`
ownership (`appdist:appdist`), hash length (64 hex), and `journalctl`.

## 4.1 Docker Compose deployment (alternative to sections 3–4)

Instead of installing the binary and systemd unit (sections 3–4), run
dist-publisher as a hardened container with Docker Compose. This requires
Docker Engine with the Compose v2 plugin (`docker compose`) on the host; the
image is built locally from this repository's root `Dockerfile`
(multi-stage `golang:1.22-alpine` static binary with `CGO_ENABLED=0` +
`node:22-alpine` build of `admin-web/` → `alpine:3.20` runtime, non-root user
`appdist` UID/GID `10001`; the built SPA is copied to
`/usr/local/share/dist-admin` and `DIST_ADMIN_STATIC_DIR` defaults there).
The systemd deployment remains supported; pick one or the other per host.

### 4.1.1 Prepare directories and configuration

The container runs as UID/GID `10001` and writes under `/srv/app-dist`
(`files/`, `manifests/`, `profiles/`, `products/`, `settings/`, `analytics/`,
`public/`, `tmp/`). `deploy/docker-compose.yml`
bind-mounts host `/srv/app-dist` there by default; override the host path with
`DIST_HOST_DATA_DIR=/path` (shell environment or `deploy/.env`).

```bash
# Data root owned by the container user. dist-publisher creates and chmods
# the subdirectories on startup (dirs 0755; tmp/products/settings/analytics
# 0700; output files are written with explicit 0644, product registry and
# analytics files 0600), so pre-creating them is optional but makes ownership
# explicit and is required if you want OpenResty to read them right away.
sudo install -d -m 755 -o 10001 -g 10001 \
  /srv/app-dist /srv/app-dist/files /srv/app-dist/manifests \
  /srv/app-dist/profiles /srv/app-dist/public /srv/app-dist/public/p
sudo install -d -m 700 -o 10001 -g 10001 /srv/app-dist/tmp /srv/app-dist/products /srv/app-dist/settings /srv/app-dist/analytics
# Equivalent, if the directory already exists (e.g. migrating from systemd):
#   sudo chown -R 10001:10001 /srv/app-dist

# Env file loaded by compose (gitignored, mode 600). Hashes only.
install -m 600 deploy/dist-publisher.env.example deploy/dist-publisher.env
```

Edit `deploy/dist-publisher.env`:

- `DIST_BASE_URL=https://download.<main-domain>`
- `DIST_TOKENS=mytoken=<sha256-of-token>` (one entry per product)
- `DIST_PRODUCT_NAMES=mytoken=MyToken` (optional initial display name)
- `DIST_ADMIN_TOKEN_SHA256=<sha256-of-admin-password>` (optional; enables the
  management console and `/api/v1/admin/*`; see section 4.1.7)
- `DIST_ADMIN_STATIC_DIR` (optional, default `/usr/local/share/dist-admin`,
  where the image already bakes in the built `admin-web` SPA)
- Compose loads the whole `env_file` into the container, so
  `DIST_ADMIN_TOKEN_SHA256` and `DIST_ADMIN_STATIC_DIR` need no edit to
  `deploy/docker-compose.yml`.
- Keep `DIST_LISTEN_ADDR=127.0.0.1:8081` and `DIST_DATA_DIR=/srv/app-dist`
  unchanged. Compose's `environment:` overrides `DIST_LISTEN_ADDR` to
  `0.0.0.0:8081` inside the container and pins `DIST_DATA_DIR=/srv/app-dist`
  (the container-side mount point).
- Keep `DIST_SERVE_STATIC` unset/false for OpenResty option ① below, or set
  `DIST_SERVE_STATIC=true` for option ②.

The file must live at `deploy/dist-publisher.env` because compose resolves
`env_file: ./dist-publisher.env` relative to `deploy/docker-compose.yml`.
Never commit it — `*.env` is gitignored (only `*.env.example` is tracked).

### 4.1.2 Build and start

To run a prebuilt image published to Docker Hub instead of building locally,
see section 4.2. To build locally, from the repository root:

```bash
# Optional: stamp the binary, startup log and OCI label with a version
DIST_IMAGE_VERSION="$(git describe --tags --always --dirty)" \
  docker compose -f deploy/docker-compose.yml up -d --build
# or simply:
docker compose -f deploy/docker-compose.yml up -d --build
```

The compose file provides:

- build context: repository root (`..`) with `Dockerfile` at the root (the
  root `.dockerignore` whitelists `server/` plus the `admin-web/` build inputs
  — `package.json`, `package-lock.json`, `index.html`, `tsconfig.json`,
  `vite.config.ts` and `src/` — and excludes `admin-web/node_modules`,
  `admin-web/dist` and local artifacts);
- container listens on `0.0.0.0:8081`; host port is published only on
  loopback: `127.0.0.1:${DIST_HOST_PORT:-8081}:8081` (override with
  `DIST_HOST_PORT=...`);
- data volume `${DIST_HOST_DATA_DIR:-/srv/app-dist}:/srv/app-dist`;
- `restart: unless-stopped`, `stop_grace_period: 30s`;
- `read_only: true` root filesystem + a 16 MiB `tmpfs` on `/tmp`
  (uploads stream to `/srv/app-dist/tmp` and atomic writes land beside their
  targets under `/srv/app-dist`, so the tmpfs is only a safety net);
- `cap_drop: [ALL]` and `security_opt: [no-new-privileges:true]`;
- healthcheck `wget -qO- http://127.0.0.1:8081/api/v1/health` every 15 s
  (same as the image's `HEALTHCHECK` and the systemd setup's health probe);
- `json-file` log rotation (10 MiB × 5 files).

### 4.1.3 Verify

```bash
docker compose -f deploy/docker-compose.yml ps             # Up ... (healthy)
docker inspect --format '{{.State.Health.Status}}' dist-publisher   # healthy
curl -fsS http://127.0.0.1:8081/api/v1/health              # {"status":"ok"}
ss -ltnp | grep 8081                                       # 127.0.0.1:8081 only
docker compose -f deploy/docker-compose.yml logs --tail=50 dist-publisher
```

Startup logs show `addr`, `data_dir`, `products`, `serve_static` and
`version`; request logs show method/path/status — never tokens or
`Authorization` headers.

Optional publish smoke against the loopback port (works in either OpenResty
mode; it writes into `/srv/app-dist`):

```bash
export DIST_BASE_URL="http://127.0.0.1:8081"
export DIST_TOKEN="<plaintext token>"
printf 'test release notes\n' > /tmp/notes.md
scripts/publish-dist.sh \
  --product mytoken --platform mac --channel stable --version 0.0.1 \
  --arch arm64 --file ./test.dmg --notes-file /tmp/notes.md

# With DIST_SERVE_STATIC=false the read paths are served by OpenResty (not on
# 8081); with DIST_SERVE_STATIC=true they answer on 8081 as well:
curl -fsS http://127.0.0.1:8081/manifests/mytoken/mac/stable/latest.json
curl -fsS http://127.0.0.1:8081/p/mytoken/
# In both modes the files are in the host data directory:
ls -la /srv/app-dist/manifests/mytoken/mac/stable/
```

### 4.1.4 OpenResty integration — two options

The OpenResty template `deploy/openresty/app-dist.conf` works for both
options (it proxies `/admin` and all `/api/` methods to Go, which validates
methods per endpoint, and serves `/manifests/` `/files/` `/p/` as static
aliases). Choose the option that matches where OpenResty runs.

#### Option ① (recommended): static `alias` + `/api/` reverse proxy

Keep `DIST_SERVE_STATIC=false` (default) and use `deploy/openresty/app-dist.conf`
as described in section 5:

- OpenResty serves `/manifests/`, `/files/` and `/p/` directly from
  `/srv/app-dist/...` on the host — it must be able to read the directory
  (directories 0755, files 0644; dist-publisher sets these modes itself);
- OpenResty proxies `/api/` (including `/api/v1/health` and
  `/api/v1/admin/*`) and `/admin` to `http://127.0.0.1:8081`, where compose
  publishes the container port on host loopback (the management SPA is baked
  into the image at `/usr/local/share/dist-admin`, so OpenResty does not need
  the data directory to serve `/admin`);
- if OpenResty itself runs in a container, mount the same host directory into
  it read-only at the same path
  (`-v /srv/app-dist:/srv/app-dist:ro`), and see the networking note below for
  the `/api/` proxy target.

#### Option ②: container serves the read paths (`DIST_SERVE_STATIC=true`)

Use this when OpenResty runs in a container and/or you do not want to mount
`/srv/app-dist` into OpenResty. Set in `deploy/dist-publisher.env`:

```ini
DIST_SERVE_STATIC=true
```

and recreate the container so the env change takes effect:

```bash
docker compose -f deploy/docker-compose.yml up -d --force-recreate
```

dist-publisher now serves `GET`/`HEAD` for `/manifests/`, `/files/` and `/p/`
itself:

- `/files/` responses carry `Cache-Control: public, max-age=31536000,
  immutable`; `/manifests/` and `/p/` carry `Cache-Control: no-cache`; all
  include `X-Content-Type-Options: nosniff`;
- `http.ServeContent` adds `Content-Length`, `Last-Modified`, conditional
  requests (`If-Modified-Since`) and `Range` / `206 Partial Content`, so
  large installer downloads and resume work;
- read paths are strictly read-only: any method other than `GET`/`HEAD`
  returns `405`, directory listings are never generated, unknown paths return
  `404`, and path traversal is rejected;
- `/api/v1/health` is unaffected.

OpenResty then reverse-proxies the whole `download.<main-domain>` host to the
container, letting Go validate `/api/` methods per endpoint and keeping read paths GET/HEAD-only:

```nginx
server {
    listen 443 ssl http2;
    server_name download.example.com;                 # placeholder
    ssl_certificate     /etc/openresty/ssl/download.example.com.fullchain.pem;
    ssl_certificate_key /etc/openresty/ssl/download.example.com.key;
    # ... remaining TLS settings as in deploy/openresty/app-dist.conf ...

    client_max_body_size 1024m;        # matches the publish body limit
    autoindex off;

    location = /api/v1/health {
        limit_except GET HEAD { deny all; }
        proxy_pass http://127.0.0.1:8081;             # see networking note
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }

    # Publish/rollback + management API: Go validates methods per endpoint
    # (GET/HEAD/POST/PUT/PATCH/DELETE); uploads are streamed, aligned timeouts.
    location /api/ {
        client_body_timeout 600s;
        proxy_request_buffering off;
        proxy_buffering off;
        proxy_read_timeout 300s;
        proxy_send_timeout 600s;
        proxy_http_version 1.1;
        proxy_pass http://127.0.0.1:8081;             # see networking note
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }

    # Management SPA served by dist-publisher from DIST_ADMIN_STATIC_DIR.
    location /admin {
        proxy_http_version 1.1;
        proxy_pass http://127.0.0.1:8081;             # see networking note
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }

    location = / { return 302 /p/mytoken/; }          # placeholder product

    # Read paths served by dist-publisher (GET/HEAD only).
    location / {
        limit_except GET HEAD { deny all; }
        proxy_http_version 1.1;
        proxy_pass http://127.0.0.1:8081;             # see networking note
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }
}
```

Caching note for option ②: dist-publisher sets the same cache headers as the
template, but has no gzip or `sendfile`/`aio` tuning; for very busy download
hosts option ① remains the better choice. Both options keep the container
port published only on `127.0.0.1`.

**OpenResty/container networking note.** `127.0.0.1:8081` is the host loopback
where compose publishes the port. That works directly when OpenResty runs on
the host (or in a container with `network_mode: host` on Linux). If OpenResty
runs in a bridge-networked container, `127.0.0.1` there is the OpenResty
container itself — instead put both containers on a shared Docker network and
proxy to the compose service name `http://dist-publisher:8081`:

```yaml
# deploy/docker-compose.yml (or a compose override)
networks:
  default:
    name: app-dist
```

```bash
docker network connect app-dist <openresty-container>
# in the OpenResty container's own compose file:
#   networks: { app-dist: { external: true } }
```

Inside that user-defined network dist-publisher listens on `0.0.0.0:8081` and
is reachable as `dist-publisher:8081`; the host publish stays loopback-only,
so the container port is not exposed publicly. (Using the Docker bridge
gateway/host IP does not work for a port published on `127.0.0.1` only.)

### 4.1.5 Updating the image

```bash
git pull --ff-only
DIST_IMAGE_VERSION="$(git describe --tags --always --dirty)" \
  docker compose -f deploy/docker-compose.yml up -d --build
docker compose -f deploy/docker-compose.yml ps
curl -fsS http://127.0.0.1:8081/api/v1/health
```

To update from a published Docker Hub image instead of rebuilding locally, see
section 4.2.3 (`pull` + `up -d --no-build --force-recreate` with an explicit
`DIST_IMAGE_TAG`); `--force-recreate` reloads `deploy/dist-publisher.env` when
you add or change variables such as `DIST_ADMIN_TOKEN_SHA256`.

`up -d --build` rebuilds the image and recreates the changed container; the
bind-mounted `/srv/app-dist` and `deploy/dist-publisher.env` are untouched, so
manifests, installers, landing pages and token hashes are preserved. Downtime
is a few seconds (the host port is loopback-only anyway).

Tag images before updating so you can roll back:

```bash
docker tag app-update-platform/dist-publisher:latest \
  app-update-platform/dist-publisher:v0.0.1
```

### 4.1.6 Backup and rollback (Docker Compose)

Backups back up the same host paths as section 7:

```bash
STAMP="$(date +%Y%m%d-%H%M%S)"
sudo install -d -m 700 /var/backups/app-dist
sudo tar -czf "/var/backups/app-dist/manifests-$STAMP.tar.gz" -C /srv/app-dist manifests profiles analytics public
sudo tar -czf "/var/backups/app-dist/config-$STAMP.tar.gz" -C deploy dist-publisher.env
# Optional off-box copy of the large artifacts:
# rsync -a /srv/app-dist/files/ backup-host:/backups/app-dist/files/
```

Restore `manifests/`/`public/` from a backup:

```bash
docker compose -f deploy/docker-compose.yml stop
sudo tar -xzf /var/backups/app-dist/manifests-<stamp>.tar.gz -C /srv/app-dist
sudo chown -R 10001:10001 /srv/app-dist
docker compose -f deploy/docker-compose.yml up -d --no-build
```

- **Stop without losing data**:
  `docker compose -f deploy/docker-compose.yml down` removes the container
  and compose network but keeps the host data directory `/srv/app-dist` (or
  `DIST_HOST_DATA_DIR`) and `deploy/dist-publisher.env`. Never pass `-v`
  (`down -v` is not needed; the data volume is a bind mount, and `-v` would
  drop any named volumes you add later).
- **Roll back the service image** to a previous revision or tag:

  ```bash
  git checkout <previous-tag-or-commit>
  DIST_IMAGE_TAG="v0.0.1" DIST_IMAGE_VERSION="v0.0.1" \
    docker compose -f deploy/docker-compose.yml up -d --build
  # or, with an image you tagged earlier:
  DIST_IMAGE_TAG="v0.0.1" docker compose -f deploy/docker-compose.yml up -d --no-build
  # or, with a published Docker Hub image (section 4.2.3):
  DIST_IMAGE_REPO="<DOCKERHUB_USERNAME>/app-update-platform" DIST_IMAGE_TAG="0.1.0" \
    docker compose -f deploy/docker-compose.yml pull && \
  DIST_IMAGE_REPO="<DOCKERHUB_USERNAME>/app-update-platform" DIST_IMAGE_TAG="0.1.0" \
    docker compose -f deploy/docker-compose.yml up -d --no-build
  ```

  Then verify `curl -fsS http://127.0.0.1:8081/api/v1/health`. Manifests are
  plain JSON, so a bad publish can also be reverted with
  `POST /api/v1/rollback` (section 6) or by restoring `manifests/` from backup.
- **Remove the Docker deployment entirely (keep data)**:

  ```bash
  docker compose -f deploy/docker-compose.yml down
  docker image rm app-update-platform/dist-publisher:latest   # optional
  ```

  `/srv/app-dist` and `deploy/dist-publisher.env` remain for inspection or a
  later re-enable; remove the OpenResty config per section 8 if it was added.

### 4.1.7 Management console (`/admin`) and admin API

The management console is an optional, separately built SPA served by
dist-publisher from `DIST_ADMIN_STATIC_DIR` (default
`/usr/local/share/dist-admin`; the integration image 0.2.0+ copies the
built `admin-web/dist` there). Enable the API by adding the admin password
hash to the env file (never the plaintext):

```bash
printf '%s' 'your-admin-password' | sha256sum | awk '{print $1}'   # macOS: shasum -a 256
```

```ini
DIST_ADMIN_TOKEN_SHA256=<64 lowercase hex>
# optional: DIST_ADMIN_STATIC_DIR=/usr/local/share/dist-admin
```

Restart / recreate the container so the env change takes effect:

```bash
# After editing deploy/dist-publisher.env (e.g. adding DIST_ADMIN_TOKEN_SHA256):
docker compose -f deploy/docker-compose.yml up -d --force-recreate
# Verify /admin in a browser: https://download.<main-domain>/admin
```

For a systemd binary install, place the built `admin-web/dist` files in
`/usr/local/share/dist-admin` (readable by `appdist`) or point
`DIST_ADMIN_STATIC_DIR` elsewhere, and make sure the OpenResty template's
`/admin` and `/api/` locations are present (`deploy/openresty/app-dist.conf`).
The Docker image already contains the built SPA at the default path, so
`DIST_ADMIN_STATIC_DIR` normally needs no change.

To upgrade an existing Docker Compose deployment from a published image,
update `deploy/dist-publisher.env` first (for example add
`DIST_ADMIN_TOKEN_SHA256`), then pull and recreate the container, and sign in
at `https://download.<main-domain>/admin`:

```bash
DIST_IMAGE_REPO="<DOCKERHUB_USERNAME>/app-update-platform" DIST_IMAGE_TAG="<version>" \
  docker compose -f deploy/docker-compose.yml pull && \
DIST_IMAGE_REPO="<DOCKERHUB_USERNAME>/app-update-platform" DIST_IMAGE_TAG="<version>" \
  docker compose -f deploy/docker-compose.yml up -d --force-recreate
curl -fsS https://download.<main-domain>/api/v1/health   # {"status":"ok"}
```

Put only the hash in `deploy/dist-publisher.env`; never commit, log or store
the plaintext admin password.

- Without `DIST_ADMIN_TOKEN_SHA256`, `/api/v1/admin/*` returns
  `503 admin_not_configured` and `/admin` shows a friendly installation hint
  page; publishing, rollback and static reads are unaffected.
- Without built static files, `/admin` returns a friendly
  `503 管理后台尚未安装` hint page (no filesystem paths are exposed).
- Sessions are held in memory (12 h TTL); restarting the service logs everyone
  out. Login failures are rate-limited per IP (10 / 5 min → `429`); the client
  IP uses `X-Real-IP` set by OpenResty.
- OpenResty proxies `/admin` and allows all methods under `/api/`; Go
  validates methods per endpoint. Uploaded icons are served from
  `/p/<product>/assets/icon-<sha12>.<png|jpg>` with immutable caching.
- Product profiles (`/srv/app-dist/profiles/<product>.json`) and uploaded
  icons (`/srv/app-dist/public/p/<product>/assets/`) live in the data
  directory — include both `profiles/` and `public/p/<product>/assets/` in
  backups (section 7).

Role of the console: edit product name/tagline/website/releases links and
upload/remove the icon; edit release notes, mandatory flag, minimum supported
version, release page URL, asset display names and filenames (old URLs stay
valid after a rename); upload an installer to publish manually (stable updates
the public page, beta/preview do not); roll back / set the current version.

## 4.2 Docker Hub image publishing and pull-based deployment

The GitHub Actions workflow
[`.github/workflows/docker-publish.yml`](../.github/workflows/docker-publish.yml)
builds the root `Dockerfile` for `linux/amd64` and `linux/arm64` and publishes
the image to Docker Hub as:

```
<DOCKERHUB_USERNAME>/app-update-platform:<version>
<DOCKERHUB_USERNAME>/app-update-platform:latest    # stable versions only
```

`<DOCKERHUB_USERNAME>` is supplied by a repository secret — no Docker Hub
username is hardcoded in the repository. The image is the same root
`Dockerfile` used by section 4.1 (with the `VERSION` build-arg set to the
published version), so runtime user, hardening, healthcheck and labels are
identical. On the ECS you can then pull a published image instead of building
locally.

### 4.2.1 One-time GitHub Secrets configuration (owner)

In the GitHub repository go to **Settings → Secrets and variables → Actions →
New repository secret** and add:

| Secret | Value | Notes |
| --- | --- | --- |
| `DOCKERHUB_USERNAME` | Docker Hub username (the namespace that owns the image) | Also forms the image repository prefix: `<username>/app-update-platform` |
| `DOCKERHUB_TOKEN` | Docker Hub **Access Token** with **Read & Write** permission | Docker Hub → Account Settings → Security → New Access Token → Access permissions: **Read & Write**. Do not use the account password. |

No other secrets are needed. The workflow uses `permissions: contents: read`
and never echoes secret values. The image name is built from
`secrets.DOCKERHUB_USERNAME` in job-level `env` inside the `build` and `merge`
jobs (it is never passed through job outputs, which GitHub skips for values
containing secrets). If either secret is missing, the `prepare` job fails with
a clear `::error::` annotation before any build starts.

### 4.2.2 Publish a release

Two triggers are supported:

- **Tag push** (preferred): push a `v*` tag; the version is the tag with the
  leading `v` removed:

  ```bash
  git tag v0.1.0
  git push origin v0.1.0
  # or push all local tags: git push --tags
  ```

- **Manual dispatch**: GitHub → **Actions** → **Docker publish** → **Run
  workflow** → enter `version` (for example `0.1.0` or `1.2.3-rc.1`; a leading
  `v` is accepted and stripped) → **Run workflow**.

Version and tag rules:

- `version` must match `X.Y.Z` or `X.Y.Z-<prerelease>` (for example `0.1.0`,
  `1.2.3-rc.1`, `2.0.0-beta.2`); anything else fails in `prepare`.
- **Prerelease versions (containing `-`) push only `<version>`** — they never
  update `latest`.
- Stable versions (`X.Y.Z`) push both `<version>` and `latest`.

Pipeline:

1. `test` (gate) — runs `go vet ./...` and `go test -race -count=1 ./...` in
   `server/`. `build` and `merge` require it.
2. `prepare` — validates the version/tag and both secrets; exports only
   non-secret values (`version`, `latest`, `prerelease`).
3. `build` — matrix: `linux/amd64` on `ubuntu-latest`, `linux/arm64` on
   `ubuntu-24.04-arm`; `docker/setup-buildx-action` + `docker/login-action`
   (registry `docker.io`) + `docker/build-push-action` (context: repository
   root, file: `Dockerfile`, build-arg `VERSION=<version>`, `push: true`)
   pushing each architecture by digest (`push-by-digest=true`,
   `name-canonical=true`) and uploading the digest artifact.
4. `merge` — downloads both digests, validates the `sha256:<64 hex>` format,
   creates the multi-arch manifest with `docker buildx imagetools create -t
   ...:<version> [-t ...:latest]`, and verifies it with `docker buildx
   imagetools inspect` (both `linux/amd64` and `linux/arm64` present).

`concurrency` serialises runs in the `docker-publish` group without cancelling
an in-flight publish (`cancel-in-progress: false`).

### 4.2.3 Pull and deploy on the ECS (no local build)

`deploy/docker-compose.yml` resolves the image as:

```yaml
image: ${DIST_IMAGE_REPO:-app-update-platform/dist-publisher}:${DIST_IMAGE_TAG:-latest}
```

- `DIST_IMAGE_REPO` defaults to `app-update-platform/dist-publisher`, a
  placeholder that only matches the local `--build` flow; it is **not** the
  Docker Hub image name. Set it to `<DOCKERHUB_USERNAME>/app-update-platform`
  to use a published image.
- `DIST_IMAGE_TAG` defaults to `latest`; pin an explicit published version
  (`0.1.0`, `1.2.3-rc.1`, …) for production so upgrades are deliberate.
- The `build:` block stays in the compose file for the local build workflow;
  `--no-build` (after a `pull`) ensures compose uses the pulled image.

From the repository checkout on the ECS (with `deploy/dist-publisher.env`
prepared as in 4.1.1):

```bash
DIST_IMAGE_REPO="<DOCKERHUB_USERNAME>/app-update-platform" DIST_IMAGE_TAG="<version>" \
  docker compose -f deploy/docker-compose.yml pull
DIST_IMAGE_REPO="<DOCKERHUB_USERNAME>/app-update-platform" DIST_IMAGE_TAG="<version>" \
  docker compose -f deploy/docker-compose.yml up -d --no-build

docker compose -f deploy/docker-compose.yml ps
curl -fsS http://127.0.0.1:8081/api/v1/health
docker logs dist-publisher 2>&1 | grep 'version='
```

One-liner form:

```bash
DIST_IMAGE_REPO="<DOCKERHUB_USERNAME>/app-update-platform" DIST_IMAGE_TAG="<version>" \
  docker compose -f deploy/docker-compose.yml pull && \
DIST_IMAGE_REPO="<DOCKERHUB_USERNAME>/app-update-platform" DIST_IMAGE_TAG="<version>" \
  docker compose -f deploy/docker-compose.yml up -d --no-build
```

Notes:

- Public Docker Hub repositories pull anonymously. If you make the Docker Hub
  repository private or hit anonymous pull rate limits, run
  `docker login docker.io` on the ECS first (username `DOCKERHUB_USERNAME`,
  password `DOCKERHUB_TOKEN`).
- To avoid retyping the variables, put `DIST_IMAGE_REPO=...` and
  `DIST_IMAGE_TAG=...` in `deploy/.env` (gitignored).
- `pull` and `up -d --no-build` leave the bind-mounted `/srv/app-dist` and
  `deploy/dist-publisher.env` untouched, so manifests, installers, landing
  pages and token hashes are preserved.
- **Upgrade with new env vars** (for example `DIST_ADMIN_TOKEN_SHA256` when
  moving to image `0.2.0`): edit `deploy/dist-publisher.env` first, then
  `docker compose -f deploy/docker-compose.yml pull && docker compose -f
  deploy/docker-compose.yml up -d --force-recreate` (recreate is required for
  `env_file` changes), and verify by signing in at
  `https://download.<main-domain>/admin` (the image serves the admin SPA from
  `/usr/local/share/dist-admin` via `DIST_ADMIN_STATIC_DIR`).
- **Local build remains supported**: `docker compose -f
  deploy/docker-compose.yml up -d --build` (section 4.1.2) still builds the
  root `Dockerfile` locally and tags it as
  `${DIST_IMAGE_REPO:-app-update-platform/dist-publisher}:${DIST_IMAGE_TAG:-latest}`.
- **Rollback**: set `DIST_IMAGE_TAG` to a previously published version and
  repeat `pull` + `up -d --no-build`; a locally built/tagged image still works
  with `up -d --no-build` (4.1.6).
- **Prerelease tags** (`1.2.3-rc.1`) never move `latest`; deploy them only by
  explicit `DIST_IMAGE_TAG=1.2.3-rc.1`.

### 4.2.4 Rotating the Docker Hub token

Create a new Read & Write access token in Docker Hub, update the
`DOCKERHUB_TOKEN` repository secret in GitHub, re-run `docker login docker.io`
on the ECS if it was logged in, then revoke the old token. The dist-publisher
publish token (`DIST_PUBLISH_TOKEN`) is unrelated — see section 9.

## 5. OpenResty (additive, with backup)

Back up the existing configuration **before** adding anything:

```bash
BACKUP="/root/backup/openresty-$(date +%Y%m%d-%H%M%S)"
sudo mkdir -p "$BACKUP"
sudo cp -a /usr/local/openresty/nginx/conf "$BACKUP/conf"
ls -la "$BACKUP/conf"
```

Copy the template into the include directory discovered during reconnaissance
(do not edit existing site files):

```bash
sudo install -m 644 deploy/openresty/app-dist.conf \
  /usr/local/openresty/nginx/conf/conf.d/app-dist.conf
```

Edit `app-dist.conf` and replace the placeholders:

- `server_name download.example.com;` → real `download.<main-domain>`.
- `ssl_certificate` / `ssl_certificate_key` → existing or newly issued paths.
- `location = / { return 302 /p/mytoken/; }` → first product (or remove).
- Confirm `alias` paths point to `/srv/app-dist/...`.

Validate, then reload (never restart blindly):

```bash
sudo openresty -t
# Only if the test passes:
sudo openresty -s reload
```

Verify that existing sites are unaffected and the new host works:

```bash
# Existing sites still respond as before
curl -fsSI https://<existing-site>/ | head -n 1

# New host
curl -fsS  https://download.<main-domain>/api/v1/health
curl -fsSI https://download.<main-domain>/manifests/mytoken/mac/stable/latest.json   # before first publish: 404
curl -fsSI https://download.<main-domain>/p/mytoken/                                # before first publish: 404
curl -s -o /dev/null -w '%{http_code}\n' -X PUT https://download.<main-domain>/files/x   # 403
curl -s -o /dev/null -w '%{http_code}\n' -X POST https://download.<main-domain>/api/v1/publish  # 401
```

### DNS and TLS

- Add/confirm the `A` record for `download.<main-domain>` pointing at the ECS
  public IP.
- Reuse an existing wildcard/host certificate if present; otherwise issue one
  with the same tooling used for the existing sites (e.g. `acme.sh`/`certbot`),
  install the full chain and key at the paths referenced in `app-dist.conf`,
  then reload OpenResty. Verify with `openssl s_client -connect
  download.<main-domain>:443 -servername download.<main-domain> </dev/null`.
- Certificate renewal hooks should reload OpenResty as the existing setup does.

## 6. Publish verification (from a workstation or CI)

Using the reusable script (token via environment, never argv/logs):

```bash
export DIST_BASE_URL="https://download.<main-domain>"
export DIST_TOKEN="<plaintext token>"
printf 'test release notes\n' > /tmp/notes.md

scripts/publish-dist.sh \
  --product mytoken --platform mac --channel stable --version 0.0.1 \
  --arch arm64 --file ./test.dmg --notes-file /tmp/notes.md \
  --release-page-url https://example.com/releases/v0.0.1

# Idempotent repeat: prints "idempotent, HTTP 200"
scripts/publish-dist.sh ... (same arguments)
```

Or with curl directly:

```bash
curl -fsS -H "Authorization: Bearer $DIST_TOKEN" \
  -F "manifest=<manifest.json" -F "asset-0=@./test.dmg" \
  https://download.<main-domain>/api/v1/publish
```

Then verify the read path and rollback:

```bash
curl -fsS https://download.<main-domain>/manifests/mytoken/mac/stable/latest.json
curl -fsS -o /tmp/test.dmg https://download.<main-domain>/files/mytoken/mac/0.0.1/test.dmg
sha256sum /tmp/test.dmg    # must equal the manifest sha256
curl -fsS https://download.<main-domain>/p/mytoken/ | grep -E 'MyToken|Apple Silicon|Intel'
curl -fsS -H "Authorization: Bearer $DIST_TOKEN" -H 'Content-Type: application/json' \
  -d '{"product":"mytoken","platform":"mac","channel":"stable","version":"0.0.1"}' \
  https://download.<main-domain>/api/v1/rollback
```

Check cache headers and method restrictions:

```bash
curl -fsSI https://download.<main-domain>/manifests/mytoken/mac/stable/latest.json | grep -i cache-control   # no-cache
curl -fsSI https://download.<main-domain>/files/mytoken/mac/0.0.1/test.dmg | grep -i cache-control         # immutable
curl -s -o /dev/null -w '%{http_code}\n' -X DELETE https://download.<main-domain>/manifests/mytoken/mac/stable/latest.json  # 403
curl -s -o /dev/null -w '%{http_code}\n' https://download.<main-domain>/manifests/  # 403/404, never a listing
```

Negative checks (should all fail):

```bash
# Wrong token -> 401
curl -s -o /dev/null -w '%{http_code}\n' -H 'Authorization: Bearer wrong' \
  -F 'manifest=<manifest.json' -F 'asset-0=@./test.dmg' \
  https://download.<main-domain>/api/v1/publish
# Wrong declared sha256 -> 400 checksum_mismatch
# Invalid filename (../evil.dmg) -> 400 invalid_filename
# Cross-product token -> 403 forbidden_product
```

## 7. Backups

Back up these paths regularly (suggested location `/var/backups/app-dist/`):

| Path | Why | Suggested method |
| --- | --- | --- |
| `/srv/app-dist/manifests/` | Pointers + version metadata (small, critical; older versions beyond retention are auto-cleaned) | daily `tar -czf` |
| `/srv/app-dist/profiles/` | Product profile (name, tagline, links, icon URL) | daily `tar -czf` |
| `/srv/app-dist/products/` | Product registry for products added in the admin console/API (token hashes only, mode 600) | daily `tar -czf` |
| `/srv/app-dist/settings/` | Retention policy per product (`keepVersions`, `keepDays`, `autoCleanup`) | daily `tar -czf` |
| `/srv/app-dist/analytics/` | Anonymous usage analytics: hashed install records (`installs/`, 365-day retention) and UTC+8 daily aggregates (`daily/`, 400-day retention). Contains no plaintext IP/UA/installId; optional to restore (self-pruning, recreated if missing) | daily `tar -czf` (small) |
| `/srv/app-dist/public/` | Landing pages + uploaded icons under `public/p/<product>/assets/` (landing pages are regenerated on changes; icons are content-addressed uploads) | daily `tar -czf` |
| `/srv/app-dist/files/` | Installer artifacts (large; auto-cleaned per retention policy) | periodic `rsync -a` to object storage / another disk |
| `/etc/app-dist/dist-publisher.env` | Token hashes + config (contains no plaintext tokens) | root-only backup, mode 600 |
| `/etc/systemd/system/dist-publisher.service` | Unit file | config backup |
| OpenResty conf dir (or `app-dist.conf`) | Proxy/static config | config backup |

> **Retention warning:** automatic cleanup is on by default (`keepVersions=5`,
> `keepDays=0`, `autoCleanup=true`) and runs at service startup and after every
> publish. Versions beyond the newest N (or outside `keepDays`, and never any
> channel's `latest.json`) are removed from `manifests/` and `files/`. If you
> need older installers for rollback/archive, raise `keepVersions`/`keepDays` or
> set `autoCleanup=false` via `PUT /api/v1/admin/products/{product}/retention`
> (stored in `/srv/app-dist/settings/`), and archive `/srv/app-dist/files/` on a
> schedule. `POST /api/v1/admin/products/{product}/sweep` can remove
> unreferenced installer directories; preview it with `{"dryRun":true}` first.
>
> **Analytics retention:** `/srv/app-dist/analytics/installs/` keeps install
> records for 365 days and `/srv/app-dist/analytics/daily/` keeps UTC+8 daily
> files for 400 days (pruned at startup/upsert). Back them up with the small
> daily tar; restoring them is optional and never breaks publishing or
> downloads. Download/update-check counters only accumulate when
> `DIST_SERVE_STATIC=true`.

Example (adjust paths/retention):

```bash
sudo install -d -m 700 /var/backups/app-dist
STAMP="$(date +%Y%m%d-%H%M%S)"
sudo tar -czf "/var/backups/app-dist/manifests-$STAMP.tar.gz" -C /srv/app-dist manifests profiles products settings analytics public
sudo tar -czf "/var/backups/app-dist/config-$STAMP.tar.gz" -C /etc/app-dist dist-publisher.env /etc/systemd/system/dist-publisher.service
# Large artifacts (optional, off-box preferred):
# rsync -a /srv/app-dist/files/ backup-host:/backups/app-dist/files/
```

Restore:

```bash
sudo systemctl stop dist-publisher
sudo tar -xzf /var/backups/app-dist/manifests-<stamp>.tar.gz -C /srv/app-dist
sudo chown -R appdist:appdist /srv/app-dist
sudo systemctl start dist-publisher
```

To roll back the service version, install the previous binary at
`/usr/local/bin/dist-publisher`, `systemctl restart dist-publisher`, and verify
`/api/v1/health`. Manifests are plain JSON so a bad publish can be reverted
with `POST /api/v1/rollback` (or by restoring `manifests/` from backup).

## 8. Rollback plan (deployment-level)

All changes are additive; nothing in existing sites is edited.

1. **OpenResty**: remove the new config file and reload:
   ```bash
   sudo rm /usr/local/openresty/nginx/conf/conf.d/app-dist.conf
   sudo openresty -t && sudo openresty -s reload
   ```
   Or restore the whole backed-up conf directory (`cp -a "$BACKUP/conf/.
   /usr/local/openresty/nginx/conf/`) and reload.
2. **Service**: `sudo systemctl disable --now dist-publisher` (optionally
   remove `/etc/systemd/system/dist-publisher.service`, `daemon-reload`, and
   `/usr/local/bin/dist-publisher`).
3. **Data**: keep `/srv/app-dist` intact so a later re-enable or inspection is
   possible; delete only if explicitly requested.
4. Verify existing sites still respond and no listener remains on 8081.

For a Docker Compose deployment the service step is
`docker compose -f deploy/docker-compose.yml down` (section 4.1.6); keep
`/srv/app-dist` and `deploy/dist-publisher.env`.

## 9. Token rotation

- **Registry products** (created in the admin console / `POST
  /api/v1/admin/products`): call `POST
  /api/v1/admin/products/{product}/token/rotate` (console or curl). The new
  plaintext token is returned once, `/srv/app-dist/products/<product>.json` is
  atomically updated with its SHA-256 hash, and the old token stops working
  immediately without a restart. Update the GitHub secret
  (`DIST_PUBLISH_TOKEN`) and verify a publish succeeds while the old token gets
  `401`.
- **Env-managed products** (`DIST_TOKENS`): rotation through the API returns
  `409 env_managed_product`. Rotate through the environment instead:

1. Generate a new token and SHA-256 hash (section 4).
2. Update `DIST_TOKENS` in `/etc/app-dist/dist-publisher.env` (root-only, 600).
3. `sudo systemctl restart dist-publisher` (brief loopback-only interruption).
   Docker Compose: update `DIST_TOKENS` in `deploy/dist-publisher.env`, then
   `docker compose -f deploy/docker-compose.yml up -d --force-recreate`
   (`restart` alone does not reload an edited env file).
4. Update the GitHub secret (`DIST_PUBLISH_TOKEN`) to the new plaintext token.
5. Verify a publish succeeds and the old token returns 401.

## 10. Firewall / security notes

- Security group: allow inbound 443 (and 80 only if needed for redirects);
  never expose 8081. `dist-publisher` binds `127.0.0.1:8081`.
- Docker Compose: the host port is published only on `127.0.0.1`; the
  container runs as UID/GID `10001` with a read-only root filesystem,
  `cap_drop: [ALL]` and `no-new-privileges`. Keep `deploy/dist-publisher.env`
  mode 600 (owner root or the deploy user) and `/srv/app-dist` owned by
  `10001:10001`. If OpenResty runs in a bridge-networked container on a shared
  Docker network, reach `dist-publisher:8081` via that network only — never
  publish 8081 on `0.0.0.0`.
- Keep `/etc/app-dist/dist-publisher.env` mode 600, owner root.
- Keep `/srv/app-dist/tmp` mode 700 and owned by `appdist`;
  `/srv/app-dist/products` (token hashes, 0600 files) and
  `/srv/app-dist/settings` should also be mode 700 owned by `appdist`/`10001`
  (the service creates them 0700 on startup).
- `/srv/app-dist/{files,manifests,public}` must be readable by the OpenResty
  worker user (dirs 755, files 644 — the service sets file modes explicitly and
  the unit uses `UMask=0022`).
- Cleanup/deletion endpoints refuse symbolic links and paths escaping the data
  root, never delete a version referenced by any channel's `latest.json`, and
  run under the per-product lock; keep `/srv/app-dist` writable only by the
  service user.
- Management console: keep `DIST_ADMIN_TOKEN_SHA256` (hash only) in the
  600-mode env file; never put the plaintext admin password in the repository
  or env file. Admin sessions are `HttpOnly; SameSite=Strict` (and `Secure`
  behind HTTPS); login failures are rate-limited per IP by the Go service.
  Keep `/admin` reachable only over HTTPS through OpenResty.
- Optional: add `limit_req_zone` + `limit_req` on `/api/` in the OpenResty
  `http {}` context to throttle publish attempts; restrict `/api/` by source
  IP if publishes only come from GitHub Actions (not required — tokens are
  required for every write).

## 11. Troubleshooting

| Symptom | Check |
| --- | --- |
| `502` from `/api/` | `systemctl status dist-publisher`; `curl 127.0.0.1:8081/api/v1/health`; env file syntax |
| `413` from OpenResty before reaching Go | `client_max_body_size 1024m` in `/api/` location |
| `401` with correct token | Hash in env must be SHA-256 of the exact token (`printf '%s' "$TOKEN" \| sha256sum`); restart after editing env |
| `403` on GET of `/files/` | OpenResty `limit_except GET HEAD`; or wrong file path/product |
| Landing page 404 | No publish yet, or `public/p/<product>/index.html` missing; republish or rollback / save the product profile |
| `/admin` shows 「管理后台尚未启用」 (503) | `DIST_ADMIN_TOKEN_SHA256` is unset or invalid in the env file; set the 64-hex SHA-256 hash and restart / `up -d --force-recreate` |
| `/admin` shows 「管理后台尚未安装」 (503) | `DIST_ADMIN_STATIC_DIR` (default `/usr/local/share/dist-admin`) has no `index.html`; copy the built `admin-web/dist` there or set the env var |
| Admin login returns 401 `invalid_token` | Verify the password hashes to the exact `DIST_ADMIN_TOKEN_SHA256` (`printf '%s' "$PASS" \| sha256sum`); restart after editing env |
| Admin login returns 429 `rate_limited` | Too many failed logins from that IP (10 per 5 minutes); wait for the window to slide or fix the password |
| Old installer URL after renaming an asset | Expected: the old path is kept as a compatibility alias (hardlink/copy), so both old and new URLs return 200 |
| Admin icon upload rejected (413/400) | PNG/JPEG only, ≤ 512 KiB, width/height ≤ 4096 px; see `docs/protocol.md` section 5.3 |
| Permission denied writing `/srv/app-dist` | Ownership `appdist:appdist`; `ReadWritePaths=/srv/app-dist` in unit; `ProtectSystem=strict`. Docker: `sudo chown -R 10001:10001 /srv/app-dist` |
| Publish times out on large files | Align `DIST_UPLOAD_TIMEOUT` (server), `client_body_timeout` / `proxy_send_timeout` (OpenResty), and the action `timeout` input |
| Docker: container restarting / unhealthy | `docker compose -f deploy/docker-compose.yml logs dist-publisher`; check `/srv/app-dist` is owned by `10001:10001` and `deploy/dist-publisher.env` exists with valid hashes |
| Docker: `env file .../dist-publisher.env not found` | `install -m 600 deploy/dist-publisher.env.example deploy/dist-publisher.env` and edit it (it lives next to `docker-compose.yml`) |
| Docker: `/api/` 502 from OpenResty in a container | `127.0.0.1:8081` there is the OpenResty container; use a shared Docker network and proxy to `http://dist-publisher:8081` (section 4.1.4) or `network_mode: host` |
| Docker option ②: `/manifests/` 404 on 8081 | Set `DIST_SERVE_STATIC=true` in `deploy/dist-publisher.env` and `docker compose -f deploy/docker-compose.yml up -d --force-recreate` |
| Docker: token change has no effect | `up -d --force-recreate` (or `up -d`) after editing env; `restart` does not reload `env_file` |
| Docker Hub publish: `prepare` fails with `::error::Repository secret ... is not configured` | Add `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN` (Read & Write) under Settings → Secrets and variables → Actions (section 4.2.1) |
| Docker Hub publish: `Invalid version` in `prepare` | Version must be `X.Y.Z` or `X.Y.Z-prerelease`; for tag pushes the tag must start with `v` (e.g. `v0.1.0`) |
| Docker Hub publish: arm64 build queued/failed on `ubuntu-24.04-arm` | `ubuntu-24.04-arm` requires a public repository; for a private repo switch the arm64 matrix entry to `ubuntu-latest` and add `docker/setup-qemu-action` |
| Docker Hub pull: `pull access denied` / `manifest unknown` | Check `DIST_IMAGE_REPO=<DOCKERHUB_USERNAME>/app-update-platform` and `DIST_IMAGE_TAG` matches a published tag (`latest` only exists after a stable publish); for a private Docker Hub repo run `docker login docker.io` first |
| Docker Hub pull: `up` tries to build instead of using the pulled image | Use `up -d --no-build` (the compose file keeps the `build:` block for local builds) and pass the same `DIST_IMAGE_REPO`/`DIST_IMAGE_TAG` to both `pull` and `up` |
