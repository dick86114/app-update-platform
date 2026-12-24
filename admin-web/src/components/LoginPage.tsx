import { useEffect, useRef, useState, type FormEvent } from 'react';
import { login } from '../api/client';
import { ApiError, describeError } from '../api/errors';
import type { ThemeMode } from '../lib/theme';
import { BrandMark } from './Icons';
import { ThemeSwitch } from './ThemeSwitch';

interface LoginPageProps {
  notice?: string | null;
  theme: ThemeMode;
  onThemeChange: (mode: ThemeMode) => void;
  onLoggedIn: () => void;
}

export function loginErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 401 || error.code === 'invalid_token' || error.code === 'unauthorized') {
      return '管理口令不正确，请重试。';
    }
    if (error.status === 429 || error.code === 'rate_limited' || error.code === 'too_many_requests') {
      return '尝试次数过多，请稍后再试。';
    }
    if (error.status === 503 || error.code === 'admin_not_configured') {
      return '服务端尚未配置管理口令（DIST_ADMIN_TOKEN_SHA256），暂时无法登录。';
    }
    if (error.status === 0) return '无法连接服务器，请检查网络后重试。';
  }
  return describeError(error);
}

export function LoginPage({ notice, theme, onThemeChange, onLoggedIn }: LoginPageProps) {
  const [token, setToken] = useState('');
  const [showToken, setShowToken] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    inputRef.current?.focus();
  }, []);

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (submitting) return;
    if (token.trim() === '') {
      setError('请输入管理口令。');
      inputRef.current?.focus();
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      await login(token);
      onLoggedIn();
    } catch (err) {
      setError(loginErrorMessage(err));
      setSubmitting(false);
      inputRef.current?.focus();
    }
  };

  return (
    <div className="login-screen">
      <main className="login-card" aria-labelledby="login-title">
        <div className="login-brand">
          <span className="login-mark">
            <BrandMark />
          </span>
          <div>
            <p className="login-kicker">app-update-platform</p>
            <h1 id="login-title">管理后台</h1>
          </div>
        </div>
        <p className="login-desc">使用管理口令登录，管理产品信息、安装包版本与发布。</p>

        {notice ? (
          <div className="banner banner-info" role="status">
            {notice}
          </div>
        ) : null}

        <form onSubmit={handleSubmit} noValidate>
          <div className="field">
            <label htmlFor="admin-token">管理口令</label>
            <div className="password-wrap">
              <input
                ref={inputRef}
                id="admin-token"
                className="input"
                type={showToken ? 'text' : 'password'}
                value={token}
                autoComplete="current-password"
                placeholder="请输入管理口令"
                disabled={submitting}
                aria-invalid={error ? true : undefined}
                aria-describedby={error ? 'login-error' : undefined}
                onChange={(event) => {
                  setToken(event.target.value);
                  if (error) setError(null);
                }}
              />
              <button
                type="button"
                className="mini-btn reveal-btn"
                aria-label={showToken ? '隐藏管理口令' : '显示管理口令'}
                aria-pressed={showToken}
                disabled={submitting}
                onClick={() => setShowToken((prev) => !prev)}
              >
                {showToken ? '隐藏' : '显示'}
              </button>
            </div>
          </div>
          {error ? (
            <p id="login-error" className="form-error" role="alert">
              {error}
            </p>
          ) : null}
          <button type="submit" className="btn btn-primary login-submit" disabled={submitting}>
            {submitting ? '正在登录…' : '登录'}
          </button>
        </form>

        <div className="login-foot">
          <ThemeSwitch value={theme} onChange={onThemeChange} compact />
        </div>
      </main>
      <p className="login-hint">仅限管理员使用 · 会话有效期 12 小时</p>
    </div>
  );
}
