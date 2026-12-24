import { THEME_OPTIONS, type ThemeMode } from '../lib/theme';

interface ThemeSwitchProps {
  value: ThemeMode;
  onChange: (mode: ThemeMode) => void;
  compact?: boolean;
}

export function ThemeSwitch({ value, onChange, compact = false }: ThemeSwitchProps) {
  return (
    <div className={`theme-switch ${compact ? 'theme-switch-compact' : ''}`}>
      <span className="theme-label">外观</span>
      <div className="seg seg-sm" role="group" aria-label="界面外观">
        {THEME_OPTIONS.map((option) => (
          <button
            key={option.value}
            type="button"
            className={`seg-btn ${value === option.value ? 'active' : ''}`}
            aria-pressed={value === option.value}
            onClick={() => onChange(option.value)}
          >
            {option.label}
          </button>
        ))}
      </div>
    </div>
  );
}
