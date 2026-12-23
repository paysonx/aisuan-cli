# AISUAN 交付管理 demo：企业级后台改造设计

日期：2026-12-23
范围：`internal/gfserver`（GoFrame 演示服务端 + go:embed 前端）及 `internal/server/store.go` 的增量方法
状态：待批准

## 1. 背景与意图

现有 demo（`cmd/aisuan-gf` + `internal/gfserver`）已经把配色和字体定下来（品牌绿 `#76b900` / `#5b9704`、点缀橙 `#ff6b2c`、深墨侧栏 `#0f1115`、`IBM Plex Sans`/`Inter`/`PingFang SC`/`IBM Plex Mono`），也接通了 GoFrame `ghttp` + 项目真实 SQLite 存储层。

但前端停留在"六个区块各一张表格 + 刷新按钮"的形态，距离企业级后台管理系统还差：列表能力、记录级交互、页面骨架、门面与信息密度。

**为什么做**：这个 demo 用于向企业客户/同事演示、评估真实产品前端应该长什么样。配色已获认可，保留不动；这一轮把它从"能看数据的页面"提升到"像生产级管理后台"。

## 2. 目标 / 非目标 / 反目标

### 目标
1. **仪表盘首页**：KPI 卡片、近 7 天任务趋势图、操作系统分布环形图、最新任务动态、最近报告、系统状态卡。
2. **列表页完整交互**（服务器管理 / 任务管理 / 报告中心 / 采集日志）：搜索、状态筛选、排序、服务端分页、行级操作、批量删除、加载骨架、空态、错误重试。
3. **页面框架**：可折叠侧栏、面包屑、多标签页、用户菜单（静态）、全局 Toast、确认弹窗、右侧详情抽屉、Esc/遮罩关闭。
4. **详情与动作**：
   - 服务器管理：节点详情抽屉（基础信息、SSH 凭据状态、最近执行、最近报告）；删除节点（确认 + 确认框）。
   - 任务管理：执行详情抽屉（完整命令、退出码、耗时、stdout/stderr）；删除；重跑（经真实 SSH，复用 `internal/server` 的 `RealDialer`/`Target`；未登记凭据时给出明确提示而非伪造结果）。
   - 报告中心：报告详情抽屉（元数据 + manifest 格式化 JSON 预览）、下载、删除、批量删除。
5. **系统设置**：可编辑表单（在线判定窗口、执行超时），前端校验 + 后端校验，保存后即时生效并持久化；只读运行信息展示。

### 非目标
- 不做登录/鉴权/RBAC/真实权限系统（用户菜单仅展示；不伪造登出流程）。
- 不做 WebSocket SSH 终端、SFTP 文件管理 UI（后续单独立项）。
- 不加入前端构建链（不引入 Node 构建产物、npm 依赖、Vue/React 框架）。
- 不改动 `internal/server` 既有 HTTP 服务端行为（生产 `aisuan-server` 不动，只在 `store.go` 增量加方法）。
- 不引入外部图表库/CDN 运行时依赖（图表用手写 SVG）。

### 反目标
- 为了"像企业级"堆砌无数据支撑的假图表/假指标；所有展示都必须来自真实 Store 数据或真实服务端运行时状态。
- 重写成另一个玩具 demo 却不复用 `Store`、`contract` 与现有心跳/执行/报告模型。

## 3. 约束

- **GoFrame `ghttp` + go:embed**：静态资源继续用 `go:embed` 内嵌，保持纯 Go、CGO-free 单二进制；`internal/gfserver/embed.go` 已按 `fs.WalkDir` 注册全部静态文件，新增子目录（`css/`、`js/`）自动生效。
- **GoFrame 响应陷阱**：设置状态码必须用 `r.Response.WriteHeader(code)`；`WriteStatus` 无内容参数会向正文写 `StatusText`（如 `"OK"`）。
- **Store 1 连接**：SQLite `SetMaxOpenConns(1)`，所有新 store 方法不得嵌套持有连接（事务内不再调用可能重新拿连接的方法；需要多语句时用 `s.db.Begin()` 并在同一 `tx` 上操作）。
- **演示数据仅 `--seed` 且库为空时写入**，不覆盖真实数据；接入真实环境时去掉 `--seed`。
- **安全**：SSH 凭据不随 API 返回明文；报告 `StoredPath` 不随 API 返回（`json:"-"`）；删除报告时删除归档文件仅限 `report.StoredPath`。
- 保留原有 API 路径语义与核心响应字段（`nodes`、`results`、`reports`、`logs` 数组键），只在其上**增加**分页/筛选元数据。

## 4. 方案比较

- **方案 A（采用）**：原生 HTML/CSS/ES Modules 多文件前端 + `go:embed`；列表筛选/分页/排序在 GoFrame 侧完成；图表用纯 SVG；`store.go` 增量方法。
  - 优点：无构建链、单二进制、与现有 demo 架构一致、改动可控；GoFrame 路由与 embed 机制直接复用。
  - 代价：组件需要自己写（表格、分页、抽屉、弹窗、Toast、图表），代码量比用现成 UI 库大。
- **方案 B（未采用）**：Vue3 + Element Plus 重写前端（贴 xygo admin 布局）。
  - 优点：组件现成，观感接近 Element Admin。
  - 代价：需要 Node 构建链与产物管理，go:embed 需嵌入构建产物，偏离"纯 Go 单二进制演示"目标，增加依赖与维护成本。
- **方案 C（未采用）**：Go 模板服务端渲染 + 少量 JS。
  - 优点：更少前端代码。
  - 代价：抽屉/图表/多标签页等交互仍是客户端逻辑，SSR 收益低；与已定前端形态不匹配。

**用户已批准方案 A 及 5 步推进顺序**（仪表盘 → 列表完整交互 → 页面框架 → 详情与动作 → 设置表单）。

## 5. 现状（改造起点）

- `internal/gfserver/server.go`：常量 `onlineWindow=90s`、`version="demo-gf-0.1.0"`、`maxLogEntries=500`；`Server{store, cfg, mu, logs}`；路由：`POST /api/v1/beacon`、`GET /api/v1/{nodes,nodes/:id,exec,reports,reports/:id,reports/:id/download,logs,config,health}`；`writeJSON` 已用 `WriteHeader`；`nodeView` 仅 `{server.Node, online}`（**没有** `has_credentials`，本轮新增）；`Server.cfg` 为普通 struct、读取无锁（本轮改为受锁保护的可变配置）。
- `internal/gfserver/embed.go`：`//go:embed static`，遍历注册每个文件及 `/` → `index.html`；`contentTypeFor` 支持 `.html/.css/.js/.svg/.json/.png/.ico`。
- `internal/gfserver/seed.go`：节点表为空时写 5 节点 + 4 执行 + 3 报告（全部时间戳为当前时间）。
- `internal/server/store.go` 现有导出方法：`OpenStore`、`ListNodes`、`GetNode`、`UpsertNode`、`SaveCredentials/GetCredentials`、`SaveExecResult`、`ListExecResults`、`ListAllExecResults`、`SaveReport`、`ListReports`、`RecentReports`、`GetReport`、`DataDir/ReportsDir/Close`；表：`nodes`、`reports`、`ssh_credentials`、`exec_results`。
- `internal/server/ssh.go`：`Target{MachineID,Host,Port,Username,Credentials}`、`RealDialer`、`SSHConn.Exec(ctx, cmd) (SSHExec, error)`、`SSHExec{ExitCode,Stdout,Stderr,Duration}`。
- 前端：`internal/gfserver/static/{index.html,style.css,app.js,logo.svg}`，六区块，表格直读 API，无筛选/分页/详情/图表。

## 6. 设计

### 6.1 信息架构与路由

Hash 路由（`#/dashboard`、`#/nodes`、`#/exec`、`#/reports`、`#/logs`、`#/settings`），刷新/直链/浏览器前进后退可用；NAV 顺序与名称：

| 路由 | 侧栏名称 | 页面标题 |
|---|---|---|
| `#/dashboard` | 首页 | 首页 |
| `#/nodes` | 服务器管理 | 服务器管理 |
| `#/exec` | 任务管理 | 任务管理 |
| `#/reports` | 报告中心 | 报告中心 |
| `#/logs` | 采集日志 | 采集日志 |
| `#/settings` | 系统设置 | 系统设置 |

- 未匹配 hash → `#/dashboard`。
- 下方"多标签页"条记录本次会话访问过的页面（`sessionStorage` 可选持久化），首页固定；关闭当前标签回到相邻标签或首页。
- 面包屑：`首页 / 当前页名称`。

### 6.2 应用外壳（Shell）

- **侧栏**：深墨 `#0f1115`；品牌区 + 6 项导航（内联 SVG 图标）+ 底部版本号；桌面可折叠为 64px 图标栏（折叠状态存 `localStorage`）；≤1024px 默认折叠/抽屉式。
- **顶栏**：左侧折叠按钮 + 面包屑/页面标题；右侧：全局搜索占位不入（不做），健康状态胶囊（轮询 `/api/v1/health`，15s）、用户菜单（`admin` 静态头像 + 下拉：版本、仅演示提示、刷新数据）。
- **多标签页条**：位于顶栏下方，显示已访问页面标签；点击切换，`×` 关闭非首页标签。
- **全局组件**：
  - `toast(type, msg)`：右上角堆叠，自动消失（成功/信息 3s，错误 4.5s），可手动关闭。
  - `confirmDialog({title, message, confirmText, danger})`：Promise 确认框；危险操作红色确认按钮。
  - `drawer({title, content, actions})`：右侧宽 560px（移动端全宽），遮罩点击/Esc 关闭，头部关闭按钮，body 滚动，底部可选操作区。
  - `dropdown`：点击外部/Esc 关闭。
  - 加载态：表格用骨架行（skeleton）；按钮 loading 态禁用并显示 spinner；页面首次加载同样骨架。
  - 空态：图标 + 说明 + 可选操作（如"清除筛选"）。
  - 错误态：面板内显示错误信息与"重试"按钮。
- **表格**：表头吸顶、斑马/悬停高亮、行操作按钮组、可选首列复选框（批量）；列对齐规则：文本左对齐、数值右对齐。
- **分页**：`共 N 条` + 每页条数（10/20/50）+ 上一页/页码/下一页。
- **筛选栏**：搜索框（300ms 防抖）、状态 chips、排序下拉、`重置`；筛选变化回到第 1 页。

### 6.3 页面规格

#### 首页 `#/dashboard`
- 顶部页面操作：`刷新`。
- **KPI 行（4 卡）**：被测机器总数（副文案：在线 X / 离线 Y）；在线节点率（副文案：在线 X 台）；执行任务总数（副文案：成功率 X%）；报告归档（副文案：合计大小）。
- **趋势卡（约 2/3 宽）**：近 7 天任务趋势——柱状=每日执行次数（左轴），折线=每日成功率%（右轴，0–100%），带水平网格线、日期 X 轴、悬停提示（日期/执行数/成功/失败/成功率）。无数据时显示空态。
- **分布卡（约 1/3 宽）**：操作系统分布环形图（中心：节点总数；图例：系统名、节点数、占比）。只有 1 种系统时渲染完整圆环。
- **最新任务动态**：最近 5 条执行（状态图标、命令截断、机器、时间）；点击跳转任务管理或打开详情抽屉。
- **右侧第二列**：系统状态卡（服务运行正常 + 轮询结果、在线判定窗口、执行超时、服务版本）；最近报告列表（最多 5 条，含下载）。
- 数据来源：新端点 `GET /api/v1/dashboard`（一次请求）。

#### 服务器管理 `#/nodes`
- 筛选栏：搜索（machine_id / 主机名 / IP / OS）、状态 chips（全部/在线/离线）、排序（最近心跳↓/↑、机器ID A→Z/ Z→A）。
- 表格列：机器 ID（mono）、主机名、IP、操作系统、状态徽章、最近心跳、操作（详情 / 删除）。
- 详情抽屉：节点在线状态；基础信息定义列表（机器 ID、主机名、IP、操作系统、最近心跳、首次上报、SSH 凭据：已登记/未登记）；最近执行（最多 10 条，点击打开执行详情抽屉）；最近报告（最多 5 条，可下载）；删除按钮（确认后删除并关闭抽屉、刷新列表）。
- 删除节点确认文案明确说明"将同时删除该节点的 SSH 凭据，历史执行记录与报告保留"。

#### 任务管理 `#/exec`
- 筛选栏：搜索（命令 / 机器 ID）、状态 chips（全部/成功/失败）、排序（时间↓/↑、耗时↓/↑）、机器筛选下拉（可选，来自节点列表）。
- 表格列：复选框、机器、命令（mono 截断，title 全量）、结果徽章（成功/失败(退出码)）、耗时、时间、操作（查看/重跑/删除）。
- 批量操作条：选中 N 条 → `批量删除`（确认后逐个 DELETE）。
- 详情抽屉：命令（完整 mono 块）、元信息（ID、机器、退出码、耗时、时间）、stdout 块、stderr 块（空时显示"（无输出）"）；底部：重跑、删除、关闭。
- 重跑：调用 `POST /api/v1/exec/:id/retry`；按钮 loading；成功后 toast 并把抽屉切到新结果（新 ExecResult）；无凭据/SSH 失败按后端错误信息 toast，不伪造数据。

#### 报告中心 `#/reports`
- 筛选栏：搜索（文件名 / 机器 ID）。
- 表格列：复选框、机器、文件名（mono）、大小、上传时间、操作（详情/下载/删除）。
- 批量删除同任务管理。
- 详情抽屉：元信息（ID、机器、文件名、大小、上传时间）+ manifest 格式化 JSON（`JSON.stringify(manifest, null, 2)` 转义后着色显示）；下载按钮（`/api/v1/reports/:id/download`）。
- 下载行操作直接触发下载链接。

#### 采集日志 `#/logs`
- 筛选栏：搜索（消息/来源）、级别 chips（全部/info/success/warning/error）、来源下拉（后端返回 distinct 来源或前端从数据汇总）、`自动刷新` 开关（5s，切页/关闭时停止）、`刷新`。
- 日志列表：时间、级别徽章、来源标签、消息；最新在前；分页（每页 50 可选）。
- 不提供清除/写日志操作。

#### 系统设置 `#/settings`
- 表单卡：在线判定窗口（秒）范围 10–3600；执行超时（秒）范围 5–3600；输入即时校验 + 提交校验，非法值内联错误、不提交；`保存`（loading）→ `PUT /api/v1/config` → toast，成功后刷新显示的值；`重置` 回填当前配置。
- 只读信息卡：监听地址、数据目录、服务版本、运行时长（服务端启动至今）、当前服务器时间。
- 配置项含义说明放在字段 hint 中。

### 6.4 后端 API 契约

统一：JSON 响应；错误 `{"error":"..."}` 与合适状态码（400/404/409/500/502/504）。所有列表端点：`page<1`/非数字 → 1；`page_size` 缺省 10（日志 50），`<1` → 默认，`>100` → 100；未知 `sort`/`status`/`level` 等枚举值回退默认；列表查询参数不返回 400。列表响应保留既有数组键并新增 `total`、`page`、`page_size`。行为变化：`GET /api/v1/reports` 列表项不再携带 `manifest`（详情端点仍携带）；`GET /api/v1/logs` 改为最新在前（仅本 demo 前端消费）。

#### 既有端点（兼容扩展）
- `POST /api/v1/beacon` — 不变。
- `GET /api/v1/health` — 不变：`{"ok":true,"server_time":...}`。
- `GET /api/v1/config` — 返回当前配置：`{listen, data_dir, online_window_s, exec_timeout_s, version, uptime_s, server_time}`（新增 `uptime_s`、`server_time`；`online_window_s`/`exec_timeout_s` 为动态当前值）。
- `nodeView` 定义为 `server.Node` + `online` + `has_credentials`；`has_credentials` 仅表示 `store.GetCredentials(machine_id)` 是否存在，**不暴露**凭据用户名/认证方式/时间等明细（最小安全面）。
- `GET /api/v1/nodes` — 新增查询参数 `q`、`status=all|online|offline`、`sort=last_seen_desc|last_seen_asc|machine_id_asc|machine_id_desc`、`page`、`page_size`；响应：`{"nodes":[nodeView...],"total":过滤后总数,"page":1,"page_size":10}`。过滤在 GoFrame 侧基于 `store.ListNodes()` 完成（demo 规模）。
- `GET /api/v1/nodes/:id` — `nodeView` + `recent_reports`（最多 5 条，不含 manifest、不需下载路径）+ `recent_execs`（最多 10 条）；字段名不变。`has_credentials` 用于详情抽屉"SSH 凭据：已登记/未登记"。
- `GET /api/v1/exec` — 新增 `q`（命令/机器）、`status=all|success|failed`、`machine_id`、`sort=created_desc|created_asc|duration_desc|duration_asc`、`page`、`page_size`；响应：`{"results":[...],"total":N,"page":1,"page_size":10}`。数据取 `store.ListAllExecResults(1000)` 后在 GoFrame 侧过滤/排序/分页。
- `GET /api/v1/reports` — 新增 `q`（文件名/机器）、`machine_id`、`page`、`page_size`；响应：`{"reports":[...不含 manifest...],"total":N,"page":1,"page_size":10}`；列表项不含 manifest（详情另取）。
- `GET /api/v1/reports/:id` — 返回完整报告（含 manifest），404 语义不变。
- `GET /api/v1/reports/:id/download` — 不变。
- `GET /api/v1/logs` — 新增 `q`、`level`、`source`、`page`、`page_size`（默认 50）；响应：`{"logs":[...],"total":N,"page":1,"page_size":50}`；顺序改为**最新在前**。

#### 新端点
- `GET /api/v1/dashboard` →
  ```json
  {
    "generated_at": "RFC3339",
    "nodes": {"total": 7, "online": 6, "offline": 1, "online_rate": 85.7},
    "execs": {"total": 20, "success": 18, "failed": 2, "success_rate": 90.0},
    "reports": {"total": 6, "total_size": 12345678},
    "trend": [{"date": "2026-12-17", "execs": 3, "success": 3, "failed": 0, "success_rate": 100}, "...7 天含今天"],
    "os_distribution": [{"name": "Ubuntu 22.04.3 LTS", "count": 3}],
    "recent_execs": [ /* 最近 5 条 ExecResult */ ],
    "recent_reports": [ /* 最近 5 条 Report（不含 manifest） */ ],
    "recent_logs": [ /* 最近 5 条 LogEntry */ ]
  }
  ```
  - 趋势按**服务器本地时区日期**分桶，7 条（含今天；无数据日期补 0）；`success_rate` 保留一位小数，0 执行时为 0。
  - 聚合上限：exec 取 `ListAllExecResults(1000)`、reports 取 `ListReports()`（≤100）、nodes 全量；文档注明 demo 规模上限。
  - `os_distribution` 按 OS 字符串聚合，按数量降序。
- `DELETE /api/v1/nodes/:id` → 200 `{"ok":true}`；同时删除 `ssh_credentials` 中该 machine_id；`nodes` 不存在返回 404。历史 `exec_results` 与 `reports` 保留。
- `GET /api/v1/exec/:id` → 单条 ExecResult；404。
- `DELETE /api/v1/exec/:id` → 200 `{"ok":true}`；404。
- `POST /api/v1/exec/:id/retry` → 取原 ExecResult 的 `machine_id`、`cmd`；查节点与 `GetCredentials`；无凭据 400 `该节点尚未登记 SSH 凭据，无法重跑`；原执行记录不存在 404；机器节点不存在 404 `节点不存在`；用 `server.RealDialer{}`、`server.Target{MachineID,Host,Port:22,Username,Credentials}`（与生产 `targetFor` 相同的首个 IP / 主机名回退）执行，超时取当前 `exec_timeout_s`；**退出码非零视为正常执行结果**（与 `internal/server/http.go` 的 `handleExec` 一致：`SSHConn.Exec` 对非零退出返回结果而非错误）→ `SaveExecResult` 落库并 200 返回新 ExecResult；仅 SSH 拨号/传输通道失败 502、执行通道返回错误 502、超时（`ErrExecTimeout`/`context.DeadlineExceeded`）504。**不修改原记录**，新记录成为列表中一条普通结果（含失败结果）。
- `DELETE /api/v1/reports/:id` → 200 `{"ok":true}`；先 `GetReport` 取 `StoredPath`，删 DB 行；`StoredPath` 非空则 `os.Remove`（忽略不存在）；404 语义同上。
- `PUT /api/v1/config` → 请求体 `{"online_window_s":90,"exec_timeout_s":60}`（用指针字段区分缺省：缺失字段保留当前值；显式 `0`/负数视为越界）；校验 `online_window_s ∈ [10,3600]`、`exec_timeout_s ∈ [5,3600]`，失败 400 中文错误（如 `在线判定窗口必须在 10–3600 秒之间`）；持久化到 `settings` 表；返回与 `GET /api/v1/config` 相同结构。保存后在线判定与重跑超时即时生效（`sync.RWMutex` 保护配置读写）。

### 6.5 Store 增量（`internal/server/store.go`）

全部为**新增导出方法**，不改既有方法签名/行为；`migrate()` 增加一条建表语句：

```sql
CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL,
  updated_at INTEGER NOT NULL
)
```

新增方法：
- `UpsertNodeAt(rep contract.NodeReport, at time.Time) error`（`UpsertNode` 改为调用它传 `s.now()`）；用于 seed 离线节点/回填时间。
- `SaveExecResultAt(machineID, cmd string, exitCode int, stdout, stderr string, durationMs int64, at time.Time) (ExecResult, error)`（`SaveExecResult` 改为调用它传 `s.now().UTC()`）。
- `SaveReportAt(machineID, filename string, size int64, manifest []byte, storedPath string, at time.Time) (Report, error)`（`SaveReport` 改为调用它）。
- `GetExecResult(id int64) (ExecResult, error)`（不存在返回 `ErrNotFound`）。
- `DeleteExecResult(id int64) error`（不存在返回 `ErrNotFound`，用 `RowsAffected` 判断）。
- `DeleteReport(id int64) error`（不存在返回 `ErrNotFound`）。
- `DeleteNode(machineID string) error`（事务内删除 `nodes` 与 `ssh_credentials`；`nodes` 不存在返回 `ErrNotFound`）。
- `GetSetting(key string) (string, error)`（不存在返回 `ErrNotFound`）。
- `SetSetting(key, value string) error`（upsert）。
- 时间参数统一按 UTC 存（`unixNano(at.UTC())`）。

`internal/gfserver` 侧启动：`New()` 读 `settings` 中 `online_window_s`、`exec_timeout_s`（若存在且合法则覆盖 cfg 默认值）；配置字段改为 `Server` 内部受 `sync.RWMutex` 保护的可变状态（`cfg` 中 `listen/data_dir/version` 不可变）。

### 6.6 种子数据（`seed.go`，仅空库 + `--seed`）

目标：让仪表盘与列表在无真实节点时也能直观展示（全部为演示数据，真实环境不用 `--seed`）。
- 节点 7 台：Ubuntu 22.04.3 LTS ×2、Ubuntu 24.04 LTS ×1、Rocky Linux 9.2 ×2、Debian 12 ×1、openEuler 22.03 LTS ×1；6 台在线（`last_seen` 在 5–30 秒前），1 台离线（`last_seen` 8 分钟前，使用 `UpsertNodeAt`）。
- 执行记录 ~20 条，分布在近 7 天（含今天 2–4 条/天），约 85–90% 成功、少量失败（非 0 退出码），命令/耗时覆盖 `nvidia-smi`、`df -h`、`nvbandwidth`、`dmesg`、`ipmitool` 等；使用 `SaveExecResultAt` 回填时间。
- 报告 5–6 份，分布在近 7 天，manifest 含 `device` 与 `modules`（gpu/memory/disk/cpu，status ok/部分缺省）；使用 `SaveReportAt` 回填时间，并写入占位归档文件到 `ReportsDir()`。
- 保留现有行为：非空库跳过；不覆盖真实数据。

### 6.7 前端代码结构（`internal/gfserver/static/`）

```
index.html            外壳骨架：侧栏/顶栏/标签条/内容容器/抽屉根/弹窗根/Toast 容器
css/base.css          设计 token、reset、排版、滚动条、工具类
css/layout.css        壳层布局与响应式
css/components.css    按钮/输入/下拉/标签页/徽章/表格/分页/抽屉/弹窗/Toast/空态/骨架
css/pages.css         仪表盘与各页细节
js/api.js             get/post/put/del + query 序列化 + 错误归一化
js/util.js            esc/fmtTime/fmtBytes/debounce/日期分桶辅助
js/config.js          路由表、标题、图标名
js/icons.js           内联 SVG 图标映射
js/ui.js              toast/confirm/drawer/dropdown/skeleton/empty/error
js/charts.js          renderTrendChart(el, trend)、renderDonutChart(el, items)
js/components.js      表格渲染、分页条、筛选栏绑定辅助
js/router.js          hash 路由、页面注册、标签条状态
js/pages/dashboard.js
js/pages/nodes.js
js/pages/execs.js
js/pages/reports.js
js/pages/logs.js
js/pages/settings.js
js/app.js             启动：加载 config/health、挂载路由与壳层
```
- 原生 ES Modules：`<script type="module" src="/js/app.js">`；跨页共享工具走显式 import。
- 样式 token 沿用现有配色；新增间距/圆角/阴影/焦点环 token；字体继续 `IBM Plex Sans`/`Inter`/`PingFang SC`、等宽 `IBM Plex Mono`/`Cascadia Mono`/`Consolas`（Google Fonts 链接保留为渐进增强，离线回退到系统字体栈）。
- 状态：每个页面模块自持 `state`（filters/page/sort/选择集），在标签切换间保留；不需全局 store。
- 请求错误统一 toast + 局部错误态；删除/保存等操作后刷新对应列表与仪表盘缓存（切页重拉）。

### 6.8 图表（手写 SVG）
- `renderTrendChart`：依据 `trend`（7 项）画柱状（左轴整数刻度 0..max，含 0 基准线）+ 折线/圆点（右轴 0–100%）；图例；宽度自适应（`viewBox` + `preserveAspectRatio` 或渲染时读容器宽度，resize 重绘可选）；hover 显示数据提示。
- `renderDonutChart`：按 `os_distribution` 数量占比画弧段（SVG `circle` stroke-dasharray 或 path）；中心显示节点总数；图例列系统名、数量、百分比。
- 无数据/全 0：显示空态文案，不渲染 0 高度诡异图表。

## 7. 验收与验证

- `go build ./...`、`go vet ./...` 通过；`go test ./internal/server/...` 通过（既有测试不回归）。
- 启动：`go build -o /tmp/aisuan-gf ./cmd/aisuan-gf && /tmp/aisuan-gf --listen :18083 --data-dir /tmp/aisuan-demo --seed`
- curl 验证：
  - 所有既有端点 200；`GET /api/v1/dashboard` 字段完整、`trend` 长度 7、`os_distribution` 聚合正确。
  - 列表筛选/排序/分页：`/api/v1/nodes?q=gpu&status=online&page=1&page_size=2`、`/api/v1/exec?status=failed`、`/api/v1/reports?q=...`、`/api/v1/logs?level=info`。
  - `PUT /api/v1/config` 合法保存生效（再 GET 验证），非法值 400 中文错误；重启后配置仍在。
  - `POST /api/v1/exec/:id/retry`：无凭据节点返回 400 明确错误；`DELETE` 节点/执行/报告生效并 404 于重复删除；报告删除同时移除归档文件。
  - 所有静态资源（html/css/js/svg）200 且 Content-Type 正确（含 `/js/pages/*.js` 嵌套路径）。
- 页面可访问：`/`、`/index.html` 引用新的 css/js 文件全部可加载；六区块标签正确（首页/服务器管理/任务管理/报告中心/采集日志/系统设置）。

## 8. 留给 builder 的决定

- 组件细节实现（表格渲染方式、抽屉动效、图表精确尺寸/配色层次、响应式断点调整）。
- 标签页/折叠状态是否持久化（`sessionStorage`/`localStorage`）及键名。
- 列表筛选状态是否同步到 URL（可选项；若做，需保证前进后退行为合理）。
- 具体样式数值（间距、字号、行高、阴影）与图标绘制。
- 是否提供 `GET /api/v1/exec/:id` 之外的便捷聚合；以及代码文件拆分粒度（保持本设计的模块边界即可）。
