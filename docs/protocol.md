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
- **Health check** (`GET /api/v1/health`) is proxied to the same loopback
  service.

The Go service writes every file atomically (temp file in the same directory,
`fsync`, `rename`) and regenerates the product landing page after each publish
or rollback. Operations for the same product are serialised with an in-process
mutex; run a single `dist-publisher` instance per data directory.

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
| Installer file | `/files/<product>/<platform>/<version>/<filename>` |
| Download landing page | `/p/<product>/` |
| Publish API | `POST /api/v1/publish` |
| Rollback API | `POST /api/v1/rollback` |
| Health check | `GET /api/v1/health` |

Examples:

- `https://download.example.com/manifests/mytoken/mac/stable/latest.json`
- `https://download.example.com/manifests/mytoken/android/stable/latest.json`
- `https://download.example.com/files/mytoken/mac/6.5.8/MyToken-6.5.8-arm64.dmg`
- `https://download.example.com/p/mytoken/`

Note: the file path does **not** include the channel. Publishing the same
version to two channels with different binaries is rejected with `409
file_conflict`; use different versions per channel if the content differs.

Path segment rules (enforced before anything touches the filesystem):

| Segment | Rule |
| --- | --- |
| `product` | `^[a-z0-9][a-z0-9_-]{0,31}$`, must be configured with a token |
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
| `assets` | array | 1–8 entries; `sha256` always 64 lowercase hex; `size` is the actual uploaded byte count; `url` is an absolute URL on the distribution base URL. |

Client-side validation requirements (all clients):

- Verify `schemaVersion == 1`, `product`/`platform`/`channel` match the request.
- Verify semver / `versionCode` are valid and newer than the installed version.
- Require `sha256` to be present and well formed; verify the downloaded file's
  SHA-256 before installing; reject on mismatch.
- Require every asset URL to be HTTPS and its host to equal the configured
  distribution host (prevents pointer tampering from redirecting downloads).
- Ignore unknown fields for forward compatibility.

## 4. Authentication

- Header: `Authorization: Bearer <token>`.
- Configuration stores only `SHA-256(token)` per product (`DIST_TOKENS`).
  Tokens are compared in constant time against every configured product.
- Each token is bound to exactly one product. A valid token used for a different
  `product` returns `403 forbidden_product`.
- Missing/malformed header or unknown token returns `401 unauthorized` with
  `WWW-Authenticate: Bearer realm="app-dist"`.
- Tokens are never logged and never written to disk by the server.

## 5. Publish API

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

## 6. Rollback API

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

## 7. Health API

`GET /api/v1/health` (HEAD also allowed) → `200`:

```json
{"status":"ok"}
```

No other information is exposed. Other methods return `405`.

## 8. Error responses

All API errors return JSON:

```json
{"error":"invalid_filename","message":"assets[0].filename: ..."}
```

| HTTP | `error` codes | Meaning |
| --- | --- | --- |
| 400 | `invalid_manifest`, `invalid_request`, `invalid_product`, `invalid_platform`, `invalid_channel`, `invalid_version`, `invalid_version_code`, `invalid_notes`, `invalid_min_supported_version`, `invalid_release_page_url`, `invalid_assets`, `too_many_assets`, `invalid_arch`, `invalid_filename`, `invalid_sha256`, `invalid_size`, `duplicate_arch`, `duplicate_filename`, `checksum_mismatch`, `size_mismatch`, `missing_manifest`, `duplicate_manifest`, `missing_asset`, `unexpected_asset`, `duplicate_asset`, `invalid_asset_field`, `empty_asset`, `unexpected_field`, `invalid_field`, `malformed_multipart` | Validation / integrity / malformed upload |
| 401 | `unauthorized` | Missing, malformed or unknown bearer token |
| 403 | `forbidden_product` | Token is valid but bound to a different product |
| 404 | `not_found`, `version_not_found` | Unknown endpoint or rollback target missing |
| 405 | `method_not_allowed` | Wrong HTTP method (see `Allow` header) |
| 409 | `version_conflict`, `file_conflict`, `latest_version_conflict` | Same version/file already exists with different content; or a historical/allowReplace publish would make `latest.json` inconsistent with the files |
| 413 | `payload_too_large`, `file_too_large`, `manifest_too_large` | Size limit exceeded |
| 415 | `unsupported_media_type` | Wrong `Content-Type` |
| 500 | `internal_error`, `corrupt_manifest` | Server-side failure (details only in logs) |

Authentication is checked before the request body is read. Product ownership
(`403`) is checked before full manifest validation.

## 9. Landing page

Generated statically at `public/p/<product>/index.html` on every publish and
rollback for that product:

- Product display name from `DIST_PRODUCT_NAMES` (falls back to product ID),
  shown with a generated monogram avatar and the subtitle 「官方安装包下载」.
- **Only the `stable` channel is shown.** For each platform the page shows the
  `stable` channel's `latest.json` and the `stable` versions directory. Other
  channels (`beta`, `preview`, ...) are still published and readable through
  the manifest API, but are never displayed on the public landing page — not
  even as a fallback when stable is absent. Platforms without a stable
  `latest.json` are omitted; when no platform has a stable release the page
  renders an empty state (product name + 「暂无正式版本」). Platforms are
  ordered mac, android, then others. Landing generation is triggered by every
  publish/rollback (any channel) and always reflects the current stable state.
- Shows the stable version pill, 「正式版」 tag, publish time, a hero
  version/date chip (from the first platform), release notes (HTML-escaped,
  rendered in a `pre-wrap` panel preserving line breaks), optional release page
  link, large download buttons (with filename and human-readable size), and
  collapsible details sections for SHA-256 checksums and history.
- `releasePageURL` is rendered as 「查看发布说明」 only when it is an absolute
  `http`/`https` URL with a host and no userinfo; other values are dropped.
  All attributes and text are escaped via `html/template`.
- Mac: one button per architecture present in the manifest (`arm64`,
  `x86_64`), labelled Apple Silicon / Intel; absent architectures are not
  shown.
- Android: APK download button plus an embedded QR code (`<img>` with a
  `data:image/png;base64,...` data URI, generated at 256px and displayed at
  176px) encoding the APK's static URL, laid out beside the button on wider
  screens. No external CDN, no JavaScript, no external fonts/images; CSS is
  inline, uses design tokens with `prefers-color-scheme` light/dark themes and
  is responsive.
- History: versions of the `stable` channel sorted semver-descending (current
  excluded, up to 50), each with direct asset links and a link to its version
  manifest JSON, inside a styled `<details>` element.

## 10. Security model

- Only token SHA-256 hashes are stored in configuration (`/etc/app-dist/
  dist-publisher.env`, mode 600). Plaintext tokens live only in CI secrets.
- Constant-time token hash comparison; product binding; cross-product `403`.
- Strict regex validation of every path segment plus a `safeJoin` check that
  rejects `.`, `..`, path separators and NUL, preventing path traversal.
- Uploads stream to `<data>/tmp` (same filesystem) with a hard size cap; failed
  or rejected requests delete all temp files; nothing is written into
  `files/`, `manifests/` or `public/` until validation passes.
- Atomic writes (temp + fsync + rename) for manifests, landing pages and
  assets; per-product lock for concurrent publishes.
- Static read paths are read-only (OpenResty `limit_except GET HEAD`, directory
  listing disabled, hidden files denied). The API listens on loopback only.
- Requests are logged without Authorization headers or bodies; tokens never
  appear in logs, responses or stored files.

## 11. Local development mode

`DIST_SERVE_STATIC=true` makes the Go server also serve `/manifests/`,
`/files/` and `/p/` from the data directory with the same cache headers as the
OpenResty template. This exists for local end-to-end testing only; keep it
`false` in production where OpenResty serves those paths.
