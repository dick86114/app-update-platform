import type {
  AnalyticsResponse,
  CleanupCandidate,
  CleanupSkipped,
  ProductProfile,
  ProductSource,
  Release,
  ReleaseAsset,
  RetentionSettings,
  StorageChannel,
  StorageFile,
  StoragePlatform,
  StorageResponse,
  StorageVersion,
  SweepCandidate,
} from '../api/types';
import { compareSemver } from '../lib/validation';

export interface FakeCleanupOverride {
  candidates: CleanupCandidate[];
  skipped?: CleanupSkipped[];
}

export interface FakeProduct {
  product: string;
  profile: ProductProfile;
  releases: Release[];
  source?: ProductSource;
  createdAt?: string;
  updatedAt?: string;
  /** Plaintext publish token kept by the fake server only (for assertions). */
  token?: string;
  retention?: RetentionSettings;
  /** Explicit storage payload override for UI tests. */
  storage?: StorageResponse;
  /** Explicit cleanup preview override for UI tests. */
  cleanup?: FakeCleanupOverride;
  /** Orphan candidates reported by sweep. */
  sweepCandidates?: SweepCandidate[];
  /** Explicit analytics payload override (fixed payload or per-days builder). */
  analytics?: AnalyticsResponse | ((days: number) => AnalyticsResponse);
}

export interface FakeCall {
  method: string;
  path: string;
  body: unknown;
}

interface FakeFailure {
  method?: string;
  pathIncludes?: string;
  status: number;
  code: string;
  message: string;
}

interface HandleResult {
  status: number;
  body?: unknown;
}

function makeResponse(result: HandleResult): Response {
  const text =
    result.body === undefined || result.body === null ? '' : JSON.stringify(result.body);
  return {
    ok: result.status >= 200 && result.status < 300,
    status: result.status,
    statusText: String(result.status),
    json: async () => (text ? JSON.parse(text) : undefined),
    text: async () => text,
  } as unknown as Response;
}

function readJson(body: unknown): Record<string, unknown> {
  if (typeof body === 'string') {
    try {
      const parsed = JSON.parse(body);
      return parsed && typeof parsed === 'object' ? (parsed as Record<string, unknown>) : {};
    } catch {
      return {};
    }
  }
  if (
    body &&
    typeof body === 'object' &&
    !(typeof FormData !== 'undefined' && body instanceof FormData)
  ) {
    return body as Record<string, unknown>;
  }
  return {};
}

function readForm(body: unknown): FormData | null {
  return typeof FormData !== 'undefined' && body instanceof FormData ? body : null;
}

export function fakeSha(char: string): string {
  return char.repeat(64).slice(0, 64);
}

export function sampleProfile(product = 'mytoken', name = 'MyToken'): ProductProfile {
  return {
    schemaVersion: 1,
    product,
    name,
    tagline: '把多个大模型服务的用量、余额和重置时间，收进 macOS 菜单栏。',
    websiteURL: 'https://github.com/dick86114/MyToken',
    releasesURL: 'https://github.com/dick86114/MyToken/releases',
    updatedAt: '2026-12-24T08:00:00Z',
  };
}

function buildAsset(
  product: string,
  platform: string,
  version: string,
  overrides: Partial<ReleaseAsset> = {},
): ReleaseAsset {
  const isAndroid = platform === 'android';
  const filename = isAndroid
    ? `${product}-${version}-android.apk`
    : `${product}-${version}-arm64.dmg`;
  return {
    arch: isAndroid ? 'universal' : 'arm64',
    filename,
    url: `/files/${product}/${platform}/${version}/${filename}`,
    sha256: fakeSha(isAndroid ? 'd' : '5'),
    size: isAndroid ? 12_900_000 : 8_600_000,
    displayName: isAndroid ? 'Android · 通用 APK' : 'macOS · Apple Silicon (arm64)',
    ...overrides,
  };
}

export function makeRelease(
  overrides: Partial<Release> & Pick<Release, 'platform' | 'channel' | 'version'>,
): Release {
  const product = overrides.product ?? 'mytoken';
  const isAndroid = overrides.platform === 'android';
  const version = overrides.version;
  const defaultNotes = `v${version} 更新说明：\n\n- 修复已知问题\n- 优化性能`;
  return {
    schemaVersion: 1,
    product,
    platform: overrides.platform,
    channel: overrides.channel,
    version,
    versionCode: overrides.versionCode ?? (isAndroid ? 6508 : 0),
    publishedAt: overrides.publishedAt ?? '2026-12-23T10:15:00Z',
    notes: overrides.notes ?? defaultNotes,
    mandatory: overrides.mandatory ?? false,
    minSupportedVersion: overrides.minSupportedVersion ?? null,
    releasePageURL: overrides.releasePageURL ?? '',
    assets: overrides.assets ?? [buildAsset(product, overrides.platform, version)],
    isLatest: overrides.isLatest ?? false,
  };
}

export function sampleProduct(): FakeProduct {
  return {
    product: 'mytoken',
    profile: sampleProfile(),
    releases: [
      makeRelease({
        platform: 'mac',
        channel: 'stable',
        version: '6.5.8',
        isLatest: true,
        publishedAt: '2026-12-23T10:15:00Z',
        notes: '正式版：P2/P3 整改完成，新增国内分发源优先更新。\n\n修复若干稳定性问题。',
        releasePageURL: 'https://github.com/dick86114/MyToken/releases/tag/v6.5.8',
      }),
      makeRelease({
        platform: 'mac',
        channel: 'stable',
        version: '6.5.6',
        publishedAt: '2026-12-22T04:39:00Z',
        assets: [
          buildAsset('mytoken', 'mac', '6.5.6', {
            size: 8_500_000,
            sha256: fakeSha('6'),
          }),
        ],
      }),
      makeRelease({
        platform: 'mac',
        channel: 'stable',
        version: '6.5.5',
        publishedAt: '2026-12-21T16:28:00Z',
        assets: [
          buildAsset('mytoken', 'mac', '6.5.5', {
            size: 8_400_000,
            sha256: fakeSha('7'),
          }),
        ],
      }),
      makeRelease({
        platform: 'android',
        channel: 'stable',
        version: '6.5.8',
        versionCode: 6508,
        isLatest: true,
        publishedAt: '2026-12-23T10:15:00Z',
      }),
      makeRelease({
        platform: 'android',
        channel: 'stable',
        version: '6.5.7',
        versionCode: 6507,
        publishedAt: '2026-12-22T10:56:00Z',
        assets: [
          buildAsset('mytoken', 'android', '6.5.7', {
            size: 12_200_000,
            sha256: fakeSha('8'),
          }),
        ],
      }),
      makeRelease({
        platform: 'android',
        channel: 'beta',
        version: '6.4.7-preview.1',
        versionCode: 6407,
        publishedAt: '2026-12-19T17:05:00Z',
        notes: '预览版仅供维护者安装测试。',
        assets: [
          buildAsset('mytoken', 'android', '6.4.7-preview.1', {
            filename: 'mytoken-6.4.7-android-preview.1.apk',
            size: 12_000_000,
            sha256: fakeSha('9'),
            displayName: 'Android · 预览版 APK',
          }),
        ],
      }),
    ],
  };
}

function dateOffset(endDate: string, offsetDays: number): string {
  const [year, month, day] = endDate.split('-').map(Number);
  const base = Date.UTC(year, month - 1, day);
  const d = new Date(base + offsetDays * 86_400_000);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`;
}

/**
 * Deterministic sample analytics payload matching the plan §2.1 JSON contract.
 * Values follow simple formulas so range switches (7/30/90/180) produce
 * predictable, verifiable data.
 */
export function sampleAnalytics(
  product = 'mytoken',
  days = 30,
  generatedAt = '2026-12-24T12:00:00Z',
): AnalyticsResponse {
  const endDate = '2026-12-24';
  const daily: AnalyticsResponse['daily'] = [];
  const updateFrequency: AnalyticsResponse['updateFrequency'] = [];
  for (let i = 0; i < days; i += 1) {
    const d = days - 1 - i; // 0 = today (2026-12-24)
    const date = dateOffset(endDate, -d);
    const active = d === 0 ? 42 : 30 + d;
    const mac = d === 0 ? 26 : Math.round(active * 0.62);
    const android = active - mac;
    const newInstalls = d === 0 ? 3 : 1;
    const updates = d === 0 ? 5 : 2 + (d % 3);
    const downloads = d === 0 ? 4 : 2;
    const checks = d === 0 ? 15 : 10 + (d % 5);
    daily.push({
      date,
      active,
      byPlatform: { mac, android },
      newInstalls,
      updates,
      downloads,
      checks,
    });
    updateFrequency.push({
      date,
      updates,
      updatesPerActive: Number((updates / Math.max(1, active)).toFixed(3)),
    });
  }

  return {
    product,
    generatedAt,
    days,
    latestVersions: { mac: '6.6.0', android: '6.6.0' },
    sampleNote:
      '活跃/版本/留存数据仅来自开启匿名使用统计的设备样本；下载与检查为服务端请求计数',
    totals: {
      activeInstalls: { '1d': 42, '7d': 88, '30d': 140 },
      stickinessDauMau: 0.32,
      knownInstalls: 160,
      newInstalls: 12,
      returningInstalls: 118,
      inactiveInstalls30d: 18,
      updates: 27,
      downloads: 64,
      checks: 210,
      updatesPerActive: 0.21,
    },
    daily,
    platforms: [
      { platform: 'mac', activeInstalls: 84, share: 0.65 },
      { platform: 'android', activeInstalls: 46, share: 0.35 },
    ],
    segments: {
      archs: [
        { platform: 'mac', arch: 'arm64', installs: 70, share: 0.83 },
        { platform: 'mac', arch: 'x86_64', installs: 14, share: 0.17 },
        { platform: 'android', arch: 'arm64-v8a', installs: 46, share: 1 },
      ],
      osVersions: [
        { platform: 'mac', osVersion: '26.1', installs: 50, share: 0.6 },
        { platform: 'mac', osVersion: '15.4', installs: 34, share: 0.4 },
        { platform: 'android', osVersion: '15', installs: 30, share: 0.65 },
        { platform: 'android', osVersion: '14', installs: 16, share: 0.35 },
      ],
      locales: [
        { locale: 'zh-CN', installs: 90, share: 0.69 },
        { locale: 'en-US', installs: 40, share: 0.31 },
      ],
    },
    versionDistribution: [
      {
        version: '6.6.0',
        platform: 'mac',
        installs: 60,
        share: 0.652,
        isLatest: true,
        outdated: false,
      },
      {
        version: '6.5.9',
        platform: 'mac',
        installs: 24,
        share: 0.261,
        isLatest: false,
        outdated: true,
      },
      {
        // Ahead-of-latest preview build: neither latest nor outdated.
        version: '6.7.0-preview.1',
        platform: 'mac',
        installs: 8,
        share: 0.087,
        isLatest: false,
        outdated: false,
      },
      {
        version: '6.6.0',
        platform: 'android',
        installs: 30,
        share: 0.652,
        isLatest: true,
        outdated: false,
      },
      {
        version: '6.5.8',
        platform: 'android',
        installs: 16,
        share: 0.348,
        isLatest: false,
        outdated: true,
      },
      {
        // Platform missing from latestVersions: never marked outdated.
        version: '1.0.0',
        platform: 'linux',
        installs: 2,
        share: 1,
        isLatest: false,
        outdated: false,
      },
    ],
    adoption: [
      {
        version: '6.6.0',
        platform: 'mac',
        publishedAt: '2026-12-20T03:00:00Z',
        daysSinceRelease: 4,
        installs: 60,
        shareOfActive: 0.71,
        share24h: 0.42,
        share7d: 0.71,
        dailyInstalls: [
          { date: '2026-12-20', installs: 18, share: 0.35 },
          { date: '2026-12-21', installs: 30, share: 0.5 },
          { date: '2026-12-22', installs: 40, share: 0.62 },
          { date: '2026-12-23', installs: 52, share: 0.69 },
          { date: '2026-12-24', installs: 60, share: 0.71 },
        ],
      },
      {
        version: '6.6.0',
        platform: 'android',
        publishedAt: '2026-12-21T03:00:00Z',
        daysSinceRelease: 3,
        installs: 30,
        shareOfActive: 0.65,
        share24h: 0.38,
        share7d: 0.65,
        dailyInstalls: [
          { date: '2026-12-21', installs: 12, share: 0.28 },
          { date: '2026-12-22', installs: 20, share: 0.45 },
          { date: '2026-12-23', installs: 26, share: 0.58 },
          { date: '2026-12-24', installs: 30, share: 0.65 },
        ],
      },
    ],
    stale: [
      {
        version: '6.5.9',
        platform: 'mac',
        installs: 24,
        share: 0.261,
        versionsBehind: 1,
        releasedAt: '2026-12-10T03:00:00Z',
        daysSinceRelease: 14,
      },
      {
        version: '6.5.8',
        platform: 'android',
        installs: 16,
        share: 0.348,
        versionsBehind: 1,
        releasedAt: '2026-12-05T03:00:00Z',
        daysSinceRelease: 19,
      },
      {
        // Manifest cleaned up: releasedAt missing, daysSinceRelease defaults to 0.
        version: '6.4.0',
        platform: 'mac',
        installs: 3,
        share: 0.033,
        versionsBehind: 2,
        releasedAt: '',
        daysSinceRelease: 0,
      },
    ],
    updateEvents: [
      { from: '6.5.9', to: '6.6.0', platform: 'mac', count: 14 },
      { from: '6.5.8', to: '6.6.0', platform: 'android', count: 9 },
      { from: '6.5.7', to: '6.5.9', platform: 'mac', count: 4 },
    ],
    updateFrequency,
    releaseAdoption: { p50Hours: 18.5, p75Hours: 42, p90Hours: 96 },
    updateFunnel: { checks: 210, downloads: 64, updatedDevices: 23, firstLaunchNewVersion: 8 },
    retention: {
      cohorts: [
        {
          cohortDate: '2026-12-10',
          newInstalls: 5,
          d1: { eligible: 5, retained: 4, rate: 0.8 },
          d7: { eligible: 5, retained: 3, rate: 0.6 },
          d14: { eligible: 5, retained: 2, rate: 0.4 },
          d30: { eligible: 0, retained: 0, rate: 0 },
        },
        {
          cohortDate: '2026-12-15',
          newInstalls: 4,
          d1: { eligible: 4, retained: 3, rate: 0.75 },
          d7: { eligible: 4, retained: 2, rate: 0.5 },
          d14: { eligible: 0, retained: 0, rate: 0 },
          d30: { eligible: 0, retained: 0, rate: 0 },
        },
        {
          cohortDate: '2026-12-20',
          newInstalls: 3,
          d1: { eligible: 3, retained: 2, rate: 0.667 },
          d7: { eligible: 0, retained: 0, rate: 0 },
          d14: { eligible: 0, retained: 0, rate: 0 },
          d30: { eligible: 0, retained: 0, rate: 0 },
        },
      ],
      d1Rate: 0.75,
      d7Rate: 0.56,
      d14Rate: 0.4,
      d30Rate: 0,
    },
    downloads: [
      {
        version: '6.6.0',
        platform: 'mac',
        filename: 'MyToken-6.6.0-arm64.dmg',
        count: 34,
        web: 22,
        app: 12,
        lastDownloadedAt: '2026-12-24T09:30:00Z',
      },
      {
        version: '6.6.0',
        platform: 'android',
        filename: 'MyToken-6.6.0-android.apk',
        count: 18,
        web: 11,
        app: 7,
        lastDownloadedAt: '2026-12-24T08:15:00Z',
      },
      {
        version: '6.5.9',
        platform: 'mac',
        filename: 'MyToken-6.5.9-arm64.dmg',
        count: 12,
        web: 9,
        app: 3,
        lastDownloadedAt: '2026-12-23T20:10:00Z',
      },
    ],
    checks: [
      { version: '6.6.0', platform: 'mac', count: 100 },
      { version: '6.5.9', platform: 'mac', count: 50 },
      { version: '6.6.0', platform: 'android', count: 30 },
      { version: 'unknown', platform: 'android', count: 30 },
    ],
    telemetry: { installsKnown: 160, lastHeartbeatAt: '2026-12-24T11:40:00Z' },
  };
}

/** Analytics payload for a product with no heartbeat sample yet, but live request counts. */
export function emptySampleAnalytics(
  product = 'mytoken',
  days = 30,
  generatedAt = '2026-12-24T12:00:00Z',
): AnalyticsResponse {
  const base = sampleAnalytics(product, days, generatedAt);
  return {
    ...base,
    totals: {
      ...base.totals,
      activeInstalls: { '1d': 0, '7d': 0, '30d': 0 },
      stickinessDauMau: 0,
      knownInstalls: 0,
      newInstalls: 0,
      returningInstalls: 0,
      inactiveInstalls30d: 0,
      updates: 0,
      updatesPerActive: 0,
      downloads: 12,
      checks: 30,
    },
    daily: base.daily.map((point) => ({
      ...point,
      active: 0,
      byPlatform: { mac: 0, android: 0 },
      newInstalls: 0,
      updates: 0,
    })),
    platforms: [],
    segments: { archs: [], osVersions: [], locales: [] },
    versionDistribution: [],
    adoption: [],
    stale: [],
    updateEvents: [],
    updateFrequency: base.updateFrequency.map((point) => ({
      ...point,
      updates: 0,
      updatesPerActive: 0,
    })),
    releaseAdoption: { p50Hours: null, p75Hours: null, p90Hours: null },
    updateFunnel: {
      checks: 30,
      downloads: 12,
      updatedDevices: 0,
      firstLaunchNewVersion: 0,
    },
    retention: { cohorts: [], d1Rate: 0, d7Rate: 0, d14Rate: 0, d30Rate: 0 },
    downloads: [
      {
        version: '6.6.0',
        platform: 'mac',
        filename: 'MyToken-6.6.0-arm64.dmg',
        count: 12,
        web: 8,
        app: 4,
        lastDownloadedAt: '2026-12-24T09:30:00Z',
      },
    ],
    checks: [{ version: '6.6.0', platform: 'mac', count: 30 }],
    telemetry: { installsKnown: 0, lastHeartbeatAt: null },
  };
}

export class FakeAdminServer {
  token: string;
  authenticated: boolean;
  expiresAt = '2026-12-25T08:00:00Z';
  products: Map<string, FakeProduct>;
  calls: FakeCall[] = [];
  nextFailure: FakeFailure | null = null;
  lastPublishForm: FormData | null = null;
  now = '2026-12-24T12:00:00Z';
  private issuedTokens = 0;

  constructor(
    options: { token?: string; authenticated?: boolean; products?: FakeProduct[] } = {},
  ) {
    this.token = options.token ?? 'admin-secret';
    this.authenticated = options.authenticated ?? false;
    this.products = new Map(
      (options.products ?? [sampleProduct()]).map((product) => [product.product, product]),
    );
  }

  setFailure(
    status: number,
    code: string,
    message: string,
    matcher: { method?: string; pathIncludes?: string } = {},
  ): void {
    this.nextFailure = { status, code, message, ...matcher };
  }

  clearFailure(): void {
    this.nextFailure = null;
  }

  private parseSub(url: string): string {
    let path = url;
    const absolute = /^https?:\/\/[^/]+(\/.*)?$/.exec(path);
    if (absolute) path = absolute[1] ?? '/';
    if (path.startsWith('/api/v1/admin')) return path.slice('/api/v1/admin'.length) || '/';
    return path;
  }

  private issueToken(): string {
    this.issuedTokens += 1;
    const hex = this.issuedTokens.toString(16).padStart(4, '0');
    return `${hex}${'9'.repeat(64 - hex.length)}`;
  }

  private retentionOf(product: FakeProduct): RetentionSettings {
    return product.retention ?? { keepVersions: 5, keepDays: 0, autoCleanup: true };
  }

  private retentionBody(product: FakeProduct, settings: RetentionSettings): Record<string, unknown> {
    return {
      schemaVersion: 1,
      product: product.product,
      keepVersions: settings.keepVersions,
      keepDays: settings.keepDays,
      autoCleanup: settings.autoCleanup,
      ...(settings.updatedAt ? { updatedAt: settings.updatedAt } : {}),
    };
  }

  private buildStorage(product: FakeProduct): StorageResponse {
    interface Accumulator {
      version: string;
      versionCode: number;
      files: StorageFile[];
      bytes: number;
      channels: StorageChannel[];
      isLatestAny: boolean;
    }
    const byPlatform = new Map<string, Map<string, Accumulator>>();
    for (const release of product.releases) {
      let registry = byPlatform.get(release.platform);
      if (!registry) {
        registry = new Map<string, Accumulator>();
        byPlatform.set(release.platform, registry);
      }
      let acc = registry.get(release.version);
      if (!acc) {
        acc = {
          version: release.version,
          versionCode: release.versionCode,
          files: [],
          bytes: 0,
          channels: [],
          isLatestAny: false,
        };
        registry.set(release.version, acc);
      }
      if (!acc.channels.some((channel) => channel.channel === release.channel)) {
        acc.channels.push({
          channel: release.channel,
          isLatest: release.isLatest,
          inHistory: true,
        });
      }
      acc.isLatestAny = acc.isLatestAny || release.isLatest;
      if (release.versionCode > acc.versionCode) acc.versionCode = release.versionCode;
      for (const asset of release.assets) {
        if (!acc.files.some((file) => file.filename === asset.filename)) {
          acc.files.push({ filename: asset.filename, size: asset.size });
          acc.bytes += asset.size;
        }
      }
    }
    const platforms: StoragePlatform[] = [...byPlatform.entries()].map(([platform, registry]) => {
      const versions: StorageVersion[] = [...registry.values()].map((acc) => ({
        version: acc.version,
        versionCode: acc.versionCode,
        bytes: acc.bytes,
        files: acc.files,
        channels: acc.channels,
        isLatestAnyChannel: acc.isLatestAny,
        deletable: !acc.isLatestAny,
      }));
      return {
        platform,
        totalBytes: versions.reduce((sum, item) => sum + item.bytes, 0),
        versions,
      };
    });
    const totalBytes = platforms.reduce((sum, platform) => sum + platform.totalBytes, 0);
    return {
      product: product.product,
      totalBytes,
      filesBytes: totalBytes,
      disk: { totalBytes: 64_000_000_000, freeBytes: 42_000_000_000 },
      platforms,
    };
  }

  private computeCleanup(
    product: FakeProduct,
    retention: RetentionSettings,
  ): { candidates: CleanupCandidate[]; skipped: CleanupSkipped[] } {
    const candidates: CleanupCandidate[] = [];
    const skipped: CleanupSkipped[] = [];
    const nowMs = Date.parse(this.now);
    const byPlatform = new Map<
      string,
      Map<string, { channels: Set<string>; isLatest: boolean; publishedAt?: string }>
    >();
    for (const release of product.releases) {
      let registry = byPlatform.get(release.platform);
      if (!registry) {
        registry = new Map();
        byPlatform.set(release.platform, registry);
      }
      const entry = registry.get(release.version) ?? {
        channels: new Set<string>(),
        isLatest: false,
        publishedAt: release.publishedAt,
      };
      entry.channels.add(release.channel);
      entry.isLatest = entry.isLatest || release.isLatest;
      if (!entry.publishedAt && release.publishedAt) entry.publishedAt = release.publishedAt;
      registry.set(release.version, entry);
    }
    for (const [platform, registry] of byPlatform) {
      const versions = [...registry.entries()].sort((a, b) => compareSemver(b[0], a[0]));
      versions.forEach(([version, info], index) => {
        if (info.isLatest) {
          if (index >= retention.keepVersions) {
            skipped.push({ platform, version, reason: 'referenced_by_latest' });
          }
          return;
        }
        const withinCount = index < retention.keepVersions;
        if (withinCount) return;
        const publishedMs = info.publishedAt ? Date.parse(info.publishedAt) : Number.NaN;
        if (retention.keepDays > 0) {
          if (!info.publishedAt) {
            skipped.push({ platform, version, reason: 'missing_published_at' });
            return;
          }
          if (!Number.isFinite(publishedMs)) {
            skipped.push({ platform, version, reason: 'invalid_published_at' });
            return;
          }
          if (nowMs - publishedMs <= retention.keepDays * 86_400_000) return;
        }
        const matches = product.releases.filter(
          (release) => release.platform === platform && release.version === version,
        );
        const seen = new Set<string>();
        let bytes = 0;
        for (const release of matches) {
          for (const asset of release.assets) {
            if (!seen.has(asset.filename)) {
              seen.add(asset.filename);
              bytes += asset.size;
            }
          }
        }
        candidates.push({
          platform,
          version,
          bytes,
          channels: [...info.channels],
          ...(info.publishedAt ? { publishedAt: info.publishedAt } : {}),
          reason:
            retention.keepDays > 0
              ? 'exceeds_keep_versions_and_days'
              : 'exceeds_keep_versions',
        });
      });
    }
    return { candidates, skipped };
  }

  async handle(method: string, url: string, body: unknown): Promise<HandleResult> {
    const sub = this.parseSub(url);
    const queryIndex = sub.indexOf('?');
    const path = queryIndex === -1 ? sub : sub.slice(0, queryIndex);
    const query = new URLSearchParams(queryIndex === -1 ? '' : sub.slice(queryIndex + 1));
    this.calls.push({ method, path: sub, body });

    if (this.nextFailure) {
      const failure = this.nextFailure;
      const methodMatches = !failure.method || failure.method === method;
      const pathMatches = !failure.pathIncludes || sub.includes(failure.pathIncludes);
      if (methodMatches && pathMatches) {
        this.nextFailure = null;
        return { status: failure.status, body: { error: failure.code, message: failure.message } };
      }
    }

    if (method === 'POST' && path === '/login') {
      const payload = readJson(body);
      if (payload.token === this.token) {
        this.authenticated = true;
        return { status: 200, body: { ok: true } };
      }
      return { status: 401, body: { error: 'invalid_token', message: 'invalid admin token' } };
    }
    if (method === 'POST' && path === '/logout') {
      this.authenticated = false;
      return { status: 204 };
    }
    if (method === 'GET' && path === '/session') {
      if (!this.authenticated) {
        return { status: 401, body: { error: 'unauthorized', message: 'authentication required' } };
      }
      return { status: 200, body: { authenticated: true, expiresAt: this.expiresAt } };
    }

    if (!this.authenticated) {
      return { status: 401, body: { error: 'unauthorized', message: 'authentication required' } };
    }

    if (method === 'GET' && path === '/products') {
      return {
        status: 200,
        body: {
          products: [...this.products.values()].map((product) => {
            const source: ProductSource = product.source ?? 'env';
            return {
              product: product.product,
              profile: product.profile,
              releaseCount: product.releases.length,
              source,
              canRotateToken: source === 'registry',
              ...(product.createdAt ? { createdAt: product.createdAt } : {}),
              ...(product.updatedAt ? { updatedAt: product.updatedAt } : {}),
            };
          }),
        },
      };
    }

    if (method === 'POST' && path === '/products') {
      const payload = readJson(body);
      const newProductId = typeof payload.product === 'string' ? payload.product.trim() : '';
      if (!/^[a-z0-9][a-z0-9_-]{0,31}$/.test(newProductId)) {
        return { status: 400, body: { error: 'invalid_product', message: 'invalid product id' } };
      }
      if (this.products.has(newProductId)) {
        return { status: 409, body: { error: 'product_exists', message: 'product already exists' } };
      }
      const name = typeof payload.name === 'string' ? payload.name.trim() : '';
      const tagline = typeof payload.tagline === 'string' ? payload.tagline.trim() : '';
      const websiteURL = typeof payload.websiteURL === 'string' ? payload.websiteURL.trim() : '';
      const releasesURL = typeof payload.releasesURL === 'string' ? payload.releasesURL.trim() : '';
      const now = '2026-12-24T12:00:00Z';
      const profile: ProductProfile = {
        schemaVersion: 1,
        product: newProductId,
        name: name || newProductId,
        tagline,
        websiteURL,
        releasesURL,
        updatedAt: now,
      };
      const token = this.issueToken();
      this.products.set(newProductId, {
        product: newProductId,
        profile,
        releases: [],
        source: 'registry',
        createdAt: now,
        updatedAt: now,
        token,
      });
      return { status: 201, body: { product: newProductId, token, profile } };
    }

    const rawParts = path.split('/').filter(Boolean);
    const parts = rawParts.map((part) => decodeURIComponent(part));
    if (parts[0] !== 'products' || !parts[1]) {
      return { status: 404, body: { error: 'not_found', message: 'unknown endpoint' } };
    }
    if (
      parts.length === 3 &&
      parts[2] === 'analytics' &&
      !/^[a-z0-9][a-z0-9_-]{0,31}$/.test(parts[1])
    ) {
      return { status: 400, body: { error: 'invalid_product', message: 'invalid product id' } };
    }
    const product = this.products.get(parts[1]);
    if (!product) {
      return { status: 404, body: { error: 'product_not_found', message: 'unknown product' } };
    }
    const productId = product.product;
    const landingURL = `/p/${productId}/`;

    if (method === 'GET' && parts.length === 3 && parts[2] === 'releases') {
      return {
        status: 200,
        body: { product: productId, profile: product.profile, releases: product.releases },
      };
    }

    if (
      method === 'POST' &&
      parts.length === 4 &&
      parts[2] === 'token' &&
      parts[3] === 'rotate'
    ) {
      if ((product.source ?? 'env') !== 'registry') {
        return {
          status: 409,
          body: { error: 'env_managed_product', message: 'product is managed by DIST_TOKENS' },
        };
      }
      const token = this.issueToken();
      product.token = token;
      product.updatedAt = '2026-12-24T12:05:00Z';
      return { status: 200, body: { product: productId, token } };
    }

    if (parts.length === 3 && parts[2] === 'analytics') {
      if (method !== 'GET') {
        return { status: 405, body: { error: 'method_not_allowed', message: 'method not allowed' } };
      }
      const daysRaw = query.get('days');
      const days = daysRaw === null ? 30 : daysRaw.trim() === '' ? Number.NaN : Number(daysRaw);
      if (!Number.isInteger(days) || days < 1 || days > 365) {
        return { status: 400, body: { error: 'invalid_days', message: 'days must be 1-365' } };
      }
      const override = product.analytics;
      const payload = typeof override === 'function' ? override(days) : override;
      return { status: 200, body: payload ?? sampleAnalytics(productId, days) };
    }

    if (method === 'GET' && parts.length === 3 && parts[2] === 'storage') {
      return { status: 200, body: product.storage ?? this.buildStorage(product) };
    }

    if (method === 'GET' && parts.length === 3 && parts[2] === 'retention') {
      return { status: 200, body: this.retentionBody(product, this.retentionOf(product)) };
    }

    if (method === 'PUT' && parts.length === 3 && parts[2] === 'retention') {
      const payload = readJson(body);
      const current = this.retentionOf(product);
      const keepVersions =
        payload.keepVersions === undefined ? current.keepVersions : payload.keepVersions;
      const keepDays = payload.keepDays === undefined ? current.keepDays : payload.keepDays;
      const autoCleanup =
        payload.autoCleanup === undefined ? current.autoCleanup : payload.autoCleanup;
      if (
        typeof keepVersions !== 'number' ||
        !Number.isInteger(keepVersions) ||
        keepVersions < 1 ||
        keepVersions > 100 ||
        typeof keepDays !== 'number' ||
        !Number.isInteger(keepDays) ||
        keepDays < 0 ||
        keepDays > 3650 ||
        typeof autoCleanup !== 'boolean'
      ) {
        return {
          status: 400,
          body: { error: 'invalid_retention', message: 'invalid retention settings' },
        };
      }
      product.retention = {
        keepVersions,
        keepDays,
        autoCleanup,
        updatedAt: '2026-12-24T12:10:00Z',
      };
      return {
        status: 200,
        body: this.retentionBody(product, product.retention),
      };
    }

    if (method === 'POST' && parts.length === 3 && parts[2] === 'cleanup') {
      const payload = readJson(body);
      const dryRun = payload.dryRun === true;
      const retention = this.retentionOf(product);
      let candidates: CleanupCandidate[];
      let skipped: CleanupSkipped[];
      if (product.cleanup) {
        candidates = product.cleanup.candidates.map((item) => ({ ...item }));
        skipped = (product.cleanup.skipped ?? []).map((item) => ({ ...item }));
      } else {
        ({ candidates, skipped } = this.computeCleanup(product, retention));
      }
      if (dryRun) {
        const projected = candidates.reduce((sum, item) => sum + (item.bytes ?? 0), 0);
        return {
          status: 200,
          body: {
            dryRun: true,
            keepVersions: retention.keepVersions,
            keepDays: retention.keepDays,
            candidates,
            skipped,
            deleted: [],
            freedBytes: projected,
          },
        };
      }
      const deleted: CleanupCandidate[] = [];
      let freedBytes = 0;
      for (const candidate of candidates) {
        const matches = product.releases.filter(
          (release) =>
            release.platform === candidate.platform && release.version === candidate.version,
        );
        if (matches.some((release) => release.isLatest)) {
          skipped.push({
            platform: candidate.platform,
            version: candidate.version,
            reason: 'referenced_by_latest',
          });
          continue;
        }
        freedBytes += candidate.bytes ?? 0;
        product.releases = product.releases.filter(
          (release) =>
            !(release.platform === candidate.platform && release.version === candidate.version),
        );
        deleted.push(candidate);
      }
      if (product.cleanup) {
        product.cleanup.candidates = product.cleanup.candidates.filter(
          (candidate) =>
            !deleted.some(
              (item) =>
                item.platform === candidate.platform && item.version === candidate.version,
            ),
        );
      }
      return {
        status: 200,
        body: {
          dryRun: false,
          keepVersions: retention.keepVersions,
          keepDays: retention.keepDays,
          candidates,
          skipped,
          deleted,
          freedBytes,
        },
      };
    }

    if (method === 'POST' && parts.length === 3 && parts[2] === 'sweep') {
      const payload = readJson(body);
      const dryRun = payload.dryRun === true;
      const candidates = (product.sweepCandidates ?? []).map((item) => ({ ...item }));
      if (dryRun) {
        return { status: 200, body: { dryRun: true, candidates, deleted: [], freedBytes: 0 } };
      }
      const freedBytes = candidates.reduce((sum, item) => sum + (item.bytes ?? 0), 0);
      product.sweepCandidates = [];
      return {
        status: 200,
        body: {
          dryRun: false,
          candidates,
          deleted: candidates.map((item) => ({ ...item })),
          freedBytes,
        },
      };
    }

    if (method === 'DELETE' && parts.length === 5 && parts[2] === 'releases') {
      const platform = parts[3];
      const version = parts[4];
      const matches = product.releases.filter(
        (release) => release.platform === platform && release.version === version,
      );
      if (matches.length === 0) {
        return { status: 404, body: { error: 'version_not_found', message: 'version not found' } };
      }
      if (matches.some((release) => release.isLatest)) {
        return {
          status: 409,
          body: { error: 'version_is_latest', message: 'version is referenced by latest' },
        };
      }
      const seenFilenames = new Set<string>();
      let freedBytes = 0;
      for (const release of matches) {
        for (const asset of release.assets) {
          if (!seenFilenames.has(asset.filename)) {
            seenFilenames.add(asset.filename);
            freedBytes += asset.size;
          }
        }
      }
      product.releases = product.releases.filter(
        (release) => !(release.platform === platform && release.version === version),
      );
      return { status: 200, body: { deleted: true, platform, version, freedBytes } };
    }

    if (method === 'PUT' && parts.length === 3 && parts[2] === 'profile') {
      const payload = readJson(body);
      product.profile = {
        ...product.profile,
        name: typeof payload.name === 'string' ? payload.name : product.profile.name,
        tagline: typeof payload.tagline === 'string' ? payload.tagline : product.profile.tagline,
        websiteURL:
          typeof payload.websiteURL === 'string' ? payload.websiteURL : product.profile.websiteURL,
        releasesURL:
          typeof payload.releasesURL === 'string'
            ? payload.releasesURL
            : product.profile.releasesURL,
        updatedAt: '2026-12-24T09:00:00Z',
      };
      return { status: 200, body: { profile: product.profile, landingURL } };
    }

    if (parts.length === 3 && parts[2] === 'icon' && method === 'POST') {
      const form = readForm(body);
      const file = form?.get('file');
      if (!file || typeof file === 'string') {
        return { status: 400, body: { error: 'invalid_icon', message: 'missing icon file' } };
      }
      product.profile = {
        ...product.profile,
        iconURL: `/p/${productId}/assets/icon-test.png`,
        updatedAt: '2026-12-24T09:00:00Z',
      };
      return { status: 200, body: { profile: product.profile, landingURL } };
    }

    if (parts.length === 3 && parts[2] === 'icon' && method === 'DELETE') {
      const nextProfile = { ...product.profile };
      delete nextProfile.iconURL;
      product.profile = nextProfile;
      return { status: 200, body: { profile: product.profile, landingURL } };
    }

    if (
      method === 'PATCH' &&
      parts.length === 6 &&
      parts[2] === 'releases'
    ) {
      const [, , , platform, channel, version] = parts;
      const release = product.releases.find(
        (item) => item.platform === platform && item.channel === channel && item.version === version,
      );
      if (!release) {
        return { status: 404, body: { error: 'version_not_found', message: 'version not found' } };
      }
      const patch = readJson(body);
      if (typeof patch.notes === 'string') release.notes = patch.notes;
      if (typeof patch.mandatory === 'boolean') release.mandatory = patch.mandatory;
      if (typeof patch.minSupportedVersion === 'string') {
        release.minSupportedVersion =
          patch.minSupportedVersion.trim() === '' ? null : patch.minSupportedVersion;
      }
      if (typeof patch.releasePageURL === 'string') release.releasePageURL = patch.releasePageURL;
      if (Array.isArray(patch.assets)) {
        const edits = patch.assets as Array<{
          arch?: string;
          filename?: string;
          displayName?: string;
        }>;
        for (const edit of edits) {
          const asset = release.assets.find((item) => item.arch === edit.arch);
          if (!asset) {
            return { status: 400, body: { error: 'invalid_assets', message: 'arch mismatch' } };
          }
          if (typeof edit.filename === 'string') asset.filename = edit.filename;
          if (typeof edit.displayName === 'string') {
            asset.displayName = edit.displayName === '' ? undefined : edit.displayName;
          }
        }
      }
      return { status: 200, body: { release, landingURL } };
    }

    if (method === 'POST' && parts.length === 3 && parts[2] === 'rollback') {
      const payload = readJson(body);
      const platform = String(payload.platform ?? '');
      const channel = String(payload.channel ?? 'stable');
      const version = String(payload.version ?? '');
      const target = product.releases.find(
        (item) => item.platform === platform && item.channel === channel && item.version === version,
      );
      if (!target) {
        return { status: 404, body: { error: 'version_not_found', message: 'version not found' } };
      }
      for (const item of product.releases) {
        if (item.platform === platform && item.channel === channel) {
          item.isLatest = item.version === version;
        }
      }
      return { status: 200, body: { release: target, landingURL } };
    }

    if (method === 'POST' && parts.length === 3 && parts[2] === 'publish') {
      const form = readForm(body);
      if (!form) {
        return { status: 400, body: { error: 'malformed_multipart', message: 'expected multipart' } };
      }
      this.lastPublishForm = form;
      const platform = String(form.get('platform') ?? '');
      const channel = String(form.get('channel') ?? 'stable');
      const version = String(form.get('version') ?? '');
      const file = form.get('file');
      if (!file || typeof file === 'string') {
        return { status: 400, body: { error: 'missing_asset', message: 'file is required' } };
      }
      const upload = file as File;
      const allowReplace = form.get('allowReplace') === 'true';
      const existingIndex = product.releases.findIndex(
        (item) =>
          item.platform === platform && item.channel === channel && item.version === version,
      );
      if (existingIndex !== -1 && !allowReplace) {
        return {
          status: 409,
          body: { error: 'version_conflict', message: 'version already exists' },
        };
      }
      const arch = String(form.get('arch') ?? (platform === 'android' ? 'universal' : ''));
      const versionCodeRaw = form.get('versionCode');
      const versionCode = versionCodeRaw ? Number(String(versionCodeRaw)) : 0;
      const displayName = form.get('displayName');
      const minSupported = form.get('minSupportedVersion');
      const asset: ReleaseAsset = {
        arch,
        filename: upload.name,
        url: `/files/${productId}/${platform}/${version}/${upload.name}`,
        sha256: fakeSha('e'),
        size: upload.size,
        ...(displayName ? { displayName: String(displayName) } : {}),
      };
      const release = makeRelease({
        product: productId,
        platform,
        channel,
        version,
        versionCode,
        publishedAt: '2026-12-24T12:00:00Z',
        notes: String(form.get('notes') ?? ''),
        mandatory: form.get('mandatory') === 'true',
        minSupportedVersion: minSupported ? String(minSupported) : null,
        releasePageURL: String(form.get('releasePageURL') ?? ''),
        assets: [asset],
        isLatest: true,
      });
      for (const item of product.releases) {
        if (item.platform === platform && item.channel === channel) item.isLatest = false;
      }
      if (existingIndex !== -1) product.releases[existingIndex] = release;
      else product.releases.push(release);
      return {
        status: existingIndex !== -1 ? 200 : 201,
        body: {
          product: productId,
          platform,
          channel,
          version,
          manifestURL: `/manifests/${productId}/${platform}/${channel}/latest.json`,
          versionManifestURL: `/manifests/${productId}/${platform}/${channel}/versions/${version}.json`,
          landingURL,
          assets: [asset],
        },
      };
    }

    return { status: 404, body: { error: 'not_found', message: 'unknown endpoint' } };
  }

  fetch = async (input: string | URL | Request, init?: RequestInit): Promise<Response> => {
    const url =
      typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url;
    const method = (init?.method ?? 'GET').toUpperCase();
    const result = await this.handle(method, url, init?.body);
    return makeResponse(result);
  };
}

class FakeUpload {
  onprogress: ((event: ProgressEvent) => void) | null = null;
  private listeners = new Map<string, Array<(event: ProgressEvent) => void>>();

  addEventListener(type: string, callback: (event: ProgressEvent) => void): void {
    const list = this.listeners.get(type) ?? [];
    list.push(callback);
    this.listeners.set(type, list);
  }

  emit(type: string, event: ProgressEvent): void {
    if (type === 'progress') this.onprogress?.(event);
    for (const callback of this.listeners.get(type) ?? []) callback(event);
  }
}

/** Minimal XMLHttpRequest double used by publishRelease progress tests. */
export class FakeXMLHttpRequest {
  static server: FakeAdminServer | null = null;
  static instances: FakeXMLHttpRequest[] = [];
  static gate: Promise<void> | null = null;

  method = 'GET';
  url = '';
  status = 0;
  responseText = '';
  withCredentials = false;
  upload = new FakeUpload();
  onload: ((event: ProgressEvent) => void) | null = null;
  onerror: ((event: ProgressEvent) => void) | null = null;
  onabort: ((event: ProgressEvent) => void) | null = null;
  ontimeout: ((event: ProgressEvent) => void) | null = null;
  private listeners = new Map<string, Array<(event: ProgressEvent) => void>>();

  open(method: string, url: string): void {
    this.method = method;
    this.url = url;
  }

  setRequestHeader(): void {
    /* no-op */
  }

  addEventListener(type: string, callback: (event: ProgressEvent) => void): void {
    const list = this.listeners.get(type) ?? [];
    list.push(callback);
    this.listeners.set(type, list);
  }

  removeEventListener(): void {
    /* no-op */
  }

  private emit(type: 'load' | 'error' | 'abort' | 'timeout'): void {
    const event = { type } as ProgressEvent;
    for (const callback of this.listeners.get(type) ?? []) callback(event);
    const handler =
      type === 'load'
        ? this.onload
        : type === 'error'
          ? this.onerror
          : type === 'abort'
            ? this.onabort
            : this.ontimeout;
    handler?.(event);
  }

  send(body?: Document | XMLHttpRequestBodyInit | null): void {
    FakeXMLHttpRequest.instances.push(this);
    window.setTimeout(() => {
      this.upload.emit('progress', {
        lengthComputable: true,
        loaded: 50,
        total: 100,
      } as ProgressEvent);
    }, 0);
    window.setTimeout(() => {
      void (async () => {
        if (FakeXMLHttpRequest.gate) await FakeXMLHttpRequest.gate;
        const server = FakeXMLHttpRequest.server;
        if (!server) {
          this.emit('error');
          return;
        }
        try {
          const result = await server.handle(this.method, this.url, body);
          this.status = result.status;
          this.responseText =
            result.body === undefined || result.body === null ? '' : JSON.stringify(result.body);
          this.upload.emit('progress', {
            lengthComputable: true,
            loaded: 100,
            total: 100,
          } as ProgressEvent);
          this.emit('load');
        } catch {
          this.emit('error');
        }
      })();
    }, 0);
  }

  abort(): void {
    this.emit('abort');
  }
}

export function createSampleAdmin(
  options: { authenticated?: boolean; token?: string } = {},
): FakeAdminServer {
  return new FakeAdminServer({
    authenticated: options.authenticated ?? false,
    token: options.token,
    products: [sampleProduct()],
  });
}
