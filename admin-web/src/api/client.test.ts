import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  createProduct,
  deleteIcon,
  deleteRelease,
  getAnalytics,
  getReleases,
  getRetention,
  getSession,
  getStorage,
  listProducts,
  login,
  logout,
  patchRelease,
  publishRelease,
  rollbackRelease,
  rotateProductToken,
  runCleanup,
  setUnauthorizedHandler,
  sweepFiles,
  updateProfile,
  updateRetention,
  uploadIcon,
} from './client';
import { ApiError, describeError } from './errors';
import {
  createSampleAdmin,
  FakeXMLHttpRequest,
  makeRelease,
  sampleAnalytics,
  sampleProfile,
  type FakeAdminServer,
} from '../test/fakeAdmin';

function jsonResponse(status: number, body: unknown): Response {
  const text = body === undefined ? '' : JSON.stringify(body);
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => (text ? JSON.parse(text) : undefined),
    text: async () => text,
  } as unknown as Response;
}

function lastCall(fetchMock: ReturnType<typeof vi.fn>): [string, RequestInit] {
  const calls = fetchMock.mock.calls;
  const call = calls[calls.length - 1];
  return [call[0] as string, (call[1] ?? {}) as RequestInit];
}

function setupPublishXhr(fake: FakeAdminServer): void {
  FakeXMLHttpRequest.server = fake;
  FakeXMLHttpRequest.instances = [];
  FakeXMLHttpRequest.gate = null;
  vi.stubGlobal('XMLHttpRequest', FakeXMLHttpRequest);
}

afterEach(() => {
  setUnauthorizedHandler(null);
  FakeXMLHttpRequest.server = null;
  FakeXMLHttpRequest.gate = null;
});

describe('auth API', () => {
  it('logs in with a JSON token and same-origin credentials', async () => {
    const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) =>
      jsonResponse(200, { ok: true }),
    );
    vi.stubGlobal('fetch', fetchMock);

    await login('secret-token');

    const [url, init] = lastCall(fetchMock);
    expect(url).toBe('/api/v1/admin/login');
    expect(init.method).toBe('POST');
    expect(init.credentials).toBe('same-origin');
    expect(init.headers).toMatchObject({
      Accept: 'application/json',
      'Content-Type': 'application/json',
    });
    expect(JSON.parse(String(init.body))).toEqual({ token: 'secret-token' });
  });

  it('maps login 401 without triggering the global unauthorized handler', async () => {
    const handler = vi.fn();
    setUnauthorizedHandler(handler);
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse(401, { error: 'invalid_token', message: 'bad token' })),
    );

    await expect(login('wrong')).rejects.toMatchObject({
      status: 401,
      code: 'invalid_token',
    });
    expect(handler).not.toHaveBeenCalled();
  });

  it('posts logout and tolerates empty 204 responses', async () => {
    const fetchMock = vi.fn(async () => jsonResponse(204, null));
    vi.stubGlobal('fetch', fetchMock);

    await expect(logout()).resolves.toBeUndefined();
    const [url, init] = lastCall(fetchMock);
    expect(url).toBe('/api/v1/admin/logout');
    expect(init.method).toBe('POST');
  });

  it('reads the session and skips global redirect on 401', async () => {
    const handler = vi.fn();
    setUnauthorizedHandler(handler);
    const fetchMock = vi.fn(async () =>
      jsonResponse(200, { authenticated: true, expiresAt: '2026-12-25T08:00:00Z' }),
    );
    vi.stubGlobal('fetch', fetchMock);

    const session = await getSession();
    expect(session.authenticated).toBe(true);
    expect(session.expiresAt).toBe('2026-12-25T08:00:00Z');
    expect(lastCall(fetchMock)[0]).toBe('/api/v1/admin/session');

    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse(401, { error: 'unauthorized', message: 'login required' })),
    );
    await expect(getSession()).rejects.toMatchObject({ status: 401 });
    expect(handler).not.toHaveBeenCalled();
  });
});

describe('products and releases API', () => {
  it('lists products and encodes product IDs in release URLs', async () => {
    const profile = sampleProfile();
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        jsonResponse(200, { products: [{ product: 'mytoken', profile, releaseCount: 2 }] }),
      )
      .mockResolvedValueOnce(
        jsonResponse(200, {
          product: 'mytoken',
          profile,
          releases: [makeRelease({ platform: 'mac', channel: 'stable', version: '6.5.8' })],
        }),
      );
    vi.stubGlobal('fetch', fetchMock);

    const products = await listProducts();
    expect(products.products).toHaveLength(1);
    expect(lastCall(fetchMock)[0]).toBe('/api/v1/admin/products');
    expect(lastCall(fetchMock)[1].credentials).toBe('same-origin');

    const detail = await getReleases('mytoken');
    expect(detail.releases[0].version).toBe('6.5.8');
    expect(lastCall(fetchMock)[0]).toBe('/api/v1/admin/products/mytoken/releases');

    fetchMock.mockResolvedValueOnce(jsonResponse(200, { product: 'x', profile, releases: [] }));
    await getReleases('my token');
    expect(lastCall(fetchMock)[0]).toBe('/api/v1/admin/products/my%20token/releases');
  });

  it('fires the global unauthorized handler on 401 from an authenticated endpoint', async () => {
    const handler = vi.fn();
    setUnauthorizedHandler(handler);
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse(401, { error: 'unauthorized', message: 'login required' })),
    );

    await expect(listProducts()).rejects.toBeInstanceOf(ApiError);
    expect(handler).toHaveBeenCalledTimes(1);
  });

  it('updates the profile with a JSON PUT and resolves profile/landingURL', async () => {
    const profile = { ...sampleProfile(), name: 'MyToken Pro' };
    const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) =>
      jsonResponse(200, { profile, landingURL: '/p/mytoken/' }),
    );
    vi.stubGlobal('fetch', fetchMock);

    const result = await updateProfile('mytoken', {
      name: 'MyToken Pro',
      tagline: '新的副标题',
      websiteURL: 'https://example.com',
      releasesURL: '',
    });

    const [url, init] = lastCall(fetchMock);
    expect(url).toBe('/api/v1/admin/products/mytoken/profile');
    expect(init.method).toBe('PUT');
    expect(JSON.parse(String(init.body))).toEqual({
      name: 'MyToken Pro',
      tagline: '新的副标题',
      websiteURL: 'https://example.com',
      releasesURL: '',
    });
    expect(result.profile.name).toBe('MyToken Pro');
    expect(result.landingURL).toBe('/p/mytoken/');
  });

  it('uploads an icon as multipart field file and accepts a bare profile response', async () => {
    const profile = { ...sampleProfile(), iconURL: '/p/mytoken/assets/icon-1234567890ab.png' };
    const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) =>
      jsonResponse(200, profile),
    );
    vi.stubGlobal('fetch', fetchMock);
    const file = new File(['png-bytes'], 'icon.png', { type: 'image/png' });

    const result = await uploadIcon('mytoken', file);

    const [url, init] = lastCall(fetchMock);
    expect(url).toBe('/api/v1/admin/products/mytoken/icon');
    expect(init.method).toBe('POST');
    expect(init.body).toBeInstanceOf(FormData);
    const form = init.body as FormData;
    expect((form.get('file') as File).name).toBe('icon.png');
    expect((form.get('file') as File).size).toBe(file.size);
    expect(init.headers).toEqual({ Accept: 'application/json' });
    expect(result.profile.iconURL).toBe(profile.iconURL);
  });

  it('deletes an icon and returns null for 204 responses', async () => {
    const fetchMock = vi.fn(async () => jsonResponse(204, null));
    vi.stubGlobal('fetch', fetchMock);

    await expect(deleteIcon('mytoken')).resolves.toBeNull();
    const [url, init] = lastCall(fetchMock);
    expect(url).toBe('/api/v1/admin/products/mytoken/icon');
    expect(init.method).toBe('DELETE');
  });

  it('patches a release with encoded path segments', async () => {
    const release = makeRelease({
      platform: 'mac',
      channel: 'beta',
      version: '6.5.9-beta.1',
      notes: 'new notes',
    });
    const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) =>
      jsonResponse(200, { release, landingURL: '/p/mytoken/' }),
    );
    vi.stubGlobal('fetch', fetchMock);

    const result = await patchRelease('mytoken', 'mac', 'beta', '6.5.9-beta.1', {
      notes: 'new notes',
      assets: [{ arch: 'arm64', filename: 'MyToken-6.5.9-beta.1-arm64.dmg', displayName: '' }],
    });

    const [url, init] = lastCall(fetchMock);
    expect(url).toBe('/api/v1/admin/products/mytoken/releases/mac/beta/6.5.9-beta.1');
    expect(init.method).toBe('PATCH');
    expect(JSON.parse(String(init.body))).toEqual({
      notes: 'new notes',
      assets: [{ arch: 'arm64', filename: 'MyToken-6.5.9-beta.1-arm64.dmg', displayName: '' }],
    });
    expect(result.release?.notes).toBe('new notes');
    expect(result.landingURL).toBe('/p/mytoken/');
  });

  it('rolls back a release and accepts either {release} or a bare manifest response', async () => {
    const release = makeRelease({ platform: 'mac', channel: 'stable', version: '6.5.6' });
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        jsonResponse(200, { release, landingURL: '/p/mytoken/' }),
      )
      .mockResolvedValueOnce(
        jsonResponse(200, { ...release, publishedAt: '2026-12-23T10:15:00Z', landingURL: '/p/mytoken/' }),
      );
    vi.stubGlobal('fetch', fetchMock);

    const first = await rollbackRelease('mytoken', {
      platform: 'mac',
      channel: 'stable',
      version: '6.5.6',
    });
    expect(first.release?.version).toBe('6.5.6');
    const [url, init] = lastCall(fetchMock);
    expect(url).toBe('/api/v1/admin/products/mytoken/rollback');
    expect(init.method).toBe('POST');
    expect(JSON.parse(String(init.body))).toEqual({
      platform: 'mac',
      channel: 'stable',
      version: '6.5.6',
    });

    const second = await rollbackRelease('mytoken', {
      platform: 'mac',
      channel: 'stable',
      version: '6.5.6',
    });
    expect(second.release?.version).toBe('6.5.6');
    expect(second.landingURL).toBe('/p/mytoken/');
  });
});

describe('product management, storage and cleanup API', () => {
  it('creates a product with JSON and returns the one-time token', async () => {
    const profile = sampleProfile('newapp', 'New App');
    const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) =>
      jsonResponse(201, { product: 'newapp', token: 'ab'.repeat(32), profile }),
    );
    vi.stubGlobal('fetch', fetchMock);

    const result = await createProduct({
      product: 'newapp',
      name: 'New App',
      tagline: 'Tagline',
      websiteURL: 'https://example.com',
      releasesURL: '',
    });

    const [url, init] = lastCall(fetchMock);
    expect(url).toBe('/api/v1/admin/products');
    expect(init.method).toBe('POST');
    expect(JSON.parse(String(init.body))).toEqual({
      product: 'newapp',
      name: 'New App',
      tagline: 'Tagline',
      websiteURL: 'https://example.com',
      releasesURL: '',
    });
    expect(result.product).toBe('newapp');
    expect(result.token).toBe('ab'.repeat(32));
    expect(result.profile.name).toBe('New App');
  });

  it('rejects a malformed create response that omits the token', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse(201, { product: 'newapp', profile: sampleProfile('newapp') })),
    );
    await expect(createProduct({ product: 'newapp', name: 'New App' })).rejects.toMatchObject({
      status: 200,
      code: 'invalid_response',
    });
  });

  it('rotates a publish token with an empty POST and reports missing tokens', async () => {
    const fetchMock = vi.fn(async () => jsonResponse(200, { product: 'demo', token: 'cd'.repeat(32) }));
    vi.stubGlobal('fetch', fetchMock);

    const result = await rotateProductToken('demo');
    const [url, init] = lastCall(fetchMock);
    expect(url).toBe('/api/v1/admin/products/demo/token/rotate');
    expect(init.method).toBe('POST');
    expect(init.body).toBeUndefined();
    expect(result.token).toBe('cd'.repeat(32));

    vi.stubGlobal('fetch', vi.fn(async () => jsonResponse(200, { product: 'demo' })));
    await expect(rotateProductToken('demo')).rejects.toMatchObject({ code: 'invalid_response' });
  });

  it('reads storage, deletes a release and reads/updates retention', async () => {
    const storage = {
      product: 'mytoken',
      totalBytes: 1024,
      filesBytes: 1024,
      disk: { totalBytes: 2048, freeBytes: 1024 },
      platforms: [],
    };
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(200, storage))
      .mockResolvedValueOnce(
        jsonResponse(200, { deleted: true, platform: 'mac', version: '6.5.5', freedBytes: 8400000 }),
      )
      .mockResolvedValueOnce(
        jsonResponse(200, { keepVersions: 5, keepDays: 0, autoCleanup: true }),
      )
      .mockResolvedValueOnce(
        jsonResponse(200, {
          settings: { keepVersions: 10, keepDays: 30, autoCleanup: false, updatedAt: '2026-12-24T12:10:00Z' },
        }),
      );
    vi.stubGlobal('fetch', fetchMock);

    const storageRes = await getStorage('mytoken');
    expect(lastCall(fetchMock)[0]).toBe('/api/v1/admin/products/mytoken/storage');
    expect(storageRes.totalBytes).toBe(1024);

    const del = await deleteRelease('mytoken', 'mac', '6.5.5');
    expect(lastCall(fetchMock)[0]).toBe('/api/v1/admin/products/mytoken/releases/mac/6.5.5');
    expect(lastCall(fetchMock)[1].method).toBe('DELETE');
    expect(del.freedBytes).toBe(8400000);

    const retention = await getRetention('mytoken');
    expect(lastCall(fetchMock)[0]).toBe('/api/v1/admin/products/mytoken/retention');
    expect(retention).toMatchObject({ keepVersions: 5, keepDays: 0, autoCleanup: true });

    const updated = await updateRetention('mytoken', {
      keepVersions: 10,
      keepDays: 30,
      autoCleanup: false,
    });
    const [putUrl, putInit] = lastCall(fetchMock);
    expect(putUrl).toBe('/api/v1/admin/products/mytoken/retention');
    expect(putInit.method).toBe('PUT');
    expect(JSON.parse(String(putInit.body))).toEqual({
      keepVersions: 10,
      keepDays: 30,
      autoCleanup: false,
    });
    expect(updated).toMatchObject({ keepVersions: 10, keepDays: 30, autoCleanup: false });
  });

  it('previews and executes cleanup and sweep with dryRun flags', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        jsonResponse(200, {
          dryRun: true,
          keepVersions: 5,
          keepDays: 0,
          candidates: [
            {
              platform: 'mac',
              version: '6.5.5',
              bytes: 8400000,
              channels: ['stable'],
              reason: 'exceeds_keep_versions',
            },
          ],
          skipped: [{ platform: 'mac', version: '6.5.8', reason: 'referenced_by_latest' }],
          deleted: [],
          freedBytes: 8400000,
        }),
      )
      .mockResolvedValueOnce(
        jsonResponse(200, {
          dryRun: false,
          deleted: [{ platform: 'mac', version: '6.5.5', bytes: 8400000 }],
          freedBytes: 8400000,
        }),
      )
      .mockResolvedValueOnce(
        jsonResponse(200, {
          dryRun: true,
          candidates: [{ platform: 'android', version: '6.4.7', bytes: 12000000 }],
          deleted: [],
          freedBytes: 0,
        }),
      )
      .mockResolvedValueOnce(
        jsonResponse(200, {
          sweep: {
            dryRun: false,
            candidates: [{ platform: 'android', version: '6.4.7', bytes: 12000000 }],
            deleted: [{ platform: 'android', version: '6.4.7', bytes: 12000000 }],
            freedBytes: 12000000,
          },
        }),
      );
    vi.stubGlobal('fetch', fetchMock);

    const preview = await runCleanup('mytoken', true);
    expect(lastCall(fetchMock)[0]).toBe('/api/v1/admin/products/mytoken/cleanup');
    expect(lastCall(fetchMock)[1].method).toBe('POST');
    expect(JSON.parse(String(lastCall(fetchMock)[1].body))).toEqual({ dryRun: true });
    expect(preview.candidates[0].reason).toBe('exceeds_keep_versions');
    expect(preview.skipped[0].reason).toBe('referenced_by_latest');

    const executed = await runCleanup('mytoken', false);
    expect(JSON.parse(String(lastCall(fetchMock)[1].body))).toEqual({ dryRun: false });
    expect(executed.deleted).toHaveLength(1);
    expect(executed.candidates).toEqual([]);
    expect(executed.freedBytes).toBe(8400000);

    const sweepPreview = await sweepFiles('mytoken', true);
    expect(lastCall(fetchMock)[0]).toBe('/api/v1/admin/products/mytoken/sweep');
    expect(JSON.parse(String(lastCall(fetchMock)[1].body))).toEqual({ dryRun: true });
    expect(sweepPreview.candidates[0].bytes).toBe(12000000);

    const sweepExecuted = await sweepFiles('mytoken', false);
    expect(JSON.parse(String(lastCall(fetchMock)[1].body))).toEqual({ dryRun: false });
    expect(sweepExecuted.deleted).toHaveLength(1);
    expect(sweepExecuted.freedBytes).toBe(12000000);
  });
});

describe('analytics API', () => {
  it('fetches analytics with encoded product and days query', async () => {
    const payload = sampleAnalytics('mytoken', 90);
    const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) =>
      jsonResponse(200, payload),
    );
    vi.stubGlobal('fetch', fetchMock);

    const res = await getAnalytics('my-product', 90);
    const [url, init] = lastCall(fetchMock);
    expect(url).toBe('/api/v1/admin/products/my-product/analytics?days=90');
    expect(init.method).toBe('GET');
    expect(init.credentials).toBe('same-origin');
    expect(res.product).toBe('mytoken');
    expect(res.days).toBe(90);
    expect(res.totals.activeInstalls['1d']).toBe(42);
    expect(res.versionDistribution).toHaveLength(6);
    expect(res.retention.cohorts[0].d1.rate).toBe(0.8);
    expect(res.retention.cohorts[0].d14).toEqual({ eligible: 5, retained: 2, rate: 0.4 });
    expect(res.retention.d14Rate).toBe(0.4);
    expect(res.checks.some((row) => row.version === 'unknown')).toBe(true);
    expect(res.telemetry).toEqual({ installsKnown: 160, lastHeartbeatAt: '2026-12-24T11:40:00Z' });
  });

  it('defaults days to 30 and tolerates partial payloads with zero values', async () => {
    const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) =>
      jsonResponse(200, {
        product: 'mytoken',
        generatedAt: '2026-12-24T12:00:00Z',
        days: 30,
        totals: { activeInstalls: { '1d': 3 } },
        retention: {
          cohorts: [
            {
              cohortDate: '2026-12-20',
              newInstalls: 2,
              d1: { eligible: 2, retained: 1, rate: 0.5 },
              d7: null,
            },
          ],
        },
        segments: { locales: [{ locale: 'zh-CN', installs: 2 }] },
        telemetry: { installsKnown: 3, lastHeartbeatAt: null },
      }),
    );
    vi.stubGlobal('fetch', fetchMock);

    const res = await getAnalytics('my-product');
    expect(lastCall(fetchMock)[0]).toBe('/api/v1/admin/products/my-product/analytics?days=30');
    expect(res.product).toBe('mytoken');
    expect(res.generatedAt).toBe('2026-12-24T12:00:00Z');
    expect(res.days).toBe(30);
    expect(res.latestVersions).toEqual({});
    expect(res.sampleNote).toBe(
      '活跃/版本/留存数据仅来自开启匿名使用统计的设备样本；下载与检查为服务端请求计数',
    );
    expect(res.totals.activeInstalls).toEqual({ '1d': 3, '7d': 0, '30d': 0 });
    expect(res.totals.stickinessDauMau).toBe(0);
    expect(res.totals.downloads).toBe(0);
    expect(res.daily).toEqual([]);
    expect(res.platforms).toEqual([]);
    expect(res.segments.archs).toEqual([]);
    expect(res.segments.locales).toEqual([{ locale: 'zh-CN', installs: 2, share: 0 }]);
    expect(res.retention.cohorts[0]).toEqual({
      cohortDate: '2026-12-20',
      newInstalls: 2,
      d1: { eligible: 2, retained: 1, rate: 0.5 },
      d7: { eligible: 0, retained: 0, rate: 0 },
      d30: { eligible: 0, retained: 0, rate: 0 },
    });
    expect(res.retention.d1Rate).toBe(0);
    expect(res.releaseAdoption).toEqual({ p50Hours: null, p75Hours: null, p90Hours: null });
    expect(res.updateFunnel).toEqual({
      checks: 0,
      downloads: 0,
      updatedDevices: 0,
      firstLaunchNewVersion: 0,
    });
    expect(res.telemetry).toEqual({ installsKnown: 3, lastHeartbeatAt: null });
    expect(res.segments.locales[0].share).toBe(0);
  });

  it('keeps optional d14 retention and nullable latency fields when present', async () => {
    const base = sampleAnalytics('mytoken', 30);
    const payload = {
      ...base,
      releaseAdoption: { p50Hours: null, p75Hours: 12.5, p90Hours: 48 },
      retention: {
        cohorts: base.retention.cohorts.map((cohort) => ({
          ...cohort,
          d14: { eligible: 4, retained: 2, rate: 0.5 },
        })),
        d1Rate: 0.75,
        d7Rate: 0.56,
        d14Rate: 0.5,
        d30Rate: 0,
      },
    };
    const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) =>
      jsonResponse(200, payload),
    );
    vi.stubGlobal('fetch', fetchMock);

    const res = await getAnalytics('mytoken', 30);
    expect(res.releaseAdoption).toEqual({ p50Hours: null, p75Hours: 12.5, p90Hours: 48 });
    expect(res.retention.d14Rate).toBe(0.5);
    expect(res.retention.cohorts[0].d14).toEqual({ eligible: 4, retained: 2, rate: 0.5 });
  });

  it('rejects non-object analytics responses and maps analytics error codes', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(200, []))
      .mockResolvedValueOnce(
        jsonResponse(400, { error: 'invalid_days', message: 'days must be 1-365' }),
      );
    vi.stubGlobal('fetch', fetchMock);

    await expect(getAnalytics('mytoken', 30)).rejects.toMatchObject({
      name: 'ApiError',
      code: 'invalid_response',
      status: 200,
    });
    await expect(getAnalytics('mytoken', 3650)).rejects.toMatchObject({
      code: 'invalid_days',
      status: 400,
    });
    expect(describeError(new ApiError(400, 'invalid_days', 'days must be 1-365'))).toBe(
      '统计范围不合法：请选择 7/30/90/180 天（服务端支持 1–365 天）。',
    );
    // Other reachable analytics error codes keep their existing mappings.
    expect(describeError(new ApiError(401, 'unauthorized', 'auth required'))).toContain(
      '登录已失效',
    );
    expect(describeError(new ApiError(404, 'not_found', 'missing'))).toContain('未找到对应资源');
    expect(describeError(new ApiError(405, 'method_not_allowed', 'nope'))).toContain(
      '不支持该操作',
    );
    expect(describeError(new ApiError(404, 'product_not_found', 'missing'))).toContain(
      '未找到对应产品',
    );
    expect(describeError(new ApiError(400, 'invalid_product', 'bad product'))).toContain(
      '产品 ID 不合法',
    );
  });
});

describe('publishRelease XMLHttpRequest', () => {
  it('sends multipart fields, reports progress and resolves the response', async () => {
    const fake = createSampleAdmin();
    fake.authenticated = true;
    setupPublishXhr(fake);
    const progress: Array<number | null> = [];
    const file = new File(['apk-bytes'], 'MyToken-6.5.9-android.apk', {
      type: 'application/vnd.android.package-archive',
    });

    const response = await publishRelease(
      'mytoken',
      {
        platform: 'android',
        channel: 'stable',
        version: '6.5.9',
        versionCode: '6509',
        arch: 'universal',
        file,
        notes: '首次发布',
        mandatory: true,
        releasePageURL: 'https://example.com/releases/v6.5.9',
        displayName: 'Android · 通用 APK',
        allowReplace: true,
      },
      (percent) => progress.push(percent),
    );

    expect(response.landingURL).toBe('/p/mytoken/');
    const form = fake.lastPublishForm;
    expect(form).not.toBeNull();
    expect(form?.get('platform')).toBe('android');
    expect(form?.get('channel')).toBe('stable');
    expect(form?.get('version')).toBe('6.5.9');
    expect(form?.get('versionCode')).toBe('6509');
    expect(form?.get('arch')).toBe('universal');
    expect(form?.get('notes')).toBe('首次发布');
    expect(form?.get('mandatory')).toBe('true');
    expect(form?.get('releasePageURL')).toBe('https://example.com/releases/v6.5.9');
    expect(form?.get('displayName')).toBe('Android · 通用 APK');
    expect(form?.get('allowReplace')).toBe('true');
    const uploaded = form?.get('file') as File;
    expect(uploaded.name).toBe('MyToken-6.5.9-android.apk');
    expect(uploaded.size).toBe(file.size);
    expect(progress[0]).toBe(0);
    expect(progress).toContain(50);
    expect(progress[progress.length - 1]).toBe(100);
  });

  it('omits versionCode for macOS and defaults optional booleans to false', async () => {
    const fake = createSampleAdmin();
    fake.authenticated = true;
    setupPublishXhr(fake);
    const file = new File(['dmg-bytes'], 'MyToken-6.5.10-arm64.dmg');
    await publishRelease('mytoken', {
      platform: 'mac',
      channel: 'beta',
      version: ' 6.5.10 ',
      arch: 'arm64',
      file,
      notes: '',
    });

    const form = fake.lastPublishForm;
    expect(form?.get('version')).toBe('6.5.10');
    expect(form?.has('versionCode')).toBe(false);
    expect(form?.get('mandatory')).toBe('false');
    expect(form?.get('allowReplace')).toBe('false');
    expect(form?.has('releasePageURL')).toBe(false);
    expect(form?.has('displayName')).toBe(false);
  });

  it('maps a 409 version_conflict error and keeps the upload form intact', async () => {
    const fake = createSampleAdmin();
    fake.authenticated = true;
    setupPublishXhr(fake);
    const file = new File(['dmg'], 'MyToken-6.5.8-arm64.dmg');
    let caught: unknown = null;
    try {
      await publishRelease('mytoken', {
        platform: 'mac',
        channel: 'stable',
        version: '6.5.8',
        arch: 'arm64',
        file,
        notes: 'conflict',
      });
    } catch (err) {
      caught = err;
    }
    expect(caught).toBeInstanceOf(ApiError);
    const apiError = caught as ApiError;
    expect(apiError.status).toBe(409);
    expect(apiError.code).toBe('version_conflict');
    expect(describeError(apiError)).toContain('已存在且内容不同');
  });

  it('triggers the unauthorized handler on publish 401', async () => {
    const fake = createSampleAdmin({ authenticated: false });
    setupPublishXhr(fake);
    const handler = vi.fn();
    setUnauthorizedHandler(handler);
    const file = new File(['dmg'], 'MyToken-6.5.10-arm64.dmg');

    await expect(
      publishRelease('mytoken', {
        platform: 'mac',
        channel: 'stable',
        version: '6.5.10',
        arch: 'arm64',
        file,
        notes: '',
      }),
    ).rejects.toMatchObject({ status: 401, code: 'unauthorized' });
    expect(handler).toHaveBeenCalledTimes(1);
  });

  it('maps network failures to a retryable ApiError', async () => {
    class FailingXHR {
      upload = { addEventListener: () => undefined };
      onerror: ((event: Event) => void) | null = null;
      onload: ((event: Event) => void) | null = null;
      onabort: ((event: Event) => void) | null = null;
      ontimeout: ((event: Event) => void) | null = null;
      open(): void {}
      send(): void {
        window.setTimeout(() => this.onerror?.(new Event('error')), 0);
      }
    }
    vi.stubGlobal('XMLHttpRequest', FailingXHR);
    const file = new File(['dmg'], 'MyToken-6.5.10-arm64.dmg');

    await expect(
      publishRelease('mytoken', {
        platform: 'mac',
        channel: 'stable',
        version: '6.5.10',
        arch: 'arm64',
        file,
        notes: '',
      }),
    ).rejects.toMatchObject({ status: 0, code: 'network_error' });
  });
});

describe('error mapping', () => {
  it('maps network errors and typed server errors to Chinese messages', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => {
        throw new TypeError('Failed to fetch');
      }),
    );
    let networkError: unknown;
    try {
      await listProducts();
    } catch (err) {
      networkError = err;
    }
    expect(networkError).toMatchObject({ status: 0, code: 'network_error' });
    expect(describeError(networkError)).toContain('无法连接服务器');

    expect(
      describeError(new ApiError(429, 'rate_limited', 'too many attempts')),
    ).toContain('尝试次数过多');
    expect(
      describeError(new ApiError(503, 'admin_not_configured', 'not configured')),
    ).toContain('尚未配置管理口令');
    expect(describeError(new ApiError(400, 'invalid_version', 'bad version'))).toContain(
      '版本号格式',
    );
    expect(describeError(new ApiError(400, 'invalid_filename', 'bad filename'))).toContain(
      '文件名不合法',
    );
    expect(
      describeError(
        new ApiError(400, 'invalid_display_name', 'assets[arm64].displayName: exceeds 80 bytes'),
      ),
    ).toContain('安装包显示名不合法');
    expect(describeError(new ApiError(400, 'invalid_icon', 'bad icon'))).toContain('图标不合法');
    expect(describeError(new ApiError(409, 'product_exists', 'exists'))).toContain('已存在');
    expect(describeError(new ApiError(409, 'env_managed_product', 'env'))).toContain(
      'DIST_TOKENS',
    );
    expect(describeError(new ApiError(409, 'version_is_latest', 'latest'))).toContain('latest');
    expect(describeError(new ApiError(409, 'unsafe_path', 'unsafe symlink path'))).toContain(
      '路径不安全',
    );
    expect(describeError(new ApiError(409, 'file_missing', 'source file missing'))).toContain(
      '安装包文件缺失',
    );
    expect(describeError(new ApiError(400, 'invalid_retention', 'bad retention'))).toContain(
      '保留策略',
    );
    expect(describeError(new ApiError(404, 'product_not_found', 'missing'))).toContain(
      '未找到对应产品',
    );
    expect(describeError(new ApiError(400, 'invalid_product', 'bad product'))).toContain(
      '产品 ID 不合法',
    );
    expect(describeError(new ApiError(500, 'internal_error', 'boom'))).toContain('服务端');
    expect(describeError(new ApiError(422, 'weird_error', 'something English'))).toBe(
      '请求失败（HTTP 422 · weird_error）。',
    );
  });
});
