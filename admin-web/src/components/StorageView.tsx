import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  deleteRelease,
  getRetention,
  getStorage,
  runCleanup,
  sweepFiles,
  updateRetention,
} from '../api/client';
import { ApiError, describeError } from '../api/errors';
import type {
  CleanupResult,
  Release,
  RetentionSettings,
  StoragePlatform,
  StorageResponse,
  StorageVersion,
  SweepResult,
} from '../api/types';
import {
  formatBytes,
  formatDate,
  platformLabel,
  versionLabel,
} from '../lib/format';
import { compareSemver, validateKeepDays, validateKeepVersions } from '../lib/validation';
import { CleanupModal } from './CleanupModal';
import { ConfirmModal } from './ConfirmModal';
import {
  IconAndroid,
  IconDatabase,
  IconInfo,
  IconLayers,
  IconMac,
  IconRefresh,
} from './Icons';
import type { ToastKind } from './Toast';

interface StorageViewProps {
  productId: string;
  productName: string;
  releases: Release[];
  showToast: (message: string, kind?: ToastKind) => void;
  onChanged: () => Promise<void> | void;
}

interface DeleteTarget {
  platform: string;
  version: string;
  bytes: number;
}

interface RetentionFieldErrors {
  keepVersions?: string;
  keepDays?: string;
}

function PlatformGlyph({ platform }: { platform: string }) {
  if (platform === 'mac') return <IconMac />;
  if (platform === 'android') return <IconAndroid />;
  return <IconLayers />;
}

function sortPlatforms(platforms: StoragePlatform[]): StoragePlatform[] {
  const order = ['mac', 'android'];
  return [...platforms].sort((a, b) => {
    const ia = order.indexOf(a.platform);
    const ib = order.indexOf(b.platform);
    const rankA = ia === -1 ? order.length : ia;
    const rankB = ib === -1 ? order.length : ib;
    if (rankA !== rankB) return rankA - rankB;
    return a.platform < b.platform ? -1 : a.platform > b.platform ? 1 : 0;
  });
}

function sortVersions(versions: StorageVersion[]): StorageVersion[] {
  return [...versions].sort((a, b) => compareSemver(b.version, a.version));
}

export function StorageView({
  productId,
  productName,
  releases,
  showToast,
  onChanged,
}: StorageViewProps) {
  const [storage, setStorage] = useState<StorageResponse | null>(null);
  const [retention, setRetention] = useState<RetentionSettings | null>(null);
  const [status, setStatus] = useState<'loading' | 'ready' | 'error'>('loading');
  const [loadError, setLoadError] = useState<string | null>(null);

  const [keepVersions, setKeepVersions] = useState('');
  const [keepDays, setKeepDays] = useState('');
  const [autoCleanup, setAutoCleanup] = useState(true);
  const [retentionErrors, setRetentionErrors] = useState<RetentionFieldErrors>({});
  const [retentionError, setRetentionError] = useState<string | null>(null);
  const [savingRetention, setSavingRetention] = useState(false);

  const [deleteTarget, setDeleteTarget] = useState<DeleteTarget | null>(null);
  const [previewing, setPreviewing] = useState<'cleanup' | 'sweep' | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [cleanupOpen, setCleanupOpen] = useState<'cleanup' | 'sweep' | null>(null);
  const [cleanupPreview, setCleanupPreview] = useState<CleanupResult | null>(null);
  const [sweepPreview, setSweepPreview] = useState<SweepResult | null>(null);

  const seqRef = useRef(0);

  const reload = useCallback(
    async (initial = false) => {
      const seq = ++seqRef.current;
      if (initial) {
        setStatus('loading');
        setLoadError(null);
      }
      try {
        const [storageRes, retentionRes] = await Promise.all([
          getStorage(productId),
          getRetention(productId),
        ]);
        if (seq !== seqRef.current) return;
        setStorage(storageRes);
        setRetention(retentionRes);
        setKeepVersions(String(retentionRes.keepVersions));
        setKeepDays(String(retentionRes.keepDays));
        setAutoCleanup(retentionRes.autoCleanup);
        setRetentionErrors({});
        setRetentionError(null);
        setStatus('ready');
        setLoadError(null);
      } catch (err) {
        if (seq !== seqRef.current) return;
        if (err instanceof ApiError && err.status === 401) return;
        const message = describeError(err);
        if (initial) {
          setStatus('error');
          setLoadError(message);
        } else {
          showToast(message, 'error');
        }
      }
    },
    [productId, showToast],
  );

  useEffect(() => {
    void reload(true);
    return () => {
      seqRef.current += 1;
    };
  }, [reload]);

  const refreshStorage = useCallback(async () => {
    const seq = ++seqRef.current;
    try {
      const storageRes = await getStorage(productId);
      if (seq !== seqRef.current) return;
      setStorage(storageRes);
      setLoadError(null);
    } catch (err) {
      if (seq !== seqRef.current) return;
      if (err instanceof ApiError && err.status === 401) return;
      showToast(describeError(err), 'error');
    }
  }, [productId, showToast]);

  const publishedAtMap = useMemo(() => {
    const map = new Map<string, string>();
    for (const release of releases) {
      if (!release.publishedAt) continue;
      const key = `${release.platform}/${release.version}`;
      const existing = map.get(key);
      if (!existing || release.publishedAt > existing) {
        map.set(key, release.publishedAt);
      }
    }
    return map;
  }, [releases]);

  const platforms = useMemo(
    () => (storage ? sortPlatforms(storage.platforms ?? []) : []),
    [storage],
  );
  const versionCount = useMemo(
    () => platforms.reduce((sum, platform) => sum + platform.versions.length, 0),
    [platforms],
  );

  const disk = storage?.disk ?? null;
  const diskPercent =
    disk && disk.totalBytes > 0
      ? Math.min(
          100,
          Math.max(0, Math.round(((disk.totalBytes - disk.freeBytes) / disk.totalBytes) * 100)),
        )
      : null;

  const retentionDirty =
    retention !== null &&
    (keepVersions !== String(retention.keepVersions) ||
      keepDays !== String(retention.keepDays) ||
      autoCleanup !== retention.autoCleanup);

  const clearRetentionError = (field: keyof RetentionFieldErrors) => {
    setRetentionErrors((prev) => {
      if (!(field in prev)) return prev;
      const next = { ...prev };
      delete next[field];
      return next;
    });
    setRetentionError(null);
  };

  const handleSaveRetention = async () => {
    if (!retention || savingRetention) return;
    const nextErrors: RetentionFieldErrors = {};
    const keepVersionsErr = validateKeepVersions(keepVersions);
    if (keepVersionsErr) nextErrors.keepVersions = keepVersionsErr;
    const keepDaysErr = validateKeepDays(keepDays);
    if (keepDaysErr) nextErrors.keepDays = keepDaysErr;
    if (nextErrors.keepVersions || nextErrors.keepDays) {
      setRetentionErrors(nextErrors);
      setRetentionError('请先修正保留策略中的错误。');
      return;
    }
    setSavingRetention(true);
    setRetentionErrors({});
    setRetentionError(null);
    try {
      const saved = await updateRetention(productId, {
        keepVersions: Number(keepVersions.trim()),
        keepDays: Number(keepDays.trim()),
        autoCleanup,
      });
      setRetention(saved);
      setKeepVersions(String(saved.keepVersions));
      setKeepDays(String(saved.keepDays));
      setAutoCleanup(saved.autoCleanup);
      showToast('保留策略已保存', 'success');
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) return;
      const message = describeError(err);
      setRetentionError(message);
      showToast(message, 'error');
    } finally {
      setSavingRetention(false);
    }
  };

  const runPreview = async (mode: 'cleanup' | 'sweep') => {
    if (previewing !== null) return;
    setPreviewing(mode);
    setActionError(null);
    try {
      if (mode === 'cleanup') {
        const result = await runCleanup(productId, true);
        setCleanupPreview(result);
        setCleanupOpen('cleanup');
      } else {
        const result = await sweepFiles(productId, true);
        setSweepPreview(result);
        setCleanupOpen('sweep');
      }
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) return;
      const message = describeError(err);
      setActionError(message);
      showToast(message, 'error');
    } finally {
      setPreviewing(null);
    }
  };

  const handleDeleteConfirm = async () => {
    if (!deleteTarget) return;
    const { platform, version } = deleteTarget;
    const result = await deleteRelease(productId, platform, version);
    showToast(
      `已删除 ${platformLabel(platform)} · ${versionLabel(version)}（释放 ${formatBytes(result.freedBytes)}）`,
      'success',
    );
    await refreshStorage();
    await Promise.resolve(onChanged?.());
  };

  const handleConfirmCleanup = async () => {
    if (cleanupOpen === 'cleanup') {
      const result = await runCleanup(productId, false);
      showToast(
        `已清理 ${result.deleted.length} 个旧版本${
          result.freedBytes > 0 ? `，释放 ${formatBytes(result.freedBytes)}` : ''
        }`,
        'success',
      );
    } else if (cleanupOpen === 'sweep') {
      const result = await sweepFiles(productId, false);
      showToast(
        `已清理 ${result.deleted.length} 个未引用文件${
          result.freedBytes > 0 ? `，释放 ${formatBytes(result.freedBytes)}` : ''
        }`,
        'success',
      );
    }
    await refreshStorage();
    await Promise.resolve(onChanged?.());
  };

  const header = (
    <div className="main-head">
      <div>
        <h1>存储与清理</h1>
        <p>
          查看 {productName} 的磁盘占用、版本存储与保留策略，并手动删除旧版本或清理未引用文件。
        </p>
      </div>
      <button className="btn btn-secondary" type="button" onClick={() => void reload()}>
        <IconRefresh />
        刷新
      </button>
    </div>
  );

  if (status === 'loading') {
    return (
      <main className="main storage-main" aria-label="存储与清理">
        {header}
        <div className="main-state" role="status">
          <span className="spinner" aria-hidden="true" />
          <p>正在加载 {productName} 的存储与保留策略…</p>
        </div>
      </main>
    );
  }

  if (status === 'error' || !storage || !retention) {
    return (
      <main className="main storage-main" aria-label="存储与清理">
        {header}
        <div className="main-state" role="alert">
          <h2>无法加载存储信息</h2>
          <p>{loadError ?? '请稍后重试。'}</p>
          <button className="btn btn-primary" type="button" onClick={() => void reload(true)}>
            重试
          </button>
        </div>
      </main>
    );
  }

  return (
    <main className="main storage-main" aria-label="存储与清理">
      {header}
      <div className="storage-scroll">
        <section className="storage-panel" aria-labelledby="storage-overview-title">
          <div className="storage-section-head">
            <h2 id="storage-overview-title">占用概览</h2>
            <span className="storage-meta">
              {platforms.length} 个平台 · {versionCount} 个版本
            </span>
          </div>
          <div className="stat-grid">
            <div className="stat-card">
              <span className="stat-label">安装包总计</span>
              <strong className="stat-value">{formatBytes(storage.totalBytes)}</strong>
              <span className="stat-sub">
                安装包文件（files/） {formatBytes(storage.filesBytes)}
              </span>
            </div>
            <div className="stat-card">
              <span className="stat-label">磁盘剩余</span>
              <strong className="stat-value">{disk ? formatBytes(disk.freeBytes) : '—'}</strong>
              <span className="stat-sub">
                {disk ? `磁盘总量 ${formatBytes(disk.totalBytes)}` : '服务端未提供磁盘信息'}
              </span>
            </div>
            <div className="stat-card">
              <span className="stat-label">磁盘使用率</span>
              <strong className="stat-value">
                {diskPercent === null ? '—' : `${diskPercent}%`}
              </strong>
              <span className="stat-sub">
                {disk && diskPercent !== null
                  ? `已用 ${formatBytes(disk.totalBytes - disk.freeBytes)}`
                  : '不可用'}
              </span>
            </div>
          </div>
          {disk && diskPercent !== null ? (
            <div
              className="disk-meter"
              role="progressbar"
              aria-label="磁盘使用率"
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={diskPercent}
            >
              <span className="disk-meter-fill" style={{ width: `${diskPercent}%` }} />
            </div>
          ) : null}
          {platforms.length > 0 ? (
            <div className="platform-summary" aria-label="按平台占用">
              {platforms.map((platform) => (
                <span className="platform-stat" key={platform.platform}>
                  <PlatformGlyph platform={platform.platform} />
                  <strong>{platformLabel(platform.platform)}</strong>
                  <span className="mono">{formatBytes(platform.totalBytes)}</span>
                  <span className="platform-count">· {platform.versions.length} 个版本</span>
                </span>
              ))}
            </div>
          ) : null}
        </section>

        <section className="storage-panel" aria-labelledby="storage-versions-title">
          <div className="storage-section-head">
            <h2 id="storage-versions-title">版本存储</h2>
            <span className="storage-meta">共 {versionCount} 个版本</span>
          </div>
          {versionCount === 0 ? (
            <div className="empty-state empty-state-compact storage-empty">
              <span className="empty-icon" aria-hidden="true">
                <IconDatabase />
              </span>
              <h3>暂无安装包存储</h3>
              <p>该产品还没有发布任何安装包版本；上传并发布后，这里会显示版本文件与可删除状态。</p>
            </div>
          ) : (
            platforms.map((platform) => (
              <section
                className="vgroup storage-platform"
                key={platform.platform}
                aria-labelledby={`storage-platform-${platform.platform}`}
              >
                <div className="vgroup-head">
                  <h2 id={`storage-platform-${platform.platform}`}>
                    <PlatformGlyph platform={platform.platform} />
                    {platformLabel(platform.platform)}
                  </h2>
                  <span>
                    {platform.versions.length} 个版本 · {formatBytes(platform.totalBytes)}
                  </span>
                </div>
                <ul className="vlist">
                  {sortVersions(platform.versions).map((item) => {
                    const canDelete = item.deletable && !item.isLatestAnyChannel;
                    const publishedAt =
                      item.publishedAt ??
                      publishedAtMap.get(`${platform.platform}/${item.version}`) ??
                      '';
                    const lockReason = item.isLatestAnyChannel
                      ? '当前 latest 版本不可删除'
                      : !item.deletable
                        ? '服务端标记为不可删除'
                        : '';
                    return (
                      <li className="storage-row" key={item.version}>
                        <div className="storage-row-main">
                          <span className="v-line">
                            <span className="v-ver">{versionLabel(item.version)}</span>
                            {item.versionCode > 0 ? (
                              <span className="badge">versionCode {item.versionCode}</span>
                            ) : null}
                            {item.isLatestAnyChannel ? (
                              <span className="badge badge-current">当前 latest</span>
                            ) : null}
                            {item.channels.map((channel) => (
                              <span
                                key={channel.channel}
                                className={`badge ${channel.isLatest ? 'badge-current' : ''}`}
                                title={
                                  channel.inHistory
                                    ? '已记录在 history.json'
                                    : '未记录在 history.json'
                                }
                              >
                                {channel.channel}
                                {channel.isLatest ? ' · latest' : ''}
                              </span>
                            ))}
                          </span>
                          <span className="v-sub storage-files">
                            {item.files.length > 0
                              ? item.files
                                  .map(
                                    (file) => `${file.filename}（${formatBytes(file.size)}）`,
                                  )
                                  .join(' · ')
                              : '无安装包文件'}
                          </span>
                          <span className="v-sub">
                            {publishedAt ? `发布于 ${formatDate(publishedAt)}` : '发布时间未知'}
                            {lockReason ? (
                              <span className="storage-lock"> · {lockReason}</span>
                            ) : null}
                          </span>
                        </div>
                        <div className="storage-row-side">
                          <span className="storage-size mono">{formatBytes(item.bytes)}</span>
                          <button
                            className="row-btn danger-row"
                            type="button"
                            aria-label={`删除 ${versionLabel(item.version)}（${platformLabel(platform.platform)}）`}
                            disabled={!canDelete}
                            title={lockReason || undefined}
                            onClick={() =>
                              setDeleteTarget({
                                platform: platform.platform,
                                version: item.version,
                                bytes: item.bytes,
                              })
                            }
                          >
                            删除
                          </button>
                        </div>
                      </li>
                    );
                  })}
                </ul>
              </section>
            ))
          )}
        </section>

        <section className="storage-panel" aria-labelledby="storage-retention-title">
          <div className="storage-section-head">
            <h2 id="storage-retention-title">保留策略</h2>
            <span className="storage-meta">
              {retention.updatedAt
                ? `上次保存 ${formatDate(retention.updatedAt)}`
                : '默认保留最近 5 个版本，自动清理开启'}
            </span>
          </div>
          <div className="retention-form">
            <label className="check-row">
              <input
                type="checkbox"
                checked={autoCleanup}
                disabled={savingRetention}
                aria-describedby="retention-auto-help"
                onChange={(event) => {
                  setAutoCleanup(event.target.checked);
                  setRetentionError(null);
                }}
              />
              <span>
                <strong>自动清理旧版本</strong>
                <small id="retention-auto-help">
                  服务启动时与每次发布后自动按下方保留策略清理；不会删除任意通道的 latest。
                </small>
              </span>
            </label>
            <div className="retention-grid">
              <div className="field">
                <label htmlFor="retention-keep-versions">保留最近 N 个版本</label>
                <input
                  id="retention-keep-versions"
                  className="input mono-input"
                  type="text"
                  inputMode="numeric"
                  value={keepVersions}
                  placeholder="1–100"
                  disabled={savingRetention}
                  aria-invalid={retentionErrors.keepVersions ? true : undefined}
                  aria-describedby={
                    retentionErrors.keepVersions
                      ? 'retention-keep-versions-error'
                      : 'retention-keep-versions-help'
                  }
                  onChange={(event) => {
                    setKeepVersions(event.target.value);
                    clearRetentionError('keepVersions');
                  }}
                />
                {retentionErrors.keepVersions ? (
                  <p id="retention-keep-versions-error" className="field-error" role="alert">
                    {retentionErrors.keepVersions}
                  </p>
                ) : (
                  <small id="retention-keep-versions-help" className="help">
                    1–100 的整数，默认 5。
                  </small>
                )}
              </div>
              <div className="field">
                <label htmlFor="retention-keep-days">同时保留最近 D 天内发布的版本</label>
                <input
                  id="retention-keep-days"
                  className="input mono-input"
                  type="text"
                  inputMode="numeric"
                  value={keepDays}
                  placeholder="0–3650"
                  disabled={savingRetention}
                  aria-invalid={retentionErrors.keepDays ? true : undefined}
                  aria-describedby={
                    retentionErrors.keepDays
                      ? 'retention-keep-days-error'
                      : 'retention-keep-days-help'
                  }
                  onChange={(event) => {
                    setKeepDays(event.target.value);
                    clearRetentionError('keepDays');
                  }}
                />
                {retentionErrors.keepDays ? (
                  <p id="retention-keep-days-error" className="field-error" role="alert">
                    {retentionErrors.keepDays}
                  </p>
                ) : (
                  <small id="retention-keep-days-help" className="help">
                    0–3650 的整数（天）；0 表示不启用按时间保留。
                  </small>
                )}
              </div>
            </div>
            <div className="note-box" id="retention-rule-note">
              <IconInfo />
              <span>
                <strong>保留规则（并集）：</strong>最近 N 个版本 ∪ 最近 D 天内发布的版本 ∪ 任意通道
                latest 指向的版本；满足任一条件即保留，其余版本进入清理候选。publishedAt
                缺失或无法解析的版本会保守保留并记入跳过项。
              </span>
            </div>
            {retentionError ? (
              <div className="banner banner-error" role="alert">
                {retentionError}
              </div>
            ) : null}
            <div className="storage-actions">
              <button
                className="btn btn-primary btn-sm"
                type="button"
                disabled={savingRetention}
                onClick={() => void handleSaveRetention()}
              >
                {savingRetention ? '正在保存…' : '保存保留策略'}
              </button>
              {retentionDirty ? (
                <span className="save-state dirty storage-dirty">有未保存的更改</span>
              ) : null}
            </div>
          </div>
        </section>

        <section className="storage-panel" aria-labelledby="storage-cleanup-title">
          <div className="storage-section-head">
            <h2 id="storage-cleanup-title">清理操作</h2>
            <span className="storage-meta">所有清理都会重建 history.json 与公开落地页</span>
          </div>
          <p className="storage-desc">
            预览清理会按上方保留策略列出待删除版本、跳过项与预计释放空间；清理未引用文件会查找没有任何版本清单引用的安装包目录。预览不会修改任何文件。
          </p>
          {actionError ? (
            <div className="banner banner-error" role="alert">
              {actionError}
            </div>
          ) : null}
          <div className="storage-actions">
            <button
              className="btn btn-secondary"
              type="button"
              disabled={previewing !== null}
              onClick={() => void runPreview('cleanup')}
            >
              {previewing === 'cleanup' ? '正在计算…' : '预览清理'}
            </button>
            <button
              className="btn btn-secondary"
              type="button"
              disabled={previewing !== null}
              onClick={() => void runPreview('sweep')}
            >
              {previewing === 'sweep' ? '正在扫描…' : '清理未引用文件'}
            </button>
          </div>
        </section>
      </div>

      {deleteTarget ? (
        <ConfirmModal
          title="删除版本"
          subtitle={`将从 ${productName} 的存储中删除 ${platformLabel(deleteTarget.platform)} · ${versionLabel(deleteTarget.version)}。`}
          confirmLabel={`确认删除 ${versionLabel(deleteTarget.version)}`}
          busyLabel="正在删除…"
          danger
          onClose={() => setDeleteTarget(null)}
          onConfirm={handleDeleteConfirm}
        >
          <p>
            将删除{' '}
            <strong>
              {platformLabel(deleteTarget.platform)} · {versionLabel(deleteTarget.version)}
            </strong>{' '}
            的安装包文件（{formatBytes(deleteTarget.bytes)}）。
          </p>
          <p>
            会同时删除该版本在<strong>所有通道</strong>的版本清单与安装包，并重建历史记录（history.json）与公开落地页；此操作不可撤销。
          </p>
          <small className="help">
            当前 latest 指向的版本不能删除；如该版本为某通道的 latest，请先在「版本与发布」中切换到其他版本。
          </small>
        </ConfirmModal>
      ) : null}
      {cleanupOpen === 'cleanup' && cleanupPreview ? (
        <CleanupModal
          mode="cleanup"
          result={cleanupPreview}
          onClose={() => setCleanupOpen(null)}
          onConfirm={handleConfirmCleanup}
        />
      ) : null}
      {cleanupOpen === 'sweep' && sweepPreview ? (
        <CleanupModal
          mode="sweep"
          result={sweepPreview}
          onClose={() => setCleanupOpen(null)}
          onConfirm={handleConfirmCleanup}
        />
      ) : null}
    </main>
  );
}
