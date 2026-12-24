import { useEffect, useRef, useState } from 'react';
import { deleteIcon, updateProfile, uploadIcon } from '../api/client';
import { ApiError, describeError } from '../api/errors';
import type { ProductProfile } from '../api/types';
import {
  validateHttpURL,
  validateIconFile,
  validateProfileName,
  validateTagline,
} from '../lib/validation';
import { IconClose } from './Icons';
import { Modal } from './Modal';
import { ProductIcon } from './ProductIcon';

interface ProductModalProps {
  productId: string;
  profile: ProductProfile;
  onClose: () => void;
  onSaved: () => Promise<void>;
}

type IconMode = 'keep' | 'upload' | 'remove';

export function ProductModal({ productId, profile, onClose, onSaved }: ProductModalProps) {
  const [name, setName] = useState(profile.name);
  const [tagline, setTagline] = useState(profile.tagline);
  const [websiteURL, setWebsiteURL] = useState(profile.websiteURL);
  const [releasesURL, setReleasesURL] = useState(profile.releasesURL);
  const [iconMode, setIconMode] = useState<IconMode>('keep');
  const [iconFile, setIconFile] = useState<File | null>(null);
  const [iconPreview, setIconPreview] = useState<string | null>(null);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const iconInputRef = useRef<HTMLInputElement>(null);
  const previewUrlRef = useRef<string | null>(null);

  useEffect(
    () => () => {
      if (previewUrlRef.current && typeof URL.revokeObjectURL === 'function') {
        URL.revokeObjectURL(previewUrlRef.current);
      }
    },
    [],
  );

  const clearError = (key: string) => {
    setErrors((prev) => {
      if (!(key in prev)) return prev;
      const next = { ...prev };
      delete next[key];
      return next;
    });
    setFormError(null);
  };

  const handleIconFile = (file: File) => {
    const err = validateIconFile(file);
    if (err) {
      setErrors((prev) => ({ ...prev, icon: err }));
      return;
    }
    clearError('icon');
    if (previewUrlRef.current && typeof URL.revokeObjectURL === 'function') {
      URL.revokeObjectURL(previewUrlRef.current);
    }
    let preview: string | null = null;
    try {
      preview = typeof URL.createObjectURL === 'function' ? URL.createObjectURL(file) : null;
    } catch {
      preview = null;
    }
    previewUrlRef.current = preview;
    setIconPreview(preview);
    setIconFile(file);
    setIconMode('upload');
  };

  const handleRemoveIcon = () => {
    if (previewUrlRef.current && typeof URL.revokeObjectURL === 'function') {
      URL.revokeObjectURL(previewUrlRef.current);
    }
    previewUrlRef.current = null;
    setIconPreview(null);
    setIconFile(null);
    setIconMode('remove');
    clearError('icon');
  };

  const validateAll = (): Record<string, string> => {
    const next: Record<string, string> = { ...errors };
    const nameErr = validateProfileName(name);
    if (nameErr) next.name = nameErr;
    else delete next.name;
    const taglineErr = validateTagline(tagline);
    if (taglineErr) next.tagline = taglineErr;
    else delete next.tagline;
    const websiteErr = validateHttpURL(websiteURL, '官网地址');
    if (websiteErr) next.websiteURL = websiteErr;
    else delete next.websiteURL;
    const releasesErr = validateHttpURL(releasesURL, '发布页地址');
    if (releasesErr) next.releasesURL = releasesErr;
    else delete next.releasesURL;
    if (iconMode === 'upload' && iconFile) {
      const iconErr = validateIconFile(iconFile);
      if (iconErr) next.icon = iconErr;
    }
    return next;
  };

  const handleSave = async () => {
    if (saving) return;
    const nextErrors = validateAll();
    if (Object.keys(nextErrors).length > 0) {
      setErrors(nextErrors);
      setFormError('请先修正表单中的错误。');
      return;
    }
    setSaving(true);
    setFormError(null);
    setErrors({});
    try {
      await updateProfile(productId, {
        name: name.trim(),
        tagline: tagline.trim(),
        websiteURL: websiteURL.trim(),
        releasesURL: releasesURL.trim(),
      });
      if (iconMode === 'upload' && iconFile) {
        await uploadIcon(productId, iconFile);
      } else if (iconMode === 'remove') {
        await deleteIcon(productId);
      }
      await onSaved();
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) return;
      if (iconMode === 'remove' && err instanceof ApiError && (err.status === 404 || err.status === 405)) {
        setFormError('服务端不支持移除图标，可改为上传新图标替换。');
      } else {
        setFormError(describeError(err));
      }
      setSaving(false);
    }
  };

  const currentProfileForPreview: ProductProfile = {
    ...profile,
    name: name.trim() || profile.name,
    iconURL: iconMode === 'keep' ? profile.iconURL : undefined,
  };
  const hasSelectedIcon = Boolean(profile.iconURL) || (iconMode === 'upload' && iconFile !== null);
  const showRemoveAction = Boolean(profile.iconURL) && iconMode === 'keep';
  const showRestoreAction = iconMode === 'remove';

  return (
    <Modal
      onClose={onClose}
      labelledBy="product-title"
      variant="dialog"
      busy={saving}
      initialFocusSelector="#prod-name"
    >
      <header className="dialog-head">
        <div>
          <h2 id="product-title">产品信息</h2>
          <p>用于公开落地页标题、图标与产品链接；保存后立即生效。</p>
        </div>
        <button
          className="icon-btn"
          type="button"
          aria-label="关闭产品信息窗口"
          disabled={saving}
          onClick={onClose}
        >
          <IconClose />
        </button>
      </header>

      <div className="dialog-body">
        <div className="product-icon-row">
          <span className="pi-preview">
            {iconMode === 'upload' && iconPreview ? (
              <img src={iconPreview} alt="新图标预览" />
            ) : (
              <ProductIcon profile={currentProfileForPreview} product={productId} />
            )}
          </span>
          <div className="product-icon-actions">
            <div className="product-icon-buttons">
              <button
                className="btn btn-secondary btn-sm"
                type="button"
                disabled={saving}
                onClick={() => iconInputRef.current?.click()}
              >
                {hasSelectedIcon ? '更换图标…' : '选择图标…'}
              </button>
              {showRemoveAction ? (
                <button
                  className="btn btn-secondary btn-sm"
                  type="button"
                  disabled={saving}
                  onClick={handleRemoveIcon}
                >
                  移除图标
                </button>
              ) : null}
              {showRestoreAction ? (
                <button
                  className="btn btn-secondary btn-sm"
                  type="button"
                  disabled={saving}
                  onClick={() => {
                    setIconMode('keep');
                    setIconPreview(null);
                    setIconFile(null);
                    clearError('icon');
                  }}
                >
                  恢复原图标
                </button>
              ) : null}
            </div>
            <small className="help">
              {iconMode === 'upload' && iconFile
                ? `已选择 ${iconFile.name}，保存后上传。`
                : iconMode === 'remove'
                  ? '保存后移除图标，后台与公开页将使用字母 monogram 回退。'
                  : '仅支持 PNG / JPEG，不超过 512 KiB；建议 512 × 512。用于后台与公开页的产品标识。'}
            </small>
          </div>
          <input
            ref={iconInputRef}
            type="file"
            className="visually-hidden"
            tabIndex={-1}
            aria-label="选择产品图标文件"
            accept="image/png,image/jpeg"
            onChange={(event) => {
              const selected = event.target.files?.[0];
              if (selected) handleIconFile(selected);
              event.target.value = '';
            }}
          />
        </div>
        {errors.icon ? (
          <p className="field-error" role="alert">
            {errors.icon}
          </p>
        ) : null}

        <div className="field">
          <label htmlFor="prod-name">产品名称</label>
          <input
            id="prod-name"
            className="input"
            type="text"
            value={name}
            disabled={saving}
            aria-invalid={errors.name ? true : undefined}
            aria-describedby={errors.name ? 'prod-name-error' : undefined}
            onChange={(event) => {
              setName(event.target.value);
              clearError('name');
            }}
          />
          {errors.name ? (
            <p id="prod-name-error" className="field-error" role="alert">
              {errors.name}
            </p>
          ) : null}
        </div>
        <div className="field">
          <label htmlFor="prod-tagline">副标题</label>
          <input
            id="prod-tagline"
            className="input"
            type="text"
            value={tagline}
            disabled={saving}
            aria-invalid={errors.tagline ? true : undefined}
            aria-describedby={errors.tagline ? 'prod-tagline-error' : undefined}
            onChange={(event) => {
              setTagline(event.target.value);
              clearError('tagline');
            }}
          />
          {errors.tagline ? (
            <p id="prod-tagline-error" className="field-error" role="alert">
              {errors.tagline}
            </p>
          ) : null}
        </div>
        <div className="field">
          <label htmlFor="prod-id">产品 ID</label>
          <input id="prod-id" className="input mono-input" type="text" value={productId} readOnly />
          <small className="help">用于公开地址 /p/{productId}/ 与清单路径，创建后不可修改。</small>
        </div>
        <div className="field">
          <label htmlFor="prod-site">官网地址</label>
          <input
            id="prod-site"
            className="input mono-input"
            type="url"
            value={websiteURL}
            placeholder="https://github.com/owner/repo"
            disabled={saving}
            aria-invalid={errors.websiteURL ? true : undefined}
            aria-describedby={errors.websiteURL ? 'prod-site-error' : undefined}
            onChange={(event) => {
              setWebsiteURL(event.target.value);
              clearError('websiteURL');
            }}
          />
          {errors.websiteURL ? (
            <p id="prod-site-error" className="field-error" role="alert">
              {errors.websiteURL}
            </p>
          ) : null}
        </div>
        <div className="field">
          <label htmlFor="prod-release">发布页地址</label>
          <input
            id="prod-release"
            className="input mono-input"
            type="url"
            value={releasesURL}
            placeholder="https://github.com/owner/repo/releases"
            disabled={saving}
            aria-invalid={errors.releasesURL ? true : undefined}
            aria-describedby={errors.releasesURL ? 'prod-release-error' : undefined}
            onChange={(event) => {
              setReleasesURL(event.target.value);
              clearError('releasesURL');
            }}
          />
          {errors.releasesURL ? (
            <p id="prod-release-error" className="field-error" role="alert">
              {errors.releasesURL}
            </p>
          ) : null}
        </div>

        {formError ? (
          <div className="banner banner-error" role="alert">
            {formError}
          </div>
        ) : null}
      </div>

      <footer className="dialog-foot">
        <button className="btn btn-secondary" type="button" disabled={saving} onClick={onClose}>
          取消
        </button>
        <button className="btn btn-primary" type="button" disabled={saving} onClick={() => void handleSave()}>
          {saving ? '正在保存…' : '保存产品信息'}
        </button>
      </footer>
    </Modal>
  );
}
