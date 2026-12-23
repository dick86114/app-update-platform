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
```

## Token rotation

1. Generate new token + hash: `printf '%s' "$NEW_TOKEN" | sha256sum`.
2. Update `DIST_TOKENS` in `/etc/app-dist/dist-publisher.env` (mode 600).
3. `sudo systemctl restart dist-publisher`.
4. Update the GitHub Actions secret (`DIST_PUBLISH_TOKEN`).
5. Confirm publish works and the old token gets `401`.

## Backup & rollback (summary)

- Back up `/srv/app-dist/manifests` and `/srv/app-dist/public` daily,
  `/srv/app-dist/files` periodically, and `/etc/app-dist/dist-publisher.env`
  root-only.
- Deployment rollback: remove `app-dist.conf` from the OpenResty include dir,
  `openresty -t && openresty -s reload`, then `systemctl disable --now
  dist-publisher`; keep `/srv/app-dist` for inspection.
- See [`deploy/README.md`](../deploy/README.md) for exact commands.

## Related documents

- [`docs/protocol.md`](protocol.md) — manifest schema, API, error codes, URL
  rules, security model.
- [`deploy/README.md`](../deploy/README.md) — reconnaissance, installation,
  OpenResty/systemd setup, backup, rollback.
