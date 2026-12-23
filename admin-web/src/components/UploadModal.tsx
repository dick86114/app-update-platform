import { useRef, useState, type DragEvent, type KeyboardEvent } from 'react';
import { publishRelease } from '../api/client';
import { ApiError, describeError } from '../api/errors';
import { formatBytes } from '../lib/format';
import {
  validateDisplayName,
  validateHttpURL,
  validateInstallFile,
  validateNotes,
  validateVersion,
  validateVersionCode,
} from '../lib/validation';
import { IconCheck, IconClose, IconUpload } from './Icons';
import { Modal } from './Modal';

export interface PublishedInfo {
  platform: string;
  channel: string;
  version: string;
  landingURL?: string;
}

interface UploadModalProps {
  productId: string;
  productName: string;
  onClose: () => void;
  onPublished: (info: PublishedInfo) => Promise<void>;
}

const PLATFORMS = [
  { value: 'mac', label: 'macOS' },
  { value: 'android', label: 'Android' },
];
const CHANNELS = ['stable', 'beta', 'preview'];

export function UploadModal({ productId, productName, onClose, onPublished }: UploadModalProps) {
  const [platform, setPlatform] = useState('mac');
  const [channel, setChannel] = useState('stable');
  const [version, setVersion] = useState('');
  const [versionCode, setVersionCode] = useState('');
  const [arch, setArch] = useState('arm64');
  const [file, setFile] = useState<File | null>(null);
  const [notes, setNotes] = useState('');
  const [releasePageURL, setReleasePageURL] = useState('');
  const [displayName, setDisplayName] = useState('');
  const [mandatory, setMandatory] = useState(false);
  const [allowReplace, setAllowReplace] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [progress, setProgress] = useState<number | null>(0);
  const [dragOver, setDragOver] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);

  const clearError = (key: string) => {
    setErrors((prev) => {
      if (!(key in prev)) return prev;
      const next = { ...prev };
      delete next[key];
      return next;
    });
    setFormError(null);
  };

  const handlePlatformChange = (next: string) => {
    if (submitting || next === platform) return;
    setPlatform(next);
    setArch(next === 'android' ? 'universal' : 'arm64');
    setErrors((prev) => {
      const nextErrors = { ...prev };
      delete nextErrors.file;
      delete nextErrors.arch;
      delete nextErrors.versionCode;
      if (file) {
        const fileErr = validateInstallFile(next, file);
        if (fileErr) nextErrors.file = fileErr;
      }
      return nextErrors;
    });
    setFormError(null);
  };

  const acceptFile = (candidate: File) => {
    const fileErr = validateInstallFile(platform, candidate);
    if (fileErr) {
      setFile(null);
      setErrors((prev) => ({ ...prev, file: fileErr }));
      return;
    }
    setFile(candidate);
    clearError('file');
  };

  const handleDrop = (event: DragEvent<HTMLDivElement>) => {
    event.preventDefault();
    setDragOver(false);
    if (submitting) return;
    const dropped = event.dataTransfer?.files?.[0];
    if (dropped) acceptFile(dropped);
  };

  const handleDropzoneKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      if (!submitting) fileInputRef.current?.click();
    }
  };

  const validateAll = (): Record<string, string> => {
    const next: Record<string, string> = {};
    const versionErr = validateVersion(version);
    if (versionErr) next.version = versionErr;
    const versionCodeErr = validateVersionCode(versionCode, platform);
    if (versionCodeErr) next.versionCode = versionCodeErr;
    if (platform === 'mac' && arch !== 'arm64' && arch !== 'x86_64') {
      next.arch = 'macOS 需选择 arm64 或 x86_64 架构。';
    }
    if (!file) {
      next.file = '请选择要上传的安装包文件。';
    } else {
      const fileErr = validateInstallFile(platform, file);
      if (fileErr) next.file = fileErr;
    }
    const notesErr = validateNotes(notes);
    if (notesErr) next.notes = notesErr;
    const urlErr = validateHttpURL(releasePageURL, '发布页地址');
    if (urlErr) next.releasePageURL = urlErr;
    const displayErr = validateDisplayName(displayName);
    if (displayErr) next.displayName = displayErr;
    return next;
  };

  const handleSubmit = async () => {
    if (submitting) return;
    const nextErrors = validateAll();
    if (Object.keys(nextErrors).length > 0) {
      setErrors(nextErrors);
      setFormError(null);
      return;
    }
    if (!file) return;

    setSubmitting(true);
    setErrors({});
    setFormError(null);
    setProgress(0);
    try {
      const response = await publishRelease(
        productId,
        {
          platform,
          channel,
          version: version.trim(),
          versionCode: platform === 'android' ? versionCode.trim() : undefined,
          arch,
          file,
          notes,
          mandatory,
          releasePageURL: releasePageURL.trim(),
          displayName: displayName.trim(),
          allowReplace,
        },
        (percent) => setProgress(percent),
      );
      await onPublished({
        platform,
        channel,
        version: version.trim(),
        landingURL: response.landingURL,
      });
      onClose();
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) return;
      setFormError(describeError(err));
      setSubmitting(false);
      setProgress(null);
    }
  };

  const fileAccept = platform === 'android' ? '.apk' : '.dmg,.zip';
  const footNote =
    channel === 'stable'
      ? 'stable 版本会立即更新当前版本与公开落地页。'
      : `${channel} 版本不会更新公开落地页。`;
  const progressText =
    progress === null
      ? '正在上传…'
      : progress < 100
        ? `正在上传 ${progress}%…`
        : '上传完成，正在写入版本清单…';

  return (
    <Modal
      onClose={onClose}
      labelledBy="upload-title"
      variant="sheet"
      busy={submitting}
      initialFocusSelector="#up-version"
    >
      <header className="sheet-head">
        <div>
          <h2 id="upload-title">上传新安装包</h2>
          <p>为 {productName} 创建版本记录并发布。文件会流式写入并计算 SHA-256，写入版本清单。</p>
        </div>
        <button
          className="icon-btn"
          type="button"
          aria-label="关闭上传窗口"
          disabled={submitting}
          onClick={onClose}
        >
          <IconClose />
        </button>
      </header>

      <div className="sheet-body">
        <div className="form-grid">
          <div className="field">
            <span className="label-text" id="up-platform-label">
              平台
            </span>
            <div className="seg seg-wide" role="group" aria-labelledby="up-platform-label">
              {PLATFORMS.map((item) => (
                <button
                  key={item.value}
                  className={`seg-btn ${platform === item.value ? 'active' : ''}`}
                  type="button"
                  aria-pressed={platform === item.value}
                  disabled={submitting}
                  onClick={() => handlePlatformChange(item.value)}
                >
                  {item.label}
                </button>
              ))}
            </div>
          </div>
          <div className="field">
            <span className="label-text" id="up-channel-label">
              通道
            </span>
            <div className="seg seg-wide" role="group" aria-labelledby="up-channel-label">
              {CHANNELS.map((item) => (
                <button
                  key={item}
                  className={`seg-btn ${channel === item ? 'active' : ''}`}
                  type="button"
                  aria-pressed={channel === item}
                  disabled={submitting}
                  onClick={() => {
                    setChannel(item);
                    setFormError(null);
                  }}
                >
                  {item}
                </button>
              ))}
            </div>
          </div>
          <div className="field">
            <label htmlFor="up-version">版本号</label>
            <input
              id="up-version"
              className="input mono-input"
              type="text"
              value={version}
              placeholder="例如 6.5.9 或 6.5.9-beta.1"
              disabled={submitting}
              aria-invalid={errors.version ? true : undefined}
              aria-describedby={errors.version ? 'up-version-error' : 'up-version-help'}
              onChange={(event) => {
                setVersion(event.target.value);
                clearError('version');
              }}
            />
            {errors.version ? (
              <p id="up-version-error" className="field-error" role="alert">
                {errors.version}
              </p>
            ) : (
              <small id="up-version-help" className="help">
                semver，例如 6.5.9 或 6.5.9-beta.1
              </small>
            )}
          </div>
          {platform === 'android' ? (
            <div className="field">
              <label htmlFor="up-version-code">versionCode</label>
              <input
                id="up-version-code"
                className="input mono-input"
                type="text"
                inputMode="numeric"
                value={versionCode}
                placeholder="例如 6509"
                disabled={submitting}
                aria-invalid={errors.versionCode ? true : undefined}
                aria-describedby={errors.versionCode ? 'up-version-code-error' : 'up-version-code-help'}
                onChange={(event) => {
                  setVersionCode(event.target.value);
                  clearError('versionCode');
                }}
              />
              {errors.versionCode ? (
                <p id="up-version-code-error" className="field-error" role="alert">
                  {errors.versionCode}
                </p>
              ) : (
                <small id="up-version-code-help" className="help">
                  Android 必填，正整数。
                </small>
              )}
            </div>
          ) : null}
          <div className={`field ${platform === 'android' ? 'field-span' : ''}`}>
            <label htmlFor="up-arch">架构</label>
            <select
              id="up-arch"
              className="input"
              value={arch}
              disabled={submitting || platform === 'android'}
              aria-invalid={errors.arch ? true : undefined}
              aria-describedby={errors.arch ? 'up-arch-error' : 'up-arch-help'}
              onChange={(event) => {
                setArch(event.target.value);
                clearError('arch');
              }}
            >
              {platform === 'android' ? (
                <option value="universal">universal（通用 APK）</option>
              ) : (
                <>
                  <option value="arm64">arm64（Apple Silicon）</option>
                  <option value="x86_64">x86_64（Intel）</option>
                </>
              )}
            </select>
            {errors.arch ? (
              <p id="up-arch-error" className="field-error" role="alert">
                {errors.arch}
              </p>
            ) : (
              <small id="up-arch-help" className="help">
                {platform === 'android'
                  ? 'Android 为通用 APK（universal），需填写 versionCode。'
                  : 'macOS 需选择 arm64 或 x86_64。'}
              </small>
            )}
          </div>
        </div>

        <div
          className={`dropzone ${dragOver ? 'dragover' : ''} ${errors.file ? 'has-error' : ''}`}
          role="button"
          tabIndex={0}
          aria-label="选择或拖拽安装包文件"
          aria-describedby={errors.file ? 'up-file-error' : 'up-file-help'}
          onClick={() => {
            if (!submitting) fileInputRef.current?.click();
          }}
          onKeyDown={handleDropzoneKeyDown}
          onDragOver={(event) => {
            event.preventDefault();
            if (!submitting) setDragOver(true);
          }}
          onDragLeave={() => setDragOver(false)}
          onDrop={handleDrop}
        >
          <span className="dz-icon" aria-hidden="true">
            <IconUpload />
          </span>
          <div className="dz-text">
            {file ? (
              <>
                <strong>{file.name}</strong>
                <span>
                  {formatBytes(file.size)} · {errors.file ? '文件不符合要求' : '已选择，待上传发布'}
                </span>
              </>
            ) : (
              <>
                <strong>拖拽安装包到此处，或点击选择文件</strong>
                <span>{platform === 'android' ? '.apk' : '.dmg / .zip'}，单文件上限 512 MB</span>
              </>
            )}
          </div>
          {file && !errors.file ? (
            <span className="dz-check" aria-hidden="true">
              <IconCheck />
            </span>
          ) : null}
        </div>
        <input
          ref={fileInputRef}
          type="file"
          className="visually-hidden"
          tabIndex={-1}
          aria-label="选择安装包文件"
          accept={fileAccept}
          onChange={(event) => {
            const selected = event.target.files?.[0];
            if (selected) acceptFile(selected);
            event.target.value = '';
          }}
        />
        {errors.file ? (
          <p id="up-file-error" className="field-error drop-help" role="alert">
            {errors.file}
          </p>
        ) : (
          <small id="up-file-help" className="help drop-help">
            拖拽 {platform === 'android' ? '.apk' : '.dmg / .zip'} 到此处，或点击更换文件；单文件上限 512 MB。
          </small>
        )}

        {submitting ? (
          <>
            <div
              className="progress"
              role="progressbar"
              aria-label="上传进度"
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={progress === null ? undefined : progress}
              aria-valuetext={progress === null ? '上传中' : `${progress}%`}
            >
              <span
                className={`progress-bar ${progress === null ? 'indeterminate' : ''}`}
                style={progress === null ? undefined : { width: `${progress}%` }}
              />
            </div>
            <small className="help upload-status" role="status">
              {progressText}
            </small>
          </>
        ) : null}

        <div className="field">
          <div className="field-head">
            <label htmlFor="up-notes">更新说明</label>
            <span className="field-hint">{notes.length} 字符</span>
          </div>
          <textarea
            id="up-notes"
            className="textarea"
            rows={4}
            spellCheck={false}
            value={notes}
            placeholder="新功能、修复与升级说明（纯文本，保留换行）"
            disabled={submitting}
            aria-invalid={errors.notes ? true : undefined}
            aria-describedby={errors.notes ? 'up-notes-error' : undefined}
            onChange={(event) => {
              setNotes(event.target.value);
              clearError('notes');
            }}
          />
          {errors.notes ? (
            <p id="up-notes-error" className="field-error" role="alert">
              {errors.notes}
            </p>
          ) : null}
        </div>

        <div className="form-grid">
          <div className="field">
            <label htmlFor="up-release-url">发布页地址（可选）</label>
            <input
              id="up-release-url"
              className="input mono-input"
              type="url"
              value={releasePageURL}
              placeholder="https://github.com/…/releases/tag/v6.5.9"
              disabled={submitting}
              aria-invalid={errors.releasePageURL ? true : undefined}
              aria-describedby={errors.releasePageURL ? 'up-release-url-error' : undefined}
              onChange={(event) => {
                setReleasePageURL(event.target.value);
                clearError('releasePageURL');
              }}
            />
            {errors.releasePageURL ? (
              <p id="up-release-url-error" className="field-error" role="alert">
                {errors.releasePageURL}
              </p>
            ) : null}
          </div>
          <div className="field">
            <label htmlFor="up-display-name">安装包显示名（可选）</label>
            <input
              id="up-display-name"
              className="input"
              type="text"
              value={displayName}
              placeholder="例如 macOS · Apple Silicon (arm64)"
              disabled={submitting}
              aria-invalid={errors.displayName ? true : undefined}
              aria-describedby={errors.displayName ? 'up-display-name-error' : undefined}
              onChange={(event) => {
                setDisplayName(event.target.value);
                clearError('displayName');
              }}
            />
            {errors.displayName ? (
              <p id="up-display-name-error" className="field-error" role="alert">
                {errors.displayName}
              </p>
            ) : null}
          </div>
        </div>

        <div className="check-grid">
          <label className="check-row">
            <input
              type="checkbox"
              checked={mandatory}
              disabled={submitting}
              onChange={(event) => setMandatory(event.target.checked)}
            />
            <span>
              <strong>强制更新</strong>
              <small>客户端将要求用户必须更新到此版本。</small>
            </span>
          </label>
          <label className="check-row">
            <input
              type="checkbox"
              checked={allowReplace}
              disabled={submitting}
              onChange={(event) => setAllowReplace(event.target.checked)}
            />
            <span>
              <strong>允许覆盖已有版本</strong>
              <small>版本已存在且内容不同时覆盖（allowReplace）。</small>
            </span>
          </label>
        </div>

        {formError ? (
          <div className="banner banner-error" role="alert">
            {formError}
          </div>
        ) : null}
      </div>

      <footer className="sheet-foot">
        <span className="foot-note">{footNote}</span>
        <div className="foot-btns">
          <button className="btn btn-secondary" type="button" disabled={submitting} onClick={onClose}>
            取消
          </button>
          <button className="btn btn-primary" type="button" disabled={submitting} onClick={() => void handleSubmit()}>
            {submitting ? '正在发布…' : `发布到 ${channel}`}
          </button>
        </div>
      </footer>
    </Modal>
  );
}
