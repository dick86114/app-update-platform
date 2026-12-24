import { useRef, useState, type RefObject } from 'react';
import { copyText } from '../lib/clipboard';
import { IconCopy, IconInfo } from './Icons';

interface TokenRevealProps {
  token: string;
  copyButtonRef?: RefObject<HTMLButtonElement>;
}

/**
 * One-time plaintext publish token display. The token only lives in component
 * memory; it is never written to storage, the URL or logs.
 */
export function TokenReveal({ token, copyButtonRef }: TokenRevealProps) {
  const [copyState, setCopyState] = useState<'idle' | 'copied' | 'failed'>('idle');
  const internalRef = useRef<HTMLButtonElement>(null);
  const buttonRef = copyButtonRef ?? internalRef;

  const handleCopy = async () => {
    const ok = await copyText(token);
    setCopyState(ok ? 'copied' : 'failed');
  };

  const statusText =
    copyState === 'copied'
      ? '令牌已复制到剪贴板。'
      : copyState === 'failed'
        ? '复制失败，请手动选择并复制令牌。'
        : '';

  return (
    <div className="token-reveal">
      <div className="banner banner-warning" role="alert">
        <IconInfo />
        <span>关闭后无法再次查看，请立即保存。</span>
      </div>
      <div className="field">
        <label htmlFor="release-token-input">发布令牌</label>
        <div className="token-row">
          <input
            id="release-token-input"
            className="input mono-input token-input"
            type="text"
            value={token}
            readOnly
            spellCheck={false}
            autoComplete="off"
            onFocus={(event) => event.currentTarget.select()}
          />
          <button
            ref={buttonRef}
            className="btn btn-secondary btn-sm token-copy"
            type="button"
            onClick={() => void handleCopy()}
          >
            <IconCopy />
            {copyState === 'copied' ? '已复制' : '复制令牌'}
          </button>
        </div>
        <p className="visually-hidden" role="status" aria-live="polite">
          {statusText}
        </p>
        {copyState === 'failed' ? (
          <p className="field-error" role="alert">
            {statusText}
          </p>
        ) : null}
      </div>
      <small className="help">
        发布 API 通过 <code>Authorization: Bearer &lt;令牌&gt;</code> 调用；服务端仅保存 SHA-256，
        明文不会再次显示。请勿写入仓库、日志或分享给无关人员。
      </small>
    </div>
  );
}
