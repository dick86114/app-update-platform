import { useEffect, useRef, useState } from 'react';
import { patchRelease } from '../api/client';
import { ApiError, describeError } from '../api/errors';
import type { Release, ReleasePatch } from '../api/types';
import { copyText } from '../lib/clipboard';
import {
  archLabel,
  channelBadgeLabel,
  formatBytes,
  formatDate,
  platformLabel,
  versionLabel,
} from '../lib/format';
import {
  validateDisplayName,
  validateFilename,
  validateHttpURL,
  validateMinSupportedVersion,
  validateNotes,
} from '../lib/validation';
import { IconInfo, IconRollback } from './Icons';
import type { ToastKind } from './Toast';

interface EditableAsset {
  arch: string;
  filename: string;
  displayName: string;
}

// PATCH /releases requires an asset rename to keep the existing extension; the
// server compares extensions case-insensitively.
function extensionOf(name: string): string {
  const idx = name.lastIndexOf('.');
  return idx >= 0 ? name.slice(idx).toLowerCase() : '';
}

interface InspectorProps {
  productId: string;
  release: Release;
  rollbackTarget: string | null;
  focusNotesToken: number;
  onSave: (release: Release) => Promise<void>;
  onRequestRollback: (release: Release) => void;
  showToast: (message: string, kind?: ToastKind) => void;
}

export function Inspector({
  productId,
  release,
  rollbackTarget,
  focusNotesToken,
  onSave,
  onRequestRollback,
  showToast,
}: InspectorProps) {
  const [notes, setNotes] = useState(release.notes);
  const [mandatory, setMandatory] = useState(release.mandatory);
  const [minSupportedVersion, setMinSupportedVersion] = useState(release.minSupportedVersion ?? '');
  const [releasePageURL, setReleasePageURL] = useState(release.releasePageURL ?? '');
  const [assets, setAssets] = useState<EditableAsset[]>(() =>
    release.assets.map((a) => ({ arch: a.arch, filename: a.filename, displayName: a.displayName ?? '' })),
  );
  const [assetIndex, setAssetIndex] = useState(0);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const notesRef = useRef<HTMLTextAreaElement>(null);

  useEffect(() => {
    setNotes(release.notes);
    setMandatory(release.mandatory);
    setMinSupportedVersion(release.minSupportedVersion ?? '');
    setReleasePageURL(release.releasePageURL ?? '');
    setAssets(
      release.assets.map((a) => ({ arch: a.arch, filename: a.filename, displayName: a.displayName ?? '' })),
    );
    setAssetIndex(0);
    setErrors({});
    setFormError(null);
  }, [release]);

  useEffect(() => {
    if (focusNotesToken > 0) notesRef.current?.focus();
  }, [focusNotesToken]);

  const safeIndex = Math.min(assetIndex, Math.max(assets.length - 1, 0));
  const asset = assets[safeIndex] ?? null;
  const originalAsset = release.assets[safeIndex] ?? null;

  const assetsChanged = assets.some((a, i) => {
    const orig = release.assets[i];
    if (!orig) return false;
    return (
      a.filename.trim() !== orig.filename || a.displayName.trim() !== (orig.displayName ?? '')
    );
  });

  const dirty =
    notes !== release.notes ||
    mandatory !== release.mandatory ||
    minSupportedVersion.trim() !== (release.minSupportedVersion ?? '') ||
    releasePageURL.trim() !== (release.releasePageURL ?? '') ||
    assetsChanged;

  const clearError = (key: string) => {
    setErrors((prev) => {
      if (!(key in prev)) return prev;
      const next = { ...prev };
      delete next[key];
      return next;
    });
    setFormError(null);
  };

  const updateAsset = (field: 'filename' | 'displayName', value: string) => {
    if (safeIndex < 0) return;
    setAssets((prev) => prev.map((a, i) => (i === safeIndex ? { ...a, [field]: value } : a)));
    clearError(`asset-${safeIndex}-${field}`);
  };

  const validateAll = (): Record<string, string> => {
    const next: Record<string, string> = {};
    const notesErr = validateNotes(notes);
    if (notesErr) next.notes = notesErr;
    const msvErr = validateMinSupportedVersion(minSupportedVersion, release.version);
    if (msvErr) next.minSupportedVersion = msvErr;
    const urlErr = validateHttpURL(releasePageURL, '发布页地址');
    if (urlErr) next.releasePageURL = urlErr;
    assets.forEach((a, i) => {
      const filename = a.filename.trim();
      const original = release.assets[i];
      const originalExt = original ? extensionOf(original.filename) : '';
      const newExt = extensionOf(filename);
      let filenameErr: string | null = null;
      if (filename && originalExt && newExt && newExt !== originalExt) {
        filenameErr = `安装包文件名不能修改扩展名（需保持 ${originalExt}）。`;
      } else {
        filenameErr = validateFilename(release.platform, filename);
      }
      if (filenameErr) {
        next[`asset-${i}-filename`] = filenameErr;
      } else if (assets.some((other, j) => j < i && other.filename.trim() === filename)) {
        next[`asset-${i}-filename`] = '文件名与其他安装包重复。';
      }
      const displayErr = validateDisplayName(a.displayName);
      if (displayErr) next[`asset-${i}-displayName`] = displayErr;
    });
    return next;
  };

  const handleSave = async () => {
    if (saving || !dirty) return;
    const nextErrors = validateAll();
    if (Object.keys(nextErrors).length > 0) {
      setErrors(nextErrors);
      setFormError('请先修正表单中的错误。');
      return;
    }

    const patch: ReleasePatch = {};
    if (notes !== release.notes) patch.notes = notes;
    if (mandatory !== release.mandatory) patch.mandatory = mandatory;
    if (minSupportedVersion.trim() !== (release.minSupportedVersion ?? '')) {
      patch.minSupportedVersion = minSupportedVersion.trim();
    }
    if (releasePageURL.trim() !== (release.releasePageURL ?? '')) {
      patch.releasePageURL = releasePageURL.trim();
    }
    if (assetsChanged) {
      patch.assets = assets.map((a) => ({
        arch: a.arch,
        filename: a.filename.trim(),
        displayName: a.displayName.trim(),
      }));
    }
    if (Object.keys(patch).length === 0) return;

    setSaving(true);
    setFormError(null);
    setErrors({});
    try {
      const result = await patchRelease(
        productId,
        release.platform,
        release.channel,
        release.version,
        patch,
      );
      const fallback: Release = {
        ...release,
        notes: patch.notes ?? release.notes,
        mandatory: patch.mandatory ?? release.mandatory,
        minSupportedVersion:
          patch.minSupportedVersion !== undefined
            ? patch.minSupportedVersion === ''
              ? null
              : patch.minSupportedVersion
            : release.minSupportedVersion,
        releasePageURL: patch.releasePageURL ?? release.releasePageURL,
        assets: patch.assets
          ? release.assets.map((a, i) => ({
              ...a,
              filename: patch.assets?.[i]?.filename ?? a.filename,
              displayName: patch.assets?.[i]?.displayName || undefined,
            }))
          : release.assets,
      };
      await onSave(result.release ? { ...fallback, ...result.release } : fallback);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) return;
      setFormError(describeError(err));
    } finally {
      setSaving(false);
    }
  };

  const handleCopyHash = async () => {
    if (!originalAsset) return;
    const ok = await copyText(originalAsset.sha256);
    showToast(ok ? '已复制 SHA-256' : '复制失败，请手动选择复制', ok ? 'success' : 'error');
  };

  const isNonStable = release.channel !== 'stable';
  const canRollback = !release.isLatest || rollbackTarget !== null;
  const publicNote = isNonStable
    ? `保存后自动重新生成 /p/${productId}/ 公开页；${release.channel} 不会出现在公开页。`
    : `保存后自动重新生成 /p/${productId}/ 公开页。`;

  return (
    <aside className="inspector" aria-label="版本详情与编辑">
      <div className="insp-head">
        <div className="insp-kicker">
          <span className={`badge ${isNonStable ? 'badge-beta' : ''}`}>
            {isNonStable ? channelBadgeLabel(release.channel) : 'stable'}
          </span>
          {release.isLatest ? <span className="badge badge-current">当前 latest</span> : null}
          {release.mandatory ? <span className="badge badge-mandatory">强制更新</span> : null}
        </div>
        <div className="insp-title-row">
          <h2>{versionLabel(release.version)}</h2>
          <span className="insp-platform">{platformLabel(release.platform)}</span>
        </div>
        <p className="insp-meta">
          发布于 {formatDate(release.publishedAt)} · {productId}/{release.platform}/{release.channel}
          {release.versionCode > 0 ? ` · versionCode ${release.versionCode}` : ''}
        </p>
      </div>

      <div className="insp-scroll">
        <div className="field">
          <div className="field-head">
            <label htmlFor="notes-input">更新日志</label>
            <span className="field-hint">{notes.length} 字符</span>
          </div>
          <textarea
            ref={notesRef}
            id="notes-input"
            className="textarea"
            rows={5}
            spellCheck={false}
            value={notes}
            disabled={saving}
            aria-invalid={errors.notes ? true : undefined}
            aria-describedby={errors.notes ? 'notes-error' : 'notes-help'}
            onChange={(event) => {
              setNotes(event.target.value);
              clearError('notes');
            }}
          />
          {errors.notes ? (
            <p id="notes-error" className="field-error" role="alert">
              {errors.notes}
            </p>
          ) : null}
          <small id="notes-help" className="help">
            {publicNote}
          </small>
        </div>

        <div className="field-group">
          <div className="group-row">
            <p className="group-title">发布设置</p>
            <label className="check-inline check-inline-compact" title="客户端将要求用户必须更新到此版本">
              <input
                type="checkbox"
                checked={mandatory}
                disabled={saving}
                onChange={(event) => {
                  setMandatory(event.target.checked);
                  clearError('mandatory');
                }}
              />
              <span>强制更新</span>
            </label>
          </div>
          <div className="settings-row">
            <div className="field">
              <label htmlFor="min-version-input">最低支持版本</label>
              <input
                id="min-version-input"
                className="input mono-input"
                type="text"
                value={minSupportedVersion}
                placeholder="如 6.4.0，可留空"
                disabled={saving}
                aria-invalid={errors.minSupportedVersion ? true : undefined}
                aria-describedby={errors.minSupportedVersion ? 'min-version-error' : undefined}
                onChange={(event) => {
                  setMinSupportedVersion(event.target.value);
                  clearError('minSupportedVersion');
                }}
              />
              {errors.minSupportedVersion ? (
                <p id="min-version-error" className="field-error" role="alert">
                  {errors.minSupportedVersion}
                </p>
              ) : null}
            </div>
            <div className="field">
              <label htmlFor="release-url-input">发布页地址</label>
              <input
                id="release-url-input"
                className="input mono-input"
                type="url"
                value={releasePageURL}
                placeholder="https://…/releases/tag/v6.5.8"
                disabled={saving}
                aria-invalid={errors.releasePageURL ? true : undefined}
                aria-describedby={errors.releasePageURL ? 'release-url-error' : undefined}
                onChange={(event) => {
                  setReleasePageURL(event.target.value);
                  clearError('releasePageURL');
                }}
              />
              {errors.releasePageURL ? (
                <p id="release-url-error" className="field-error" role="alert">
                  {errors.releasePageURL}
                </p>
              ) : null}
            </div>
          </div>
        </div>

        <div className="field-group">
          <p className="group-title">安装包</p>
          {assets.length > 1 ? (
            <div className="field">
              <span className="label-text" id="asset-tabs-label">
                选择安装包
              </span>
              <div className="seg seg-wide" role="group" aria-labelledby="asset-tabs-label">
                {assets.map((item, index) => (
                  <button
                    key={item.arch}
                    type="button"
                    className={`seg-btn ${index === safeIndex ? 'active' : ''}`}
                    aria-pressed={index === safeIndex}
                    disabled={saving}
                    onClick={() => setAssetIndex(index)}
                  >
                    {archLabel(item.arch)}
                  </button>
                ))}
              </div>
            </div>
          ) : null}

          {asset && originalAsset ? (
            <>
              <div className="field">
                <label htmlFor="display-name-input">安装包显示名</label>
                <input
                  id="display-name-input"
                  className="input"
                  type="text"
                  value={asset.displayName}
                  placeholder="例如 macOS · Apple Silicon (arm64)"
                  disabled={saving}
                  aria-invalid={errors[`asset-${safeIndex}-displayName`] ? true : undefined}
                  aria-describedby={
                    errors[`asset-${safeIndex}-displayName`]
                      ? 'display-name-error'
                      : undefined
                  }
                  onChange={(event) => updateAsset('displayName', event.target.value)}
                />
                {errors[`asset-${safeIndex}-displayName`] ? (
                  <p id="display-name-error" className="field-error" role="alert">
                    {errors[`asset-${safeIndex}-displayName`]}
                  </p>
                ) : null}
              </div>

              <div className="field">
                <label htmlFor="filename-input">文件名</label>
                <input
                  id="filename-input"
                  className="input mono-input"
                  type="text"
                  value={asset.filename}
                  disabled={saving}
                  aria-invalid={errors[`asset-${safeIndex}-filename`] ? true : undefined}
                  aria-describedby={
                    errors[`asset-${safeIndex}-filename`] ? 'filename-error' : 'filename-note'
                  }
                  onChange={(event) => updateAsset('filename', event.target.value)}
                />
                {errors[`asset-${safeIndex}-filename`] ? (
                  <p id="filename-error" className="field-error" role="alert">
                    {errors[`asset-${safeIndex}-filename`]}
                  </p>
                ) : null}
                <div className="note-box" id="filename-note">
                  <IconInfo />
                  <span>
                    <strong>旧 URL 兼容：</strong>
                    修改文件名或显示名不会破坏已发出的下载链接，旧地址仍解析到同一文件，新地址随新文件名生效。
                  </span>
                </div>
              </div>

              <dl className="meta-grid">
                <div>
                  <dt>大小</dt>
                  <dd>{formatBytes(originalAsset.size)}</dd>
                </div>
                <div>
                  <dt>架构</dt>
                  <dd>{archLabel(originalAsset.arch)}</dd>
                </div>
              </dl>

              <div className="field">
                <div className="field-head">
                  <span className="label-text">SHA-256</span>
                  <button className="mini-btn" type="button" onClick={handleCopyHash}>
                    复制
                  </button>
                </div>
                <code className="hash">{originalAsset.sha256}</code>
              </div>
            </>
          ) : (
            <p className="help">该版本没有安装包记录。</p>
          )}
        </div>

      </div>

      <div className="insp-footer">
        {formError ? (
          <div className="banner banner-error" role="alert">
            {formError}
          </div>
        ) : null}
        <div className="insp-actions">
          <button
            className="btn btn-primary"
            type="button"
            disabled={saving || !dirty}
            onClick={handleSave}
          >
            {saving ? '正在保存…' : '保存更改'}
          </button>
          <button
            className="btn btn-secondary"
            type="button"
            disabled={saving || !canRollback}
            title={!canRollback ? '该通道没有其他版本可回滚' : undefined}
            onClick={() => onRequestRollback(release)}
          >
            <IconRollback />
            {release.isLatest ? '回滚到上一个版本…' : '设为当前版本（回滚到此版本）…'}
          </button>
        </div>
        <p className={`save-state ${dirty ? 'dirty' : ''}`} role="status">
          {saving ? '正在保存…' : dirty ? '有未保存的更改' : '所有更改已保存'}
        </p>
      </div>
    </aside>
  );
}
