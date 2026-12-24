import type { SVGProps } from 'react';

type IconProps = SVGProps<SVGSVGElement>;

function LineIcon({ children, ...props }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.8}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      focusable="false"
      {...props}
    >
      {children}
    </svg>
  );
}

export function IconLayers(props: IconProps) {
  return (
    <LineIcon {...props}>
      <path d="m12 3 9 5-9 5-9-5 9-5Z" />
      <path d="m3 13 9 5 9-5" />
    </LineIcon>
  );
}

export function IconUpload(props: IconProps) {
  return (
    <LineIcon strokeWidth={2} {...props}>
      <path d="M12 16V5" />
      <path d="m7.5 9.5 4.5-4.5 4.5 4.5" />
      <path d="M5 19h14" />
    </LineIcon>
  );
}

export function IconSliders(props: IconProps) {
  return (
    <LineIcon {...props}>
      <path d="M4 7h10M18 7h2M4 17h2M10 17h10" />
      <circle cx="16" cy="7" r="2" />
      <circle cx="8" cy="17" r="2" />
    </LineIcon>
  );
}

export function IconExternal(props: IconProps) {
  return (
    <LineIcon strokeWidth={2} {...props}>
      <path d="M7 17 17 7" />
      <path d="M9 7h8v8" />
    </LineIcon>
  );
}

export function IconSearch(props: IconProps) {
  return (
    <LineIcon strokeWidth={2} {...props}>
      <circle cx="11" cy="11" r="6.5" />
      <path d="m16 16 4.5 4.5" />
    </LineIcon>
  );
}

export function IconClose(props: IconProps) {
  return (
    <LineIcon strokeWidth={2} {...props}>
      <path d="M6 6l12 12M18 6 6 18" />
    </LineIcon>
  );
}

export function IconCheck(props: IconProps) {
  return (
    <LineIcon strokeWidth={2.4} {...props}>
      <path d="m5 12.5 4.5 4.5L19 7" />
    </LineIcon>
  );
}

export function IconChevronDown(props: IconProps) {
  return (
    <LineIcon strokeWidth={2.2} {...props}>
      <path d="m6 9 6 6 6-6" />
    </LineIcon>
  );
}

export function IconMac(props: IconProps) {
  return (
    <LineIcon {...props}>
      <rect x="3.5" y="4" width="17" height="11.5" rx="2.2" />
      <path d="M2 19.5h20" />
    </LineIcon>
  );
}

export function IconAndroid(props: IconProps) {
  return (
    <LineIcon {...props}>
      <path d="M7.5 10a4.5 4.5 0 0 1 9 0" />
      <path d="M8.2 6.6 6.8 5.2M15.8 6.6l1.4-1.4" />
      <rect x="7.5" y="10" width="9" height="8" rx="2" />
      <path d="M9 18v1.6M15 18v1.6" />
    </LineIcon>
  );
}

export function IconInfo(props: IconProps) {
  return (
    <LineIcon {...props}>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 11v5" />
      <circle cx="12" cy="7.8" r=".6" fill="currentColor" stroke="none" />
    </LineIcon>
  );
}

export function IconRollback(props: IconProps) {
  return (
    <LineIcon strokeWidth={2} {...props}>
      <path d="M4 10a8 8 0 1 1 2.3 6.3" />
      <path d="M4 5v5h5" />
    </LineIcon>
  );
}

export function IconLogout(props: IconProps) {
  return (
    <LineIcon {...props}>
      <path d="M10 5H6a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2h4" />
      <path d="M15 16l4-4-4-4" />
      <path d="M19 12H9" />
    </LineIcon>
  );
}

export function IconPlus(props: IconProps) {
  return (
    <LineIcon strokeWidth={2.4} {...props}>
      <path d="M12 5v14M5 12h14" />
    </LineIcon>
  );
}

export function IconDatabase(props: IconProps) {
  return (
    <LineIcon {...props}>
      <ellipse cx="12" cy="5.5" rx="7" ry="2.8" />
      <path d="M5 5.5v6.2c0 1.55 3.13 2.8 7 2.8s7-1.25 7-2.8V5.5" />
      <path d="M5 11.7v6.3c0 1.55 3.13 2.8 7 2.8s7-1.25 7-2.8v-6.3" />
    </LineIcon>
  );
}

export function IconTrash(props: IconProps) {
  return (
    <LineIcon {...props}>
      <path d="M4 7h16" />
      <path d="M9 7V4.8h6V7" />
      <path d="M6.5 7l.8 12h9.4l.8-12" />
      <path d="M10 10.5v5M14 10.5v5" />
    </LineIcon>
  );
}

export function IconCopy(props: IconProps) {
  return (
    <LineIcon {...props}>
      <rect x="8.5" y="8.5" width="11" height="11" rx="2" />
      <path d="M15.5 8.5V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v7.5a2 2 0 0 0 2 2h2.5" />
    </LineIcon>
  );
}

export function IconAnalytics(props: IconProps) {
  return (
    <LineIcon {...props}>
      <path d="M4 20h16" />
      <path d="M7.5 20v-6" />
      <path d="M12 20V5" />
      <path d="M16.5 20v-9" />
    </LineIcon>
  );
}

export function IconRefresh(props: IconProps) {
  return (
    <LineIcon {...props}>
      <path d="M20 11a8 8 0 0 0-13.7-5.3L4 8" />
      <path d="M4 4v4h4" />
      <path d="M4 13a8 8 0 0 0 13.7 5.3L20 16" />
      <path d="M20 20v-4h-4" />
    </LineIcon>
  );
}

/** Inline brand mark used on the login screen and empty states. */
export function BrandMark(props: IconProps) {
  return (
    <svg viewBox="0 0 120 120" aria-hidden="true" focusable="false" {...props}>
      <rect x="4" y="4" width="112" height="112" rx="28" fill="#1c2532" />
      <rect
        x="4.75"
        y="4.75"
        width="110.5"
        height="110.5"
        rx="27.25"
        fill="none"
        stroke="#ffffff"
        strokeOpacity=".14"
        strokeWidth="1.5"
      />
      <path
        d="M60 84V38"
        fill="none"
        stroke="#3a9dff"
        strokeWidth="8"
        strokeLinecap="round"
      />
      <path
        d="M40 56 60 36l20 20"
        fill="none"
        stroke="#eaf1fb"
        strokeWidth="8"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <path
        d="M36 94h48"
        fill="none"
        stroke="#2f95ff"
        strokeWidth="8"
        strokeLinecap="round"
      />
    </svg>
  );
}
