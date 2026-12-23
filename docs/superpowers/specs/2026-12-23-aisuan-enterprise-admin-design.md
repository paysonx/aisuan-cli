# AISUAN 交付管理 demo：Vue 3 企业级后台改造设计

日期：2026-12-23（rev 3：按 builder 评审修正主题为已认可浅色内容区 + 深色侧栏；按用户确认补充 SSH 凭据登记；在线判定窗口上限放宽到 7 天以支持演示）
范围：`web/`（Vue 3 前端工程）+ `internal/gfserver`（GoFrame 演示服务端、内嵌构建产物）+ `internal/server/store.go` 增量方法
状态：待批准（rev 1 为原生前端方案，用户于评审时改选 Vue 3 方案 B；rev 3 的两项范围确认见第 4 节）

## 1. 背景与意图

现有 demo（`cmd/aisuan-gf` + `internal/gfserver`）已定下配色与品牌资产（品牌绿 `#76b900` / `#5b9704`、点缀橙 `#ff6b2c`、深墨侧栏 `#0f1115`、`IBM Plex Sans`/`Inter`/`PingFang SC`/`IBM Plex Mono`），也接通了 GoFrame `ghttp` + 项目真实 SQLite 存储层（`internal/server`）。

但前端停留在"六个区块各一张表格 + 刷新按钮"，距企业级后台管理系统还差：列表能力、记录级交互、页面骨架、门面与信息密度。

**为什么做**：该 demo 用于向企业客户/同事演示、评估真实产品前端形态。配色已获认可；本轮把它提升到生产级管理后台样子，且**后续会持续开发后台**，因此用户明确改选**方案 B：Vue 3**，以获得组件化与长期可维护性。

## 2. 目标 / 非目标 / 反目标

### 目标
1. **仪表盘首页**：4 张 KPI 卡、近 7 天任务趋势图（柱+折线）、操作系统分布环形图、最新任务动态、最近报告、系统状态卡。
2. **列表页完整交互**（服务器管理 / 任务管理 / 报告中心 / 采集日志）：搜索、状态筛选、排序、服务端分页、行级操作、批量删除、加载骨架、空态、错误重试。
3. **页面框架**：可折叠侧栏、面包屑、多标签页、健康状态（轮询）、用户菜单、全局消息提示、确认弹窗、右侧详情抽屉。
4. **详情与动作**：
   - 服务器管理：节点详情抽屉（基础信息、SSH 凭据是否已登记、最近执行、最近报告）；**登记/更新 SSH 凭据**（对齐生产 `POST /api/v1/nodes/:id/credentials`，凭据只写不读回）；删除节点（同时删 SSH 凭据，保留历史执行与报告）。
   - 任务管理：执行详情抽屉（完整命令、退出码、耗时、stdout/stderr）；删除；重跑（经真实 SSH，复用 `internal/server` 的 `RealDialer`/`Target`；未登记凭据时明确提示，不伪造结果）。
   - 报告中心：报告详情抽屉（元数据 + manifest 格式化 JSON 预览）、下载、删除、批量删除。
5. **系统设置**：可编辑表单（在线判定窗口、执行超时），前端校验 + 后端校验，保存后即时生效并持久化；只读运行信息展示。

### 非目标
- 不做登录/鉴权/RBAC（用户菜单仅静态展示，不伪造登出流程）。
- 不做 WebSocket SSH 终端、SFTP 文件管理 UI、服务端推送/SSE（后续单独立项）。
- 不做 SSH 凭据的删除/轮换审计与多凭据管理（只做单条登记/覆盖更新，对齐生产接口语义）。
- 不改 `internal/server` 既有 HTTP 服务端行为（生产 `aisuan-server` 不动；只在其 `store.go` 增量加导出方法）。
- 不做移动端原生 App；后台页面按桌面管理后台 + 基本窄屏可用（响应式收拢侧栏/表格横向滚动）。
- 不引入后端渲染（SSR/Nuxt）。

### 反目标
- 堆砌无数据支撑的假指标/假图表；所有展示必须来自真实 Store 数据或真实服务端运行时状态。
- 重写后不复用 `Store`、`contract` 与现有心跳/执行/报告模型。
- 引外部 CDN 作为运行时必需（Google Fonts 仅作渐进增强，离线时回退系统字体栈）。

## 3. 约束

- **GoFrame `ghttp` + 真实 SQLite Store**：API 服务端仍由 `internal/gfserver` 提供；服务端代码用 `writeJSON`/`writeErr`（`WriteHeader` 写法，避免 GoFrame `WriteStatus` 写正文的坑）。
- **Store 单连接**：SQLite `SetMaxOpenConns(1)`，新 store 方法不得嵌套占用连接（多语句用同一 `tx`）。
- **单二进制**：`go:embed` 内嵌前端构建产物；**构建产物提交入库**（`internal/gfserver/dist/`），保证 `go build ./cmd/aisuan-gf` 不依赖 Node/网络；重新生成需 `web/` 下 `npm run build`。
- **主机环境**：当前主机**未安装 Node/npm**；网络可达 nodejs.org / npmmirror / registry.npmjs.org；实施时先安装 Node 22 LTS（放独立目录，如 `/opt/node-v22`，不覆盖系统包），再构建前端。已装有 Python Playwright 1.65.3 + Chromium（`~/.cache/ms-playwright/chromium-1255`），可做无头页面验证与截图。
- **演示数据**仅 `--seed` 且库为空时写入，不覆盖真实数据。
- **安全**：不在 API 暴露 SSH 凭据明细（节点列表/详情只暴露 `has_credentials` 布尔；凭据登记接口的响应只回 `ok/machine_id/username/auth_type`，绝不回显 password/private_key）；`Report.StoredPath` 保持 `json:"-"`；删除报告时仅删除 `report.StoredPath` 指向的归档文件。
- **API 兼容**：保留原有路径及核心数组键（`nodes`/`results`/`reports`/`logs`），在其上增加分页/筛选元数据与新端点。

## 4. 方案比较与决定

- **方案 A（原生 HTML/CSS/ES Modules，无构建链）**：单二进制最简单、零 Node 依赖；代价是表格/表单/抽屉/图表全部手写，后续企业级后台功能持续扩展成本高。
- **方案 B（采用）**：**Vue 3 + TypeScript + Vite + Element Plus + ECharts**（+ Vue Router hash、Pinia 管理全局 app 配置/健康状态）。
  - 优点：成熟组件体系（表格、表单校验、抽屉、弹窗、分页、骨架、空态）、主流企业级后台技术栈、长期可维护；与参考的 xygo admin 布局风格一致；ECharts 图表能力远超手写 SVG。
  - 代价：需要 Node/Vite 构建链（构建产物入库后 Go 侧仍单二进制）；仓库体积增加（产物约 1–2 MB）；多一层前端工程。
  - 备注：主机当前无 Node，需先安装（已在约束中记录）。
- **方案 C（Go 模板 SSR + 少量 JS）**：交互仍要客户端实现，对抽屉/多标签/图表收益有限，且偏离后台工程化诉求。

**决定**：用户 m00484 明确选择方案 B、采用 Vue 3。rev 1 的原生方案作废。
rev 3 范围确认（用户已选）：① 补充 SSH 凭据登记（节点详情抽屉表单 + `POST /api/v1/nodes/:id/credentials`），使真实主机的重跑成功路径可演示；② 在线判定窗口上限放宽到 604800 秒（7 天），演示时可在系统设置调大窗口冻结种子在线状态；仍不加心跳模拟器。

## 5. 现状（改造起点）

- `internal/gfserver/server.go`：常量 `onlineWindow=90s`、`version="demo-gf-0.1.0"`、`maxLogEntries=500`；`Config{Listen,DataDir,OnlineWindowS,ExecTimeoutS,Version}`；`Server{store, cfg, mu, logs}`（`cfg` 普通 struct、读取无锁）；路由仅 `POST /api/v1/beacon` 与各只读 GET（无 DELETE/PUT/重跑/仪表盘）；`nodeView` 仅 `{server.Node, Online}`（**没有** `has_credentials`）；`writeJSON` 已用 `WriteHeader`。
- `internal/gfserver/embed.go`：`//go:embed static`，启动时遍历嵌入文件逐路径 `BindHandler("GET:/...")` 注册，`contentTypeFor` 支持 `.html/.css/.js/.svg/.json/.png/.ico`；`/` 返回 index。改为嵌入 `dist`（Vite 产物，含 `/assets/*`）。
- `internal/gfserver/seed.go`：库中节点为空时写 5 节点 + 4 执行 + 3 报告（全部时间戳为当前时间），报告写占位文件到 `ReportsDir()`。
- `internal/gfserver/static/`：`index.html`、`style.css`、`app.js`、`logo.svg`（原生单页，六区块直读 API，无筛选/分页/详情/图表）。改造后由 `web/` 工程与 `dist/` 取代。
- `internal/server/store.go` 现有导出：`OpenStore`、`ListNodes`、`GetNode`、`UpsertNode`、`SaveCredentials/GetCredentials`、`SaveExecResult`、`ListExecResults`、`ListAllExecResults`、`SaveReport`、`ListReports`、`RecentReports`、`GetReport`、`DataDir/ReportsDir/Close`；表：`nodes`、`reports`、`ssh_credentials`、`exec_results`。
- `internal/server/ssh.go`：`Target{MachineID,Host,Port,Username,Credentials}`、`RealDialer.Dial(ctx, Target) (SSHConn, error)`、`SSHConn.Exec(ctx, cmd) (SSHExec, error)`、`SSHExec{ExitCode,Stdout,Stderr,Duration}`、`ErrExecTimeout`。`SSHConn.Exec` 对非零退出返回正常结果（`ExitCode` 非零、`err==nil`），与生产 `internal/server/http.go` `handleExec` 一致。
- `cmd/aisuan-gf/main.go`：flag `--listen`、`--data-dir`、`--seed`。
- 构建：`Makefile` 仅 `build`(aisuan) / `test`；`Dockerfile` 只构建 `aisuan-server`（本轮不改）。
- 前端现状无 Node 工程；主机未安装 Node；已装 Python Playwright 1.65.3 + Chromium（用于无头验证）。

## 6. 设计

### 6.1 信息架构与路由

Vue Router 4，`createWebHashHistory()`（无需服务端 history fallback，任意静态托管/子路径都可用）：

| 路由 | 侧栏名称 |
|---|---|
| `/#/dashboard` | 首页 |
| `/#/nodes` | 服务器管理 |
| `/#/exec` | 任务管理 |
| `/#/reports` | 报告中心 |
| `/#/logs` | 采集日志 |
| `/#/settings` | 系统设置 |

- `/` 与未匹配路由重定向 `/#/dashboard`；页面 `document.title` 随路由变化（`<页面名> · AISUAN 交付服务器验收平台`）。
- 侧栏 6 个入口（Element Plus `el-menu` + 图标：`Odometer/HomeFilled`、`Monitor`、`List/Tickets`、`Document/Files`、`Memo/Notebook`、`Setting`，具体图标名以 `@element-plus/icons-vue` 实际导出为准）。
- 多标签页（TagsView）：记录本次会话访问过的页面，首页固定不可关；关闭当前标签回到相邻标签或首页；持久化到 `sessionStorage` 由 builder 决定。

### 6.2 应用外壳（Shell）

- **布局**：`el-container` 经典三段式——左侧深墨 `#0f1115` 侧栏（品牌 logo + 平台名"交付服务器验收管理平台" + 侧栏菜单 + 底部版本号 `v0.1.0 · Powered by Go`，沿用原 demo 的品牌区文案）；顶栏白色，与浅色主区统一（下边线 `var(--border)`）；主区为 TagsView 条 + `router-view`。
- **侧栏折叠**：顶栏左侧按钮切换折叠（64px 图标栏），折叠状态持久化 `localStorage`；窄屏（≤900px）自动折叠并把侧栏改为抽屉（builder 决定具体断点/实现）。
- **顶栏右侧**：服务状态胶囊（`GET /api/v1/health` 轮询 15s，正常=绿色"服务运行正常"，失败=红色"服务不可用"）；用户菜单（静态 `admin` 头像 + 下拉：当前版本、`仅演示数据，无登录鉴权` 提示、`刷新数据`）；首页/页面标题。
- **全局交互**：
  - 成功/失败提示：`ElMessage`（中文文案，来自 API 的 `error` 字段直接呈现）。
  - 危险/二次确认：`ElMessageBox.confirm`（确认按钮 danger / 红色）。
  - 详情：`el-drawer`（右侧，宽约 560px，移动端全宽，`destroy-on-close`）。
  - 加载：首屏 `el-skeleton` / 表格 `v-loading`；按钮 `:loading`。
  - 空态：`el-empty`（可带操作按钮，如"清除筛选"）；错误态：`el-result` 或内联提示 + 重试按钮。
  - 表格：`el-table`（stripe、表头吸顶可用 `max-height`、`show-overflow-tooltip`、`empty-text`）；批量操作：`el-table` 选择列 + 顶部/底部操作条。
  - 分页：`el-pagination`（`layout="total, sizes, prev, pager, next"`，sizes `[10,20,50]`，日志默认 50）。
  - 筛选栏：`el-input`（clearable + 搜索图标，300ms 防抖）、`el-radio-group`/`el-segmented`（状态 chips）、`el-select`（排序/机器/来源）、重置按钮；筛选变更回第 1 页。
- **主题**：Element Plus **浅色**主题（默认主题，不启用 `html.dark`），沿用已获用户认可的配色（原 `internal/gfserver/static/style.css` 的 tokens，浅色内容区 + 深色侧栏）：
  - 品牌：`--brand:#76b900`、`--brand-dark:#5b9704`、`--brand-soft:rgba(118,185,0,0.12)`、点缀橙 `--accent:#ff6b2c`；覆写 `--el-color-primary: #76b900` 及 `light-*`/`dark-2` 色阶。
  - 浅色主区：页面底 `#f8f9fb`、卡片 `#ffffff`、边框 `#e1e5df`、正文 `#1f2937`、次要文字 `#6b7280`、标题深墨 `#111b2e`；语义色 `--danger:#f56c6c`、`--warning:#ffb020`、`--ok:#67c23a`；圆角 `4px`；阴影沿用原 `--shadow` 双阴影。
  - 深色侧栏：底 `#0f1115`、次级层 `#181c24`、菜单文字 `#aab2bd`，选中态用品牌绿；顶栏/主区不用深色。
  - 字体：`IBM Plex Sans`/`Inter`/`IBM Plex Mono` 来自原配置，离线回退 `PingFang SC`/`Microsoft YaHei`/system-ui（Google Fonts 仅渐进增强）。

### 6.3 页面规格

#### 首页 `/#/dashboard`
- 顶部页面操作：`刷新`（重新拉取 `GET /api/v1/dashboard`）。
- **KPI 行（4 卡）**：被测机器总数（副文案：在线 X / 离线 Y）；在线节点率（副文案：在线 X 台）；执行任务总数（副文案：成功率 X%）；报告归档（副文案：合计大小）。
- **趋势卡（约 2/3 宽）**：近 7 天任务趋势——柱状=每日执行次数（左轴，整数），折线=每日成功率%（右轴 0–100%），水平网格线、日期 X 轴、tooltip（日期/执行数/成功/失败/成功率）、图例。全 0/无数据时显示空态。
- **分布卡（约 1/3 宽）**：操作系统分布环形图（中心：节点总数；图例：系统名、节点数、占比）。仅 1 种系统时渲染完整环。
- **最新任务动态**：最近 5 条执行（状态图标、命令截断、机器、时间）；点击打开执行详情抽屉或跳转任务管理（builder 选其一，建议跳转并定位/或直接抽屉）。
- **右侧第二列**：系统状态卡（服务运行正常 + 健康轮询结果、在线判定窗口、执行超时、服务版本、运行时长）；最近报告列表（最多 5 条，含下载）。
- 数据来源：`GET /api/v1/dashboard` 一次请求；`/api/v1/health` 单独轮询。
- 图表随容器宽度自适应（`ResizeObserver` 或 window resize 重绘，builder 实现）。

#### 服务器管理 `/#/nodes`
- 筛选栏：搜索（machine_id / 主机名 / IP / OS）、状态 chips（全部/在线/离线）、排序（最近心跳↓/↑、机器ID A→Z/ Z→A）。
- 表格列：机器 ID（mono）、主机名、IP（多个 IP 显示首个 + 计数/换行）、操作系统、状态徽章（在线绿/离线灰）、最近心跳（相对/绝对时间）、操作（详情 / 删除）。
- 详情抽屉：在线状态；基础信息定义列表（机器 ID、主机名、IP、操作系统、最近心跳、首次上报、SSH 凭据：`已登记/未登记`）；**SSH 凭据登记表单**（按钮"登记/更新 SSH 凭据"展开 `el-form`：用户名、认证方式 radio 密码认证/密钥认证、密码输入框 `type=password` 或私钥 textarea，保存 loading → `POST /api/v1/nodes/:id/credentials`，成功后重置表单并刷新 `has_credentials`；失败按 `error` 提示；不预填/不回显任何已存凭据）；最近执行（最多 10 条，点击打开执行详情抽屉）；最近报告（最多 5 条，可下载）；删除（确认后删除并关闭抽屉、刷新列表）。
- 凭据提示文案：种子演示节点 IP 为占位（`10.10.0.x`），登记凭据后重跑仍会因 SSH 连接失败返回真实错误（502/504）；要演示重跑成功路径，需先用 `POST /api/v1/beacon` 上报一台真实可达的主机节点，再登记该主机 SSH 凭据。
- 删除确认文案明确说明"将同时删除该节点的 SSH 凭据，历史执行记录与报告保留"。

#### 任务管理 `/#/exec`
- 筛选栏：搜索（命令 / 机器 ID）、状态 chips（全部/成功/失败）、排序（时间↓/↑、耗时↓/↑）、机器筛选下拉（来源 `GET /api/v1/nodes?page_size=100` 或从执行数据汇总，builder 决定）。
- 表格列：复选框、机器、命令（mono 截断，tooltip 全量）、结果徽章（成功/失败（退出码 N））、耗时（ms 或人性化 s）、时间、操作（查看/重跑/删除）。
- 批量操作条：选中 N 条 → `批量删除`（确认后逐个 `DELETE /api/v1/exec/:id`，全部完成后刷新并提示结果）。
- 详情抽屉：完整命令（mono 代码块）、元信息（ID、机器、退出码、耗时、时间）、stdout 块、stderr 块（空时显示"（无输出）"）；底部：重跑、删除、关闭。
- 重跑：`POST /api/v1/exec/:id/retry`；按钮 loading；成功（含退出码非零的新结果）toast 并把抽屉内容切到新结果，列表刷新；400/404/502/504 按后端 `error` 文案提示，不伪造数据。

#### 报告中心 `/#/reports`
- 筛选栏：搜索（文件名 / 机器 ID）。
- 表格列：复选框、机器、文件名（mono）、大小（B/KB/MB 格式化）、上传时间、操作（详情/下载/删除）。
- 批量删除同任务管理（逐个 `DELETE /api/v1/reports/:id`）。
- 详情抽屉：元信息（ID、机器、文件名、大小、上传时间）+ manifest 格式化 JSON（`JSON.stringify(manifest, null, 2)`，等宽字体、可滚动；可做简单语法着色，builder 决定）；下载按钮（`/api/v1/reports/:id/download`）。
- 下载行操作触发对应下载链接（`window.open` 或 `<a download>` 指向 `/api/v1/reports/:id/download`）。

#### 采集日志 `/#/logs`
- 筛选栏：搜索（消息/来源）、级别 chips（全部/info/success/warning/error）、来源下拉（来源从当前日志数据汇总或后端返回，builder 决定）、`自动刷新` 开关（5s，离开页面时停止）、`刷新`。
- 列表：时间、级别徽章、来源标签、消息；最新在前；分页（默认 50）。
- 不提供清除/写日志操作。

#### 系统设置 `/#/settings`
- 表单卡（`el-form` + 校验规则）：在线判定窗口（秒）范围 10–604800（最长 7 天；种子节点为启动时刻快照，演示时可调大窗口使其在演示期间保持在线，默认仍为 90 秒）；执行超时（秒）范围 5–3600；输入即时校验 + 提交校验，非法值内联错误、不提交；`保存`（loading）→ `PUT /api/v1/config` → 成功 toast 并刷新显示值；`重置` 回填当前配置。
- 只读信息卡：监听地址、数据目录、服务版本、运行时长（服务端启动至今）、当前服务器时间。
- 字段含义说明放 hint/extra 中。

### 6.4 后端 API 契约

统一：JSON 响应；错误 `{"error":"..."}` 与合适状态码（400/404/500/502/504）。列表端点：`page<1`/非数字 → 1；`page_size` 缺省 10（日志 50），`<1` → 默认，`>100` → 100；未知 `sort`/`status`/`level` 等枚举值回退默认；列表查询参数不返回 400。列表响应保留既有数组键并新增 `total`、`page`、`page_size`。行为变化：`GET /api/v1/reports` 列表项不再携带 `manifest`（详情端点仍携带）；`GET /api/v1/logs` 改为最新在前（仅本 demo 前端消费）。

#### 既有端点（兼容扩展）
- `POST /api/v1/beacon` — 不变。
- `GET /api/v1/health` — 不变：`{"ok":true,"server_time":...}`。
- `GET /api/v1/config` — `{listen, data_dir, online_window_s, exec_timeout_s, version, uptime_s, server_time}`（新增 `uptime_s`、`server_time`；`online_window_s`/`exec_timeout_s` 为动态当前值）。
- `nodeView` 定义为 `server.Node` + `online` + `has_credentials`；`has_credentials` 仅表示 `store.GetCredentials(machine_id)` 是否存在，**不暴露**凭据明细。
- `GET /api/v1/nodes` — 新增 `q`、`status=all|online|offline`、`sort=last_seen_desc|last_seen_asc|machine_id_asc|machine_id_desc`、`page`、`page_size`；响应 `{"nodes":[nodeView...],"total":过滤后总数,"page":1,"page_size":10}`。基于 `store.ListNodes()` 在 GoFrame 侧过滤/排序/分页。
- `GET /api/v1/nodes/:id` — `nodeView` + `recent_reports`（最多 5 条，不含 manifest；`StoredPath` 不序列化）+ `recent_execs`（最多 10 条）。
- `GET /api/v1/exec` — 新增 `q`（命令/机器）、`status=all|success|failed`、`machine_id`、`sort=created_desc|created_asc|duration_desc|duration_asc`、`page`、`page_size`；响应 `{"results":[...],"total":N,"page":1,"page_size":10}`；数据取 `store.ListAllExecResults(1000)` 后在 GoFrame 侧过滤/排序/分页。
- `GET /api/v1/reports` — 新增 `q`（文件名/机器）、`machine_id`、`page`、`page_size`；响应 `{"reports":[...不含 manifest...],"total":N,"page":1,"page_size":10}`。
- `GET /api/v1/reports/:id` — 完整报告（含 manifest），404 语义不变。
- `GET /api/v1/reports/:id/download` — 不变。
- `GET /api/v1/logs` — 新增 `q`、`level`、`source`、`page`、`page_size`（默认 50）；响应 `{"logs":[...],"total":N,"page":1,"page_size":50}`；顺序**最新在前**。

#### 新端点
- `GET /api/v1/dashboard` →
  ```json
  {
    "generated_at": "RFC3339",
    "nodes": {"total": 7, "online": 6, "offline": 1, "online_rate": 85.7},
    "execs": {"total": 20, "success": 18, "failed": 2, "success_rate": 90.0},
    "reports": {"total": 6, "total_size": 12345678},
    "trend": [{"date": "2026-12-17", "execs": 3, "success": 3, "failed": 0, "success_rate": 100}, "...共 7 天含今天"],
    "os_distribution": [{"name": "Ubuntu 22.04.3 LTS", "count": 3}],
    "recent_execs": [ /* 最近 5 条 ExecResult */ ],
    "recent_reports": [ /* 最近 5 条 Report（不含 manifest） */ ],
    "recent_logs": [ /* 最近 5 条 LogEntry */ ]
  }
  ```
  - 趋势按**服务器本地时区日期**分桶，固定 7 条（含今天；无数据日期补 0）；`success_rate` 保留一位小数，0 执行时为 0。
  - 聚合上限：exec 取 `ListAllExecResults(1000)`、reports 取 `ListReports()`（≤100）、nodes 全量（demo 规模上限）。
  - `os_distribution` 按 OS 字符串聚合，按数量降序。
- `DELETE /api/v1/nodes/:id` → 200 `{"ok":true}`；同时删除 `ssh_credentials` 中该 machine_id；`nodes` 不存在返回 404。历史 `exec_results` 与 `reports` 保留。
- `GET /api/v1/exec/:id` → 单条 ExecResult；不存在 404。
- `DELETE /api/v1/exec/:id` → 200 `{"ok":true}`；不存在 404。
- `POST /api/v1/nodes/:id/credentials` → 登记/覆盖该节点 SSH 凭据（对齐生产 `handleSaveCredentials`）：请求体 `{"username":"root","auth_type":"password","password":"..."}` 或 `{"username":"root","auth_type":"key","private_key":"-----BEGIN ..."}`；校验：节点不存在 404 `节点不存在`；`username` 去空白后非空；`auth_type` 只允许 `password`/`key`，`password` 需 `password` 非空，`key` 需 `private_key` 非空（不 trim 私钥正文）；失败 400 中文 `error`；调既有 `store.SaveCredentials(Credentials{MachineID: id, ...})`；成功 200 `{"ok":true,"machine_id":id,"username":"...","auth_type":"..."}`，**响应不含密码/私钥**；请求体解析失败 400（与其他端点相同的 decodeJSON 语义）。
- `POST /api/v1/exec/:id/retry` → 取原 ExecResult 的 `machine_id`、`cmd`；原记录不存在 404；查节点（不存在 404 `节点不存在`）与 `GetCredentials`（无凭据 400 `该节点尚未登记 SSH 凭据，无法重跑`）；用 `server.RealDialer{}`、`server.Target{MachineID,Host,Port:22,Username,Credentials}`（与生产 `targetFor` 相同的首个 IP / 主机名回退）执行，超时取当前 `exec_timeout_s`；**退出码非零视为正常执行结果**（与生产 `handleExec` 一致）→ `SaveExecResult` 落库并 200 返回新 ExecResult；仅 SSH 拨号/传输通道失败 502、执行通道返回错误 502、超时（`ErrExecTimeout`/`context.DeadlineExceeded`）504。**不修改原记录**。
- `DELETE /api/v1/reports/:id` → 200 `{"ok":true}`；先 `GetReport` 取 `StoredPath`，删 DB 行；`StoredPath` 非空则 `os.Remove`（忽略不存在）；不存在 404。
- `PUT /api/v1/config` → 请求体 `{"online_window_s":90,"exec_timeout_s":60}`（指针字段区分缺省：缺失保留当前值；显式 `0`/负数视为越界）；校验 `online_window_s ∈ [10,604800]`、`exec_timeout_s ∈ [5,3600]`，失败 400 中文错误（如 `在线判定窗口必须在 10–604800 秒之间`）；持久化到 `settings` 表；返回与 `GET /api/v1/config` 同结构。保存后在线判定与重跑超时即时生效（`sync.RWMutex` 保护配置读写）。

### 6.5 Store 增量（`internal/server/store.go`）

全部为**新增导出方法**，不改既有方法签名/行为；`migrate()` 增加建表：

```sql
CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL,
  updated_at INTEGER NOT NULL
)
```

新增方法：
- `UpsertNodeAt(rep contract.NodeReport, at time.Time) error`（`UpsertNode` 改为调用它传 `s.now()`）——用于 seed 离线节点与回填时间。
- `SaveExecResultAt(machineID, cmd string, exitCode int, stdout, stderr string, durationMs int64, at time.Time) (ExecResult, error)`（`SaveExecResult` 改为调用它传 `s.now().UTC()`）。
- `SaveReportAt(machineID, filename string, size int64, manifest []byte, storedPath string, at time.Time) (Report, error)`（`SaveReport` 改为调用它）。
- `GetExecResult(id int64) (ExecResult, error)`（不存在返回 `ErrNotFound`）。
- `DeleteExecResult(id int64) error`（不存在 `ErrNotFound`，`RowsAffected` 判断）。
- `DeleteReport(id int64) error`（不存在 `ErrNotFound`）。
- `DeleteNode(machineID string) error`（事务内删 `nodes` 与 `ssh_credentials`；节点不存在返回 `ErrNotFound`）。
- `GetSetting(key string) (string, error)`（不存在 `ErrNotFound`）。
- `SetSetting(key, value string) error`（upsert）。
- 时间参数统一 UTC 存（`unixNano(at.UTC())`）。

`internal/gfserver` 启动：`New()` 读 `settings` 中 `online_window_s`、`exec_timeout_s`（存在且合法则覆盖 cfg 默认值）；`Server` 内部用 `sync.RWMutex` 保护可变配置。

### 6.6 种子数据（`internal/gfserver/seed.go`，仅空库 + `--seed`）

全部为演示数据，真实环境不用 `--seed`：
- 节点 7 台：Ubuntu 22.04.3 LTS ×2、Ubuntu 24.04 LTS ×1、Rocky Linux 9.2 ×2、Debian 12 ×1、openEuler 22.03 LTS ×1；6 台在线（`last_seen` 5–30 秒前），1 台离线（`last_seen` 回填 30 天前，`UpsertNodeAt`；在允许的最大窗口 604800 秒下仍保持离线）。
- 种子是启动时刻的真实快照，**不内置心跳模拟器**（不伪造数据）：默认 90 秒窗口下在线节点会按真实规则转离线；演示时可在系统设置调大在线判定窗口（上限 604800 秒 = 7 天）冻结在线状态，或重跑 `--seed` 到新数据目录。
- 执行记录 ~20 条，分布在近 7 天（今天 2–4 条/天），约 85–90% 成功、少量失败（非 0 退出码），命令/耗时覆盖 `nvidia-smi`、`df -h`、`nvbandwidth`、`dmesg`、`ipmitool` 等；用 `SaveExecResultAt` 回填时间。
- 报告 5–6 份，近 7 天，manifest 含 `device` 与 `modules`（gpu/memory/disk/cpu，status ok/部分缺省）；用 `SaveReportAt` 回填时间，并写入占位归档文件到 `ReportsDir()`。
- 保留现有行为：非空库跳过；不覆盖真实数据。

### 6.7 前端工程结构（`web/`）

```
web/
  package.json / package-lock.json
  vite.config.ts        # outDir: ../internal/gfserver/dist（emptyOutDir: true）；dev proxy /api → http://127.0.0.1:18083
  tsconfig.json / tsconfig.node.json / env.d.ts
  index.html            # 应用挂载点 + Google Fonts 渐进增强 link（可选）
  src/
    main.ts             # createApp + Pinia + Router + ElementPlus + 样式入口
    App.vue             # <router-view/>
    router/index.ts     # hash 路由表、标题
    types/api.ts        # NodeView / ExecResult / Report / LogEntry / Config / DashboardData 等 TS 类型
    api/request.ts      # fetch 封装：baseURL /api/v1、JSON、错误归一化（读 error 字段）
    api/index.ts        # 各端点函数（dashboard/nodes/execs/reports/logs/config/health）
    stores/app.ts       # Pinia：config、health 轮询状态、标签页（TagsView）集合
    layouts/
      AdminLayout.vue   # ElContainer 壳层（侧栏 + 顶栏 + TagsView + router-view）
    components/
      AppSidebar.vue / AppHeader.vue / TagsView.vue
      StatCard.vue / TrendChart.vue / OsDonut.vue / ChartCard.vue
      ExecDetailDrawer.vue / ReportDetailDrawer.vue / NodeDetailDrawer.vue
      PageHeader.vue / StatusBadge.vue / JsonViewer.vue 等（可拆分）
    views/
      DashboardView.vue / NodesView.vue / ExecsView.vue
      ReportsView.vue / LogsView.vue / SettingsView.vue
    styles/
      tokens.css / element-theme.css / base.css / index.css
    utils/format.ts     # 时间、字节、耗时、状态徽章映射
  public/               # favicon/logo 等静态资源（如有）
```

### 6.8 图表（ECharts）

- 按需引入 `echarts/core` + `BarChart`、`LineChart`、`PieChart` + 必要 components（Grid/Tooltip/Legend/Title）+ `CanvasRenderer`，封装 `TrendChart.vue`、`OsDonut.vue`。
- 趋势图：`xAxis` 为 7 个日期（MM-DD），左 Y 轴执行次数，右 Y 轴成功率 0–100%；柱状 = execs（品牌蓝/绿），折线 = success_rate（品牌绿，圆点）；tooltip 显示日期/执行数/成功/失败/成功率；全 0 时展示 `el-empty`。
- 分布图：环形 pie（`radius: ['58%','80%']`），中心文字显示节点总数；图例列系统名、数量、占比；按 `os_distribution` 渲染。
- 主题色与全局一致；容器尺寸变化时 `chart.resize()`；组件卸载时 `dispose`。

### 6.9 构建与内嵌

- `vite build` 产物输出到 `internal/gfserver/dist/`（`index.html` + `assets/*`，带 hash）；**产物提交入库**（保证无 Node 环境 `go build` 可编译）。
- `internal/gfserver/embed.go` 改为 `//go:embed dist`，注册 `/`、`/index.html` 与 `dist` 下全部文件（保留 `contentTypeFor`，必要时补 `.woff2`/`.map` 等）；SPA 用 hash 路由，服务端无需 history fallback。Go 侧不依赖 `web/` 源码。
- 开发模式：`web` 下 `npm run dev`（5173）经 Vite proxy 访问 `http://127.0.0.1:18083` 的 API；生产验证用 Go 服务直出 `dist`。
- 删除旧 `internal/gfserver/static/`（由新构建取代）；`.gitignore` 增加 `web/node_modules/` 等，但**不忽略** `internal/gfserver/dist/`。
- Makefile 可增加便捷目标（如 `web-build`），非必需；README（如有 gfserver 说明）补充构建步骤——builder 决定是否更新文档。

## 7. 验收与验证

- 前端：`cd web && npm ci && npm run build`（含 `vue-tsc --noEmit` 类型检查/或脚本 `type-check`）通过；无 TS 错误。
- Go：`go build ./...`、`go vet ./...`、`go test ./internal/server/...` 通过（既有测试不回归）。
- 启动：`go build -o /tmp/aisuan-gf ./cmd/aisuan-gf && /tmp/aisuan-gf --listen :18083 --data-dir /tmp/aisuan-demo --seed`。
- curl 验证：
  - 既有端点 200；`GET /api/v1/dashboard` 字段完整、`trend` 7 项、`os_distribution` 聚合正确。
  - 列表筛选/排序/分页：`/api/v1/nodes?q=gpu&status=online&page=1&page_size=2`、`/api/v1/exec?status=failed`、`/api/v1/reports?q=...`、`/api/v1/logs?level=info`。
  - `PUT /api/v1/config` 合法保存（再 GET 验证）与非法 400；重启后配置仍在。
  - `POST /api/v1/exec/:id/retry` 无凭据节点返回 400 明确错误；`POST /api/v1/nodes/:id/credentials` 合法保存（分 password / key 两种）200、缺字段或非法 auth_type 400、节点不存在 404，响应不含 password/private_key；登记后 `has_credentials=true`；对占位 IP 种子节点重跑不再报"未登记凭据"而如实返回 SSH 连接失败（502/504）；`DELETE` 节点/执行/报告生效、重复删除 404，删除节点后 `has_credentials` 随节点消失；报告删除同时移除归档文件。
  - 静态资源：`/` 返回 `dist/index.html`，`/assets/*` 200 且 Content-Type 正确（js/css/字体/svg）。
- 页面验证（Python Playwright + Chromium，已就绪）：无头打开 `http://127.0.0.1:18083/`，检查 6 个路由均渲染出主要内容（无空白、无未捕获错误）、仪表盘图表容器有 canvas、表格数据非空、筛选/分页/抽屉/删除确认/设置保存/凭据登记等关键交互可操作；可留存 1–2 张截图自检（不提交临时截图）。
- 补充：验证凭据登记表单在节点详情抽屉中可提交并刷新"已登记"状态；若主机提供可连 SSH（可选，非阻塞），可端到端验证一次真实重跑成功路径；至少验证登记后重跑返回真实连接失败而非"未登记凭据"。

## 8. 留给 builder 的决定

- 具体依赖版本（按 Context7/官方文档取当前稳定版；vue 3.x、vite、element-plus 2.x、echarts、vue-router 4、pinia 与 Node 22 兼容）。
- Element Plus 主题 token 的精确色阶推导、间距/圆角/阴影/字号细节、响应式断点与移动端侧栏实现。
- 多标签页与侧栏折叠的持久化键名与策略；筛选条件是否同步到 URL query（hash query）。
- 图表的具体配色层次、tooltip 格式、中心标签样式；Tag/徽章视觉细节。
- 组件拆分粒度（在 6.7 目录边界内）；是否对 Element Plus 做全量引入或按需引入（全量简单可靠，优先）。
- 任务管理"机器筛选"数据来源、日志"来源"汇总方式、首页动态点击后的落点（抽屉或跳转任务管理）。
- Node 的安装位置与 npm 镜像选择（构建机环境）；Makefile/文档更新范围。
- 凭据登记表单的字段排布/展开交互（内联折叠或小弹窗）；凭据不预填、不回显。
