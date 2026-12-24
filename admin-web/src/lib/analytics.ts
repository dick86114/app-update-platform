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
  /** True when `latestVersions` has a non-empty latest version for this platform. */
  hasLatest: boolean;
  activeInstalls: number;
  latestInstalls: number;
  outdatedInstalls: number;
  rate: number;
  pendingShare: number;
}

export interface AdoptionSummary {
  /** True when at least one platform present in the distribution has a known latest version. */
  hasLatest: boolean;
  /** Active installs on platforms that have a known latest version (pending-share denominator). */
  knownActiveInstalls: number;
  latestInstalls: number;
  outdatedInstalls: number;
  totalInstalls: number;
  rate: number;
  pendingShare: number;
  byPlatform: PlatformAdoptionSummary[];
}

function hasPlatformLatest(
  latestVersions: Record<string, string>,
  platform: string,
): boolean {
  const latest = latestVersions[platform];
  return typeof latest === 'string' && latest.trim() !== '';
}

/**
 * Derive latest-version adoption rate and outdated-device share from the
 * version distribution (install counts per version/platform).
 *
 * Only the backend's `outdated` flag is trusted for pending updates (preview /
 * ahead-of-latest versions and platforms without a stable latest are not
 * outdated). Platforms missing from `latestVersions` are excluded from the
 * pending-share denominator; their per-platform adoption is shown as "—".
 */
export function summarizeAdoption(
  distribution: AnalyticsVersionDistribution[],
  latestVersions: Record<string, string> = {},
): AdoptionSummary {
  const map = new Map<
    string,
    { hasLatest: boolean; active: number; latest: number; outdated: number }
  >();
  for (const row of distribution) {
    const hasLatest = hasPlatformLatest(latestVersions, row.platform);
    const entry = map.get(row.platform) ?? { hasLatest, active: 0, latest: 0, outdated: 0 };
    entry.hasLatest = entry.hasLatest || hasLatest;
    entry.active += row.installs;
    if (hasLatest && row.isLatest) entry.latest += row.installs;
    if (hasLatest && row.outdated) entry.outdated += row.installs;
    map.set(row.platform, entry);
  }
  const byPlatform: PlatformAdoptionSummary[] = [...map.entries()]
    .sort((a, b) => comparePlatforms(a[0], b[0]))
    .map(([platform, entry]) => ({
      platform,
      hasLatest: entry.hasLatest,
      activeInstalls: entry.active,
      latestInstalls: entry.latest,
      outdatedInstalls: entry.outdated,
      rate: entry.active > 0 ? entry.latest / entry.active : 0,
      pendingShare: entry.active > 0 ? entry.outdated / entry.active : 0,
    }));
  let latestInstalls = 0;
  let outdatedInstalls = 0;
  let totalInstalls = 0;
  let knownActiveInstalls = 0;
  let anyLatest = false;
  for (const item of byPlatform) {
    latestInstalls += item.latestInstalls;
    outdatedInstalls += item.outdatedInstalls;
    totalInstalls += item.activeInstalls;
    if (item.hasLatest) {
      anyLatest = true;
      knownActiveInstalls += item.activeInstalls;
    }
  }
  return {
    hasLatest: anyLatest,
    knownActiveInstalls,
    latestInstalls,
    outdatedInstalls,
    totalInstalls,
    rate: totalInstalls > 0 ? latestInstalls / totalInstalls : 0,
    pendingShare: knownActiveInstalls > 0 ? outdatedInstalls / knownActiveInstalls : 0,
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
  offset: 0 | 1 | 7;
  /** Index inside `dailyInstalls`, or null when that release-relative day is not in the window. */
  index: number | null;
  point: AnalyticsAdoption['dailyInstalls'][number] | null;
}

const DAY_MS = 86_400_000;
const UTC8_OFFSET_MS = 8 * 3_600_000;

/** Parse a YYYY-MM-DD (UTC+8) date string into a UTC day number. */
export function dateStringToDay(date: string): number | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})/.exec(date.trim());
  if (!match) return null;
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  if (!Number.isInteger(year) || month < 1 || month > 12 || day < 1 || day > 31) return null;
  const ms = Date.UTC(year, month - 1, day);
  if (!Number.isFinite(ms)) return null;
  // Reject rolled-over dates such as 2026-02-31.
  const check = new Date(ms);
  if (
    check.getUTCFullYear() !== year ||
    check.getUTCMonth() !== month - 1 ||
    check.getUTCDate() !== day
  ) {
    return null;
  }
  return Math.round(ms / DAY_MS);
}

/** Release day number from an RFC3339 timestamp, using the UTC+8 day boundary. */
export function releaseDayNumber(publishedAt: string): number | null {
  const ms = Date.parse(publishedAt);
  if (!Number.isFinite(ms)) return null;
  return Math.floor((ms + UTC8_OFFSET_MS) / DAY_MS);
}

/**
 * Day offset of `dailyInstalls[index]` relative to the release day (D0), computed
 * from `publishedAt` and the point's date. This stays correct when the backend
 * clamps old releases to the 400-day retention window and the series starts
 * after the release day (e.g. first point is D50 rather than D0).
 */
export function adoptionDayOffset(adoption: AnalyticsAdoption, index: number): number | null {
  const point = adoption.dailyInstalls[index];
  if (!point) return null;
  const day = dateStringToDay(point.date);
  const releaseDay = releaseDayNumber(adoption.publishedAt);
  if (day !== null && releaseDay !== null) return day - releaseDay;
  // Conservative fallback for malformed dates: assume consecutive days from D0.
  return index;
}

/** D0 / D1 / D7 checkpoints resolved by date offset (null when outside the window). */
export function adoptionCheckpoints(adoption: AnalyticsAdoption): AdoptionCheckpoint[] {
  const targets: Array<{ label: 'D0' | 'D1' | 'D7'; offset: 0 | 1 | 7 }> = [
    { label: 'D0', offset: 0 },
    { label: 'D1', offset: 1 },
    { label: 'D7', offset: 7 },
  ];
  return targets.map(({ label, offset }) => {
    const index = adoption.dailyInstalls.findIndex(
      (_, idx) => adoptionDayOffset(adoption, idx) === offset,
    );
    const resolved = index === -1 ? null : index;
    return {
      label,
      offset,
      index: resolved,
      point: resolved === null ? null : (adoption.dailyInstalls[resolved] ?? null),
    };
  });
}

/** Marker label for a release-relative day offset (only D0 / D1 / D7 get markers). */
export function offsetMarkerLabel(offset: number | null): string | null {
  if (offset === 0) return 'D0';
  if (offset === 1) return 'D1';
  if (offset === 7) return 'D7';
  return null;
}

/** Table cell label for a release-relative day offset. */
export function adoptionRelativeDayLabel(offset: number): string {
  return offset >= 0 ? `D${offset}` : `发布前 ${Math.abs(offset)} 天`;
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
