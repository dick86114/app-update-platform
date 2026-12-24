import { useEffect, useState } from 'react';
import type { ProductProfile } from '../api/types';

const PALETTE = ['#1c2532', '#243b5e', '#1f4d46', '#4a2f5e', '#5a3b25', '#2b3a67'];

function hashString(value: string): number {
  let hash = 0;
  for (let i = 0; i < value.length; i += 1) {
    hash = (hash * 31 + value.charCodeAt(i)) >>> 0;
  }
  return hash;
}

interface ProductIconProps {
  profile?: Pick<ProductProfile, 'name' | 'iconURL' | 'product'> | null;
  product?: string;
  className?: string;
}

/** Renders the uploaded product icon, falling back to a deterministic monogram SVG. */
export function ProductIcon({ profile, product, className = '' }: ProductIconProps) {
  const iconURL = profile?.iconURL;
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    setFailed(false);
  }, [iconURL]);

  if (iconURL && !failed) {
    return (
      <span className={`product-icon ${className}`}>
        <img src={iconURL} alt="" onError={() => setFailed(true)} />
      </span>
    );
  }

  const key = product || profile?.product || profile?.name || '?';
  const name = (profile?.name || key).trim();
  const letter = Array.from(name)[0]?.toUpperCase() ?? '?';
  const fill = PALETTE[hashString(key) % PALETTE.length];

  return (
    <span className={`product-icon ${className}`}>
      <svg viewBox="0 0 100 100" aria-hidden="true" focusable="false">
        <rect width="100" height="100" fill={fill} />
        <text
          x="50"
          y="53"
          textAnchor="middle"
          dominantBaseline="central"
          fontSize="46"
          fontWeight="700"
          fontFamily="-apple-system, BlinkMacSystemFont, 'SF Pro Display', 'PingFang SC', sans-serif"
          fill="#ffffff"
        >
          {letter}
        </text>
      </svg>
    </span>
  );
}
