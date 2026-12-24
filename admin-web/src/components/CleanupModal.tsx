import { useId, useState } from 'react';
import { ApiError, describeError } from '../api/errors';
import type {
  CleanupCandidate,
  CleanupResult,
  CleanupSkipped,
  SweepCandidate,
  SweepResult,
} from '../api/types';
import {
  cleanupReasonLabel,
  formatBytes,
  formatDate,
  platformLabel,
  versionLabel,
} from '../lib/format';
import { IconClose } from './Icons';
import { Modal } from './Modal';

interface DisplayCandidate {
  key: string;
  platform: string;
  version: string;
  bytes: number;
  channels: string[];
  reason?: string;
  publishedAt?: string;
  filename?: string;
  path?: string;
}

function displayCleanupCandidates(list: CleanupCandidate[]): DisplayCandidate[] {
  return list.map((item, index) => ({
    key: `${item.platform}/${item.version}/${index}`,
    platform: item.platform,
    version: item.version,
    bytes: item.bytes,
    channels: item.channels ?? [],
    reason: item.reason,
    publishedAt: item.publishedAt,
  }));
}

function displaySweepCandidates(list: SweepCandidate[]): DisplayCandidate[] {
  return list.map((item, index) => ({
    key: `${item.platform ?? ''}/${item.version ?? ''}/${item.filename ?? item.path ?? ''}/${index}`,
    platform: item.platform ?? '',
    version: item.version ?? '',
    bytes: item.bytes,
    channels: [],
    filename: item.filename,
    path: item.path,
  }));
}

function platformText(platform: string): string {
  if (!platform) return '未引用文件';
  if (platform === 'tmp') return '临时上传残留';
  return platformLabel(platform);
}

type CleanupModalProps =
  | {
      mode: 'cleanup';
      result: CleanupResult;
      onClose: () => void;
      onConfirm: () => Promise<void>;
    }
  | {
      mode: 'sweep';
      result: SweepResult;
      onClose: () => void;
      onConfirm: () => Promise<void>;
    };

/**
 * Dry-run preview with an explicit confirmation step for both retention-based
 * cleanup and orphaned-file sweep.
 */
export function CleanupModal(props: CleanupModalProps) {
  const { onClose, onConfirm } = props;
  const titleId = useId();
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const isCleanup = props.mode === 'cleanup';
  const candidates: DisplayCandidate[] = isCleanup
    ? displayCleanupCandidates(props.result.candidates)
    : displaySweepCandidates(props.result.candidates);
  const skipped: CleanupSkipped[] = isCleanup
    ? props.result.skipped
    : props.result.skipped ?? [];
  const totalBytes = candidates.reduce(
    (sum, item) => sum + (Number.isFinite(item.bytes) ? item.bytes : 0),
    0,
  );
  const keepVersions = isCleanup ? props.result.keepVersions : undefined;
  const keepDays = isCleanup ? props.result.keepDays : undefined;

  const title = isCleanup ? '清理旧版本' : '清理未引用文件';
  const subtitle = isCleanup
    ? '按当前保留策略计算清理候选；预览不会修改任何文件。'
    : '扫描没有任何版本清单引用的安装包文件；预览不会修改任何文件。';
  const confirmLabel = isCleanup ? '确认清理' : '确认清理未引用文件';
  const emptyText = isCleanup
    ? '当前保留策略下没有需要清理的版本。'
    : '没有发现未引用的安装包文件。';

  const handleConfirm = async () => {
    if (submitting || candidates.length === 0) return;
    setSubmitting(true);
    setError(null);
    try {
      await onConfirm();
      onClose();
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) return;
      setError(describeError(err));
      setSubmitting(false);
    }
  };

  return (
    <Modal onClose={onClose} labelledBy={titleId} variant="dialog" size="lg" busy={submitting}>
      <header className="dialog-head">
        <div>
          <h2 id={titleId}>{title}</h2>
          <p>{subtitle}</p>
        </div>
        <button
          className="icon-btn"
          type="button"
          aria-label="关闭清理预览"
          disabled={submitting}
          onClick={onClose}
        >
          <IconClose />
        </button>
      </header>
      <div className="dialog-body">
        {isCleanup ? (
          <small className="help cleanup-policy">
            保留策略：最近 {keepVersions ?? '—'} 个版本 ∪ 最近 {keepDays ?? '—'} 天内发布的版本 ∪
            任意通道 latest 指向的版本。
            {keepDays !== undefined && keepDays === 0 ? '（当前未启用按时间保留）' : ''}
          </small>
        ) : null}

        <div className="cleanup-scroll">
          <div className="cleanup-section">
            <h3>
              {isCleanup ? '清理候选' : '未引用文件候选'}（{candidates.length}）
            </h3>
            {candidates.length === 0 ? (
              <p className="cleanup-empty">{emptyText}</p>
            ) : (
              <ul className="cleanup-list">
                {candidates.map((item) => (
                  <li className="cleanup-row" key={item.key}>
                    <div className="cleanup-main">
                      <span className="v-line">
                        {item.version ? (
                          <span className="v-ver">{versionLabel(item.version)}</span>
                        ) : null}
                        {item.platform ? (
                          <span className="badge">{platformText(item.platform)}</span>
                        ) : null}
                        {item.channels.map((channel) => (
                          <span className="badge" key={channel}>
                            {channel}
                          </span>
                        ))}
                        {!item.version && (item.filename || item.path) ? (
                          <span className="v-ver cleanup-filename">{item.filename || item.path}</span>
                        ) : null}
                      </span>
                      {item.version && (item.filename || item.path) ? (
                        <span className="v-sub mono">{item.filename || item.path}</span>
                      ) : null}
                      {item.version && item.path && item.filename ? (
                        <span className="v-sub mono">{item.path}</span>
                      ) : null}
                      {isCleanup ? (
                        <span className="v-sub">
                          原因：{cleanupReasonLabel(item.reason)}
                          {item.publishedAt ? ` · 发布于 ${formatDate(item.publishedAt)}` : ''}
                        </span>
                      ) : null}
                    </div>
                    <span className="cleanup-size mono">{formatBytes(item.bytes)}</span>
                  </li>
                ))}
              </ul>
            )}
          </div>

          {skipped.length > 0 ? (
            <div className="cleanup-section">
              <h3>跳过项（{skipped.length}）</h3>
              <ul className="cleanup-list">
                {skipped.map((item, index) => (
                  <li className="cleanup-row" key={`${item.platform}/${item.version}/${index}`}>
                    <div className="cleanup-main">
                      <span className="v-line">
                        <span className="v-ver">
                          {item.version ? versionLabel(item.version) : '—'}
                        </span>
                        <span className="badge">{platformText(item.platform)}</span>
                      </span>
                      <span className="v-sub">原因：{cleanupReasonLabel(item.reason)}</span>
                    </div>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
        </div>

        <div className="cleanup-summary">
          <span>预计释放空间</span>
          <strong className="mono">{formatBytes(totalBytes)}</strong>
        </div>
        {error ? (
          <div className="banner banner-error" role="alert">
            {error}
          </div>
        ) : null}
      </div>
      <footer className="dialog-foot">
        <button
          className="btn btn-secondary"
          type="button"
          disabled={submitting}
          onClick={onClose}
        >
          {candidates.length === 0 ? '关闭' : '取消'}
        </button>
        <button
          className="btn btn-danger"
          type="button"
          disabled={submitting || candidates.length === 0}
          onClick={() => void handleConfirm()}
        >
          {submitting ? '正在清理…' : confirmLabel}
        </button>
      </footer>
    </Modal>
  );
}
