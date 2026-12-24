export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly serverMessage: string;

  constructor(status: number, code: string, serverMessage = '') {
    super(serverMessage || code);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.serverMessage = serverMessage;
  }
}

export function isApiError(error: unknown): error is ApiError {
  return error instanceof ApiError;
}

const CODE_MESSAGES: Record<string, string> = {
  network_error: '无法连接服务器，请检查网络后重试。',
  aborted: '请求已取消，请重试。',
  timeout: '请求超时，请重试。',
  invalid_response: '服务端返回了无法解析的响应，请重试。',
  unauthorized: '管理口令不正确或登录已失效，请重新登录。',
  invalid_token: '管理口令不正确。',
  admin_not_configured: '服务端尚未配置管理口令（DIST_ADMIN_TOKEN_SHA256），暂时无法登录。',
  rate_limited: '尝试次数过多，请稍后再试。',
  forbidden: '没有权限执行此操作。',
  forbidden_product: '没有权限操作该产品。',
  not_found: '未找到对应资源，可能已被删除。',
  version_not_found: '未找到对应版本，请刷新后重试。',
  method_not_allowed: '服务端不支持该操作（接口版本可能不匹配）。',
  invalid_request: '请求参数不合法，请检查后重试。',
  invalid_field: '请求字段不合法，请检查后重试。',
  invalid_manifest: '版本清单数据不合法。',
  invalid_product:
    '产品 ID 不合法：仅允许小写字母、数字、下划线和连字符，需以字母或数字开头且不超过 32 位。',
  product_not_found: '未找到对应产品，可能已被删除或未配置。',
  product_exists: '该产品 ID 已存在，请更换其他产品 ID。',
  env_managed_product:
    '该产品由 .env 的 DIST_TOKENS 管理，无法在后台轮换发布令牌。',
  version_is_latest: '该版本仍被某个通道的 latest 引用，无法删除；请先将 latest 切换到其他版本。',
  unsafe_path: '路径不安全（可能包含符号链接或越界路径），已拒绝该操作。',
  invalid_retention: '保留策略不合法：保留版本数需为 1–100，保留天数需为 0–3650。',
  invalid_platform: '平台不合法（仅支持 macOS 与 Android）。',
  invalid_channel: '通道名称不合法。',
  invalid_version: '版本号格式不正确，需为语义化版本（如 6.5.8）。',
  invalid_version_code: 'versionCode 不合法：Android 需填写大于 0 的整数。',
  invalid_notes: '更新说明过长（上限 100,000 字节）。',
  invalid_min_supported_version: '最低支持版本不合法：需为语义版本且不高于当前版本。',
  invalid_release_page_url: '发布页地址不合法：需为 http/https 绝对地址且不含用户名密码。',
  invalid_assets: '安装包信息不完整。',
  invalid_display_name: '安装包显示名不合法（不超过 80 字节单行）。',
  too_many_assets: '单个版本的安装包数量超过上限。',
  invalid_arch: '架构不合法或与平台不匹配。',
  invalid_filename: '文件名不合法：仅允许字母、数字、._-，且不能以点开头或包含 ..，扩展名需符合平台要求。',
  duplicate_arch: '架构重复。',
  duplicate_filename: '文件名重复。',
  invalid_sha256: 'SHA-256 校验值格式不正确。',
  invalid_size: '文件大小不合法。',
  checksum_mismatch: '文件校验失败（SHA-256 不一致），请重新上传。',
  size_mismatch: '文件大小校验失败，请重新上传。',
  missing_manifest: '缺少版本清单数据。',
  duplicate_manifest: '版本清单数据重复。',
  missing_asset: '缺少安装包文件。',
  unexpected_asset: '包含多余的安装包文件。',
  duplicate_asset: '安装包文件重复。',
  invalid_asset_field: '安装包字段不合法。',
  empty_asset: '安装包文件为空。',
  unexpected_field: '请求包含不被支持的字段。',
  malformed_multipart: '上传表单格式错误。',
  payload_too_large: '请求体过大，超过服务端大小限制。',
  file_too_large: '文件超过大小上限（安装包 512 MiB，图标 512 KiB）。',
  manifest_too_large: '版本清单数据过大。',
  unsupported_media_type: '不支持的请求内容类型。',
  version_conflict: '该版本已存在且内容不同；请更换版本号，或勾选「允许覆盖已有版本」。',
  file_conflict: '目标文件名已存在且内容不同，无法覆盖。',
  file_missing: '安装包文件缺失，无法完成操作；请重新上传后再试。',
  latest_version_conflict: '该版本正被当前 latest 引用，无法以历史版本方式覆盖；请直接发布或先回滚。',
  internal_error: '服务端内部错误，请稍后重试。',
  corrupt_manifest: '服务端版本清单损坏，请联系管理员。',
  invalid_name: '产品名称不合法（1–64 字节单行）。',
  invalid_tagline: '副标题不合法（不超过 160 字节单行）。',
  invalid_website_url: '官网地址不合法：需为 http/https 绝对地址且不含用户名密码。',
  invalid_releases_url: '发布页地址不合法：需为 http/https 绝对地址且不含用户名密码。',
  invalid_icon: '图标不合法：仅支持 PNG / JPEG，且不超过 512 KiB。',
  unsupported_icon_type: '图标格式不支持：仅支持 PNG / JPEG。',
  icon_too_large: '图标文件超过 512 KiB 上限。',
  empty_icon: '图标文件为空。',
  invalid_image: '图标图片无法解析，请更换 PNG / JPEG 文件。',
  invalid_days: '统计范围不合法：请选择 7/30/90/180 天（服务端支持 1–365 天）。',
  invalid_range: '统计时间范围不合法：请选择 7/30/90/180 天。',
  invalid_query: '请求参数不合法，请检查时间范围后重试。',
  analytics_unavailable: '数据统计暂时不可用，请稍后重试。',
  analytics_disabled: '该产品尚未启用数据统计采集，暂时无法查看统计。',
};

/** Turn any thrown value into a readable Simplified Chinese message. */
export function describeError(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.code && CODE_MESSAGES[error.code]) return CODE_MESSAGES[error.code];
    if (error.status === 0) return CODE_MESSAGES.network_error;
    if (error.status === 401) return CODE_MESSAGES.unauthorized;
    if (error.status === 403) return CODE_MESSAGES.forbidden;
    if (error.status === 404) return CODE_MESSAGES.not_found;
    if (error.status === 405) return CODE_MESSAGES.method_not_allowed;
    if (error.status === 413) return '请求内容超过大小限制。';
    if (error.status === 429) return CODE_MESSAGES.rate_limited;
    if (error.status === 503) return '服务暂时不可用，请稍后重试。';
    if (error.status >= 500) return '服务端暂时不可用，请稍后重试。';
    if (error.serverMessage && /[\u4e00-\u9fff]/.test(error.serverMessage)) {
      return error.serverMessage;
    }
    return `请求失败（HTTP ${error.status}${error.code ? ` · ${error.code}` : ''}）。`;
  }
  if (error instanceof TypeError) return '无法连接服务器，请检查网络后重试。';
  if (error instanceof Error && error.message) return `操作失败：${error.message}`;
  return '操作失败，请重试。';
}
