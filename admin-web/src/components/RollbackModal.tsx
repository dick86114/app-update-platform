import { useState } from 'react';
import { ApiError, describeError } from '../api/errors';
import { versionLabel } from '../lib/format';
import { IconClose } from './Icons';
import { Modal } from './Modal';

interface RollbackModalProps {
  platformLabel: string;
  channel: string;
  fromVersion: string;
  toVersion: string;
  isRollback: boolean;
  onClose: () => void;
  onConfirm: () => Promise<void>;
}

export function RollbackModal({
  platformLabel,
  channel,
  fromVersion,
  toVersion,
  isRollback,
  onClose,
  onConfirm,
}: RollbackModalProps) {
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const title = isRollback ? '回滚当前版本' : '设为当前版本';
  const sub = isRollback
    ? channel === 'stable'
      ? '公开落地页会立即切换到目标版本。'
      : `将切换 ${channel} 通道的当前版本。`
    : channel === 'stable'
      ? '公开落地页会立即切换到该版本。'
      : `更新 ${channel} 通道的当前版本。`;
  const message = isRollback
    ? `将 ${platformLabel} · ${channel} 的当前版本从 ${versionLabel(fromVersion)} 回滚到 ${versionLabel(toVersion)}？`
    : `将 ${platformLabel} · ${channel} 的当前版本设为 ${versionLabel(toVersion)}？`;
  const confirmLabel = isRollback ? `确认回滚到 ${versionLabel(toVersion)}` : '确认设为当前';

  const handleConfirm = async () => {
    if (submitting) return;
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
    <Modal onClose={onClose} labelledBy="rollback-title" variant="dialog" size="sm" busy={submitting}>
      <header className="dialog-head">
        <div>
          <h2 id="rollback-title">{title}</h2>
          <p>{sub}</p>
        </div>
        <button
          className="icon-btn"
          type="button"
          aria-label="关闭确认窗口"
          disabled={submitting}
          onClick={onClose}
        >
          <IconClose />
        </button>
      </header>
      <div className="dialog-body">
        <p>{message}</p>
        <small className="help">
          新版本仍保留在历史版本中，可随时重新设为当前；已发出的下载链接保持有效。
        </small>
        {error ? (
          <div className="banner banner-error" role="alert">
            {error}
          </div>
        ) : null}
      </div>
      <footer className="dialog-foot">
        <button className="btn btn-secondary" type="button" disabled={submitting} onClick={onClose}>
          取消
        </button>
        <button className="btn btn-danger" type="button" disabled={submitting} onClick={() => void handleConfirm()}>
          {submitting ? '正在处理…' : confirmLabel}
        </button>
      </footer>
    </Modal>
  );
}
