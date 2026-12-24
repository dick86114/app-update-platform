# Distribution Protocol (schemaVersion 1)

This document defines the URL contract, manifest schema, publish/rollback API,
error codes and security model of the app update distribution platform.

## 1. Architecture

- **Read path** (update check, downloads, landing pages) is served directly by
  OpenResty as static files from `/srv/app-dist/{manifests,files,public}`.
  There is no database and no backend process on the read path.
- **Write path** (`POST /api/v1/publish`, `POST /api/v1/rollback`) is handled by
  the Go binary `dist-publisher`, bound to `127.0.0.1:8081` and reverse-proxied
  by OpenResty under `/api/`.
- **Management API** (`/api/v1/admin/*`) and the **management SPA** (`/admin/`,
  static files from `DIST_ADMIN_STATIC_DIR`) are served by the same loopback Go
  service; OpenResty proxies `/api/` and `/admin`.
- **Health check** (`GET /api/v1/health`) is proxied to the same loopback
  service.

The Go service writes every file atomically (temp file in the same directory,
`fsync`, `rename`) and regenerates the product landing page and channel
history indexes (`history.json`) after each publish or rollback, release edit,
profile update, icon change, version deletion or cleanup that removes a
version. Operations for the same product (publishes, cleanup, sweep, version
deletion, retention/profile/icon/release edits) are serialised with an
in-process per-product mutex; run a single `dist-publisher` instance per data
directory.

Data directory layout:

```
<DataDir>/
  files/       installers: files/<product>/<platform>/<version>/<filename>
  manifests/   latest.json, versions/<version>.json, history.json per channel
  profiles/    profiles/<product>.json (public product profile)
  products/    products/<product>.json (registry-managed product + token hash, 0600)
  settings/    settings/<product>.json (retention policy)
  public/p/    public/p/<product>/index.html + assets/icon-*
  tmp/         streamed upload staging (0700)
```

## 2. URL contract

Base URL: configured `DIST_BASE_URL`, e.g. `https://download.example.com`
(placeholder — the real host is `download.<main-domain>` and is set at deploy
time). If `DIST_BASE_URL` is empty, the server derives the base URL from each
request (`X-Forwarded-Proto` / TLS / `Host`); production should set
`DIST_BASE_URL`.

| Purpose | URL path |
| --- | --- |
| Update pointer (latest) | `/manifests/<product>/<platform>/<channel>/latest.json` |
| Version metadata | `/manifests/<product>/<platform>/<channel>/versions/<version>.json` |
| Release history index | `/manifests/<product>/<platform>/<channel>/history.json` (public GET, `Cache-Control: no-cache`) |
| Installer file | `/files/<product>/<platform>/<version>/<filename>` |
| Download landing page | `/p/<product>/` |
| Uploaded product icon | `/p/<product>/assets/icon-<sha256 first 12 hex>.<png\|jpg>` |
| Product profile (on disk) | `<DataDir>/profiles/<product>.json` |
| Product registry (on disk) | `<DataDir>/products/<product>.json` (0600; token SHA-256 only) |
| Retention policy (on disk) | `<DataDir>/settings/<product>.json` |
| Publish API | `POST /api/v1/publish` |
| Rollback API | `POST /api/v1/rollback` |
| Health check | `GET /api/v1/health` |
| Management SPA | `GET /admin/` (files from `DIST_ADMIN_STATIC_DIR`) |
| Management API | `/api/v1/admin/*` (see section 5) |

Examples:

- `https://download.example.com/manifests/mytoken/mac/stable/latest.json`
- `https://download.example.com/manifests/mytoken/android/stable/latest.json`
- `https://download.example.com/manifests/mytoken/mac/stable/history.json`
- `https://download.example.com/files/mytoken/mac/6.5.8/MyToken-6.5.8-arm64.dmg`
- `https://download.example.com/p/mytoken/`

Note: the file path does **not** include the channel. Publishing the same
version to two channels with different binaries is rejected with `409
file_conflict`; use different versions per channel if the content differs.

Path segment rules (enforced before anything touches the filesystem):

| Segment | Rule |
| --- | --- |
| `product` | `^[a-z0-9][a-z0-9_-]{0,31}$`, must be effective (configured in `DIST_TOKENS` or registered in `<DataDir>/products/`) |
| `platform` | `mac` or `android` |
| `channel` | `^[a-z0-9][a-z0-9_-]{0,31}$`; default `stable`; `beta`/`preview` supported |
| `version` | `^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z][0-9A-Za-z.-]{0,31})?$`, max 64 chars |
| `filename` | `^[A-Za-z0-9._-]+$`, max 200 chars, must not start with `.` or contain `..`; extension must be `.dmg`/`.zip` (mac) or `.apk` (android) |
| `arch` | mac: `arm64` or `x86_64` (required); android: `universal` (default when omitted) |

## 3. Manifest schema (schemaVersion 1)

`latest.json` and `versions/<version>.json` are identical JSON documents:

```json
{
  "schemaVersion": 1,
  "product": "mytoken",
  "platform": "mac",
  "channel": "stable",
  "version": "6.5.8",
  "versionCode": 0,
  "publishedAt": "2026-12-23T12:00:00Z",
  "notes": "release notes markdown",
  "mandatory": false,
  "minSupportedVersion": null,
  "releasePageURL": "https://github.com/dick86114/MyToken/releases/tag/v6.5.8",
  "assets": [
    {
      "arch": "arm64",
      "filename": "MyToken-6.5.8-arm64.dmg",
      "displayName": "macOS · Apple Silicon (arm64)",
      "url": "https://download.example.com/files/mytoken/mac/6.5.8/MyToken-6.5.8-arm64.dmg",
      "sha256": "<64 lowercase hex>",
      "size": 12345678
    }
  ]
}
```

| Field | Type | Notes |
| --- | --- | --- |
| `schemaVersion` | int | Always `1`. Clients must reject other values. |
| `product`, `platform`, `channel` | string | Must match the URL and the client's expectations. |
| `version` | string | Semantic version; for Android this is the `versionName`. |
| `versionCode` | int | Android `versionCode` (required, > 0). `0` for mac when omitted. |
| `publishedAt` | string | RFC 3339 UTC timestamp; preserved on idempotent re-publish. |
| `notes` | string | Plain text / Markdown. Landing pages HTML-escape it. Max 100,000 bytes. |
| `mandatory` | bool | Whether the update is mandatory. |
| `minSupportedVersion` | string \| null | Optional minimum supported version (semver, ≤ `version`). |
| `releasePageURL` | string | Optional `http(s)` release page link; empty string when not provided. |
| `assets` | array | 1–8 entries; `sha256` always 64 lowercase hex; `size` is the actual uploaded byte count; `url` is an absolute URL on the distribution base URL. Optional `displayName` (≤ 80 bytes, single line) is a human-friendly installer label used on the landing page; when omitted the client falls back to the architecture label. Existing manifests without `displayName` remain valid. |

Client-side validation requirements (all clients):

- Verify `schemaVersion == 1`, `product`/`platform`/`channel` match the request.
- Verify semver / `versionCode` are valid and newer than the installed version.
- Require `sha256` to be present and well formed; verify the downloaded file's
  SHA-256 before installing; reject on mismatch.
- Require every asset URL to be HTTPS and its host to equal the configured
  distribution host (prevents pointer tampering from redirecting downloads).
- Ignore unknown fields for forward compatibility.

### 3.1 Release history index (`history.json`)

Each existing `manifests/<product>/<platform>/<channel>/` directory also has a
public, read-only static release history index at
`/manifests/<product>/<platform>/<channel>/history.json`. It is served by the
existing OpenResty `/manifests/` alias (and by `DIST_SERVE_STATIC=true` in local
mode) as `application/json` with `Cache-Control: no-cache`; no authentication
is required.

Schema (`schemaVersion` 1):

```json
{
  "schemaVersion": 1,
  "product": "mytoken",
  "platform": "mac",
  "channel": "stable",
  "generatedAt": "2026-12-24T02:00:00Z",
  "releases": [
    {
      "version": "6.5.9",
      "versionCode": 0,
      "publishedAt": "2026-12-23T17:33:22Z",
      "notes": "release notes plain text / Markdown",
      "mandatory": false,
      "minSupportedVersion": null,
      "releasePageURL": "https://github.com/dick86114/MyToken/releases/tag/v6.5.9"
    }
  ]
}
```

| Field | Type | Notes |
| --- | --- | --- |
| `schemaVersion` | int | Always `1`. Clients must reject other values. |
| `product`, `platform`, `channel` | string | Match the URL path and the requested channel. |
| `generatedAt` | string | RFC 3339 UTC timestamp when the index was generated. |
| `releases` | array | Release entries sorted by semantic version descending, at most **100**; `[]` when the channel has no valid releases. |
| `releases[].version` | string | Semantic version; the path segment in `versions/<version>.json`. |
| `releases[].versionCode` | int | Android `versionCode`; `0` for mac when omitted. |
| `releases[].publishedAt` | string | RFC 3339 timestamp copied from the version manifest. |
| `releases[].notes` | string | Plain text / Markdown copied from the manifest (JSON HTML escaping disabled; clients escape when rendering). |
| `releases[].mandatory` | bool | Copied from the manifest. |
| `releases[].minSupportedVersion` | string \| null | Copied from the manifest; `null` when unset. |
| `releases[].releasePageURL` | string | Copied from the manifest; empty string `""` when unset. |

History entries intentionally contain **no `assets`** to keep the document
small; clients fetch `latest.json` or `versions/<version>.json` for download
URLs, checksums and sizes. Unknown fields should be ignored for forward
compatibility.

Generation and coverage:

- **When written**: `history.json` is rebuilt for every existing
  `platform/channel` directory of the product whenever the landing page is
  regenerated — publish (new version, idempotent re-publish, `allowReplace`,
  `historical=true`), rollback, release `PATCH` (metadata edits and asset
  renames), profile updates and icon upload/removal. It is written atomically
  (mode `0644`) in the same JSON style as manifests (2-space indent, trailing
  newline).
- **Startup backfill**: on service start (`NewService`), after the data
  layout is prepared, every existing product/platform/channel directory is
  scanned and its `history.json` is generated. Upgrading to 0.2.1 therefore
  makes existing manifests (for example versions 6.5.8 and 6.5.9 published
  before the index existed) available without re-publishing. A failure in one
  directory is logged and never blocks startup or the remaining directories.
- **Source of entries**: `versions/*.json` files whose filename is a valid
  semantic version and whose manifest parses and matches the path's
  `product`/`platform`/`channel`/`version`. Unreadable, corrupt or
  identity-mismatched files are skipped and logged with a server-side warning
  (the same rules the landing page uses for its history list).
- **Coverage**: only versions synchronized to the distribution platform appear
  in `history.json`. Older GitHub-only releases are not included; clients may
  fall back to the GitHub release list when the distribution origin fails.
- **Ordering and limit**: semantic-version descending (`6.5.10` before
  `6.5.9`), capped at the 100 newest releases. An existing channel directory
  with no valid versions still gets a `history.json` with `"releases": []`.
  The public landing page keeps its own separate history list (stable channel,
  current version excluded, up to 50 entries).

## 4. Authentication

- Header: `Authorization: Bearer <token>`.
- Effective products are the union of `DIST_TOKENS` env products
  (`source: "env"`) and products registered through the management API
  (`source: "registry"`, stored at `<DataDir>/products/<product>.json`).
- Only `SHA-256(token)` is stored for each product (in the env file or the
  0600 registry file). The server compares the token hash in constant time
  against every effective product (branch-free accumulation) and succeeds only
  when exactly one product matches.
- Registry token changes (create/rotate) take effect for authentication
  immediately without restarting the service; creating or rotating a token
  rejects a hash that is already bound to any env or registry product.
- The plaintext publish token is returned exactly once in the create/rotate
  response; it is never written to disk, logged, or exposed by any other
  endpoint (token hashes are never returned either).
- Each token is bound to exactly one product. A valid token used for a different
  `product` returns `403 forbidden_product`.
- Missing/malformed header or unknown token returns `401 unauthorized` with
  `WWW-Authenticate: Bearer realm="app-dist"`.
- Tokens are never logged and never written to disk by the server. Env-managed
  products keep their token in `DIST_TOKENS`; rotating them through the API is
  rejected with `409 env_managed_product`.

### 4.1 Management authentication

The management API uses a separate admin password whose SHA-256 hash is
configured in `DIST_ADMIN_TOKEN_SHA256` (64 lowercase hex). When unset, all
`/api/v1/admin/*` endpoints return `503 admin_not_configured` and `/admin`
shows an installation hint page; publish and static reads are unaffected.
See section 5.1 for login, session cookie and rate-limit details.

## 5. Management API (`/api/v1/admin`)

The management API powers the web console at `/admin/`. It requires
`DIST_ADMIN_TOKEN_SHA256` (64 lowercase hex = SHA-256 of the admin password).
When it is not configured every `/api/v1/admin/*` request returns
`503 admin_not_configured` and `/admin` shows an installation hint page;
publishing and static reads are unaffected.

### 5.1 Login, sessions and logout

| Endpoint | Description |
| --- | --- |
| `POST /api/v1/admin/login` | JSON `{"token":"<admin password>"}` → `200 {"ok":true}` and sets the session cookie; wrong password → `401 invalid_token`; not configured → `503 admin_not_configured`; too many failures → `429 rate_limited` + `Retry-After` |
| `POST /api/v1/admin/logout` | `204` — deletes the server-side session (if any) and expires the cookie (`Max-Age=0`) |
| `GET /api/v1/admin/session` | `200 {"authenticated":true,"expiresAt":"<RFC3339 UTC>"}` or `401 unauthorized` |

- Cookie: `dist_admin_session=<32 random bytes hex>; HttpOnly; SameSite=Strict; Path=/; Max-Age=43200`;
  `Secure` is added when the request is HTTPS (`r.TLS != nil` or
  `X-Forwarded-Proto: https`) or `DIST_BASE_URL` starts with `https://`.
- Sessions live only in memory (`token -> expiry`, 12 h TTL, max 100; expired
  entries are pruned lazily and the earliest-expiring session is evicted at
  capacity). Restarting the service invalidates all sessions.
- Per-IP login failure rate limit: 10 failed logins within 5 minutes →
  subsequent attempts (even with the correct password) return
  `429 rate_limited` until the window slides; a successful login resets the
  counter. The client IP is taken from `X-Real-IP` (set by OpenResty), then
  the first `X-Forwarded-For` entry, then the socket address.
- Every other admin endpoint accepts either the session cookie or
  `Authorization: Bearer <admin password>` (constant-time comparison against
  the configured SHA-256 hash; product publish tokens are not accepted).
- The admin password, its hash and session tokens are never logged.

### 5.2 Products and profile

Product sources (both are administered identically by every product endpoint):

- **`env`**: products configured in `DIST_TOKENS` (with optional display names
  from `DIST_PRODUCT_NAMES`). Their publish tokens are managed only through the
  environment file + restart; `POST .../token/rotate` returns
  `409 env_managed_product`.
- **`registry`**: products created through the management API and stored at
  `<DataDir>/products/<product>.json` (atomic writes, mode `0600`) with
  `{schemaVersion:1, product, publishTokenSHA256, createdAt, updatedAt}`. Only
  the token hash is stored; the plaintext token is returned once at creation or
  rotation and is never included in profiles, list responses or logs.

`GET /api/v1/admin/products` → `{"products":[ProductSummary]}` (sorted by
product ID), where each summary contains:

```json
{
  "product": "mytoken",
  "profile": {"schemaVersion": 1, "product": "mytoken", "name": "MyToken", "...": "..."},
  "releaseCount": 3,
  "source": "env",
  "createdAt": "2026-12-24T09:00:00Z",
  "updatedAt": "2026-12-24T09:00:00Z",
  "canRotateToken": false
}
```

`releaseCount` is the number of valid release manifests across all platforms
and channels. `source` is `"env"` or `"registry"`; `createdAt`/`updatedAt` are
present only for registry products; `canRotateToken` is `true` for registry
products and `false` for env products. Token hashes are never returned.
Unknown/invalid product segments on any `/api/v1/admin/products/{product}/...`
endpoint return `404 product_not_found` / `400 invalid_product`; registry
products are treated as valid for releases, profile, icon, publish, rollback,
retention, storage, cleanup and sweep. Every management API response carries
`Cache-Control: no-store`.

`POST /api/v1/admin/products` — JSON
`{"product":"newapp","name?":"New App","tagline?":"...","websiteURL?":"https://...","releasesURL?":"https://..."}`:

- `product` must match `^[a-z0-9][a-z0-9_-]{0,31}$` (`400 invalid_product`) and
  must not already exist in `DIST_TOKENS` or the registry
  (`409 product_exists`).
- Profile fields reuse the profile validation rules below (`400 invalid_name`,
  `invalid_tagline`, `invalid_website_url`, `invalid_releases_url`). When
  `name` is omitted or whitespace-only it defaults to the
  `DIST_PRODUCT_NAMES` entry for the product or the product ID.
- Generates a publish token from 32 `crypto/rand` bytes rendered as 64
  lowercase hex characters, stores only its SHA-256 hash in the registry,
  saves the initial profile and renders an empty-state landing page.
- Response `201` (the plaintext token appears only here):

```json
{"product":"newapp","token":"<64 lowercase hex, shown once>","profile":{...}}
```

`POST /api/v1/admin/products/{product}/token/rotate` — registry products get
a fresh token, their registry hash and `updatedAt` are overwritten and the old
token stops working immediately; response `200 {"product":"...","token":"<shown once>"}`.
Env products return `409 env_managed_product` (edit `DIST_TOKENS` in the
environment and restart instead); unknown products return
`404 product_not_found`. Creation and rotation reject any token hash already
bound to an env or registry product; registry changes take effect for
authentication without a restart.

Profile storage: `<DataDir>/profiles/<product>.json` (atomic writes, mode 0644):

```json
{
  "schemaVersion": 1,
  "product": "mytoken",
  "name": "MyToken",
  "tagline": "把多个大模型服务的用量、余额和重置时间，收进 macOS 菜单栏。",
  "websiteURL": "https://github.com/dick86114/MyToken",
  "releasesURL": "https://github.com/dick86114/MyToken/releases",
  "iconURL": "/p/mytoken/assets/icon-<sha12>.png",
  "updatedAt": "2026-12-24T09:00:00Z"
}
```

Default profile (when no file exists): `name` from `DIST_PRODUCT_NAMES` or the
product ID; tagline/URLs/iconURL empty. Validation:

- `name`: required, 1–64 bytes, single line (no control characters).
- `tagline`: optional, ≤ 160 bytes, single line.
- `websiteURL` / `releasesURL`: optional; when non-empty an absolute `http`/
  `https` URL with a host, no userinfo and no control characters (≤ 2048 bytes).
- `iconURL`: server-generated only (see below); ignored in requests.

`PUT /api/v1/admin/products/{product}/profile` — JSON
`{"name","tagline","websiteURL","releasesURL"}` (unknown fields ignored):
validates and saves the profile, regenerates the landing page and returns
`200 {"profile":{...},"landingURL":"/p/<product>/"}`.

### 5.3 Product icon

`POST /api/v1/admin/products/{product}/icon` — `multipart/form-data` field
`file` (single file):

- PNG or JPEG only, 1 byte – 512 KiB, validated with `image.DecodeConfig`
  (width and height 1–4096 px). Errors: `413 icon_too_large`,
  `400 empty_icon`, `400 invalid_image`, `400 unsupported_icon_type`,
  `400 invalid_icon` (missing file or dimensions out of range), `415
  unsupported_media_type`.
- Stored content-addressed at
  `<DataDir>/public/p/<product>/assets/icon-<sha256 first 12 hex>.<png|jpg>`
  (0644; identical content reuses the same path). `profile.iconURL` becomes
  the public path `/p/<product>/assets/icon-<sha12>.<png|jpg>`, the old icon
  file is removed when no longer referenced and the landing page is
  regenerated.
- Response: `200 {"profile":{...},"landingURL":"/p/<product>/"}`.

`DELETE /api/v1/admin/products/{product}/icon` — clears `profile.iconURL`
(landing page falls back to the monogram), removes the old icon file and
returns `200 {"profile":{...},"landingURL":"/p/<product>/"}` (idempotent).

Icon files are served with `Cache-Control: public, max-age=31536000, immutable`,
`Content-Type: image/png|image/jpeg` and `X-Content-Type-Options: nosniff`.

### 5.4 Releases

`GET /api/v1/admin/products/{product}/releases` → `{"product":"...","profile":{...},"releases":[Release]}`.
A `Release` is the full manifest object (`schemaVersion`, `product`,
`platform`, `channel`, `version`, `versionCode`, `publishedAt`, `notes`,
`mandatory`, `minSupportedVersion`, `releasePageURL`, `assets[]`) plus
`"isLatest": bool` (whether the channel's `latest.json` currently points at
this version). Ordering: platform `mac`, `android`, then others; channel
`stable`, `beta`, `preview`, then others; version semver descending. Corrupt
or identity-mismatched manifests are skipped with a server-side warning.

`GET /api/v1/admin/products/{product}/releases/{platform}/{channel}/{version}`
→ `200 {"release":Release}` (404 `version_not_found` when absent).

`PATCH /api/v1/admin/products/{product}/releases/{platform}/{channel}/{version}`
— JSON; all fields optional, only supplied fields are changed:

```json
{
  "notes": "plain text notes",
  "mandatory": true,
  "minSupportedVersion": "6.1.0 或空串清空",
  "releasePageURL": "https://... 或空串清空",
  "assets": [{"arch":"arm64","filename":"MyToken-6.5.8-arm64.dmg","displayName":"macOS · Apple Silicon (arm64)"}]
}
```

Rules:

- `notes` ≤ `MaxNotesBytes` (default 100,000 bytes); `mandatory` boolean.
- `minSupportedVersion`: empty string (or whitespace-only) clears it to
  `null`; otherwise a valid semver strictly less than the release `version`
  (`400 invalid_min_supported_version`).
- `releasePageURL`: empty string clears it; otherwise an absolute `http(s)`
  URL with a host and no userinfo (`400 invalid_release_page_url`).
- `assets`, when supplied, must contain exactly one entry per existing
  `arch` (no additions/removals; `400 invalid_assets` / `invalid_arch`).
  `filename` must match the filename rules (`ValidFilename`) and keep the
  existing extension (`400 invalid_filename`), and new filenames must be
  unique (`400 duplicate_filename`). `displayName` is optional, ≤ 80 bytes,
  single line (`400 invalid_display_name`); empty clears it.
- Renaming: under the product lock all inputs are validated first, then each
  renamed file is hardlinked (falling back to an atomic copy) from the old
  path to the new path under `files/<product>/<platform>/<version>/`. The old
  path is kept as a compatibility alias so old URLs keep returning `200`; an
  existing target with identical SHA-256/size is reused, while a target with
  different content is rejected with `409 file_conflict` and a missing source
  file with `409 file_missing`. Then the version manifest, the channel's
  `latest.json` (when it points at this version) and any other channel
  manifests/latest pointers referencing the renamed files with the same
  SHA-256 are rewritten atomically, and the landing page is regenerated.
- Metadata (`notes`, `mandatory`, `minSupportedVersion`, `releasePageURL`,
  `displayName`) is per channel/version; files are shared across channels for
  the same version, so renames propagate to other channels' filename/URL
  references.
- Response: `200 {"release":Release,"landingURL":"/p/<product>/"}`;
  `404 version_not_found` if the release does not exist.

### 5.5 Manual publish

`POST /api/v1/admin/products/{product}/publish` — `multipart/form-data`,
session cookie or admin bearer auth; the product comes from the URL (a
`product` form field is ignored). Fields (order-independent):

| Field | Description |
| --- | --- |
| `platform` | `mac` or `android` |
| `channel` | channel name; defaults to `stable` |
| `version` | semver |
| `versionCode` | required (> 0) for android; optional for mac |
| `arch` | mac: `arm64` or `x86_64`; android: `universal` (default when omitted) |
| `file` | installer file (streamed to `<data>/tmp`, max `DIST_MAX_FILE_BYTES`, non-empty); its filename must satisfy the filename rules for the platform |
| `notes` | release notes (≤ `MaxNotesBytes`) |
| `mandatory` | optional `true`/`false` |
| `minSupportedVersion` | optional semver ≤ version |
| `releasePageURL` | optional `http(s)` URL |
| `displayName` | optional asset display name (≤ 80 bytes single line) |
| `allowReplace` | optional `true`/`false` — allow replacing an existing version with different content |

Unknown multipart fields are ignored and never written; duplicate fields are
rejected (`400 invalid_field`). The uploaded file's SHA-256/size are computed
while streaming and wrapped into a `PublishRequest` validated and committed by
the same pipeline as `POST /api/v1/publish` (same status codes, `201`/`200`
and response body, same conflict/idempotency/allowReplace rules and landing
regeneration). Error codes match the public API plus `missing_asset`,
`empty_asset`, `duplicate_asset`.

### 5.6 Rollback

`POST /api/v1/admin/products/{product}/rollback` — JSON
`{"platform":"mac","channel":"stable","version":"6.5.8"}` (an optional
`product` field must match the URL product or yields `403 forbidden_product`).
Calls the same rollback logic as `POST /api/v1/rollback`, regenerates the
landing page and returns `200` with the manifest fields plus
`"landingURL":"/p/<product>/"`; `404 version_not_found` when the target does
not exist.

### 5.7 Management static files (`/admin`)

`/admin` and `/admin/*` are always served by dist-publisher (independent of
`DIST_SERVE_STATIC`):

- `/admin` → `302 /admin/` (when the console is available).
- `index.html` is served with `Cache-Control: no-cache`; files under
  `assets/` (hashed Vite output) are served with
  `Cache-Control: public, max-age=31536000, immutable`; other root files use
  `no-cache`; explicit `Content-Type` for html/js/css/json/svg/png/jpg/webp/
  ico/woff(2)/map; `X-Content-Type-Options: nosniff`.
- Non-asset paths without a matching file fall back to `index.html` (SPA
  routes); missing asset-looking paths (under `assets/` or with a file
  extension) return `404`; directories are never listed; traversal is
  rejected.
- Only `GET`/`HEAD` are allowed (`405` otherwise).
- When `DIST_ADMIN_TOKEN_SHA256` is unset, or `DIST_ADMIN_STATIC_DIR`
  (default `/usr/local/share/dist-admin`) has no `index.html`, a friendly
  `503` HTML installation hint page is returned without leaking filesystem
  paths.

### 5.8 Retention policy

`GET /api/v1/admin/products/{product}/retention` → current
`RetentionSettings`; `PUT` — JSON `{"keepVersions":N,"keepDays":D,"autoCleanup":bool}`
(all fields optional; omitted fields keep the current value, or the default
when no settings file exists yet — an old client that omits `keepDays` keeps
the saved value or defaults to `0`). Both return `200` with the effective
settings:

```json
{
  "schemaVersion": 1,
  "product": "mytoken",
  "keepVersions": 5,
  "keepDays": 0,
  "autoCleanup": true,
  "updatedAt": "2026-12-24T09:00:00Z"
}
```

- Stored at `<DataDir>/settings/<product>.json` (atomic write, mode `0644`).
- Defaults: `keepVersions=5`, `keepDays=0` (time rule disabled),
  `autoCleanup=true`. Valid ranges: `keepVersions` 1–100, `keepDays` 0–3650
  days. Out-of-range or wrongly typed values return `400 invalid_retention`;
  malformed JSON returns `400 invalid_request`. Changes apply to subsequent
  automatic and manual cleanup runs immediately.
- **Retention rule** (union, evaluated per `(product, platform, channel)` with
  that channel's `versions/` sorted semver-descending and indexed `i` from 0):
  a version is kept iff any of:
  1. it is the channel's `latest.json` target (always kept); or
  2. `i < keepVersions` (newest N versions); or
  3. `keepDays > 0` and the manifest's `publishedAt` is at most `keepDays` days
     old (versions published within the last D days; if `publishedAt` is
     missing or unparseable the version is conservatively kept and recorded as
     skipped with `missing_published_at` / `invalid_published_at`).
- Versions that fail all three conditions become cleanup candidates (reason
  `exceeds_keep_versions` when `keepDays=0`, or
  `exceeds_keep_versions_and_days` when `keepDays>0` and both the count and
  time checks fail). A candidate referenced by **any** channel's `latest.json`
  is skipped with reason `referenced_by_latest`. Deletion is cross-channel: it
  removes the version manifest from every channel and the shared
  `files/<product>/<platform>/<version>/` directory.
- Automatic cleanup runs once at service startup (`NewService`, after layout
  and history backfill) for every effective product with `autoCleanup=true`,
  after every successful publish of that product (including admin publish;
  rollback does not change the version set), and on demand via `POST .../cleanup`.
  **Note for backups:** versions outside the retention policy are deleted from
  `files/` and `manifests/` automatically; increase `keepVersions` or disable
  `autoCleanup` if you need to retain older installers.

### 5.9 Storage usage

`GET /api/v1/admin/products/{product}/storage` → `200`:

```json
{
  "product": "mytoken",
  "totalBytes": 123456,
  "filesBytes": 123456,
  "disk": {"totalBytes": 107374182400, "freeBytes": 53687091200},
  "platforms": [
    {
      "platform": "mac",
      "totalBytes": 100000,
      "versions": [
        {
          "version": "6.5.9",
          "versionCode": 0,
          "bytes": 60000,
          "files": [{"filename": "MyToken-6.5.9-arm64.dmg", "size": 60000}],
          "channels": [{"channel": "stable", "isLatest": true, "inHistory": true}],
          "isLatestAnyChannel": true,
          "deletable": false
        }
      ]
    }
  ]
}
```

- Counts only regular files under `<DataDir>/files/<product>/`; installers
  shared by multiple channels for the same version are counted once (per
  version directory). `totalBytes` and `filesBytes` both reflect those
  installer files.
- `disk` reports the filesystem hosting the data directory via `statfs`
  (`freeBytes` = available bytes); it is `null` when `statfs` fails.
- `channels[].isLatest` says whether that channel's `latest.json` points at the
  version; `channels[].inHistory` says whether the version is listed in that
  channel's `history.json`. `isLatestAnyChannel` is true when any channel's
  `latest.json` references the version; `deletable` is false for any latest
  version and true otherwise.
- Missing files/directories are tolerated (reported as 0 bytes / empty file
  lists, never an error). `platforms` and `files`/`channels` arrays are `[]`
  when empty.
- Only retrieval of metadata; no cleanup is performed by this endpoint.

### 5.10 Cleanup (preview and execute)

`POST /api/v1/admin/products/{product}/cleanup` — JSON `{"dryRun":bool}`
(`{}` or an empty body means `dryRun=false`). Computes the retention rule and,
unless `dryRun=true`, deletes candidates under the product lock, then rebuilds
the landing page and all channel history indexes:

```json
{
  "dryRun": false,
  "keepVersions": 5,
  "keepDays": 0,
  "candidates": [
    {"platform":"mac","version":"6.4.0","bytes":12345,"channels":["stable"],
     "publishedAt":"2026-11-01T00:00:00Z","reason":"exceeds_keep_versions"}
  ],
  "skipped": [
    {"platform":"mac","version":"6.4.1","reason":"referenced_by_latest"}
  ],
  "deleted": [
    {"platform":"mac","version":"6.4.0","bytes":12345,"channels":["stable"],
     "publishedAt":"2026-11-01T00:00:00Z","reason":"exceeds_keep_versions"}
  ],
  "freedBytes": 12345
}
```

- `candidates[].bytes` / `freedBytes` are installer bytes under
  `files/<product>/<platform>/<version>/` (manifest JSON sizes are not
  included); `channels` lists the channels whose version manifest would be
  deleted for the shared version.
- `skipped[].reason`: `referenced_by_latest` (another channel's latest),
  `missing_published_at` / `invalid_published_at` (conservative keep),
  `latest_check_failed`, or `unsafe_path` failures reported as errors.
- `dryRun=true` performs no writes at all (no manifest/file deletion, no
  landing/history rewrite, `deleted=[]`, `freedBytes=0`). Actual runs log the
  deleted versions and `freedBytes`; skipped versions are logged with their
  reason.

### 5.11 Manual version deletion

`DELETE /api/v1/admin/products/{product}/releases/{platform}/{version}` →
`200 {"deleted":true,"platform":"mac","version":"6.5.8","freedBytes":12345}`.
Deletes the `(product, platform, version)` object across all channels:

1. Any channel's `latest.json` referencing the version → `409 version_is_latest`;
   the request is rejected before anything is modified.
2. Removes `manifests/<product>/<platform>/<channel>/versions/<version>.json`
   from every valid channel.
3. Removes the whole `files/<product>/<platform>/<version>/` directory.
4. Rebuilds the landing page and every channel's `history.json`.

- Symlinks and paths escaping the data root are refused (`409 unsafe_path`);
  safety checks run before any removal so a rejected request leaves manifests
  and installers untouched. `freedBytes` is the installer bytes removed.
- Deletion is idempotent in the sense that a second request for an already
  removed version returns `404 version_not_found`; invalid platform/version
  segments return `400 invalid_platform` / `invalid_version`.

### 5.12 Unreferenced installer sweep

`POST /api/v1/admin/products/{product}/sweep` — JSON `{"dryRun":bool}`. Scans
`files/<product>/<platform>/<version>/` directories and selects those whose
version has no valid version manifest in any channel and is not referenced by
any channel's `latest.json` (for example orphaned uploads or directories left
after a corrupt manifest). Returns:

```json
{
  "dryRun": false,
  "candidates": [{"platform":"mac","version":"6.4.0","bytes":12345}],
  "deleted": [{"platform":"mac","version":"6.4.0","bytes":12345}],
  "freedBytes": 12345
}
```

- Valid versions and versions referenced by any `latest.json` are always kept.
- Symbolic links (version directories or entries inside them) are never
  followed or deleted; such candidates are skipped with a warning.
- `dryRun=true` lists candidates without modifying anything. Actual runs
  delete candidates under the product lock, log the freed bytes and rebuild
  landing/history indexes.
- Only `files/` installer directories are swept; `profiles/`, icons,
  `latest.json`, `manifests/` and staged uploads in `tmp/` are not removed by
  this endpoint.

## 6. Publish API

`POST /api/v1/publish` — `Content-Type: multipart/form-data`, Bearer auth.

Multipart parts (order-independent; `manifest` must appear exactly once):

| Part | Description |
| --- | --- |
| `manifest` | JSON object described below (max 1 MiB) |
| `asset-0` … `asset-N` | Installer file streams, matching `manifest.assets` by index |
| `historical` | Optional form field `true`/`false` — do not move `latest.json` |
| `allowReplace` | Optional form field `true`/`false` — allow replacing an existing version with different content |

`historical` and `allowReplace` may also be set as boolean fields inside the
`manifest` JSON; the form field and manifest field are OR-ed.

Manifest JSON (unknown fields and trailing data are rejected):

```json
{
  "product": "mytoken",
  "platform": "mac",
  "channel": "stable",
  "version": "6.5.8",
  "versionCode": 0,
  "notes": "release notes",
  "mandatory": false,
  "minSupportedVersion": null,
  "releasePageURL": "https://github.com/dick86114/MyToken/releases/tag/v6.5.8",
  "assets": [
    {
      "arch": "arm64",
      "filename": "MyToken-6.5.8-arm64.dmg",
      "displayName": "macOS · Apple Silicon (arm64)",
      "sha256": "<64 hex>",
      "size": 12345678
    }
  ]
}
```

- `channel` defaults to `stable`; `arch` defaults to `universal` for android;
  `versionCode` is required (> 0) for android; `size` is optional per asset
  (when omitted the server records the actual uploaded size; when provided it
  must match the upload); `sha256` is required and must match the upload
  (uppercase hex is accepted and normalised to lowercase).
- Limits: total request body ≤ 1 GiB (`DIST_MAX_BODY_BYTES`), each file
  ≤ 512 MiB (`DIST_MAX_FILE_BYTES`), ≤ 8 assets per version, manifest ≤ 1 MiB,
  notes ≤ 100,000 bytes, upload read deadline 10 minutes
  (`DIST_UPLOAD_TIMEOUT`).

Processing semantics:

1. Authenticate, then stream each asset to `<data>/tmp` while computing SHA-256
   and size (never buffered in memory). Any error removes all temp files.
2. Validate manifest fields, cross-product ownership, and verify declared
   `sha256`/`size` against the uploaded bytes.
3. Under a per-product lock:
   - If `versions/<version>.json` does not exist: move temp files into
     `files/<product>/<platform>/<version>/<filename>`, write the version
     manifest, and (unless `historical=true`) atomically replace `latest.json`.
   - If it exists and the semantic content is identical (metadata plus asset
     `arch`/`filename`/`sha256`/`size`, ignoring `publishedAt` and derived
     URLs): **idempotent success** `200`; original `publishedAt` is preserved,
     missing files are repaired, and `latest.json` is refreshed unless
     `historical=true`.
   - If it exists with different content and `allowReplace` is not set:
     `409 version_conflict`, nothing is modified.
   - If `allowReplace` is set: files are overwritten, the version manifest is
     rewritten with a new `publishedAt`, and `latest.json` is refreshed unless
     `historical=true`. To preserve the invariant that every `latest.json`
     matches the bytes on disk:
     - `historical=true` + `allowReplace=true` targeting a version currently
       referenced by **any** `latest.json` for the same product/platform (the
       same channel or another channel) is rejected with
       `409 latest_version_conflict`; nothing is modified. Publish without
       `historical=true` on that channel (so `latest.json` is updated
       atomically) or roll back first.
     - A non-historical publish on the same channel is allowed: it atomically
       updates that channel's `latest.json` together with the files.
     - Replacing content that another channel's `latest.json` references is
       rejected with `409 file_conflict` (files are shared across channels).
     - Replacing a version that no `latest.json` references (e.g. an older
       historical version) is allowed with `historical=true` + `allowReplace`.
     - A replacement whose content is identical to what the referencing
       `latest.json` already declares is allowed (no byte change).
   - A differing pre-existing file for a new version (e.g. orphan or another
     channel) also yields `409 file_conflict` unless `allowReplace` applies.
4. Regenerate `public/p/<product>/index.html` atomically.
5. Respond `201` (created or replaced) or `200` (idempotent no-op):

```json
{
  "product": "mytoken",
  "platform": "mac",
  "channel": "stable",
  "version": "6.5.8",
  "manifestURL": "https://download.example.com/manifests/mytoken/mac/stable/latest.json",
  "versionManifestURL": "https://download.example.com/manifests/mytoken/mac/stable/versions/6.5.8.json",
  "landingURL": "https://download.example.com/p/mytoken/",
  "assets": [
    {
      "arch": "arm64",
      "filename": "MyToken-6.5.8-arm64.dmg",
      "url": "https://download.example.com/files/mytoken/mac/6.5.8/MyToken-6.5.8-arm64.dmg",
      "sha256": "<64 hex>",
      "size": 12345678
    }
  ]
}
```

For `historical=true`, `manifestURL` points at `versions/<version>.json` because
`latest.json` is intentionally left untouched. `versionManifestURL` is always
the version manifest URL.

Invariant: after every successful publish or rollback, every `latest.json` and
the files under `files/...` it points at have matching `sha256`/`size` values.
`historical=true` never moves `latest.json`, so it cannot change the content of
a version a `latest.json` references; such a request returns
`409 latest_version_conflict` before any file or pointer is modified.

## 7. Rollback API

`POST /api/v1/rollback` — `Content-Type: application/json` (charset allowed),
Bearer auth.

```json
{"product":"mytoken","platform":"mac","channel":"stable","version":"6.5.7"}
```

- `channel` defaults to `stable`.
- Requires `manifests/<product>/<platform>/<channel>/versions/<version>.json`
  to exist (otherwise `404 version_not_found`).
- Atomically copies that manifest to `latest.json` and regenerates the landing
  page.
- Returns `200` with the full manifest JSON that is now latest.

## 8. Health API

`GET /api/v1/health` (HEAD also allowed) → `200`:

```json
{"status":"ok"}
```

No other information is exposed. Other methods return `405`.

## 9. Error responses

All API errors return JSON:

```json
{"error":"invalid_filename","message":"assets[0].filename: ..."}
```

| HTTP | `error` codes | Meaning |
| --- | --- | --- |
| 400 | `invalid_manifest`, `invalid_request`, `invalid_product`, `invalid_platform`, `invalid_channel`, `invalid_version`, `invalid_version_code`, `invalid_notes`, `invalid_min_supported_version`, `invalid_release_page_url`, `invalid_assets`, `too_many_assets`, `invalid_arch`, `invalid_filename`, `invalid_sha256`, `invalid_size`, `duplicate_arch`, `duplicate_filename`, `checksum_mismatch`, `size_mismatch`, `missing_manifest`, `duplicate_manifest`, `missing_asset`, `unexpected_asset`, `duplicate_asset`, `invalid_asset_field`, `empty_asset`, `unexpected_field`, `invalid_field`, `malformed_multipart`; admin: `invalid_name`, `invalid_tagline`, `invalid_website_url`, `invalid_releases_url`, `invalid_display_name`, `invalid_icon`, `invalid_image`, `unsupported_icon_type`, `empty_icon`, `invalid_retention`, `missing_asset`, `empty_asset`, `duplicate_asset` | Validation / integrity / malformed upload |
| 401 | `unauthorized`, `invalid_token` | Missing/malformed/unknown bearer token or session; `invalid_token` is returned for a wrong admin login password |
| 403 | `forbidden_product` | Token is valid but bound to a different product, or admin rollback body product does not match the URL |
| 404 | `not_found`, `version_not_found`, `product_not_found` | Unknown endpoint, rollback/patch/delete target missing, or product not configured |
| 405 | `method_not_allowed` | Wrong HTTP method (see `Allow` header) |
| 409 | `version_conflict`, `file_conflict`, `latest_version_conflict`, `file_missing`, `product_exists`, `env_managed_product`, `version_is_latest`, `unsafe_path` | Same version/file already exists with different content; inconsistent `latest.json`; missing rename source; duplicate product ID; trying to rotate an env-managed product token; deleting a version referenced by any channel's `latest.json`; refusing to follow a symbolic link / unsafe path |
| 413 | `payload_too_large`, `file_too_large`, `manifest_too_large`, `icon_too_large` | Size limit exceeded |
| 415 | `unsupported_media_type` | Wrong `Content-Type` |
| 429 | `rate_limited` | Too many failed admin login attempts from the same IP (`Retry-After` header) |
| 500 | `internal_error`, `corrupt_manifest` | Server-side failure (details only in logs) |
| 503 | `admin_not_configured` | Management API requested without `DIST_ADMIN_TOKEN_SHA256` |

Authentication is checked before the request body is read. Product ownership
(`403`) is checked before full manifest validation.

## 10. Landing page

Generated statically at `public/p/<product>/index.html` on every publish,
rollback, release patch, profile update, icon change, version deletion or
cleanup/sweep that removes data for that product:

- **Direction B editorial light design**: white / `#f5f5f7` surfaces, link blue
  `#0066cc` / button blue `#0071e3`, macOS blue / Android green platform cards,
  large hero title, sticky anchor navigation, two-column release notes,
  collapsible checksum/history accordion, responsive mobile layout, light/dark
  via `prefers-color-scheme`, visible focus, ≥ 4.5:1 contrast, and
  reduced-motion / reduced-transparency / high-contrast media queries. Zero
  JavaScript, no external resources: inline CSS, system fonts, inline SVG and
  the uploaded product icon only. No fabricated/demo data is ever rendered.
- **Profile**: product name, tagline, icon, website and release links come from
  `<DataDir>/profiles/<product>.json` (defaults: `DIST_PRODUCT_NAMES` or the
  product ID). Without an icon the page shows a generated monogram; invalid
  icon URLs are dropped. `websiteURL`, `releasesURL` and platform
  `releasePageURL` are rendered only when they pass the absolute `http(s)` URL
  check (host present, no userinfo/control characters); invalid/unsafe values
  are hidden. All text and attributes are escaped via `html/template`. The
  page's single `<link rel="icon">` uses the uploaded product icon with its
  MIME type (`image/png` / `image/jpeg`); without an icon it falls back to an
  inline base64 SVG monogram data URI, still with zero external resources.
- **Only the `stable` channel is shown.** For each platform the page shows the
  `stable` channel's `latest.json` and the `stable` versions directory. Other
  channels (`beta`, `preview`, ...) are still published and readable through
  the manifest API, but are never displayed on the public landing page — not
  even as a fallback when stable is absent. Platforms without a stable
  `latest.json` are omitted; when no platform has a stable release the page
  renders an empty state (profile name/tagline/icon + 「暂无正式版本」). Platforms
  are ordered mac, android, then others. Landing generation is triggered by
  every publish/rollback/release edit/profile/icon change and always reflects
  the current stable state.
- **Hero**: the version chip shows each platform's real version, e.g.
  「正式版 · macOS v6.5.9 · Android v6.5.8」 (or 「正式版 v6.5.9」 for one
  platform); the right-hand stage shows the uploaded icon (or monogram), brand
  bar and a latest-release summary built from the real stable manifests.
- **Platform cards**: real version, filename, human-readable size, architecture
  / display name, release notes (plain text, HTML-escaped, newlines preserved
  in a `pre-wrap` panel), download buttons (an asset `displayName` takes
  priority over the default Apple Silicon / Intel / Android APK label), the
  optional release page link, the Android QR code (embedded PNG data URI
  generated at 256px and displayed at 176px, encoding the APK's static URL)
  and a SHA-256 prefix link.
- **Checksum & history**: a `<details>` accordion lists every asset's full
  SHA-256 (selectable) and the `stable` history versions sorted
  semver-descending (current excluded, up to 50), each with direct asset links
  and a link to its version manifest JSON.

## 11. Security model

- Product publish tokens are stored only as SHA-256 hashes: env products in
  `/etc/app-dist/dist-publisher.env` (mode 600) and registry products in
  `<DataDir>/products/<product>.json` (mode 0600). Plaintext tokens exist only
  in CI secrets and the one-time create/rotate response; they are never stored
  on disk or logged.
- Constant-time token hash comparison across every effective (env + registry)
  product; branch-free accumulation; product binding; cross-product `403`.
  Registry create/rotate updates the in-memory token snapshot immediately and
  rejects hashes already bound to another product.
- Strict regex validation of every path segment plus a `safeJoin` check that
  rejects `.`, `..`, path separators and NUL, preventing path traversal.
- Uploads stream to `<data>/tmp` (same filesystem) with a hard size cap; failed
  or rejected requests delete all temp files; nothing is written into
  `files/`, `manifests/` or `public/` until validation passes.
- Atomic writes (temp + fsync + rename) for manifests, landing pages, assets,
  product registry records and retention settings; per-product lock for
  concurrent publishes, cleanup, sweep, version deletion and admin edits so
  manifests, latest pointers and installer directories cannot be interleaved
  destructively.
- Static read paths are read-only (OpenResty `limit_except GET HEAD`, directory
  listing disabled, hidden files denied). The API listens on loopback only.
- Management API: admin password stored only as a SHA-256 hash
  (`DIST_ADMIN_TOKEN_SHA256`), verified in constant time; sessions are random
  32-byte tokens in an in-memory map (12 h TTL, cap 100) sent as
  `HttpOnly; SameSite=Strict` cookies (plus `Secure` over HTTPS); login
  failures are rate-limited per IP; admin requests are logged without
  passwords or session tokens.
- Management writes: profile and icon uploads are validated (name/tagline
  length and single-line rules, absolute http(s) URLs with no userinfo, PNG/
  JPEG decoding with max 512 KiB and 4096 px dimensions) and written
  atomically under `<DataDir>/profiles/` and
  `<DataDir>/public/p/<product>/assets/`; every path segment and filename is
  regex/safeJoin validated; release edits run under the per-product lock and
  rename files with hardlinks/copies while keeping old URLs valid.
- Registry/settings writes use atomic replacement with explicit modes (`0600`
  for product records, `0644` for retention settings). `GET /api/v1/admin/products`
  never returns token hashes. Cleanup/version deletion/sweep refuse symbolic
  links in the paths they inspect or remove, reject path segments escaping the
  data root, never delete a version referenced by any channel's `latest.json`,
  and check safety across all targets before removing anything.
- Requests are logged without Authorization headers or bodies; product publish
  tokens (plaintext and hashes), the admin password and session tokens never
  appear in logs or stored files; the plaintext publish token appears only once
  in the create/rotate response body.

## 12. Local development mode

`DIST_SERVE_STATIC=true` makes the Go server also serve `/manifests/`,
`/files/` and `/p/` from the data directory with the same cache headers as the
OpenResty template. This exists for local end-to-end testing only; keep it
`false` in production where OpenResty serves those paths.

The management API and `/admin` are always served by the Go process. Set
`DIST_ADMIN_TOKEN_SHA256="$(printf '%s' 'dev-admin-password' | shasum -a 256 | awk '{print $1}')"`
(or `sha256sum` on Linux) to enable them, and point
`DIST_ADMIN_STATIC_DIR` at a built admin console (for example
`admin-web/dist`) to serve it at `/admin/`. Without the token, admin API
requests return `503 admin_not_configured` and `/admin` shows an installation
hint page.
