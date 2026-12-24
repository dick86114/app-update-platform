import { describe, expect, it } from 'vitest';
import {
  adoptionCheckpoints,
  aggregateRetention,
  checkVersionLabel,
  formatCount,
  formatDecimal,
  formatLatency,
  formatPercent,
  hasRetentionD14,
  isHeartbeatEmpty,
  sortChecks,
  sortDownloads,
  sortUpdateEvents,
  summarizeAdoption,
  widthRatio,
  widthShare,
} from './analytics';
import { emptySampleAnalytics, sampleAnalytics } from '../test/fakeAdmin';

describe('analytics formatting helpers', () => {
  it('formats counts, percentages, decimals and latency safely', () => {
    expect(formatCount(0)).toBe('0');
    expect(formatCount(1234567)).toBe('1,234,567');
    expect(formatCount(Number.NaN)).toBe('—');
    expect(formatPercent(0)).toBe('0%');
    expect(formatPercent(0.71)).toBe('71%');
    expect(formatPercent(90 / 130)).toBe('69.2%');
    expect(formatPercent(0.667)).toBe('66.7%');
    expect(formatDecimal(0.21, 2)).toBe('0.21');
    expect(formatDecimal(5 / 42, 2)).toBe('0.12');
    expect(formatDecimal(Number.NaN)).toBe('—');
    expect(formatLatency(null)).toBe('—');
    expect(formatLatency(18.5)).toBe('18.5 小时');
    expect(formatLatency(42)).toBe('42 小时');
    expect(widthRatio(5, 10)).toBe('50%');
    expect(widthRatio(0, 10)).toBe('0%');
    expect(widthRatio(5, 0)).toBe('0%');
    expect(widthShare(0.65)).toBe('65%');
    expect(widthShare(2)).toBe('100%');
    expect(widthShare(-1)).toBe('0%');
    expect(checkVersionLabel('unknown')).toBe('未知版本');
    expect(checkVersionLabel('')).toBe('未知版本');
    expect(checkVersionLabel('6.6.0')).toBe('v6.6.0');
    expect(checkVersionLabel('v6.6.0')).toBe('v6.6.0');
  });

  it('derives latest adoption rate and pending update share from the version distribution', () => {
    const summary = summarizeAdoption(sampleAnalytics().versionDistribution);
    expect(summary.totalInstalls).toBe(130);
    expect(summary.latestInstalls).toBe(90);
    expect(summary.outdatedInstalls).toBe(40);
    expect(summary.rate).toBeCloseTo(90 / 130, 5);
    expect(summary.pendingShare).toBeCloseTo(40 / 130, 5);
    expect(summary.byPlatform).toEqual([
      {
        platform: 'mac',
        activeInstalls: 84,
        latestInstalls: 60,
        outdatedInstalls: 24,
        rate: 60 / 84,
        pendingShare: 24 / 84,
      },
      {
        platform: 'android',
        activeInstalls: 46,
        latestInstalls: 30,
        outdatedInstalls: 16,
        rate: 30 / 46,
        pendingShare: 16 / 46,
      },
    ]);
    const empty = summarizeAdoption([]);
    expect(empty.rate).toBe(0);
    expect(empty.pendingShare).toBe(0);
    expect(empty.byPlatform).toEqual([]);
  });

  it('detects empty heartbeat samples per §§2.1 rules', () => {
    const sample = sampleAnalytics();
    expect(isHeartbeatEmpty(sample)).toBe(false);

    const empty = emptySampleAnalytics();
    expect(isHeartbeatEmpty(empty)).toBe(true);
    expect(isHeartbeatEmpty({ ...sample, telemetry: { installsKnown: 0, lastHeartbeatAt: null } })).toBe(
      true,
    );
    expect(
      isHeartbeatEmpty({
        ...sample,
        telemetry: { installsKnown: 5, lastHeartbeatAt: null },
      }),
    ).toBe(false);
    expect(
      isHeartbeatEmpty({
        ...empty,
        telemetry: { installsKnown: 3, lastHeartbeatAt: null },
        totals: { ...empty.totals, activeInstalls: { '1d': 0, '7d': 0, '30d': 0 } },
      }),
    ).toBe(true);
    expect(
      isHeartbeatEmpty({
        ...empty,
        telemetry: { installsKnown: 2, lastHeartbeatAt: null },
        totals: { ...empty.totals, activeInstalls: { '1d': 2, '7d': 2, '30d': 2 } },
      }),
    ).toBe(false);
  });

  it('aggregates retention windows, d14 detection, checkpoints and sorting', () => {
    const sample = sampleAnalytics();
    const cohorts = sample.retention.cohorts;
    expect(aggregateRetention(cohorts, 'd1')).toEqual({ eligible: 12, retained: 9, rate: 0.75 });
    expect(aggregateRetention(cohorts, 'd7')).toEqual({ eligible: 9, retained: 5, rate: 5 / 9 });
    expect(aggregateRetention(cohorts, 'd30')).toEqual({ eligible: 0, retained: 0, rate: 0 });
    expect(aggregateRetention(cohorts, 'd14')).toEqual({ eligible: 0, retained: 0, rate: 0 });
    expect(hasRetentionD14(sample)).toBe(false);
    expect(
      hasRetentionD14({
        ...sample,
        retention: {
          ...sample.retention,
          cohorts: cohorts.map((cohort) => ({
            ...cohort,
            d14: { eligible: 1, retained: 1, rate: 1 },
          })),
        },
      }),
    ).toBe(true);

    const mac = sample.adoption[0];
    const checkpoints = adoptionCheckpoints(mac);
    expect(checkpoints.map((item) => item.label)).toEqual(['D0', 'D1', 'D7']);
    expect(checkpoints[0].point).toEqual({ date: '2026-12-20', installs: 18, share: 0.35 });
    expect(checkpoints[1].point).toEqual({ date: '2026-12-21', installs: 30, share: 0.5 });
    expect(checkpoints[2].point).toBeNull();

    expect(sortDownloads(sample.downloads).map((row) => row.count)).toEqual([34, 18, 12]);
    expect(sortChecks(sample.checks).map((row) => row.count)).toEqual([120, 55, 35]);
    expect(sortUpdateEvents(sample.updateEvents).map((row) => row.count)).toEqual([14, 9, 4]);
  });
});
