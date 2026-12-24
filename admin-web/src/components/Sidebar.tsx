import type { ProductProfile, SessionInfo } from '../api/types';
import { formatDate } from '../lib/format';
import type { ThemeMode } from '../lib/theme';
import { isValidHttpURL } from '../lib/validation';
import {
  IconAnalytics,
  IconDatabase,
  IconExternal,
  IconLayers,
  IconLogout,
  IconPlus,
  IconSliders,
  IconUpload,
} from './Icons';
import { ProductIcon } from './ProductIcon';
import { ThemeSwitch } from './ThemeSwitch';

export type WorkspaceView = 'releases' | 'storage' | 'analytics';

interface SidebarProps {
  profile: ProductProfile | null;
  productId: string;
  releaseCount: number;
  platformCount: number;
  session: SessionInfo | null;
  theme: ThemeMode;
  view: WorkspaceView;
  loggingOut: boolean;
  onThemeChange: (mode: ThemeMode) => void;
  onNavigate: (view: WorkspaceView) => void;
  onLogout: () => void;
  onOpenUpload: () => void;
  onOpenProduct: () => void;
  onOpenCreateProduct: () => void;
}

export function Sidebar({
  profile,
  productId,
  releaseCount,
  platformCount,
  session,
  theme,
  view,
  loggingOut,
  onThemeChange,
  onNavigate,
  onLogout,
  onOpenUpload,
  onOpenProduct,
  onOpenCreateProduct,
}: SidebarProps) {
  const name = profile?.name || productId;
  const websiteURL = profile?.websiteURL && isValidHttpURL(profile.websiteURL) ? profile.websiteURL : null;
  const releasesURL =
    profile?.releasesURL && isValidHttpURL(profile.releasesURL) ? profile.releasesURL : null;

  return (
    <aside className="side" aria-label="后台导航">
      <div className="side-product">
        <span className="sp-icon">
          <ProductIcon profile={profile} product={productId} />
        </span>
        <div className="side-product-text">
          <p className="sp-name">{name}</p>
          <p className="sp-meta">
            {platformCount} 个平台 · {releaseCount} 条版本记录
          </p>
        </div>
      </div>
      <button className="side-add-btn" type="button" onClick={onOpenCreateProduct}>
        <IconPlus />
        新增产品
      </button>

      <nav className="side-nav" aria-label="工作区">
        <p className="nav-label">工作区</p>
        <button
          className={`nav-item ${view === 'releases' ? 'active' : ''}`}
          type="button"
          aria-current={view === 'releases' ? 'page' : undefined}
          onClick={() => onNavigate('releases')}
        >
          <IconLayers />
          版本与发布
          <span className="nav-count">{releaseCount}</span>
        </button>
        <button
          className={`nav-item ${view === 'analytics' ? 'active' : ''}`}
          type="button"
          aria-current={view === 'analytics' ? 'page' : undefined}
          onClick={() => onNavigate('analytics')}
        >
          <IconAnalytics />
          数据统计
        </button>
        <button
          className={`nav-item ${view === 'storage' ? 'active' : ''}`}
          type="button"
          aria-current={view === 'storage' ? 'page' : undefined}
          onClick={() => onNavigate('storage')}
        >
          <IconDatabase />
          存储与清理
        </button>
        <button className="nav-item" type="button" onClick={onOpenUpload}>
          <IconUpload />
          上传安装包
        </button>
        <button className="nav-item" type="button" onClick={onOpenProduct}>
          <IconSliders />
          产品信息
        </button>
      </nav>

      <div className="side-block">
        <p className="nav-label">公开地址</p>
        <a
          className="side-link mono"
          href={`/p/${encodeURIComponent(productId)}/`}
          target="_blank"
          rel="noopener noreferrer"
        >
          /p/{productId}/
          <IconExternal />
        </a>
        <p className="side-hint">latest.json 静态直出；发布或回滚后会重新生成公开落地页。</p>
      </div>

      <div className="side-block">
        <p className="nav-label">产品链接</p>
        {websiteURL ? (
          <a className="side-link" href={websiteURL} target="_blank" rel="noopener noreferrer">
            官网与源码
            <IconExternal />
          </a>
        ) : null}
        {releasesURL ? (
          <a className="side-link" href={releasesURL} target="_blank" rel="noopener noreferrer">
            发布页
            <IconExternal />
          </a>
        ) : null}
        {!websiteURL && !releasesURL ? (
          <p className="side-hint">尚未填写官网或发布页链接，可在「产品信息」中补充。</p>
        ) : null}
      </div>

      <div className="side-footer">
        <div className="side-env">
          <div className="env-row">
            <span className="dot" aria-hidden="true" />
            管理会话已连接
          </div>
          <p>
            {session?.expiresAt ? `会话至 ${formatDate(session.expiresAt)}` : '管理 API 同源连接'}
          </p>
        </div>
        <ThemeSwitch value={theme} onChange={onThemeChange} compact />
        <button className="btn btn-secondary btn-sm logout-btn" type="button" onClick={onLogout} disabled={loggingOut}>
          <IconLogout />
          {loggingOut ? '正在退出…' : '退出登录'}
        </button>
      </div>
    </aside>
  );
}
