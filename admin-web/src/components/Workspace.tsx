import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { getReleases, listProducts, rollbackRelease } from '../api/client';
import { ApiError, describeError } from '../api/errors';
import type { ProductProfile, ProductSummary, Release, SessionInfo } from '../api/types';
import {
  canRotateProductToken,
  defaultSelectionKey,
  platformLabel,
  productSourceOf,
  releaseKey,
  sortReleases,
  versionLabel,
} from '../lib/format';
import type { ThemeMode } from '../lib/theme';
import { compareSemver } from '../lib/validation';
import { AnalyticsView } from './AnalyticsView';
import { BrandMark, IconLayers, IconUpload } from './Icons';
import { Inspector } from './Inspector';
import { CreateProductModal } from './CreateProductModal';
import { ProductModal } from './ProductModal';
import { RollbackModal } from './RollbackModal';
import { Sidebar, type WorkspaceView } from './Sidebar';
import { StorageView } from './StorageView';
import { Titlebar } from './Titlebar';
import type { ToastKind } from './Toast';
import { UploadModal, type PublishedInfo } from './UploadModal';
import { VersionList } from './VersionList';

const EMPTY_RELEASES: Release[] = [];

interface RollbackState {
  release: Release;
  targetVersion: string;
  isRollback: boolean;
}

interface WorkspaceProps {
  theme: ThemeMode;
  onThemeChange: (mode: ThemeMode) => void;
  session: SessionInfo | null;
  onLogout: () => void;
  loggingOut: boolean;
  showToast: (message: string, kind?: ToastKind) => void;
}

export function Workspace({
  theme,
  onThemeChange,
  session,
  onLogout,
  loggingOut,
  showToast,
}: WorkspaceProps) {
  const [products, setProducts] = useState<ProductSummary[] | null>(null);
  const [productId, setProductId] = useState<string | null>(null);
  const [profile, setProfile] = useState<ProductProfile | null>(null);
  const [releases, setReleases] = useState<Release[] | null>(null);
  const [selectedKey, setSelectedKey] = useState<string | null>(null);
  const [status, setStatus] = useState<'loading' | 'ready' | 'error'>('loading');
  const [loadError, setLoadError] = useState<string | null>(null);
  const [modal, setModal] = useState<'upload' | 'product' | 'create-product' | null>(null);
  const [view, setView] = useState<WorkspaceView>('releases');
  const [rollback, setRollback] = useState<RollbackState | null>(null);
  const [focusNotesToken, setFocusNotesToken] = useState(0);
  const seqRef = useRef(0);
  const productIdRef = useRef<string | null>(null);
  productIdRef.current = productId;

  const loadAll = useCallback(async (preferredProduct?: string) => {
    const seq = ++seqRef.current;
    setStatus('loading');
    setLoadError(null);
    try {
      const { products: list } = await listProducts();
      if (seq !== seqRef.current) return;
      setProducts(list);
      if (list.length === 0) {
        setProductId(null);
        setProfile(null);
        setReleases([]);
        setSelectedKey(null);
        setStatus('ready');
        return;
      }
      const pid =
        preferredProduct && list.some((item) => item.product === preferredProduct)
          ? preferredProduct
          : list[0].product;
      setProductId(pid);
      setProfile(null);
      setReleases(null);
      setSelectedKey(null);
      const detail = await getReleases(pid);
      if (seq !== seqRef.current) return;
      setProfile(detail.profile);
      setReleases(detail.releases);
      setSelectedKey(defaultSelectionKey(sortReleases(detail.releases)));
      setStatus('ready');
    } catch (err) {
      if (seq !== seqRef.current) return;
      setStatus('error');
      setLoadError(describeError(err));
    }
  }, []);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const switchProduct = async (pid: string) => {
    if (pid === productIdRef.current) return;
    const seq = ++seqRef.current;
    setProductId(pid);
    setProfile(null);
    setReleases(null);
    setSelectedKey(null);
    setFocusNotesToken(0);
    setStatus('loading');
    setLoadError(null);
    try {
      const detail = await getReleases(pid);
      if (seq !== seqRef.current) return;
      setProfile(detail.profile);
      setReleases(detail.releases);
      setSelectedKey(defaultSelectionKey(sortReleases(detail.releases)));
      setStatus('ready');
    } catch (err) {
      if (seq !== seqRef.current) return;
      setStatus('error');
      setLoadError(describeError(err));
    }
  };

  const refresh = useCallback(
    async (opts: { select?: string; productId?: string } = {}) => {
      const pid = opts.productId ?? productIdRef.current;
      if (!pid) return;
      const seq = ++seqRef.current;
      try {
        const [productsRes, detail] = await Promise.all([listProducts(), getReleases(pid)]);
        if (seq !== seqRef.current) return;
        setProducts(productsRes.products);
        setProfile(detail.profile);
        setReleases(detail.releases);
        setSelectedKey((prev) => {
          if (opts.select && detail.releases.some((r) => releaseKey(r) === opts.select)) {
            return opts.select;
          }
          if (prev && detail.releases.some((r) => releaseKey(r) === prev)) return prev;
          return defaultSelectionKey(sortReleases(detail.releases));
        });
        setStatus('ready');
        setLoadError(null);
      } catch (err) {
        if (seq !== seqRef.current) return;
        if (err instanceof ApiError && err.status === 401) return;
        showToast(describeError(err), 'error');
      }
    },
    [showToast],
  );

  const currentSummary = products?.find((item) => item.product === productId) ?? null;
  const activeSummary = currentSummary ?? products?.[0] ?? null;
  const activeProductId = activeSummary?.product ?? productId ?? '';
  const displayProfile = profile ?? activeSummary?.profile ?? null;
  const currentReleases = releases ?? EMPTY_RELEASES;

  const selectedRelease = useMemo(
    () => currentReleases.find((release) => releaseKey(release) === selectedKey) ?? null,
    [currentReleases, selectedKey],
  );
  const platformCount = useMemo(
    () => new Set(currentReleases.map((release) => release.platform)).size,
    [currentReleases],
  );

  const rollbackTargetFor = (release: Release): string | null => {
    const others = currentReleases.filter(
      (item) =>
        item.platform === release.platform &&
        item.channel === release.channel &&
        item.version !== release.version,
    );
    if (others.length === 0) return null;
    const lower = others
      .filter((item) => compareSemver(item.version, release.version) < 0)
      .sort((a, b) => compareSemver(b.version, a.version));
    if (lower.length > 0) return lower[0].version;
    const sorted = [...others].sort((a, b) => compareSemver(b.version, a.version));
    return sorted[0].version;
  };

  const handleSelect = (key: string) => {
    setSelectedKey(key);
    setFocusNotesToken(0);
  };

  const handleEdit = (key: string) => {
    setSelectedKey(key);
    setFocusNotesToken((token) => token + 1);
  };

  const handleReleaseSaved = async (updated: Release) => {
    await refresh();
    if (updated.channel === 'stable') {
      showToast(`已保存 ${versionLabel(updated.version)} 的更改，公开页已重新生成`, 'success');
    } else {
      showToast(
        `已保存 ${versionLabel(updated.version)} 的更改（${updated.channel} 通道，不影响公开落地页）`,
        'success',
      );
    }
  };

  const handlePublished = async (info: PublishedInfo) => {
    const key = `${info.platform}/${info.channel}/${info.version}`;
    setView('releases');
    await refresh({ select: key });
    if (info.channel === 'stable') {
      showToast(`已发布 ${versionLabel(info.version)} 到 stable，公开页已更新`, 'success');
    } else {
      showToast(`已发布 ${versionLabel(info.version)} 到 ${info.channel}（不影响公开落地页）`, 'success');
    }
  };

  const handleProductSaved = async () => {
    await refresh();
    setModal(null);
    showToast('产品信息已保存，公开页已重新生成', 'success');
  };

  const handleProductCreated = useCallback(
    async ({ product }: { product: string; profile: ProductProfile }) => {
      setView('releases');
      await loadAll(product);
    },
    [loadAll],
  );

  const requestRollback = (release: Release) => {
    if (release.isLatest) {
      const target = rollbackTargetFor(release);
      if (!target) return;
      setRollback({ release, targetVersion: target, isRollback: true });
    } else {
      setRollback({ release, targetVersion: release.version, isRollback: false });
    }
  };

  const requestSetCurrent = (release: Release) => {
    if (release.isLatest) return;
    setRollback({ release, targetVersion: release.version, isRollback: false });
  };

  const confirmRollback = async () => {
    if (!rollback || !activeProductId) return;
    const { release, targetVersion, isRollback } = rollback;
    await rollbackRelease(activeProductId, {
      platform: release.platform,
      channel: release.channel,
      version: targetVersion,
    });
    await refresh();
    if (release.channel === 'stable') {
      showToast(
        isRollback
          ? `已回滚：公开页当前展示 ${versionLabel(targetVersion)}`
          : `已设为当前版本，公开页已更新（${versionLabel(targetVersion)}）`,
        'success',
      );
    } else {
      showToast(
        isRollback
          ? `已回滚 ${release.channel} 通道到 ${versionLabel(targetVersion)}（不影响公开页）`
          : `已更新 ${release.channel} 通道当前版本为 ${versionLabel(targetVersion)}（不影响公开页）`,
        'success',
      );
    }
  };

  const host =
    typeof window !== 'undefined' && window.location.host ? window.location.host : '本机';

  if (!products) {
    return (
      <div className="desktop">
        <div className="admin-window">
          {status === 'error' ? (
            <div className="workspace-state" role="alert">
              <BrandMark className="state-mark" />
              <h1>无法加载管理数据</h1>
              <p>{loadError ?? '请稍后重试。'}</p>
              <button
                className="btn btn-primary"
                type="button"
                onClick={() => void loadAll(productId ?? undefined)}
              >
                重试
              </button>
            </div>
          ) : (
            <div className="workspace-state" role="status">
              <span className="spinner" aria-hidden="true" />
              <p>正在加载产品与版本…</p>
            </div>
          )}
        </div>
      </div>
    );
  }

  return (
    <div className="desktop">
      <div className="admin-window">
        {products.length === 0 || !activeSummary ? (
          <div className="workspace-state">
            <BrandMark className="state-mark" />
            <h1>尚未配置产品</h1>
            <p>
              服务端还没有可管理的产品。点击「新增产品」生成发布令牌，或在服务端配置 DIST_TOKENS
              后刷新。
            </p>
            <div className="state-actions">
              <button
                className="btn btn-primary"
                type="button"
                onClick={() => setModal('create-product')}
              >
                新增产品
              </button>
              <button className="btn btn-secondary" type="button" onClick={() => void loadAll()}>
                刷新
              </button>
              <button
                className="btn btn-secondary"
                type="button"
                onClick={onLogout}
                disabled={loggingOut}
              >
                退出登录
              </button>
            </div>
          </div>
        ) : (
          <>
            <Titlebar
              products={products}
              product={activeSummary}
              host={host}
              context={
                view === 'storage' ? '存储与清理' : view === 'analytics' ? '数据统计' : '版本与发布'
              }
              onSwitchProduct={(pid) => void switchProduct(pid)}
              onOpenProductModal={() => setModal('product')}
              onOpenCreateProduct={() => setModal('create-product')}
            />
            <div
              className={`shell ${
                view === 'storage' ? 'shell-storage' : view === 'analytics' ? 'shell-analytics' : ''
              }`}
            >
              <Sidebar
                profile={displayProfile}
                productId={activeProductId}
                releaseCount={releases ? releases.length : activeSummary.releaseCount}
                platformCount={platformCount}
                session={session}
                theme={theme}
                view={view}
                loggingOut={loggingOut}
                onThemeChange={onThemeChange}
                onNavigate={setView}
                onLogout={onLogout}
                onOpenUpload={() => setModal('upload')}
                onOpenProduct={() => setModal('product')}
                onOpenCreateProduct={() => setModal('create-product')}
              />

              {view === 'storage' ? (
                <StorageView
                  key={activeProductId}
                  productId={activeProductId}
                  productName={displayProfile?.name || activeProductId}
                  releases={currentReleases}
                  showToast={showToast}
                  onChanged={() => refresh()}
                />
              ) : view === 'analytics' ? (
                <AnalyticsView
                  key={activeProductId}
                  productId={activeProductId}
                  productName={displayProfile?.name || activeProductId}
                  showToast={showToast}
                />
              ) : (
                <>
                  <main className="main">
                    <div className="main-head">
                      <div>
                        <h1>版本</h1>
                        <p>
                          管理 {displayProfile?.name || activeProductId}{' '}
                          的安装包、更新日志与当前生效版本。
                        </p>
                      </div>
                      <button
                        className="btn btn-primary"
                        type="button"
                        onClick={() => setModal('upload')}
                      >
                        <IconUpload />
                        上传新安装包
                      </button>
                    </div>

                    {status === 'error' && releases === null ? (
                      <div className="main-state" role="alert">
                        <h2>无法加载版本</h2>
                        <p>{loadError ?? '请稍后重试。'}</p>
                        <button
                          className="btn btn-primary"
                          type="button"
                          onClick={() => void loadAll(activeProductId)}
                        >
                          重试
                        </button>
                      </div>
                    ) : status === 'loading' && releases === null ? (
                      <div className="main-state" role="status">
                        <span className="spinner" aria-hidden="true" />
                        <p>正在加载 {displayProfile?.name || activeProductId} 的版本…</p>
                      </div>
                    ) : (
                      <VersionList
                        key={activeProductId}
                        releases={currentReleases}
                        selectedKey={selectedKey}
                        onSelect={handleSelect}
                        onEdit={handleEdit}
                        onRequestSetCurrent={requestSetCurrent}
                        onOpenUpload={() => setModal('upload')}
                      />
                    )}
                  </main>

                  {selectedRelease && releases ? (
                    <Inspector
                      key={`${activeProductId}:${releaseKey(selectedRelease)}`}
                      productId={activeProductId}
                      release={selectedRelease}
                      rollbackTarget={
                        selectedRelease.isLatest
                          ? rollbackTargetFor(selectedRelease)
                          : selectedRelease.version
                      }
                      focusNotesToken={focusNotesToken}
                      onSave={handleReleaseSaved}
                      onRequestRollback={requestRollback}
                      showToast={showToast}
                    />
                  ) : (
                    <aside className="inspector inspector-empty" aria-label="版本详情与编辑">
                      <div className="insp-empty">
                        <IconLayers className="insp-empty-icon" />
                        <h2>选择版本</h2>
                        <p>从左侧列表选择一个版本，查看并编辑更新日志、安装包信息与发布设置。</p>
                      </div>
                    </aside>
                  )}
                </>
              )}
            </div>
          </>
        )}

        {modal === 'upload' && activeSummary ? (
          <UploadModal
            productId={activeProductId}
            productName={displayProfile?.name || activeProductId}
            onClose={() => setModal(null)}
            onPublished={handlePublished}
          />
        ) : null}
        {modal === 'product' && displayProfile && activeSummary ? (
          <ProductModal
            productId={activeProductId}
            profile={displayProfile}
            source={productSourceOf(activeSummary)}
            canRotateToken={canRotateProductToken(activeSummary)}
            onClose={() => setModal(null)}
            onSaved={handleProductSaved}
          />
        ) : null}
        {modal === 'create-product' ? (
          <CreateProductModal onClose={() => setModal(null)} onCreated={handleProductCreated} />
        ) : null}
        {rollback ? (
          <RollbackModal
            platformLabel={platformLabel(rollback.release.platform)}
            channel={rollback.release.channel}
            fromVersion={rollback.release.version}
            toVersion={rollback.targetVersion}
            isRollback={rollback.isRollback}
            onClose={() => setRollback(null)}
            onConfirm={confirmRollback}
          />
        ) : null}
      </div>
    </div>
  );
}
