import { useCallback, useEffect, useRef, useState } from 'react';
import { getSession, logout, setUnauthorizedHandler } from './api/client';
import { ApiError, describeError } from './api/errors';
import type { SessionInfo } from './api/types';
import { LoginPage } from './components/LoginPage';
import { Toast, useToast } from './components/Toast';
import { Workspace } from './components/Workspace';
import { useTheme } from './lib/theme';

type AuthState = 'checking' | 'login' | 'ready';

export default function App() {
  const [theme, setTheme] = useTheme();
  const [auth, setAuth] = useState<AuthState>('checking');
  const [loginNotice, setLoginNotice] = useState<string | null>(null);
  const [session, setSession] = useState<SessionInfo | null>(null);
  const [loggingOut, setLoggingOut] = useState(false);
  const { toast, showToast } = useToast();
  const authRef = useRef<AuthState>(auth);
  authRef.current = auth;

  useEffect(() => {
    setUnauthorizedHandler(() => {
      if (authRef.current === 'login') return;
      authRef.current = 'login';
      setAuth('login');
      setSession(null);
      setLoginNotice('登录已过期，请重新登录。');
      showToast('登录已过期，请重新登录', 'error');
    });
    return () => setUnauthorizedHandler(null);
  }, [showToast]);

  useEffect(() => {
    let cancelled = false;
    getSession()
      .then((info) => {
        if (cancelled) return;
        setSession(info);
        setAuth('ready');
        setLoginNotice(null);
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setAuth('login');
        if (err instanceof ApiError) {
          if (err.status === 401) {
            setLoginNotice(null);
          } else if (err.status === 503 || err.code === 'admin_not_configured') {
            setLoginNotice(
              '服务端尚未配置管理口令（DIST_ADMIN_TOKEN_SHA256），暂时无法登录。',
            );
          } else {
            setLoginNotice(describeError(err));
          }
        } else {
          setLoginNotice(describeError(err));
        }
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const handleLoggedIn = useCallback(() => {
    setLoginNotice(null);
    setSession(null);
    setAuth('ready');
    getSession()
      .then((info) => setSession(info))
      .catch(() => {
        /* the workspace will surface any real session issue */
      });
  }, []);

  const handleLogout = useCallback(async () => {
    if (loggingOut) return;
    setLoggingOut(true);
    try {
      await logout();
    } catch {
      /* local session state is cleared regardless of network errors */
    }
    setLoggingOut(false);
    setSession(null);
    setAuth('login');
    setLoginNotice(null);
    showToast('已退出登录', 'success');
  }, [loggingOut, showToast]);

  if (auth === 'checking') {
    return (
      <div className="login-screen">
        <div className="boot-card" role="status">
          <span className="spinner" aria-hidden="true" />
          <p>正在检查登录状态…</p>
        </div>
      </div>
    );
  }

  return (
    <>
      {auth === 'login' ? (
        <LoginPage
          notice={loginNotice}
          theme={theme}
          onThemeChange={setTheme}
          onLoggedIn={handleLoggedIn}
        />
      ) : (
        <Workspace
          theme={theme}
          onThemeChange={setTheme}
          session={session}
          onLogout={() => void handleLogout()}
          loggingOut={loggingOut}
          showToast={showToast}
        />
      )}
      <Toast toast={toast} />
    </>
  );
}
