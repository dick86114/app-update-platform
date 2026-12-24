import { ApiError } from './errors';
import type {
  AnalyticsActiveInstalls,
  AnalyticsAdoption,
  AnalyticsAdoptionDaily,
  AnalyticsArchSegment,
  AnalyticsCheckRow,
  AnalyticsCohort,
  AnalyticsDailyPoint,
  AnalyticsDownloadRow,
  AnalyticsLocaleSegment,
  AnalyticsOSVersionSegment,
  AnalyticsPlatformShare,
  AnalyticsReleaseAdoption,
  AnalyticsResponse,
  AnalyticsRetention,
  AnalyticsRetentionWindow,
  AnalyticsStaleVersion,
  AnalyticsTotals,
  AnalyticsUpdateEvent,
  AnalyticsUpdateFrequencyPoint,
  AnalyticsUpdateFunnel,
  AnalyticsVersionDistribution,
  CleanupCandidate,
  CleanupResult,
  CleanupSkipped,
  CreateProductInput,
  CreateProductResponse,
  DeleteReleaseResponse,
  ProductProfile,
  ProductsResponse,
  ProfileInput,
  ProfileResponse,
  PublishInput,
  PublishResponse,
  Release,
  ReleaseMutationResponse,
  ReleasePatch,
  ReleasesResponse,
  RetentionInput,
  RetentionSettings,
  RollbackInput,
  RotateTokenResponse,
  SessionInfo,
  StorageResponse,
  SweepCandidate,
  SweepResult,
} from './types';

export const API_BASE = '/api/v1/admin';

let unauthorizedHandler: (() => void) | null = null;

/** Register a global callback fired when an authenticated request returns 401. */
export function setUnauthorizedHandler(handler: (() => void) | null): void {
  unauthorizedHandler = handler;
}

function notifyUnauthorized(): void {
  try {
    unauthorizedHandler?.();
  } catch {
    /* listener errors must never mask the API error */
  }
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return value !== null && typeof value === 'object' && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null;
}

interface RequestOptions {
  method?: string;
  json?: unknown;
  body?: BodyInit;
  skipUnauthorizedRedirect?: boolean;
}

async function errorFromResponse(res: Response): Promise<ApiError> {
  let code = 'http_error';
  let message = '';
  try {
    const data = await res.json();
    const rec = asRecord(data);
    if (rec) {
      if (typeof rec.error === 'string') code = rec.error;
      if (typeof rec.message === 'string') message = rec.message;
    }
  } catch {
    /* response body was not JSON */
  }
  return new ApiError(res.status, code, message);
}

function errorFromText(status: number, text: string): ApiError {
  let code = 'http_error';
  let message = '';
  try {
    const rec = asRecord(JSON.parse(text));
    if (rec) {
      if (typeof rec.error === 'string') code = rec.error;
      if (typeof rec.message === 'string') message = rec.message;
    }
  } catch {
    /* response body was not JSON */
  }
  return new ApiError(status, code, message);
}

async function request<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' };
  let body: BodyInit | undefined;
  if (options.json !== undefined) {
    headers['Content-Type'] = 'application/json';
    body = JSON.stringify(options.json);
  } else {
    body = options.body;
  }

  let res: Response;
  try {
    res = await fetch(`${API_BASE}${path}`, {
      method: options.method ?? 'GET',
      headers,
      body,
      credentials: 'same-origin',
    });
  } catch {
    throw new ApiError(0, 'network_error', '网络连接失败');
  }

  if (res.status === 401 && !options.skipUnauthorizedRedirect) notifyUnauthorized();
  if (!res.ok) throw await errorFromResponse(res);
  if (res.status === 204) return undefined as T;
  try {
    return (await res.json()) as T;
  } catch {
    throw new ApiError(res.status, 'invalid_response', '服务端响应无法解析');
  }
}

function resolveProfileResponse(data: unknown): ProfileResponse | null {
  const rec = asRecord(data);
  if (!rec) return null;
  const landingURL = typeof rec.landingURL === 'string' ? rec.landingURL : undefined;
  const nested = asRecord(rec.profile);
  if (nested && typeof nested.name === 'string') {
    return { profile: nested as unknown as ProductProfile, landingURL };
  }
  if (typeof rec.name === 'string' && typeof rec.product === 'string') {
    return { profile: rec as unknown as ProductProfile, landingURL };
  }
  return null;
}

function resolveReleaseMutation(data: unknown): ReleaseMutationResponse {
  const rec = asRecord(data);
  if (!rec) return { release: null };
  const landingURL = typeof rec.landingURL === 'string' ? rec.landingURL : undefined;
  const nested = asRecord(rec.release);
  if (nested && typeof nested.version === 'string') {
    return { release: nested as unknown as Release, landingURL };
  }
  // Existing rollback response is the manifest JSON itself (plus landingURL),
  // so accept a top-level release shape as well.
  if (typeof rec.version === 'string' && Array.isArray(rec.assets)) {
    return { release: rec as unknown as Release, landingURL };
  }
  return { release: null, landingURL };
}

function resolveCreateProduct(data: unknown): CreateProductResponse {
  const rec = asRecord(data);
  if (
    !rec ||
    typeof rec.product !== 'string' ||
    rec.product === '' ||
    typeof rec.token !== 'string' ||
    rec.token === ''
  ) {
    throw new ApiError(200, 'invalid_response', '服务端未返回新产品信息或发布令牌');
  }
  const profileRaw = asRecord(rec.profile);
  const profile: ProductProfile =
    profileRaw && typeof profileRaw.name === 'string'
      ? (profileRaw as unknown as ProductProfile)
      : {
          schemaVersion: 1,
          product: rec.product,
          name: rec.product,
          tagline: '',
          websiteURL: '',
          releasesURL: '',
        };
  return { product: rec.product, token: rec.token, profile };
}

function resolveRotateToken(data: unknown, product: string): RotateTokenResponse {
  const rec = asRecord(data);
  const token = rec && typeof rec.token === 'string' ? rec.token : '';
  if (token === '') {
    throw new ApiError(200, 'invalid_response', '服务端未返回新的发布令牌');
  }
  return {
    product: rec && typeof rec.product === 'string' && rec.product !== '' ? rec.product : product,
    token,
  };
}

function resolveRetention(data: unknown): RetentionSettings {
  const rec = asRecord(data);
  const nested = rec ? asRecord(rec.retention) ?? asRecord(rec.settings) : null;
  const src = nested ?? rec;
  if (!src) throw new ApiError(200, 'invalid_response', '服务端未返回保留策略');
  const keepVersions = typeof src.keepVersions === 'number' ? src.keepVersions : Number.NaN;
  const keepDays =
    typeof src.keepDays === 'number' ? src.keepDays : src.keepDays === undefined ? 0 : Number.NaN;
  if (!Number.isFinite(keepVersions) || !Number.isFinite(keepDays)) {
    throw new ApiError(200, 'invalid_response', '服务端未返回保留策略');
  }
  return {
    keepVersions,
    keepDays,
    autoCleanup: typeof src.autoCleanup === 'boolean' ? src.autoCleanup : true,
    updatedAt: typeof src.updatedAt === 'string' ? src.updatedAt : undefined,
  };
}

function asNonNegativeNumber(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : 0;
}

function normalizeCleanupCandidate(value: unknown): CleanupCandidate | null {
  const rec = asRecord(value);
  if (!rec) return null;
  const platform = typeof rec.platform === 'string' ? rec.platform : '';
  const version = typeof rec.version === 'string' ? rec.version : '';
  if (!platform && !version) return null;
  const channels = Array.isArray(rec.channels)
    ? rec.channels.filter((channel): channel is string => typeof channel === 'string')
    : undefined;
  return {
    platform,
    version,
    bytes: asNonNegativeNumber(rec.bytes),
    ...(channels ? { channels } : {}),
    ...(typeof rec.publishedAt === 'string' ? { publishedAt: rec.publishedAt } : {}),
    ...(typeof rec.reason === 'string' ? { reason: rec.reason } : {}),
  };
}

function normalizeCleanupSkipped(value: unknown): CleanupSkipped | null {
  const rec = asRecord(value);
  if (!rec) return null;
  const platform = typeof rec.platform === 'string' ? rec.platform : '';
  const version = typeof rec.version === 'string' ? rec.version : '';
  if (!platform && !version) return null;
  return {
    platform,
    version,
    reason: typeof rec.reason === 'string' ? rec.reason : '',
  };
}

function resolveCleanupResult(data: unknown, dryRunFallback: boolean): CleanupResult {
  const rec = asRecord(data);
  const nested = rec ? asRecord(rec.cleanup) ?? asRecord(rec.result) : null;
  const src = nested ?? rec;
  if (!src) throw new ApiError(200, 'invalid_response', '服务端未返回清理结果');
  const candidates = Array.isArray(src.candidates)
    ? src.candidates
        .map(normalizeCleanupCandidate)
        .filter((item): item is CleanupCandidate => item !== null)
    : [];
  const skipped = Array.isArray(src.skipped)
    ? src.skipped
        .map(normalizeCleanupSkipped)
        .filter((item): item is CleanupSkipped => item !== null)
    : [];
  const deleted = Array.isArray(src.deleted)
    ? src.deleted
        .map(normalizeCleanupCandidate)
        .filter((item): item is CleanupCandidate => item !== null)
    : [];
  const freedBytes =
    typeof src.freedBytes === 'number'
      ? asNonNegativeNumber(src.freedBytes)
      : deleted.reduce((sum, item) => sum + item.bytes, 0);
  return {
    dryRun: typeof src.dryRun === 'boolean' ? src.dryRun : dryRunFallback,
    keepVersions: typeof src.keepVersions === 'number' ? src.keepVersions : undefined,
    keepDays: typeof src.keepDays === 'number' ? src.keepDays : undefined,
    candidates,
    skipped,
    deleted,
    freedBytes,
  };
}

function normalizeSweepCandidate(value: unknown): SweepCandidate | null {
  const rec = asRecord(value);
  if (!rec) return null;
  const candidate: SweepCandidate = { bytes: asNonNegativeNumber(rec.bytes) };
  if (typeof rec.platform === 'string' && rec.platform !== '') candidate.platform = rec.platform;
  if (typeof rec.version === 'string' && rec.version !== '') candidate.version = rec.version;
  if (typeof rec.filename === 'string' && rec.filename !== '') candidate.filename = rec.filename;
  if (typeof rec.path === 'string' && rec.path !== '') candidate.path = rec.path;
  if (!candidate.platform && !candidate.version && !candidate.filename && !candidate.path) {
    return null;
  }
  return candidate;
}

function resolveSweepResult(data: unknown, dryRunFallback: boolean): SweepResult {
  const rec = asRecord(data);
  const nested = rec ? asRecord(rec.sweep) ?? asRecord(rec.result) : null;
  const src = nested ?? rec;
  if (!src) throw new ApiError(200, 'invalid_response', '服务端未返回清理结果');
  const candidates = Array.isArray(src.candidates)
    ? src.candidates.map(normalizeSweepCandidate).filter((item): item is SweepCandidate => item !== null)
    : [];
  const deleted = Array.isArray(src.deleted)
    ? src.deleted.map(normalizeSweepCandidate).filter((item): item is SweepCandidate => item !== null)
    : [];
  const skipped = Array.isArray(src.skipped)
    ? src.skipped
        .map(normalizeCleanupSkipped)
        .filter((item): item is CleanupSkipped => item !== null)
    : undefined;
  return {
    dryRun: typeof src.dryRun === 'boolean' ? src.dryRun : dryRunFallback,
    candidates,
    deleted,
    freedBytes: asNonNegativeNumber(src.freedBytes),
    ...(skipped ? { skipped } : {}),
  };
}

export async function login(token: string): Promise<void> {
  await request<{ ok?: boolean }>('/login', {
    method: 'POST',
    json: { token },
    skipUnauthorizedRedirect: true,
  });
}

export async function logout(): Promise<void> {
  await request<void>('/logout', { method: 'POST', skipUnauthorizedRedirect: true });
}

export async function getSession(): Promise<SessionInfo> {
  return request<SessionInfo>('/session', { skipUnauthorizedRedirect: true });
}

export async function listProducts(): Promise<ProductsResponse> {
  return request<ProductsResponse>('/products');
}

export async function createProduct(input: CreateProductInput): Promise<CreateProductResponse> {
  const data = await request<unknown>('/products', { method: 'POST', json: input });
  return resolveCreateProduct(data);
}

export async function rotateProductToken(product: string): Promise<RotateTokenResponse> {
  const data = await request<unknown>(
    `/products/${encodeURIComponent(product)}/token/rotate`,
    { method: 'POST' },
  );
  return resolveRotateToken(data, product);
}

export async function getReleases(product: string): Promise<ReleasesResponse> {
  return request<ReleasesResponse>(`/products/${encodeURIComponent(product)}/releases`);
}

export async function updateProfile(product: string, input: ProfileInput): Promise<ProfileResponse> {
  const data = await request<unknown>(`/products/${encodeURIComponent(product)}/profile`, {
    method: 'PUT',
    json: input,
  });
  const resolved = resolveProfileResponse(data);
  if (!resolved) throw new ApiError(200, 'invalid_response', '服务端未返回产品信息');
  return resolved;
}

export async function uploadIcon(product: string, file: File): Promise<ProfileResponse> {
  const form = new FormData();
  form.append('file', file, file.name);
  const data = await request<unknown>(`/products/${encodeURIComponent(product)}/icon`, {
    method: 'POST',
    body: form,
  });
  const resolved = resolveProfileResponse(data);
  if (!resolved) throw new ApiError(200, 'invalid_response', '服务端未返回产品信息');
  return resolved;
}

export async function deleteIcon(product: string): Promise<ProfileResponse | null> {
  const data = await request<unknown>(`/products/${encodeURIComponent(product)}/icon`, {
    method: 'DELETE',
  });
  if (data === undefined) return null;
  return resolveProfileResponse(data);
}

export async function patchRelease(
  product: string,
  platform: string,
  channel: string,
  version: string,
  patch: ReleasePatch,
): Promise<ReleaseMutationResponse> {
  const path =
    `/products/${encodeURIComponent(product)}/releases/` +
    `${encodeURIComponent(platform)}/${encodeURIComponent(channel)}/${encodeURIComponent(version)}`;
  const data = await request<unknown>(path, { method: 'PATCH', json: patch });
  return resolveReleaseMutation(data);
}

export async function rollbackRelease(
  product: string,
  input: RollbackInput,
): Promise<ReleaseMutationResponse> {
  const data = await request<unknown>(`/products/${encodeURIComponent(product)}/rollback`, {
    method: 'POST',
    json: input,
  });
  return resolveReleaseMutation(data);
}

const ANALYTICS_SAMPLE_NOTE =
  '活跃/版本/留存数据仅来自开启匿名使用统计的设备样本；下载与检查为服务端请求计数';

function asFiniteNumber(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : 0;
}

function asNullableNumber(value: unknown): number | null {
  return typeof value === 'number' && Number.isFinite(value) ? value : null;
}

function asString(value: unknown, fallback = ''): string {
  return typeof value === 'string' ? value : fallback;
}

function asBoolean(value: unknown): boolean {
  return value === true;
}

function asRecords(value: unknown): Record<string, unknown>[] {
  return Array.isArray(value)
    ? value.filter((item): item is Record<string, unknown> => asRecord(item) !== null)
    : [];
}

function normalizeRetentionWindow(value: unknown): AnalyticsRetentionWindow {
  const rec = asRecord(value);
  if (!rec) return { eligible: 0, retained: 0, rate: 0 };
  return {
    eligible: asFiniteNumber(rec.eligible),
    retained: asFiniteNumber(rec.retained),
    rate: asFiniteNumber(rec.rate),
  };
}

/**
 * Normalize the analytics payload tolerantly: every contract field defaults to
 * its zero value, so empty or partial server data never crashes the dashboard.
 */
function resolveAnalytics(data: unknown, product: string, days: number): AnalyticsResponse {
  const rec = asRecord(data);
  if (!rec) throw new ApiError(200, 'invalid_response', '服务端未返回统计数据');

  const totalsRec = asRecord(rec.totals);
  const activeRec = asRecord(totalsRec?.activeInstalls);
  const activeInstalls: AnalyticsActiveInstalls = {
    '1d': asFiniteNumber(activeRec?.['1d']),
    '7d': asFiniteNumber(activeRec?.['7d']),
    '30d': asFiniteNumber(activeRec?.['30d']),
  };
  const totals: AnalyticsTotals = {
    activeInstalls,
    stickinessDauMau: asFiniteNumber(totalsRec?.stickinessDauMau),
    knownInstalls: asFiniteNumber(totalsRec?.knownInstalls),
    newInstalls: asFiniteNumber(totalsRec?.newInstalls),
    returningInstalls: asFiniteNumber(totalsRec?.returningInstalls),
    inactiveInstalls30d: asFiniteNumber(totalsRec?.inactiveInstalls30d),
    updates: asFiniteNumber(totalsRec?.updates),
    downloads: asFiniteNumber(totalsRec?.downloads),
    checks: asFiniteNumber(totalsRec?.checks),
    updatesPerActive: asFiniteNumber(totalsRec?.updatesPerActive),
  };

  const latestVersions: Record<string, string> = {};
  const latestRec = asRecord(rec.latestVersions);
  if (latestRec) {
    for (const [key, value] of Object.entries(latestRec)) {
      if (typeof value === 'string') latestVersions[key] = value;
    }
  }

  const daily: AnalyticsDailyPoint[] = asRecords(rec.daily)
    .filter((item) => typeof item.date === 'string')
    .map((item) => {
      const byPlatform: Record<string, number> = {};
      const byRec = asRecord(item.byPlatform);
      if (byRec) {
        for (const [key, value] of Object.entries(byRec)) {
          byPlatform[key] = asFiniteNumber(value);
        }
      }
      return {
        date: asString(item.date),
        active: asFiniteNumber(item.active),
        byPlatform,
        newInstalls: asFiniteNumber(item.newInstalls),
        updates: asFiniteNumber(item.updates),
        downloads: asFiniteNumber(item.downloads),
        checks: asFiniteNumber(item.checks),
      };
    });

  const platforms: AnalyticsPlatformShare[] = asRecords(rec.platforms)
    .filter((item) => typeof item.platform === 'string')
    .map((item) => ({
      platform: asString(item.platform),
      activeInstalls: asFiniteNumber(item.activeInstalls),
      share: asFiniteNumber(item.share),
    }));

  const segmentsRec = asRecord(rec.segments);
  const archs: AnalyticsArchSegment[] = asRecords(segmentsRec?.archs)
    .filter((item) => typeof item.platform === 'string' && typeof item.arch === 'string')
    .map((item) => ({
      platform: asString(item.platform),
      arch: asString(item.arch),
      installs: asFiniteNumber(item.installs),
      share: asFiniteNumber(item.share),
    }));
  const osVersions: AnalyticsOSVersionSegment[] = asRecords(segmentsRec?.osVersions)
    .filter((item) => typeof item.platform === 'string' && typeof item.osVersion === 'string')
    .map((item) => ({
      platform: asString(item.platform),
      osVersion: asString(item.osVersion),
      installs: asFiniteNumber(item.installs),
      share: asFiniteNumber(item.share),
    }));
  const locales: AnalyticsLocaleSegment[] = asRecords(segmentsRec?.locales)
    .filter((item) => typeof item.locale === 'string')
    .map((item) => ({
      locale: asString(item.locale),
      installs: asFiniteNumber(item.installs),
      share: asFiniteNumber(item.share),
    }));

  const versionDistribution: AnalyticsVersionDistribution[] = asRecords(rec.versionDistribution)
    .filter((item) => typeof item.version === 'string' && typeof item.platform === 'string')
    .map((item) => ({
      version: asString(item.version),
      platform: asString(item.platform),
      installs: asFiniteNumber(item.installs),
      share: asFiniteNumber(item.share),
      isLatest: asBoolean(item.isLatest),
      outdated: asBoolean(item.outdated),
    }));

  const adoption: AnalyticsAdoption[] = asRecords(rec.adoption)
    .filter((item) => typeof item.version === 'string' && typeof item.platform === 'string')
    .map((item) => {
      const dailyInstalls: AnalyticsAdoptionDaily[] = asRecords(item.dailyInstalls)
        .filter((entry) => typeof entry.date === 'string')
        .map((entry) => ({
          date: asString(entry.date),
          installs: asFiniteNumber(entry.installs),
          share: asFiniteNumber(entry.share),
        }));
      return {
        version: asString(item.version),
        platform: asString(item.platform),
        publishedAt: asString(item.publishedAt),
        daysSinceRelease: asFiniteNumber(item.daysSinceRelease),
        installs: asFiniteNumber(item.installs),
        shareOfActive: asFiniteNumber(item.shareOfActive),
        share24h: asFiniteNumber(item.share24h),
        share7d: asFiniteNumber(item.share7d),
        dailyInstalls,
      };
    });

  const stale: AnalyticsStaleVersion[] = asRecords(rec.stale)
    .filter((item) => typeof item.version === 'string' && typeof item.platform === 'string')
    .map((item) => ({
      version: asString(item.version),
      platform: asString(item.platform),
      installs: asFiniteNumber(item.installs),
      share: asFiniteNumber(item.share),
      versionsBehind: asFiniteNumber(item.versionsBehind),
      releasedAt: asString(item.releasedAt),
      daysSinceRelease: asFiniteNumber(item.daysSinceRelease),
    }));

  const updateEvents: AnalyticsUpdateEvent[] = asRecords(rec.updateEvents)
    .filter(
      (item) =>
        typeof item.from === 'string' &&
        typeof item.to === 'string' &&
        typeof item.platform === 'string',
    )
    .map((item) => ({
      from: asString(item.from),
      to: asString(item.to),
      platform: asString(item.platform),
      count: asFiniteNumber(item.count),
    }));

  const updateFrequency: AnalyticsUpdateFrequencyPoint[] = asRecords(rec.updateFrequency)
    .filter((item) => typeof item.date === 'string')
    .map((item) => ({
      date: asString(item.date),
      updates: asFiniteNumber(item.updates),
      updatesPerActive: asFiniteNumber(item.updatesPerActive),
    }));

  const adoptionRec = asRecord(rec.releaseAdoption);
  const releaseAdoption: AnalyticsReleaseAdoption = {
    p50Hours: asNullableNumber(adoptionRec?.p50Hours),
    p75Hours: asNullableNumber(adoptionRec?.p75Hours),
    p90Hours: asNullableNumber(adoptionRec?.p90Hours),
  };

  const funnelRec = asRecord(rec.updateFunnel);
  const updateFunnel: AnalyticsUpdateFunnel = {
    checks: asFiniteNumber(funnelRec?.checks),
    downloads: asFiniteNumber(funnelRec?.downloads),
    updatedDevices: asFiniteNumber(funnelRec?.updatedDevices),
    firstLaunchNewVersion: asFiniteNumber(funnelRec?.firstLaunchNewVersion),
  };

  const retentionRec = asRecord(rec.retention);
  const cohorts: AnalyticsCohort[] = asRecords(retentionRec?.cohorts)
    .filter((item) => typeof item.cohortDate === 'string')
    .map((item) => {
      const d14Raw = asRecord(item.d14);
      const cohort: AnalyticsCohort = {
        cohortDate: asString(item.cohortDate),
        newInstalls: asFiniteNumber(item.newInstalls),
        d1: normalizeRetentionWindow(item.d1),
        d7: normalizeRetentionWindow(item.d7),
        d30: normalizeRetentionWindow(item.d30),
      };
      if (d14Raw) cohort.d14 = normalizeRetentionWindow(d14Raw);
      return cohort;
    });
  const retention: AnalyticsRetention = {
    cohorts,
    d1Rate: asFiniteNumber(retentionRec?.d1Rate),
    d7Rate: asFiniteNumber(retentionRec?.d7Rate),
    d30Rate: asFiniteNumber(retentionRec?.d30Rate),
    ...(typeof retentionRec?.d14Rate === 'number'
      ? { d14Rate: asFiniteNumber(retentionRec.d14Rate) }
      : {}),
  };

  const downloads: AnalyticsDownloadRow[] = asRecords(rec.downloads)
    .filter((item) => typeof item.version === 'string' && typeof item.platform === 'string')
    .map((item) => ({
      version: asString(item.version),
      platform: asString(item.platform),
      filename: asString(item.filename),
      count: asFiniteNumber(item.count),
      web: asFiniteNumber(item.web),
      app: asFiniteNumber(item.app),
      lastDownloadedAt: asString(item.lastDownloadedAt),
    }));

  const checks: AnalyticsCheckRow[] = asRecords(rec.checks)
    .filter((item) => typeof item.version === 'string' && typeof item.platform === 'string')
    .map((item) => ({
      version: asString(item.version),
      platform: asString(item.platform),
      count: asFiniteNumber(item.count),
    }));

  const telemetryRec = asRecord(rec.telemetry);
  const telemetry = {
    installsKnown: asFiniteNumber(telemetryRec?.installsKnown),
    lastHeartbeatAt:
      typeof telemetryRec?.lastHeartbeatAt === 'string' ? telemetryRec.lastHeartbeatAt : null,
  };

  return {
    product: asString(rec.product, product),
    generatedAt: asString(rec.generatedAt),
    days: asFiniteNumber(rec.days) > 0 ? asFiniteNumber(rec.days) : days,
    latestVersions,
    sampleNote: asString(rec.sampleNote, ANALYTICS_SAMPLE_NOTE),
    totals,
    daily,
    platforms,
    segments: { archs, osVersions, locales },
    versionDistribution,
    adoption,
    stale,
    updateEvents,
    updateFrequency,
    releaseAdoption,
    updateFunnel,
    retention,
    downloads,
    checks,
    telemetry,
  };
}

export async function getAnalytics(
  product: string,
  days: number = 30,
): Promise<AnalyticsResponse> {
  const data = await request<unknown>(
    `/products/${encodeURIComponent(product)}/analytics?days=${encodeURIComponent(String(days))}`,
  );
  return resolveAnalytics(data, product, days);
}

export async function getStorage(product: string): Promise<StorageResponse> {
  return request<StorageResponse>(`/products/${encodeURIComponent(product)}/storage`);
}

export async function deleteRelease(
  product: string,
  platform: string,
  version: string,
): Promise<DeleteReleaseResponse> {
  const path =
    `/products/${encodeURIComponent(product)}/releases/` +
    `${encodeURIComponent(platform)}/${encodeURIComponent(version)}`;
  return request<DeleteReleaseResponse>(path, { method: 'DELETE' });
}

export async function getRetention(product: string): Promise<RetentionSettings> {
  const data = await request<unknown>(`/products/${encodeURIComponent(product)}/retention`);
  return resolveRetention(data);
}

export async function updateRetention(
  product: string,
  input: RetentionInput,
): Promise<RetentionSettings> {
  const data = await request<unknown>(`/products/${encodeURIComponent(product)}/retention`, {
    method: 'PUT',
    json: input,
  });
  return resolveRetention(data);
}

export async function runCleanup(product: string, dryRun: boolean): Promise<CleanupResult> {
  const data = await request<unknown>(`/products/${encodeURIComponent(product)}/cleanup`, {
    method: 'POST',
    json: { dryRun },
  });
  return resolveCleanupResult(data, dryRun);
}

export async function sweepFiles(product: string, dryRun: boolean): Promise<SweepResult> {
  const data = await request<unknown>(`/products/${encodeURIComponent(product)}/sweep`, {
    method: 'POST',
    json: { dryRun },
  });
  return resolveSweepResult(data, dryRun);
}

/**
 * Upload an installer package and publish it. Uses XMLHttpRequest so upload
 * progress can be reported (fetch upload progress is not broadly available).
 */
export function publishRelease(
  product: string,
  input: PublishInput,
  onProgress?: (percent: number | null) => void,
): Promise<PublishResponse> {
  return new Promise<PublishResponse>((resolve, reject) => {
    const form = new FormData();
    const add = (key: string, value: string | undefined) => {
      if (value !== undefined) form.append(key, value);
    };

    add('platform', input.platform);
    add('channel', input.channel);
    add('version', input.version.trim());
    if (input.versionCode !== undefined && input.versionCode.trim() !== '') {
      add('versionCode', input.versionCode.trim());
    }
    add('arch', input.arch);
    form.append('file', input.file, input.file.name);
    form.append('notes', input.notes);
    form.append('mandatory', input.mandatory ? 'true' : 'false');
    if (input.minSupportedVersion && input.minSupportedVersion.trim() !== '') {
      add('minSupportedVersion', input.minSupportedVersion.trim());
    }
    if (input.releasePageURL && input.releasePageURL.trim() !== '') {
      add('releasePageURL', input.releasePageURL.trim());
    }
    if (input.displayName && input.displayName.trim() !== '') {
      add('displayName', input.displayName.trim());
    }
    form.append('allowReplace', input.allowReplace ? 'true' : 'false');

    const xhr = new XMLHttpRequest();
    let settled = false;

    const fail = (err: ApiError) => {
      if (settled) return;
      settled = true;
      reject(err);
    };
    const succeed = (value: PublishResponse) => {
      if (settled) return;
      settled = true;
      resolve(value);
    };

    xhr.open('POST', `${API_BASE}/products/${encodeURIComponent(product)}/publish`);
    xhr.upload.addEventListener('progress', (event) => {
      if (!onProgress) return;
      if (event.lengthComputable && event.total > 0) {
        onProgress(Math.min(100, Math.max(0, Math.round((event.loaded / event.total) * 100))));
      } else {
        onProgress(null);
      }
    });
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        onProgress?.(100);
        let parsed: PublishResponse = {};
        if (xhr.responseText) {
          try {
            parsed = JSON.parse(xhr.responseText) as PublishResponse;
          } catch {
            /* an empty/odd body is fine; the caller refreshes the list */
          }
        }
        succeed(parsed);
        return;
      }
      if (xhr.status === 401) notifyUnauthorized();
      if (xhr.status === 0) {
        fail(new ApiError(0, 'network_error', '网络连接失败'));
        return;
      }
      fail(errorFromText(xhr.status, xhr.responseText || ''));
    };
    xhr.onerror = () => fail(new ApiError(0, 'network_error', '网络连接失败'));
    xhr.onabort = () => fail(new ApiError(0, 'aborted', '上传已取消'));
    xhr.ontimeout = () => fail(new ApiError(0, 'timeout', '上传超时'));

    try {
      onProgress?.(0);
      xhr.send(form);
    } catch {
      fail(new ApiError(0, 'network_error', '无法发起上传请求'));
    }
  });
}
