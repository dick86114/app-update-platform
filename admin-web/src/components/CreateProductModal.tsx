import { useEffect, useRef, useState } from 'react';
import { createProduct } from '../api/client';
import { ApiError, describeError } from '../api/errors';
import type { CreateProductResponse } from '../api/types';
import {
  validateHttpURL,
  validateProductId,
  validateProfileName,
  validateTagline,
} from '../lib/validation';
import { IconClose } from './Icons';
import { Modal } from './Modal';
import { ProductIcon } from './ProductIcon';
import { TokenReveal } from './TokenReveal';

interface CreateProductModalProps {
  onClose: () => void;
  onCreated: (result: { product: string; profile: CreateProductResponse['profile'] }) => void | Promise<void>;
}

export function CreateProductModal({ onClose, onCreated }: CreateProductModalProps) {
  const [productId, setProductId] = useState('');
  const [name, setName] = useState('');
  const [tagline, setTagline] = useState('');
  const [websiteURL, setWebsiteURL] = useState('');
  const [releasesURL, setReleasesURL] = useState('');
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [created, setCreated] = useState<CreateProductResponse | null>(null);
  const tokenCopyRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (created) tokenCopyRef.current?.focus({ preventScroll: true });
  }, [created]);

  const clearError = (key: string) => {
    setErrors((prev) => {
      if (!(key in prev)) return prev;
      const next = { ...prev };
      delete next[key];
      return next;
    });
    setFormError(null);
  };

  const validateAll = (): Record<string, string> => {
    const next: Record<string, string> = {};
    const idErr = validateProductId(productId);
    if (idErr) next.product = idErr;
    const nameErr = validateProfileName(name);
    if (nameErr) next.name = nameErr;
    const taglineErr = validateTagline(tagline);
    if (taglineErr) next.tagline = taglineErr;
    const websiteErr = validateHttpURL(websiteURL, '官网地址');
    if (websiteErr) next.websiteURL = websiteErr;
    const releasesErr = validateHttpURL(releasesURL, '发布页地址');
    if (releasesErr) next.releasesURL = releasesErr;
    return next;
  };

  const handleSubmit = async () => {
    if (submitting) return;
    const nextErrors = validateAll();
    if (Object.keys(nextErrors).length > 0) {
      setErrors(nextErrors);
      setFormError('请先修正表单中的错误。');
      return;
    }
    setSubmitting(true);
    setFormError(null);
    setErrors({});
    try {
      const result = await createProduct({
        product: productId.trim(),
        name: name.trim(),
        tagline: tagline.trim(),
        websiteURL: websiteURL.trim(),
        releasesURL: releasesURL.trim(),
      });
      setSubmitting(false);
      setCreated(result);
      try {
        await onCreated({ product: result.product, profile: result.profile });
      } catch {
        /* the one-time token must stay visible even if the list refresh fails */
      }
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) return;
      setFormError(describeError(err));
      setSubmitting(false);
    }
  };

  const handleClose = () => {
    if (submitting) return;
    if (created) setCreated(null);
    onClose();
  };

  return (
    <Modal
      onClose={handleClose}
      labelledBy="create-product-title"
      variant="dialog"
      busy={submitting}
      initialFocusSelector="#create-product-id"
    >
      <header className="dialog-head">
        <div>
          <h2 id="create-product-title">{created ? '产品已创建' : '新增产品'}</h2>
          <p>
            {created
              ? '请立即复制并保存一次性发布令牌；关闭窗口后将无法再次查看。'
              : '创建产品并生成一次性发布令牌；创建后可立即切到新产品发布版本，也可在「产品信息」中管理令牌。'}
          </p>
        </div>
        <button
          className="icon-btn"
          type="button"
          aria-label={created ? '关闭并丢弃令牌' : '关闭新增产品窗口'}
          disabled={submitting}
          onClick={handleClose}
        >
          <IconClose />
        </button>
      </header>

      {created ? (
        <>
          <div className="dialog-body">
            <div className="created-summary">
              <span className="pi-preview">
                <ProductIcon profile={created.profile} product={created.product} />
              </span>
              <div className="created-text">
                <p className="created-name">{created.profile.name || created.product}</p>
                <p className="created-id mono">
                  {created.product} · /p/{created.product}/
                </p>
              </div>
            </div>
            <TokenReveal token={created.token} copyButtonRef={tokenCopyRef} />
            <small className="help">已刷新产品列表并切换到新产品；可在「产品信息」中补充图标或修改资料。</small>
          </div>
          <footer className="dialog-foot">
            <button className="btn btn-primary" type="button" onClick={handleClose}>
              我已保存，关闭
            </button>
          </footer>
        </>
      ) : (
        <>
          <div className="dialog-body">
            <div className="field">
              <label htmlFor="create-product-id">产品 ID</label>
              <input
                id="create-product-id"
                className="input mono-input"
                type="text"
                value={productId}
                placeholder="例如 mytoken"
                spellCheck={false}
                autoComplete="off"
                disabled={submitting}
                aria-invalid={errors.product ? true : undefined}
                aria-describedby={
                  errors.product ? 'create-product-id-error' : 'create-product-id-help'
                }
                onChange={(event) => {
                  setProductId(event.target.value);
                  clearError('product');
                }}
              />
              {errors.product ? (
                <p id="create-product-id-error" className="field-error" role="alert">
                  {errors.product}
                </p>
              ) : (
                <small id="create-product-id-help" className="help">
                  用于公开地址 /p/&lt;ID&gt;/ 与清单路径，创建后不可修改；仅小写字母、数字、下划线和连字符，需以字母或数字开头，长度 1–32 位。
                </small>
              )}
            </div>
            <div className="field">
              <label htmlFor="create-product-name">产品名称</label>
              <input
                id="create-product-name"
                className="input"
                type="text"
                value={name}
                placeholder="例如 MyToken"
                disabled={submitting}
                aria-invalid={errors.name ? true : undefined}
                aria-describedby={errors.name ? 'create-product-name-error' : undefined}
                onChange={(event) => {
                  setName(event.target.value);
                  clearError('name');
                }}
              />
              {errors.name ? (
                <p id="create-product-name-error" className="field-error" role="alert">
                  {errors.name}
                </p>
              ) : null}
            </div>
            <div className="field">
              <label htmlFor="create-product-tagline">副标题（可选）</label>
              <input
                id="create-product-tagline"
                className="input"
                type="text"
                value={tagline}
                disabled={submitting}
                aria-invalid={errors.tagline ? true : undefined}
                aria-describedby={errors.tagline ? 'create-product-tagline-error' : undefined}
                onChange={(event) => {
                  setTagline(event.target.value);
                  clearError('tagline');
                }}
              />
              {errors.tagline ? (
                <p id="create-product-tagline-error" className="field-error" role="alert">
                  {errors.tagline}
                </p>
              ) : null}
            </div>
            <div className="field">
              <label htmlFor="create-product-site">官网地址（可选）</label>
              <input
                id="create-product-site"
                className="input mono-input"
                type="url"
                value={websiteURL}
                placeholder="https://github.com/owner/repo"
                disabled={submitting}
                aria-invalid={errors.websiteURL ? true : undefined}
                aria-describedby={errors.websiteURL ? 'create-product-site-error' : undefined}
                onChange={(event) => {
                  setWebsiteURL(event.target.value);
                  clearError('websiteURL');
                }}
              />
              {errors.websiteURL ? (
                <p id="create-product-site-error" className="field-error" role="alert">
                  {errors.websiteURL}
                </p>
              ) : null}
            </div>
            <div className="field">
              <label htmlFor="create-product-release">发布页地址（可选）</label>
              <input
                id="create-product-release"
                className="input mono-input"
                type="url"
                value={releasesURL}
                placeholder="https://github.com/owner/repo/releases"
                disabled={submitting}
                aria-invalid={errors.releasesURL ? true : undefined}
                aria-describedby={errors.releasesURL ? 'create-product-release-error' : undefined}
                onChange={(event) => {
                  setReleasesURL(event.target.value);
                  clearError('releasesURL');
                }}
              />
              {errors.releasesURL ? (
                <p id="create-product-release-error" className="field-error" role="alert">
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
            <button
              className="btn btn-secondary"
              type="button"
              disabled={submitting}
              onClick={handleClose}
            >
              取消
            </button>
            <button
              className="btn btn-primary"
              type="button"
              disabled={submitting}
              onClick={() => void handleSubmit()}
            >
              {submitting ? '正在创建…' : '创建产品'}
            </button>
          </footer>
        </>
      )}
    </Modal>
  );
}
