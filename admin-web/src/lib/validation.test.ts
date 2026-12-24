import { describe, expect, it } from 'vitest';
import {
  compareSemver,
  isValidHttpURL,
  MAX_FILE_BYTES,
  MAX_ICON_BYTES,
  utf8Bytes,
  validateDisplayName,
  validateFilename,
  validateHttpURL,
  validateIconFile,
  validateInstallFile,
  validateKeepDays,
  validateKeepVersions,
  validateMinSupportedVersion,
  validateNotes,
  validateProductId,
  validateProfileName,
  validateTagline,
  validateVersion,
  validateVersionCode,
} from './validation';

function makeFile(name: string, size: number, type = ''): File {
  const file = new File([new Uint8Array(Math.min(size, 8))], name, { type });
  Object.defineProperty(file, 'size', { value: size });
  return file;
}

describe('version and versionCode', () => {
  it('accepts semantic versions and rejects malformed values', () => {
    expect(validateVersion('6.5.8')).toBeNull();
    expect(validateVersion(' 6.5.9-beta.1 ')).toBeNull();
    expect(validateVersion('1.0.0-preview.1')).toBeNull();
    expect(validateVersion('')).toBe('请输入版本号。');
    expect(validateVersion('6.5')).not.toBeNull();
    expect(validateVersion('v6.5.8')).not.toBeNull();
    expect(validateVersion('6.5.8+build')).not.toBeNull();
    expect(validateVersion(`${'1'.repeat(61)}.0.0`)).not.toBeNull();
  });

  it('requires a positive integer versionCode only on Android', () => {
    expect(validateVersionCode('', 'mac')).toBeNull();
    expect(validateVersionCode('abc', 'mac')).toBeNull();
    expect(validateVersionCode('', 'android')).toBe('Android 版本必须填写 versionCode。');
    expect(validateVersionCode('0', 'android')).toContain('1–2147483647');
    expect(validateVersionCode('12.5', 'android')).toBe('versionCode 需为正整数。');
    expect(validateVersionCode('-1', 'android')).toBe('versionCode 需为正整数。');
    expect(validateVersionCode('2147483648', 'android')).toContain('1–2147483647');
    expect(validateVersionCode('2147483647', 'android')).toBeNull();
    expect(validateVersionCode('6508', 'android')).toBeNull();
  });
});

describe('filename and upload files', () => {
  it('validates platform-specific filenames', () => {
    expect(validateFilename('mac', 'MyToken-6.5.8-arm64.dmg')).toBeNull();
    expect(validateFilename('mac', 'MyToken-6.5.8.zip')).toBeNull();
    expect(validateFilename('mac', 'MyToken-6.5.8.apk')).toContain('.dmg 或 .zip');
    expect(validateFilename('android', 'MyToken-6.5.8-android.apk')).toBeNull();
    expect(validateFilename('android', 'MyToken-6.5.8.dmg')).toContain('.apk');
    expect(validateFilename('mac', '')).toBe('请输入文件名。');
    expect(validateFilename('mac', '.hidden.dmg')).toContain('不能以点开头');
    expect(validateFilename('mac', 'bad..name.dmg')).toContain('..');
    expect(validateFilename('mac', 'has space.dmg')).toContain('只能包含');
    expect(validateFilename('mac', '中文.dmg')).toContain('只能包含');
    expect(validateFilename('mac', `${'a'.repeat(199)}.dmg`)).toContain('200');
  });

  it('rejects empty, oversized and mismatched installer files', () => {
    expect(validateInstallFile('mac', makeFile('a.dmg', 100, 'application/octet-stream'))).toBeNull();
    expect(validateInstallFile('mac', makeFile('a.dmg', 0))).toBe('安装包文件为空。');
    expect(validateInstallFile('mac', makeFile('a.dmg', MAX_FILE_BYTES + 1))).toContain('512 MiB');
    expect(validateInstallFile('mac', makeFile('a.apk', 100))).toContain('.dmg 或 .zip');
  });

  it('validates product icon files', () => {
    expect(validateIconFile(makeFile('icon.png', 1024, 'image/png'))).toBeNull();
    expect(validateIconFile(makeFile('icon.jpeg', 1024, 'image/jpeg'))).toBeNull();
    expect(validateIconFile(makeFile('icon.png', 1024, ''))).toBeNull();
    expect(validateIconFile(makeFile('icon.gif', 1024, 'image/gif'))).toBe('图标仅支持 PNG 或 JPEG 图片。');
    expect(validateIconFile(makeFile('icon.svg', 1024, 'image/svg+xml'))).toBe(
      '图标仅支持 PNG 或 JPEG 图片。',
    );
    expect(validateIconFile(makeFile('icon.png', MAX_ICON_BYTES + 1, 'image/png'))).toContain(
      '512 KiB',
    );
    expect(validateIconFile(makeFile('icon.png', 0, 'image/png'))).toBe('图标文件为空。');
    expect(validateIconFile(makeFile('icon.png', MAX_ICON_BYTES, 'image/png'))).toBeNull();
  });
});

describe('text field rules', () => {
  it('counts UTF-8 bytes for profile fields, display names and notes', () => {
    expect(utf8Bytes('中文')).toBe(6);
    expect(validateProfileName('MyToken')).toBeNull();
    expect(validateProfileName('   ')).toBe('请输入产品名称。');
    expect(validateProfileName('a'.repeat(64))).toBeNull();
    expect(validateProfileName('a'.repeat(65))).toContain('64 字节');
    expect(validateProfileName('第一行\n第二行')).toContain('单行');
    expect(validateTagline('')).toBeNull();
    expect(validateTagline('副'.repeat(53))).toBeNull(); // 159 bytes
    expect(validateTagline('副'.repeat(54))).toContain('160 字节'); // 162 bytes
    expect(validateTagline('a\nb')).toContain('单行');
    expect(validateDisplayName('macOS · Apple Silicon (arm64)')).toBeNull();
    expect(validateDisplayName('a'.repeat(80))).toBeNull();
    expect(validateDisplayName('a'.repeat(81))).toContain('80 字节');
    expect(validateDisplayName('a\nb')).toContain('单行');
    expect(validateNotes('x'.repeat(100_000))).toBeNull();
    expect(validateNotes('x'.repeat(100_001))).toContain('100,000 字节');
  });

  it('validates http/https URLs without userinfo or whitespace', () => {
    expect(validateHttpURL('', '官网地址')).toBeNull();
    expect(validateHttpURL('', '官网地址', { required: true })).toBe('请输入官网地址。');
    expect(validateHttpURL('https://github.com/dick86114/MyToken', '官网地址')).toBeNull();
    expect(validateHttpURL('http://example.com/path?x=1#y', '官网地址')).toBeNull();
    expect(validateHttpURL('ftp://example.com', '官网地址')).toContain('http/https');
    expect(validateHttpURL('example.com', '官网地址')).toContain('http/https');
    expect(validateHttpURL('not a url', '官网地址')).toContain('空白或控制字符');
    expect(validateHttpURL('https://user:pass@example.com', '官网地址')).toContain('用户名或密码');
    expect(validateHttpURL('https://example.com/a b', '官网地址')).toContain('空白或控制字符');
    expect(validateHttpURL(`https://example.com/${'a'.repeat(2040)}`, '官网地址')).toContain('2048');
    expect(isValidHttpURL('https://example.com')).toBe(true);
    expect(isValidHttpURL('')).toBe(false);
    expect(isValidHttpURL('javascript:alert(1)')).toBe(false);
  });
});

describe('semver comparison and minSupportedVersion', () => {
  it('compares semantic versions including prereleases', () => {
    expect(compareSemver('6.5.10', '6.5.9')).toBe(1);
    expect(compareSemver('6.5.9', '6.5.10')).toBe(-1);
    expect(compareSemver('6.5.9', '6.5.9')).toBe(0);
    expect(compareSemver('6.5.9', '6.5.9-beta.1')).toBe(1);
    expect(compareSemver('6.5.9-beta.1', '6.5.9-beta.2')).toBe(-1);
    expect(compareSemver('6.5.9-beta.2', '6.5.9-beta.10')).toBe(-1);
    expect(compareSemver('6.5.9-alpha', '6.5.9-beta')).toBe(-1);
    expect(compareSemver('6.5.9-beta', '6.5.9-beta.1')).toBe(-1);
    expect(compareSemver('2.0.0', '10.0.0')).toBe(-1);
  });

  it('validates minSupportedVersion against the release version', () => {
    expect(validateMinSupportedVersion('', '6.5.8')).toBeNull();
    expect(validateMinSupportedVersion('6.4.0', '6.5.8')).toBeNull();
    expect(validateMinSupportedVersion('6.5.8', '6.5.8')).toBeNull();
    expect(validateMinSupportedVersion('6.5.9', '6.5.8')).toBe('最低支持版本不能高于当前版本。');
    expect(validateMinSupportedVersion('6.5.10', '6.5.9')).toBe('最低支持版本不能高于当前版本。');
    expect(validateMinSupportedVersion('6.5', '6.5.8')).toContain('语义化版本');
  });
});

describe('product ID and retention rules', () => {
  it('validates product IDs with the backend pattern', () => {
    expect(validateProductId('mytoken')).toBeNull();
    expect(validateProductId('  demo-app_2 ')).toBeNull();
    expect(validateProductId('a'.repeat(32))).toBeNull();
    expect(validateProductId('')).toBe('请输入产品 ID。');
    expect(validateProductId('   ')).toBe('请输入产品 ID。');
    expect(validateProductId('-demo')).toContain('小写字母');
    expect(validateProductId('Demo')).toContain('小写字母');
    expect(validateProductId('demo app')).toContain('小写字母');
    expect(validateProductId('demo/app')).toContain('小写字母');
    expect(validateProductId('a'.repeat(33))).toContain('32');
  });

  it('validates keepVersions 1–100 and keepDays 0–3650 integers', () => {
    expect(validateKeepVersions('1')).toBeNull();
    expect(validateKeepVersions('100')).toBeNull();
    expect(validateKeepVersions('5')).toBeNull();
    expect(validateKeepVersions('0')).toContain('1–100');
    expect(validateKeepVersions('101')).toContain('1–100');
    expect(validateKeepVersions('-1')).toContain('1–100');
    expect(validateKeepVersions('2.5')).toContain('1–100');
    expect(validateKeepVersions('abc')).toContain('1–100');
    expect(validateKeepVersions('')).toBe('请输入保留版本数。');

    expect(validateKeepDays('0')).toBeNull();
    expect(validateKeepDays('3650')).toBeNull();
    expect(validateKeepDays('30')).toBeNull();
    expect(validateKeepDays('3651')).toContain('0–3650');
    expect(validateKeepDays('-1')).toContain('0–3650');
    expect(validateKeepDays('1.5')).toContain('0–3650');
    expect(validateKeepDays('x')).toContain('0–3650');
    expect(validateKeepDays('')).toContain('0 表示不启用');
  });
});
