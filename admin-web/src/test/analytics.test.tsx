import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import App from '../App';
import {
  createSampleAdmin,
  emptySampleAnalytics,
  FakeXMLHttpRequest,
  makeRelease,
  sampleAnalytics,
  sampleProduct,
  type FakeAdminServer,
} from './fakeAdmin';

let server: FakeAdminServer;

beforeEach(() => {
  server = createSampleAdmin();
  vi.stubGlobal('fetch', server.fetch);
  FakeXMLHttpRequest.server = server;
  FakeXMLHttpRequest.instances = [];
  FakeXMLHttpRequest.gate = null;
  vi.stubGlobal('XMLHttpRequest', FakeXMLHttpRequest);
});

type User = ReturnType<typeof userEvent.setup>;

async function loginAs(user: User): Promise<void> {
  render(<App />);
  const input = await screen.findByLabelText('管理口令');
  await user.type(input, server.token);
  await user.click(screen.getByRole('button', { name: '登录' }));
  await screen.findByRole('button', { name: '编辑 v6.5.8（macOS · stable）' });
}

async function openAnalytics(user: User): Promise<void> {
  await loginAs(user);
  await user.click(screen.getByRole('button', { name: '数据统计' }));
  await screen.findByRole('heading', { name: '数据统计' });
  await screen.findByRole('region', { name: '概览' });
}

function analyticsCalls(): string[] {
  return server.calls
    .filter((call) => call.method === 'GET' && call.path.includes('/analytics'))
    .map((call) => call.path);
}

function region(name: string): HTMLElement {
  return screen.getByRole('region', { name });
}

function findRow(table: HTMLElement, text: string): HTMLElement {
  const row = within(table)
    .getAllByRole('row')
    .find((item) => item.textContent?.includes(text));
  if (!row) throw new Error(`row containing "${text}" not found`);
  return row;
}

function cardFor(container: HTMLElement, label: string): HTMLElement {
  for (const labelEl of within(container).getAllByText(label)) {
    const card = labelEl.closest('.stat-card');
    if (card) return card as HTMLElement;
  }
  throw new Error(`stat card for "${label}" not found`);
}

describe('analytics dashboard overview and sections', () => {
  it('loads analytics with days=30, shows sample/privacy notices and overview metrics', async () => {
    const user = userEvent.setup();
    await openAnalytics(user);

    expect(analyticsCalls()).toEqual(['/products/mytoken/analytics?days=30']);

    expect(
      screen.getByText('活跃/版本/留存为已开启匿名统计的样本 · 下载/检查为服务端请求计数'),
    ).toBeInTheDocument();
    expect(screen.getByText(/不含账号、密钥、用量与个人数据/)).toBeInTheDocument();
    expect(screen.getAllByText(/DIST_SERVE_STATIC=false/).length).toBeGreaterThan(0);
    expect(screen.getByText(/最后更新：2026-12-24 12:00 UTC/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '30 天' })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByRole('button', { name: '7 天' })).toHaveAttribute('aria-pressed', 'false');

    const overview = region('概览');
    expect(within(overview).getByText('DAU')).toBeInTheDocument();
    expect(within(overview).getByText('42')).toBeInTheDocument();
    expect(within(overview).getByText('WAU')).toBeInTheDocument();
    expect(within(overview).getByText('88')).toBeInTheDocument();
    expect(within(overview).getByText('MAU')).toBeInTheDocument();
    expect(within(overview).getByText('140')).toBeInTheDocument();
    expect(within(overview).getByText('DAU/MAU 粘性')).toBeInTheDocument();
    expect(within(overview).getByText('32%')).toBeInTheDocument();
    expect(within(overview).getByText('新增设备')).toBeInTheDocument();
    expect(within(overview).getByText('12')).toBeInTheDocument();
    expect(within(overview).getByText('回访设备')).toBeInTheDocument();
    expect(within(overview).getByText('118')).toBeInTheDocument();
    expect(within(overview).getByText('沉默设备（30 天）')).toBeInTheDocument();
    expect(within(overview).getByText('18')).toBeInTheDocument();
    expect(within(overview).getByText('更新次数')).toBeInTheDocument();
    expect(within(overview).getByText('27')).toBeInTheDocument();
    expect(within(overview).getByText('下载次数')).toBeInTheDocument();
    expect(within(overview).getByText('64')).toBeInTheDocument();
    expect(within(overview).getByText('检查次数')).toBeInTheDocument();
    expect(within(overview).getByText('210')).toBeInTheDocument();
    expect(within(overview).getByText('最新版本采用率')).toBeInTheDocument();
    expect(within(overview).getByText('64.3%')).toBeInTheDocument();
    expect(within(overview).getByText('macOS 65.2% · Android 65.2% · linux —')).toBeInTheDocument();
    expect(within(overview).getByText('待更新设备占比')).toBeInTheDocument();
    // 24 (mac 6.5.9) + 16 (android 6.5.8) = 40; preview (8) and linux (2) are not outdated.
    expect(within(overview).getByText('29%')).toBeInTheDocument();
    expect(
      within(overview).getByText('未更新到最新版本：40 / 138 台（仅含已知 latest 平台）'),
    ).toBeInTheDocument();

    // every dashboard panel is present
    expect(region('活跃与留存')).toBeInTheDocument();
    expect(region('版本与更新采用')).toBeInTheDocument();
    expect(region('更新漏斗')).toBeInTheDocument();
    expect(region('下载与检查排行')).toBeInTheDocument();
    expect(region('旧版本滞留')).toBeInTheDocument();
    expect(region('用户画像')).toBeInTheDocument();
    // spinner/loading is gone, no empty-heartbeat banner for populated data
    expect(screen.queryByText('暂无匿名统计心跳样本')).toBeNull();
  });

  it('renders daily trend chart, accessible table and metric switching', async () => {
    const user = userEvent.setup();
    await openAnalytics(user);
    const activity = region('活跃与留存');

    const chart = within(activity).getByRole('img', { name: /每日活跃趋势图/ });
    expect(chart).toHaveAttribute('aria-label', expect.stringContaining('峰值 59 活跃设备'));
    expect(chart).toHaveAttribute('aria-label', expect.stringContaining('最后一日 42 活跃设备'));
    expect(chart).toHaveAttribute('aria-label', expect.stringContaining('2026-11-25 至 2026-12-24'));

    await user.click(within(activity).getByText('查看每日数据表'));
    const trendTable = within(activity).getByRole('table', {
      name: /每日活跃趋势逐日数据/,
    });
    const lastDay = findRow(trendTable, '2026-12-24');
    expect(within(lastDay).getByText('26')).toBeInTheDocument();
    expect(within(lastDay).getByText('16')).toBeInTheDocument();
    expect(within(lastDay).getByText('42')).toBeInTheDocument();

    const metricGroup = within(activity).getByRole('group', { name: '趋势指标' });
    await user.click(within(metricGroup).getByRole('button', { name: '更新' }));
    expect(
      within(activity).getByRole('img', { name: /每日更新趋势图/ }),
    ).toBeInTheDocument();
    const updateRow = findRow(
      within(activity).getByRole('table', { name: /每日更新趋势逐日数据/ }),
      '2026-12-24',
    );
    expect(within(updateRow).getByText('5')).toBeInTheDocument();

    await user.click(within(metricGroup).getByRole('button', { name: '下载' }));
    expect(
      within(activity).getByRole('img', { name: /每日下载趋势图/ }),
    ).toBeInTheDocument();
    await user.click(within(metricGroup).getByRole('button', { name: '检查' }));
    expect(
      within(activity).getByRole('img', { name: /每日检查趋势图/ }),
    ).toBeInTheDocument();
    expect(within(metricGroup).getByRole('button', { name: '检查' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
  });

  it('renders retention summary cards and cohort heat table with eligible/retained/rate', async () => {
    const user = userEvent.setup();
    await openAnalytics(user);
    const activity = region('活跃与留存');

    const d1Card = cardFor(activity, 'D1 留存率');
    expect(within(d1Card).getByText('75%')).toBeInTheDocument();
    expect(within(d1Card).getByText('9 / 12 台（retained/eligible）')).toBeInTheDocument();
    const d7Card = cardFor(activity, 'D7 留存率');
    expect(within(d7Card).getByText('56%')).toBeInTheDocument();
    expect(within(d7Card).getByText('5 / 9 台（retained/eligible）')).toBeInTheDocument();
    const d14Card = cardFor(activity, 'D14 留存率');
    expect(within(d14Card).getByText('40%')).toBeInTheDocument();
    expect(within(d14Card).getByText('2 / 5 台（retained/eligible）')).toBeInTheDocument();
    const d30Card = cardFor(activity, 'D30 留存率');
    expect(within(d30Card).getByText('0%')).toBeInTheDocument();
    expect(within(d30Card).getByText('0 / 0 台（retained/eligible）')).toBeInTheDocument();

    const table = within(activity).getByRole('table', { name: /新装队列留存表/ });
    expect(within(table).getByText('队列日期')).toBeInTheDocument();
    expect(within(table).getByText('D14')).toBeInTheDocument();
    const firstCohort = findRow(table, '2026-12-10');
    expect(within(firstCohort).getByText('5')).toBeInTheDocument();
    expect(within(firstCohort).getByText('80%')).toBeInTheDocument();
    expect(within(firstCohort).getByText('4/5')).toBeInTheDocument();
    expect(within(firstCohort).getByText('60%')).toBeInTheDocument();
    expect(within(firstCohort).getByText('3/5')).toBeInTheDocument();
    expect(within(firstCohort).getByText('40%')).toBeInTheDocument();
    expect(within(firstCohort).getByText('2/5')).toBeInTheDocument();
    expect(within(firstCohort).getByText('—')).toBeInTheDocument();
    expect(within(firstCohort).getByText('0/0')).toBeInTheDocument();
    const recentCohort = findRow(table, '2026-12-20');
    expect(within(recentCohort).getByText('66.7%')).toBeInTheDocument();
    expect(within(recentCohort).getByText('2/3')).toBeInTheDocument();
  });

  it('renders version distribution, adoption curve with version switching, update rhythm, transitions and latency', async () => {
    const user = userEvent.setup();
    await openAnalytics(user);
    const versions = region('版本与更新采用');

    expect(within(versions).getByText(/macOS v6\.6\.0/)).toBeInTheDocument();
    expect(within(versions).getByText(/Android v6\.6\.0/)).toBeInTheDocument();

    const distribution = within(versions).getByRole('table', { name: /版本分布（版本/ });
    const latestRow = findRow(distribution, 'v6.6.0');
    expect(within(latestRow).getByText('60')).toBeInTheDocument();
    expect(within(latestRow).getByText('65.2%')).toBeInTheDocument();
    expect(within(latestRow).getByText('最新版本')).toBeInTheDocument();
    expect(within(latestRow).queryByText('待更新')).toBeNull();
    const outdatedMac = findRow(distribution, 'v6.5.9');
    expect(within(outdatedMac).getByText('macOS')).toBeInTheDocument();
    expect(within(outdatedMac).getByText('24')).toBeInTheDocument();
    expect(within(outdatedMac).getByText('26.1%')).toBeInTheDocument();
    expect(within(outdatedMac).getByText('待更新')).toBeInTheDocument();
    const outdatedAndroid = findRow(distribution, 'v6.5.8');
    expect(within(outdatedAndroid).getByText('Android')).toBeInTheDocument();
    expect(within(outdatedAndroid).getByText('16')).toBeInTheDocument();
    expect(within(outdatedAndroid).getByText('34.8%')).toBeInTheDocument();
    // Preview ahead of latest is neither latest nor outdated.
    const previewRow = findRow(distribution, 'v6.7.0-preview.1');
    expect(within(previewRow).getByText('macOS')).toBeInTheDocument();
    expect(within(previewRow).getByText('8')).toBeInTheDocument();
    expect(within(previewRow).getByText('8.7%')).toBeInTheDocument();
    expect(within(previewRow).queryByText('最新版本')).toBeNull();
    expect(within(previewRow).queryByText('待更新')).toBeNull();
    // Platform without a known stable latest is still not marked outdated.
    const linuxRow = findRow(distribution, 'v1.0.0');
    expect(within(linuxRow).getByText('linux')).toBeInTheDocument();
    expect(within(linuxRow).getByText('2')).toBeInTheDocument();
    expect(within(linuxRow).getByText('100%')).toBeInTheDocument();
    expect(within(linuxRow).queryByText('最新版本')).toBeNull();
    expect(within(linuxRow).queryByText('待更新')).toBeNull();

    const selector = within(versions).getByLabelText('选择版本');
    expect(selector).toHaveValue('mac/6.6.0');
    expect(within(versions).getByText('share24h 42%')).toBeInTheDocument();
    expect(within(versions).getByText('share7d 71%')).toBeInTheDocument();
    expect(within(versions).getByText('当前占比 71%')).toBeInTheDocument();
    const checkpoints = within(versions).getByLabelText('D0 / D1 / D7 采用检查点');
    expect(within(checkpoints).getByText('D0')).toBeInTheDocument();
    expect(within(checkpoints).getByText('18 台')).toBeInTheDocument();
    expect(within(checkpoints).getByText('D1')).toBeInTheDocument();
    expect(within(checkpoints).getByText('30 台')).toBeInTheDocument();
    expect(within(checkpoints).getByText('D7')).toBeInTheDocument();
    expect(within(checkpoints).getByText('—')).toBeInTheDocument();
    expect(
      within(versions).getByRole('img', { name: /v6\.6\.0（macOS）发布后采用曲线/ }),
    ).toBeInTheDocument();

    await user.click(within(versions).getByText('查看采用数据表'));
    const adoptionTable = within(versions).getByRole('table', {
      name: /v6\.6\.0（macOS）\s*发布后每日采用/,
    });
    const d0Row = findRow(adoptionTable, 'D0');
    expect(within(d0Row).getByText('2026-12-20')).toBeInTheDocument();
    expect(within(d0Row).getByText('18')).toBeInTheDocument();
    expect(within(d0Row).getByText('35%')).toBeInTheDocument();

    await user.selectOptions(selector, 'android/6.6.0');
    expect(
      within(versions).getByRole('img', { name: /v6\.6\.0（Android）发布后采用曲线/ }),
    ).toBeInTheDocument();
    expect(within(versions).getByText('share24h 38%')).toBeInTheDocument();
    expect(within(versions).getByText('share7d 65%')).toBeInTheDocument();
    const androidCheckpoints = within(versions).getByLabelText('D0 / D1 / D7 采用检查点');
    expect(within(androidCheckpoints).getByText('12 台')).toBeInTheDocument();
    expect(within(androidCheckpoints).getByText('20 台')).toBeInTheDocument();

    // update rhythm
    expect(within(versions).getByText(/窗口内共 27 次更新/)).toBeInTheDocument();
    expect(within(versions).getByText(/每活跃设备平均 0\.21 次/)).toBeInTheDocument();
    const totalUpdatesCard = cardFor(versions, '更新总次数');
    expect(within(totalUpdatesCard).getByText('27')).toBeInTheDocument();
    const perActiveCard = cardFor(versions, '每活跃设备更新次数');
    expect(within(perActiveCard).getByText('0.21')).toBeInTheDocument();
    const rhythmTable = within(versions).getByRole('table', { name: /每日更新节奏/ });
    const lastRhythm = findRow(rhythmTable, '2026-12-24');
    expect(within(lastRhythm).getByText('5')).toBeInTheDocument();
    expect(within(lastRhythm).getByText('0.12')).toBeInTheDocument();

    // update transitions
    const eventsTable = within(versions).getByRole('table', { name: /Top 版本迁移/ });
    const topEvent = findRow(eventsTable, 'v6.5.9 → v6.6.0');
    expect(within(topEvent).getByText('macOS')).toBeInTheDocument();
    expect(within(topEvent).getByText('14')).toBeInTheDocument();
    expect(within(topEvent).getByText('51.9%')).toBeInTheDocument();

    // adoption latency
    expect(within(versions).getByText('p50 采用时延')).toBeInTheDocument();
    expect(within(versions).getByText('18.5 小时')).toBeInTheDocument();
    expect(within(versions).getByText('p75 采用时延')).toBeInTheDocument();
    expect(within(versions).getByText('42 小时')).toBeInTheDocument();
    expect(within(versions).getByText('p90 采用时延')).toBeInTheDocument();
    expect(within(versions).getByText('96 小时')).toBeInTheDocument();
  });

  it('renders update funnel with caliber note, downloads/checks rankings, stale versions and profile tables', async () => {
    const user = userEvent.setup();
    await openAnalytics(user);

    const funnel = region('更新漏斗');
    expect(within(funnel).getAllByText(/不可直接相除/).length).toBe(2);
    expect(within(funnel).getByText('检查请求（checks）')).toBeInTheDocument();
    expect(within(funnel).getByText('210')).toBeInTheDocument();
    expect(within(funnel).getByText('下载请求（downloads）')).toBeInTheDocument();
    expect(within(funnel).getByText('64')).toBeInTheDocument();
    expect(within(funnel).getByText('迁移设备数（updatedDevices）')).toBeInTheDocument();
    expect(within(funnel).getByText('23')).toBeInTheDocument();
    expect(within(funnel).getByText('新装最新版设备数（firstLaunchNewVersion）')).toBeInTheDocument();
    expect(within(funnel).getByText('8')).toBeInTheDocument();

    const downloadRegion = region('下载与检查排行');
    const downloadsTable = within(downloadRegion).getByRole('table', { name: /安装包下载排行/ });
    const bundleRow = findRow(downloadsTable, 'MyToken-6.6.0-arm64.dmg');
    expect(within(bundleRow).getByText('v6.6.0')).toBeInTheDocument();
    expect(within(bundleRow).getByText('macOS')).toBeInTheDocument();
    expect(within(bundleRow).getByText('34')).toBeInTheDocument();
    expect(within(bundleRow).getByText('22')).toBeInTheDocument();
    expect(within(bundleRow).getByText('12')).toBeInTheDocument();
    expect(within(bundleRow).getByText('2026-12-24 09:30 UTC')).toBeInTheDocument();

    const checksTable = within(downloadRegion).getByRole('table', { name: /更新检查请求排行/ });
    const checkRow = findRow(checksTable, 'v6.6.0');
    expect(within(checkRow).getByText('macOS')).toBeInTheDocument();
    expect(within(checkRow).getByText('100')).toBeInTheDocument();
    expect(within(checkRow).getByText('47.6%')).toBeInTheDocument();
    const unknownCheck = findRow(checksTable, '未知版本');
    expect(within(unknownCheck).getByText('Android')).toBeInTheDocument();
    expect(within(unknownCheck).getByText('30')).toBeInTheDocument();
    expect(within(unknownCheck).getByText('14.3%')).toBeInTheDocument();

    const staleRegion = region('旧版本滞留');
    const staleTable = within(staleRegion).getByRole('table', { name: /旧版本滞留/ });
    const staleMac = findRow(staleTable, 'v6.5.9');
    expect(within(staleMac).getByText('macOS')).toBeInTheDocument();
    expect(within(staleMac).getByText('24')).toBeInTheDocument();
    expect(within(staleMac).getByText('26.1%')).toBeInTheDocument();
    expect(within(staleMac).getByText('落后 1 个版本')).toBeInTheDocument();
    expect(within(staleMac).getByText('2026-12-10 03:00 UTC')).toBeInTheDocument();
    expect(within(staleMac).getByText('已发布 14 天')).toBeInTheDocument();
    // Missing releasedAt (manifest cleaned up): both date and days render "—".
    const staleNoRelease = findRow(staleTable, 'v6.4.0');
    expect(within(staleNoRelease).getByText('macOS')).toBeInTheDocument();
    expect(within(staleNoRelease).getByText('3')).toBeInTheDocument();
    expect(within(staleNoRelease).getByText('落后 2 个版本')).toBeInTheDocument();
    expect(within(staleNoRelease).getAllByText('—')).toHaveLength(2);
    expect(within(staleNoRelease).queryByText(/已发布/)).toBeNull();
    expect(within(staleNoRelease).queryByText(/0 天/)).toBeNull();

    const profile = region('用户画像');
    const platformTable = within(profile).getByRole('table', { name: /平台分布/ });
    const macPlatform = findRow(platformTable, 'macOS');
    expect(within(macPlatform).getByText('84')).toBeInTheDocument();
    expect(within(macPlatform).getByText('65%')).toBeInTheDocument();
    const archTable = within(profile).getByRole('table', { name: /架构分布/ });
    const armRow = findRow(archTable, 'Apple Silicon (arm64)');
    expect(within(armRow).getByText('70')).toBeInTheDocument();
    expect(within(armRow).getByText('83%')).toBeInTheDocument();
    const osTable = within(profile).getByRole('table', { name: /系统版本分布/ });
    const osRow = findRow(osTable, '26.1');
    expect(within(osRow).getByText('50')).toBeInTheDocument();
    expect(within(osRow).getByText('60%')).toBeInTheDocument();
    const localeTable = within(profile).getByRole('table', { name: /语言分布/ });
    const zhRow = findRow(localeTable, 'zh-CN');
    expect(within(zhRow).getByText('90')).toBeInTheDocument();
    expect(within(zhRow).getByText('69%')).toBeInTheDocument();
  });

  it('renders D14 retention from the payload (overriding default sample values)', async () => {
    const product = server.products.get('mytoken')!;
    product.analytics = (days) => {
      const base = sampleAnalytics('mytoken', days);
      return {
        ...base,
        retention: {
          cohorts: base.retention.cohorts.map((cohort) => ({
            ...cohort,
            d14: { eligible: cohort.newInstalls, retained: 3, rate: 0.6 },
          })),
          d1Rate: 0.75,
          d7Rate: 0.56,
          d14Rate: 0.5,
          d30Rate: 0,
        },
      };
    };
    const user = userEvent.setup();
    await openAnalytics(user);
    const activity = region('活跃与留存');
    const d14Card = cardFor(activity, 'D14 留存率');
    expect(within(d14Card).getByText('50%')).toBeInTheDocument();
    const table = within(activity).getByRole('table', { name: /新装队列留存表/ });
    expect(within(table).getByText('D14')).toBeInTheDocument();
    const firstCohort = findRow(table, '2026-12-10');
    // 60% and 3/5 appear for both D7 and D14 in this cohort.
    expect(within(firstCohort).getAllByText('60%').length).toBe(2);
    expect(within(firstCohort).getAllByText('3/5').length).toBe(2);
  });

  it('hides D14 column/cards when the backend omits d14 and d14Rate', async () => {
    const product = server.products.get('mytoken')!;
    product.analytics = (days) => {
      const base = sampleAnalytics('mytoken', days);
      return {
        ...base,
        retention: {
          cohorts: base.retention.cohorts.map(({ d14: _d14, ...rest }) => rest),
          d1Rate: 0.75,
          d7Rate: 0.56,
          d30Rate: 0,
        },
      };
    };
    const user = userEvent.setup();
    await openAnalytics(user);
    const activity = region('活跃与留存');
    expect(within(activity).queryByText('D14 留存率')).toBeNull();
    const table = within(activity).getByRole('table', { name: /新装队列留存表/ });
    expect(within(table).queryByText('D14')).toBeNull();
  });

  it('shows 0% adoption and — pending share when no platform has a known latest version', async () => {
    const product = server.products.get('mytoken')!;
    product.analytics = (days) => {
      const base = sampleAnalytics('mytoken', days);
      return {
        ...base,
        latestVersions: {},
        versionDistribution: [
          {
            version: '6.7.0-preview.1',
            platform: 'mac',
            installs: 10,
            share: 1,
            isLatest: false,
            outdated: false,
          },
          {
            version: '6.6.0',
            platform: 'android',
            installs: 5,
            share: 1,
            isLatest: false,
            outdated: false,
          },
        ],
      };
    };
    const user = userEvent.setup();
    await openAnalytics(user);
    const overview = region('概览');
    const adoptionCard = cardFor(overview, '最新版本采用率');
    expect(within(adoptionCard).getByText('0%')).toBeInTheDocument();
    expect(within(adoptionCard).getByText('macOS — · Android —')).toBeInTheDocument();
    const pendingCard = cardFor(overview, '待更新设备占比');
    expect(within(pendingCard).getByText('—')).toBeInTheDocument();
    expect(
      within(pendingCard).getByText('暂无已知最新版本（无法计算待更新占比）'),
    ).toBeInTheDocument();
    expect(within(pendingCard).queryByText('100%')).toBeNull();

    const versions = region('版本与更新采用');
    expect(within(versions).getByText(/最新版本：\s*暂无发布记录/)).toBeInTheDocument();
    const distribution = within(versions).getByRole('table', { name: /版本分布（版本/ });
    expect(within(distribution).queryByText('最新版本')).toBeNull();
    expect(within(distribution).queryByText('待更新')).toBeNull();
    const previewRow = findRow(distribution, 'v6.7.0-preview.1');
    expect(within(previewRow).queryByText('待更新')).toBeNull();
    expect(within(previewRow).getByText('10')).toBeInTheDocument();
  });

  it('computes adoption D-offsets from publishedAt for clamped old releases', async () => {
    const product = server.products.get('mytoken')!;
    product.analytics = (days) => {
      const base = sampleAnalytics('mytoken', days);
      return {
        ...base,
        adoption: [
          {
            version: '6.4.0',
            platform: 'mac',
            publishedAt: '2025-10-01T03:00:00Z',
            daysSinceRelease: 449,
            installs: 4,
            shareOfActive: 0.05,
            share24h: 0.1,
            share7d: 0.2,
            dailyInstalls: [
              { date: '2025-11-20', installs: 2, share: 0.02 },
              { date: '2025-11-21', installs: 3, share: 0.03 },
              { date: '2025-11-22', installs: 4, share: 0.04 },
            ],
          },
        ],
      };
    };
    const user = userEvent.setup();
    await openAnalytics(user);
    const versions = region('版本与更新采用');
    expect(within(versions).getByLabelText('选择版本')).toHaveValue('mac/6.4.0');

    // Series starts at D50 (400-day retention clamp): D0/D1/D7 are outside the window.
    const checkpoints = within(versions).getByRole('group', {
      name: 'D0 / D1 / D7 采用检查点',
    });
    expect(within(checkpoints).getAllByText('—')).toHaveLength(3);
    expect(within(checkpoints).queryByText(/台/)).toBeNull();
    expect(within(checkpoints).getByText('D0')).toBeInTheDocument();
    expect(within(checkpoints).getByText('D7')).toBeInTheDocument();

    const chart = within(versions).getByRole('img', { name: /v6\.4\.0（macOS）发布后采用曲线/ });
    expect(chart).toHaveAttribute('aria-label', expect.stringContaining('窗口自发布后 D50 起'));
    expect(versions.querySelectorAll('.svg-marker-label')).toHaveLength(0);
    expect(versions.querySelectorAll('.svg-marker-line')).toHaveLength(0);

    await user.click(within(versions).getByText('查看采用数据表'));
    const adoptionTable = within(versions).getByRole('table', {
      name: /v6\.4\.0（macOS）\s*发布后每日采用/,
    });
    const firstRow = findRow(adoptionTable, '2025-11-20');
    expect(within(firstRow).getByText('D50')).toBeInTheDocument();
    expect(within(firstRow).getByText('2')).toBeInTheDocument();
    expect(within(firstRow).getByText('2%')).toBeInTheDocument();
    expect(within(findRow(adoptionTable, '2025-11-21')).getByText('D51')).toBeInTheDocument();
    const lastRow = findRow(adoptionTable, '2025-11-22');
    expect(within(lastRow).getByText('D52')).toBeInTheDocument();
    expect(within(lastRow).getByText('4')).toBeInTheDocument();
    expect(within(lastRow).getByText('4%')).toBeInTheDocument();
  });
});

describe('analytics range switching, refresh, product switching and errors', () => {
  it('re-requests with days=7/30/90/180, keeps aria-pressed in sync and refreshes', async () => {
    const user = userEvent.setup();
    await openAnalytics(user);
    expect(analyticsCalls()).toEqual(['/products/mytoken/analytics?days=30']);

    await user.click(screen.getByRole('button', { name: '7 天' }));
    await waitFor(() =>
      expect(analyticsCalls()).toEqual([
        '/products/mytoken/analytics?days=30',
        '/products/mytoken/analytics?days=7',
      ]),
    );
    await screen.findByRole('region', { name: '概览' });
    expect(screen.getByRole('button', { name: '7 天' })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByText(/当前窗口为最近 7 天/)).toBeInTheDocument();
    expect(screen.getByText(/7 天窗口/)).toBeInTheDocument();
    expect(
      screen.getByRole('img', { name: /每日活跃趋势图：7 天（2026-12-18 至 2026-12-24）/ }),
    ).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: '90 天' }));
    await waitFor(() =>
      expect(analyticsCalls()).toContain('/products/mytoken/analytics?days=90'),
    );
    await screen.findByRole('region', { name: '概览' });
    expect(screen.getByRole('button', { name: '90 天' })).toHaveAttribute('aria-pressed', 'true');

    await user.click(screen.getByRole('button', { name: '180 天' }));
    await waitFor(() =>
      expect(analyticsCalls()).toContain('/products/mytoken/analytics?days=180'),
    );
    await screen.findByRole('region', { name: '概览' });
    expect(screen.getByRole('button', { name: '180 天' })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByText(/180 天窗口/)).toBeInTheDocument();

    const before = analyticsCalls().length;
    await user.click(screen.getByRole('button', { name: '刷新' }));
    await waitFor(() => expect(analyticsCalls().length).toBe(before + 1));
    expect(analyticsCalls()[analyticsCalls().length - 1]).toBe(
      '/products/mytoken/analytics?days=180',
    );
    expect(await screen.findByRole('region', { name: '概览' })).toBeInTheDocument();
  });

  it('shows a toast and keeps data when a manual refresh fails', async () => {
    const user = userEvent.setup();
    await openAnalytics(user);
    server.setFailure(500, 'internal_error', 'boom', {
      method: 'GET',
      pathIncludes: '/analytics',
    });
    await user.click(screen.getByRole('button', { name: '刷新' }));
    expect(await screen.findByText('服务端内部错误，请稍后重试。')).toBeInTheDocument();
    expect(screen.getByRole('region', { name: '概览' })).toBeInTheDocument();
  });

  it('fetches analytics for the switched product and shows its values', async () => {
    const other = sampleProduct();
    other.product = 'other';
    other.profile = { ...other.profile, product: 'other', name: 'OtherApp' };
    other.releases = [
      makeRelease({
        product: 'other',
        platform: 'mac',
        channel: 'stable',
        version: '1.0.0',
        isLatest: true,
      }),
    ];
    other.analytics = (days) => {
      const base = sampleAnalytics('other', days, '2026-12-24T13:00:00Z');
      return {
        ...base,
        totals: {
          ...base.totals,
          activeInstalls: { '1d': 999, '7d': 1000, '30d': 1200 },
          stickinessDauMau: 0.8325,
        },
      };
    };
    server.products.set('other', other);

    const user = userEvent.setup();
    await openAnalytics(user);
    expect(within(region('概览')).getByText('42')).toBeInTheDocument();

    const productButton = screen.getByRole('button', { name: /mytoken/ });
    await user.click(productButton);
    await user.click(screen.getByRole('menuitemradio', { name: /OtherApp/ }));

    await waitFor(() =>
      expect(analyticsCalls()).toContain('/products/other/analytics?days=30'),
    );
    await screen.findByRole('region', { name: '概览' });
    await waitFor(() =>
      expect(within(region('概览')).getByText('999')).toBeInTheDocument(),
    );
    expect(within(region('概览')).getByText('83.3%')).toBeInTheDocument();
    expect(screen.getByText(/最后更新：2026-12-24 13:00 UTC/)).toBeInTheDocument();
  });

  it('shows the empty heartbeat state while still rendering download/check data', async () => {
    const product = server.products.get('mytoken')!;
    product.analytics = emptySampleAnalytics();
    const user = userEvent.setup();
    await openAnalytics(user);

    expect(
      screen.getByText(
        '用户开启「匿名使用统计」后开始显示活跃/版本/更新数据；下载与检查统计已实时可用。',
      ),
    ).toBeInTheDocument();
    expect(screen.getByText('暂无匿名统计心跳样本')).toBeInTheDocument();

    const overview = region('概览');
    expect(within(overview).getAllByText('0%').length).toBeGreaterThanOrEqual(2);
    const emptyAdoptionCard = cardFor(overview, '最新版本采用率');
    expect(within(emptyAdoptionCard).getByText('0%')).toBeInTheDocument();
    const emptyPendingCard = cardFor(overview, '待更新设备占比');
    expect(within(emptyPendingCard).getByText('—')).toBeInTheDocument();
    expect(within(emptyPendingCard).queryByText('100%')).toBeNull();

    // sample-only sections show empty messages
    expect(within(region('活跃与留存')).getByText(/暂无匿名统计样本数据/)).toBeInTheDocument();
    expect(within(region('活跃与留存')).getByText(/暂无可计算的留存队列/)).toBeInTheDocument();
    expect(within(region('版本与更新采用')).getByText('暂无版本分布样本数据。')).toBeInTheDocument();
    expect(
      within(region('版本与更新采用')).getByText(/暂无版本采用曲线数据/),
    ).toBeInTheDocument();
    expect(within(region('旧版本滞留')).getByText('暂无匿名统计样本数据。')).toBeInTheDocument();

    // download/check data from server counts stays visible
    const downloadsRegion = region('下载与检查排行');
    const downloadsTable = within(downloadsRegion).getByRole('table', { name: /安装包下载排行/ });
    expect(within(downloadsTable).getByText('MyToken-6.6.0-arm64.dmg')).toBeInTheDocument();
    const bundleRow = findRow(downloadsTable, 'MyToken-6.6.0-arm64.dmg');
    expect(within(bundleRow).getByText('12')).toBeInTheDocument();
    const checksTable = within(downloadsRegion).getByRole('table', { name: /更新检查请求排行/ });
    const checkRow = findRow(checksTable, 'v6.6.0');
    expect(within(checkRow).getByText('30')).toBeInTheDocument();
    const funnel = region('更新漏斗');
    expect(within(funnel).getByText('检查请求（checks）')).toBeInTheDocument();
    expect(within(funnel).getByText('30')).toBeInTheDocument();
    expect(within(funnel).getByText('12')).toBeInTheDocument();

    // support trend metric still works for download requests (non-sample)
    const metricGroup = within(region('活跃与留存')).getByRole('group', { name: '趋势指标' });
    await user.click(within(metricGroup).getByRole('button', { name: '下载' }));
    expect(
      within(region('活跃与留存')).getByRole('img', { name: /每日下载趋势图/ }),
    ).toBeInTheDocument();
  });

  it('shows a retryable error state and maps analytics error codes', async () => {
    const user = userEvent.setup();
    await loginAs(user);
    server.setFailure(500, 'internal_error', 'boom', {
      method: 'GET',
      pathIncludes: '/analytics',
    });
    await user.click(screen.getByRole('button', { name: '数据统计' }));
    expect(await screen.findByRole('heading', { name: '无法加载数据统计' })).toBeInTheDocument();
    expect(screen.getByText('服务端内部错误，请稍后重试。')).toBeInTheDocument();
    expect(screen.queryByRole('region', { name: '概览' })).toBeNull();

    server.setFailure(400, 'invalid_days', 'bad days', {
      method: 'GET',
      pathIncludes: '/analytics',
    });
    await user.click(screen.getByRole('button', { name: '重试' }));
    expect(
      await screen.findByText('统计范围不合法：请选择 7/30/90/180 天（服务端支持 1–365 天）。'),
    ).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: '无法加载数据统计' })).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: '重试' }));
    expect(await screen.findByRole('region', { name: '概览' })).toBeInTheDocument();
    expect(within(region('概览')).getByText('42')).toBeInTheDocument();
  });

  it('renders an accessible loading state while analytics is pending', async () => {
    const user = userEvent.setup();
    await loginAs(user);
    let release: () => void = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const originalFetch = server.fetch;
    vi.stubGlobal('fetch', async (input: string | URL | Request, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url;
      if (url.includes('/analytics')) await gate;
      return originalFetch(input, init);
    });
    await user.click(screen.getByRole('button', { name: '数据统计' }));
    const loadingText = await screen.findByText(/正在加载 MyToken 的统计数据/);
    const loading = loadingText.closest('.main-state');
    expect(loading).not.toBeNull();
    expect(loading).toHaveAttribute('role', 'status');
    expect(loading?.querySelector('.spinner')).not.toBeNull();
    expect(document.querySelector('.analytics-skeleton')).not.toBeNull();
    expect(screen.getByText('最后更新：—')).toBeInTheDocument();
    release();
    expect(await screen.findByRole('region', { name: '概览' })).toBeInTheDocument();
  });
});

describe('fake admin analytics contract', () => {
  it('enforces auth, days validation, method and product errors like the backend', async () => {
    const unauth = await server.handle(
      'GET',
      '/api/v1/admin/products/mytoken/analytics?days=30',
      undefined,
    );
    expect(unauth).toEqual({
      status: 401,
      body: { error: 'unauthorized', message: 'authentication required' },
    });
    server.authenticated = true;

    const defaultDays = await server.handle(
      'GET',
      '/api/v1/admin/products/mytoken/analytics',
      undefined,
    );
    expect(defaultDays.status).toBe(200);
    expect((defaultDays.body as { days: number }).days).toBe(30);

    const sevenDays = await server.handle(
      'GET',
      '/api/v1/admin/products/mytoken/analytics?days=7',
      undefined,
    );
    expect(sevenDays.status).toBe(200);
    expect((sevenDays.body as { days: number }).days).toBe(7);

    for (const query of ['days=', 'days=0', 'days=366', 'days=abc', 'days=30.5']) {
      const res = await server.handle(
        'GET',
        `/api/v1/admin/products/mytoken/analytics?${query}`,
        undefined,
      );
      expect(res.status).toBe(400);
      expect((res.body as { error: string }).error).toBe('invalid_days');
    }

    const post = await server.handle(
      'POST',
      '/api/v1/admin/products/mytoken/analytics',
      undefined,
    );
    expect(post.status).toBe(405);
    expect((post.body as { error: string }).error).toBe('method_not_allowed');

    const invalidProduct = await server.handle(
      'GET',
      '/api/v1/admin/products/Bad%20Product/analytics?days=30',
      undefined,
    );
    expect(invalidProduct.status).toBe(400);
    expect((invalidProduct.body as { error: string }).error).toBe('invalid_product');

    const missingProduct = await server.handle(
      'GET',
      '/api/v1/admin/products/missing/analytics?days=30',
      undefined,
    );
    expect(missingProduct.status).toBe(404);
    expect((missingProduct.body as { error: string }).error).toBe('product_not_found');

    const missingRoute = await server.handle('GET', '/api/v1/admin/nope', undefined);
    expect(missingRoute.status).toBe(404);
    expect((missingRoute.body as { error: string }).error).toBe('not_found');

    await server.handle('POST', '/api/v1/admin/logout', undefined);
    const afterLogout = await server.handle(
      'GET',
      '/api/v1/admin/products/mytoken/analytics?days=30',
      undefined,
    );
    expect(afterLogout.status).toBe(401);
    expect((afterLogout.body as { error: string }).error).toBe('unauthorized');
  });
});
