import { useId, useState, type ReactNode } from 'react';
import { ApiError, describeError } from '../api/errors';
import { IconClose } from './Icons';
import { Modal } from './Modal';

interface ConfirmModalProps {
  title: string;
  subtitle?: string;
  confirmLabel: string;
  busyLabel?: string;
  danger?: boolean;
  onClose: () => void;
  onConfirm: () => Promise<void>;
  children: ReactNode;
}

/** Generic destructive-action confirmation dialog with busy and error states. */
export function ConfirmModal({
  title,
  subtitle,
  confirmLabel,
  busyLabel = '正在处理…',
  danger = false,
  onClose,
  onConfirm,
  children,
}: ConfirmModalProps) {
  const titleId = useId();
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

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
    <Modal onClose={onClose} labelledBy={titleId} variant="dialog" busy={submitting}>
      <header className="dialog-head">
        <div>
          <h2 id={titleId}>{title}</h2>
          {subtitle ? <p>{subtitle}</p> : null}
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
        {children}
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
        <button
          className={`btn ${danger ? 'btn-danger' : 'btn-primary'}`}
          type="button"
          disabled={submitting}
          onClick={() => void handleConfirm()}
        >
          {submitting ? busyLabel : confirmLabel}
        </button>
      </footer>
    </Modal>
  );
}
