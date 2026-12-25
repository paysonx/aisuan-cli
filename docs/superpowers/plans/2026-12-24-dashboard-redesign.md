# 首页改版（Dashboard Redesign）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把首页从“统计大屏”改成“以每台机器的交付进度为主的交付工作台”，保留系统状态与最近报告。

**Architecture:** 在现有 `GET /api/v1/dashboard` 响应中新增 `deliveries` 数组：后端用新增的 `Store.ListAllSteps()` 一次取出全部交付步骤，按固定规则计算每台机器的当前阶段、步骤与“该我处理”标记；旧字段原样保留。前端把 `DashboardView.vue` 重写为左 2/3 机器清单、右 1/3 系统状态与最近报告，点击“详情”跳到 `/nodes/:id/delivery`。

**Tech Stack:** Go 1.27 + GoFrame v2.10.7（`internal/gfserver`）、SQLite（`internal/server`，纯 Go `modernc.org/sqlite`）、Vue 3 + TypeScript + Vite + Element Plus + Pinia + ECharts 5。

**Spec:** `docs/superpowers/specs/2026-12-24-dashboard-redesign-design.md`

## Global Constraints

- 不新增后端或前端依赖；沿用现有 `Store`、`writeJSON/writeErr/decodeJSON`、`nodeView`、`appStore` 与 `formatTime/formatUptime` 等工具。
- 旧 dashboard 字段（`nodes/execs/reports/trend/os_distribution/recent_execs/recent_reports/recent_logs`）保留且行为不变，既有 `dashboard_test.go` 断言不能被破坏。
- 阶段规则：按 `precheck → collect → stress-plan → stress → second-collect → review` 顺序；全部成功=已完成；任何步骤 `failed`=失败待重跑；`review` 步状态为 `review`=待复核；`running`=`<步骤简称>中`；`pending` 且前面无已完成步骤=未开始；`pending` 且前面已有完成步骤=`待<步骤简称>`。
- 步骤简称固定：`precheck` 预检、`collect` 采集、`stress-plan` 压测计划、`stress` 压测、`second-collect` 二次采集、`review` 复核。
- “该我处理”（`needs_attention`）= 当前阶段为 待复核 或 失败待重跑；不区分角色。
- 首页所有已登录角色看到同一内容；不提供搜索/筛选；机器清单前端固定排序。
- 页面文案中文、直白；取消顶部统计卡、任务趋势图、操作系统分布、最新任务动态。
- 提交只 `git add` 本计划涉及的文件，不要带入工作区里前序任务未提交的改动。

## Review Focus

- 机器没有任何 `delivery_steps` 记录：`deliveries` 仍需包含该机器，阶段为“未开始”、`current_step/step_status` 为空，接口不能 500 或漏机器。
- 步骤状态为 `failed` 或 `review`：`needs_attention=true`；`failed` 的判定不受在线/离线、是否登记凭据影响。
- 机器有多个 IP 或无 IP：多个全部显示，空数组显示“—”，不能 panic。
- `pending` 且前面已有成功步骤：阶段显示“待采集”等而不是“未开始”。
- 最近报告为 0 条或少于 5 条：切片不越界，空列表显示提示文案。

---

### Task 1: Store 新增全量步骤查询 `ListAllSteps`

**Files:**
- Modify: `internal/server/store.go`
- Test: `internal/server/store_test.go`

**Interfaces:**
- Consumes: 现有 `Store`、`DeliveryStepState`、`scanStep(rows)`、`ListSteps(machineID string) ([]DeliveryStepState, error)`。
- Produces: `func (s *Store) ListAllSteps() ([]DeliveryStepState, error)` — 返回全部机器的全部步骤行，按 `machine_id ASC, step` 的固定六步顺序排序；空库返回空切片、无 error。

- [ ] **Step 1: 在 `internal/server/store_test.go` 写失败测试**

```go
func TestStoreListAllSteps(t *testing.T) {
	st, _ := testStore(t)
	// 空库返回空切片
	empty, err := st.ListAllSteps()
	if err != nil {
		t.Fatalf("ListAllSteps empty: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("空库 len=%d, 期望 0", len(empty))
	}
	// 两台机器，每台两步；m-1 的步骤按固定顺序返回
	for _, step := range []DeliveryStepState{
		{MachineID: "m-2", Step: StepPrecheck, Status: StepPending},
		{MachineID: "m-1", Step: StepCollect, Status: StepSuccess},
		{MachineID: "m-1", Step: StepPrecheck, Status: StepSuccess},
		{MachineID: "m-1", Step: StepReview, Status: StepReviewPending},
	} {
		if err := st.UpsertStep(step); err != nil {
			t.Fatalf("UpsertStep %s/%s: %v", step.MachineID, step.Step, err)
		}
	}
	all, err := st.ListAllSteps()
	if err != nil {
		t.Fatalf("ListAllSteps: %v", err)
	}
	if len(all) != 4 {
		t.Fatalf("len(all)=%d, 期望 4", len(all))
	}
	want := []struct {
		machine string
		step    DeliveryStep
	}{
		{"m-1", StepPrecheck},
		{"m-1", StepCollect},
		{"m-1", StepReview},
		{"m-2", StepPrecheck},
	}
	for i, w := range want {
		if all[i].MachineID != w.machine || all[i].Step != w.step {
			t.Fatalf("第 %d 行 = %s/%s, 期望 %s/%s", i, all[i].MachineID, all[i].Step, w.machine, w.step)
		}
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd /root/cli-aisuan && go test ./internal/server -run TestStoreListAllSteps -v`
Expected: FAIL，编译错误 `st.ListAllSteps undefined`

- [ ] **Step 3: 在 `internal/server/store.go` 实现 `ListAllSteps`**

紧挨 `ListSteps` 添加；SQL 与 `ListSteps` 相同但去掉 `WHERE machine_id = ?`，并先按 `machine_id ASC` 再按现有 `CASE step ... END, step ASC` 排序；循环体复用 `scanStep(rows)`；查询失败返回 `fmt.Errorf("查询交付步骤失败: %w", err)`，扫描失败返回 `fmt.Errorf("扫描交付步骤失败: %w", err)`；返回 `out := make([]DeliveryStepState, 0)`。

- [ ] **Step 4: 运行测试确认通过**

Run: `cd /root/cli-aisuan && go test ./internal/server -run 'TestStoreListSteps|TestStoreListAllSteps' -v`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
cd /root/cli-aisuan && git add internal/server/store.go internal/server/store_test.go \
  && git commit -m "feat(store): 新增 ListAllSteps 全量交付步骤查询"
```

---

### Task 2: Dashboard 响应新增 `deliveries`

**Files:**
- Modify: `internal/gfserver/server.go`
- Test: `internal/gfserver/dashboard_test.go`

**Interfaces:**
- Consumes: Task 1 的 `(s *Store) ListAllSteps() ([]DeliveryStepState, error)`；现有 `handleDashboard`、`dashboardResponse`、`s.viewOf(n) nodeView`、`s.online(lastSeen)`、`DashboardDelivery` 字段。
- Produces:
  ```go
  type dashboardDelivery struct {
      MachineID      string                         `json:"machine_id"`
      Hostname       string                         `json:"hostname"`
      IPs            []string                       `json:"ips"`
      Online         bool                           `json:"online"`
      HasCredentials bool                           `json:"has_credentials"`
      Stage          string                         `json:"stage"`
      CurrentStep    string                         `json:"current_step"`
      StepStatus     string                         `json:"step_status"`
      NeedsAttention bool                           `json:"needs_attention"`
      Steps          []server.DeliveryStepState     `json:"steps"`
  }
  func deliveryStage(steps []server.DeliveryStepState) (stage, currentStep, stepStatus string, needsAttention bool)
  ```
  `dashboardResponse` 增加 `Deliveries []dashboardDelivery \`json:"deliveries"\``。

- [ ] **Step 1: 在 `internal/gfserver/dashboard_test.go` 写失败测试**（新增 import `"aisuan/internal/server"`）

```go
func TestDashboardDeliveries(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return now })
	for _, id := range []string{"n-nosteps", "n-running", "n-failed", "n-review", "n-done"} {
		if err := s.store.UpsertNodeAt(contract.NodeReport{
			MachineID: id, Hostname: "host-" + id, IPs: []string{"10.10.0.9"},
		}, now); err != nil {
			t.Fatal(err)
		}
	}
	steps := []server.DeliveryStepState{
		{MachineID: "n-running", Step: server.StepPrecheck, Status: server.StepSuccess},
		{MachineID: "n-running", Step: server.StepCollect, Status: server.StepRunning},
		{MachineID: "n-failed", Step: server.StepPrecheck, Status: server.StepSuccess},
		{MachineID: "n-failed", Step: server.StepCollect, Status: server.StepSuccess},
		{MachineID: "n-failed", Step: server.StepStressPlan, Status: server.StepSuccess},
		{MachineID: "n-failed", Step: server.StepStress, Status: server.StepFailed},
		{MachineID: "n-review", Step: server.StepPrecheck, Status: server.StepSuccess},
		{MachineID: "n-review", Step: server.StepCollect, Status: server.StepSuccess},
		{MachineID: "n-review", Step: server.StepStressPlan, Status: server.StepSuccess},
		{MachineID: "n-review", Step: server.StepStress, Status: server.StepSuccess},
		{MachineID: "n-review", Step: server.StepSecondCollect, Status: server.StepSuccess},
		{MachineID: "n-review", Step: server.StepReview, Status: server.StepReviewPending},
		{MachineID: "n-done", Step: server.StepPrecheck, Status: server.StepSuccess},
		{MachineID: "n-done", Step: server.StepCollect, Status: server.StepSuccess},
		{MachineID: "n-done", Step: server.StepStressPlan, Status: server.StepSuccess},
		{MachineID: "n-done", Step: server.StepStress, Status: server.StepSuccess},
		{MachineID: "n-done", Step: server.StepSecondCollect, Status: server.StepSuccess},
		{MachineID: "n-done", Step: server.StepReview, Status: server.StepSuccess},
	}
	for _, st := range steps {
		if err := s.store.UpsertStep(st); err != nil {
			t.Fatalf("UpsertStep %s/%s: %v", st.MachineID, st.Step, err)
		}
	}
	st, body, _ := doReq(t, "GET", base+"/api/v1/dashboard", nil)
	if st != 200 {
		t.Fatalf("dashboard = %d %s", st, body)
	}
	d := decodeBody[dashboardResponse](t, body)
	if len(d.Deliveries) != 5 {
		t.Fatalf("deliveries=%d, 期望 5", len(d.Deliveries))
	}
	byID := make(map[string]dashboardDelivery, len(d.Deliveries))
	for _, dv := range d.Deliveries {
		byID[dv.MachineID] = dv
	}
	cases := []struct {
		id, stage, step, status string
		attention               bool
	}{
		{"n-nosteps", "未开始", "", "", false},
		{"n-running", "采集中", "collect", "running", false},
		{"n-failed", "失败待重跑", "stress", "failed", true},
		{"n-review", "待复核", "review", "review", true},
		{"n-done", "已完成", "", "", false},
	}
	for _, c := range cases {
		dv, ok := byID[c.id]
		if !ok {
			t.Fatalf("缺少机器 %s", c.id)
		}
		if dv.Stage != c.stage || dv.CurrentStep != c.step || dv.StepStatus != c.status || dv.NeedsAttention != c.attention {
			t.Fatalf("%s: got stage=%q step=%q status=%q attention=%v, want %q %q %q %v",
				c.id, dv.Stage, dv.CurrentStep, dv.StepStatus, dv.NeedsAttention, c.stage, c.step, c.status, c.attention)
		}
		if !dv.Online || dv.Hostname == "" || len(dv.IPs) != 1 {
			t.Fatalf("%s: online/hostname/ips 缺失: %+v", c.id, dv)
		}
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd /root/cli-aisuan && go test ./internal/gfserver -run TestDashboardDeliveries -v`
Expected: FAIL，编译错误 `undefined: ... dashboardDelivery` / `deliveryStage`

- [ ] **Step 3: 在 `internal/gfserver/server.go` 实现**

1. 在 `dashboardResponse` 加字段 `Deliveries []dashboardDelivery \`json:"deliveries"\``，并定义 `dashboardDelivery`（字段见 Interfaces）。
2. 在 `handleDashboard` 中，`nodes` 查询之后调用 `steps, err := s.store.ListAllSteps()`；失败则 `writeErr(r, 500, "查询交付步骤失败："+err.Error())` 并返回。
3. 把 `steps` 按 `MachineID` 分组为 `map[string][]server.DeliveryStepState`；按 `nodes` 顺序构造 `deliveries := make([]dashboardDelivery, 0, len(nodes))`；每台机器：
   - `v := s.viewOf(n)`
   - `stage, cur, st := deliveryStage(group[n.MachineID])`
   - `attention := stage == "待复核" || stage == "失败待重跑"`
   - `Steps` 用 `group[n.MachineID]`（空时用 `[]server.DeliveryStepState{}`，保证 JSON 是 `[]` 不是 `null`）。
4. 实现 `deliveryStage`：
   - 定义 `deliveryStepOrder = []server.DeliveryStep{StepPrecheck, StepCollect, StepStressPlan, StepStress, StepSecondCollect, StepReview}` 与 `stepShortNames = map[server.DeliveryStep]string{"precheck":"预检","collect":"采集","stress-plan":"压测计划","stress":"压测","second-collect":"二次采集","review":"复核"}`。
   - `byStep` 建档；`len(steps)==0` 返回 `"未开始","","",false`。
   - 按顺序找第一个 `Status==StepFailed` 的步骤 → `"失败待重跑", string(step), "failed", true`。
   - `review` 步存在且状态为 `StepReviewPending` → `"待复核","review","review",true`。
   - 顺序遍历：`success` 计入 `completed`；`running` → `short+"中", key, "running", false`；`pending`/缺失且 `completed==0` → `"未开始", keyOrEmpty, "pendingOrEmpty", false`；`pending`/缺失且 `completed>0` → `"待"+short, key, "pending", false`。
   - 全部 success → `"已完成","","",false`。
   - 特别注意：机器存在部分步骤行但缺失 precheck 行时，按“缺失即 pending”处理，不能 panic。
5. `d := ...; d.Deliveries = deliveries` 后再 `writeJSON`。

- [ ] **Step 4: 运行新旧测试确认通过**

Run: `cd /root/cli-aisuan && go test ./internal/gfserver -run 'TestDashboard' -v`
Expected: `TestDashboardAggregates` 与 `TestDashboardDeliveries` 全部 PASS。

- [ ] **Step 5: 提交**

```bash
cd /root/cli-aisuan && git add internal/gfserver/server.go internal/gfserver/dashboard_test.go \
  && git commit -m "feat(dashboard): deliveries 返回每台机器当前交付阶段"
```

---

### Task 3: 首页前端改版

**Files:**
- Modify: `web/src/types/api.ts`
- Modify: `web/src/views/DashboardView.vue`

**Interfaces:**
- Consumes: Task 2 的 `deliveries` 字段；现有 `fetchDashboard(): Promise<DashboardData>`、`downloadReport(id, filename)`、`useAppStore()`（`config.version`、`config.uptime_s`、`healthStatus`、`loadConfig()`、`checkHealth()`）、`formatTime`、`formatUptime`、`ApiError`、`PageHeader`。
- Produces: `export interface DashboardDelivery` 与 `DashboardData.deliveries: DashboardDelivery[]`；新首页渲染与交互。

- [ ] **Step 1: 更新 `web/src/types/api.ts`**

```ts
export interface DashboardDelivery {
  machine_id: string
  hostname: string
  ips: string[]
  online: boolean
  has_credentials: boolean
  stage: string
  current_step: string
  step_status: string
  needs_attention: boolean
  steps: DeliveryStepState[]
}
```

在 `DashboardData` 增加 `deliveries: DashboardDelivery[]`（保留其余旧字段）。

- [ ] **Step 2: 重写 `web/src/views/DashboardView.vue`**

删除 `StatCard`、`ChartCard`、`TrendChart`、`OsDonut` 的 import 与 usage，删除趋势图、OS 分布、顶部统计卡、最新任务动态、`openExec`、`recentExecs`、`recentLogs`。保留 `PageHeader`、刷新按钮、loading/error 状态、`load()`（并行 `fetchDashboard()`、`appStore.loadConfig()`、`appStore.checkHealth()`；失败用现有 `ApiError` 文案）。

结构与内容（所有读数据用 computed 派生）：

1. `PageHeader`：标题“首页”，右侧“刷新”按钮（沿用现有 `Refresh` 图标和样式）。
2. 主体 `<el-row :gutter="16">`：
   - 左列 `:span="16"`，一张卡标题“机器清单（{{ deliveries.length }} 台）”：
     - 空态 `el-empty description="暂无被测机器"`。
     - 否则 `el-table :data="sortedDeliveries"`（或等价行布局），每行依次展示：
       - 机器名：`d.hostname || d.machine_id`
       - 局域网 IP：`d.ips.length ? d.ips.join('、') : '—'`
       - 在线状态：`el-tag`，`d.online` 为“在线”(success)，否则“离线”(info)
       - 当前状态：`el-tag` 显示 `d.stage`；类型映射：已完成 success、失败待重跑 danger、待复核 warning、未开始 info、其余 primary；`d.needs_attention` 为真时紧邻加一个 danger/warning `el-tag`“该我处理”
       - 操作：`el-button link type="primary"`“详情” → `router.push(`/nodes/${d.machine_id}/delivery`)`
       - 注意：`d.ips` 若为 `null/undefined` 也要安全显示“—”。
   - 右列 `:span="8"`，两张卡上下排列：
     - 卡“系统状态”：三行 `健康状态`（`healthText`：`ok`→“服务运行正常”、`down`→“服务不可用”、否则“检测中”）、`服务版本`（`config?.version || '—'`）、`运行时长`（`config ? formatUptime(config.uptime_s) : '—'`）。
     - 卡“最近报告”：标题右侧“查看全部”按钮 → `router.push('/reports')`；列表 `recentReports = data.recent_reports.slice(0, 5)`，每项显示 `filename`、`machine_id`、`formatTime(uploaded_at)` 与“下载”按钮（所有登录角色可点，不按 `isAdmin` 隐藏），点击调用现有 `handleReportDownload(report)`（下载中 `downloadingReportId` 防重复点击、成功/失败 `ElMessage` 提示同现有实现）；空态“暂无报告”。
3. `sortedDeliveries` 排序：复制后比较 `(hostname || machine_id).toLowerCase()` 升序 → `ips[0] || ''` 升序 → `machine_id` 升序。
4. 页面样式保持现有卡片/间距风格，不引入图表和大数字卡。

- [ ] **Step 3: 前端类型检查与构建**

Run: `cd /root/cli-aisuan/web && npm run build`
Expected: `vue-tsc --noEmit` 与 `vite build` 均通过、输出 `../internal/gfserver/dist`。

- [ ] **Step 4: 提交**

```bash
cd /root/cli-aisuan && git add web/src/types/api.ts web/src/views/DashboardView.vue internal/gfserver/dist \
  && git commit -m "feat(web): 首页改为机器交付总览"
```

---

### Task 4: 构建、重启与截图验收

**Files:**
- Create: `acceptance/dashboard-redesign/captures/home.png`（Playwright 截图）
- Create: `acceptance/dashboard-redesign/README.md`（验收步骤与结论）

**Interfaces:**
- Consumes: 前面任务完成后的代码与构建产物；现有 `/tmp/aisuan-gf` 运行实例（`--listen :8765 --data-dir /tmp/aisuan-gf-data`，日志 `/tmp/aisuan-gf.log`）；Playwright（python）。

- [ ] **Step 1: 全量测试与构建**

Run: `cd /root/cli-aisuan && go build ./... && go test ./... && cd web && npm run build && go build -o /tmp/aisuan-gf ./cmd/aisuan-gf`
Expected: 全部通过，二进制更新。

- [ ] **Step 2: 重启现有实例（保留数据目录与端口）**

先查当前进程（`ps -ef | grep '[a]isuan-gf'`），结束占用 8765 的旧进程，再启动：

```bash
nohup /tmp/aisuan-gf --listen :8765 --data-dir /tmp/aisuan-gf-data > /tmp/aisuan-gf.log 2>&1 &
```

等待并检查 `curl -s http://10.10.0.24:8765/api/v1/health` 返回 200。

- [ ] **Step 3: Playwright 截图首页**

用 python playwright（chromium headless，1440×900）登录 `http://127.0.0.1:8765`（admin/admin123），进入首页后截整页图保存到 `acceptance/dashboard-redesign/captures/home.png`。检查截图：左 2/3 机器清单、右 1/3 系统状态+最近报告、无趋势图/OS 分布/统计卡/任务动态、机器按名排序、阶段词与“该我处理”标记正确、详情按钮存在。再用同一脚本点一台机器的“详情”确认跳到 `/nodes/:id/delivery`。

- [ ] **Step 4: 写验收说明并提交**

`acceptance/dashboard-redesign/README.md` 记录：改动摘要、接口新增字段、阶段规则、测试与构建结果、重启命令、截图路径、已知限制（现网 7 台种子机器无步骤记录 → 全部显示“未开始”，属正常）。

```bash
cd /root/cli-aisuan && git add acceptance/dashboard-redesign \
  && git commit -m "test(dashboard): 首页改版验收截图与说明"
```

---

## 自检（写完计划后执行）

- 规格覆盖：机器清单/布局/排序/阶段词/在线离线/该我处理/详情跳转/系统状态/最近报告/去掉的块 —— 由 Task 2（数据）+ Task 3（界面）+ Task 4（验收）覆盖。
- 边界：无步骤、失败、待复核、多 IP、0 报告 → Task 2 测试与 Task 3 空态/兜底。
- 类型一致：`dashboardDelivery` 字段与 `DashboardDelivery` 一一对应；`step_status` 取值 `"pending"|"running"|"failed"|"review"|""`。
