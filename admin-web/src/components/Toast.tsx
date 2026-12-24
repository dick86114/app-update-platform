import { useCallback, useEffect, useRef, useState } from 'react';

export type ToastKind = 'success' | 'error' | 'info';

export interface ToastState {
  id: number;
  message: string;
  kind: ToastKind;
}

export function useToast(): {
  toast: ToastState | null;
  showToast: (message: string, kind?: ToastKind) => void;
} {
  const [toast, setToast] = useState<ToastState | null>(null);
  const timerRef = useRef<number | null>(null);

  const showToast = useCallback((message: string, kind: ToastKind = 'success') => {
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    setToast({ id: Date.now() + Math.random(), message, kind });
    timerRef.current = window.setTimeout(() => {
      setToast(null);
      timerRef.current = null;
    }, 3200);
  }, []);

  useEffect(
    () => () => {
      if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    },
    [],
  );

  return { toast, showToast };
}

export function Toast({ toast }: { toast: ToastState | null }) {
  const isError = toast?.kind === 'error';
  return (
    <div
      className={`toast ${toast ? 'show' : ''} ${toast ? `toast-${toast.kind}` : ''}`}
      role={isError ? 'alert' : 'status'}
      aria-live="polite"
    >
      {toast?.message ?? ''}
    </div>
  );
}
