# 首页改版设计（2026-12-24）

## 背景与目标

现有首页是统计大屏（数字卡、趋势图、操作系统分布、任务动态等），用户反馈这些内容对“交付服务器平台”华而不实。首页应当让操作的人一眼看到**每台被测机器的交付进度**，并能快速进入对应机器。

- 目标：首页改成“机器交付总览”，突出每台机器的当前阶段、在线状态、局域网 IP 和详情入口，保留系统状态与最近报告。
- 明确不做：顶部统计数字卡、交付任务趋势图、操作系统分布、最新任务动态；批量交付/批量复核（以后再说）。
- 权限：所有角色登录后看到同一个首页，“该我处理”的判定规则不区分角色。

## 已确认的需求（2026-12-24 访谈结论）

1. 布局：左侧约 2/3 为机器清单；右侧约 1/3 从上到下为“系统状态”和“最近报告”。
2. 机器清单：一行一台，固定按机器名/IP 排序，不加搜索框和筛选。
3. 每台机器显示：机器名、当前状态（只显示阶段词，如 未开始 / 压测中 / 待复核 / 已完成 / 失败待重跑）、在线/离线、局域网 IP、一个“详情”入口。
   - “详情”跳到该机器的交付流程页（`/nodes/:id/delivery`），页面内已包含交付步骤、验收报告、任务与日志。
   - 当前状态为“待复核”或“失败待重跑”时，额外显示“该我处理”标记。
4. 系统状态：服务是否正常 + 服务版本 + 运行时长。
5. 最近报告：最近 5 条（报告名、所属机器、时间、下载按钮）+“查看全部”入口（跳到报告中心 `/reports`）。
6. 去掉：顶部 4 张数字卡、交付任务趋势图、操作系统分布、最新任务动态。

## 实现方案

- **方案 A（选定）**：在现有 `GET /api/v1/dashboard` 响应中新增 `deliveries` 数组，每台机器一条（`machine_id`、`hostname`、`ips`、`online`、`has_credentials`、`current_step`、`step_status`、`needs_attention`）。新增 `Store.ListAllSteps()` 用一次查询取出全部交付步骤，后端据此计算每台机器的当前阶段；旧字段保留不动，避免破坏已有接口与测试。前端只负责展示。
- **方案 B（不选）**：前端先拉 `/nodes`，再逐台拉 `/nodes/:id/steps`。请求数为 1+N，页面越用越慢，逻辑分散在前端。
- **方案 C（不选）**：另起 `/api/v1/home` 新接口。旧 `/dashboard` 无人使用却仍保留，两套逻辑重复。

## 阶段判定规则

按 `precheck → collect → stress-plan → stress → second-collect → review` 顺序找第一个未完成的步骤：

- 全部成功 → 已完成
- 有步骤 `failed` → 失败待重跑
- review 步状态为 `review` → 待复核
- 步骤 `running` → `<步骤名>中`（预检中 / 采集中 / 压测计划中 / 压测中 / 二次采集中）
- 步骤 `pending` 且前面没有任何已完成步骤 → 未开始
- 步骤 `pending` 且前面已有完成步骤 → 待`<步骤名>`（如“待采集”）

“该我处理”（`needs_attention`）= 当前阶段为 待复核 或 失败待重跑。
在线/离线沿用现有心跳窗口判定。

我方决定的细节：

- 多个 IP 时全部显示；机器名为空用 `machine_id` 兜底。
- 前端排序：`hostname` 不区分大小写升序 → 首个 IP 升序 → `machine_id` 升序。
- 系统状态数据沿用现有 `appStore.config`（版本、运行时长）与健康轮询（`healthStatus`），不改后端接口。
- 机器清单为空时显示空状态提示；最近报告为空时显示空提示。

## 影响文件

- `internal/server/store.go`、`internal/server/store_test.go`：新增 `ListAllSteps()`。
- `internal/gfserver/server.go`、`internal/gfserver/dashboard_test.go`：dashboard 响应新增 `deliveries`。
- `web/src/views/DashboardView.vue`、`web/src/types/api.ts`：首页改版与类型补充。
- `internal/gfserver/dist/`：`npm run build` 重新生成（前端内嵌进二进制）。
- 本设计文档。

## 验收

- `go test ./...` 通过；`cd web && npm run build` 通过。
- 重新编译 `/tmp/aisuan-gf`，以现有数据目录 `/tmp/aisuan-gf-data` 在 `:8765` 启动。
- Playwright 截首页新图，确认：左右布局、机器清单排序与阶段词、在线/离线、“该我处理”标记、详情跳转、系统状态、最近报告与“查看全部”。
- 截图与复现步骤放入 acceptance，并在回复中附截图。
