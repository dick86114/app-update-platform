import type { ProductSource, ProductSummary, Release } from '../api/types';
import { compareSemver } from './validation';

const PLATFORM_ORDER = ['mac', 'android'];
const CHANNEL_ORDER = ['stable', 'beta', 'preview'];

export function platformLabel(platform: string): string {
  if (platform === 'mac') return 'macOS';
  if (platform === 'android') return 'Android';
  return platform;
}

export function archLabel(arch: string): string {
  if (arch === 'arm64') return 'Apple Silicon (arm64)';
  if (arch === 'x86_64') return 'Intel (x86_64)';
  if (arch === 'universal') return '通用 APK（universal）';
  return arch || '—';
}

export function channelBadgeLabel(channel: string): string {
  if (channel === 'stable') return 'stable';
  if (channel === 'beta') return 'beta · 预览版';
  if (channel === 'preview') return 'preview · 预览版';
  return channel;
}

export function versionLabel(version: string): string {
  return version.startsWith('v') ? version : `v${version}`;
}

export function releaseKey(release: Pick<Release, 'platform' | 'channel' | 'version'>): string {
  return `${release.platform}/${release.channel}/${release.version}`;
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '—';
  if (bytes < 1024) return `${Math.round(bytes)} B`;
  if (bytes < 1024 ** 2) return `${(bytes / 1024).toFixed(1)} KB`;
  if (bytes < 1024 ** 3) return `${(bytes / 1024 ** 2).toFixed(1)} MB`;
  return `${(bytes / 1024 ** 3).toFixed(2)} GB`;
}

export function productSourceOf(
  summary: Pick<ProductSummary, 'source'>,
): ProductSource {
  return summary.source ?? 'env';
}

export function productSourceLabel(source: ProductSource): string {
  return source === 'registry' ? 'registry（后台新增）' : 'env（.env 环境变量）';
}

export function canRotateProductToken(
  summary: Pick<ProductSummary, 'source' | 'canRotateToken'>,
): boolean {
  if (typeof summary.canRotateToken === 'boolean') return summary.canRotateToken;
  return productSourceOf(summary) === 'registry';
}

const CLEANUP_REASON_MESSAGES: Record<string, string> = {
  exceeds_keep_versions: '超出保留数量',
  exceeds_keep_versions_and_days: '超出保留数量与天数',
  referenced_by_latest: '仍被 latest 引用',
  missing_published_at: '发布时间缺失，保守保留',
  invalid_published_at: '发布时间缺失，保守保留',
  latest_check_failed: '无法确认 latest 引用，保守保留',
};

/** Turn cleanup/skip reason codes (or backend Chinese text) into a readable label. */
export function cleanupReasonLabel(reason: string | undefined): string {
  const raw = (reason ?? '').trim();
  if (!raw) return '—';
  const lower = raw.toLowerCase();
  const exact = CLEANUP_REASON_MESSAGES[lower];
  if (exact) return exact;
  if (/[\u4e00-\u9fff]/.test(raw)) return raw;
  // Legacy / tolerant fallbacks. Compound and check-failed codes are matched
  // first so they never fall into the single-criterion branches.
  if (lower.includes('latest_check_failed') || lower.includes('check_failed')) {
    return '无法确认 latest 引用，保守保留';
  }
  if (
    (lower.includes('keep_versions') || lower.includes('keepversions')) &&
    (lower.includes('days') || lower.includes('time'))
  ) {
    return '超出保留数量与天数';
  }
  if (lower.includes('referenced_by_latest') || lower.includes('latest')) {
    return '仍被 latest 引用';
  }
  if (
    lower.includes('published_at') ||
    lower.includes('publishedat') ||
    lower.includes('missing') ||
    lower.includes('unknown')
  ) {
    return '发布时间缺失，保守保留';
  }
  if (
    lower.includes('keep_days') ||
    lower.includes('keepdays') ||
    lower.includes('days') ||
    lower.includes('time') ||
    lower.includes('age')
  ) {
    return '超出保留天数';
  }
  if (
    lower.includes('keep_versions') ||
    lower.includes('keepversions') ||
    lower.includes('count') ||
    lower.includes('exceed')
  ) {
    return '超出保留数量';
  }
  return raw;
}

export function formatDate(iso: string): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())} ${pad(
    d.getUTCHours(),
  )}:${pad(d.getUTCMinutes())} UTC`;
}

function platformRank(platform: string): number {
  const idx = PLATFORM_ORDER.indexOf(platform);
  return idx === -1 ? PLATFORM_ORDER.length : idx;
}

function channelRank(channel: string): number {
  const idx = CHANNEL_ORDER.indexOf(channel);
  return idx === -1 ? CHANNEL_ORDER.length : idx;
}

/** Platform (mac, android, others) → channel (stable, beta, preview, others) → version desc. */
export function sortReleases(releases: Release[]): Release[] {
  return [...releases].sort((a, b) => {
    const pa = platformRank(a.platform);
    const pb = platformRank(b.platform);
    if (pa !== pb) return pa - pb;
    if (a.platform !== b.platform) return a.platform < b.platform ? -1 : 1;
    const ca = channelRank(a.channel);
    const cb = channelRank(b.channel);
    if (ca !== cb) return ca - cb;
    if (a.channel !== b.channel) return a.channel < b.channel ? -1 : 1;
    const v = compareSemver(b.version, a.version);
    if (v !== 0) return v;
    if (a.version === b.version) return 0;
    return a.version < b.version ? -1 : 1;
  });
}

export interface ReleaseGroup {
  platform: string;
  label: string;
  releases: Release[];
}

export function groupReleases(releases: Release[]): ReleaseGroup[] {
  const sorted = sortReleases(releases);
  const groups: ReleaseGroup[] = [];
  for (const release of sorted) {
    let group = groups[groups.length - 1];
    if (!group || group.platform !== release.platform) {
      group = { platform: release.platform, label: platformLabel(release.platform), releases: [] };
      groups.push(group);
    }
    group.releases.push(release);
  }
  return groups;
}

export function platformsPresent(releases: Release[]): Array<{ platform: string; label: string; count: number }> {
  const counts = new Map<string, number>();
  for (const r of releases) counts.set(r.platform, (counts.get(r.platform) ?? 0) + 1);
  return [...counts.entries()]
    .sort((a, b) => {
      const pa = platformRank(a[0]);
      const pb = platformRank(b[0]);
      if (pa !== pb) return pa - pb;
      return a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0;
    })
    .map(([platform, count]) => ({ platform, label: platformLabel(platform), count }));
}

export function channelsPresent(releases: Release[]): string[] {
  const set = new Set<string>();
  for (const r of releases) set.add(r.channel);
  return [...set].sort((a, b) => {
    const ca = channelRank(a);
    const cb = channelRank(b);
    if (ca !== cb) return ca - cb;
    return a < b ? -1 : a > b ? 1 : 0;
  });
}

export function assetSummary(release: Release): string {
  const assets = release.assets ?? [];
  if (assets.length === 0) return '无安装包';
  const first = assets[0];
  const shortArch = first.arch === 'universal' ? '通用 APK' : archLabel(first.arch);
  const parts = [first.filename, shortArch];
  if (release.platform === 'android' && release.versionCode > 0) {
    parts.push(`versionCode ${release.versionCode}`);
  }
  parts.push(formatBytes(first.size));
  if (assets.length > 1) parts.push(`共 ${assets.length} 个安装包`);
  return parts.join(' · ');
}

/** Prefer the latest macOS stable release, then any latest, then the first release. */
export function defaultSelectionKey(releases: Release[]): string | null {
  if (releases.length === 0) return null;
  const sorted = sortReleases(releases);
  const preferred =
    sorted.find((r) => r.platform === 'mac' && r.channel === 'stable' && r.isLatest) ??
    sorted.find((r) => r.isLatest) ??
    sorted[0];
  return preferred ? releaseKey(preferred) : null;
}
