import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import App from '../App';
import {
  createSampleAdmin,
  FakeXMLHttpRequest,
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
  await screen.findByRole('button', { name: '存储与清理' });
}

async function openStorage(user: User): Promise<void> {
  await loginAs(user);
  await user.click(screen.getByRole('button', { name: '存储与清理' }));
  await screen.findByRole('heading', { name: '存储与清理' });
  await screen.findByRole('heading', { name: '版本存储' });
}

describe('storage view and release deletion', () => {
  it('shows disk overview and versions, disables latest deletion and confirms deletes', async () => {
    const user = userEvent.setup();
    await openStorage(user);

    expect(screen.getByText('安装包总计')).toBeInTheDocument();
    expect(screen.getByText(/安装包文件（files\/）/)).toBeInTheDocument();
    expect(screen.getByText('磁盘剩余')).toBeInTheDocument();
    expect(screen.getByText('磁盘使用率')).toBeInTheDocument();
    expect(screen.getByRole('progressbar', { name: '磁盘使用率' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'macOS' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Android' })).toBeInTheDocument();
    expect(screen.getAllByText('stable · latest').length).toBeGreaterThan(0);
    expect(screen.getAllByText(/mytoken-6\.5\.6-arm64\.dmg（/i).length).toBe(1);
    expect(screen.getAllByText(/发布于 2026-12-22/).length).toBeGreaterThan(0);

    const latestButton = screen.getByRole('button', { name: '删除 v6.5.8（macOS）' });
    expect(latestButton).toBeDisabled();
    expect(latestButton).toHaveAttribute('title', '当前 latest 版本不可删除');
    expect(screen.getAllByText(/当前 latest 版本不可删除/).length).toBeGreaterThan(0);
    expect(screen.getByRole('button', { name: '删除 v6.5.6（macOS）' })).toBeEnabled();

    await user.click(screen.getByRole('button', { name: '删除 v6.5.5（macOS）' }));
    const dialog = await screen.findByRole('dialog', { name: '删除版本' });
    expect(within(dialog).getByText(/所有通道/)).toBeInTheDocument();
    expect(within(dialog).getByText(/history\.json/)).toBeInTheDocument();
    expect(within(dialog).getByText(/公开落地页/)).toBeInTheDocument();
    expect(within(dialog).getByText(/此操作不可撤销/)).toBeInTheDocument();

    server.setFailure(409, 'version_is_latest', 'latest', {
      method: 'DELETE',
      pathIncludes: '/releases/mac/6.5.5',
    });
    await user.click(within(dialog).getByRole('button', { name: '确认删除 v6.5.5' }));
    expect(
      await within(dialog).findByText(
        '该版本仍被某个通道的 latest 引用，无法删除；请先将 latest 切换到其他版本。',
      ),
    ).toBeInTheDocument();
    expect(screen.getByRole('dialog', { name: '删除版本' })).toBeInTheDocument();

    await user.click(within(dialog).getByRole('button', { name: '确认删除 v6.5.5' }));
    expect(await screen.findByText(/已删除 macOS · v6\.5\.5/)).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '删除版本' })).toBeNull());
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: '删除 v6.5.5（macOS）' })).toBeNull(),
    );

    const deleteCalls = server.calls.filter(
      (call) => call.method === 'DELETE' && call.path === '/products/mytoken/releases/mac/6.5.5',
    );
    expect(deleteCalls.length).toBe(2);
    expect(server.products.get('mytoken')!.releases.some((r) => r.version === '6.5.5')).toBe(
      false,
    );

    await user.click(screen.getByRole('button', { name: /^版本与发布/ }));
    await waitFor(() =>
      expect(
        screen.queryByRole('button', { name: '编辑 v6.5.5（macOS · stable）' }),
      ).toBeNull(),
    );
  });

  it('shows the empty storage state', async () => {
    server.products.get('mytoken')!.releases = [];
    const user = userEvent.setup();
    await openStorage(user);
    expect(screen.getByRole('heading', { name: '暂无安装包存储' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^删除 / })).toBeNull();
  });

  it('shows a retryable error state when storage loading fails', async () => {
    const user = userEvent.setup();
    await loginAs(user);
    server.setFailure(500, 'internal_error', 'boom', {
      method: 'GET',
      pathIncludes: '/storage',
    });
    await user.click(screen.getByRole('button', { name: '存储与清理' }));
    expect(await screen.findByRole('heading', { name: '无法加载存储信息' })).toBeInTheDocument();
    expect(screen.getByText('服务端内部错误，请稍后重试。')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: '重试' }));
    expect(await screen.findByRole('heading', { name: '版本存储' })).toBeInTheDocument();
  });
});

describe('retention settings', () => {
  it('validates and saves keepVersions, keepDays and autoCleanup with boundaries', async () => {
    const user = userEvent.setup();
    await openStorage(user);

    expect(screen.getByText(/最近 N 个版本 ∪ 最近 D 天内发布的版本 ∪ 任意通道/)).toBeInTheDocument();
    const keepVersions = screen.getByLabelText('保留最近 N 个版本');
    const keepDays = screen.getByLabelText('同时保留最近 D 天内发布的版本');
    const autoCleanup = screen.getByRole('checkbox', { name: /自动清理旧版本/ });
    expect(keepVersions).toHaveValue('5');
    expect(keepDays).toHaveValue('0');
    expect(autoCleanup).toBeChecked();

    await user.clear(keepVersions);
    await user.type(keepVersions, '0');
    await user.clear(keepDays);
    await user.type(keepDays, '3651');
    await user.click(screen.getByRole('button', { name: '保存保留策略' }));
    expect(await screen.findByText('保留版本数需为 1–100 的整数。')).toBeInTheDocument();
    expect(screen.getByText('保留天数需为 0–3650 的整数。')).toBeInTheDocument();
    expect(server.calls.some((call) => call.method === 'PUT')).toBe(false);

    await user.clear(keepVersions);
    await user.type(keepVersions, '100');
    await user.clear(keepDays);
    await user.type(keepDays, '3650');
    await user.click(screen.getByRole('button', { name: '保存保留策略' }));
    await waitFor(() =>
      expect(
        server.calls.filter((call) => call.method === 'PUT' && call.path.endsWith('/retention'))
          .length,
      ).toBe(1),
    );
    let putCall = server.calls.filter(
      (call) => call.method === 'PUT' && call.path.endsWith('/retention'),
    )[0];
    expect(JSON.parse(String(putCall.body))).toEqual({
      keepVersions: 100,
      keepDays: 3650,
      autoCleanup: true,
    });

    await user.clear(keepVersions);
    await user.type(keepVersions, '10');
    await user.clear(keepDays);
    await user.type(keepDays, '30');
    await user.click(autoCleanup);
    expect(autoCleanup).not.toBeChecked();
    await user.click(screen.getByRole('button', { name: '保存保留策略' }));
    await waitFor(() =>
      expect(
        server.calls.filter((call) => call.method === 'PUT' && call.path.endsWith('/retention'))
          .length,
      ).toBe(2),
    );
    putCall = server.calls.filter(
      (call) => call.method === 'PUT' && call.path.endsWith('/retention'),
    )[1];
    expect(JSON.parse(String(putCall.body))).toEqual({
      keepVersions: 10,
      keepDays: 30,
      autoCleanup: false,
    });
    expect(await screen.findByText('保留策略已保存')).toBeInTheDocument();
    expect(await screen.findByLabelText('保留最近 N 个版本')).toHaveValue('10');
    expect(await screen.findByLabelText('同时保留最近 D 天内发布的版本')).toHaveValue('30');
    expect(screen.getByRole('checkbox', { name: /自动清理旧版本/ })).not.toBeChecked();

    server.setFailure(400, 'invalid_retention', 'bad', {
      method: 'PUT',
      pathIncludes: '/retention',
    });
    await user.clear(keepVersions);
    await user.type(keepVersions, '6');
    await user.click(screen.getByRole('button', { name: '保存保留策略' }));
    const retentionErrors = await screen.findAllByText(
      '保留策略不合法：保留版本数需为 1–100，保留天数需为 0–3650。',
    );
    expect(retentionErrors.length).toBeGreaterThan(0);
  });
});

describe('cleanup and sweep', () => {
  it('previews cleanup candidates and skipped items, handles errors and confirms cleanup', async () => {
    const product = server.products.get('mytoken')!;
    const cleanup: NonNullable<typeof product.cleanup> = {
      candidates: [
        {
          platform: 'mac',
          version: '6.5.6',
          bytes: 8_500_000,
          channels: ['stable'],
          publishedAt: '2026-12-22T04:39:00Z',
          reason: 'exceeds_keep_versions',
        },
        {
          platform: 'mac',
          version: '6.5.5',
          bytes: 8_400_000,
          channels: ['stable'],
          publishedAt: '2026-12-21T16:28:00Z',
          reason: 'exceeds_keep_versions_and_days',
        },
      ],
      skipped: [
        { platform: 'android', version: '6.5.8', reason: 'referenced_by_latest' },
        {
          platform: 'android',
          version: '6.4.7-preview.1',
          reason: 'latest_check_failed',
        },
      ],
    };
    product.cleanup = cleanup;
    const user = userEvent.setup();
    await openStorage(user);

    await user.click(screen.getByRole('button', { name: '预览清理' }));
    let dialog = await screen.findByRole('dialog', { name: '清理旧版本' });
    expect(within(dialog).getByText('清理候选（2）')).toBeInTheDocument();
    expect(within(dialog).getByText('v6.5.6')).toBeInTheDocument();
    expect(within(dialog).getByText('v6.5.5')).toBeInTheDocument();
    expect(within(dialog).getByText(/原因：超出保留数量 · 发布于/)).toBeInTheDocument();
    expect(within(dialog).getByText(/原因：超出保留数量与天数 · 发布于/)).toBeInTheDocument();
    expect(within(dialog).getByText('跳过项（2）')).toBeInTheDocument();
    expect(within(dialog).getByText(/原因：仍被 latest 引用/)).toBeInTheDocument();
    expect(within(dialog).getByText(/原因：无法确认 latest 引用，保守保留/)).toBeInTheDocument();
    expect(within(dialog).getByText('16.1 MB')).toBeInTheDocument();
    expect(within(dialog).getByText(/保留策略：最近 5 个版本/)).toBeInTheDocument();

    let cleanupCalls = server.calls.filter(
      (call) => call.method === 'POST' && call.path === '/products/mytoken/cleanup',
    );
    expect(cleanupCalls.length).toBe(1);
    expect(JSON.parse(String(cleanupCalls[0].body))).toEqual({ dryRun: true });

    server.setFailure(500, 'internal_error', 'boom', {
      method: 'POST',
      pathIncludes: '/cleanup',
    });
    await user.click(within(dialog).getByRole('button', { name: '确认清理' }));
    expect(
      await within(dialog).findByText('服务端内部错误，请稍后重试。'),
    ).toBeInTheDocument();
    expect(screen.getByRole('dialog', { name: '清理旧版本' })).toBeInTheDocument();

    await user.click(within(dialog).getByRole('button', { name: '确认清理' }));
    expect(await screen.findByText(/已清理 2 个旧版本/)).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '清理旧版本' })).toBeNull());

    await waitFor(() =>
      expect(screen.queryByRole('button', { name: '删除 v6.5.6（macOS）' })).toBeNull(),
    );
    expect(screen.queryByRole('button', { name: '删除 v6.5.5（macOS）' })).toBeNull();

    cleanupCalls = server.calls.filter(
      (call) => call.method === 'POST' && call.path === '/products/mytoken/cleanup',
    );
    expect(cleanupCalls.length).toBe(3);
    expect(JSON.parse(String(cleanupCalls[1].body))).toEqual({ dryRun: false });
    expect(JSON.parse(String(cleanupCalls[2].body))).toEqual({ dryRun: false });
    expect(product.cleanup?.candidates).toEqual([]);

    await user.click(screen.getByRole('button', { name: '预览清理' }));
    dialog = await screen.findByRole('dialog', { name: '清理旧版本' });
    expect(within(dialog).getByText('清理候选（0）')).toBeInTheDocument();
    expect(
      within(dialog).getByText('当前保留策略下没有需要清理的版本。'),
    ).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: '确认清理' })).toBeDisabled();
    await user.click(within(dialog).getByRole('button', { name: '关闭' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('previews sweep candidates, handles preview errors and confirms orphan cleanup', async () => {
    const product = server.products.get('mytoken')!;
    product.sweepCandidates = [
      { platform: 'mac', version: '6.0.0', bytes: 5_000_000 },
      { platform: 'android', version: '6.0.0', bytes: 12_000_000 },
    ];
    const user = userEvent.setup();
    await openStorage(user);

    server.setFailure(500, 'internal_error', 'boom', {
      method: 'POST',
      pathIncludes: '/sweep',
    });
    await user.click(screen.getByRole('button', { name: '清理未引用文件' }));
    const previewErrors = await screen.findAllByText('服务端内部错误，请稍后重试。');
    expect(previewErrors.length).toBeGreaterThan(0);
    expect(screen.queryByRole('dialog')).toBeNull();

    await user.click(screen.getByRole('button', { name: '清理未引用文件' }));
    const dialog = await screen.findByRole('dialog', { name: '清理未引用文件' });
    expect(within(dialog).getByText('未引用文件候选（2）')).toBeInTheDocument();
    expect(within(dialog).getAllByText('v6.0.0').length).toBe(2);
    expect(within(dialog).getByText('macOS')).toBeInTheDocument();
    expect(within(dialog).getByText('Android')).toBeInTheDocument();
    expect(within(dialog).getByText('16.2 MB')).toBeInTheDocument();

    let sweepCalls = server.calls.filter(
      (call) => call.method === 'POST' && call.path === '/products/mytoken/sweep',
    );
    expect(JSON.parse(String(sweepCalls[sweepCalls.length - 1].body))).toEqual({ dryRun: true });

    await user.click(within(dialog).getByRole('button', { name: '确认清理未引用文件' }));
    expect(await screen.findByText(/已清理 2 个未引用文件/)).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '清理未引用文件' })).toBeNull());

    sweepCalls = server.calls.filter(
      (call) => call.method === 'POST' && call.path === '/products/mytoken/sweep',
    );
    expect(sweepCalls.length).toBe(3);
    expect(JSON.parse(String(sweepCalls[2].body))).toEqual({ dryRun: false });
    expect(product.sweepCandidates).toEqual([]);
    expect(
      server.calls.filter(
        (call) =>
          call.method === 'GET' && call.path === '/products/mytoken/storage',
      ).length,
    ).toBeGreaterThanOrEqual(2);
  });
});
