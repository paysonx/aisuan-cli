# 首页改版验收说明（2026-12-24）

需求：首页从"统计大屏"改成"交付工作台"——以每台机器的交付进度为主，一次看清哪台走到哪、卡在哪、哪台该我处理；去掉华而不实的统计卡、任务趋势、操作系统分布、最新任务动态。

## 改动摘要

- 后端 `internal/server/store.go`：新增 `Store.ListAllSteps()`，按 `machine_id` 排序返回全部机器的六步交付状态（无记录机器返回空切片）。
- 后端 `internal/gfserver/server.go`：
  - `GET /api/v1/dashboard` 响应**新增** `deliveries` 数组（旧字段 `nodes/execs/reports/trend/os_distribution/recent_execs/recent_reports/recent_logs` 全部保留）。
  - `handleDashboard` 汇总每台机器的六步状态，计算 `stage`、`current_step`、`step_status`、`needs_attention`。
  - 新增测试 `TestDashboardDeliveries`（覆盖未开始/进行中/失败待重跑/待复核/已完成五类机器）。
- 前端 `web/src/types/api.ts`：新增 `DashboardDelivery` 类型与 `DashboardData.deliveries`。
- 前端 `web/src/views/DashboardView.vue` 重写：
  - 左 2/3「机器清单（N 台）」表格：机器名、局域网 IP（多 IP 换行）、在线/离线、当前状态（阶段词 + "该我处理"标记）、操作「详情」。
  - 右 1/3 自上而下：「系统状态」（健康状态/服务版本/运行时长）与「最近报告」（最近 5 条 + "查看全部" + 下载）。
  - 删除：顶部 4 张统计卡、交付任务趋势柱状图、操作系统分布环形图、最新任务动态列表。
  - 「详情」跳转 `/nodes/:id/delivery`（该页已含六步流程、各步操作、验收报告、任务与日志）。

## 接口新增字段（`deliveries[]`）

| 字段 | 说明 |
|---|---|
| `machine_id` | 机器 ID |
| `hostname` | 机器名 |
| `ips` | 局域网 IP 列表 |
| `online` | 是否在线（心跳 90s 窗口） |
| `has_credentials` | 是否已登记 SSH 凭据 |
| `stage` | 阶段词：未开始 / 待预检 / …中 / 待复核 / 失败待重跑 / 已完成 |
| `current_step` | 当前步骤 key（如 `stress`），无则空串 |
| `step_status` | 当前步骤状态（`pending/running/success/failed/review`） |
| `needs_attention` | 是否"该我处理"（待复核 或 失败待重跑） |
| `steps` | 该机器的六步状态数组（`step`、`status`、`updated_at` 等） |

## 阶段判定规则（`deliveryStage`）

按 预检查 → 首次采集 → 压测计划 → 压力测试 → 二次采集 → 人工复核 顺序：

1. 无步骤记录 → `未开始`。
2. 任意步骤 `failed` → `失败待重跑`（`current_step` 为第一个失败步骤）。
3. 任意步骤 `running` → `<步骤简称>中`（预检中/采集中/压测计划中/压测中/二次采集中/复核中）。
4. 人工复核 `review`（待复核）→ `待复核`。
5. 之前全部成功、当前步骤 `pending` 且有前序完成 → `待<步骤简称>`；若为第一步/前序全未开始 → `未开始`。
6. 六步全部 `success` → `已完成`。
7. `needs_attention = stage ∈ {待复核, 失败待重跑}`。

> 说明：`running` 排在 `review` 之前——重跑早期步骤（如预检）时系统不会重置下游的 `review=review` 状态，先判 `running` 才不会在任务实际执行中误显示"待复核"。

## 测试与构建结果

- `go test ./internal/server` → 通过（含 `TestStoreListAllSteps`，日志 `task-1-tests.log`）。
- `go test ./internal/gfserver ./internal/server` → 通过（含 `TestDashboardDeliveries`，日志 `task-2-tests.log`）。
- `cd web && npm run build` → 通过（`vue-tsc --noEmit` + `vite build`，2.25s，日志 `task-3-build.log`；仅有既有 chunk >500kB 提示）。
- `go build -o /tmp/aisuan-gf ./cmd/aisuan-gf` → 通过，二进制已更新。
- 全量 `go build ./... && go test ./... && cd web && npm run build && go build -o /tmp/aisuan-gf ./cmd/aisuan-gf` → **通过**（exit 0；15 个包全部 ok，`internal/gfserver` 9.320s；`vite build` 2.27s；日志 `task-4-verify.log`）。
  - 说明：验证初期曾被另一个并发会话对 `internal/cli` 的未完成改动短暂阻塞（`newCheckToolsCmd` 重复声明、`newPresetsRemoveCmd` 参数不匹配，非本任务改动）；待其保存完成后重跑全量，已通过。
  - 评审后补强测试：`TestDashboardDeliveries` 覆盖 8 台机器（新增「前序成功+当前 pending→待采集」「复核待处理时重跑预检→预检中」「无 IP 节点 ips=[] 非 null」）；`TestDashboardEmptyData` 断言 `"deliveries":[]`。

## 运行/重启命令

```bash
cd /root/cli-aisuan
go build -o /tmp/aisuan-gf ./cmd/aisuan-gf
# 结束旧进程后（原 pid 1528932）：
setsid nohup /tmp/aisuan-gf --listen :8765 --data-dir /tmp/aisuan-gf-data </dev/null >/tmp/aisuan-gf.log 2>&1 &
curl -s http://10.10.0.24:8765/api/v1/health   # {"ok":true,...}
```

现网实例：`/tmp/aisuan-gf --listen :8765 --data-dir /tmp/aisuan-gf-data`（pid 1579257），局域网地址 http://10.10.0.24:8765 ，默认账号 admin/admin123。

## 截图与验收脚本

- 脚本：`acceptance/dashboard-redesign/scripts/shot_home.py`（Python Playwright，Chromium headless 1440×900）。
- 截图：`acceptance/dashboard-redesign/captures/home.png`（首页整页）、`captures/home-detail.png`（点「详情」后的节点交付页）。
- 自动检查结果（全部 ✓）：
  - 页面含「机器清单」「系统状态」「最近报告」；
  - 不含「操作系统分布」「交付任务趋势」「被测机器总数」「最新任务动态」；
  - 机器 7 台、排序为 cpu-node-b01 → cpu-node-b02 → edge-node-d01 → gpu-node-a01 → gpu-node-a02 → gpu-node-a03 → stor-node-c01（按机器名）；
  - 7 行「未开始」、7 个「详情」按钮；
  - 点「详情」跳转 `/#/nodes/srv-cpu-001/delivery`。

## 已知限制

- 现网数据目录是 7 台种子机器，均无 `delivery_steps` 记录且无新心跳，所以截图显示全部「离线」「未开始」，无"该我处理"标记——属于预期；"待复核/失败待重跑/进行中/已完成"分支由 `TestDashboardDeliveries` 单元测试覆盖。
- 未等待全部步骤的机器列表无搜索/筛选/自动刷新，点右上角「刷新」重新拉取。
- 本轮改动未做 git 提交（工作区有 94 处前序任务未提交改动，避免混合提交）；评审差异见 `.superpowers/sdd/2026-12-24-dashboard-redesign/baseline/` 快照。
