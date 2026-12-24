export const MAX_FILE_BYTES = 512 * 1024 * 1024; // 512 MiB
export const MAX_ICON_BYTES = 512 * 1024; // 512 KiB
export const MAX_NOTES_BYTES = 100_000;
export const MAX_DISPLAY_NAME_BYTES = 80;
export const MAX_NAME_BYTES = 64;
export const MAX_TAGLINE_BYTES = 160;
export const MAX_URL_LENGTH = 2048;
export const MAX_VERSION_CODE = 2147483647;
export const MAX_PRODUCT_ID_LENGTH = 32;
export const MIN_KEEP_VERSIONS = 1;
export const MAX_KEEP_VERSIONS = 100;
export const MIN_KEEP_DAYS = 0;
export const MAX_KEEP_DAYS = 3650;

export const VERSION_RE = /^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z][0-9A-Za-z.-]{0,31})?$/;
export const FILENAME_RE = /^[A-Za-z0-9._-]+$/;
export const CHANNEL_RE = /^[a-z0-9][a-z0-9_-]{0,31}$/;
export const PRODUCT_ID_RE = /^[a-z0-9][a-z0-9_-]{0,31}$/;
const CONTROL_RE = /[\u0000-\u001f\u007f]/;

export function utf8Bytes(value: string): number {
  return new TextEncoder().encode(value).length;
}

export function hasControlChars(value: string): boolean {
  return CONTROL_RE.test(value);
}

export function validateVersion(value: string): string | null {
  const v = value.trim();
  if (!v) return '请输入版本号。';
  if (v.length > 64 || !VERSION_RE.test(v)) {
    return '版本号需为语义化版本，例如 6.5.8 或 6.5.9-beta.1。';
  }
  return null;
}

export function validateChannel(value: string): string | null {
  const v = value.trim();
  if (!v || !CHANNEL_RE.test(v)) {
    return '通道名称只能包含小写字母、数字、下划线和连字符。';
  }
  return null;
}

export function validateProductId(value: string): string | null {
  const v = value.trim();
  if (!v) return '请输入产品 ID。';
  if (!PRODUCT_ID_RE.test(v)) {
    return '产品 ID 仅允许小写字母、数字、下划线和连字符，需以字母或数字开头，长度 1–32 位。';
  }
  return null;
}

export function validateKeepVersions(value: string): string | null {
  const v = value.trim();
  if (!v) return '请输入保留版本数。';
  if (!/^\d+$/.test(v)) return '保留版本数需为 1–100 的整数。';
  const n = Number(v);
  if (!Number.isSafeInteger(n) || n < MIN_KEEP_VERSIONS || n > MAX_KEEP_VERSIONS) {
    return '保留版本数需为 1–100 的整数。';
  }
  return null;
}

export function validateKeepDays(value: string): string | null {
  const v = value.trim();
  if (!v) return '请输入保留天数（0 表示不启用按时间保留）。';
  if (!/^\d+$/.test(v)) return '保留天数需为 0–3650 的整数。';
  const n = Number(v);
  if (!Number.isSafeInteger(n) || n < MIN_KEEP_DAYS || n > MAX_KEEP_DAYS) {
    return '保留天数需为 0–3650 的整数。';
  }
  return null;
}

export function validateVersionCode(value: string, platform: string): string | null {
  if (platform !== 'android') return null;
  const v = value.trim();
  if (!v) return 'Android 版本必须填写 versionCode。';
  if (!/^\d+$/.test(v)) return 'versionCode 需为正整数。';
  const n = Number(v);
  if (!Number.isSafeInteger(n) || n <= 0 || n > MAX_VERSION_CODE) {
    return 'versionCode 需为 1–2147483647 的整数。';
  }
  return null;
}

export function allowedExtensions(platform: string): string[] | null {
  if (platform === 'mac') return ['.dmg', '.zip'];
  if (platform === 'android') return ['.apk'];
  return null;
}

function extensionOf(name: string): string {
  const idx = name.lastIndexOf('.');
  return idx >= 0 ? name.slice(idx).toLowerCase() : '';
}

export function validateFilename(platform: string, value: string): string | null {
  const name = value.trim();
  if (!name) return '请输入文件名。';
  if (name.length > 200) return '文件名不能超过 200 个字符。';
  if (!FILENAME_RE.test(name)) return '文件名只能包含字母、数字、点、下划线和连字符。';
  if (name.startsWith('.') || name.includes('..')) {
    return '文件名不能以点开头，也不能包含连续的 ..。';
  }
  const exts = allowedExtensions(platform);
  if (!exts) return null;
  const ext = extensionOf(name);
  if (!exts.includes(ext)) {
    return platform === 'android'
      ? 'Android 安装包扩展名需为 .apk。'
      : 'macOS 安装包扩展名需为 .dmg 或 .zip。';
  }
  return null;
}

export function validateInstallFile(platform: string, file: File): string | null {
  if (file.size <= 0) return '安装包文件为空。';
  if (file.size > MAX_FILE_BYTES) return '安装包文件不能超过 512 MiB。';
  return validateFilename(platform, file.name);
}

export function validateIconFile(file: File): string | null {
  if (file.size <= 0) return '图标文件为空。';
  if (file.size > MAX_ICON_BYTES) return '图标文件不能超过 512 KiB。';
  const type = (file.type || '').toLowerCase();
  const ext = extensionOf(file.name);
  const typeOk =
    type === 'image/png' ||
    type === 'image/jpeg' ||
    (type === '' && (ext === '.png' || ext === '.jpg' || ext === '.jpeg'));
  if (!typeOk) return '图标仅支持 PNG 或 JPEG 图片。';
  return null;
}

export function validateDisplayName(value: string): string | null {
  if (/[\r\n]/.test(value) || hasControlChars(value)) return '安装包显示名需为单行文本。';
  if (utf8Bytes(value.trim()) > MAX_DISPLAY_NAME_BYTES) {
    return '安装包显示名不能超过 80 字节（约 26 个中文字符）。';
  }
  return null;
}

export function validateNotes(value: string): string | null {
  if (utf8Bytes(value) > MAX_NOTES_BYTES) return '更新说明超过 100,000 字节上限。';
  return null;
}

export function validateProfileName(value: string): string | null {
  if (/[\r\n]/.test(value) || hasControlChars(value)) return '产品名称需为单行文本。';
  const v = value.trim();
  if (!v) return '请输入产品名称。';
  if (utf8Bytes(v) > MAX_NAME_BYTES) return '产品名称不能超过 64 字节（约 21 个中文字符）。';
  return null;
}

export function validateTagline(value: string): string | null {
  if (/[\r\n]/.test(value) || hasControlChars(value)) return '副标题需为单行文本。';
  if (utf8Bytes(value.trim()) > MAX_TAGLINE_BYTES) return '副标题不能超过 160 字节。';
  return null;
}

export function validateHttpURL(
  value: string,
  label = '地址',
  options: { required?: boolean } = {},
): string | null {
  const v = value.trim();
  if (!v) return options.required ? `请输入${label}。` : null;
  if (v.length > MAX_URL_LENGTH) return `${label}不能超过 2048 个字符。`;
  if (hasControlChars(v) || /\s/.test(v)) return `${label}不能包含空白或控制字符。`;
  let url: URL;
  try {
    url = new URL(v);
  } catch {
    return `${label}需为 http/https 绝对地址。`;
  }
  if (url.protocol !== 'http:' && url.protocol !== 'https:') {
    return `${label}需为 http/https 绝对地址。`;
  }
  if (!url.host) return `${label}需包含主机名。`;
  if (url.username || url.password) return `${label}不能包含用户名或密码。`;
  return null;
}

export function validateReleasePageURL(value: string): string | null {
  return validateHttpURL(value, '发布页地址');
}

export function isValidHttpURL(value: string): boolean {
  return value.trim() !== '' && validateHttpURL(value, '地址') === null;
}

interface ParsedSemver {
  major: number;
  minor: number;
  patch: number;
  pre: string[];
}

function parseSemver(value: string): ParsedSemver | null {
  const m = /^(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?$/.exec(value.trim());
  if (!m) return null;
  return {
    major: Number(m[1]),
    minor: Number(m[2]),
    patch: Number(m[3]),
    pre: m[4] ? m[4].split('.') : [],
  };
}

/** Compare two semantic versions (semver 2.0 precedence; invalid input falls back to locale order). */
export function compareSemver(a: string, b: string): number {
  const pa = parseSemver(a);
  const pb = parseSemver(b);
  if (!pa || !pb) return a.localeCompare(b);
  if (pa.major !== pb.major) return pa.major < pb.major ? -1 : 1;
  if (pa.minor !== pb.minor) return pa.minor < pb.minor ? -1 : 1;
  if (pa.patch !== pb.patch) return pa.patch < pb.patch ? -1 : 1;
  if (pa.pre.length === 0 && pb.pre.length === 0) return 0;
  if (pa.pre.length === 0) return 1;
  if (pb.pre.length === 0) return -1;
  const len = Math.max(pa.pre.length, pb.pre.length);
  for (let i = 0; i < len; i += 1) {
    const x = pa.pre[i];
    const y = pb.pre[i];
    if (x === undefined) return -1;
    if (y === undefined) return 1;
    if (x === y) continue;
    const xn = /^\d+$/.test(x);
    const yn = /^\d+$/.test(y);
    if (xn && yn) return Number(x) < Number(y) ? -1 : 1;
    if (xn) return -1;
    if (yn) return 1;
    return x < y ? -1 : 1;
  }
  return 0;
}

export function validateMinSupportedVersion(value: string, releaseVersion: string): string | null {
  const v = value.trim();
  if (!v) return null;
  if (v.length > 64 || !VERSION_RE.test(v)) {
    return '最低支持版本需为语义化版本，例如 6.4.0。';
  }
  if (compareSemver(v, releaseVersion) > 0) return '最低支持版本不能高于当前版本。';
  return null;
}
