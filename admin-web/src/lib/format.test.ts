import { describe, expect, it } from 'vitest';
import { cleanupReasonLabel } from './format';

describe('cleanupReasonLabel', () => {
  it('maps every backend reason code precisely', () => {
    expect(cleanupReasonLabel('exceeds_keep_versions')).toBe('超出保留数量');
    expect(cleanupReasonLabel('exceeds_keep_versions_and_days')).toBe('超出保留数量与天数');
    expect(cleanupReasonLabel('referenced_by_latest')).toBe('仍被 latest 引用');
    expect(cleanupReasonLabel('missing_published_at')).toBe('发布时间缺失，保守保留');
    expect(cleanupReasonLabel('invalid_published_at')).toBe('发布时间缺失，保守保留');
    expect(cleanupReasonLabel('latest_check_failed')).toBe('无法确认 latest 引用，保守保留');
  });

  it('passes through Chinese text and unknown codes, and falls back for legacy substrings', () => {
    expect(cleanupReasonLabel(undefined)).toBe('—');
    expect(cleanupReasonLabel('')).toBe('—');
    expect(cleanupReasonLabel('超出保留数量')).toBe('超出保留数量');
    expect(cleanupReasonLabel('something_new')).toBe('something_new');
    // Legacy substring fallbacks must not collapse compound / check-failed codes.
    expect(cleanupReasonLabel('exceeds_keep_versions_and_days ')).toBe('超出保留数量与天数');
    expect(cleanupReasonLabel('latest_check_failed ')).toBe('无法确认 latest 引用，保守保留');
    expect(cleanupReasonLabel('exceeds keepVersions')).toBe('超出保留数量');
    expect(cleanupReasonLabel('exceeds keepDays')).toBe('超出保留天数');
    expect(cleanupReasonLabel('referenced by latest')).toBe('仍被 latest 引用');
  });
});
