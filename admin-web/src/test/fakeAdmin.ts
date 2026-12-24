import type { ProductProfile, Release, ReleaseAsset } from '../api/types';

export interface FakeProduct {
  product: string;
  profile: ProductProfile;
  releases: Release[];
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

export class FakeAdminServer {
  token: string;
  authenticated: boolean;
  expiresAt = '2026-12-25T08:00:00Z';
  products: Map<string, FakeProduct>;
  calls: FakeCall[] = [];
  nextFailure: FakeFailure | null = null;
  lastPublishForm: FormData | null = null;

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

  async handle(method: string, url: string, body: unknown): Promise<HandleResult> {
    const sub = this.parseSub(url);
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

    if (method === 'POST' && sub === '/login') {
      const payload = readJson(body);
      if (payload.token === this.token) {
        this.authenticated = true;
        return { status: 200, body: { ok: true } };
      }
      return { status: 401, body: { error: 'invalid_token', message: 'invalid admin token' } };
    }
    if (method === 'POST' && sub === '/logout') {
      this.authenticated = false;
      return { status: 204 };
    }
    if (method === 'GET' && sub === '/session') {
      if (!this.authenticated) {
        return { status: 401, body: { error: 'unauthorized', message: 'authentication required' } };
      }
      return { status: 200, body: { authenticated: true, expiresAt: this.expiresAt } };
    }

    if (!this.authenticated) {
      return { status: 401, body: { error: 'unauthorized', message: 'authentication required' } };
    }

    if (method === 'GET' && sub === '/products') {
      return {
        status: 200,
        body: {
          products: [...this.products.values()].map((product) => ({
            product: product.product,
            profile: product.profile,
            releaseCount: product.releases.length,
          })),
        },
      };
    }

    const rawParts = sub.split('/').filter(Boolean);
    const parts = rawParts.map((part) => decodeURIComponent(part));
    if (parts[0] !== 'products' || !parts[1]) {
      return { status: 404, body: { error: 'not_found', message: 'unknown endpoint' } };
    }
    const product = this.products.get(parts[1]);
    if (!product) {
      return { status: 404, body: { error: 'not_found', message: 'unknown product' } };
    }
    const productId = product.product;
    const landingURL = `/p/${productId}/`;

    if (method === 'GET' && parts.length === 3 && parts[2] === 'releases') {
      return {
        status: 200,
        body: { product: productId, profile: product.profile, releases: product.releases },
      };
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
