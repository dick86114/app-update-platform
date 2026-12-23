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

## 1. Architecture recap

```
Internet ──HTTPS──▶ OpenResty (443, server_name download.<main-domain>)
                     ├─ /manifests/  → static /srv/app-dist/manifests/   (no-cache, GET/HEAD)
                     ├─ /files/      → static /srv/app-dist/files/       (immutable, GET/HEAD)
                     ├─ /p/          → static /srv/app-dist/public/p/    (landing pages)
                     ├─ /api/        → proxy_pass http://127.0.0.1:8081  (POST only, streamed)
                     └─ /            → 302 /p/<first-product>/
                                    dist-publisher (127.0.0.1:8081, user appdist)
                                      └─ writes /srv/app-dist/{files,manifests,public,tmp}
```

The Go service is only reachable on loopback. Only 80/443 are exposed in the
security group; never open 8081.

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
sudo install -d -m 755 -o appdist -g appdist /srv/app-dist/files /srv/app-dist/manifests /srv/app-dist/public /srv/app-dist/public/p
sudo install -d -m 700 -o appdist -g appdist /srv/app-dist/tmp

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
- `DIST_PRODUCT_NAMES=mytoken=MyToken` (optional display name)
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
| `/srv/app-dist/manifests/` | Pointers + version metadata (small, critical) | daily `tar -czf` |
| `/srv/app-dist/public/` | Landing pages (regenerated on publish, cheap to keep) | daily `tar -czf` |
| `/srv/app-dist/files/` | Installer artifacts (large) | periodic `rsync -a` to object storage / another disk |
| `/etc/app-dist/dist-publisher.env` | Token hashes + config (contains no plaintext tokens) | root-only backup, mode 600 |
| `/etc/systemd/system/dist-publisher.service` | Unit file | config backup |
| OpenResty conf dir (or `app-dist.conf`) | Proxy/static config | config backup |

Example (adjust paths/retention):

```bash
sudo install -d -m 700 /var/backups/app-dist
STAMP="$(date +%Y%m%d-%H%M%S)"
sudo tar -czf "/var/backups/app-dist/manifests-$STAMP.tar.gz" -C /srv/app-dist manifests public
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

## 9. Token rotation

1. Generate a new token and SHA-256 hash (section 4).
2. Update `DIST_TOKENS` in `/etc/app-dist/dist-publisher.env` (root-only, 600).
3. `sudo systemctl restart dist-publisher` (brief loopback-only interruption).
4. Update the GitHub secret (`DIST_PUBLISH_TOKEN`) to the new plaintext token.
5. Verify a publish succeeds and the old token returns 401.

## 10. Firewall / security notes

- Security group: allow inbound 443 (and 80 only if needed for redirects);
  never expose 8081. `dist-publisher` binds `127.0.0.1:8081`.
- Keep `/etc/app-dist/dist-publisher.env` mode 600, owner root.
- Keep `/srv/app-dist/tmp` mode 700 and owned by `appdist`.
- `/srv/app-dist/{files,manifests,public}` must be readable by the OpenResty
  worker user (dirs 755, files 644 — the service sets file modes explicitly and
  the unit uses `UMask=0022`).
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
| Landing page 404 | No publish yet, or `public/p/<product>/index.html` missing; republish or rollback |
| Permission denied writing `/srv/app-dist` | Ownership `appdist:appdist`; `ReadWritePaths=/srv/app-dist` in unit; `ProtectSystem=strict` |
| Publish times out on large files | Align `DIST_UPLOAD_TIMEOUT` (server), `client_body_timeout` / `proxy_send_timeout` (OpenResty), and the action `timeout` input |
