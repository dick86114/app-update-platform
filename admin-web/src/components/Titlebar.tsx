import { useEffect, useRef, useState } from 'react';
import type { ProductSummary } from '../api/types';
import { IconCheck, IconChevronDown, IconExternal, IconPlus } from './Icons';
import { ProductIcon } from './ProductIcon';

interface TitlebarProps {
  products: ProductSummary[];
  product: ProductSummary;
  host: string;
  context: string;
  onSwitchProduct: (product: string) => void;
  onOpenProductModal: () => void;
  onOpenCreateProduct: () => void;
}

export function Titlebar({
  products,
  product,
  host,
  context,
  onSwitchProduct,
  onOpenProductModal,
  onOpenCreateProduct,
}: TitlebarProps) {
  const [menuOpen, setMenuOpen] = useState(false);
  const switchRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!menuOpen) return undefined;
    const onPointerDown = (event: MouseEvent) => {
      if (switchRef.current && !switchRef.current.contains(event.target as Node)) {
        setMenuOpen(false);
      }
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setMenuOpen(false);
        triggerRef.current?.focus();
      }
    };
    document.addEventListener('mousedown', onPointerDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onPointerDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [menuOpen]);

  const displayName = product.profile.name || product.product;

  return (
    <header className="titlebar">
      <div className="tb-left">
        <div className="product-switch" ref={switchRef}>
          <button
            ref={triggerRef}
            className="product-btn"
            type="button"
            aria-haspopup="menu"
            aria-expanded={menuOpen}
            onClick={() => setMenuOpen((prev) => !prev)}
          >
            <span className="pb-icon">
              <ProductIcon profile={product.profile} product={product.product} />
            </span>
            <span className="pb-text">
              <span className="pb-name">{displayName}</span>
              <span className="pb-id">{product.product}</span>
            </span>
            <IconChevronDown className="pb-chev" />
          </button>
          {menuOpen ? (
            <div className="menu" role="menu" aria-label="切换产品">
              <p className="menu-label">已接入产品</p>
              {products.map((item) => {
                const active = item.product === product.product;
                return (
                  <button
                    key={item.product}
                    className="menu-item"
                    type="button"
                    role="menuitemradio"
                    aria-checked={active}
                    onClick={() => {
                      setMenuOpen(false);
                      if (!active) onSwitchProduct(item.product);
                    }}
                  >
                    <span className="mi-icon">
                      <ProductIcon profile={item.profile} product={item.product} />
                    </span>
                    <span>{item.profile.name || item.product}</span>
                    {active ? <IconCheck className="mi-check" /> : null}
                  </button>
                );
              })}
              <div className="menu-sep" role="separator" />
              <button
                className="menu-item"
                type="button"
                role="menuitem"
                onClick={() => {
                  setMenuOpen(false);
                  onOpenProductModal();
                }}
              >
                <span className="mi-plus" aria-hidden="true">
                  <IconPlus />
                </span>
                <span>编辑产品信息…</span>
              </button>
              <button
                className="menu-item"
                type="button"
                role="menuitem"
                onClick={() => {
                  setMenuOpen(false);
                  onOpenCreateProduct();
                }}
              >
                <span className="mi-plus" aria-hidden="true">
                  <IconPlus />
                </span>
                <span>新增产品…</span>
              </button>
              <p className="menu-note">当前环境已接入 {products.length} 个产品。</p>
            </div>
          ) : null}
        </div>
        <span className="tb-divider" aria-hidden="true" />
        <span className="tb-context">{context}</span>
      </div>
      <div className="tb-center meta">
        <span className="dot dot-green" aria-hidden="true" />
        已连接 · {host}
      </div>
      <div className="tb-right">
        <a
          className="tb-link"
          href={`/p/${encodeURIComponent(product.product)}/`}
          target="_blank"
          rel="noopener noreferrer"
        >
          打开公开页
          <IconExternal />
        </a>
      </div>
    </header>
  );
}
