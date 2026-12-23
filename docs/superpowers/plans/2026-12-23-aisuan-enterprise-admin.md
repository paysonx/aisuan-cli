# AISUAN 交付管理 Vue 3 企业级后台实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把 `aisuan-gf` 演示服务端的前端升级为 Vue 3 + Element Plus + ECharts 企业级后台（仪表盘、列表筛选分页、详情抽屉、凭据登记、真实 SSH 重跑、系统设置），并由 GoFrame 演示服务端 + 真实 SQLite Store 提供对应 API。

**Architecture:** 先给 `internal/server/store.go` 增量加方法（settings 表、带时间参数写入、单条/删除方法）；再改 `internal/gfserver`：配置读写锁 + PUT config、节点/执行/报告/日志的筛选排序分页、dashboard 聚合、删除端点、凭据登记、重跑（注入 dialer），全部用 GoFrame `ghttp` 真实回环端口做集成测试；随后在 `web/` 建 Vue 3 + TypeScript + Vite 工程（Element Plus 浅色主题 + 深色侧栏、hash 路由、Pinia、ECharts 按需引入），构建产物输出到 `internal/gfserver/dist/` 并提交入库；最后把 `go:embed` 从 `static` 切到 `dist`、删除旧 `static/`，执行 curl 与 Playwright 端到端验证。

**Tech Stack:** Go 1.27.5、GoFrame v2.10.7、modernc.org/sqlite；Vue 3.5.48、Vue Router 4.6.5、Pinia 3.0.4、Element Plus 2.14.10、@element-plus/icons-vue 2.3.2、ECharts 5.6.0、Vite 7.3.8、@vitejs/plugin-vue 6.1.2、TypeScript 5.9.3、vue-tsc 3.4.4；Node v26.15.1（nvm，npm 11.21.3）；Python Playwright 1.65.3 + Chromium。

**Spec:** `docs/superpowers/specs/2026-12-23-aisuan-enterprise-admin-design.md`（rev 3，随计划一起读）

## Global Constraints

- GoFrame `ghttp` + 真实 SQLite `Store`；响应统一用 `writeJSON`/`writeErr`（内部 `WriteHeader` + `WriteJson`），错误体 `{"error":"中文..."}`。
- Store 为 `SetMaxOpenConns(1)` 单连接：新方法不得嵌套占用连接，多语句必须在同一个 `tx` 内。
- 单二进制：`go:embed` 内嵌前端构建产物；**`internal/gfserver/dist/` 提交入库**，`web/node_modules/` 加入 `.gitignore`，**不得忽略 dist**。
- 安全：API 永不返回 SSH 凭据明细；节点视图仅 `has_credentials` 布尔；凭据登记响应只含 `ok/machine_id/username/auth_type`；`Report.StoredPath` 保持 `json:"-"`；报告列表/节点详情中的 recent_reports 不含 `manifest`；GET 报告详情含 manifest。
- API 兼容：保留既有路径与数组键 `nodes`/`results`/`reports`/`logs`，新增 `total`/`page`/`page_size`；`GET /api/v1/logs` 改最新在前；`GET /api/v1/reports` 列表项不带 manifest。
- 校验范围（服务端与前端一致）：`online_window_s ∈ [10, 604800]`（默认 90，上限 7 天）；`exec_timeout_s ∈ [5, 3600]`（默认 60）。
- 列表参数兜底：`page < 1`/非数字 → 1；`page_size` 缺省 10（日志 50）、`<1` → 默认、`>100` → 100；未知 `sort`/`status`/`level` → 默认；查询参数非法**不返回 400**。
- 重跑语义：非零退出码 = 正常结果（200 + 落库）；无凭据 400 `该节点尚未登记 SSH 凭据，无法重跑`；拨号/通道失败 502；超时 504；不修改原记录；不伪造结果。
- 主题：Element Plus 浅色主题（不启用 `html.dark`）+ 深色侧栏；品牌绿 `#76b900`/`#5b9704`/`rgba(118,185,0,0.12)`、点缀橙 `#ff6b2c`、深墨 `#111b2e`、侧栏 `#0f1115`/`#181c24`、页面底 `#f8f9fb`、卡片 `#ffffff`、边框 `#e1e5df`、正文 `#1f2937`、次要 `#6b7280`、danger `#f56c6c`、warning `#ffb020`、ok `#67c23a`、圆角 `4px`；字体 `IBM Plex Sans`/`Inter`/`IBM Plex Mono` 渐进增强，回退 `PingFang SC`/`Microsoft YaHei`/system-ui。
- 非目标：不做登录/鉴权/RBAC、WebSocket 终端、SFTP UI、SSE、凭据删除/轮换审计、移动端 App；不改生产 `aisuan-server`（`internal/server` 只增量加导出方法）；不引 CDN 作为运行时必需。
- 所有展示数据来自真实 Store / 真实运行时状态；种子仅 `--seed` 且库为空时写入；不内置心跳模拟器。
- 资源路径：`/root/cli-aisuan`；本机 Node 已装于 `~/.nvm/versions/node/v26.15.1/bin`（`npm` 可用），网络可达 registry.npmjs.org；本次统一用 `npm`（不用 pnpm/corepack）。

## Review Focus

- **垃圾查询参数**（`page=0`、`page=abc`、`page_size=9999`、未知 `sort`/`status`/`level`）：任何列表端点必须回退默认值/上限 100 并返回 200 合法 JSON，而不是 400/500 或 `null` 数组。→ Task 3/4/5/6 的列表测试覆盖。
- **重跑退出码与错误映射**：远端命令退出码非零必须当作成功结果 200 落库（不是 502）；只有拨号/执行通道失败才 502，超时 504，未登记凭据 400。→ Task 4 的 `TestRetryExec*` 覆盖。
- **删除时关联数据缺失**：报告归档文件不存在、节点本就没有凭据时删除仍须 200 且 DB 行被删；重复删除返回 404 而不是 500。→ Task 1/3/5 测试覆盖。
- **配置持久化的空值/越界/脏数据**：`PUT config` 缺失字段保留当前值、显式 `0`/负数/越界 400；DB 里存在越界或非数字设置时启动必须回退默认值不崩。→ Task 2 测试覆盖。
- **凭据隐私与字段组合**：凭据登记响应和任何 GET 响应不得包含 password/private_key 明文；空密码（password 认证）、空私钥（key 认证）、空白用户名、未知 `auth_type` 必须 400。→ Task 3 测试覆盖。

---

## File Structure

**后端（Go）**
- Modify `internal/server/store.go`：settings 表迁移 + 增量导出方法（时间参数写入、Get/Delete/设置）。
- Modify `internal/server/store_test.go`：Store 增量方法单测。
- Modify `internal/gfserver/server.go`：配置读写锁与动态值、分页辅助（`parsePage`/`pageSlice`）；列表筛选排序分页、dashboard、DELETE、凭据登记、重跑、PUT config。
- Create `internal/gfserver/server_test.go`：回环 `ghttp` 测试辅助（`startTestServer`、`doReq`、`decodeBody`）与所有 gfserver 集成测试（可拆成 `nodes_test.go`/`execs_test.go`/`reports_test.go`/`logs_test.go`/`config_test.go`/`dashboard_test.go`，按任务落盘）。
- Modify `internal/gfserver/seed.go`：7 节点（6 在线 + 1 离线 30 天）、21 条近 7 天执行（3 次失败）、6 份报告。
- Modify `internal/gfserver/embed.go`：`//go:embed dist`，补齐 woff2 等 MIME（Task 17）。
- Delete `internal/gfserver/static/`（Task 17）；其 `logo.svg` 先复制到 `web/public/logo.svg`（Task 9）。
- Modify `Makefile`：新增 `web-build` 目标（Task 17）；Modify `.gitignore`：`web/node_modules/`（Task 9）。

**前端（`web/`，新建）**
- `package.json`、`package-lock.json`、`vite.config.ts`、`tsconfig.json`、`index.html`、`env.d.ts`
- `public/logo.svg`
- `src/main.ts`、`src/App.vue`
- `src/router/index.ts`
- `src/types/api.ts`
- `src/api/request.ts`、`src/api/index.ts`
- `src/utils/format.ts`、`src/utils/echarts.ts`
- `src/stores/app.ts`
- `src/styles/tokens.css`、`element-theme.css`、`base.css`、`index.css`
- `src/layouts/AdminLayout.vue`
- `src/components/AppSidebar.vue`、`AppHeader.vue`、`TagsView.vue`、`PageHeader.vue`
- `src/components/StatCard.vue`、`ChartCard.vue`、`TrendChart.vue`、`OsDonut.vue`
- `src/components/NodeDetailDrawer.vue`、`ExecDetailDrawer.vue`、`ReportDetailDrawer.vue`
- `src/views/DashboardView.vue`、`NodesView.vue`、`ExecsView.vue`、`ReportsView.vue`、`LogsView.vue`、`SettingsView.vue`

---

### Task 0: 基线提交

**Files:**
- Add（入库）: 计划文档 `docs/superpowers/plans/2026-12-23-aisuan-enterprise-admin.md`
- Add（入库）: 既有未提交的 `internal/gfserver/`、`cmd/aisuan-gf/`、`acceptance/`、`go.mod`、`go.sum`、`internal/server/store.go`

- [ ] **Step 1: 确认工作区与测试基线**

Run: `cd /root/cli-aisuan && git status --short && go build ./... && go test ./internal/server/...`
Expected: 能列出既有 WIP；构建与既有测试通过（记录基线，不做修改）。

- [ ] **Step 2: 基线提交**

```bash
cd /root/cli-aisuan
git add -A
git commit -m "chore: baseline GoFrame demo server and enterprise admin plan"
```

---

### Task 1: Store 增量方法（settings 表、回填时间、单条/删除）

**Files:**
- Modify: `internal/server/store.go`
- Test: `internal/server/store_test.go`

**Interfaces:**
- Consumes: 现有 `Store`、`Node`、`Credentials`、`ExecResult`、`Report`、`ErrNotFound`、`unixNano/fromUnixNano`、`s.now`。
- Produces（后续任务依赖的精确签名）:
  - `func (s *Store) UpsertNodeAt(rep contract.NodeReport, at time.Time) error`
  - `func (s *Store) SaveExecResultAt(machineID, cmd string, exitCode int, stdout, stderr string, durationMs int64, at time.Time) (ExecResult, error)`
  - `func (s *Store) SaveReportAt(machineID, filename string, size int64, manifest []byte, storedPath string, at time.Time) (Report, error)`
  - `func (s *Store) GetExecResult(id int64) (ExecResult, error)`
  - `func (s *Store) DeleteExecResult(id int64) error`
  - `func (s *Store) DeleteReport(id int64) error`
  - `func (s *Store) DeleteNode(machineID string) error`
  - `func (s *Store) GetSetting(key string) (string, error)`
  - `func (s *Store) SetSetting(key, value string) error`
  - 既有 `UpsertNode`/`SaveExecResult`/`SaveReport` 签名与行为不变，分别改为委托给对应的 `*At` 方法（传 `s.now()` / `s.now().UTC()`）。

- [ ] **Step 1: 写失败测试**

在 `internal/server/store_test.go` 追加（沿用 `testStore(t)` 与 `fakeClock`）：

```go
func TestStoreAtMethodsUseGivenTimestamps(t *testing.T) {
	st, _ := testStore(t)
	at := time.Date(2026, 12, 1, 8, 30, 0, 0, time.FixedZone("CST", 8*3600))
	if err := st.UpsertNodeAt(contract.NodeReport{MachineID: "m-1", Hostname: "h", OS: "Ubuntu"}, at); err != nil {
		t.Fatalf("UpsertNodeAt: %v", err)
	}
	exec, err := st.SaveExecResultAt("m-1", "echo hi", 0, "hi\n", "", 12, at)
	if err != nil || !exec.CreatedAt.Equal(at.UTC()) {
		t.Fatalf("SaveExecResultAt CreatedAt = %v, err = %v", exec.CreatedAt, err)
	}
	rep, err := st.SaveReportAt("m-1", "r.json", 3, []byte(`{"a":1}`), "/tmp/r.json", at)
	if err != nil || !rep.UploadedAt.Equal(at.UTC()) {
		t.Fatalf("SaveReportAt UploadedAt = %v, err = %v", rep.UploadedAt, err)
	}
	n, _ := st.GetNode("m-1")
	if !n.LastSeen.Equal(at.UTC()) || !n.CreatedAt.Equal(at.UTC()) {
		t.Fatalf("node 时间 = %v / %v，期望 %v", n.LastSeen, n.CreatedAt, at.UTC())
	}
}

func TestStoreExecAndReportDelete(t *testing.T) {
	st, _ := testStore(t)
	exec, _ := st.SaveExecResult("m-1", "cmd", 0, "", "", 5)
	got, err := st.GetExecResult(exec.ID)
	if err != nil || got.Cmd != "cmd" {
		t.Fatalf("GetExecResult = %+v, err = %v", got, err)
	}
	if _, err := st.GetExecResult(999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("缺失 exec 期望 ErrNotFound，得到 %v", err)
	}
	if err := st.DeleteExecResult(exec.ID); err != nil {
		t.Fatalf("DeleteExecResult: %v", err)
	}
	if err := st.DeleteExecResult(exec.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("重复删除 exec 期望 ErrNotFound，得到 %v", err)
	}
	rep, _ := st.SaveReport("m-1", "a.json", 10, []byte(`{}`), "/tmp/a.json")
	if err := st.DeleteReport(rep.ID); err != nil {
		t.Fatalf("DeleteReport: %v", err)
	}
	if _, err := st.GetReport(rep.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("删除后 GetReport 期望 ErrNotFound，得到 %v", err)
	}
	if err := st.DeleteReport(rep.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("重复删除 report 期望 ErrNotFound，得到 %v", err)
	}
}

func TestStoreDeleteNodeCascadesCredentialsOnly(t *testing.T) {
	st, _ := testStore(t)
	_ = st.UpsertNode(contract.NodeReport{MachineID: "m-1", Hostname: "h", OS: "Ubuntu"})
	_ = st.SaveCredentials(Credentials{MachineID: "m-1", Username: "root", AuthType: "password", Password: "p"})
	exec, _ := st.SaveExecResult("m-1", "cmd", 0, "", "", 1)
	rep, _ := st.SaveReport("m-1", "a.json", 1, []byte(`{}`), "/tmp/a.json")
	if err := st.DeleteNode("m-1"); err != nil {
		t.Fatalf("DeleteNode: %v", err)
	}
	if _, err := st.GetNode("m-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("删除后节点期望 ErrNotFound，得到 %v", err)
	}
	if _, err := st.GetCredentials("m-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("删除后凭据期望 ErrNotFound，得到 %v", err)
	}
	if _, err := st.GetExecResult(exec.ID); err != nil {
		t.Fatalf("执行历史应保留: %v", err)
	}
	if _, err := st.GetReport(rep.ID); err != nil {
		t.Fatalf("报告应保留: %v", err)
	}
	if err := st.DeleteNode("m-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("重复删除节点期望 ErrNotFound，得到 %v", err)
	}
}

func TestStoreSettingsRoundTrip(t *testing.T) {
	st, _ := testStore(t)
	if _, err := st.GetSetting("online_window_s"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("缺失设置期望 ErrNotFound，得到 %v", err)
	}
	if err := st.SetSetting("online_window_s", "90"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if err := st.SetSetting("online_window_s", "600"); err != nil {
		t.Fatalf("SetSetting overwrite: %v", err)
	}
	got, err := st.GetSetting("online_window_s")
	if err != nil || got != "600" {
		t.Fatalf("GetSetting = %q, err = %v", got, err)
	}
}
```

- [ ] **Step 2: 运行测试确认编译失败**

Run: `cd /root/cli-aisuan && go test ./internal/server/ -run 'TestStore(AtMethods|ExecAndReportDelete|DeleteNodeCascadesCredentialsOnly|SettingsRoundTrip)' -v`
Expected: FAIL，编译错误提示 `st.UpsertNodeAt undefined` 等。

- [ ] **Step 3: 实现**

- `migrate()` 的 `stmts` 追加建表 SQL：

```sql
CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL,
  updated_at INTEGER NOT NULL
)
```

- `UpsertNode` 委托 `UpsertNodeAt(rep, s.now())`；`SaveExecResult` 委托 `SaveExecResultAt(..., s.now().UTC())`；`SaveReport` 委托 `SaveReportAt(..., s.now().UTC())`。**删除**原函数体内联实现，避免重复。
- `*At` 方法：所有时间以 `unixNano(at.UTC())` 落库；`SaveExecResultAt` 返回的 `ExecResult.CreatedAt` 与 `SaveReportAt` 返回的 `Report.UploadedAt` 为 `at.UTC()`。
- `GetExecResult`：`sql.ErrNoRows` → `ErrNotFound`；其他错误包 `查询执行历史失败：%w`。`DeleteExecResult`/`DeleteReport`：`RowsAffected()==0` → `ErrNotFound`。`DeleteNode`：在单个 `tx`（`s.db.Begin()`，defer `Rollback`）里先 `DELETE FROM ssh_credentials WHERE machine_id=?` 再 `DELETE FROM nodes WHERE machine_id=?`，后者影响 0 行则返回 `ErrNotFound`，提交失败包错误；不得嵌套查询 Store 其他方法。
- `GetSetting`：`sql.ErrNoRows` → `ErrNotFound`；`SetSetting`：`INSERT INTO settings(key,value,updated_at) VALUES(?,?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`（`updated_at = unixNano(s.now())`）。

- [ ] **Step 4: 运行测试确认通过**

Run: `cd /root/cli-aisuan && go test ./internal/server/...`
Expected: PASS（含全部既有 Store 测试）。

- [ ] **Step 5: 提交**

```bash
cd /root/cli-aisuan && git add internal/server/store.go internal/server/store_test.go
git commit -m "feat(store): add settings table and timestamp/delete helpers"
```

---

### Task 2: gfserver 动态配置、PUT config、测试基础设施

**Files:**
- Modify: `internal/gfserver/server.go`
- Test: `internal/gfserver/server_test.go`（新建，含回环测试辅助与配置测试；后续任务继续往里加或用同包新 `_test.go` 文件）

**Interfaces:**
- Consumes: Task 1 的 `GetSetting`/`SetSetting`；`server.Dialer`/`server.RealDialer`/`server.SSHConn`；`ghttp.Server`。
- Produces:
  - `Server` 字段新增 `dialer server.Dialer`（`New` 默认 `server.RealDialer{}`）、`now func() time.Time`（默认 `time.Now`）、`startedAt time.Time`、`cfgMu sync.RWMutex`；`cfg` 受 `cfgMu` 保护。
  - 常量：`defaultOnlineWindowS = 90`、`minOnlineWindowS = 10`、`maxOnlineWindowS = 604800`、`defaultExecTimeoutS = 60`、`minExecTimeoutS = 5`、`maxExecTimeoutS = 3600`、`settingOnlineWindowS = "online_window_s"`、`settingExecTimeoutS = "exec_timeout_s"`（现有的 `onlineWindow` 时间常量可删，`version` 保留）。
  - `func (s *Server) onlineWindow() time.Duration`、`func (s *Server) execTimeout() time.Duration`（按当前配置值返回，供在线判定与重跑超时使用）。
  - `func (s *Server) snapshotConfig() configView`；`type configView struct { Config; UptimeS int64 `json:"uptime_s"`; ServerTime time.Time `json:"server_time"` }`。
  - `handleConfig` 返回 `configView`；`handleUpdateConfig`：请求 `struct{ OnlineWindowS *int `json:"online_window_s"`; ExecTimeoutS *int `json:"exec_timeout_s"` }`，缺失字段保留当前值，显式值越界 400（文案 `在线判定窗口必须在 10–604800 秒之间` / `执行超时必须在 5–3600 秒之间`），JSON 解析失败 400 `JSON 解析失败：...`，成功先 `SetSetting` 再更新内存 cfg 并返回最新 `configView`；`handleHealth` 用 `s.now().UTC()`；`online(lastSeen)` 改用 `s.now().Sub(lastSeen) <= s.onlineWindow()`。
  - `New`：`cfg.DataDir` 为空时取 `store.DataDir()`；默认值填充；读取 `settings` 两个键，能解析为整数且在合法范围内则覆盖默认/传入值，否则忽略；`startedAt = s.now().UTC()`。
  - 路由新增 `PUT:/api/v1/config`。
  - 测试辅助（仅 `_test.go`）：
new_string" string="true">    - `func startTestServer(t *testing.T, seed bool, now func() time.Time) (*Server, string)` — 用 `server.OpenStore(t.TempDir()+"/data")`、`g.Server("aisuan-test-<原子序号>")`、`SetAddr("127.0.0.1:0")`、关闭访问/错误日志、`s.routes(gs)`、`gs.Start()`、`t.Cleanup(gs.Shutdown)`，轮询 `/api/v1/health` 成功（≤2s）后返回 base URL `http://127.0.0.1:<port>`；先 `New(..., false)`，若 `now != nil` 则 `s.now = now; s.startedAt = now().UTC()`，然后若 `seed` 再调 `s.seed()`。
    - `func doReq(t *testing.T, method, url string, body any) (int, []byte, http.Header)` — body 非 nil 时 `json.Marshal`；`func doRaw(t *testing.T, method, url, body string) (int, []byte, http.Header)` 通过 `strings.NewReader(body)` 直接发送原始字符串（`Content-Type: application/json`）；`http.Client{Timeout: 10 * time.Second}`。
    - `func decodeBody[T any](t *testing.T, b []byte) T`。

- [ ] **Step 1: 写失败测试**

新建 `internal/gfserver/server_test.go`，加入辅助函数与以下测试：

```go
func TestConfigGetUpdatePersistAndValidate(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })

	// GET 默认值与新增字段
	status, body, _ := doReq(t, "GET", base+"/api/v1/config", nil)
	if status != 200 { t.Fatalf("GET config = %d %s", status, body) }
	cfg := decodeBody[configView](t, body)
	if cfg.OnlineWindowS != 90 || cfg.ExecTimeoutS != 60 || cfg.Version != version { t.Fatalf("默认配置 = %+v", cfg) }
	if cfg.UptimeS != 0 || !cfg.ServerTime.Equal(fixed) { t.Fatalf("运行信息 = %+v", cfg) }

	// 合法更新
	status, body, _ = doReq(t, "PUT", base+"/api/v1/config", map[string]any{"online_window_s": 604800, "exec_timeout_s": 5})
	if status != 200 { t.Fatalf("PUT config = %d %s", status, body) }
	cfg = decodeBody[configView](t, body)
	if cfg.OnlineWindowS != 604800 || cfg.ExecTimeoutS != 5 { t.Fatalf("更新后配置 = %+v", cfg) }

	// 部分更新保留未提供字段；显式越界 400
	status, body, _ = doReq(t, "PUT", base+"/api/v1/config", map[string]any{"exec_timeout_s": 30})
	if status != 200 || decodeBody[configView](t, body).OnlineWindowS != 604800 { t.Fatalf("部分更新 = %d %s", status, body) }
	for _, payload := range []map[string]any{
		{"online_window_s": 0}, {"online_window_s": 9}, {"online_window_s": 604801},
		{"exec_timeout_s": 0}, {"exec_timeout_s": 4}, {"exec_timeout_s": 3601},
	} {
		status, body, _ = doReq(t, "PUT", base+"/api/v1/config", payload)
		if status != 400 || !strings.Contains(string(body), `"error"`) { t.Fatalf("越界 %v 期望 400，得到 %d %s", payload, status, body) }
	}
	status, body, _ = doRaw(t, "PUT", base+"/api/v1/config", `{"online_window_s":"abc"}`)
	if status != 400 || !strings.Contains(string(body), `"error"`) { t.Fatalf("类型错误期望 400，得到 %d %s", status, body) }
	status, body, _ = doRaw(t, "PUT", base+"/api/v1/config", `{not json`)
	if status != 400 || !strings.Contains(string(body), "JSON 解析失败") { t.Fatalf("非法 JSON 期望 400，得到 %d %s", status, body) }

	// 重启后仍在（New 复用同一 Store）
	s2 := New(s.store, Config{}, false)
	if s2.snapshotConfig().OnlineWindowS != 604800 || s2.snapshotConfig().ExecTimeoutS != 30 {
		t.Fatalf("重启后配置 = %+v", s2.snapshotConfig())
	}
}
```

```go
func TestInvalidStoredSettingsFallbackToDefaults(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, _ := startTestServer(t, false, func() time.Time { return fixed })
	_ = s.store.SetSetting(settingOnlineWindowS, "999999999")
	_ = s.store.SetSetting(settingExecTimeoutS, "abc")
	s2 := New(s.store, Config{}, false)
	got := s2.snapshotConfig()
	if got.OnlineWindowS != 90 || got.ExecTimeoutS != 60 { t.Fatalf("脏设置应回退默认，得到 %+v", got) }
}
```

```go
func TestConfigPersistsAcrossStoredValidSettings(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, _ := startTestServer(t, false, func() time.Time { return fixed })
	_ = s.store.SetSetting(settingOnlineWindowS, "3600")
	_ = s.store.SetSetting(settingExecTimeoutS, "120")
	s2 := New(s.store, Config{}, false)
	got := s2.snapshotConfig()
	if got.OnlineWindowS != 3600 || got.ExecTimeoutS != 120 { t.Fatalf("合法设置应覆盖默认，得到 %+v", got) }
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd /root/cli-aisuan && go test ./internal/gfserver/ -run 'TestConfig' -v`
Expected: FAIL（编译错误：`configView`、`snapshotConfig`、`startTestServer` 等未定义）。

- [ ] **Step 3: 实现**

按 Interfaces 实现；注意：
- `snapshotConfig`：`RLock` 拷贝 `cfg`；`UptimeS` = `int64(s.now().Sub(s.startedAt).Seconds())`（负数钳为 0）；`ServerTime = s.now().UTC()`。
- `handleUpdateConfig`：先解析，再校验（先范围校验再落库）；`SetSetting` 用 `strconv.Itoa`；更新内存使用 `Lock/Unlock`；返回 `s.snapshotConfig()`。
- `New` 读取设置用 `strconv.Atoi`；`save` 失败只记 warning 日志不中断；`New` 内日志使用既有 `logf`。
- `logf` 的时间改为 `s.now().UTC().Format(time.RFC3339)`（`handleBeacon` 等已用 `s.now()`；`New` 里先设好 `s.now` 再写启动日志），`handleHealth` 也返回 `s.now().UTC()`。
- 测试辅助 `doReq` 支持 `body == nil` 与 `body` 为 `map`/struct（marshal）；`doRaw` 直接发原始字符串；`startTestServer` 轮询 health 时若连接失败 `time.Sleep(20 * time.Millisecond)` 重试。

- [ ] **Step 4: 运行测试确认通过**

Run: `cd /root/cli-aisuan && go test ./internal/gfserver/ -v`
Expected: PASS（`TestConfigGetUpdatePersistAndValidate`、`TestInvalidStoredSettingsFallbackToDefaults`、`TestConfigPersistsAcrossStoredValidSettings`）。

- [ ] **Step 5: 提交**

```bash
cd /root/cli-aisuan && git add internal/gfserver/server.go internal/gfserver/server_test.go
git commit -m "feat(gfserver): add runtime config update and integration test harness"
```

---

### Task 3: 节点列表筛选排序分页、has_credentials、凭据登记、删除节点

**Files:**
- Modify: `internal/gfserver/server.go`
- Test: `internal/gfserver/nodes_test.go`（新建）

**Interfaces:**
- Consumes: Task 2 的 `startTestServer`/`doReq`/`decodeBody`/`snapshotConfig`；`store.GetNode`/`GetCredentials`/`SaveCredentials`/`DeleteNode`/`ListNodes`；`nodeView`。
- Produces:
  - 分页辅助：`func parsePage(r *ghttp.Request, defaultSize int) (page, size int)` 与 `func pageSlice[T any](items []T, page, size int) []T`（越界返回非 nil 空切片）。
  - `type nodeView struct { server.Node; Online bool `json:"online"`; HasCredentials bool `json:"has_credentials"` }`；`viewOf(n)` 内部 `GetCredentials` 存在则 `true`（其他错误按 false）。
  - `GET /api/v1/nodes` 支持 `q`、`status=online|offline`、`sort=last_seen_desc|last_seen_asc|machine_id_asc|machine_id_desc`、`page`、`page_size`，响应 `{"nodes":[...],"total":N,"page":p,"page_size":s}`；`q` 小写匹配 `machine_id`/`hostname`/任一 IP/`os` 子串。
  - `DELETE /api/v1/nodes/:id` → 200 `{"ok":true}`；不存在 404 `节点不存在`；其他 500。
  - `POST /api/v1/nodes/:id/credentials`：请求 `credentialRequest{Username,AuthType,Password,PrivateKey}`；校验顺序：JSON 解析失败 400 `JSON 解析失败：...` → 节点不存在 404 `节点不存在` → `strings.TrimSpace(Username)==""` 400 `username 不能为空` → `AuthType` 非 `password|key` 400 `auth_type 仅支持 password 或 key` → password 认证 `Password==""` 400 `密码不能为空` / key 认证 `PrivateKey==""` 400 `私钥不能为空`（私钥不 trim）；保存 `Credentials{MachineID, Username(trim 后), AuthType, Password, PrivateKey}`（非对应字段置空）；200 `{"ok":true,"machine_id":id,"username":...,"auth_type":...}`，响应绝不回显密钥；`logf("success","credentials","登记 SSH 凭据：%s（%s@%s）", id, username, authType)`。
  - `GET /api/v1/nodes/:id` 保持结构并带 `has_credentials`；`recent_reports` 清空 Manifest 与 StoredPath。

- [ ] **Step 1: 写失败测试**

新建 `internal/gfserver/nodes_test.go`：

```go
type nodesListResp struct {
	Nodes    []nodeView `json:"nodes"`
	Total    int        `json:"total"`
	Page     int        `json:"page"`
	PageSize int        `json:"page_size"`
}

func TestNodesListFilterSortPaginate(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	now := fixed
	nodes := []server.Node{
		{MachineID: "srv-gpu-001", Hostname: "gpu-a", IPs: []string{"10.0.0.11"}, OS: "Ubuntu 22.04", LastSeen: now.Add(-10 * time.Second)},
		{MachineID: "srv-cpu-001", Hostname: "cpu-b", IPs: []string{"10.0.0.21"}, OS: "Rocky Linux 9.2", LastSeen: now.Add(-5 * time.Minute)},
		{MachineID: "srv-gpu-002", Hostname: "gpu-c", IPs: []string{"10.0.0.12"}, OS: "Ubuntu 24.04", LastSeen: now.Add(-20 * time.Second)},
	}
	for _, n := range nodes {
		if err := s.store.UpsertNodeAt(contract.NodeReport{MachineID: n.MachineID, Hostname: n.Hostname, IPs: n.IPs, OS: n.OS}, n.LastSeen); err != nil { t.Fatal(err) }
	}

	get := func(query string) (int, nodesListResp) {
		st, body, _ := doReq(t, "GET", base+"/api/v1/nodes"+query, nil)
		return st, decodeBody[nodesListResp](t, body)
	}
	// 默认按最近心跳倒序 + 分页默认 10
	st, c := get("")
	if st != 200 || c.Total != 3 || c.Page != 1 || c.PageSize != 10 ||
		c.Nodes[0].MachineID != "srv-gpu-001" || !c.Nodes[0].Online ||
		c.Nodes[1].MachineID != "srv-gpu-002" ||
		c.Nodes[2].MachineID != "srv-cpu-001" || c.Nodes[2].Online {
		t.Fatalf("默认列表 = %d %+v", st, c)
	}
	// q 匹配 hostname / IP / OS
	_, c = get("?q=GPU-A"); if c.Total != 1 || c.Nodes[0].MachineID != "srv-gpu-001" { t.Fatalf("q hostname = %+v", c) }
	_, c = get("?q=10.0.0.21"); if c.Total != 1 || c.Nodes[0].MachineID != "srv-cpu-001" { t.Fatalf("q ip = %+v", c) }
	_, c = get("?q=rocky"); if c.Total != 1 || c.Nodes[0].MachineID != "srv-cpu-001" { t.Fatalf("q os = %+v", c) }
	// status
	_, c = get("?status=online"); if c.Total != 2 { t.Fatalf("online = %+v", c) }
	_, c = get("?status=offline"); if c.Total != 1 || c.Nodes[0].MachineID != "srv-cpu-001" { t.Fatalf("offline = %+v", c) }
	// sort
	_, c = get("?sort=machine_id_asc"); if c.Nodes[0].MachineID != "srv-cpu-001" || c.Nodes[1].MachineID != "srv-gpu-001" || c.Nodes[2].MachineID != "srv-gpu-002" { t.Fatalf("machine_id_asc = %+v", c.Nodes) }
	_, c = get("?sort=last_seen_asc"); if c.Nodes[0].MachineID != "srv-cpu-001" { t.Fatalf("last_seen_asc = %+v", c.Nodes) }
	// 分页 + 垃圾参数兜底
	_, c = get("?page=2&page_size=1&sort=last_seen_desc"); if c.Total != 3 || len(c.Nodes) != 1 || c.Nodes[0].MachineID != "srv-gpu-002" || c.Page != 2 || c.PageSize != 1 { t.Fatalf("分页 = %+v", c) }
	_, c = get("?page=0&page_size=9999&sort=bogus&status=bogus"); if c.Page != 1 || c.PageSize != 100 || c.Total != 3 { t.Fatalf("兜底 = %+v", c) }
	_, c = get("?page=99"); if len(c.Nodes) != 0 || c.Nodes == nil { t.Fatalf("越界页应返回空数组非 null: %+v", c.Nodes) }
	// 非法 page 类型
	_, c = get("?page=abc&page_size=xyz"); if c.Page != 1 || c.PageSize != 10 { t.Fatalf("非数字兜底 = %+v", c) }
}
```

```go
func TestSaveCredentialsPrivacyAndValidation(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	_ = s.store.UpsertNodeAt(contract.NodeReport{MachineID: "srv-gpu-001", Hostname: "gpu-a", OS: "Ubuntu 22.04"}, fixed)

	// 不存在节点
	st, body, _ := doReq(t, "POST", base+"/api/v1/nodes/nope/credentials", map[string]any{"username": "root", "auth_type": "password", "password": "x"})
	if st != 404 || !strings.Contains(string(body), "节点不存在") { t.Fatalf("不存在节点 = %d %s", st, body) }
	// 校验表
	cases := []struct{ payload map[string]any; wantSub string }{
		{map[string]any{"username": "  ", "auth_type": "password", "password": "x"}, "username 不能为空"},
		{map[string]any{"username": "root", "auth_type": "token", "password": "x"}, "auth_type 仅支持"},
		{map[string]any{"username": "root", "auth_type": "password"}, "密码不能为空"},
		{map[string]any{"username": "root", "auth_type": "key"}, "私钥不能为空"},
	}
	for _, tc := range cases {
		st, body, _ := doReq(t, "POST", base+"/api/v1/nodes/srv-gpu-001/credentials", tc.payload)
		if st != 400 || !strings.Contains(string(body), tc.wantSub) { t.Fatalf("校验 %v 期望 400/%q，得到 %d %s", tc.payload, tc.wantSub, st, body) }
	}
	// 非法 JSON
	st, body, _ = doRaw(t, "POST", base+"/api/v1/nodes/srv-gpu-001/credentials", "{not json")
	if st != 400 || !strings.Contains(string(body), "JSON 解析失败") { t.Fatalf("非法 JSON = %d %s", st, body) }

	// 合法保存（密码认证）且不回显密码
	secret := "s3cr3t-pass"
	st, body, _ = doReq(t, "POST", base+"/api/v1/nodes/srv-gpu-001/credentials", map[string]any{"username": " root ", "auth_type": "password", "password": secret})
	if st != 200 || strings.Contains(string(body), secret) || !strings.Contains(string(body), `"username":"root"`) || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("合法保存 = %d %s", st, body)
	}
	// 节点视图出现 has_credentials 且不泄漏
	st, body, _ = doReq(t, "GET", base+"/api/v1/nodes/srv-gpu-001", nil)
	if st != 200 || !strings.Contains(string(body), `"has_credentials":true`) || strings.Contains(string(body), secret) { t.Fatalf("节点详情 = %d %s", st, body) }

	// 密码认证只保存密码；key 认证覆盖后清空密码
	_, _, _ = doReq(t, "POST", base+"/api/v1/nodes/srv-gpu-001/credentials", map[string]any{"username": "root", "auth_type": "key", "private_key": "-----BEGIN KEY-----\nabc\n-----END KEY-----"})
	creds, err := s.store.GetCredentials("srv-gpu-001")
	if err != nil || creds.AuthType != "key" || creds.Password != "" || creds.PrivateKey == "" { t.Fatalf("凭据保存 = %+v, err = %v", creds, err) }
}
```

```go
func TestDeleteNodeKeepsHistory(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	_ = s.store.UpsertNodeAt(contract.NodeReport{MachineID: "m-1", Hostname: "h", OS: "Ubuntu"}, fixed)
	_ = s.store.SaveCredentials(server.Credentials{MachineID: "m-1", Username: "root", AuthType: "password", Password: "p"})
	exec, _ := s.store.SaveExecResult("m-1", "cmd", 0, "", "", 1)
	rep, _ := s.store.SaveReport("m-1", "a.json", 1, []byte(`{}`), "")

	st, _, _ := doReq(t, "DELETE", base+"/api/v1/nodes/m-1", nil)
	if st != 200 { t.Fatalf("DELETE node = %d", st) }
	st, _, _ = doReq(t, "DELETE", base+"/api/v1/nodes/m-1", nil)
	if st != 404 { t.Fatalf("重复 DELETE node = %d", st) }
	st, _, _ = doReq(t, "GET", base+"/api/v1/nodes/m-1", nil); if st != 404 { t.Fatalf("已删节点 GET = %d", st) }
	if _, err := s.store.GetExecResult(exec.ID); err != nil { t.Fatalf("历史执行应保留: %v", err) }
	if _, err := s.store.GetReport(rep.ID); err != nil { t.Fatalf("历史报告应保留: %v", err) }
	if _, err := s.store.GetCredentials("m-1"); !errors.Is(err, server.ErrNotFound) { t.Fatalf("节点凭据应随节点删除，err = %v", err) }
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd /root/cli-aisuan && go test ./internal/gfserver/ -run 'TestNodesList|TestSaveCredentials|TestDeleteNode' -v`
Expected: FAIL（`has_credentials` 缺失、DELETE/POST credentials 路由未绑定等）。

- [ ] **Step 3: 实现**

按 Interfaces 修改 `server.go`；`routes(srv)` 增加 `DELETE:/api/v1/nodes/:id`、`POST:/api/v1/nodes/:id/credentials`。节点列表过滤/排序用标准库 `sort.SliceStable`；`parsePage` 用 `r.Get("page").Int()` 并在 `<=0` 或解析失败时回退（非数字时 `Int()` 返回 0）；`page_size` 上限 100。删除节点调用 `s.store.DeleteNode` 并记录日志（不输出凭据）。

- [ ] **Step 4: 运行测试确认通过**

Run: `cd /root/cli-aisuan && go test ./internal/gfserver/ -v`
Expected: PASS（Task 2/3 全部）。

- [ ] **Step 5: 提交**

```bash
cd /root/cli-aisuan && git add internal/gfserver/server.go internal/gfserver/nodes_test.go
git commit -m "feat(gfserver): node list queries, credential registration and delete"
```

---

### Task 4: 执行记录列表/单条/删除/重跑

**Files:**
- Modify: `internal/gfserver/server.go`
- Test: `internal/gfserver/execs_test.go`（新建）

**Interfaces:**
- Consumes: Task 1 的 `GetExecResult`/`DeleteExecResult`/`ListAllExecResults(1000)`/`SaveExecResult`；`server.Target`、`server.Dialer`、`server.ErrExecTimeout`；Task 2 的 `s.dialer`/`s.execTimeout()`；Task 3 分页辅助。
- Produces:
  - `GET /api/v1/exec`：`q`（匹配 `cmd`/`machine_id`，大小写不敏感）、`status=success|failed`（`ExitCode==0` 为 success）、`machine_id` 精确、`sort=created_desc|created_asc|duration_desc|duration_asc`（默认 `created_desc`）、`page`/`page_size`（默认 10）；响应 `{"results":[...],"total":N,"page":p,"page_size":s}`。
  - `GET /api/v1/exec/:id` → 200 `ExecResult`；无效/不存在 404 `执行记录不存在`。
  - `DELETE /api/v1/exec/:id` → 200 `{"ok":true}`；不存在 404 `执行记录不存在`。
  - `POST /api/v1/exec/:id/retry`：
    1. `GetExecResult(id)` → 不存在/非法 404 `执行记录不存在`；
    2. `GetNode(orig.MachineID)` → 不存在 404 `节点不存在`；
    3. `GetCredentials(orig.MachineID)` → `ErrNotFound` 400 `该节点尚未登记 SSH 凭据，无法重跑`；
    4. host = 首个非空 IP，否则 `node.Hostname`；`Target{MachineID, Host, Port: 22, Username: creds.Username, Credentials: creds}`；
    5. `ctx, cancel := context.WithTimeout(r.Context(), s.execTimeout())`；`s.dialer.Dial(ctx, target)`；
       - 若 `errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded)` → 504 `重跑超时：<err>`；否则 502 `SSH 连接失败：<err>`；
    6. `conn.Exec(ctx, orig.Cmd)`（`defer conn.Close()`）；错误同上映射：超时/`server.ErrExecTimeout` → 504 `重跑超时：<err>`；否则 502 `SSH 执行失败：<err>`；
    7. 成功（含非零退出码）→ `SaveExecResult(orig.MachineID, orig.Cmd, res.ExitCode, res.Stdout, res.Stderr, res.Duration.Milliseconds())` → 200 新 `ExecResult`，原记录不变；`logf("success","retry",...)` 不记录密钥。
  - 测试假实现（`execs_test.go`）：`fakeDialer`（记录 `lastTarget`/`lastCtx`，字段 `dial func`）与 `fakeSSHConn`（`exec func`），实现 `server.Dialer`/`server.SSHConn` 全部方法（`Shell`/`SFTP` 返回 `errors.New("not implemented")`）。

- [ ] **Step 1: 写失败测试**

新建 `internal/gfserver/execs_test.go`，含 `fakeDialer`/`fakeSSHConn`，以及：

```go
type execListResp struct {
	Results  []server.ExecResult `json:"results"`
	Total    int                 `json:"total"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"page_size"`
}

func TestExecListFilterSortPaginate(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	// 3 条：成功 120ms/15s 前，失败 30ms/10s 前，成功 2000ms/5s 前
	mk := func(id, cmd string, code int, ms int64, ago time.Duration) server.ExecResult {
		r, err := s.store.SaveExecResultAt(id, cmd, code, "out", "", ms, fixed.Add(-ago)); if err != nil { t.Fatal(err) }; return r
	}
	mk("srv-gpu-001", "nvidia-smi -q", 0, 120, 15*time.Second)
	mk("srv-cpu-001", "dmesg | grep ecc", 1, 30, 10*time.Second)
	mk("srv-gpu-002", "nvbandwidth", 0, 2000, 5*time.Second)

	get := func(q string) execListResp {
		st, body, _ := doReq(t, "GET", base+"/api/v1/exec"+q, nil)
		if st != 200 { t.Fatalf("GET exec%s = %d %s", q, st, body) }
		return decodeBody[execListResp](t, body)
	}
	if out := get(""); out.Total != 3 || out.PageSize != 10 || out.Page != 1 || out.Results[0].Cmd != "nvbandwidth" { t.Fatalf("默认 %+v", out) }
	if out := get("?status=failed"); out.Total != 1 || out.Results[0].ExitCode != 1 { t.Fatalf("failed %+v", out) }
	if out := get("?status=success"); out.Total != 2 { t.Fatalf("success %+v", out) }
	if out := get("?q=GPU-002"); out.Total != 1 || out.Results[0].Cmd != "nvbandwidth" { t.Fatalf("q %+v", out) }
	if out := get("?machine_id=srv-cpu-001"); out.Total != 1 { t.Fatalf("machine %+v", out) }
	if out := get("?sort=duration_desc"); out.Results[0].DurationMs != 2000 { t.Fatalf("duration_desc %+v", out.Results) }
	if out := get("?sort=created_asc"); out.Results[0].Cmd != "nvidia-smi -q" { t.Fatalf("created_asc %+v", out.Results) }
	if out := get("?page=2&page_size=1"); len(out.Results) != 1 || out.Page != 2 || out.Results[0].Cmd != "dmesg | grep ecc" { t.Fatalf("分页 %+v", out) }
	if out := get("?page=0&page_size=500&sort=weird&status=weird"); out.Page != 1 || out.PageSize != 100 || out.Total != 3 { t.Fatalf("兜底 %+v", out) }
	if out := get("?page=9"); out.Results == nil { t.Fatalf("空页应为 [] 非 null") }
}
```

```go
func TestExecGetAndDelete(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	exec, _ := s.store.SaveExecResult("m-1", "cmd", 0, "o", "", 1)
	st, body, _ := doReq(t, "GET", fmt.Sprintf("%s/api/v1/exec/%d", base, exec.ID), nil)
	if st != 200 || decodeBody[server.ExecResult](t, body).Cmd != "cmd" { t.Fatalf("GET exec = %d %s", st, body) }
	st, _, _ = doReq(t, "GET", base+"/api/v1/exec/9999", nil); if st != 404 { t.Fatalf("缺失 GET = %d", st) }
	st, _, _ = doReq(t, "DELETE", fmt.Sprintf("%s/api/v1/exec/%d", base, exec.ID), nil); if st != 200 { t.Fatalf("DELETE = %d", st) }
	st, _, _ = doReq(t, "DELETE", fmt.Sprintf("%s/api/v1/exec/%d", base, exec.ID), nil); if st != 404 { t.Fatalf("重复 DELETE = %d", st) }
	st, _, _ = doReq(t, "GET", fmt.Sprintf("%s/api/v1/exec/%d", base, exec.ID), nil); if st != 404 { t.Fatalf("删后 GET = %d", st) }
}
```

```go
func TestRetryExecRequiresCredentials(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	_ = s.store.UpsertNodeAt(contract.NodeReport{MachineID: "m-1", Hostname: "h", IPs: []string{"10.0.0.9"}, OS: "Ubuntu"}, fixed)
	exec, _ := s.store.SaveExecResult("m-1", "uptime", 0, "", "", 1)
	st, body, _ := doReq(t, "POST", fmt.Sprintf("%s/api/v1/exec/%d/retry", base, exec.ID), nil)
	if st != 400 || !strings.Contains(string(body), "该节点尚未登记 SSH 凭据，无法重跑") { t.Fatalf("无凭据重跑 = %d %s", st, body) }
	st, _, _ = doReq(t, "POST", base+"/api/v1/exec/9999/retry", nil); if st != 404 { t.Fatalf("缺失执行重跑 = %d", st) }
	// 节点不存在
	_ = s.store.SaveCredentials(server.Credentials{MachineID: "m-gone", Username: "root", AuthType: "password", Password: "p"})
	orphan, _ := s.store.SaveExecResult("m-gone", "uptime", 0, "", "", 1)
	st, body, _ = doReq(t, "POST", fmt.Sprintf("%s/api/v1/exec/%d/retry", base, orphan.ID), nil)
	if st != 404 || !strings.Contains(string(body), "节点不存在") { t.Fatalf("节点不存在重跑 = %d %s", st, body) }
}
```

```go
func TestRetryExecRunsSSHAndTreatsNonZeroAsResult(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	_ = s.store.UpsertNodeAt(contract.NodeReport{MachineID: "m-1", Hostname: "h", IPs: []string{"10.0.0.9", "10.0.0.10"}, OS: "Ubuntu"}, fixed)
	_ = s.store.SaveCredentials(server.Credentials{MachineID: "m-1", Username: "ubuntu", AuthType: "key", PrivateKey: "KEY"})
	orig, _ := s.store.SaveExecResult("m-1", "dmesg | grep ecc", 0, "old", "", 10)

	var gotTarget server.Target; var gotCmd string
	s.dialer = &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
		gotTarget = target
		return &fakeSSHConn{exec: func(ctx context.Context, cmd string) (server.SSHExec, error) {
			gotCmd = cmd
			return server.SSHExec{ExitCode: 2, Stdout: "", Stderr: "grep: no match", Duration: 87 * time.Millisecond}, nil
		}}, nil
	}}

	st, body, _ := doReq(t, "POST", fmt.Sprintf("%s/api/v1/exec/%d/retry", base, orig.ID), nil)
	if st != 200 { t.Fatalf("重跑非零退出码应为 200，得到 %d %s", st, body) }
	newExec := decodeBody[server.ExecResult](t, body)
	if newExec.ExitCode != 2 || newExec.Stderr != "grep: no match" || newExec.DurationMs != 87 || newExec.ID == orig.ID || newExec.Cmd != orig.Cmd { t.Fatalf("新结果 = %+v", newExec) }
	if gotTarget.Host != "10.0.0.9" || gotTarget.Port != 22 || gotTarget.Username != "ubuntu" || gotTarget.Credentials.PrivateKey != "KEY" || gotCmd != orig.Cmd { t.Fatalf("目标/命令 = %+v / %q", gotTarget, gotCmd) }
	// 原记录未变
	still, _ := s.store.GetExecResult(orig.ID)
	if still.ExitCode != 0 || still.Stderr != "" { t.Fatalf("原记录被修改：%+v", still) }
	// 新记录可列出（最新在前）
	st, listBody, _ := doReq(t, "GET", base+"/api/v1/exec", nil)
	if got := decodeBody[execListResp](t, listBody).Results; st != 200 || len(got) != 2 || got[0].ID != newExec.ID { t.Fatalf("列表 = %d %s", st, listBody) }
}
```

```go
func TestRetryExecErrorMappingAndTimeoutFromConfig(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	_ = s.store.UpsertNodeAt(contract.NodeReport{MachineID: "m-1", Hostname: "h", IPs: []string{"10.0.0.9"}, OS: "Ubuntu"}, fixed)
	_ = s.store.SaveCredentials(server.Credentials{MachineID: "m-1", Username: "root", AuthType: "password", Password: "p"})
	exec, _ := s.store.SaveExecResult("m-1", "cmd", 0, "", "", 1)
	// 先把执行超时设为最小 5 秒并验证重跑使用它
	doReq(t, "PUT", base+"/api/v1/config", map[string]any{"exec_timeout_s": 5})

	retry := func() (int, string) {
		st, body, _ := doReq(t, "POST", fmt.Sprintf("%s/api/v1/exec/%d/retry", base, exec.ID), nil)
		return st, string(body)
	}
	cases := []struct{ name string; dial func(context.Context, server.Target) (server.SSHConn, error); execFn func(context.Context, string) (server.SSHExec, error); want int; wantSub string }{
		{"dial error", func(context.Context, server.Target) (server.SSHConn, error) { return nil, errors.New("connection refused") }, nil, 502, "SSH 连接失败"},
		{"dial timeout", func(ctx context.Context, _ server.Target) (server.SSHConn, error) { <-ctx.Done(); return nil, ctx.Err() }, nil, 504, "重跑超时"},
		{"exec error", func(context.Context, server.Target) (server.SSHConn, error) { return &fakeSSHConn{exec: func(context.Context, string) (server.SSHExec, error) { return server.SSHExec{}, errors.New("channel closed") }}, nil }, nil, 502, "SSH 执行失败"},
		{"exec timeout", func(context.Context, server.Target) (server.SSHConn, error) { return &fakeSSHConn{exec: func(context.Context, string) (server.SSHExec, error) { return server.SSHExec{}, server.ErrExecTimeout }}, nil }, nil, 504, "重跑超时"},
	}
	for _, tc := range cases {
		s.dialer = &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
			if dl, ok := ctx.Deadline(); !ok || time.Until(dl) > 5*time.Second+time.Second { t.Errorf("超时未取自配置 5s: %v", dl) }
			return tc.dial(ctx, target)
		}}
		st, body := retry()
		if st != tc.want || !strings.Contains(body, tc.wantSub) { t.Fatalf("%s: 期望 %d/%s，得到 %d %s", tc.name, tc.want, tc.wantSub, st, body) }
	}
}
```

（`fakeDialer.dial` 为 nil 时默认返回“not implemented”错误、`fakeSSHConn.exec` 为 nil 时返回 error，避免测试崩溃。）

- [ ] **Step 2: 运行测试确认失败**

Run: `cd /root/cli-aisuan && go test ./internal/gfserver/ -run 'TestExec|TestRetry' -v`
Expected: FAIL（路由/方法未实现）。

- [ ] **Step 3: 实现**

按 Interfaces 在 `server.go` 实现并绑定 3 条新路由；列表逻辑与 Task 3 同风格（`sort.SliceStable`、非 nil 结果切片）。重跑必须 `defer conn.Close()`，并且超时判断同时覆盖 `err` 与 `ctx.Err()`；`logf` 的 `retry` 日志不要带凭据字段，仅记录机器、执行记录 ID 与退出码。

- [ ] **Step 4: 运行测试确认通过**

Run: `cd /root/cli-aisuan && go test ./internal/gfserver/ -v`
Expected: PASS（Task 2–4 全部）。

- [ ] **Step 5: 提交**

```bash
cd /root/cli-aisuan && git add internal/gfserver/server.go internal/gfserver/execs_test.go
git commit -m "feat(gfserver): exec list/detail/delete and real SSH retry"
```

---

### Task 5: 报告列表筛选分页与删除（含归档文件）

**Files:**
- Modify: `internal/gfserver/server.go`
- Test: `internal/gfserver/reports_test.go`（新建）

**Interfaces:**
- Consumes: Task 1 `DeleteReport`；既有 `ListReports()`、`GetReport`、`Report.StoredPath`；Task 3 分页辅助。
- Produces:
  - `GET /api/v1/reports`：`q`（文件名/机器，大小写不敏感）、`machine_id` 精确、`page`/`page_size`（默认 10，上限 100）；基于 `ListReports()`（上限 100 条）；响应 `{"reports":[...无 manifest、无 stored_path...],"total":N,"page":p,"page_size":s}`。
  - `DELETE /api/v1/reports/:id`：`GetReport` 不存在 404 `报告不存在`；否则 `DeleteReport`，成功 `{"ok":true}`；DB 删除后若 `StoredPath != ""` 则 `os.Remove(path)`，`os.IsNotExist` 忽略，其他错误记 `logf("warning","reports",...)` 但仍返回 200（DB 是权威）；成功记 `logf("success","reports","删除报告 #%d（%s）", id, filename)`。

- [ ] **Step 1: 写失败测试**

新建 `internal/gfserver/reports_test.go`：

```go
func TestReportsListSearchPaginateOmitManifest(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	mk := func(id, file string, ago time.Duration) {
		_, err := s.store.SaveReportAt(id, file, 1024, []byte(`{"modules":{"gpu":{"status":"ok"}}}`), "/tmp/"+file, fixed.Add(-ago))
		if err != nil { t.Fatal(err) }
	}
	mk("srv-gpu-001", "srv-gpu-001_20261223.json", time.Minute)
	mk("srv-cpu-001", "srv-cpu-001_20261222.json", 24*time.Hour)
	mk("srv-gpu-001", "srv-gpu-001_20261221.json", 48*time.Hour)

	type listResp struct{ Reports []server.Report `json:"reports"`; Total int `json:"total"`; Page int `json:"page"`; PageSize int `json:"page_size"` }
	get := func(q string) listResp {
		st, body, _ := doReq(t, "GET", base+"/api/v1/reports"+q, nil)
		if st != 200 { t.Fatalf("GET reports%s = %d %s", q, st, body) }
		if strings.Contains(string(body), `"manifest"`) || strings.Contains(string(body), `"stored_path"`) || strings.Contains(string(body), "modules") {
			t.Fatalf("列表不得含 manifest/stored_path：%s", body)
		}
		return decodeBody[listResp](t, body)
	}
	if out := get(""); out.Total != 3 || out.PageSize != 10 || out.Reports[0].Filename != "srv-gpu-001_20261223.json" { t.Fatalf("默认 %+v", out) }
	if out := get("?q=GPU-001"); out.Total != 2 { t.Fatalf("q = %+v", out) }
	if out := get("?machine_id=srv-cpu-001"); out.Total != 1 { t.Fatalf("machine = %+v", out) }
	if out := get("?page=2&page_size=1"); out.Page != 2 || len(out.Reports) != 1 || out.Reports[0].Filename != "srv-cpu-001_20261222.json" { t.Fatalf("分页 = %+v", out) }
	if out := get("?page=0&page_size=9999"); out.Page != 1 || out.PageSize != 100 || out.Total != 3 { t.Fatalf("兜底 = %+v", out) }
	// 详情仍带 manifest
	st, body, _ := doReq(t, "GET", fmt.Sprintf("%s/api/v1/reports/%d", base, 1), nil)
	if st != 200 || !strings.Contains(string(body), "modules") { t.Fatalf("详情 manifest = %d %s", st, body) }
}
```

```go
func TestDeleteReportRemovesRowAndFile(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	dir := t.TempDir()
	file := filepath.Join(dir, "r.json")
	if err := os.WriteFile(file, []byte(`{"a":1}`), 0o600); err != nil { t.Fatal(err) }
	rep, _ := s.store.SaveReport("m-1", "r.json", 7, []byte(`{"a":1}`), file)

	st, _, _ := doReq(t, "DELETE", fmt.Sprintf("%s/api/v1/reports/%d", base, rep.ID), nil)
	if st != 200 { t.Fatalf("DELETE report = %d", st) }
	if _, err := os.Stat(file); !os.IsNotExist(err) { t.Fatalf("归档文件应已删除: %v", err) }
	if _, err := s.store.GetReport(rep.ID); !errors.Is(err, server.ErrNotFound) { t.Fatalf("报告应已删除: %v", err) }
	st, _, _ = doReq(t, "DELETE", fmt.Sprintf("%s/api/v1/reports/%d", base, rep.ID), nil); if st != 404 { t.Fatalf("重复删除 = %d", st) }
}

func TestDeleteReportMissingFileStillSucceeds(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	rep, _ := s.store.SaveReport("m-1", "gone.json", 7, []byte(`{}`), filepath.Join(t.TempDir(), "missing.json"))
	st, body, _ := doReq(t, "DELETE", fmt.Sprintf("%s/api/v1/reports/%d", base, rep.ID), nil)
	if st != 200 { t.Fatalf("归档缺失时删除应 200，得到 %d %s", st, body) }
	if _, err := s.store.GetReport(rep.ID); !errors.Is(err, server.ErrNotFound) { t.Fatalf("报告应已删除: %v", err) }
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd /root/cli-aisuan && go test ./internal/gfserver/ -run 'TestReports|TestDeleteReport' -v`
Expected: FAIL（DELETE 路由未绑定，列表无分页字段）。

- [ ] **Step 3: 实现**

修改 `handleListReports`（保留 `Reports` 数组键语义，新增 `total/page/page_size`，所有项 `Manifest = nil`、`StoredPath = ""`）并新增 `handleDeleteReport` + 路由 `DELETE:/api/v1/reports/:id`。已有 `GET /reports/:id` 与下载端点不改。

- [ ] **Step 4: 运行测试确认通过**

Run: `cd /root/cli-aisuan && go test ./internal/gfserver/ -v`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
cd /root/cli-aisuan && git add internal/gfserver/server.go internal/gfserver/reports_test.go
git commit -m "feat(gfserver): paginated report list and report deletion"
```

---

### Task 6: 日志筛选分页（最新在前）

**Files:**
- Modify: `internal/gfserver/server.go`
- Test: `internal/gfserver/logs_test.go`（新建）

**Interfaces:**
- Consumes: 既有 `s.logs`（追加顺序最旧→最新，`maxLogEntries=500`）、`LogEntry`、Task 3 分页辅助。
- Produces:
  - `GET /api/v1/logs`：`q`（匹配 message 或 source，大小写不敏感）、`level=info|success|warning|error`、`source` 精确、`page`/`page_size`（默认 **50**，上限 100）；输出按**最新在前**（对 `s.logs` 逆序拷贝后再过滤/分页）；响应 `{"logs":[...],"total":N,"page":p,"page_size":s}`，`logs` 非 nil。

- [ ] **Step 1: 写失败测试**

新建 `internal/gfserver/logs_test.go`：

```go
func TestLogsFilterPaginateNewestFirst(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, nil)
	tick := fixed
	s.now = func() time.Time { tick = tick.Add(time.Second); return tick }
	s.logs = nil
	s.logf("info", "server", "服务启动")
	s.logf("success", "beacon", "收到心跳：srv-gpu-001")
	s.logf("warning", "seed", "写入节点失败：x")
	s.logf("error", "retry", "重跑失败：连接超时")

	type logResp struct{ Logs []LogEntry `json:"logs"`; Total int `json:"total"`; Page int `json:"page"`; PageSize int `json:"page_size"` }
	get := func(q string) logResp {
		st, body, _ := doReq(t, "GET", base+"/api/v1/logs"+q, nil)
		if st != 200 { t.Fatalf("GET logs%s = %d %s", q, st, body) }
		if strings.Contains(string(body), `"logs":null`) { t.Fatalf("logs 不能为 null：%s", body) }
		return decodeBody[logResp](t, body)
	}
	if out := get(""); out.Total != 4 || out.PageSize != 50 || out.Logs[0].Level != "error" || out.Logs[3].Message != "服务启动" { t.Fatalf("默认最新在前 = %+v", out) }
	if out := get("?q=心跳"); out.Total != 1 || out.Logs[0].Source != "beacon" { t.Fatalf("q message = %+v", out) }
	if out := get("?q=RETRY"); out.Total != 1 { t.Fatalf("q source = %+v", out) }
	if out := get("?level=success"); out.Total != 1 || out.Logs[0].Level != "success" { t.Fatalf("level = %+v", out) }
	if out := get("?source=seed"); out.Total != 1 { t.Fatalf("source = %+v", out) }
	if out := get("?page=2&page_size=2"); out.Total != 4 || len(out.Logs) != 2 || out.Logs[0].Level != "warning" { t.Fatalf("分页 = %+v", out) }
	if out := get("?page=0&page_size=9999&level=bogus&source=nope"); out.Page != 1 || out.PageSize != 100 || out.Total != 0 || out.Logs == nil { t.Fatalf("兜底 = %+v", out) }
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd /root/cli-aisuan && go test ./internal/gfserver/ -run TestLogs -v`
Expected: FAIL（无 `total`/`page`/`page_size`，顺序为旧→新）。

- [ ] **Step 3: 实现**

实现 `handleLogs` 查询逻辑；从 `s.logs` 复制并反转（在锁内拷贝后锁外处理）；`q` 匹配 `Message`/`Source`；`level` 只接受 4 个枚举值；`source` 非空精确匹配；结果切片 `make([]LogEntry, 0)` 确保非 null。

- [ ] **Step 4: 运行测试确认通过**

Run: `cd /root/cli-aisuan && go test ./internal/gfserver/ -v`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
cd /root/cli-aisuan && git add internal/gfserver/server.go internal/gfserver/logs_test.go
git commit -m "feat(gfserver): log filtering and pagination newest-first"
```

---

### Task 7: 仪表盘聚合端点 `GET /api/v1/dashboard`

**Files:**
- Modify: `internal/gfserver/server.go`
- Test: `internal/gfserver/dashboard_test.go`（新建）

**Interfaces:**
- Consumes: `store.ListNodes()`、`store.ListAllExecResults(1000)`、`store.ListReports()`、`s.online`、`s.snapshotConfig`、`s.logs`。
- Produces:
  - 类型（JSON 字段精确如下）：
    ```go
    type dashboardResponse struct {
        GeneratedAt    time.Time       `json:"generated_at"`
        Nodes          dashboardNodes  `json:"nodes"`
        Execs          dashboardExecs  `json:"execs"`
        Reports        dashboardReports `json:"reports"`
        Trend          []trendPoint    `json:"trend"`
        OsDistribution []osDistItem    `json:"os_distribution"`
        RecentExecs    []server.ExecResult `json:"recent_execs"`
        RecentReports  []server.Report     `json:"recent_reports"`
        RecentLogs     []LogEntry          `json:"recent_logs"`
    }
    type dashboardNodes struct { Total int `json:"total"`; Online int `json:"online"`; Offline int `json:"offline"`; OnlineRate float64 `json:"online_rate"` }
    type dashboardExecs struct { Total int `json:"total"`; Success int `json:"success"`; Failed int `json:"failed"`; SuccessRate float64 `json:"success_rate"` }
    type dashboardReports struct { Total int `json:"total"`; TotalSize int64 `json:"total_size"` }
    type trendPoint struct { Date string `json:"date"`; Execs int `json:"execs"`; Success int `json:"success"`; Failed int `json:"failed"`; SuccessRate float64 `json:"success_rate"` }
    type osDistItem struct { Name string `json:"name"`; Count int `json:"count"` }
    ```
  - 聚合规则：`round1(x) = math.Round(x*10) / 10`；空分母率 0；`Trend` 固定 7 项（`now` 本地时区今天往前 6 天，`date` 为 `YYYY-MM-DD`），exec 按 `CreatedAt.In(now.Location()).Format("2006-01-02")` 分桶，7 天之外的 exec 只计入 `execs` 总数不计入 trend；`OsDistribution` 按 OS 聚合、数量降序、数量相同按名称升序；`RecentExecs` 取列表前 5（最新在前）；`RecentReports` 取 `ListReports()` 前 5，清空 `Manifest`/`StoredPath`；`RecentLogs` 取最新 5 条（最新在前，复制）；各数组必须为非 nil 空切片；`GeneratedAt = s.now().UTC()`。
  - 路由 `GET:/api/v1/dashboard`。

- [ ] **Step 1: 写失败测试**

新建 `internal/gfserver/dashboard_test.go`：

```go
func TestDashboardAggregates(t *testing.T) {
	cst := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, cst)
	s, base := startTestServer(t, false, func() time.Time { return now })
	// 节点：3 台（2 在线 1 离线）
	for _, n := range []struct{ id, os string; seen time.Time }{
		{"n1", "Ubuntu 22.04", now.Add(-5 * time.Second)},
		{"n2", "Ubuntu 22.04", now.Add(-20 * time.Second)},
		{"n3", "Rocky 9", now.AddDate(0, 0, -30)},
	} {
		if err := s.store.UpsertNodeAt(contract.NodeReport{MachineID: n.id, Hostname: "h", OS: n.os}, n.seen); err != nil { t.Fatal(err) }
	}
	// 执行：6 条在近 7 天内（今天 2 条，昨天 2 条，前天 1 条，6 天前 1 条），另 1 条 8 天前不计入 trend；失败 2 条
	execs := []struct{ code int; at time.Time }{
		{0, now.Add(-1 * time.Hour)}, {1, now.Add(-2 * time.Hour)},          // 今天：2 条 1 失败
		{0, now.Add(-25 * time.Hour)}, {0, now.Add(-26 * time.Hour)},         // 昨天：2 成功
		{0, now.Add(-49 * time.Hour)},                                        // 前天：1 成功
		{0, now.Add(-6 * 24 * time.Hour)},                                    // 6 天前
		{1, now.Add(-8 * 24 * time.Hour)},                                    // 8 天前（总数计入，trend 不计）
	}
	for i, e := range execs {
		if _, err := s.store.SaveExecResultAt("n1", fmt.Sprintf("cmd-%d", i), e.code, "", "", 10, e.at); err != nil { t.Fatal(err) }
	}
	// 报告 2 份
	_, _ = s.store.SaveReportAt("n1", "a.json", 100, []byte(`{}`), "/tmp/a.json", now.Add(-time.Hour))
	_, _ = s.store.SaveReportAt("n2", "b.json", 250, []byte(`{}`), "/tmp/b.json", now.Add(-2*time.Hour))
	// 日志 6 条保证只取 5
	s.logs = nil
	for i := 0; i < 6; i++ { s.logf("info", "test", "log-%d", i) }

	st, body, _ := doReq(t, "GET", base+"/api/v1/dashboard", nil)
	if st != 200 { t.Fatalf("dashboard = %d %s", st, body) }
	d := decodeBody[dashboardResponse](t, body)
	if d.Nodes.Total != 3 || d.Nodes.Online != 2 || d.Nodes.Offline != 1 || d.Nodes.OnlineRate != 66.7 { t.Fatalf("nodes = %+v", d.Nodes) }
	if d.Execs.Total != 7 || d.Execs.Success != 5 || d.Execs.Failed != 2 || d.Execs.SuccessRate != 71.4 { t.Fatalf("execs = %+v", d.Execs) }
	if d.Reports.Total != 2 || d.Reports.TotalSize != 350 { t.Fatalf("reports = %+v", d.Reports) }
	if len(d.Trend) != 7 || d.Trend[0].Date != "2026-12-17" || d.Trend[6].Date != "2026-12-23" { t.Fatalf("trend dates = %+v", d.Trend) }
	if d.Trend[6].Execs != 2 || d.Trend[6].Success != 1 || d.Trend[6].Failed != 1 || d.Trend[6].SuccessRate != 50 { t.Fatalf("today trend = %+v", d.Trend[6]) }
	if d.Trend[5].Execs != 2 || d.Trend[5].SuccessRate != 100 || d.Trend[4].Execs != 1 || d.Trend[0].Execs != 1 { t.Fatalf("trend = %+v", d.Trend) }
	if d.Trend[3].Execs != 0 || d.Trend[3].SuccessRate != 0 { t.Fatalf("空天 %+v", d.Trend[3]) }
	if sum := func() int { n := 0; for _, p := range d.Trend { n += p.Execs }; return n }(); sum != 6 { t.Fatalf("trend 合计应排除 8 天前记录: %d", sum) }
	if len(d.OsDistribution) != 2 || d.OsDistribution[0] != (osDistItem{Name: "Ubuntu 22.04", Count: 2}) { t.Fatalf("os = %+v", d.OsDistribution) }
	if len(d.RecentExecs) != 5 || d.RecentExecs[0].Cmd != "cmd-0" { t.Fatalf("recent_execs = %+v", d.RecentExecs) }
	if len(d.RecentReports) != 2 || d.RecentReports[0].Manifest != nil || d.RecentReports[1].Manifest != nil || !strings.Contains(string(body), `"recent_reports"`) || strings.Contains(string(body), `"stored_path"`) { t.Fatalf("recent_reports 不应含 manifest/stored_path: %s", body) }
	if len(d.RecentLogs) != 5 || d.RecentLogs[0].Message != "log-5" { t.Fatalf("recent_logs = %+v", d.RecentLogs) }
	if !d.GeneratedAt.Equal(now.UTC()) { t.Fatalf("generated_at = %v", d.GeneratedAt) }
}
```

```go
func TestDashboardEmptyData(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return now })
	s.logs = nil
	_, body, _ := doReq(t, "GET", base+"/api/v1/dashboard", nil)
	raw := string(body)
	for _, want := range []string{`"trend":[`, `"os_distribution":[]`, `"recent_execs":[]`, `"recent_reports":[]`, `"recent_logs":[]`, `"online_rate":0`, `"success_rate":0`} {
		if !strings.Contains(raw, want) { t.Fatalf("空数据应含 %s: %s", want, raw) }
	}
	d := decodeBody[dashboardResponse](t, body)
	if len(d.Trend) != 7 || d.Trend[0].Execs != 0 { t.Fatalf("空 trend = %+v", d.Trend) }
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd /root/cli-aisuan && go test ./internal/gfserver/ -run TestDashboard -v`
Expected: FAIL（404 / 类型未定义）。

- [ ] **Step 3: 实现**

按 Interfaces 实现 `handleDashboard` 与辅助类型/`round1`；路由绑定 `GET:/api/v1/dashboard`；`RecentLogs` 从 `s.logs` 反转取前 5；`RecentExecs` 前 5 来自 `ListAllExecResults(1000)`（已是最新在前）；`RecentReports` 复用 `ListReports()` 结果并清空字段。

- [ ] **Step 4: 运行测试确认通过**

Run: `cd /root/cli-aisuan && go test ./internal/gfserver/ -v`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
cd /root/cli-aisuan && git add internal/gfserver/server.go internal/gfserver/dashboard_test.go
git commit -m "feat(gfserver): dashboard aggregation endpoint"
```

---

### Task 8: 新品种子数据（7 节点、21 执行、6 报告）

**Files:**
- Modify: `internal/gfserver/seed.go`
- Test: `internal/gfserver/seed_test.go`（新建）

**Interfaces:**
- Consumes: Task 1 `UpsertNodeAt`/`SaveExecResultAt`/`SaveReportAt`；既有 `s.now`、`ReportsDir()`、`UpsertNode` 等。
- Produces: `seed()` 在节点表为空时写入：
  - **7 节点**（时间相对 `now := s.now()`）：
    | machine_id | hostname | OS | IP | 相对时间 |
    |---|---|---|---|---|
    | `srv-gpu-001` | `gpu-node-a01` | `Ubuntu 22.04.3 LTS` | `10.10.0.11` | `now-15s` |
    | `srv-gpu-002` | `gpu-node-a02` | `Ubuntu 22.04.3 LTS` | `10.10.0.12` | `now-10s` |
    | `srv-gpu-003` | `gpu-node-a03` | `Ubuntu 24.04 LTS` | `10.10.0.13` | `now-25s` |
    | `srv-cpu-001` | `cpu-node-b01` | `Rocky Linux 9.2` | `10.10.0.21` | `now-5s` |
    | `srv-cpu-002` | `cpu-node-b02` | `Rocky Linux 9.2` | `10.10.0.22` | `now-20s` |
    | `srv-stor-001` | `stor-node-c01` | `Debian 12` | `10.10.0.31` | `now-30s` |
    | `srv-edge-001` | `edge-node-d01` | `openEuler 22.03 LTS` | `10.10.0.41` | `now-30 天`（保持离线，即使窗口调到 7 天上限） |
  - **21 条执行**：7 天（offset `0..6` 天前）× 每天 3 条，`CreatedAt` 用 `SaveExecResultAt(..., now.AddDate(0,0,-offset).Add(-time.Duration(i+1)*37*time.Minute))`（`i=0..2`，保证落在各自自然日且不跨出近 7 天）；失败共 3 条（退出码非 0），分布为 offset 0、3、5 天各 1 条失败；其余成功（成功率 85.7%）；命令覆盖 `nvidia-smi`、`df -h /data`、`nvbandwidth`、`dmesg`、`ipmitool`、`systemctl status`、`lscpu`、`free -h`、`smartctl` 等，机器分布在 6 台在线节点；stdout/stderr 与退出码语义匹配，耗时 30–2400ms。
  - **6 份报告**：offset `0..5` 天各 1 份，文件名 `<machine_id>_<YYYYMMDD>_collect.json`（按 `now` 日期回推）；size 约 1–3 MB；manifest 为 JSON 字符串包含 `schema_version:"1.0"`、`mode:"real"`、`device{identity,hostname,os}`、`modules`（`gpu`/`memory`/`disk`/`cpu` 中至少 3 个，`status` 为 `ok` 或 `missing`，可按模块变化）；用 `SaveReportAt` 落库，并在 `ReportsDir()` 写占位文件（内容 `manifest+"\n"`，权限 0600），`StoredPath` 为文件绝对路径。
  - 保留：节点表非空直接返回；重复 `seed()` 不重复写入；日志记录成功条数（不输出敏感数据）。

- [ ] **Step 1: 写失败测试**

新建 `internal/gfserver/seed_test.go`：

```go
func TestSeedPopulatesSevenNodesAndTimeline(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, _ := startTestServer(t, false, func() time.Time { return now })
	s.cfgMu.Lock(); s.cfg.OnlineWindowS = maxOnlineWindowS; s.cfgMu.Unlock()
	s.seed()
	s.seed() // 幂等

	// 节点
	nodes, err := s.store.ListNodes()
	if err != nil || len(nodes) != 7 { t.Fatalf("nodes = %d, err = %v", len(nodes), err) }
	online, offline := 0, 0
	osCount := map[string]int{}
	for _, n := range nodes {
		osCount[n.OS]++
		if s.online(n.LastSeen) { online++ } else { offline++ }
	}
	if online != 6 || offline != 1 { t.Fatalf("online/offline = %d/%d，期望 6/1", online, offline) }
	off, err := s.store.GetNode("srv-edge-001")
	if err != nil || s.online(off.LastSeen) { t.Fatalf("离线节点 = %+v, err = %v", off, err) }
	if now.Sub(off.LastSeen) < 29*24*time.Hour { t.Fatalf("离线节点 last_seen 应回填 30 天: %v", off.LastSeen) }
	if osCount["Ubuntu 22.04.3 LTS"] != 2 || osCount["Rocky Linux 9.2"] != 2 || len(osCount) != 5 { t.Fatalf("OS 分布 = %v", osCount) }

	// 执行：21 条、3 失败、都在近 7 天
	execs, _ := s.store.ListAllExecResults(1000)
	if len(execs) != 21 { t.Fatalf("execs = %d", len(execs)) }
	failed := 0
	perDay := map[string]int{}
	for _, e := range execs {
		if e.ExitCode != 0 { failed++ }
		if e.CreatedAt.Before(now.AddDate(0, 0, -7)) || e.CreatedAt.After(now) { t.Fatalf("执行时间超范围: %v", e.CreatedAt) }
		perDay[e.CreatedAt.UTC().Format("2006-01-02")]++
	}
	if failed != 3 { t.Fatalf("failed = %d，期望 3", failed) }
	if len(perDay) != 7 { t.Fatalf("应覆盖 7 天: %v", perDay) }
	for day, n := range perDay { if n != 3 { t.Fatalf("%s 条数 = %d", day, n) } }

	// 报告：6 份、文件存在且非空
	reports, _ := s.store.ListReports()
	if len(reports) != 6 { t.Fatalf("reports = %d", len(reports)) }
	for _, r := range reports {
		fi, err := os.Stat(r.StoredPath)
		if err != nil || fi.Size() == 0 { t.Fatalf("报告归档文件缺失: %s (%v)", r.StoredPath, err) }
		if len(r.Manifest) == 0 || !strings.Contains(string(r.Manifest), `"modules"`) { t.Fatalf("manifest 不完整: %s", r.Manifest) }
	}
}

func TestSeedSkippedWhenNodesExist(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, _ := startTestServer(t, false, func() time.Time { return now })
	_ = s.store.UpsertNodeAt(contract.NodeReport{MachineID: "real-1", Hostname: "h", OS: "Ubuntu"}, now)
	s.seed()
	nodes, _ := s.store.ListNodes()
	if len(nodes) != 1 || nodes[0].MachineID != "real-1" { t.Fatalf("非空库不应写入种子: %+v", nodes) }
	execs, _ := s.store.ListAllExecResults(100); if len(execs) != 0 { t.Fatalf("不应写执行: %d", len(execs)) }
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd /root/cli-aisuan && go test ./internal/gfserver/ -run TestSeed -v`
Expected: FAIL（节点 5 个、执行 4 条、报告 3 份、离线节点缺失）。

- [ ] **Step 3: 实现**

按 Interfaces 重写 `seed.go` 的节点/执行/报告数据构造（保留“库空才 seed”与占位归档文件写入逻辑）；所有时间通过 `s.now()` 计算并传 `*At` 方法；旧静态种子数据表整体替换。

- [ ] **Step 4: 运行测试确认通过**

Run: `cd /root/cli-aisuan && go test ./internal/gfserver/ -v`
Expected: PASS（全部）。

- [ ] **Step 5: 提交**

```bash
cd /root/cli-aisuan && git add internal/gfserver/seed.go internal/gfserver/seed_test.go
git commit -m "feat(gfserver): richer seven-day demo seed data"
```

> 后端 API 至此完整。**Task 17 之前**可先用 `go run ./cmd/aisuan-gf --listen :18083 --data-dir /tmp/aisuan-api-check --seed` 手工 curl 抽查一次所有契约（不改文件）。

---

### Task 9: Vue 3 工程脚手架、主题 tokens、hash 路由

**Files:**
- Create: `web/package.json`, `web/vite.config.ts`, `web/tsconfig.json`, `web/index.html`, `web/env.d.ts`
- Create: `web/public/logo.svg`（从 `internal/gfserver/static/logo.svg` 复制）
- Create: `web/src/main.ts`, `web/src/App.vue`, `web/src/router/index.ts`
- Create: `web/src/styles/tokens.css`, `element-theme.css`, `base.css`, `index.css`
- Create: 6 个占位视图 `web/src/views/{Dashboard,Nodes,Execs,Reports,Logs,Settings}View.vue`（每个仅一个标题占位，后续任务替换）
- Modify: `.gitignore`（追加 `web/node_modules/`）
- 依赖版本固定（不可用 `latest`）：dependencies `vue@3.5.48`、`vue-router@4.6.5`、`pinia@3.0.4`、`element-plus@2.14.10`、`@element-plus/icons-vue@2.3.2`、`echarts@5.6.0`；devDependencies `vite@7.3.8`、`@vitejs/plugin-vue@6.1.2`、`typescript@5.9.3`、`vue-tsc@3.4.4`。

**Interfaces:**
- Produces（后续任务依赖）:
  - `package.json` scripts：`"dev": "vite"`、`"build": "vue-tsc --noEmit && vite build"`、`"type-check": "vue-tsc --noEmit"`、`"preview": "vite preview"`；`"type": "module"`。
  - `vite.config.ts`：`plugins: [vue()]`、`resolve.alias['@'] = fileURLToPath(new URL('./src', import.meta.url))`、`build: { outDir: '../internal/gfserver/dist', emptyOutDir: true }`、`server: { port: 5173, proxy: { '/api': { target: 'http://127.0.0.1:18083', changeOrigin: true } } }`。
  - `tsconfig.json`：`strict: true`、`moduleResolution: "Bundler"`、`paths: {"@/*": ["./src/*"]}`、`types: ["vite/client"]`、include `src/**/*.ts`、`src/**/*.d.ts`、`src/**/*.vue`、`env.d.ts`、`vite.config.ts`（或单独 `tsconfig.node.json`，以 `vue-tsc --noEmit` 能通过为准）。
  - `main.ts`：`createApp(App).use(createPinia()).use(router).use(ElementPlus, { locale: zhCn }).mount('#app')`；全量引入 `element-plus/dist/index.css`；全局注册 `@element-plus/icons-vue` 全部图标（`for (const [k, c] of Object.entries(ElementPlusIconsVue)) app.component(k, c)`）；引入 `./styles/index.css`。
  - 路由（`createWebHashHistory()`）：`/` redirect `/dashboard`；`/dashboard`(title 首页)、`/nodes`(服务器管理)、`/exec`(任务管理)、`/reports`(报告中心)、`/logs`(采集日志)、`/settings`(系统设置) 均挂在 `AdminLayout` 占位（本任务可先直接挂占位视图，Task 10 换布局）；catch-all redirect `/dashboard`；`router.afterEach` 设置 `document.title = \`${meta.title} · AISUAN 交付服务器验收平台\``。
  - `styles/tokens.css`：`:root` 定义 Global Constraints 中全部 token（`--brand/--brand-dark/--brand-soft/--accent/--ink/--sidebar/--sidebar-2/--bg/--card/--border/--text/--muted/--danger/--warning/--ok/--radius/--font-sans/--font-mono` 以及双阴影 `--shadow`）。
  - `styles/element-theme.css`：`--el-color-primary: var(--brand)` 与 `light-3..9`、`dark-2` 色阶（按与白色/黑色混合推导：light-3 `#91c733`、light-5 `#aad45c`、light-7 `#c3e185`、light-8 `#d0e79c`、light-9 `#e4f1c9`、dark-2 `#5b9704`）。
  - `index.html`：`<div id="app">`、`<link rel="icon" href="/logo.svg">`、title；Google Fonts 渐进增强 `<link>`（不阻塞：可不加 `media`，失败自动回退字体栈）。

- [ ] **Step 1: 创建工程文件**

按上述 Interfaces 写入文件。占位视图示例：`<template><div class="page-stub"><h2>首页</h2></div></template>`。

- [ ] **Step 2: 安装依赖并生成 lockfile**

Run: `cd /root/cli-aisuan/web && npm install`
Expected: 生成 `web/package-lock.json`、`web/node_modules/`；无 `ERESOLVE` 错误（如有，核对 Node 版本与 peerDependencies，不降级主版本）。

- [ ] **Step 3: 类型检查与构建**

Run: `cd /root/cli-aisuan/web && npm run type-check && npm run build && ls ../internal/gfserver/dist && ls ../internal/gfserver/dist/assets | head`
Expected: `vue-tsc` 无错误；`dist/index.html` 与 `dist/assets/*` 生成；退出码 0。

- [ ] **Step 4: 确认 Go 侧不受影响**

Run: `cd /root/cli-aisuan && go build ./... && git status --short | head -30`
Expected: 构建通过；`web/node_modules` 不出现在 git status（已被忽略）。

- [ ] **Step 5: 提交**

```bash
cd /root/cli-aisuan
git add .gitignore web/package.json web/package-lock.json web/vite.config.ts web/tsconfig.json web/index.html web/env.d.ts web/public web/src
git commit -m "feat(web): scaffold Vue 3 admin project with theme tokens"
```

---

### Task 10: API 层、Pinia store、格式化工具、应用外壳（侧栏/顶栏/多标签）

**Files:**
- Create: `web/src/types/api.ts`, `web/src/api/request.ts`, `web/src/api/index.ts`, `web/src/utils/format.ts`, `web/src/stores/app.ts`
- Create: `web/src/layouts/AdminLayout.vue`, `web/src/components/AppSidebar.vue`, `AppHeader.vue`, `TagsView.vue`, `PageHeader.vue`
- Modify: `web/src/router/index.ts`（路由表挂到 `AdminLayout` 下）、`web/src/styles/base.css`（外壳样式）

**Interfaces:**
- Consumes: Task 9 的工程与路由；后端 API 契约（见 spec 6.4）。
- Produces（后续任务依赖的精确名称与类型）:
  - `types/api.ts`：`NodeView`、`NodeDetail`、`ExecResult`、`Report`、`LogEntry`、`ConfigView`、`Health`、`DashboardData`（含 `nodes/execs/reports/trend/os_distribution/recent_execs/recent_reports/recent_logs/generated_at`）、`TrendPoint`、`OsDistItem`、`CredentialRequest`、`ExecListParams`、`NodeListParams`、`ReportListParams`、`LogListParams`、`PageMeta`。
  - `api/request.ts`：`class ApiError extends Error { status: number }`；`request<T>(path: string, init?: RequestInit): Promise<T>`（base `/api/v1`；非 2xx 读取 JSON `error` 字段作为 message，兜底 `请求失败（HTTP ${status}）`）；`getJSON<T>(path: string, params?: Record<string, string | number | undefined>): Promise<T>`（跳过 `undefined`/空字符串）。
  - `api/index.ts`（精确导出）：
    - `fetchDashboard(): Promise<DashboardData>`
    - `fetchNodes(p: NodeListParams): Promise<{ nodes: NodeView[] } & PageMeta>`
    - `fetchNode(id: string): Promise<NodeDetail>`
    - `saveNodeCredentials(id: string, body: CredentialRequest): Promise<{ ok: boolean; machine_id: string; username: string; auth_type: string }>`
    - `deleteNode(id: string): Promise<{ ok: boolean }>`
    - `fetchExecs(p: ExecListParams): Promise<{ results: ExecResult[] } & PageMeta>`
    - `fetchExec(id: number): Promise<ExecResult>`
    - `deleteExec(id: number): Promise<{ ok: boolean }>`
    - `retryExec(id: number): Promise<ExecResult>`
    - `fetchReports(p: ReportListParams): Promise<{ reports: Report[] } & PageMeta>`
    - `fetchReport(id: number): Promise<Report>`
    - `deleteReport(id: number): Promise<{ ok: boolean }>`
    - `fetchLogs(p: LogListParams): Promise<{ logs: LogEntry[] } & PageMeta>`
    - `fetchConfig(): Promise<ConfigView>`、`updateConfig(body: { online_window_s?: number; exec_timeout_s?: number }): Promise<ConfigView>`
    - `fetchHealth(): Promise<Health>`
  - `utils/format.ts`：`formatTime(iso: string): string`（本地 `YYYY-MM-DD HH:mm:ss`，空值 `—`）、`formatRelativeTime(iso: string): string`（<60s `刚刚`、<60m `N 分钟前`、<24h `N 小时前`、否则日期）、`formatBytes(n: number): string`（B/KB/MB/GB，1 位小数）、`formatDuration(ms: number): string`（<1000 → `N ms`，否则 `X.X s`）、`formatUptime(s: number): string`（`D 天 H 小时 M 分` 或 `H 小时 M 分`）、`truncate(text: string, n: number): string`。
  - `stores/app.ts`（Pinia `useAppStore`）：state `config: ConfigView | null`、`healthStatus: 'unknown' | 'ok' | 'down'`、`lastHealth: Health | null`、`sidebarCollapsed: boolean`（初值读 `localStorage['aisuan.sidebar'] === '1'`）、`tabs: TabItem[]`（`{ path: string; title: string }`，初始含 `{ path: '/dashboard', title: '首页' }`）；actions `loadConfig()`、`checkHealth()`（成功 `'ok'`，失败 `'down'`）、`startHealthPolling()`（立即检查 + 每 15s 一次，重复调用不叠加定时器）、`stopHealthPolling()`、`toggleSidebar()`（写 localStorage）、`refreshHealthPulse()` 可省略、`addTab(path, title)`、`closeTab(path): string`（返回关闭后应跳转的路径：右侧邻邻优先、否则左侧、否则 `/dashboard`）。
  - `AdminLayout.vue`：`el-container` 布局；`isMobile` 初值 `window.matchMedia('(max-width: 900px)').matches`，内联 `matchMedia` 结果的 `change` 监听 `onUnmounted` 时 `removeEventListener`；桌面：左侧 `AppSidebar :collapsed="appStore.sidebarCollapsed"`，主列含 `AppHeader` + `TagsView` + `<main class="app-main"><router-view /></main>`；移动端：侧栏改为 `el-drawer`（`direction="ltr"`、`size="220px"`、无 header，`v-model="mobileOpen"`）内嵌 `AppSidebar :collapsed="false"`；`AppHeader` 的 `toggle-sidebar` 事件：桌面调用 `appStore.toggleSidebar()`，移动端置 `mobileOpen=true`；移动端选中菜单后关闭抽屉（`AppSidebar` 可 emit `navigate` 或监听 route.path 变化后 `mobileOpen=false`）；`onMounted` 启动健康轮询；`onUnmounted` 停止轮询；tabs 维护：在 `AdminLayout.vue` 内 `watch(() => route.path, (p) => { const title = route.meta.title as string | undefined; if (title) appStore.addTab(p, title) }, { immediate: true })`（`router.afterEach` 只设置 `document.title`，避免 Pinia 安装前调用 store）。
  - `PageHeader.vue` props `{ title: string; subtitle?: string }`，slots `extra` 与 default；渲染页面标题行（标题 + 可选副标题 + 右侧操作区）。
  - `AppSidebar.vue` props `{ collapsed: boolean }`：品牌区（`/logo.svg` + `AISUAN` / `交付服务器验收平台`，折叠时仅 logo）、`el-menu`（router 模式、`default-active="$route.path"`、深色背景 `#0f1115`、品牌绿选中色）、6 项（图标+中文名：`Odometer` 首页、`Monitor` 服务器管理、`List` 任务管理、`Document` 报告中心、`Memo` 采集日志、`Setting` 系统设置）、底部 `v0.1.0 · Powered by Go`（折叠时隐藏文字）。
  - `AppHeader.vue`：左：折叠按钮（`Fold`/`Expand`；移动端点击打开父组件抽屉，emit `toggle-sidebar`），面包屑显示当前 `route.meta.title`；右：健康胶囊（`healthStatus==='ok'` 绿点 `服务运行正常`，否则红点 `服务不可用`）、用户下拉（`admin` + 头像图标；下拉项：`版本 v0.1.0`（disabled）、`仅演示数据，无登录鉴权`（disabled）、`刷新数据` → `window.location.reload()`）。
  - `TagsView.vue`：从 store `tabs` 渲染标签（`el-tag`/自定义 chip）；点击 `router.push(tab.path)`；`/dashboard` 固定不可关闭；关闭非当前标签只移除；关闭当前标签用 `store.closeTab` 返回值 `router.push`；当前路由高亮。
  - `styles/base.css`：`html, body, #app { height: 100%; margin: 0 }`、字体栈（`--font-sans`）、背景 `var(--bg)`、正文 `var(--text)`、`box-sizing: border-box`、`.app-main` 内边距 16px、滚动；全局 `el-card` 圆角 `var(--radius)`、边框 `var(--border)`。

- [ ] **Step 1: 实现类型、API、工具与 store**

按 Interfaces 落盘；`fetchNodes` 等把参数用 `getJSON` 的 params 传入（不传空串或 `all` 过滤值：`status`/`sort` 有值才传，`page`/`page_size` 总是传）。`api/request.ts` 对 `POST`/`PUT`/`DELETE` 无 body 时不设 Content-Type；有 body 时 `JSON.stringify`。

- [ ] **Step 2: 实现布局与外壳组件**

按 Interfaces 实现 4 个 vue 文件并更新 router（`routes: [{ path: '/', component: AdminLayout, redirect: '/dashboard', children: [...] }]`）。

- [ ] **Step 3: 类型检查与构建**

Run: `cd /root/cli-aisuan/web && npm run type-check && npm run build`
Expected: 0 错误，dist 产物更新。

- [ ] **Step 4: 提交**

```bash
cd /root/cli-aisuan && git add web/src
git commit -m "feat(web): API client, stores and admin shell layout"
```

---

### Task 11: 仪表盘首页与 ECharts 组件

**Files:**
- Modify（替换占位）: `web/src/views/DashboardView.vue`
- Create: `web/src/utils/echarts.ts`, `web/src/components/StatCard.vue`, `ChartCard.vue`, `TrendChart.vue`, `OsDonut.vue`
- Modify: `web/src/styles/base.css`（仪表盘栅格类）

**Interfaces:**
- Consumes: Task 10 的 `fetchDashboard`、`useAppStore`（`config`、`loadConfig`、`checkHealth`）、`format*`；`DashboardData`、`TrendPoint`、`OsDistItem`；`ExecDetailDrawer`（Task 13 才存在，本任务先不接或先用 `router.push('/exec?detail=' + id)` 跳转；**选定方案：点击最新任务动态执行 `router.push({ path: '/exec', query: { detail: String(id) } })`，不依赖 drawer**）。
- Produces:
  - `utils/echarts.ts`：按需注册 `echarts/core` 的 `BarChart`、`LineChart`、`PieChart`，`GridComponent`、`TooltipComponent`、`LegendComponent`，`CanvasRenderer`；导出 `echarts`。
  - `StatCard.vue` props：`{ title: string; value: string | number; suffix?: string; sub?: string; tone?: 'brand' | 'ok' | 'warning' | 'danger' }`；卡片内大数字 + 副文案 + 左侧色块/图标装饰（可用 CSS 实现，不依赖图片）。
  - `ChartCard.vue` props：`{ title: string }`，slots `extra` 与 default；白色卡片、标题行、内容区。
  - `TrendChart.vue` props：`{ trend: TrendPoint[] }`；容器 `ref` + `echarts.init` + `ResizeObserver`（`chart.resize()`，卸载时 disconnect + dispose）；选项：
    - `xAxis.data = trend.map(p => p.date.slice(5))`；`yAxis[0]` 执行次数（`minInterval: 1`），`yAxis[1]` 成功率 `min: 0, max: 100, axisLabel.formatter: '{value}%'`；
    - series[0] `type: 'bar'`、name `执行次数`、data `execs`、barWidth `22`、itemStyle 品牌绿渐变或 `#76b900`；series[1] `type: 'line'`、name `成功率`、yAxisIndex 1、data `success_rate`、smooth true、symbol 'circle'、itemStyle 橙 `#ff6b2c`；
    - tooltip trigger 'axis'，formatter 显示日期/执行数/成功/失败/成功率（%）；legend 顶部；grid 留白。
    - 全 0（`trend.every(p => p.execs === 0)`）时渲染 `el-empty description="近 7 天暂无执行数据"`，不初始化图表。
  - `OsDonut.vue` props：`{ items: OsDistItem[]; total: number }`；`items` 为空渲染 `el-empty`；否则 pie `radius: ['58%', '80%']`、`label.show: false`、`legend.right` 或自定义 HTML 图例（名称/数量/占比），中心用 `title` 或 `graphic` 显示 `total` 与 `节点总数`；ResizeObserver + dispose 同上。
  - `DashboardView.vue` 结构：
    - 顶部 `PageHeader` 行（标题 `首页` + 右侧 `刷新` 按钮 loading）。
    - 加载态 `el-skeleton :rows="6" animated`；错误态 `el-result icon="error"` + `重试` 按钮；数据态：
      - 第一行 4 张 `StatCard`（`el-row :gutter="16"`，`el-col :xs="24" :sm="12" :lg="6"`）：`被测机器总数`（value=`nodes.total`，suffix `台`，sub `在线 ${online} / 离线 ${offline}`）；`在线节点率`（value=`${nodes.online_rate}%`，sub `在线 ${nodes.online} 台`）；`执行任务总数`（value=`execs.total`，suffix `条`，sub `成功率 ${execs.success_rate}%`）；`报告归档`（value=`reports.total`，suffix `份`，sub `合计 ${formatBytes(reports.total_size)}`）。
      - 第二行：左侧 `el-col :xs="24" :lg="16"` `ChartCard title="交付任务趋势"` 内 `TrendChart :trend="data.trend"`；右侧 `:lg="8"` `ChartCard title="操作系统分布"` 内 `OsDonut :items="data.os_distribution" :total="data.nodes.total"`。
      - 第三行：左侧 `:lg="16"` `ChartCard title="最新任务动态"`（`extra` 链接 `查看全部` → `router.push('/exec')`）；无序列表展示 `recent_execs`（最多 5 条）：状态点/图标（成功绿、失败红）、`truncate(cmd, 48)`、机器 ID、`formatRelativeTime(created_at)`；点击行 `router.push({ path: '/exec', query: { detail: String(e.id) } })`；为空时 `el-empty`。
      - 右侧 `:lg="8"`：`ChartCard title="系统状态"` 展示定义列表（健康状态文字、`在线判定窗口` `${config.online_window_s} 秒`、`执行超时` `${config.exec_timeout_s} 秒`、`服务版本` `config.version`、`运行时长` `formatUptime(config.uptime_s)`）以及 `最近报告` 列表（最多 5 条：`filename`、`formatTime(uploaded_at)`、`下载` 按钮 `<a :href="\`/api/v1/reports/${r.id}/download\`" target="_blank">` 或 `window.open`）。
    - `load()`：`loading=true; Promise.all([fetchDashboard(), appStore.loadConfig(), appStore.checkHealth()])`，捕获 `ApiError` 展示 `error` 文案 + 重试；`onMounted(load)`。

- [ ] **Step 1: 实现图表工具与 4 个组件**

按 Interfaces 落盘；ECharts option 用 `ECOption`/`any` 类型时确保 `vue-tsc` 通过（可对 `setOption` 传 `EChartsCoreOption`）。

- [ ] **Step 2: 实现 DashboardView**

按 Interfaces 实现；`el-row`/`el-col` 响应式，窄屏单列。

- [ ] **Step 3: 类型检查与构建**

Run: `cd /root/cli-aisuan/web && npm run type-check && npm run build`
Expected: 0 错误，dist 更新。

- [ ] **Step 4: 提交**

```bash
cd /root/cli-aisuan && git add web/src
git commit -m "feat(web): dashboard view with ECharts trend and OS distribution"
```

---

### Task 12: 服务器管理页、节点详情抽屉、SSH 凭据登记表单

**Files:**
- Create: `web/src/components/NodeDetailDrawer.vue`
- Modify（替换占位）: `web/src/views/NodesView.vue`
- 复用将被 Task 13 创建的 `ExecDetailDrawer.vue`（本任务先建一个最小可用版或把交互写成 `emit('open-exec', id)` 并在 NodesView 中 `router.push({ path: '/exec', query: { detail: String(id) } })` 代替；**选定方案：`emit('open-exec', id)` → `router.push({ path: '/exec', query: { detail: String(id) } })`，与首页一致，避免跨任务依赖**）。

**Interfaces:**
- Consumes: Task 10 `fetchNodes`/`fetchNode`/`saveNodeCredentials`/`deleteNode`、`formatTime`/`formatRelativeTime`/`truncate`、`ApiError`；`NodeView`、`NodeDetail`、`CredentialRequest`。
- Produces:
  - `NodeDetailDrawer.vue` props `{ modelValue: boolean; nodeId: string | null }`；emits `update:modelValue`、`changed`、`open-exec`（payload `number`）；抽屉 `size="560px"`（`el-drawer :destroy-on-close="false"` + 手动重置，或 `destroy-on-close` 均可，但关闭后重新打开需重置表单与展开态）：
    - 打开/切换 `nodeId` 时 `fetchNode(nodeId)`（loading 骨架）；错误内联展示。
    - 头部：`machine_id`（mono）+ 在线状态 `el-tag`（在线绿/离线灰）+ 主机名。
    - `el-descriptions :column="1" border`：机器 ID、主机名、IP（全部，顿号/换行）、操作系统、最近心跳（`formatTime` + 相对时间）、首次上报、SSH 凭据（`has_credentials ? '已登记' : '未登记'` 标签）。
    - 按钮 `登记/更新 SSH 凭据` 切换内联 `el-form`（`ref` + `rules` + `validate`）：
      - `username`（必填，trim 后非空，文案 `请输入 SSH 用户名`）；
      - `auth_type`：`el-radio-group` 默认 `password`，选项 `password` 密码认证 / `key` 密钥认证；
      - `password`（仅 password 显示，`type="password" show-password`，必填 `请输入密码`）；
      - `private_key`（仅 key 显示，textarea rows 5，必填 `请输入私钥`）；
      - 提交：`validate` 通过后 `saveNodeCredentials(nodeId, payload)`（payload 只带当前认证方式对应字段：`{ username, auth_type, password }` 或 `{ username, auth_type, private_key }`）；成功 `ElMessage.success('SSH 凭据已登记')`、清空并折叠表单、重新拉取详情并 `emit('changed')`、刷新父列表；失败 `ElMessage.error(err.message)`。
      - 表单内提示（`el-alert type="info"`）："凭据只写不回显；种子演示节点 IP 为占位 10.10.0.x，登记后重跑仍会返回真实 SSH 连接失败（502/504）；要演示重跑成功需先 beacon 上报真实可达主机再登记凭据。"
    - 最近执行（`recent_execs`，最多 10 条）：行点击 `emit('open-exec', e.id)`；列：命令截断、结果徽章、耗时、时间。
    - 最近报告（`recent_reports`，最多 5 条）：文件名、大小、时间、`下载`（`window.open(\`/api/v1/reports/${id}/download\`)`）。
    - 底部（footer slot）：`删除节点` danger 按钮：`ElMessageBox.confirm('将同时删除该节点的 SSH 凭据，历史执行记录与报告保留。确认删除节点 <id>？', '删除节点', { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' })` → `deleteNode(nodeId)` → `ElMessage.success('节点已删除')` → `emit('changed')`、`emit('update:modelValue', false)`；失败 `ElMessage.error`；`关闭` 按钮。
  - `NodesView.vue`：
    - 筛选栏：搜索 `el-input`（clearable、prefix 搜索图标、300ms 防抖，占位 `搜索机器 ID / 主机名 / IP / 系统`）、状态 `el-radio-group`（全部 `all` / 在线 `online` / 离线 `offline`）、排序 `el-select`（`last_seen_desc` 最近心跳倒序 / `last_seen_asc` 最近心跳升序 / `machine_id_asc` 机器 ID A→Z / `machine_id_desc` 机器 ID Z→A）、右侧 `重置` 按钮；任一筛选变化重置 `page=1` 并请求。
    - 表格 `el-table :data="rows" v-loading="loading"` 列：机器 ID（mono）、主机名、IP（显示首个 + ` +N`，tooltip 全部）、操作系统、状态（在线绿/离线灰 el-tag）、最近心跳（`formatTime` + tooltip `formatRelativeTime`）、操作列（`详情`、`删除`）。
    - 分页：`el-pagination :current-page="page" :page-size="pageSize" :total="total" :page-sizes="[10, 20, 50]" layout="total, sizes, prev, pager, next"`；变更时 `page`/`pageSize` 更新并请求（`pageSize` 变更重置 `page=1`）。
    - 空态：`el-table` empty slot → `el-empty`，当有筛选条件时显示 `清除筛选` 按钮（清空 q/status/sort 回默认）。
    - 加载失败：页面内 `el-alert type="error"` + `重试` 按钮。
    - 行删除：`ElMessageBox.confirm('将同时删除该节点的 SSH 凭据，历史执行记录与报告保留。', '删除节点', ...)` → `deleteNode` → 成功 toast + 重新拉取（若当前页删空且 page>1 则回退一页）。
    - 打开详情抽屉 `NodeDetailDrawer`（`:model-value`、`:node-id`、`@open-exec` 跳到 `/#/exec?detail=<id>`、`@changed` 刷新列表）。
    - 初始请求：`fetchNodes({ page, page_size, q, status, sort })`（`q` 空则不传，`status=all` 不传，`sort` 总传）。

- [ ] **Step 1: 实现 `NodeDetailDrawer.vue`**（严格按上面的字段/文案/错误处理）。
- [ ] **Step 2: 实现 `NodesView.vue`**（防抖用 `setTimeout` 清理，避免并发旧响应覆盖：记录请求序号或丢弃过期响应）。
- [ ] **Step 3: 类型检查与构建**

Run: `cd /root/cli-aisuan/web && npm run type-check && npm run build`
Expected: 0 错误。

- [ ] **Step 4: 提交**

```bash
cd /root/cli-aisuan && git add web/src
git commit -m "feat(web): nodes management with detail drawer and credential form"
```

---

### Task 13: 任务管理页、执行详情抽屉、真实重跑与批量删除

**Files:**
- Create: `web/src/components/ExecDetailDrawer.vue`
- Modify（替换占位）: `web/src/views/ExecsView.vue`

**Interfaces:**
- Consumes: Task 10 `fetchExecs`/`fetchExec`/`deleteExec`/`retryExec`/`fetchNodes`、`format*`、`ApiError`；`ExecResult`。
- Produces:
  - `ExecDetailDrawer.vue` props `{ modelValue: boolean; execId: number | null }`；emits `update:modelValue`、`changed`；抽屉 560px：
    - 打开/切换 `execId` 时 `fetchExec` → loading；错误内联。
    - 显示：完整命令（`<pre class="cmd-block">` 等宽、可换行/横向滚动）、`el-descriptions`（ID、机器、退出码、耗时 `formatDuration`、执行时间 `formatTime(created_at)`）、stdout 块与 stderr 块（`<pre>`；为空显示 `（无输出）`）。
    - 底部：`重跑`（primary，loading；调用 `retryExec(execId)`）：
      - 成功（含退出码非零的新记录）→ `ElMessage.success('重跑完成，已生成新的执行记录')`，将抽屉内当前展示切换为新 `ExecResult`（含 `execId` 本地状态更新，后续再次重跑基于新 ID 或原 ID 皆可；**选定：以原 `execId` 为操作对象不变，仅更新展示数据**）、`emit('changed')`；
      - 失败 → `ElMessage.error(err.message)`（如 `该节点尚未登记 SSH 凭据，无法重跑`、`SSH 连接失败：...`、`重跑超时：...`），不改变展示。
    - 底部 `删除`（danger）：确认 `确认删除该条执行记录？此操作不可恢复。` → `deleteExec(execId)` → `ElMessage.success('执行记录已删除')` → `emit('changed')`、关闭。
    - 底部 `关闭`。
  - `ExecsView.vue`：
    - 筛选栏：搜索（命令/机器，占位 `搜索命令或机器`，300ms 防抖）、状态 chips（全部 `all` / 成功 `success` / 失败 `failed`）、排序 `el-select`（`created_desc` 时间新→旧 / `created_asc` 时间旧→新 / `duration_desc` 耗时降序 / `duration_asc` 耗时升序）、机器筛选 `el-select`（`全部机器` + 选项来自 `fetchNodes({ page: 1, page_size: 100 })` 的全部 `machine_id`）、`重置`；筛选变化重置 `page=1`。
    - 批量操作条（当 `selection.length > 0` 显示）：`已选 N 条` + `批量删除`（danger，loading）：确认 `确认删除选中的 N 条执行记录？此操作不可恢复。` → 逐个 `deleteExec(id)`（`Promise.allSettled` 或顺序），统计成功/失败；完成后清空 selection、重新拉取、`ElMessage.success(\`已删除 ${ok} 条执行记录\`)`，有失败时追加 `ElMessage.error(\`${fail} 条删除失败\`)`。
    - 表格 `el-table :data="rows" v-loading="loading" @selection-change` + 选择列；列：机器、命令（mono，截断，`show-overflow-tooltip`）、结果（退出码 0 → 成功绿 tag；否则 `失败（退出码 N）` 红 tag）、耗时 `formatDuration(duration_ms)`、时间 `formatTime(created_at)`、操作（`查看`、`重跑`、`删除`）。
      - 行 `重跑`：调用 `retryExec(row.id)`，按钮 `loading`；成功 toast `重跑完成，已生成新的执行记录` + 刷新列表（成功包括退出码非零）；失败 `ElMessage.error(err.message)`。
      - 行 `删除`：确认 → `deleteExec` → 成功 toast + 更新列表（当前页删空则回退一页）。
      - 行 `查看`：打开 `ExecDetailDrawer`。
    - 分页（默认 10、sizes `[10, 20, 50]`、`layout="total, sizes, prev, pager, next"`）；空态 `el-empty`（有筛选时可一键清除）；错误与重试同 NodesView。
    - `onMounted`：拉取列表与机器选项；若 `route.query.detail` 为正整数则打开 `ExecDetailDrawer`（`execId=Number(detail)`）；监听 `route.query.detail` 变化（从首页/节点页跳转复用）；`@changed` 刷新列表。

- [ ] **Step 1: 实现 `ExecDetailDrawer.vue`**（失败路径必须有 `ElMessage.error(err.message)`，不伪造成功）。
- [ ] **Step 2: 实现 `ExecsView.vue`**（含批量删除、route query 打开抽屉、机器选项）。
- [ ] **Step 3: 类型检查与构建**

Run: `cd /root/cli-aisuan/web && npm run type-check && npm run build`
Expected: 0 错误。

- [ ] **Step 4: 提交**

```bash
cd /root/cli-aisuan && git add web/src
git commit -m "feat(web): exec management with detail drawer, retry and batch delete"
```

---

### Task 14: 报告中心页、报告详情抽屉、下载与批量删除

**Files:**
- Create: `web/src/components/ReportDetailDrawer.vue`
- Modify（替换占位）: `web/src/views/ReportsView.vue`

**Interfaces:**
- Consumes: Task 10 `fetchReports`/`fetchReport`/`deleteReport`、`formatTime`/`formatBytes`、`ApiError`；`Report`。
- Produces:
  - `ReportDetailDrawer.vue` props `{ modelValue: boolean; reportId: number | null }`；emits `update:modelValue`、`changed`；抽屉 560px：打开拉取 `fetchReport`（含 manifest）；显示 `el-descriptions`：ID、机器、文件名（mono）、大小 `formatBytes`、上传时间 `formatTime`；manifest 块：`<pre class="json-block">{{ JSON.stringify(report.manifest ?? {}, null, 2) }}</pre>`（等宽、`white-space: pre`、可滚动、max-height 约 360px）；底部：`下载`（`window.open(\`/api/v1/reports/${report.id}/download\`)`）、`删除`（danger，确认 `确认删除该报告及其归档文件？此操作不可恢复。` → `deleteReport` → 成功 toast、`emit('changed')`、关闭）、`关闭`。
  - `ReportsView.vue`：
    - 筛选栏：搜索 `q`（文件名/机器，300ms 防抖）、`重置`。
    - 批量操作条（同 ExecsView 风格）：`已选 N 条` + `批量删除`（逐个 `deleteReport`，统计成功/失败，刷新 + toast）。
    - 表格：选择列；列：机器、文件名（mono）、大小 `formatBytes`、上传时间 `formatTime`、操作（`详情`、`下载`、`删除`）。
      - `下载`：`window.open('/api/v1/reports/' + row.id + '/download', '_blank')`。
      - `删除`：确认（同抽屉文案）→ `deleteReport` → 成功 toast、刷新（空页回退）。
      - `详情`：打开 `ReportDetailDrawer`。
    - 分页（默认 10、sizes `[10, 20, 50]`、`layout="total, sizes, prev, pager, next"`）；空态、错误重试同前。

- [ ] **Step 1: 实现 `ReportDetailDrawer.vue`**。
- [ ] **Step 2: 实现 `ReportsView.vue`**。
- [ ] **Step 3: 类型检查与构建**

Run: `cd /root/cli-aisuan/web && npm run type-check && npm run build`
Expected: 0 错误。

- [ ] **Step 4: 提交**

```bash
cd /root/cli-aisuan && git add web/src
git commit -m "feat(web): reports center with manifest viewer, download and batch delete"
```

---

### Task 15: 采集日志页（搜索/级别/来源/自动刷新）

**Files:**
- Modify（替换占位）: `web/src/views/LogsView.vue`

**Interfaces:**
- Consumes: Task 10 `fetchLogs`、`formatTime`、`ApiError`；`LogEntry`。
- Produces: `LogsView.vue`：
  - 筛选栏：搜索 `q`（消息/来源，300ms 防抖，占位 `搜索日志消息或来源`）、级别 `el-radio-group`（全部 `all` / `info` / `success` 成功 / `warning` 警告 / `error` 错误）、来源 `el-select`（`全部来源` 空值 + `sourceOptions`）、`自动刷新` `el-switch`（关闭默认；开启后每 5s 拉取当前页，不重置页码）、`刷新` 按钮（重新请求当前查询并刷新 sourceOptions）。
  - `sourceOptions`：挂载时与每次手动/自动刷新时调用 `fetchLogs({ page: 1, page_size: 100 })`，从返回的 `logs` 中去重排序 `source`（这些 `source` 也可用于当前页过滤后的选项；若当前筛选后的返回为空仍保留选项）。
  - 表格（或列表）：时间（`formatTime`，mono）、级别（`el-tag`：info 默认/info 蓝灰，success 绿，warning 橙，error 红；显示原级别英文小写）、来源（普通 tag）、消息（`show-overflow-tooltip` 或自动换行）；最新在前。
  - 分页：默认 `pageSize = 50`（sizes `[20, 50, 100]`，`layout="total, sizes, prev, pager, next"`）。
  - 空态 `el-empty`（有筛选可清除筛选）；错误内联 + 重试；加载 `v-loading`。
  - 自动刷新定时器在 `onUnmounted` 与开关关闭时 `clearInterval`；筛选变化重置 `page=1` 并立即请求。

- [ ] **Step 1: 实现 `LogsView.vue`**。
- [ ] **Step 2: 类型检查与构建**

Run: `cd /root/cli-aisuan/web && npm run type-check && npm run build`
Expected: 0 错误。

- [ ] **Step 3: 提交**

```bash
cd /root/cli-aisuan && git add web/src
git commit -m "feat(web): log center with filters and auto refresh"
```

---

### Task 16: 系统设置页（校验、保存即时生效、只读运行信息）

**Files:**
- Modify（替换占位）: `web/src/views/SettingsView.vue`

**Interfaces:**
- Consumes: Task 10 `fetchConfig`/`updateConfig`、`useAppStore`（`loadConfig`/`config`）、`formatTime`/`formatUptime`、`ApiError`；`ConfigView`。
- Produces: `SettingsView.vue`：
  - 表单卡 `可编辑配置`（`el-form` `label-position="top"`、`:model="form"`、`:rules="rules"`、`ref`）：
    - `online_window_s`：`el-input`（占位 `90`）+ hint `在线判定窗口（秒），范围 10–604800（最长 7 天）。心跳距今不超过该值视为在线；默认 90 秒。演示时可调大以冻结种子节点在线状态。`；校验器：必须为可解析整数且 `10 <= n <= 604800`，否则错误 `在线判定窗口必须是 10–604800 之间的整数（秒）`（trigger `'blur'` 或 `'change'`）。
    - `exec_timeout_s`：`el-input` + hint `单次 SSH 重跑命令的超时（秒），范围 5–3600。`；校验器：整数且 `5 <= n <= 3600`，错误 `执行超时必须是 5–3600 之间的整数（秒）`。
    - 按钮：`保存`（primary，loading，`formRef.validate()` 通过才调用 `updateConfig({ online_window_s: Number(form.online_window_s), exec_timeout_s: Number(form.exec_timeout_s) })`；成功 `ElMessage.success('设置已保存并生效')`、用返回值回填表单并 `appStore.loadConfig()`；失败 `ElMessage.error(err.message)`）；`重置`（把表单回填为 `appStore.config` 当前值并 `clearValidate`）。
  - 只读信息卡 `运行信息`：`el-descriptions border :column="1"`：监听地址（`config.listen`）、数据目录（`config.data_dir`）、服务版本（`config.version`）、运行时长（`formatUptime(uidata.uptime_s)`）、服务器时间（`formatTime(config.server_time)`）；`onMounted` 拉取 `fetchConfig()` 并同步 store；失败内联错误 + 重试。
  - 输入框初始值来自 `String(config.online_window_s)`、`String(config.exec_timeout_s)`；表单校验失败时 `保存` 不发送请求（由 `validate()` reject 阻止）。

- [ ] **Step 1: 实现 `SettingsView.vue`**。
- [ ] **Step 2: 类型检查与构建**

Run: `cd /root/cli-aisuan/web && npm run type-check && npm run build`
Expected: 0 错误。

- [ ] **Step 3: 提交**

```bash
cd /root/cli-aisuan && git add web/src
git commit -m "feat(web): settings view with validation and runtime info"
```

---

### Task 17: 切换嵌入产物到 dist、清理、构建与端到端验证

**Files:**
- Modify: `internal/gfserver/embed.go`（`//go:embed dist`；MIME 补 `.woff2` → `font/woff2`、`.woff` → `font/woff`、`.map` → `application/json`、`.txt` → `text/plain; charset=utf-8`）
- Delete: `internal/gfserver/static/`（整个目录）
- Modify: `Makefile`（新增 `web-build` 目标）
- Verify: Go 测试、curl 全量、Playwright 全页面与关键交互

**Interfaces:**
- Consumes: `internal/gfserver/dist/` 中 Vite 构建产物（Task 9–16）；`go:embed`。
- Produces:
  - `embed.go`：`//go:embed dist` 遍历 `dist`，把 `dist/<rel>` 映射到路由 `/<rel>`（至少 `/index.html`、`/assets/*`；`/` 返回 index.html）；`logo.svg` 在 dist 根（由 `public/` 复制）。
  - `Makefile` 增加：
    ```makefile
    web-build:
    	cd web && npm ci && npm run build
    ```
  - `static/` 删除前确认 `web/public/logo.svg` 已存在且旧静态页无其他被引用资源。

- [ ] **Step 1: 切换 embed 并删除旧 static**

改 `embed.go` 为嵌入 `dist`；删除 `internal/gfserver/static`；运行：

Run: `cd /root/cli-aisuan && go build ./... && go vet ./... && go test ./internal/server/... ./internal/gfserver/...`
Expected: 全部通过；`go:embed dist` 编译成功（dist 非空）。

- [ ] **Step 2: 全量前端构建（确认 npm ci 可复现）**

Run: `cd /root/cli-aisuan/web && npm ci && npm run build`
Expected: 0 错误，`internal/gfserver/dist/index.html` 与 `assets/` 更新；`git status --short` 显示 `internal/gfserver/dist` 变更、无 `web/node_modules`。

- [ ] **Step 3: 启动全新演示实例并 curl 验证**

先停掉占 18083 的旧 `aisuan-gf`（先用 `ss -ltnp | grep :18083` 查看 PID 并确认命令行是 `aisuan-gf` 再 kill），然后：

```bash
cd /root/cli-aisuan
go build -o /tmp/aisuan-gf ./cmd/aisuan-gf
rm -rf /tmp/aisuan-e2e-data
/tmp/aisuan-gf --listen :18083 --data-dir /tmp/aisuan-e2e-data --seed >/tmp/aisuan-gf-e2e.log 2>&1 &
```

curl 断言（jq 可用；逐条执行并核对）：
- `GET /api/v1/dashboard`：200；`trend` 长度 7；`nodes.total==7`、`online==6`、`offline==1`；`execs.total==21`、`execs.failed==3`；`os_distribution` 非空；`recent_reports` 不含 `"manifest"` 与 `"stored_path"`。
- `GET /api/v1/nodes?q=gpu&status=online&page=1&page_size=2`：200、`total==3`、`len(nodes)==2`、`page==1`、`page_size==2`；`GET /api/v1/nodes?page=0&page_size=9999`：200、`page==1`、`page_size==100`。
- `GET /api/v1/exec?status=failed`：200、`total==3`；`GET /api/v1/reports?q=collect`：200、`total==6` 且无 `"manifest"`；`GET /api/v1/logs?page_size=2`：200、`total>0`、`len(logs)==2`。
- `PUT /api/v1/config` body `{"online_window_s":604800,"exec_timeout_s":5}`：200；`GET /api/v1/config` 返回 604800/5；`PUT` body `{"online_window_s":9}`：400；重启进程后 `GET /api/v1/config` 仍为 604800/5。
- `POST /api/v1/exec/1/retry`：400 含 `尚未登记 SSH 凭据`；`POST /api/v1/nodes/srv-gpu-001/credentials` body `{"username":"root","auth_type":"password","password":"demo-pass"}`：200，响应不含 `demo-pass`；`GET /api/v1/nodes/srv-gpu-001` 含 `"has_credentials":true`；再 `POST /api/v1/exec/1/retry`（5s 超时）→ 502 或 504 的 `error`（真实 SSH 连接失败，非伪造）。
- `DELETE /api/v1/reports/<report_id>`：200，且对应归档文件从 `/tmp/aisuan-e2e-data/reports/` 消失；重复 DELETE 404。`DELETE /api/v1/nodes/srv-cpu-002`：200；重复 404。
- `GET /` 返回 dist `index.html`；`GET /assets/<js>` 与 `/logo.svg` 200 且 Content-Type 正确。

- [ ] **Step 4: Playwright 页面验证（临时脚本放 `/tmp`，不提交）**

编写 `/tmp/aisuan-e2e.py`（Python Playwright 同步 API，`p.chromium.launch(headless=True)`，视口 `1440x900`）访问 `http://127.0.0.1:18083/`：
1. 依次打开 `#/dashboard`、`#/nodes`、`#/exec`、`#/reports`、`#/logs`、`#/settings`：无 `console.error`/`pageerror`；`#/dashboard` 至少存在 2 个 `canvas` 且 KPI 文本含 `被测机器总数` 与 `7`；节点/任务/报告/日志表格有 ≥1 行数据。
2. 节点页：搜索输入 `srv-gpu` → 行数变少且包含 `srv-gpu-001`；输入不存在关键字 → 出现空态；清空后点某行 `详情` → 抽屉打开；点 `登记/更新 SSH 凭据`，填用户名 `root`、密码 `demo-123`，提交 → 出现成功提示且抽屉内凭据状态变为 `已登记`；关闭抽屉。
3. 设置页：将 `online_window_s` 填为 `5` 点保存 → 出现内联校验错误且请求未发；改为 `604800`、超时 `5` → 保存成功 toast；刷新页面后两值仍为 `604800` / `5`。
4. 任务页：`重跑`（或详情抽屉重跑）→ 出现错误提示（真实 SSH 失败，不含伪造成功）；`删除` 一条记录 → 行数减少；批量选择 2 条 → `批量删除` 确认 → 行数减少且提示成功。
5. 报告页：打开 `详情` → 抽屉内可见格式化 JSON（含 `modules`）；点击 `下载` 触发下载/打开 `/api/v1/reports/<id>/download`；删除一条报告 → 行数减少。
6. 日志页：按级别 `error`/`warning`/`success` 筛选可用（无数据时显示空态）；开启自动刷新 6 秒后无报错；关闭。

Run: `python3 /tmp/aisuan-e2e.py`
Expected: 全部断言通过，退出码 0；保存 1–2 张临时截图到 `/tmp/`（不提交）。

- [ ] **Step 5: 清理并重启干净的演示实例供用户预览**

停止 e2e 实例，删除 `/tmp/aisuan-e2e-data`，用新的干净数据目录重启：

```bash
# 停掉 /tmp/aisuan-gf（确认仅此进程）
rm -rf /tmp/aisuan-demo-data
nohup /tmp/aisuan-gf --listen :18083 --data-dir /tmp/aisuan-demo-data --seed >/tmp/aisuan-gf.log 2>&1 &
curl -sS http://127.0.0.1:18083/api/v1/health
```

（若演示需要跨时间保持种子节点在线，可保留默认 90s 并说明：在「系统设置」把在线判定窗口调到 604800 再演示。）

- [ ] **Step 6: 最终提交与状态核对**

```bash
cd /root/cli-aisuan
git add internal/gfserver/embed.go internal/gfserver/dist Makefile
git add -A internal/gfserver/static
git commit -m "feat(gfserver): embed built Vue 3 admin dist and remove legacy static"
git status --short
```

Expected: 工作区干净；`internal/gfserver/dist/` 中的产物已入库；`web/node_modules/` 未入库。

---

## 验收清单（全部任务完成后）

- [ ] `cd web && npm ci && npm run type-check && npm run build` 通过。
- [ ] `go build ./... && go vet ./... && go test ./...` 通过。
- [ ] 全新 `--seed` 实例上 curl 断言全部通过（见 Task 17 Step 3）。
- [ ] Playwright 六个路由与关键交互全部通过（见 Task 17 Step 4）。
- [ ] 预览实例运行在 `http://127.0.0.1:18083/`，工作区干净。
