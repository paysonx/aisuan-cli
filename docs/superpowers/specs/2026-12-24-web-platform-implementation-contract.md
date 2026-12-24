# 服务器端 Web 平台 — 实现契约（子 agent 统一依据）

- 日期：2026-12-24
- 状态：实现契约，子 agent 必须严格按本文的**类型名、方法名、端点、字段名**落地，不得自行改名。
- 上游需求：`2026-12-24-aisuan-web-platform-design.md`
- 现有代码事实：
  - 服务端入口 `cmd/aisuan-gf/main.go` → `internal/gfserver.New(store, cfg, seed)` + `s.Run()`（GoFrame ghttp，内嵌 `internal/gfserver/dist` 前端）。
  - 持久层 `internal/server/store.go`（SQLite，modernc.org/sqlite，`Store` 结构体已有 nodes/reports/ssh_credentials/exec_results/settings 表与 Node/ExecResult/Report/Credentials 类型）。
  - SSH 抽象 `internal/server/ssh.go`：`Dialer.Dial(ctx, Target) (SSHConn, error)`、`SSHConn.Exec(ctx, cmd) (SSHExec{ExitCode,Stdout,Stderr,Duration}, error)`、`Target{MachineID,Host,Port,Username,Credentials}`、`server.RealDialer{}`。
  - 心跳载荷 `internal/contract/beacon.go`：`NodeReport{MachineID,Hostname,IPs,OS,SentinelAt}`。
  - 压测预设 `internal/contract/stressprofile.go`：`StressTool{Name,Duration,Args}`、`StressProfile{Name,Tools}`、`DefaultStressProfile()`、`TempGuard{MaxCelsius,SampleSec}`。
  - 前端 `web/`（Vue3 + Vite + Element Plus + Pinia + vue-router + echarts），源码构建到 `internal/gfserver/dist`（`Makefile` 的 `web-build`）。路由在 `web/src/router/index.ts`，API 封装在 `web/src/api/index.ts`（基于 `./request.ts` 的 `request`/`getJSON`，统一加 `/api/v1` 前缀）。
  - 节点 CLI `internal/cli/`：命令 `check-tools`、`precheck`、`collect`、`presets`、`stress-prep`、`gpu`（`gpu stress` 含 gpuburn/nvbandwidth/dcgm/nccl-test/fieldiag，`--plan` 按 stress-plan.json 跑、`--detach` 后台返回）、`task`（list/show/logs/cancel）、`flow`、`second-collect`、`review`、`report`、`agent`。持久 flag：`--json`、`--no-pager`、`--machine-id`、`--all` 等。

---

## 1. 角色与权限

角色常量（字符串）：`admin`（管理员）、`operator`（操作员）、`reviewer`（审核员）、`viewer`（只读）。

| 能力 | admin | operator | reviewer | viewer |
|---|---|---|---|---|
| 读（nodes/steps/tasks/presets/reports/logs/dashboard/config） | ✅ | ✅ | ✅ | ✅ |
| 跑流程/压测/取消任务（写 steps/tasks） | ✅ | ✅ | ❌ | ❌ |
| 填复核结论（review） | ✅ | ❌ | ✅ | ❌ |
| 管理档位（presets 写） | ✅ | ❌ | ✅ | ❌ |
| 管理账号（users 写） | ✅ | ❌ | ❌ | ❌ |
| 看审计（audit） | ✅ | ❌ | ❌ | ❌ |
| 改系统设置（config PUT） | ✅ | ❌ | ❌ | ❌ |

- 认证：登录发不透明 token（`Authorization: Bearer <token>`）；会话存内存（map，token → {username, role, expiresAt}）。
- 首次启动 seed 一个默认管理员：`admin` / `admin123`（bcrypt 哈希，role=admin）。
- 审计：**只追加、不可删、不可改**；下列动作必须写审计：登录、建/改/删账号、保存/改/删档位、跑任意流程步、取消任务、填复核结论、删节点、删报告、改系统设置。审计字段见 §3。

## 2. 数据模型（新增表，全部时间戳沿用 int64 UnixNano）

在 `internal/server/store.go` 的 `migrate()` 追加：

```sql
CREATE TABLE IF NOT EXISTS users (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  username TEXT NOT NULL UNIQUE,
  password_hash TEXT NOT NULL,
  role TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS audit_log (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  actor TEXT NOT NULL,
  action TEXT NOT NULL,
  target TEXT NOT NULL DEFAULT '',
  machine_id TEXT NOT NULL DEFAULT '',
  detail TEXT NOT NULL DEFAULT '',
  result TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_audit_created ON audit_log(created_at DESC);
CREATE TABLE IF NOT EXISTS delivery_steps (
  machine_id TEXT NOT NULL,
  step TEXT NOT NULL,
  status TEXT NOT NULL,
  detail TEXT NOT NULL DEFAULT '',
  started_at INTEGER,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY(machine_id, step)
);
CREATE TABLE IF NOT EXISTS tasks (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  machine_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  status TEXT NOT NULL,
  remote_id TEXT NOT NULL DEFAULT '',
  log TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_tasks_machine_created ON tasks(machine_id, created_at DESC);
CREATE TABLE IF NOT EXISTS presets (
  name TEXT PRIMARY KEY,
  profile TEXT NOT NULL,
  builtin INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
```

`profile` 列存 `contract.StressProfile` 的 JSON。

## 3. Go 类型 + Store 方法（store-layer 必须一字不差实现）

放 `internal/server/store.go`（类型与 Store 方法）与 `internal/contract/`（跨进程类型）。

### contract（internal/contract）

`beacon.go` 扩展 `NodeReport`，新增可选字段：
```go
Progress *ProgressSummary `json:"progress,omitempty"`
```
新文件 `internal/contract/progress.go`：
```go
type ProgressSummary struct {
    Phase   string `json:"phase"`   // 例如 "delivery" / "stress" / "idle"
    Step    string `json:"step"`    // 当前六步之一或 ""
    Status  string `json:"status"`  // pending|running|success|failed
    Detail  string `json:"detail,omitempty"`
    Percent int    `json:"percent"` // 0-100
}
```

### server 包（internal/server/store.go）

```go
type Role string
const (
    RoleAdmin    Role = "admin"
    RoleOperator Role = "operator"
    RoleReviewer Role = "reviewer"
    RoleViewer   Role = "viewer"
)

type User struct {
    ID           int64     `json:"id"`
    Username     string    `json:"username"`
    PasswordHash string    `json:"-"`
    Role         Role      `json:"role"`
    CreatedAt    time.Time `json:"created_at"`
    UpdatedAt    time.Time `json:"updated_at"`
}

type AuditEntry struct {
    ID        int64     `json:"id"`
    Actor     string    `json:"actor"`
    Action    string    `json:"action"`
    Target    string    `json:"target,omitempty"`
    MachineID string    `json:"machine_id,omitempty"`
    Detail    string    `json:"detail,omitempty"`
    Result    string    `json:"result,omitempty"`
    CreatedAt time.Time `json:"created_at"`
}

type DeliveryStep string
const (
    StepPrecheck      DeliveryStep = "precheck"
    StepCollect       DeliveryStep = "collect"
    StepStressPlan    DeliveryStep = "stress-plan"
    StepStress        DeliveryStep = "stress"
    StepSecondCollect DeliveryStep = "second-collect"
    StepReview        DeliveryStep = "review"
)

type StepStatus string
const (
    StepPending StepStatus = "pending"
    StepRunning StepStatus = "running"
    StepSuccess StepStatus = "success"
    StepFailed  StepStatus = "failed"
    StepReview  StepStatus = "review" // 仅 review 步：待人工复核
)

type DeliveryStepState struct {
    MachineID string       `json:"machine_id"`
    Step      DeliveryStep `json:"step"`
    Status    StepStatus   `json:"status"`
    Detail    string       `json:"detail,omitempty"`
    StartedAt *time.Time   `json:"started_at,omitempty"`
    UpdatedAt time.Time    `json:"updated_at"`
}

type TaskStatus string
const (
    TaskPending  TaskStatus = "pending"
    TaskRunning  TaskStatus = "running"
    TaskSuccess  TaskStatus = "success"
    TaskFailed   TaskStatus = "failed"
    TaskCanceled TaskStatus = "canceled"
)

type Task struct {
    ID        int64      `json:"id"`
    MachineID string     `json:"machine_id"`
    Kind      string     `json:"kind"` // precheck|collect|stress|second-collect|report
    Status    TaskStatus `json:"status"`
    RemoteID  string     `json:"remote_id,omitempty"`
    Log       string     `json:"log,omitempty"`
    CreatedAt time.Time  `json:"created_at"`
    UpdatedAt time.Time  `json:"updated_at"`
}

type StressPreset struct {
    Name      string                `json:"name"`
    Profile   contract.StressProfile `json:"profile"`
    Builtin   bool                  `json:"builtin"`
    CreatedAt time.Time             `json:"created_at"`
    UpdatedAt time.Time             `json:"updated_at"`
}
```

Store 方法签名（一字不差）：
```go
// users
func (s *Store) CreateUser(username, passwordHash string, role Role) (User, error)
func (s *Store) ListUsers() ([]User, error)
func (s *Store) GetUserByUsername(username string) (User, error)      // 不存在返回 ErrNotFound
func (s *Store) GetUser(id int64) (User, error)                       // 不存在返回 ErrNotFound
func (s *Store) UpdateUser(id int64, passwordHash *string, role *Role) (User, error)
func (s *Store) DeleteUser(id int64) error

// audit（只追加）
func (s *Store) AppendAudit(e AuditEntry) (AuditEntry, error)
func (s *Store) ListAudit(limit int, actor, action string) ([]AuditEntry, error)

// delivery steps
func (s *Store) UpsertStep(state DeliveryStepState) error
func (s *Store) GetStep(machineID string, step DeliveryStep) (DeliveryStepState, error)
func (s *Store) ListSteps(machineID string) ([]DeliveryStepState, error)

// tasks
func (s *Store) CreateTask(t Task) (Task, error)
func (s *Store) GetTask(id int64) (Task, error)
func (s *Store) UpdateTask(t Task) error
func (s *Store) ListTasks(machineID string, limit int) ([]Task, error)

// presets
func (s *Store) UpsertPreset(p StressPreset) error
func (s *Store) GetPreset(name string) (StressPreset, error)   // 不存在返回 ErrNotFound
func (s *Store) ListPresets() ([]StressPreset, error)
func (s *Store) DeletePreset(name string) error
```

内置三档 preset（seed 时若 presets 表为空则写入，builtin=true，不可删）：
- `burn-30m`：`{Name:"gpuburn", Duration:1800}` 单工具。
- `full-delivery`：gpuburn(1800) + nvbandwidth + dcgm(level 4) + nccl-test + fieldiag（除 gpuburn 外 Duration=0）。
- `burn-24h`：`{Name:"gpuburn", Duration:86400}` 单工具。

## 4. HTTP API（backend-http 严格实现；响应统一 `writeJSON`/`writeErr`）

认证端点：
- `POST /api/v1/auth/login` body `{username,password}` → `{token, username, role}`
- `POST /api/v1/auth/logout`（需认证）→ `{ok:true}`
- `GET /api/v1/auth/me`（需认证）→ `{username, role}`

账号（admin）：
- `GET /api/v1/users` → `{users:[{id,username,role,created_at}]}`
- `POST /api/v1/users` body `{username,password,role}` → `{user}`
- `PUT /api/v1/users/:id` body `{role?, password?}` → `{user}`
- `DELETE /api/v1/users/:id` → `{ok:true}`

档位（读：任意认证；写：admin/reviewer）：
- `GET /api/v1/presets` → `{presets:[{name,profile,builtin,created_at,updated_at}]}`
- `POST /api/v1/presets` body `{name, profile}` → `{preset}`
- `PUT /api/v1/presets/:name` body `{profile}` → `{preset}`
- `DELETE /api/v1/presets/:name` → `{ok:true}`（builtin 拒绝 400）

交付流程（读：任意认证；写：admin/operator；review 写：admin/reviewer）：
- `GET /api/v1/nodes/:id/steps` → `{steps:[DeliveryStepState...]}`（缺的步按 pending 补齐返回）
- `POST /api/v1/nodes/:id/steps/:step/run`（step ∈ precheck|collect|stress|second-collect|report）→ `{task:Task}`；`stress` 步 body 可带 `{preset:"<name>"}`，缺失用 `burn-30m`。机器须已登记 SSH 凭据，否则 400。
- `POST /api/v1/nodes/:id/review` body `{conclusion:"pass"|"fail", note?}` → 更新 review 步状态（pass→success，fail→failed），写审计。
- `GET /api/v1/tasks/:id` → `{task}`
- `POST /api/v1/tasks/:id/cancel` → `{task}`
- `GET /api/v1/tasks?machine_id=&limit=` → `{tasks:[...]}`

审计（admin）：
- `GET /api/v1/audit?limit=&actor=&action=` → `{entries:[AuditEntry...]}`

权限改造：所有现有端点（`/api/v1/nodes`、`/exec`、`/reports`、`/dashboard`、`/logs`、`/config`、`/health`）一律要求认证；`/config` PUT 仅 admin；`/nodes/:id/credentials`、`DELETE /nodes/:id`、`DELETE /reports/:id` 仅 admin/operator。`/health` 可免认证（探活）。

## 5. SSH 机器可调用白名单（remote.go，安全红线）

服务端**只能**通过固定模板拼装命令，所有命令强制带 `--json --no-pager`，用 `SSHConn.Exec` 直接执行（不引入任何用户自由文本进入命令行）：

| 动作 | 模板 |
|---|---|
| precheck | `aisuan precheck --json --no-pager` |
| collect | `aisuan collect --all --json --no-pager` |
| second-collect | `aisuan second-collect --json --no-pager` |
| stress（后台启动） | `aisuan gpu stress --plan <planPath> --detach --json --no-pager`（planPath 由服务端生成上传） |
| report | `aisuan report --json --no-pager` |
| task 状态 | `aisuan task show <id> --json --no-pager` |
| task 取消 | `aisuan task cancel <id> --json --no-pager` |

禁止：`stress-prep`、`review`、`presets add/remove`、`tui`、`flow`，以及任何非白名单命令。`<id>` 只能是 `strconv` 后的整数，`<planPath>` 只能是服务端生成并校验过的绝对路径。

任务编排（tasks.go）：后台长任务 = 通过 SSH 在机器上 `--detach` 启动（stress 用 `gpu stress --plan ... --detach`，precheck/collect 等若 CLI 无 `--detach` 则由服务端 goroutine 持有 SSH 会话等待完成并把结果写回 Task）。服务端持 goroutine 轮询 `aisuan task show` 更新 Task.status/log；取消走 `aisuan task cancel`。服务端重启不丢任务状态（状态在 DB，重启后对 TaskRunning 的任务重新轮询）。

## 6. 心跳进度摘要（node-agent 实现）

`internal/cli/agent_cmd.go` 的心跳 `NodeReport` 增加 `Progress`（类型 `contract.ProgressSummary`），从本地运行时状态派生：优先读 `internal/cli/runtime.go`/flow/task 的当前状态；第一版最低要求——无正在运行任务时发 `{Phase:"idle", Status:"pending", Percent:0}`，有任务时发 `{Phase:"stress", Step:"stress", Status:"running", Percent:0}` 或从 task 状态映射。保持向后兼容：老服务端忽略该字段。

## 7. 前端（web/src）

新增路由（沿用 hash history，AdminLayout 下 children）：
- `login`（独立页，不套 AdminLayout）
- `nodes/:id/delivery`（单台机器交付流程六步 + 每步操作按钮 + 日志/结果 + review 结论）
- `presets`（档位管理）
- `tasks`（任务/日志列表 + 取消）
- `audit`（审计，仅 admin）
- `users`（账号管理，仅 admin）

改造：
- `web/src/api/request.ts`：请求自动带 `Authorization: Bearer <token>`（token 存 Pinia app store / localStorage）；401 跳登录。
- `web/src/router/index.ts`：加路由守卫（未登录跳 /login）；侧栏按角色过滤菜单项（`web/src/components/AppSidebar.vue`、`web/src/stores/app.ts`）。
- 复用现有组件风格（`PageHeader`、`StatCard`、`Element Plus`、`web/src/styles/tokens.css`）。
- 类型全部加进 `web/src/types/api.ts`。

## 8. 写作用域所有权（禁止跨域写）

| Agent | 独占文件 |
|---|---|
| store-layer | `internal/server/store.go`、`internal/server/store_test.go`、`internal/contract/beacon.go`、`internal/contract/progress.go`、`internal/contract/*_test.go` |
| backend-http | `internal/gfserver/auth.go`、`audit.go`、`delivery.go`、`tasks.go`、`presets.go`、`remote.go`（新建）+ 编辑 `internal/gfserver/server.go` + 对应 `internal/gfserver/*_test.go` |
| frontend | `web/src/**`（全部） |
| node-agent | `internal/cli/agent_cmd.go`、`internal/cli/agent_cmd_test.go` |

## 9. 验收（各自 agent 跑通再交）

- store-layer / backend-http / node-agent：`cd /root/cli-aisuan && go build ./... && go test ./internal/server ./internal/gfserver ./internal/cli ./internal/contract`
- frontend：`cd /root/cli-aisuan/web && npm run type-check && npm run build`（构建产物落地 `internal/gfserver/dist`）
- 集成（coordinator）：`go build ./... && go test ./...`、`make web-build`、`go run ./cmd/aisuan-gf --seed --listen :8080` 手动点一遍流程录屏/截图。
