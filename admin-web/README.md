# admin-web · applish 管理后台

React + TypeScript + Vite 单页管理后台，按设计方向 A（原生桌面 Native Craft）实现：三栏系统设置式窗口（侧栏导航 + 分组版本列表 + 右侧检查器）、登录、上传新安装包、产品信息、回滚确认、外观切换与 toast；支持后台新增产品、一次性发布令牌管理、存储与清理视图以及数据统计看板。

构建产物输出到 `admin-web/dist`，`base: '/admin/'`，静态资源引用 `/admin/assets/...`。运行时零外链：无外部字体、CDN、图标库或统计脚本；界面图标为内联 SVG，品牌标识与 favicon / apple-touch-icon / PWA 图标为 `public/` 下的本地 PNG/ICO 资源，样式为手写 CSS（含 CSS 变量与 `prefers-color-scheme` / `data-theme` 明暗主题）。

## 命令

要求 Node.js ≥ 20.19（CI 使用 Node 22），npm ≥ 10。

```bash
cd admin-web
npm ci            # 安装锁定依赖（package-lock.json 必须提交）
npm run dev       # 本地开发：http://localhost:5173/admin/，/api 代理到 127.0.0.1:8081
npm test -- --run # Vitest + jsdom + React Testing Library
npm run build     # tsc --noEmit + vite build → dist/
npm run preview   # 预览构建产物：http://localhost:4173/admin/（/api 同样代理到 127.0.0.1:8081）
npm run check:dist # 校验 dist 的 /admin/ 本地资源与 manifest 完整且无外部运行时资源
```

本地联调后端：

```bash
cd server
export DIST_ADMIN_TOKEN_SHA256="$(printf '%s' 'dev-admin-token' | shasum -a 256 | awk '{print $1}')"
# ... 其余 DIST_* 配置见仓库根 README / deploy 文档
go run ./cmd/dist-publisher
# 另开终端：cd admin-web && npm run dev
```

`vite.config.ts` 已配置 dev/preview 代理：`/api` → `http://127.0.0.1:8081`（同源 cookie 会话可用）。

## 品牌资源

- **来源**：主人提供的 `appupdate` 图标资源包（QM icon 导出，`appupdate-icons.zip` 的 `web/` 目录）；PNG/ICO 原样复制，不重编码、不压缩，字节与资源包一致。
- **路径映射**：资源放在 `admin-web/public/`；Vite `base: '/admin/'` 会把 `public/` 下的文件原样复制到 `dist/` 根，运行时 URL 为 `/admin/<文件名>`。`index.html` 的 `<link>` 与 `manifest.json` 的 `icons[].src` 统一使用 `/admin/` 前缀；Go `serveAdmin` 对根级文件返回 `no-cache` 并按扩展名设置 Content-Type（png / ico / json）。
- **文件清单与用途**：

| 文件（`admin-web/public/`） | 运行时路径 | 用途 |
| --- | --- | --- |
| `favicon.ico` | `/admin/favicon.ico` | 多尺寸（16×16 + 32×32）浏览器 favicon |
| `favicon-16x16.png` | `/admin/favicon-16x16.png` | 16×16 PNG favicon |
| `favicon-32x32.png` | `/admin/favicon-32x32.png` | 32×32 PNG favicon |
| `favicon-96x96.png` | `/admin/favicon-96x96.png` | 96×96 备用图标 |
| `apple-touch-icon.png` | `/admin/apple-touch-icon.png` | 180×180 iOS 主屏图标 |
| `icon-192x192.png` | `/admin/icon-192x192.png` | PWA 图标；登录页与空态的 `BrandMark`（`src/components/Icons.tsx`） |
| `icon-512x512.png` | `/admin/icon-512x512.png` | PWA 图标 |
| `icon-maskable-512x512.png` | `/admin/icon-maskable-512x512.png` | PWA maskable 图标 |
| `manifest.json` | `/admin/manifest.json` | PWA 清单（`name`「applish 管理后台」、`short_name`「applish」、`start_url`/`scope` `/admin/`、主题/背景色 `#ffffff`、`display: standalone`） |

- **如何替换**：把新资源按同名文件放入 `admin-web/public/`（保持原文件字节）；若文件名或尺寸变化，同步更新 `admin-web/index.html`、`admin-web/public/manifest.json` 与 `src/components/Icons.tsx` 中 `BrandMark` 的 `src`。替换后运行 `npm run build && npm run check:dist`（校验 `index.html` 的 `/admin/...` 本地引用、manifest 的 `start_url`/`scope` 及 `icons[].src` 均存在且无外链）。
- **未纳入的资源**：不使用 `web/og-image.png`（含 QM 水印，且管理后台为 `noindex` 私有页面，无需社交分享图）；不纳入 `android/`、`ios/`、`macos/`、`windows/` 原生图标与 `extra/icon.svg`（263KB 内嵌位图，且本平台只有 Server + Web，无原生客户端）。

## 页面与交互

- **登录页**：管理口令输入（可显示/隐藏）；401「口令不正确」、429「尝试次数过多」、503「未配置管理口令」、网络错误均有中文提示；外观切换可用。
- **主窗口**
  - 标题栏：产品切换菜单（已接入产品列表、编辑产品信息入口、新增产品入口）、连接状态、打开公开页；右侧上下文随视图显示「版本与发布」/「数据统计」/「存储与清理」。
  - 侧栏：产品图标/名称/版本统计；「新增产品」按钮；工作区导航（版本与发布、数据统计、存储与清理、上传安装包、产品信息）；公开地址 `/p/<product>/` 与官网/发布页链接；会话信息、外观切换（跟随系统/浅色/深色）与退出登录。
  - 中间：平台分组版本列表（macOS / Android），平台与通道筛选、版本/文件名搜索、`当前 latest` / 非 stable 通道 / 强制更新标记、编辑与设为当前按钮；loading / empty / error 状态。
  - 右侧检查器：更新日志、强制更新、最低支持版本、发布页地址；安装包显示名/文件名（多安装包时可切换）与「旧 URL 兼容」提示；只读大小/架构/SHA-256（复制）；保存更改；回滚到上一个版本 / 设为当前（确认弹窗）；未保存状态与字段级校验。
- **上传新安装包弹窗**：平台（macOS/Android）、通道（stable/beta/preview）、版本号、versionCode（Android 必填）、架构、拖拽/选择安装包（前端校验扩展名/文件名/大小）、更新说明、发布页地址、安装包显示名、强制更新、允许覆盖已有版本；XHR 上传进度条、错误提示（含 409 冲突）、发布按钮；发布成功后刷新列表并选中新版本。
- **新增产品弹窗**（侧栏 / 产品切换菜单；无产品时也可在空态直接新增）：产品 ID、产品名称、副标题、官网地址、发布页地址；ID 正则 `^[a-z0-9][a-z0-9_-]{0,31}$` 与后端资料校验规则一致；成功后展示一次性发布令牌（复制按钮 + 「关闭后无法再次查看，请立即保存」警告）、刷新产品列表并切到新产品；明文令牌仅保存在弹窗组件内存中，关闭即丢弃，不写入存储/URL/日志。
- **产品信息弹窗**：图标选择与预览（PNG/JPEG ≤ 512 KiB，可移除）、产品名称、副标题、只读产品 ID、官网地址、发布页地址；「发布令牌与来源」显示 `env` / `registry` 来源：registry 产品提供「重新生成发布令牌」二次确认与一次性新令牌展示（同样支持复制与警告），env 产品由 `.env` 的 `DIST_TOKENS` 管理并禁用轮换。保存后先 `PUT profile` 再上传/移除图标并刷新界面。
- **存储与清理视图**（侧栏工作区导航）：占用概览（安装包总计、安装包文件（files/）、磁盘剩余/总量/使用率与按平台占用）、版本存储列表（版本、大小、发布时间、versionCode、各通道 `latest` / `当前 latest` 标记、文件明细、是否可删除）、保留策略设置（自动清理开关、保留最近 N 个版本 1–100、同时保留最近 D 天内发布的版本 0–3650（0=不启用），说明「最近 N 个 ∪ 最近 D 天内发布 ∪ 任意通道 latest」并集规则；保存后 toast）、删除版本确认弹窗（latest 禁用并说明原因；说明会删除所有通道的清单与安装包并重建 history/公开页）、清理旧版本预览→确认（候选原因/skipped/预计释放空间；后端 reason code 精确映射中文）、清理未引用文件预览→确认；loading / empty / error 状态齐全。
- **数据统计看板**（侧栏工作区导航；按实施计划 §2.1 的 `GET /products/{product}/analytics?days=N` 契约渲染，无第三方图表库，图表全部为手写内联 SVG 与 CSS）：
  - **顶部**：统计范围切换 7 / 30 / 90 / 180 天（切换重新请求并带 `days` 参数，默认 30 天）、刷新按钮、最后更新时间（`generatedAt` 与本地刷新时间）；显著的**样本提示徽标**「活跃/版本/留存为已开启匿名统计的样本 · 下载/检查为服务端请求计数」、后端 `sampleNote` 与隐私说明（仅聚合数据，不含账号、密钥、用量与个人数据）。说明 `DIST_SERVE_STATIC=false` 时下载/检查计数为 0 的口径。
  - **A 概览指标卡**：DAU、WAU、MAU、DAU/MAU 粘性、新增设备、回访设备、沉默设备（30 天）、更新次数、下载次数、检查次数、最新版本采用率、待更新设备占比（后两项由 `versionDistribution` 的 `installs` / `isLatest` / `outdated` 与 `latestVersions` 推导，并展示按平台拆分；仅信任后端 `outdated` 标记，preview/超前版本不计入待更新；`latestVersions` 缺某平台时该平台显示 `—`，全部平台均无 latest 时最新版本采用率显示 `0%`、待更新设备占比显示 `—`）。
  - **B 活跃与留存**：每日趋势（按平台堆叠柱，可切换 活跃 / 更新 / 下载 / 检查），峰值/范围 aria-label 与「查看每日数据表」展开表格；新装队列留存（D1/D7/D14/D30 汇总卡 + cohort 热力表，展示 `eligible/retained/rate`；后端恒返回 `d14`/`d14Rate`，若缺省则自动隐藏 D14 列与卡片）。
  - **C 版本与更新采用**：版本分布横向条形表（按平台，标 `最新版本` / `待更新`（只信 `outdated`）、install 数与占比，preview/超前版本与无 stable latest 平台均不带「待更新」标记）；版本采用曲线（下拉选择版本，SVG 柱线图展示发布后每日 `installs/share`，标 D0/D1/D7 检查点与 `share24h` / `share7d` / 当前占比，可展开采用数据表；D 偏移按 `publishedAt`（UTC+8 日界）与 `dailyInstalls[].date` 的日差计算，超过 400 天保留窗口被 clamp 的旧版本会从如 D50 起显示，窗口外的 D0/D1/D7 显示 `—` 且不放标记）；更新节奏（更新总次数、每活跃设备更新次数、每日更新次数与每活跃设备更新次数表）；Top from→to 迁移表（前 10 项、次数与占比）；采用时延 p50/p75/p90（小时，`null` 显示 —）。`stale` 表在 `releasedAt` 为空（manifest 已清理）时发布时间与已发布天数均显示 `—`，不渲染「已发布 0 天」。
  - **D 更新漏斗**：检查请求 `checks`、下载请求 `downloads`、迁移设备数 `updatedDevices`、新装最新版设备数 `firstLaunchNewVersion` 并列指标卡 + 口径差异说明（服务端请求计数 vs 客户端匿名样本设备数，不可直接相除）。
  - **E 下载与检查排行**：安装包下载排行（版本 / 平台 / 安装包 / 次数与条形占比 / 网页来源 `web` / 应用内来源 `app` / `lastDownloadedAt`）与检查请求排行（版本 / 平台 / checks / 占比；UA 无法解析的版本显示「未知版本」）。
  - **F 旧版本滞留**：`stale` 表（版本、平台、活跃设备数、占比、`versionsBehind`、发布时间、已发布天数）。
  - **G 用户画像**：平台、架构、系统版本、语言分布表格与占比条形（仅匿名聚合属性）。
  - **空态 / 加载 / 错误**：`telemetry.installsKnown === 0` 或 `lastHeartbeatAt === null` 且样本全 0 时展示「用户开启「匿名使用统计」后开始显示活跃/版本/更新数据；下载与检查统计已实时可用。」，同时下载与检查（`DIST_SERVE_STATIC=true` 时的真实计数）仍正常展示；加载态为 spinner + 骨架卡片；错误态含中文文案与重试按钮；数据统计可达错误码映射：`invalid_days`（400，新增）、`invalid_product`（400）、`unauthorized`（401）、`product_not_found`（404）、`not_found`（404）、`method_not_allowed`（405）、`admin_not_configured`（503）、`internal_error`（500）。
  - **可访问性**：图表均带 `role="img"` 与可读 `aria-label` 汇总，并提供 `<details>` 展开数据表；所有表格带 `caption` / `scope`；范围与趋势切换按钮使用 `aria-pressed`；控件可键盘操作，明暗主题、响应式与 `prefers-reduced-motion` 沿用现有样式体系。
  - **已知口径/契约假设**：`retention.cohorts` 含 `d1/d7/d14/d30` 与汇总 `d14Rate`（后端恒返回；缺失时 D14 列/卡自动隐藏）；`shares/rates/stickiness` 按 0–1 比例渲染为百分比；采用曲线 D0/D1/D7 由 `publishedAt`（UTC+8 日界）与 `dailyInstalls[].date` 计算日差得出（不假设首项为发布日，兼容 400 天保留窗口 clamp 的旧版本）；`outdated` 由后端按「严格低于该平台 stable latest」判定，前端只信该字段。
- **回滚 / 设为当前确认弹窗**：展示目标版本与影响说明；失败时保留弹窗并显示错误。
- **可访问性**：所有控件有关联 label、可见焦点、键盘可操作（菜单、弹窗焦点陷阱、Esc 关闭、拖拽区 Enter/Space）、`role="alert"` 错误提示、`prefers-reduced-motion` / `prefers-reduced-transparency` / `prefers-contrast` 支持；正文 14px。

## API 对接（同源 `fetch` + `credentials: 'same-origin'`）

管理端只调用 `/api/v1/admin/*`，按实施计划 §2.2–2.5 契约实现，见 `src/api/client.ts`：

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| POST | `/login` | `{token}` → 200 `{ok:true}` + HttpOnly cookie；401/429/503 |
| POST | `/logout` | 204 |
| GET | `/session` | 200 `{authenticated:true,expiresAt}` 或 401 |
| GET | `/products` | `{products:[{product,profile,releaseCount,source?,createdAt?,updatedAt?,canRotateToken?}]}`（`source`: `env`/`registry`；缺失时按 `env` 兼容） |
| POST | `/products` | JSON `{product,name?,tagline?,websiteURL?,releasesURL?}` → 201 `{product,token,profile}`（`token` 明文仅一次） |
| POST | `/products/{product}/token/rotate` | 轮换 registry 产品令牌 → 200 `{product,token}`；env 产品 409 `env_managed_product` |
| GET | `/products/{product}/releases` | `{product,profile,releases:[Release]}`（含 `isLatest`） |
| PUT | `/products/{product}/profile` | JSON `{name,tagline,websiteURL,releasesURL}` → `{profile,landingURL}` |
| POST | `/products/{product}/icon` | multipart `file`（PNG/JPEG ≤ 512 KiB）→ profile（兼容直接 profile 或 `{profile,...}`） |
| DELETE | `/products/{product}/icon` | 可选；移除图标 |
| PATCH | `/products/{product}/releases/{platform}/{channel}/{version}` | JSON 可选字段：`notes`/`mandatory`/`minSupportedVersion`/`releasePageURL`/`assets[]` → `{release,landingURL}` |
| DELETE | `/products/{product}/releases/{platform}/{version}` | 删除版本（跨通道 manifest + 安装包并重建历史/落地页）；latest 409 `version_is_latest` |
| POST | `/products/{product}/rollback` | JSON `{platform,channel,version}` → rollback 响应（兼容 `{release,landingURL}` 或直接 manifest） |
| POST | `/products/{product}/publish` | multipart：`platform/channel/version/versionCode/arch/file/notes/mandatory/minSupportedVersion/releasePageURL/displayName/allowReplace` → 201/200 publish 响应；使用 `XMLHttpRequest` 显示上传进度 |
| GET | `/products/{product}/storage` | `{product,totalBytes,filesBytes,disk?,platforms:[{platform,totalBytes,versions:[...]}]}` |
| GET | `/products/{product}/analytics?days=N` | 数据统计 `AnalyticsResponse`（§2.1 契约：`totals`、`daily`、`platforms`、`segments`、`versionDistribution`、`adoption`、`stale`、`updateEvents`、`updateFrequency`、`releaseAdoption`、`updateFunnel`、`retention`、`downloads`、`checks`、`telemetry`）；客户端 `resolveAnalytics` 对缺省字段做零值/空数组容错 |
| GET/PUT | `/products/{product}/retention` | `{keepVersions,keepDays,autoCleanup}`（GET 返回设置，PUT 校验 1–100 / 0–3650 并返回保存结果） |
| POST | `/products/{product}/cleanup` | JSON `{dryRun}` → `{dryRun,keepVersions,keepDays,candidates,skipped,deleted,freedBytes}` |
| POST | `/products/{product}/sweep` | JSON `{dryRun}` → `{dryRun,candidates,deleted,freedBytes}` |

- 所有服务端错误 `{error,message}` 由 `src/api/errors.ts` 映射为中文可读提示（含 `product_exists`、`env_managed_product`、`version_is_latest`、`unsafe_path`、`file_missing`、`invalid_retention`、`product_not_found`、`invalid_product`、数据统计可达码 `invalid_days`（400，新增）、`invalid_product`（400）、`unauthorized`（401）、`product_not_found`（404）、`not_found`（404）、`method_not_allowed`（405）、`admin_not_configured`（503）、`internal_error`（500）与未知错误兜底）；未知错误回退为 HTTP 状态说明。
- 任意已认证请求返回 401 时触发全局处理：清空会话状态并回到登录页，提示「登录已过期，请重新登录。」。
- 保存 / 回滚 / 发布 / 产品信息成功后都会重新拉取 `products` 与 `releases`，保持列表、侧栏与右侧检查器同步。
- 前端预校验与后端规则对齐：semver、versionCode（Android 必填 > 0）、文件名 `^[A-Za-z0-9._-]+$` 且不含 `..`/不以 `.` 开头、平台扩展名（mac `.dmg`/`.zip`，android `.apk`）、安装包 ≤ 512 MiB、图标 PNG/JPEG ≤ 512 KiB、notes ≤ 100,000 字节、displayName ≤ 80 字节单行、产品名称 1–64 字节单行、副标题 ≤ 160 字节单行、http(s) URL（无 userinfo/空白/控制字符）、最低支持版本不高于当前版本。

> 说明：`POST /icon` 与 `POST /rollback` 的响应结构做了兼容处理（直接 profile / `{profile}`、顶层 manifest / `{release}`），以适配后端实际返回；PATCH 后若响应缺少 `release` 也会用本地补丁结果更新并在刷新后以服务端数据为准。

## 目录结构

```
admin-web/
  index.html                 入口 HTML（/admin/ favicon/manifest/theme-color 链接与主题预加载脚本）
  public/                    品牌静态资源（favicon / apple-touch-icon / PWA 图标与 manifest.json，原样映射到 /admin/）
  vite.config.ts             base '/admin/'、dev/preview 代理、Vitest 配置
  tsconfig.json              strict TypeScript
  package.json / package-lock.json
  scripts/check-dist.mjs     构建产物自包含与品牌资源检查
  src/
    main.tsx                 React 入口
    App.tsx                  会话检查、登录/主界面切换、全局 401 与 toast
    styles.css               方向 A 设计令牌与全部样式（明暗/响应式/reduced-motion）
    api/
      client.ts              fetch/XHR API client
      errors.ts              ApiError 与中文错误映射
      types.ts               API 类型
      client.test.ts
    lib/
      validation.ts          表单/文件预校验与 semver 比较
      validation.test.ts
      analytics.ts           数据统计格式化、占比推导、留存聚合、空样本判定与排序
      analytics.test.ts
      format.ts              字节/日期/平台与分组排序等格式化
      clipboard.ts           复制（Clipboard API + 回退）
      theme.ts               外观偏好（跟随系统/浅/深，localStorage）
    components/
      LoginPage / Titlebar / Sidebar / VersionList / Inspector
      UploadModal / ProductModal / RollbackModal / Modal / Toast
      CreateProductModal / TokenReveal / ConfirmModal / CleanupModal / StorageView
      AnalyticsView / AnalyticsCharts（手写 CSS 堆叠柱图与内联 SVG 采用曲线）
      ProductIcon / ThemeSwitch / Icons
    test/
      setup.ts               Vitest 环境初始化
      fakeAdmin.ts           测试用内存管理 API 与 XHR 替身（含产品创建/令牌轮换/存储/保留策略/清理/扫尾/analytics 样例与空样本）
      App.test.tsx           登录、列表/筛选、检查器、回滚、上传、产品信息、外观、退出等交互
      productManagement.test.tsx  新增产品、一次性令牌展示/复制/丢弃、令牌轮换与 env 禁用
      storage.test.tsx       存储列表、删除确认、保留策略、清理预览/确认、未引用文件清理与错误态
      analytics.test.tsx     数据统计看板：概览指标卡、趋势切换与数据表、留存热力表（含 D14）、版本分布（preview/无 latest 平台不计待更新）、采用曲线与旧版本 D 偏移、更新节奏/迁移/时延、漏斗、下载与检查排行（含 unknown）、旧版本滞留（含空 releasedAt）、用户画像、范围切换（days=7/30/90/180）、刷新、产品切换、空样本提示、无 latest 0%/—、fake 契约校验（invalid_days/405/invalid_product/401/404）、加载/错误/重试
```

## 测试与 CI

- `npm test -- --run`：Vitest 3（jsdom 环境）+ React Testing Library；覆盖 API client（登录/会话/列表/编辑/发布 multipart 编码/进度/401/错误映射/网络错误、产品创建与令牌轮换、存储/保留策略/清理/扫尾、数据统计 `getAnalytics` 请求与缺省容错）、表单与文件校验（含产品 ID、保留策略边界）、数据统计格式化与推导 helper、以及主界面关键交互（mock `fetch` + fake XMLHttpRequest，无真实网络；含数据统计看板全场景与可访问性表格/aria-label）。
- `.github/workflows/admin-ci.yml`：在 `admin-web/**` 或 workflow 自身变更（push main / pull_request）及 `workflow_dispatch` 时运行；Node 22；步骤为 `npm ci` → `npm test -- --run` → `npm run build` → `npm run check:dist`；Actions 固定为 40 位提交 SHA（`actions/checkout` v4.2.2、`actions/setup-node` v4.4.0）。

## 构建与部署

- `npm run build` 生成 `admin-web/dist/`（`index.html` + `assets/index-<hash>.js` + `assets/index-<hash>.css` + 原样复制到 `dist/` 根的 `public/` 品牌资源），**不提交到仓库**；由 Dockerfile / 部署阶段构建并复制到服务端 `DIST_ADMIN_STATIC_DIR`（默认 `/usr/local/share/dist-admin`），由 Go 服务在 `/admin/` 下提供（`index.html` 与品牌资源 no-cache、带 hash 的 assets immutable）。
- 产物仅引用 `/admin/assets/*` 与 `/admin/` 本地品牌静态资源（favicon.ico、favicon-*.png、apple-touch-icon.png、manifest.json，由 `npm run check:dist` 校验）；JS 中的 `http://www.w3.org/...` 字符串为 React 内置 SVG/XML 命名空间，不产生任何网络请求；示例占位符 URL（如发布页地址 input placeholder）仅为界面文案。
- 浏览器目标：现代桌面浏览器（Chrome / Safari / Firefox / Edge），`backdrop-filter` 不可用时自动回退为不透明窗口；管理端按 1440 桌面优化，同时提供窄屏回退布局。
