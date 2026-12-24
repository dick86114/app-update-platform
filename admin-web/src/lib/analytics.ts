import type {
  AnalyticsAdoption,
  AnalyticsCheckRow,
  AnalyticsCohort,
  AnalyticsDownloadRow,
  AnalyticsPlatformShare,
  AnalyticsResponse,
  AnalyticsRetentionWindow,
  AnalyticsUpdateEvent,
  AnalyticsVersionDistribution,
} from '../api/types';

export const ANALYTICS_RANGES = [7, 30, 90, 180] as const;
export type AnalyticsRange = (typeof ANALYTICS_RANGES)[number];

/** Prominent sample/privacy badge copy (plan §2.2). */
export const ANALYTICS_SAMPLE_BADGE =
  '活跃/版本/留存为已开启匿名统计的样本 · 下载/检查为服务端请求计数';

/** Fallback copy when the server does not send `sampleNote`. */
export const ANALYTICS_SAMPLE_NOTE_FALLBACK =
  '活跃/版本/留存数据仅来自开启匿名使用统计的设备样本；下载与检查为服务端请求计数';

const PLATFORM_ORDER = ['mac', 'android'];

export function platformRank(platform: string): number {
  const idx = PLATFORM_ORDER.indexOf(platform);
  return idx === -1 ? PLATFORM_ORDER.length : idx;
}

export function comparePlatforms(a: string, b: string): number {
  const ra = platformRank(a);
  const rb = platformRank(b);
  if (ra !== rb) return ra - rb;
  return a < b ? -1 : a > b ? 1 : 0;
}

export function clamp01(value: number): number {
  if (!Number.isFinite(value)) return 0;
  return Math.min(1, Math.max(0, value));
}

export function formatCount(value: number): string {
  if (!Number.isFinite(value)) return '—';
  const rounded = Math.round(value);
  const sign = rounded < 0 ? '-' : '';
  const digits = String(Math.abs(rounded)).replace(/\B(?=(\d{3})+(?!\d))/g, ',');
  return `${sign}${digits}`;
}

/** Format a 0–1 ratio (share/rate/stickiness) as an integer-or-1-decimal percentage. */
export function formatPercent(rate: number, maxFractionDigits = 1): string {
  if (!Number.isFinite(rate)) return '—';
  const factor = 10 ** maxFractionDigits;
  const rounded = Math.round(rate * 100 * factor) / factor;
  return `${rounded}%`;
}

/** Format a decimal metric (e.g. updatesPerActive) trimming trailing zeros. */
export function formatDecimal(value: number, digits = 2): string {
  if (!Number.isFinite(value)) return '—';
  const factor = 10 ** digits;
  const rounded = Math.round(value * factor) / factor;
  return String(rounded);
}

/** Format adoption latency hours; null means no matching update events yet. */
export function formatLatency(hours: number | null): string {
  if (hours === null || !Number.isFinite(hours)) return '—';
  return `${formatDecimal(hours, 1)} 小时`;
}

/** CSS width for a bar sized by `value / max` (0–100%). */
export function widthRatio(value: number, max: number): string {
  if (!Number.isFinite(value) || !Number.isFinite(max) || max <= 0 || value <= 0) return '0%';
  const pct = Math.min(100, Math.max(0, (value / max) * 100));
  return `${Math.round(pct * 10) / 10}%`;
}

/** CSS width for a share (0–1). */
export function widthShare(share: number): string {
  return `${Math.round(clamp01(share) * 1000) / 10}%`;
}

/**
 * True when the telemetry sample is empty: no heartbeat has ever been seen
 * (installsKnown == 0) or lastHeartbeatAt is null with all sample metrics 0.
 */
export function isHeartbeatEmpty(data: AnalyticsResponse): boolean {
  const { telemetry, totals } = data;
  if (telemetry.installsKnown === 0) return true;
  if (telemetry.lastHeartbeatAt !== null) return false;
  return (
    totals.activeInstalls['1d'] === 0 &&
    totals.activeInstalls['7d'] === 0 &&
    totals.activeInstalls['30d'] === 0 &&
    totals.knownInstalls === 0 &&
    totals.updates === 0 &&
    data.versionDistribution.length === 0 &&
    data.retention.cohorts.length === 0 &&
    data.stale.length === 0
  );
}

export interface PlatformAdoptionSummary {
  platform: string;
  activeInstalls: number;
  latestInstalls: number;
  outdatedInstalls: number;
  rate: number;
  pendingShare: number;
}

export interface AdoptionSummary {
  latestInstalls: number;
  outdatedInstalls: number;
  totalInstalls: number;
  rate: number;
  pendingShare: number;
  byPlatform: PlatformAdoptionSummary[];
}

/**
 * Derive latest-version adoption rate and outdated-device share from the
 * version distribution (install counts per version/platform).
 */
export function summarizeAdoption(
  distribution: AnalyticsVersionDistribution[],
): AdoptionSummary {
  const map = new Map<
    string,
    { active: number; latest: number; outdated: number }
  >();
  for (const row of distribution) {
    const entry = map.get(row.platform) ?? { active: 0, latest: 0, outdated: 0 };
    entry.active += row.installs;
    if (row.isLatest) entry.latest += row.installs;
    if (row.outdated || !row.isLatest) entry.outdated += row.installs;
    map.set(row.platform, entry);
  }
  const byPlatform: PlatformAdoptionSummary[] = [...map.entries()]
    .sort((a, b) => comparePlatforms(a[0], b[0]))
    .map(([platform, entry]) => ({
      platform,
      activeInstalls: entry.active,
      latestInstalls: entry.latest,
      outdatedInstalls: entry.outdated,
      rate: entry.active > 0 ? entry.latest / entry.active : 0,
      pendingShare: entry.active > 0 ? entry.outdated / entry.active : 0,
    }));
  let latestInstalls = 0;
  let outdatedInstalls = 0;
  let totalInstalls = 0;
  for (const item of byPlatform) {
    latestInstalls += item.latestInstalls;
    outdatedInstalls += item.outdatedInstalls;
    totalInstalls += item.activeInstalls;
  }
  return {
    latestInstalls,
    outdatedInstalls,
    totalInstalls,
    rate: totalInstalls > 0 ? latestInstalls / totalInstalls : 0,
    pendingShare: totalInstalls > 0 ? outdatedInstalls / totalInstalls : 0,
    byPlatform,
  };
}

export function sortVersionDistribution(
  rows: AnalyticsVersionDistribution[],
): AnalyticsVersionDistribution[] {
  return [...rows].sort((a, b) => {
    const pa = comparePlatforms(a.platform, b.platform);
    if (pa !== 0) return pa;
    if (a.installs !== b.installs) return b.installs - a.installs;
    return a.version < b.version ? 1 : a.version > b.version ? -1 : 0;
  });
}

export function sortDownloads(rows: AnalyticsDownloadRow[]): AnalyticsDownloadRow[] {
  return [...rows].sort((a, b) => {
    if (a.count !== b.count) return b.count - a.count;
    const pa = comparePlatforms(a.platform, b.platform);
    if (pa !== 0) return pa;
    return a.filename < b.filename ? -1 : a.filename > b.filename ? 1 : 0;
  });
}

export function sortChecks(rows: AnalyticsCheckRow[]): AnalyticsCheckRow[] {
  return [...rows].sort((a, b) => {
    if (a.count !== b.count) return b.count - a.count;
    const pa = comparePlatforms(a.platform, b.platform);
    if (pa !== 0) return pa;
    return a.version < b.version ? 1 : a.version > b.version ? -1 : 0;
  });
}

export function sortUpdateEvents(rows: AnalyticsUpdateEvent[]): AnalyticsUpdateEvent[] {
  return [...rows].sort((a, b) => {
    if (a.count !== b.count) return b.count - a.count;
    const pa = comparePlatforms(a.platform, b.platform);
    if (pa !== 0) return pa;
    const fromCmp = a.from < b.from ? 1 : a.from > b.from ? -1 : 0;
    if (fromCmp !== 0) return fromCmp;
    return a.to < b.to ? 1 : a.to > b.to ? -1 : 0;
  });
}

export function sortPlatformShares(rows: AnalyticsPlatformShare[]): AnalyticsPlatformShare[] {
  return [...rows].sort((a, b) => {
    const p = comparePlatforms(a.platform, b.platform);
    if (p !== 0) return p;
    return b.activeInstalls - a.activeInstalls;
  });
}

export type RetentionWindowKey = 'd1' | 'd7' | 'd14' | 'd30';

export interface RetentionAggregate extends AnalyticsRetentionWindow {
  rate: number;
}

/** Sum eligible/retained across cohorts for one retention window. */
export function aggregateRetention(
  cohorts: AnalyticsCohort[],
  key: RetentionWindowKey,
): RetentionAggregate {
  let eligible = 0;
  let retained = 0;
  for (const cohort of cohorts) {
    const window = key === 'd14' ? cohort.d14 : cohort[key];
    if (!window) continue;
    eligible += window.eligible;
    retained += window.retained;
  }
  return { eligible, retained, rate: eligible > 0 ? retained / eligible : 0 };
}

export function hasRetentionD14(data: AnalyticsResponse): boolean {
  return (
    typeof data.retention.d14Rate === 'number' ||
    data.retention.cohorts.some((cohort) => cohort.d14 !== undefined)
  );
}

export interface AdoptionCheckpoint {
  label: 'D0' | 'D1' | 'D7';
  index: number;
  point: AnalyticsAdoption['dailyInstalls'][number] | null;
}

/** D0 / D1 / D7 checkpoints relative to the release day (index 0). */
export function adoptionCheckpoints(adoption: AnalyticsAdoption): AdoptionCheckpoint[] {
  const pick = (index: number) => adoption.dailyInstalls[index] ?? null;
  return [
    { label: 'D0', index: 0, point: pick(0) },
    { label: 'D1', index: 1, point: pick(1) },
    { label: 'D7', index: 7, point: pick(7) },
  ];
}

export function dayOffsetLabel(index: number): string | null {
  if (index === 0) return 'D0';
  if (index === 1) return 'D1';
  if (index === 7) return 'D7';
  return null;
}

/** Human label for a check-row version; UA-unparseable rows use "unknown". */
export function checkVersionLabel(version: string): string {
  if (!version || version === 'unknown') return '未知版本';
  return version.startsWith('v') ? version : `v${version}`;
}

/** Local HH:mm:ss timestamp shown alongside generatedAt. */
export function formatLocalClock(date: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}
