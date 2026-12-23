#!/usr/bin/env bash
# publish-dist.sh — upload one app artifact + manifest to the distribution server.
#
# Usage: scripts/publish-dist.sh [options]
# Run with --help for the option list. All options also have DIST_* environment
# variable fallbacks; prefer DIST_TOKEN for the token so it never appears in
# process arguments or shell history.
#
# Behaviour:
#   * Streams the file to POST <base-url>/api/v1/publish as multipart/form-data
#     (manifest JSON + asset-0).
#   * Prints the returned manifest URL on success.
#   * Re-running the same version with identical content is idempotent (the
#     server answers 200; 201 means newly created/replaced).
#   * The token is written only to a mode-600 temporary curl config file; it is
#     never echoed and never passed on the curl command line.
#
# Exit codes:
#   0  success (HTTP 200 idempotent or 201 created/replaced)
#   2  usage / local configuration error (bad flags, missing file, bad input)
#   3  authentication or authorization failure (HTTP 401/403)
#   4  conflict (HTTP 409: version or file already exists with different content)
#   5  request rejected (HTTP 400/404/413/415/422: validation, limits, bad hash)
#   6  server error (HTTP 5xx)
#   7  network / curl error or unexpected HTTP status

set -euo pipefail
umask 077

PROG="$(basename "$0")"

die() {
  local code="$1"
  shift
  printf '%s: error: %s\n' "$PROG" "$*" >&2
  exit "$code"
}

usage() {
  cat <<'EOF'
Usage: publish-dist.sh --base-url URL --token TOKEN --product P --platform mac|android \
                       --version V --file PATH [options]

Required:
  --base-url URL           Distribution base URL (env DIST_BASE_URL), e.g. https://download.example.com
  --token TOKEN            Product publish token (env DIST_TOKEN preferred)
  --product NAME           Product ID, e.g. mytoken (env DIST_PRODUCT)
  --platform mac|android   Target platform (env DIST_PLATFORM)
  --version VERSION        Semantic version, e.g. 6.5.8 (env DIST_VERSION)
  --file PATH              Installer file to upload (env DIST_FILE)

Optional:
  --channel CHANNEL        Channel, default stable (env DIST_CHANNEL)
  --version-code N         Android versionCode; required for android (env DIST_VERSION_CODE)
  --arch ARCH              Asset arch: mac arm64|x86_64 (required for mac);
                           android defaults to universal (env DIST_ARCH)
  --notes-file PATH        File containing release notes (env DIST_NOTES_FILE)
  --notes STRING           Inline release notes; ignored if --notes-file is set (env DIST_NOTES)
  --mandatory true|false   Mandatory update flag, default false (env DIST_MANDATORY)
  --release-page-url URL   Release page link (env DIST_RELEASE_PAGE_URL)
  --timeout SECONDS        Curl max time in seconds, default 600 (env DIST_TIMEOUT)
  --historical true|false  Publish metadata/file without moving latest.json (env DIST_HISTORICAL)
  --allow-replace true|false  Allow replacing an existing version with different content (env DIST_ALLOW_REPLACE)
  -h, --help               Show this help

Exit codes: 0 ok, 2 usage, 3 auth, 4 conflict, 5 rejected, 6 server error, 7 network.
EOF
}

# Defaults from environment.
base_url="${DIST_BASE_URL:-}"
token="${DIST_TOKEN:-}"
product="${DIST_PRODUCT:-}"
platform="${DIST_PLATFORM:-}"
channel="${DIST_CHANNEL:-stable}"
version="${DIST_VERSION:-}"
version_code="${DIST_VERSION_CODE:-}"
arch="${DIST_ARCH:-}"
file="${DIST_FILE:-}"
notes_file="${DIST_NOTES_FILE:-}"
notes_inline="${DIST_NOTES:-}"
mandatory="${DIST_MANDATORY:-false}"
release_page_url="${DIST_RELEASE_PAGE_URL:-}"
timeout="${DIST_TIMEOUT:-600}"
historical="${DIST_HISTORICAL:-false}"
allow_replace="${DIST_ALLOW_REPLACE:-false}"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --base-url) base_url="${2:-}"; shift 2 ;;
    --token) token="${2:-}"; shift 2 ;;
    --product) product="${2:-}"; shift 2 ;;
    --platform) platform="${2:-}"; shift 2 ;;
    --channel) channel="${2:-}"; shift 2 ;;
    --version) version="${2:-}"; shift 2 ;;
    --version-code) version_code="${2:-}"; shift 2 ;;
    --arch) arch="${2:-}"; shift 2 ;;
    --file) file="${2:-}"; shift 2 ;;
    --notes-file) notes_file="${2:-}"; shift 2 ;;
    --notes) notes_inline="${2:-}"; shift 2 ;;
    --mandatory) mandatory="${2:-}"; shift 2 ;;
    --release-page-url) release_page_url="${2:-}"; shift 2 ;;
    --timeout) timeout="${2:-}"; shift 2 ;;
    --historical) historical="${2:-}"; shift 2 ;;
    --allow-replace) allow_replace="${2:-}"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) die 2 "unknown argument: $1 (use --help)" ;;
  esac
done

[[ -n "$base_url" ]] || die 2 "--base-url (or DIST_BASE_URL) is required"
[[ -n "$token" ]] || die 2 "--token (or DIST_TOKEN) is required"
[[ -n "$product" ]] || die 2 "--product (or DIST_PRODUCT) is required"
[[ -n "$platform" ]] || die 2 "--platform (or DIST_PLATFORM) is required"
[[ -n "$version" ]] || die 2 "--version (or DIST_VERSION) is required"
[[ -n "$file" ]] || die 2 "--file (or DIST_FILE) is required"
[[ -n "$channel" ]] || channel="stable"

case "$platform" in
  mac|android) ;;
  *) die 2 "platform must be mac or android, got: $platform" ;;
esac

if [[ "$platform" == "android" && -z "$arch" ]]; then
  arch="universal"
fi
[[ -n "$arch" ]] || die 2 "--arch is required for platform mac (arm64 or x86_64)"

case "$mandatory" in
  true|false) ;;
  1) mandatory="true" ;;
  0) mandatory="false" ;;
  *) die 2 "--mandatory must be true or false, got: $mandatory" ;;
esac
case "$historical" in
  true|false) ;;
  1) historical="true" ;;
  0) historical="false" ;;
  *) die 2 "--historical must be true or false, got: $historical" ;;
esac
case "$allow_replace" in
  true|false) ;;
  1) allow_replace="true" ;;
  0) allow_replace="false" ;;
  *) die 2 "--allow-replace must be true or false, got: $allow_replace" ;;
esac

if [[ "$token" == *$'\n'* || "$token" == *$'\r'* ]]; then
  die 2 "token must not contain newlines"
fi
if [[ ! "$timeout" =~ ^[0-9]+$ || "$timeout" -le 0 ]]; then
  die 2 "--timeout must be a positive integer number of seconds"
fi
if [[ -n "$version_code" && ! "$version_code" =~ ^[0-9]+$ ]]; then
  die 2 "--version-code must be a non-negative integer"
fi

[[ -f "$file" && -r "$file" ]] || die 2 "file not found or not readable: $file"
[[ -s "$file" ]] || die 2 "file is empty: $file"
filename="$(basename -- "$file")"
if [[ ! "$filename" =~ ^[A-Za-z0-9._-]+$ || "$filename" == .* || "$filename" == *..* ]]; then
  die 2 "invalid filename '$filename': must match ^[A-Za-z0-9._-]+\$ and not start with '.' or contain '..'"
fi

if [[ -n "$notes_file" ]]; then
  [[ -f "$notes_file" && -r "$notes_file" ]] || die 2 "notes file not found or not readable: $notes_file"
fi

base_url="${base_url%/}"
[[ "$base_url" == https://* || "$base_url" == http://* ]] || die 2 "base URL must start with http:// or https://"

command -v curl >/dev/null 2>&1 || die 2 "curl is required"
command -v sha256sum >/dev/null 2>&1 || command -v shasum >/dev/null 2>&1 || command -v openssl >/dev/null 2>&1 \
  || die 2 "one of sha256sum, shasum or openssl is required to compute SHA-256"

sha256_file() {
  local path="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$path" | awk '{print tolower($1)}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$path" | awk '{print tolower($1)}'
  else
    openssl dgst -sha256 "$path" | awk '{print tolower($NF)}'
  fi
}

# json_escape reads stdin and writes a JSON string literal (including quotes).
json_escape() {
  if command -v jq >/dev/null 2>&1; then
    jq -Rs .
  elif command -v python3 >/dev/null 2>&1; then
    python3 -c 'import json,sys; sys.stdout.write(json.dumps(sys.stdin.buffer.read().decode("utf-8", "replace")))'
  else
    local s
    s="$(cat)"
    s="${s//\\/\\\\}"
    s="${s//\"/\\\"}"
    s="${s//$'\n'/\\n}"
    s="${s//$'\r'/\\r}"
    s="${s//$'\t'/\\t}"
    printf '"%s"' "$s"
  fi
}

json_string() {
  printf '%s' "$1" | json_escape
}

json_file() {
  json_escape < "$1"
}

# json_field FILE FIELD — extract a top-level string field from a JSON object.
json_field() {
  local file="$1" field="$2"
  if command -v jq >/dev/null 2>&1; then
    jq -r --arg f "$field" '.[$f] // empty' "$file"
  elif command -v python3 >/dev/null 2>&1; then
    python3 -c 'import json,sys
try:
    data = json.load(open(sys.argv[1], encoding="utf-8"))
except Exception:
    data = {}
v = data.get(sys.argv[2], "")
print(v if isinstance(v, str) else "")' "$file" "$field"
  else
    sed -n 's/.*"'"$field"'"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$file" | head -n 1
  fi
}

tmpdir="$(mktemp -d "${TMPDIR:-/tmp}/publish-dist.XXXXXX")"
cleanup() { rm -rf "$tmpdir"; }
trap cleanup EXIT INT TERM

sha256="$(sha256_file "$file")"
size="$(wc -c < "$file" | tr -d '[:space:]')"
[[ "$sha256" =~ ^[0-9a-f]{64}$ ]] || die 2 "failed to compute SHA-256 for $file"

manifest_file="$tmpdir/manifest.json"

notes_json='""'
if [[ -n "$notes_file" ]]; then
  notes_json="$(json_file "$notes_file")" || die 2 "failed to JSON-encode notes file: $notes_file"
elif [[ -n "$notes_inline" ]]; then
  notes_json="$(json_string "$notes_inline")" || die 2 "failed to JSON-encode notes"
fi

{
  printf '{\n'
  printf '  "product": %s,\n' "$(json_string "$product")"
  printf '  "platform": %s,\n' "$(json_string "$platform")"
  printf '  "channel": %s,\n' "$(json_string "$channel")"
  printf '  "version": %s,\n' "$(json_string "$version")"
  if [[ -n "$version_code" ]]; then
    printf '  "versionCode": %s,\n' "$version_code"
  fi
  printf '  "notes": %s,\n' "$notes_json"
  printf '  "mandatory": %s,\n' "$mandatory"
  if [[ -n "$release_page_url" ]]; then
    printf '  "releasePageURL": %s,\n' "$(json_string "$release_page_url")"
  fi
  printf '  "assets": [\n'
  printf '    {\n'
  printf '      "arch": %s,\n' "$(json_string "$arch")"
  printf '      "filename": %s,\n' "$(json_string "$filename")"
  printf '      "sha256": %s,\n' "$(json_string "$sha256")"
  printf '      "size": %s\n' "$size"
  printf '    }\n'
  printf '  ]\n'
  printf '}\n'
} > "$manifest_file"

# Token goes into a mode-600 curl config file, never on the command line.
curlrc="$tmpdir/curlrc"
escaped_token="${token//\\/\\\\}"
escaped_token="${escaped_token//\"/\\\"}"
printf 'header = "Authorization: Bearer %s"\n' "$escaped_token" > "$curlrc"
chmod 600 "$curlrc"

response_file="$tmpdir/response.json"
endpoint="$base_url/api/v1/publish"

set +e
http_code="$(curl --silent --show-error \
  --config "$curlrc" \
  --connect-timeout 30 \
  --max-time "$timeout" \
  --request POST \
  --form "manifest=<$manifest_file" \
  --form "asset-0=@$file" \
  --form-string "historical=$historical" \
  --form-string "allowReplace=$allow_replace" \
  --output "$response_file" \
  --write-out '%{http_code}' \
  "$endpoint")"
curl_rc=$?
set -e

if [[ "$curl_rc" -ne 0 ]]; then
  printf '%s: error: upload to %s failed (curl exit %s)\n' "$PROG" "$endpoint" "$curl_rc" >&2
  if [[ -s "$response_file" ]]; then
    printf '%s: server response: ' "$PROG" >&2
    cat "$response_file" >&2
    printf '\n' >&2
  fi
  exit 7
fi

case "$http_code" in
  200|201)
    manifest_url="$(json_field "$response_file" manifestURL)"
    landing_url="$(json_field "$response_file" landingURL)"
    [[ -n "$manifest_url" ]] || die 7 "server returned HTTP $http_code but no manifestURL in response"
    if [[ "$http_code" == "200" ]]; then
      printf 'Published %s/%s/%s %s (idempotent, HTTP 200)\n' "$product" "$platform" "$channel" "$version"
    else
      printf 'Published %s/%s/%s %s (HTTP 201)\n' "$product" "$platform" "$channel" "$version"
    fi
    printf 'Manifest URL: %s\n' "$manifest_url"
    if [[ -n "$landing_url" ]]; then
      printf 'Landing URL: %s\n' "$landing_url"
    fi
    if [[ -n "${GITHUB_OUTPUT:-}" ]]; then
      {
        printf 'manifest-url=%s\n' "$manifest_url"
        printf 'landing-url=%s\n' "$landing_url"
        printf 'http-status=%s\n' "$http_code"
      } >> "$GITHUB_OUTPUT"
    fi
    exit 0
    ;;
  401|403)
    code=3
    reason="authentication/authorization failed"
    ;;
  409)
    code=4
    reason="version or file conflict (use allow-replace to replace an existing version)"
    ;;
  400|404|413|415|422)
    code=5
    reason="request rejected"
    ;;
  5??)
    code=6
    reason="server error"
    ;;
  *)
    code=7
    reason="unexpected HTTP status"
    ;;
esac

printf '%s: error: %s (HTTP %s) from %s\n' "$PROG" "$reason" "$http_code" "$endpoint" >&2
if [[ -s "$response_file" ]]; then
  printf '%s: response: ' "$PROG" >&2
  cat "$response_file" >&2
  printf '\n' >&2
fi
exit "$code"
