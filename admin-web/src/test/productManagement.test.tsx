import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import App from '../App';
import {
  createSampleAdmin,
  FakeXMLHttpRequest,
  type FakeAdminServer,
} from './fakeAdmin';

let server: FakeAdminServer;
let writeText: ReturnType<typeof vi.fn>;

beforeEach(() => {
  server = createSampleAdmin();
  vi.stubGlobal('fetch', server.fetch);
  FakeXMLHttpRequest.server = server;
  FakeXMLHttpRequest.instances = [];
  FakeXMLHttpRequest.gate = null;
  vi.stubGlobal('XMLHttpRequest', FakeXMLHttpRequest);
  writeText = vi.fn(async () => undefined);
  Object.defineProperty(navigator, 'clipboard', {
    value: { writeText },
    configurable: true,
  });
});

type User = ReturnType<typeof userEvent.setup>;

function setupUser(): User {
  const user = userEvent.setup();
  // userEvent.setup installs its own clipboard stub, so re-stub ours afterwards.
  Object.defineProperty(navigator, 'clipboard', {
    value: { writeText },
    configurable: true,
  });
  return user;
}

async function loginAs(user: User): Promise<void> {
  render(<App />);
  const input = await screen.findByLabelText('管理口令');
  await user.type(input, server.token);
  await user.click(screen.getByRole('button', { name: '登录' }));
  await screen.findByRole('button', { name: '编辑 v6.5.8（macOS · stable）' });
}

function storageDump(): string {
  const parts: string[] = [];
  for (let i = 0; i < window.localStorage.length; i += 1) {
    const key = window.localStorage.key(i);
    if (key !== null) parts.push(key, window.localStorage.getItem(key) ?? '');
  }
  for (let i = 0; i < window.sessionStorage.length; i += 1) {
    const key = window.sessionStorage.key(i);
    if (key !== null) parts.push(key, window.sessionStorage.getItem(key) ?? '');
  }
  return parts.join('\n');
}

describe('create product and one-time token', () => {
  it('validates fields, creates a product, shows the one-time token and discards it on close', async () => {
    const user = setupUser();
    await loginAs(user);

    await user.click(screen.getByRole('button', { name: '新增产品' }));
    let dialog = await screen.findByRole('dialog', { name: '新增产品' });

    await user.click(within(dialog).getByRole('button', { name: '创建产品' }));
    expect(within(dialog).getByText('请输入产品 ID。')).toBeInTheDocument();
    expect(within(dialog).getByText('请输入产品名称。')).toBeInTheDocument();
    expect(server.calls.some((call) => call.method === 'POST' && call.path === '/products')).toBe(
      false,
    );

    const idInput = within(dialog).getByLabelText('产品 ID');
    const nameInput = within(dialog).getByLabelText('产品名称');
    await user.type(idInput, 'Bad ID');
    await user.type(nameInput, 'New App');
    await user.click(within(dialog).getByRole('button', { name: '创建产品' }));
    expect(await within(dialog).findByText(/产品 ID 仅允许小写字母/)).toBeInTheDocument();
    expect(server.calls.some((call) => call.method === 'POST' && call.path === '/products')).toBe(
      false,
    );

    await user.clear(idInput);
    await user.type(idInput, 'newapp');
    const tagline = within(dialog).getByLabelText('副标题（可选）');
    const website = within(dialog).getByLabelText('官网地址（可选）');
    const releases = within(dialog).getByLabelText('发布页地址（可选）');
    fireEvent.change(tagline, { target: { value: 'a'.repeat(161) } });
    fireEvent.change(website, { target: { value: 'ftp://example.com' } });
    fireEvent.change(releases, { target: { value: 'https://user:pass@example.com/r' } });
    await user.click(within(dialog).getByRole('button', { name: '创建产品' }));
    expect(await within(dialog).findByText(/副标题不能超过 160 字节/)).toBeInTheDocument();
    expect(within(dialog).getByText('官网地址需为 http/https 绝对地址。')).toBeInTheDocument();
    expect(within(dialog).getByText(/发布页地址不能包含用户名或密码/)).toBeInTheDocument();
    expect(server.calls.some((call) => call.method === 'POST' && call.path === '/products')).toBe(
      false,
    );

    fireEvent.change(tagline, { target: { value: 'A tiny app' } });
    fireEvent.change(website, { target: { value: 'https://example.com/newapp' } });
    fireEvent.change(releases, { target: { value: 'https://example.com/newapp/releases' } });
    await user.click(within(dialog).getByRole('button', { name: '创建产品' }));

    dialog = await screen.findByRole('dialog', { name: '产品已创建' });
    const token = server.products.get('newapp')?.token ?? '';
    expect(token).toMatch(/^[0-9a-f]{64}$/);
    const createCall = server.calls.find(
      (call) => call.method === 'POST' && call.path === '/products',
    );
    expect(JSON.parse(String(createCall?.body))).toEqual({
      product: 'newapp',
      name: 'New App',
      tagline: 'A tiny app',
      websiteURL: 'https://example.com/newapp',
      releasesURL: 'https://example.com/newapp/releases',
    });
    expect(within(dialog).getByLabelText('发布令牌')).toHaveValue(token);
    expect(within(dialog).getByText('关闭后无法再次查看，请立即保存。')).toBeInTheDocument();
    expect(within(dialog).getByText(/已刷新产品列表并切换到新产品/)).toBeInTheDocument();
    expect(storageDump()).not.toContain(token);

    await user.click(within(dialog).getByRole('button', { name: '复制令牌' }));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(token));
    expect(await within(dialog).findByRole('button', { name: '已复制' })).toBeInTheDocument();
    expect(storageDump()).not.toContain(token);

    await waitFor(() =>
      expect(screen.getByRole('button', { name: /New App.*newapp/ })).toBeInTheDocument(),
    );

    await user.click(within(dialog).getByRole('button', { name: '我已保存，关闭' }));
    await waitFor(() =>
      expect(screen.queryByRole('dialog', { name: '产品已创建' })).toBeNull(),
    );
    expect(screen.queryByDisplayValue(token)).toBeNull();
    expect(storageDump()).not.toContain(token);
    expect(await screen.findByRole('heading', { name: '暂无版本记录' })).toBeInTheDocument();
  });

  it('lets the user create the first product from the empty workspace and keeps the token visible', async () => {
    server.products.clear();
    const user = userEvent.setup();
    render(<App />);
    const input = await screen.findByLabelText('管理口令');
    await user.type(input, server.token);
    await user.click(screen.getByRole('button', { name: '登录' }));
    expect(await screen.findByRole('heading', { name: '尚未配置产品' })).toBeInTheDocument();
    const emptyState = screen.getByRole('heading', { name: '尚未配置产品' }).closest('.workspace-state');
    const emptyMark = emptyState?.querySelector('img');
    expect(emptyMark).not.toBeNull();
    expect(emptyMark).toHaveAttribute('src', '/admin/icon-192x192.png');
    expect(emptyMark).toHaveClass('state-mark');
    expect(emptyState?.querySelector('svg')).toBeNull();

    await user.click(screen.getByRole('button', { name: '新增产品' }));
    const dialog = await screen.findByRole('dialog', { name: '新增产品' });
    await user.type(within(dialog).getByLabelText('产品 ID'), 'firstapp');
    await user.type(within(dialog).getByLabelText('产品名称'), 'First App');
    await user.click(within(dialog).getByRole('button', { name: '创建产品' }));

    const created = await screen.findByRole('dialog', { name: '产品已创建' });
    expect(created).toBe(dialog);
    const token = server.products.get('firstapp')?.token ?? '';
    expect(token).toMatch(/^[0-9a-f]{64}$/);
    expect(within(created).getByLabelText('发布令牌')).toHaveValue(token);

    await user.click(within(created).getByRole('button', { name: '我已保存，关闭' }));
    expect(await screen.findByRole('button', { name: /First App.*firstapp/ })).toBeInTheDocument();
    expect(await screen.findByRole('heading', { name: '暂无版本记录' })).toBeInTheDocument();
  });

  it('surfaces product_exists and keeps the create form open', async () => {
    const user = userEvent.setup();
    await loginAs(user);
    await user.click(screen.getByRole('button', { name: /MyToken.*mytoken/ }));
    const menu = await screen.findByRole('menu', { name: '切换产品' });
    await user.click(within(menu).getByRole('menuitem', { name: /新增产品/ }));
    const dialog = await screen.findByRole('dialog', { name: '新增产品' });

    await user.type(within(dialog).getByLabelText('产品 ID'), 'mytoken');
    await user.type(within(dialog).getByLabelText('产品名称'), 'Duplicate');
    await user.click(within(dialog).getByRole('button', { name: '创建产品' }));
    expect(
      await within(dialog).findByText('该产品 ID 已存在，请更换其他产品 ID。'),
    ).toBeInTheDocument();
    expect(screen.getByRole('dialog', { name: '新增产品' })).toBeInTheDocument();
    expect(screen.queryByRole('dialog', { name: '产品已创建' })).toBeNull();

    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '新增产品' })).toBeNull());
  });
});

describe('product source and token rotation', () => {
  it('rotates a registry token with confirmation, error handling, copy and one-time display', async () => {
    const product = server.products.get('mytoken')!;
    product.source = 'registry';
    product.token = '1'.repeat(64);
    product.createdAt = '2026-12-24T08:00:00Z';
    product.updatedAt = '2026-12-24T08:00:00Z';
    const user = setupUser();
    await loginAs(user);

    await user.click(screen.getByRole('button', { name: '产品信息' }));
    let dialog = await screen.findByRole('dialog', { name: '产品信息' });
    expect(within(dialog).getByText(/发布令牌与来源/)).toBeInTheDocument();
    expect(within(dialog).getByText('registry')).toBeInTheDocument();
    expect(within(dialog).getByText(/registry（后台新增）/)).toBeInTheDocument();
    const rotateButton = within(dialog).getByRole('button', { name: '重新生成发布令牌' });
    expect(rotateButton).toBeEnabled();

    server.setFailure(500, 'internal_error', 'boom', {
      method: 'POST',
      pathIncludes: '/token/rotate',
    });
    await user.click(rotateButton);
    dialog = await screen.findByRole('dialog', { name: '重新生成发布令牌' });
    expect(within(dialog).getByText(/旧令牌会立即失效/)).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: '确认重新生成' }));
    expect(
      await within(dialog).findByText('服务端内部错误，请稍后重试。'),
    ).toBeInTheDocument();
    expect(screen.getByRole('dialog', { name: '重新生成发布令牌' })).toBeInTheDocument();

    await user.click(within(dialog).getByRole('button', { name: '确认重新生成' }));
    dialog = await screen.findByRole('dialog', { name: '新的发布令牌' });
    const newToken = product.token ?? '';
    expect(newToken).toMatch(/^[0-9a-f]{64}$/);
    expect(newToken).not.toBe('1'.repeat(64));
    expect(within(dialog).getByLabelText('发布令牌')).toHaveValue(newToken);
    expect(within(dialog).getByText('关闭后无法再次查看，请立即保存。')).toBeInTheDocument();
    const rotateCalls = server.calls.filter(
      (call) => call.method === 'POST' && call.path === '/products/mytoken/token/rotate',
    );
    expect(rotateCalls.length).toBe(2);
    expect(storageDump()).not.toContain(newToken);

    await user.click(within(dialog).getByRole('button', { name: '复制令牌' }));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(newToken));
    expect(await within(dialog).findByRole('button', { name: '已复制' })).toBeInTheDocument();

    await user.click(within(dialog).getByRole('button', { name: '我已保存，关闭' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '新的发布令牌' })).toBeNull());
    expect(screen.queryByDisplayValue(newToken)).toBeNull();
    expect(storageDump()).not.toContain(newToken);
  });

  it('disables rotation for env products with a DIST_TOKENS explanation', async () => {
    const user = userEvent.setup();
    await loginAs(user);
    await user.click(screen.getByRole('button', { name: '产品信息' }));
    const dialog = await screen.findByRole('dialog', { name: '产品信息' });

    expect(within(dialog).getByText('env')).toBeInTheDocument();
    expect(within(dialog).getByText(/env（.env 环境变量）/)).toBeInTheDocument();
    expect(within(dialog).getByText(/由 .env 的 DIST_TOKENS 管理/)).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: '重新生成发布令牌' })).toBeDisabled();
    expect(
      server.calls.some((call) => call.path.includes('/token/rotate')),
    ).toBe(false);

    await user.click(within(dialog).getByRole('button', { name: '取消' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '产品信息' })).toBeNull());
  });

  it('returns to the edit form when canceling rotation', async () => {
    const product = server.products.get('mytoken')!;
    product.source = 'registry';
    const user = userEvent.setup();
    await loginAs(user);
    await user.click(screen.getByRole('button', { name: '产品信息' }));
    let dialog = await screen.findByRole('dialog', { name: '产品信息' });
    const nameInput = within(dialog).getByLabelText('产品名称');
    await user.clear(nameInput);
    await user.type(nameInput, 'Draft Name');
    await user.click(within(dialog).getByRole('button', { name: '重新生成发布令牌' }));
    dialog = await screen.findByRole('dialog', { name: '重新生成发布令牌' });
    await user.click(within(dialog).getByRole('button', { name: '取消' }));
    dialog = await screen.findByRole('dialog', { name: '产品信息' });
    expect(within(dialog).getByLabelText('产品名称')).toHaveValue('Draft Name');
    expect(server.calls.some((call) => call.path.includes('/token/rotate'))).toBe(false);
  });
});
