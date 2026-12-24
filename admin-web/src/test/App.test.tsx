import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import App from '../App';
import {
  createSampleAdmin,
  FakeXMLHttpRequest,
  makeRelease,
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

describe('login and session', () => {
  it('renders the brand mark image instead of an inline SVG on login', async () => {
    render(<App />);
    expect(await screen.findByLabelText('管理口令')).toBeInTheDocument();
    const mark = document.querySelector('.login-mark');
    expect(mark).not.toBeNull();
    const img = mark?.querySelector('img');
    expect(img).not.toBeNull();
    expect(img).toHaveAttribute('src', '/admin/icon-192x192.png');
    expect(img).toHaveAttribute('alt', '');
    expect(img).toHaveAttribute('aria-hidden', 'true');
    expect(img).toHaveAttribute('decoding', 'async');
    expect(img).not.toHaveAttribute('draggable', 'true');
    expect(mark?.querySelector('svg')).toBeNull();
    expect(screen.getByText('applish')).toHaveClass('login-kicker');
  });

  it('validates the token and maps 401 / 429 / 503 login errors', async () => {
    const user = userEvent.setup();
    render(<App />);
    const input = await screen.findByLabelText('管理口令');
    const submit = screen.getByRole('button', { name: '登录' });

    await user.click(submit);
    expect(await screen.findByText('请输入管理口令。')).toBeInTheDocument();

    await user.type(input, 'wrong');
    await user.click(submit);
    expect(await screen.findByText('管理口令不正确，请重试。')).toBeInTheDocument();

    server.setFailure(429, 'rate_limited', 'too many attempts', {
      method: 'POST',
      pathIncludes: '/login',
    });
    await user.click(submit);
    expect(await screen.findByText('尝试次数过多，请稍后再试。')).toBeInTheDocument();

    server.setFailure(503, 'admin_not_configured', 'not configured', {
      method: 'POST',
      pathIncludes: '/login',
    });
    await user.click(submit);
    expect(await screen.findByText(/尚未配置管理口令/)).toBeInTheDocument();

    await user.clear(input);
    await user.type(input, server.token);
    await user.click(submit);
    expect(
      await screen.findByRole('button', { name: '编辑 v6.5.8（macOS · stable）' }),
    ).toBeInTheDocument();
  });

  it('shows a retryable error state when initial loading fails', async () => {
    server.authenticated = true;
    server.setFailure(500, 'internal_error', 'boom', {
      method: 'GET',
      pathIncludes: '/products',
    });
    const user = userEvent.setup();
    render(<App />);

    expect(await screen.findByText('无法加载管理数据')).toBeInTheDocument();
    expect(screen.getByText('服务端内部错误，请稍后重试。')).toBeInTheDocument();
    const state = screen.getByText('无法加载管理数据').closest('.workspace-state');
    const stateMark = state?.querySelector('img');
    expect(stateMark).not.toBeNull();
    expect(stateMark).toHaveAttribute('src', '/admin/icon-192x192.png');
    expect(stateMark).toHaveClass('state-mark');
    expect(state?.querySelector('svg')).toBeNull();

    server.clearFailure();
    await user.click(screen.getByRole('button', { name: '重试' }));
    expect(
      await screen.findByRole('button', { name: '编辑 v6.5.8（macOS · stable）' }),
    ).toBeInTheDocument();
  });

  it('redirects to login when an authenticated request returns 401', async () => {
    server.authenticated = true;
    server.setFailure(401, 'unauthorized', 'expired', {
      method: 'GET',
      pathIncludes: '/releases',
    });
    render(<App />);

    expect(await screen.findByLabelText('管理口令')).toBeInTheDocument();
    expect(await screen.findByText('登录已过期，请重新登录。')).toBeInTheDocument();
  });

  it('shows an empty state when the product has no releases', async () => {
    server.products.get('mytoken')!.releases = [];
    const user = userEvent.setup();
    render(<App />);
    const input = await screen.findByLabelText('管理口令');
    await user.type(input, server.token);
    await user.click(screen.getByRole('button', { name: '登录' }));

    expect(await screen.findByRole('heading', { name: '暂无版本记录' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: '选择版本' })).toBeInTheDocument();
  });
});

describe('version list and inspector', () => {
  it('filters, searches, selects and edits a release', async () => {
    const user = userEvent.setup();
    await loginAs(user);

    expect(screen.getByRole('heading', { name: 'macOS' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Android' })).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: '设为当前 v6.5.8（macOS · stable）' }),
    ).toBeNull();
    expect(
      screen.getByRole('button', { name: '设为当前 v6.5.6（macOS · stable）' }),
    ).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /^macOS/ }));
    expect(
      screen.queryByRole('button', { name: '编辑 v6.5.8（Android · stable）' }),
    ).toBeNull();
    expect(
      screen.getByRole('button', { name: '编辑 v6.5.8（macOS · stable）' }),
    ).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /^全部\s+6$/ }));
    await user.click(screen.getByRole('button', { name: 'beta' }));
    expect(
      screen.queryByRole('button', { name: '编辑 v6.5.8（macOS · stable）' }),
    ).toBeNull();
    expect(
      screen.getByRole('button', { name: '编辑 v6.4.7-preview.1（Android · beta）' }),
    ).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: '全部通道' }));
    const search = screen.getByLabelText('搜索版本或文件名');
    await user.type(search, '6.5.7');
    expect(
      screen.getByRole('button', { name: '编辑 v6.5.7（Android · stable）' }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: '编辑 v6.5.8（Android · stable）' }),
    ).toBeNull();

    await user.click(screen.getByRole('button', { name: /^v6\.5\.7/ }));
    let inspector = screen.getByRole('complementary', { name: '版本详情与编辑' });
    expect(within(inspector).getByRole('heading', { name: 'v6.5.7' })).toBeInTheDocument();
    expect(within(inspector).getByText('Android')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: '编辑 v6.5.7（Android · stable）' }));
    inspector = screen.getByRole('complementary', { name: '版本详情与编辑' });
    await waitFor(() => expect(within(inspector).getByLabelText('更新日志')).toHaveFocus());
  });

  it('validates and saves inspector edits, then refreshes the list and inspector', async () => {
    const user = userEvent.setup();
    await loginAs(user);
    const inspector = screen.getByRole('complementary', { name: '版本详情与编辑' });
    const saveButton = within(inspector).getByRole('button', { name: '保存更改' });
    expect(saveButton).toBeDisabled();

    const notes = within(inspector).getByLabelText('更新日志');
    await user.clear(notes);
    await user.type(notes, '新的更新日志\n第二行');
    expect(saveButton).toBeEnabled();

    const filename = within(inspector).getByLabelText('文件名');
    await user.clear(filename);
    await user.type(filename, 'bad name.dmg');
    const displayName = within(inspector).getByLabelText('安装包显示名');
    await user.clear(displayName);
    await user.type(displayName, 'macOS · 新版');
    const releaseUrl = within(inspector).getByLabelText('发布页地址');
    await user.clear(releaseUrl);
    await user.type(releaseUrl, 'https://example.com/releases/v6.5.8');
    const minVersion = within(inspector).getByLabelText('最低支持版本');
    await user.type(minVersion, '9.0.0');
    await user.click(saveButton);

    expect(
      await within(inspector).findByText('文件名只能包含字母、数字、点、下划线和连字符。'),
    ).toBeInTheDocument();
    await user.clear(filename);
    await user.type(filename, 'MyToken-6.5.8-arm64.pkg');
    await user.click(saveButton);
    expect(
      await within(inspector).findByText('安装包文件名不能修改扩展名（需保持 .dmg）。'),
    ).toBeInTheDocument();
    await user.clear(filename);
    await user.type(filename, 'MyToken-6.5.8-arm64.zip');
    await user.click(saveButton);
    expect(
      await within(inspector).findByText('安装包文件名不能修改扩展名（需保持 .dmg）。'),
    ).toBeInTheDocument();
    expect(server.calls.some((call) => call.method === 'PATCH')).toBe(false);
    await user.clear(filename);
    await user.type(filename, 'MyToken-6.5.8-arm64-new.dmg');
    await user.click(saveButton);
    expect(
      await within(inspector).findByText('最低支持版本不能高于当前版本。'),
    ).toBeInTheDocument();
    expect(server.calls.some((call) => call.method === 'PATCH')).toBe(false);

    await user.clear(minVersion);
    await user.type(minVersion, '6.4.0');
    await user.click(within(inspector).getByRole('checkbox', { name: /强制更新/ }));
    await user.click(saveButton);

    expect(
      await screen.findByText('已保存 v6.5.8 的更改，公开页已重新生成'),
    ).toBeInTheDocument();
    const patchCall = server.calls.find((call) => call.method === 'PATCH');
    expect(patchCall?.path).toBe('/products/mytoken/releases/mac/stable/6.5.8');
    expect(JSON.parse(String(patchCall?.body))).toEqual({
      notes: '新的更新日志\n第二行',
      mandatory: true,
      minSupportedVersion: '6.4.0',
      releasePageURL: 'https://example.com/releases/v6.5.8',
      assets: [
        {
          arch: 'arm64',
          filename: 'MyToken-6.5.8-arm64-new.dmg',
          displayName: 'macOS · 新版',
        },
      ],
    });

    await waitFor(() =>
      expect(within(inspector).getByRole('button', { name: '保存更改' })).toBeDisabled(),
    );
    expect(within(inspector).getByText('所有更改已保存')).toBeInTheDocument();
    expect(within(inspector).getByLabelText('更新日志')).toHaveValue('新的更新日志\n第二行');
    expect(
      screen.getByText(/MyToken-6\.5\.8-arm64-new\.dmg · Apple Silicon \(arm64\)/),
    ).toBeInTheDocument();

    // beta saves mention that the public page is untouched
    await user.click(screen.getByRole('button', { name: '编辑 v6.4.7-preview.1（Android · beta）' }));
    const betaInspector = screen.getByRole('complementary', { name: '版本详情与编辑' });
    const betaNotes = within(betaInspector).getByLabelText('更新日志');
    await user.type(betaNotes, ' 追加');
    await user.click(within(betaInspector).getByRole('button', { name: '保存更改' }));
    expect(
      await screen.findByText(
        '已保存 v6.4.7-preview.1 的更改（beta 通道，不影响公开落地页）',
      ),
    ).toBeInTheDocument();
  });

  it('confirms set-current and rollback changes', async () => {
    const user = userEvent.setup();
    await loginAs(user);

    await user.click(screen.getByRole('button', { name: '设为当前 v6.5.6（macOS · stable）' }));
    let dialog = await screen.findByRole('dialog', { name: '设为当前版本' });
    expect(
      within(dialog).getByText('将 macOS · stable 的当前版本设为 v6.5.6？'),
    ).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: '确认设为当前' }));
    expect(
      await screen.findByText('已设为当前版本，公开页已更新（v6.5.6）'),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole('button', { name: '设为当前 v6.5.8（macOS · stable）' }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: '设为当前 v6.5.6（macOS · stable）' }),
    ).toBeNull();

    await user.click(screen.getByRole('button', { name: /^v6\.5\.6/ }));
    const inspector = screen.getByRole('complementary', { name: '版本详情与编辑' });
    expect(within(inspector).getByText('当前 latest')).toBeInTheDocument();
    await user.click(within(inspector).getByRole('button', { name: '回滚到上一个版本…' }));

    dialog = await screen.findByRole('dialog', { name: '回滚当前版本' });
    expect(
      within(dialog).getByText(
        '将 macOS · stable 的当前版本从 v6.5.6 回滚到 v6.5.5？',
      ),
    ).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: '确认回滚到 v6.5.5' }));
    expect(
      await screen.findByText('已回滚：公开页当前展示 v6.5.5'),
    ).toBeInTheDocument();
    const rollbackCalls = server.calls.filter(
      (call) => call.method === 'POST' && call.path === '/products/mytoken/rollback',
    );
    const rollbackCall = rollbackCalls[rollbackCalls.length - 1];
    expect(JSON.parse(String(rollbackCall?.body))).toEqual({
      platform: 'mac',
      channel: 'stable',
      version: '6.5.5',
    });
  });

  it('keeps the rollback dialog open and shows server errors', async () => {
    const user = userEvent.setup();
    await loginAs(user);
    await user.click(screen.getByRole('button', { name: '设为当前 v6.5.6（macOS · stable）' }));
    const dialog = await screen.findByRole('dialog', { name: '设为当前版本' });
    server.setFailure(500, 'internal_error', 'boom', {
      method: 'POST',
      pathIncludes: '/rollback',
    });
    await user.click(within(dialog).getByRole('button', { name: '确认设为当前' }));
    expect(
      await within(dialog).findByText('服务端内部错误，请稍后重试。'),
    ).toBeInTheDocument();
    expect(screen.getByRole('dialog', { name: '设为当前版本' })).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: '取消' }));
    expect(screen.queryByRole('dialog', { name: '设为当前版本' })).toBeNull();
  });
});

describe('upload installer', () => {
  it('validates the form, shows upload progress and publishes a new release', async () => {
    const user = userEvent.setup();
    await loginAs(user);
    await user.click(screen.getByRole('button', { name: '上传新安装包' }));
    const dialog = await screen.findByRole('dialog', { name: '上传新安装包' });

    await user.click(within(dialog).getByRole('button', { name: '发布到 stable' }));
    expect(within(dialog).getByText('请输入版本号。')).toBeInTheDocument();
    expect(within(dialog).getByText('请选择要上传的安装包文件。')).toBeInTheDocument();
    expect(server.calls.some((call) => call.path.endsWith('/publish'))).toBe(false);

    await user.type(within(dialog).getByLabelText('版本号'), '6.5.9');
    const fileInput = within(dialog).getByLabelText('选择安装包文件') as HTMLInputElement;
    const dmg = new File(['dmg-bytes'], 'MyToken-6.5.9-arm64.dmg', {
      type: 'application/octet-stream',
    });
    fireEvent.change(fileInput, { target: { files: [dmg] } });
    expect(await within(dialog).findByText('MyToken-6.5.9-arm64.dmg')).toBeInTheDocument();
    await user.type(within(dialog).getByLabelText('更新说明'), '新版本说明');
    await user.type(
      within(dialog).getByLabelText('发布页地址（可选）'),
      'https://example.com/releases/v6.5.9',
    );
    await user.type(
      within(dialog).getByLabelText('安装包显示名（可选）'),
      'macOS · Apple Silicon (arm64)',
    );

    let releaseGate!: () => void;
    FakeXMLHttpRequest.gate = new Promise<void>((resolve) => {
      releaseGate = resolve;
    });
    await user.click(within(dialog).getByRole('button', { name: '发布到 stable' }));

    expect(await within(dialog).findByText('正在上传 50%…')).toBeInTheDocument();
    expect(within(dialog).getByRole('progressbar', { name: '上传进度' })).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: '正在发布…' })).toBeDisabled();

    await act(async () => {
      releaseGate();
    });

    expect(await screen.findByText('已发布 v6.5.9 到 stable，公开页已更新')).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '上传新安装包' })).toBeNull());
    expect(
      await screen.findByRole('button', { name: '编辑 v6.5.9（macOS · stable）' }),
    ).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /^v6\.5\.9/ })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    const inspector = screen.getByRole('complementary', { name: '版本详情与编辑' });
    expect(within(inspector).getByRole('heading', { name: 'v6.5.9' })).toBeInTheDocument();

    const form = server.lastPublishForm;
    expect(form?.get('platform')).toBe('mac');
    expect(form?.get('channel')).toBe('stable');
    expect(form?.get('version')).toBe('6.5.9');
    expect(form?.has('versionCode')).toBe(false);
    expect(form?.get('arch')).toBe('arm64');
    expect(form?.get('notes')).toBe('新版本说明');
    expect(form?.get('releasePageURL')).toBe('https://example.com/releases/v6.5.9');
    expect(form?.get('displayName')).toBe('macOS · Apple Silicon (arm64)');
    expect((form?.get('file') as File).name).toBe('MyToken-6.5.9-arm64.dmg');
  });

  it('validates Android fields, accepts drag-and-drop and surfaces publish conflicts', async () => {
    const user = userEvent.setup();
    await loginAs(user);
    await user.click(screen.getByRole('button', { name: '上传新安装包' }));
    const dialog = await screen.findByRole('dialog', { name: '上传新安装包' });

    await user.click(within(dialog).getByRole('button', { name: 'Android' }));
    await user.type(within(dialog).getByLabelText('版本号'), '6.5.8');
    await user.click(within(dialog).getByRole('button', { name: '发布到 stable' }));
    expect(
      await within(dialog).findByText('Android 版本必须填写 versionCode。'),
    ).toBeInTheDocument();

    const dropzone = within(dialog).getByRole('button', { name: '选择或拖拽安装包文件' });
    const dmg = new File(['dmg'], 'MyToken-6.5.8.dmg');
    fireEvent.drop(dropzone, { dataTransfer: { files: [dmg] } });
    expect(
      await within(dialog).findByText('Android 安装包扩展名需为 .apk。'),
    ).toBeInTheDocument();

    const apk = new File(['apk'], 'MyToken-6.5.8-android.apk');
    fireEvent.drop(dropzone, { dataTransfer: { files: [apk] } });
    expect(await within(dialog).findByText('MyToken-6.5.8-android.apk')).toBeInTheDocument();
    await user.type(within(dialog).getByLabelText('versionCode'), '6508');

    await user.click(within(dialog).getByRole('button', { name: '发布到 stable' }));
    expect(
      await within(dialog).findByText(
        '该版本已存在且内容不同；请更换版本号，或勾选「允许覆盖已有版本」。',
      ),
    ).toBeInTheDocument();
    expect(screen.getByRole('dialog', { name: '上传新安装包' })).toBeInTheDocument();

    await user.click(within(dialog).getByRole('checkbox', { name: /允许覆盖已有版本/ }));
    await user.click(within(dialog).getByRole('button', { name: '发布到 stable' }));
    expect(await screen.findByText('已发布 v6.5.8 到 stable，公开页已更新')).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '上传新安装包' })).toBeNull());

    const form = server.lastPublishForm;
    expect(form?.get('platform')).toBe('android');
    expect(form?.get('arch')).toBe('universal');
    expect(form?.get('versionCode')).toBe('6508');
    expect(form?.get('allowReplace')).toBe('true');
    expect((form?.get('file') as File).name).toBe('MyToken-6.5.8-android.apk');
  });
});

describe('product info', () => {
  it('validates fields and icon, saves profile + icon and refreshes the UI', async () => {
    const user = userEvent.setup();
    await loginAs(user);
    await user.click(screen.getByRole('button', { name: '产品信息' }));
    const dialog = await screen.findByRole('dialog', { name: '产品信息' });
    const productId = within(dialog).getByLabelText('产品 ID');
    expect(productId).toHaveValue('mytoken');
    expect(productId).toHaveAttribute('readonly');

    const nameInput = within(dialog).getByLabelText('产品名称');
    await user.clear(nameInput);
    await user.click(within(dialog).getByRole('button', { name: '保存产品信息' }));
    expect(await within(dialog).findByText('请输入产品名称。')).toBeInTheDocument();

    await user.type(nameInput, 'MyToken 新版');
    const website = within(dialog).getByLabelText('官网地址');
    await user.clear(website);
    await user.type(website, 'ftp://example.com');
    await user.click(within(dialog).getByRole('button', { name: '保存产品信息' }));
    expect(
      await within(dialog).findByText('官网地址需为 http/https 绝对地址。'),
    ).toBeInTheDocument();
    expect(server.calls.some((call) => call.method === 'PUT')).toBe(false);

    await user.clear(website);
    await user.type(website, 'https://example.com/mytoken');
    const tagline = within(dialog).getByLabelText('副标题');
    await user.clear(tagline);
    await user.type(tagline, '新的副标题');

    const iconInput = within(dialog).getByLabelText('选择产品图标文件') as HTMLInputElement;
    const gif = new File(['GIF89a'], 'icon.gif', { type: 'image/gif' });
    fireEvent.change(iconInput, { target: { files: [gif] } });
    expect(await within(dialog).findByText('图标仅支持 PNG 或 JPEG 图片。')).toBeInTheDocument();

    const png = new File([new Uint8Array([137, 80, 78, 71])], 'icon.png', { type: 'image/png' });
    fireEvent.change(iconInput, { target: { files: [png] } });
    expect(await within(dialog).findByText(/已选择 icon\.png/)).toBeInTheDocument();

    await user.click(within(dialog).getByRole('button', { name: '保存产品信息' }));
    expect(await screen.findByText('产品信息已保存，公开页已重新生成')).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '产品信息' })).toBeNull());

    const putCall = server.calls.find((call) => call.method === 'PUT');
    expect(putCall?.path).toBe('/products/mytoken/profile');
    expect(JSON.parse(String(putCall?.body))).toEqual({
      name: 'MyToken 新版',
      tagline: '新的副标题',
      websiteURL: 'https://example.com/mytoken',
      releasesURL: 'https://github.com/dick86114/MyToken/releases',
    });
    const iconCall = server.calls.find(
      (call) => call.method === 'POST' && call.path === '/products/mytoken/icon',
    );
    expect(iconCall?.body).toBeInstanceOf(FormData);
    expect(((iconCall?.body as FormData).get('file') as File).name).toBe('icon.png');

    expect(await screen.findByText(/管理 MyToken 新版 的安装包/)).toBeInTheDocument();
    expect(screen.getAllByText('MyToken 新版').length).toBeGreaterThan(0);
    expect(
      document.querySelector('img[src="/p/mytoken/assets/icon-test.png"]'),
    ).not.toBeNull();
  });

  it('removes the icon when requested', async () => {
    server.products.get('mytoken')!.profile.iconURL = '/p/mytoken/assets/icon-old.png';
    const user = userEvent.setup();
    await loginAs(user);
    await user.click(screen.getByRole('button', { name: '产品信息' }));
    const dialog = await screen.findByRole('dialog', { name: '产品信息' });
    expect(document.querySelector('img[src="/p/mytoken/assets/icon-old.png"]')).not.toBeNull();

    await user.click(within(dialog).getByRole('button', { name: '移除图标' }));
    expect(within(dialog).getByText(/保存后移除图标/)).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: '保存产品信息' }));
    expect(await screen.findByText('产品信息已保存，公开页已重新生成')).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '产品信息' })).toBeNull());

    expect(
      server.calls.some(
        (call) => call.method === 'DELETE' && call.path === '/products/mytoken/icon',
      ),
    ).toBe(true);
    expect(document.querySelector('img[src="/p/mytoken/assets/icon-old.png"]')).toBeNull();
  });
});

describe('theme, product switch and logout', () => {
  it('switches appearance, products and logs out', async () => {
    server.products.set('demo', {
      product: 'demo',
      profile: {
        schemaVersion: 1,
        product: 'demo',
        name: 'Demo App',
        tagline: '',
        websiteURL: '',
        releasesURL: '',
      },
      releases: [
        makeRelease({
          product: 'demo',
          platform: 'mac',
          channel: 'stable',
          version: '1.0.0',
          isLatest: true,
          assets: [
            {
              arch: 'arm64',
              filename: 'Demo-1.0.0-arm64.dmg',
              url: '/files/demo/mac/1.0.0/Demo-1.0.0-arm64.dmg',
              sha256: 'f'.repeat(64),
              size: 1_000_000,
            },
          ],
        }),
      ],
    });
    const user = userEvent.setup();
    await loginAs(user);

    await user.click(screen.getByRole('button', { name: '深色' }));
    expect(document.documentElement).toHaveAttribute('data-theme', 'dark');
    expect(window.localStorage.getItem('dist-admin-theme')).toBe('dark');
    await user.click(screen.getByRole('button', { name: '浅色' }));
    expect(document.documentElement).toHaveAttribute('data-theme', 'light');
    await user.click(screen.getByRole('button', { name: '跟随系统' }));
    expect(document.documentElement).not.toHaveAttribute('data-theme');

    await user.click(screen.getByRole('button', { name: /MyToken.*mytoken/ }));
    const menu = await screen.findByRole('menu', { name: '切换产品' });
    await user.click(within(menu).getByRole('menuitemradio', { name: 'Demo App' }));
    expect(
      await screen.findByRole('button', { name: '编辑 v1.0.0（macOS · stable）' }),
    ).toBeInTheDocument();
    expect(screen.getByText(/尚未填写官网或发布页链接/)).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: '退出登录' }));
    expect(await screen.findByLabelText('管理口令')).toBeInTheDocument();
    expect(await screen.findByText('已退出登录')).toBeInTheDocument();
    expect(server.authenticated).toBe(false);
    expect(server.calls.some((call) => call.method === 'POST' && call.path === '/logout')).toBe(
      true,
    );
  });
});
