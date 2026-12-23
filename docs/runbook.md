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
go run ./cmd/dist-publisher
```

On macOS use `shasum -a 256` instead of `sha256sum`.

## Docker Compose (deployment)

Full details:
[`deploy/README.md` section 4.1](../deploy/README.md#41-docker-compose-deployment-alternative-to-sections-34).

```bash
# one-time
sudo install -d -m 755 -o 10001 -g 10001 /srv/app-dist   # container runs as UID/GID 10001
install -m 600 deploy/dist-publisher.env.example deploy/dist-publisher.env
# edit deploy/dist-publisher.env: DIST_BASE_URL, DIST_TOKENS, DIST_PRODUCT_NAMES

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
    docker compose -f deploy/docker-compose.yml up -d --no-build
  ```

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

## Rollback to a previous version

```bash
curl -fsS -H "Authorization: Bearer $DIST_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"product":"mytoken","platform":"mac","channel":"stable","version":"6.5.7"}' \
  "$DIST_BASE_URL/api/v1/rollback"
```

This atomically points `latest.json` at the existing
`versions/6.5.7.json` and regenerates `/p/mytoken/`.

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

1. Generate new token + hash: `printf '%s' "$NEW_TOKEN" | sha256sum`.
2. Update `DIST_TOKENS` in `/etc/app-dist/dist-publisher.env` (mode 600).
   Docker Compose: `deploy/dist-publisher.env`.
3. `sudo systemctl restart dist-publisher`.
   Docker Compose: `docker compose -f deploy/docker-compose.yml up -d --force-recreate`.
4. Update the GitHub Actions secret (`DIST_PUBLISH_TOKEN`).
5. Confirm publish works and the old token gets `401`.

## Backup & rollback (summary)

- Back up `/srv/app-dist/manifests` and `/srv/app-dist/public` daily,
  `/srv/app-dist/files` periodically, and `/etc/app-dist/dist-publisher.env`
  root-only.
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

- [`docs/protocol.md`](protocol.md) — manifest schema, API, error codes, URL
  rules, security model.
- [`deploy/README.md`](../deploy/README.md) — reconnaissance, installation,
  OpenResty/systemd setup, backup, rollback.
