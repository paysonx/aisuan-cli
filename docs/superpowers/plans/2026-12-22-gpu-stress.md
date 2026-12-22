# GPU 压测任务框架与工具适配实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在 `aisuan` 中实现统一 GPU 压测任务框架（systemd 后台任务、状态文件、互斥锁、自动创建目录/日志、持久模式、取消/超时/中断识别、实时跟随日志）以及 `gpuburn`、`nvbandwidth`、`dcgm`、`nccl-test`、`fieldiag` 五个工具适配器与 `aisuan gpu stress <工具>`、`aisuan task list|show|logs|cancel` 命令。

**Architecture:** 新增两个包并接入现有 CLI。`internal/task` 只依赖 `internal/contract` 与标准库，负责任务模型、状态存储/锁、systemd 与进程执行接口、任务管理器和 worker；`internal/stress` 依赖 `internal/task`，负责配置/工具解析、GPU ID 与架构预检、持久模式、5 个适配器、minimal 摘要解析与 gpuburn 进度采样；`internal/cli` 依赖二者，用可注入的 `runtime` 组装命令并实现隐藏的 `task __worker`。依赖方向保持 `cli → stress → task → contract`，无环。真实 systemd/进程执行通过接口注入，单元测试只用假实现和临时目录。

**Tech Stack:** Go 1.27.5、Cobra v1.10.2/pflag v1.0.9（已有依赖，不新增）、标准库（`os/exec`、`syscall`、`crypto/rand`、`encoding/json`、`time`、`regexp`）、systemd-run/systemctl、NVIDIA 工具文本输出。

**Spec:** `docs/superpowers/specs/2026-12-19-gpu-stress-design.md`（commit `77c7bf5`，以该文档为唯一事实来源）。

## Global Constraints

- Go 1.27.5，模块名 `aisuan`；**不新增第三方依赖**（只保留 cobra/pflag，UUID v4 用 `crypto/rand` 实现）。如必须下载依赖，设置 `GOPROXY=https://goproxy.cn,direct`。
- 不修改既有采集器和查询命令行为（`aisuan --cpu`/`--all`/`gpu <section>` 等）；`check-tools` 不加入压测工具。
- 本次不做 ECC/Remapped 基线、`review`、`report`、`tui`、`agent`、多节点、磁盘/网络压测、baseline 字段。
- `--mock` 对 `gpu stress` 与 `task` 命令必须报错退出 1；不创建假任务。
- 所有错误/帮助文本用中文；JSON key 用英文 snake_case。退出码：`gpu stress` 参数错误/预检失败/工具缺失/锁冲突/启动失败为 1；默认跟随模式任务 `completed` 返回 0，其余终态返回 1；`--detach`/`--json` 启动成功返回 0；`task list/show/logs` 成功 0、错误 1；`task cancel` 不可取消返回 1。
- 固定路径与默认值（来自 spec，不得漂移）：状态根 `/var/lib/aisuan`；`/var/lib/aisuan/state/.lock`、`state/task-<uuid>.json`、`evidence/task-<uuid>/run.log`；配置默认 `/etc/aisuan/config.json`；默认工具路径：gpu_burn `/opt/aisuan/tools/gpu-burn/gpu_burn`、nvbandwidth `/opt/aisuan/tools/nvbandwidth/nvbandwidth`、dcgmi `/usr/bin/dcgmi`、all_reduce_perf `/opt/aisuan/tools/nccl-tests/build/all_reduce_perf`、fieldiag `/opt/aisuan/tools/fieldiag/629-24287-XXXX-FLD-40946/fieldiag.sh`；nvidia-smi 通过 PATH。不得把 gpuburn/fieldiag 的 cwd 写死为默认目录，cwd 跟随解析到的工具路径所在目录。
- 文件与目录自动创建：state/evidence 目录 0755；`.lock` `O_CREATE|O_RDWR` 0600 后 `flock(LOCK_EX)`，只在临界区持有；状态文件临时文件 + rename 原子替换；`run.log` `O_CREATE|O_APPEND` 0644 并实时 flush；`task list` 在 state 不存在时创建后返回空列表；已知任务的 show/logs 确保证据目录与空 run.log 存在；任一创建失败明确报错退出 1，不自动提权。
- 任务 JSON 必须包含字段：`id,type,params,status,started_at,finished_at,exit_code,tool,tool_version,command,log_path,evidence_path,error,summary`；创建即 `running`；`summary` 为空对象 `{}` 而非 null；`tool_version` 取不到留空字符串。
- 日志是纯文本：任务头（任务 ID、工具说明、原始命令、工作目录、开始时间）+ 持久模式记录（命令、输出、退出码/验证结果）+ 工具输出；除 gpuburn 的进度采样外，stdout/stderr 原样完整、实时写入，不做 JSON 包装或截断；nvbandwidth/dcgm 不传 `--format`/`-j`。
- gpuburn 支持架构唯一来源是 Go 常量表（sm_89/90/100/103/120 及代表型号），`aisuan gpu stress gpuburn --help` 和预检失败错误信息由该表生成；仅 gpuburn 需要架构预检，fieldiag 需要 Hopper sm_90×8 与可执行位预检。
- 单元测试不依赖真实 systemd/GPU；通过注入假 `Systemd`/`Executor`、临时目录和 `testdata/` fixture 验证；每个任务先写失败测试并运行确认失败，再实现并运行至通过后提交。
- 每个任务提交前运行该包测试；全部完成后运行 `go test ./...`、`go vet ./...`、`go build ./...` 与 `git diff --check`。

## Review Focus

1. **并发启动与目录/锁缺失**：两个并发启动只能成功一个；state/evidence/`.lock`/run.log 缺失时必须自动创建；start 的 systemd 启动失败必须删除刚写的状态文件不留僵尸 running；已有 running 但 unit 不活跃必须转 interrupted 后允许新任务。→ Task 1、Task 3 加并发/缺失路径/启动失败清理测试。
2. **worker 终态竞态与进程组终止**：取消后 worker 结束不得覆盖 `canceled`；`--timeout` 必须杀整个进程组并标 `timeout`；持久模式开启失败/验证非 Enabled 必须 failed+error；摘要解析失败不得改变终态；工具运行中日志内容必须已可读。→ Task 2、Task 4 加这些测试（假 Executor + 真后台 sleep/sh 进程组测试）。
3. **CLI 参数与配置边界**：`-d`/`-tc` 单横线形式必须工作（pflag 默认只识别 `--` 长选项）；`-d -tc` 任意组合、省略秒数、非法秒数/级别/`--gpu-ids`（负数/重复/空段/非数字）、`--mock` 报错、未知参数退出 1；显式 `--config` 不存在/坏 JSON 报错，默认配置缺失忽略，配置覆盖 gpu_burn/fieldiag 路径时 cwd 跟随。→ Task 5、Task 6、Task 9、Task 11 加测试。
4. **平台/架构预检与输出解析**：gpuburn compute_cap `9.0→sm_90`、`10.3→sm_103`、`12.0→sm_120`，`sm_80`/`sm_121` 报错并列出支持型号；假 nvidia-smi 失败/空输出对 nccl `-g` 探测的报错与 `--gpu-ids` 计数；fieldiag 缺执行位/缺 partnerdiag/GPU 数≠8/非 sm_90 报错；nvbandwidth 的 Waived/无数据/2 GPU 矩阵解析，多引擎 CE/SM/TMA 不合并。→ Task 5、Task 6、Task 7、Task 8、Task 9 加边界测试。
5. **gpuburn 进度采样与原始日志保真**：任意 chunk 切分下的 `\r` 进度流按 0/25/50/75/100% 各写一条；百分比跨阈值不丢点；正常 EOF 且未出现 100.0% 时把最后一条未写出实际进度行作为 100 点；提前退出/非零退出/取消/超时不补造 100 点；非进度输出与其它工具原始输出逐字节保留；任务头含工具说明与原始命令；日志实时可读。→ Task 4、Task 6、Task 7 加测试。

---

### Task 1: 任务模型、存储、互斥锁与自动创建

**Files:**
- Create: `internal/task/task.go`
- Create: `internal/task/store.go`
- Test: `internal/task/task_test.go`
- Test: `internal/task/store_test.go`

**Interfaces:**
- Consumes: `aisuan/internal/contract`（`TaskStatus`、`CanTransition`）。
- Produces:
  - `type Params map[string]any`
  - `type Task struct { ID string `json:"id"`; Type string `json:"type"`; Params Params `json:"params"`; Status contract.TaskStatus `json:"status"`; StartedAt time.Time `json:"started_at"`; FinishedAt *time.Time `json:"finished_at"`; ExitCode *int `json:"exit_code"`; Tool string `json:"tool"`; ToolVersion string `json:"tool_version"`; Command []string `json:"command"`; LogPath string `json:"log_path"`; EvidencePath string `json:"evidence_path"`; Error string `json:"error"`; Summary map[string]any `json:"summary"` }`
  - `func NewID() (string, error)`（`crypto/rand` 生成 UUID v4，返回 `task-<uuid>`）
  - `func NormalizeID(id string) (string, error)`（接受 `task-<uuid>` 或 `<uuid>`；校验 UUID 格式，拒绝路径分隔符等非法值，返回规范 `task-<uuid>`）
  - `func UnitName(id string) string`（`aisuan-task-<uuid>`）
  - `type Store struct { ... }`；`func NewStore(root string) *Store`；`func DefaultStore() *Store`（root `/var/lib/aisuan`）
  - `func (s *Store) StateDir() string`、`EvidenceDir() string`、`LockPath() string`、`TaskPath(id string) string`、`EvidencePath(id string) string`、`LogPath(id string) string`
  - `func (s *Store) Ensure() error`、`Save(t *Task) error`、`Load(id string) (*Task, error)`、`List() ([]*Task, error)`（按 StartedAt 倒序）、`Delete(id string) error`、`EnsureEvidence(id string) error`（创建证据目录并确保 run.log 存在）、`ReadLog(id string) (string, error)`、`AppendLog(id string, p []byte) error`
  - `func (s *Store) WithLock(fn func() error) error`（打开/创建 `.lock`，flock LOCK_EX，执行 fn，释放并关闭）
- Store 方法不自行加锁，由调用方 `WithLock` 包住写操作；`Ensure` 可重复调用；`Load` 返回 `os.ErrNotExist` 包装错误用于区分不存在与损坏。

- [ ] **Step 1: 写失败测试** `task_test.go`/`store_test.go`：
  - `NewID` 格式匹配 `^task-[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`；`NormalizeID("task-"+uuid)` 与 `NormalizeID(uuid)` 都返回同一规范 ID；`NormalizeID("../x")`/`NormalizeID("bad")` 报错。
  - `UnitName("task-<uuid>")=="aisuan-task-<uuid>"`。
  - 在 `t.TempDir()` 的 Store 上：初始 state/evidence 不存在，`List()` 返回空切片且自动创建 state/evidence；`WithLock` 创建 `.lock`（权限 0600，存在）；`Save` 原子写入后文件存在且内容可 `Load`；`Load` 不存在任务报错；`EnsureEvidence(id)` 创建目录与空 `run.log`；`AppendLog` 追加内容且 `ReadLog` 读回；`List` 多个任务按 StartedAt 倒序；`Delete` 后 `Load` 报不存在。
  - 锁互斥：goroutine 1 持锁执行 fn 时阻塞；goroutine 2 内 `WithLock` 不进入 fn，释放后才进入（用 channel 控制，不用 sleep 赌时序）。
  - 权限/写入失败：把 Store root 指向普通文件路径时 `Ensure`/`Save` 返回明确错误。
- [ ] **Step 2: 运行测试确认失败** `go test ./internal/task/ -v`，预期编译失败/测试失败。
- [ ] **Step 3: 实现** 写 `task.go`（Task、Params、NewID、NormalizeID、UnitName）与 `store.go`（路径、MkdirAll、临时文件+rename Save、JSON 编解码、flock、EnsureEvidence、ReadLog/AppendLog）。Save 前确保 state/evidence 目录存在并拒绝 nil/非法字段；Save 使用同目录临时文件 `os.CreateTemp(s.StateDir(), ".task-*.tmp")` 后 `os.Rename`，失败清理临时文件。
- [ ] **Step 4: 运行测试确认通过** `go test ./internal/task/ -v`（若此时包内尚无其他文件，应只跑本任务测试；后续任务会追加）。
- [ ] **Step 5: 提交** `git add internal/task/task.go internal/task/store.go internal/task/task_test.go internal/task/store_test.go && git commit -m "add task model, atomic store, lock and auto-created directories"`

---

### Task 2: systemd 控制接口与进程执行器

**Files:**
- Create: `internal/task/systemd.go`
- Create: `internal/task/exec.go`
- Test: `internal/task/systemd_test.go`
- Test: `internal/task/exec_test.go`

**Interfaces:**
- Consumes: 标准库 `os/exec`、`syscall`、`context`。
- Produces:
  - `type Systemd interface { Start(unit, executable, taskID string) error; Stop(unit string) error; Active(unit string) (bool, error) }`
  - `type ExecSystemd struct{}`；`func NewSystemd() Systemd`；`ExecSystemd.Start` 执行 `systemd-run --unit=<unit> --collect --quiet -- <executable> task __worker <taskID>`；`Stop` 执行 `systemctl stop <unit>`；`Active` 执行 `systemctl is-active <unit>`，stdout trim 为 `active` 或 `activating` 返回 true，非零 exit（inactive/unknown）返回 false,nil，无法启动 systemctl 返回错误。
  - `type Executor interface { Run(ctx context.Context, command []string, cwd string, env []string) (stdout string, exitCode int, err error); Execute(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (exitCode int, err error) }`
  - `type ExecExecutor struct{}`；`func NewExecutor() Executor`；`Run` 用 `CombinedOutput` 语义返回合并输出、exit code，进程启动失败 `exitCode=-1`；`Execute` 设置 cwd/env/stdout/stderr 流式执行，非零退出返回 `(exitCode, nil)`，启动失败返回 `(-1, err)`；ctx 取消/超时时杀整个进程组（`SysProcAttr{Setpgid:true}` + `syscall.Kill(-pid, syscall.SIGKILL)`）并返回 ctx 错误。
- [ ] **Step 1: 写失败测试**：
  - `TestExecRun`：`sh -c 'echo hello; echo err >&2; exit 3'` 返回输出含 hello/err、exitCode 3、err 为 nil；不存在的命令返回 exitCode -1、err 非 nil。
  - `TestExecExecuteStreams`：`sh -c 'echo line1; sleep 0.05; echo line2'` 用共享 buffer 作为 stdout，断言两次写入/最终含两行；`sh -c 'exit 7'` 返回 exitCode 7、err nil。
  - `TestExecExecuteTimeoutKillsGroup`：ctx 100ms，命令 `sh -c 'sleep 5 & wait'`，Execute 在 <2s 返回且 err 为 ctx 错误；子进程不应残留（使用 `sh -c 'echo $$ > pidfile; sleep 5'` 后检查进程不存在，或至少 ctx 错误返回）。
  - `TestSystemdCommandConstruction`：把 `runCommand`/`activeOutput` 作为 `ExecSystemd` 的可注入函数字段或辅助函数，断言 Start 参数序列为 `systemd-run --unit=aisuan-task-x --collect --quiet -- /path/aisuan task __worker task-x`；Stop 为 `systemctl stop aisuan-task-x`；Active 对 `active`/`activating` 返回 true，对 `inactive`/`unknown` 返回 false,nil。
  - `TestParseActiveStatus`（若抽出纯函数）边界：空输出/带换行/大小写 trim。
- [ ] **Step 2: 运行测试确认失败** `go test ./internal/task/ -run 'TestExec|TestSystemd|TestParseActive' -v`。
- [ ] **Step 3: 实现** 写 `systemd.go` 与 `exec.go`；`ExecExecutor` 使用 `exec.CommandContext`，特别注意 `Execute` 在 `cmd.Start()` 后于 goroutine 等待 `ctx.Done()` 并杀进程组，避免 `CommandContext` 只杀主进程。
- [ ] **Step 4: 运行测试确认通过** `go test ./internal/task/ -run 'TestExec|TestSystemd|TestParseActive' -v`。
- [ ] **Step 5: 提交** `git add internal/task/systemd.go internal/task/exec.go internal/task/systemd_test.go internal/task/exec_test.go && git commit -m "add systemd control and process group executor"`

---

### Task 3: Manager 生命周期（启动仲裁、取消、中断识别、查询、日志）

**Files:**
- Create: `internal/task/manager.go`
- Test: `internal/task/manager_test.go`

**Interfaces:**
- Consumes: Task 1 的 `Store`/`Task`/`NewID`/`UnitName`、Task 2 的 `Systemd`、`contract.CanTransition`。
- Produces:
  - `type StartSpec struct { Type string; Params Params; Command []string; Tool string; ToolVersion string }`
  - `type Manager struct { Store *Store; Systemd Systemd; Executable func() (string, error); Now func() time.Time; NewID func() (string, error) }`
  - `func NewManager(store *Store, systemd Systemd) *Manager`（默认 Executable=os.Executable、Now=time.Now、NewID=NewID）
  - `func (m *Manager) Start(ctx context.Context, spec StartSpec) (*Task, error)`
  - `func (m *Manager) List(ctx context.Context) ([]*Task, error)`
  - `func (m *Manager) Show(ctx context.Context, id string) (*Task, error)`
  - `func (m *Manager) Cancel(ctx context.Context, id string) (*Task, error)`
  - `func (m *Manager) Logs(ctx context.Context, id string) (string, error)`
  - `func (m *Manager) Refresh(ctx context.Context, t *Task) (*Task, error)`（导出给 CLI 跟随日志使用；对 running 任务检查 unit，不活跃则转 interrupted 并保存）
- 行为要求：每个公开方法先 `m.Store.Ensure()` 确保 state/evidence 目录存在；`Start` 在锁内先对全部 running 任务做核对（unit 不活跃→`interrupted`，写 `finished_at` 与非空 `error`）；仍有 running 则返回 `已有压测任务在运行: <id>`；生成 ID、创建证据目录与空日志、保存状态 `running`、调用 `Systemd.Start(UnitName(id), executable, id)`；启动失败删除状态文件并返回错误。`Show/List/Cancel` 先 Refresh 相关 running 任务；`Cancel` 仅 running，调用 `Systemd.Stop(UnitName(id))` 后置 `canceled`+finished_at；`Logs` 对已知任务 `EnsureEvidence`，未知 ID 返回错误；所有状态迁移用 `contract.CanTransition` 校验。
- [ ] **Step 1: 写失败测试**（在 `manager_test.go` 内定义 `fakeSystemd` 记录 Start/Stop 调用、`active map[string]bool`、可注入错误；`fakeExecutor` 按需实现 Executor）：
  - `Start` 成功：返回 task `status=running`、`id` 合法、`started_at` 非零、`params/command/tool` 保留、`summary` 空 map、state 文件与 `evidence/task-<id>/run.log` 存在、systemd Start 收到 `(aisuan-task-<uuid>, executable, taskID)`。
  - 已有 running 且 unit active：再次 Start 返回错误含已有任务 ID，未创建第二个状态文件；fakeSystemd 未收到第二次 Start。
  - 已有 running 但 unit inactive：Start 将其标 `interrupted`（finished_at 非空、error 非空）并成功创建新任务；不自动重跑旧任务。
  - 启动失败：fakeSystemd.Start 返回错误时，本次 state 文件被清理（`Load` 报错），返回错误；后续可成功启动。
  - `Cancel`：running → `canceled` + finished_at，调用 Stop；对 completed 任务返回错误且状态不变；对不存在 ID 返回错误。
  - 中断识别：直接写入 status=running 的状态文件且 fakeSystemd.Active=false，`Show`/`List`/`Logs` 将其转 `interrupted` 并保存；unit Active=true 的 running 保持 running。
  - `Logs`：已知任务自动创建缺失的 evidence 目录和空 run.log 并返回空字符串；写入内容后返回原文；未知 ID 报错。
  - 并发 `Start`：两个 goroutine 同时 Start（fakeSystemd 用锁/计数），恰好一个成功一个失败，只有一个 state 文件为 running；第二个错误含已有 ID。
- [ ] **Step 2: 运行测试确认失败** `go test ./internal/task/ -run 'TestManager' -v`。
- [ ] **Step 3: 实现** 写 `manager.go`：`Start` 全程持锁（先核对全部 running，再生成/save/start，失败 Delete）；`Refresh` 持锁 re-read 后调用 `Systemd.Active`，不活跃则 `contract.CanTransition(running, interrupted)` 后更新；`List` 锁内读取并逐一 refresh；注意 `List`/`Show` 在 systemd 返回错误时向上返回错误。
- [ ] **Step 4: 运行测试确认通过** `go test ./internal/task/ -run 'TestManager' -v`。
- [ ] **Step 5: 提交** `git add internal/task/manager.go internal/task/manager_test.go && git commit -m "add task manager lifecycle, locking and interruption detection"`

---

### Task 4: 适配器接口、Worker 执行与实时日志

**Files:**
- Create: `internal/task/adapter.go`
- Create: `internal/task/worker.go`
- Test: `internal/task/worker_test.go`

**Interfaces:**
- Consumes: Task 1 的 `Store`/`Task`/`Params`、Task 2 的 `Executor`、`contract` 状态迁移。
- Produces（`adapter.go`）:
  - `type BuildInput struct { Tools map[string]string; Params Params; GPUIds []int; Executor Executor }`
  - `type BuildResult struct { Command []string; Tool string; ToolVersion string }`
  - `type Adapter interface { Type() string; Description() string; RequiredTools() []string; Validate(params Params) error; Build(ctx context.Context, in BuildInput) (BuildResult, error); Env(t *Task) []string; PreRun(ctx context.Context, exec Executor, t *Task, log io.Writer) error; WorkDir(toolPath string) string; WrapStdout(dst io.Writer) io.Writer; ParseSummary(output string) map[string]any }`
  - `type streamCloser interface { Close(normal bool) error }`
- Produces（`worker.go`）:
  - `type Worker struct { Store *Store; Adapters map[string]Adapter; Exec Executor; Now func() time.Time }`
  - `func NewWorker(store *Store, adapters map[string]Adapter, exec Executor) *Worker`
  - `func (w *Worker) Run(ctx context.Context, id string) error`
- Worker 行为（严格按 spec）：
  1. `Load(id)`；状态非 running（终态，如已 canceled）直接返回 nil；找不到 adapter 返回错误。
  2. `EnsureEvidence(id)`；以 `O_CREATE|O_APPEND|O_WRONLY, 0644` 打开 `LogPath(id)`；写纯文本任务头：`===== aisuan task =====`、`任务 ID: <id>`、`工具: <type> - <Description()>`、`原始命令: <strings.Join(t.Command, " ")>`、`工作目录: <adapter.WorkDir(t.Tool) 或 ->`、`开始时间: <RFC3339>`、`========================`。
  3. 调 `adapter.PreRun(ctx, w.Exec, t, logFile)`；出错则以 failed + error（含持久模式失败信息）+ finished_at 收尾（不执行工具），并写日志（若 PreRun 未写则 worker 补写错误行）。
  4. 记录日志当前尾部偏移量（工具输出起点），用于摘要解析；若 `params["timeout_min"]`（兼容 int/int64/float64）> 0 则用 `context.WithTimeout`。
  5. `stdout := adapter.WrapStdout(logFile)`（为 nil 时用 logFile）；`exitCode, err := w.Exec.Execute(ctx, t.Command, adapter.WorkDir(t.Tool), append(os.Environ(), adapter.Env(t)...), stdout, logFile)`；若 stdout 实现 `streamCloser`，用 `normal := err==nil && exitCode==0 && ctx.Err()==nil` 调 `Close(normal)`。
  6. 终态判定：若 `ctx.Err()==context.DeadlineExceeded` → `timeout`（error 含超时）；否则 `err != nil` → `failed`（error 含 err）；否则 exitCode 0→`completed`，非 0→`failed`。任何情况都读取 run.log 从工具输出起点到结尾的文本，调 `adapter.ParseSummary`，非空则写入 summary；解析失败/panic-safe 不影响终态（忽略 nil/空）。
  7. 获取 Store 锁重新 Load：仅当当前状态仍为 running 时才写入终态、`finished_at`、`exit_code`（指针）、`error`、`summary` 并 Save；若已被取消等则保持原状态不覆盖（但仍可写日志结束）。
- [ ] **Step 1: 写失败测试** `worker_test.go`（使用 fake adapter：`fakeAdapter` 实现全部接口，可配置 PreRun 返回错误、WrapStdout 返回值、ParseSummary 返回值/是否 panic；fakeExecutor 可写入给定输出并返回 exitCode）：
  - 任务头：worker 运行后 run.log 含任务 ID、`工具: fake - 测试工具`、`原始命令:`、`工作目录:`、`开始时间:`，且 PreRun 输出与工具输出按顺序追加。
  - 终态映射：exitCode 0→completed=0；exitCode 2→failed=2 且 error 为空或含失败信息；fakeExecutor 返回 err→failed 且 error 含 err；timeout_min 极小/ctx 超时→timeout。
  - 持久模式失败：fakeAdapter.PreRun 返回 error → failed，error 含该错误，run.log 有日志，工具 Execute 未被调用。
  - 摘要：fakeAdapter.ParseSummary 返回 map → 写入 task.Summary；返回 nil → summary 为空 map 且不影响 completed；ParseSummary 只收到工具输出片段（用 header 中不存在的标记断言传入字符串不含任务头行）。
  - 终态保护：在 worker 完成前另一 goroutine/准备阶段把状态文件改为 canceled；worker 结束后仍为 canceled（finish 重读检查），日志已写。
  - 实时日志：fakeExecutor 的 Execute 回调中读取 run.log 断言已包含刚写入的输出（证明边运行边写/flush），而不是等结束。
  - 适配器 WrapStdout 的 streamCloser：断言正常结束时收到 `Close(true)`，非零退出/超时收到 `Close(false)`。
  - 已终态任务：worker 读取 canceled 任务直接返回，不修改日志/状态。
- [ ] **Step 2: 运行测试确认失败** `go test ./internal/task/ -run 'TestWorker' -v`。
- [ ] **Step 3: 实现** `adapter.go` 与 `worker.go`；时间使用 `w.Now`（nil 时 time.Now）；超时参数解析辅助函数处理 JSON 数字；worker 日志写入使用 `logFile.Sync()`/`Sync` 可省略但每写入后立即 `Write`（os.File 无缓冲，实时可见）；摘要读取使用 `os.ReadFile` 并切片 `[startOffset:]`（偏移超出文件长度时用空串）。
- [ ] **Step 4: 运行测试确认通过** `go test ./internal/task/ -run 'TestWorker' -v`。
- [ ] **Step 5: 提交** `git add internal/task/adapter.go internal/task/worker.go internal/task/worker_test.go && git commit -m "add adapter interface and streaming worker with state protection"`

---

### Task 5: stress 基础：配置、工具解析、GPU ID、持久模式与架构表

**Files:**
- Create: `internal/stress/config.go`
- Create: `internal/stress/tools.go`
- Create: `internal/stress/gpuids.go`
- Create: `internal/stress/persistence.go`
- Create: `internal/stress/arch.go`
- Test: `internal/stress/config_test.go`
- Test: `internal/stress/tools_test.go`
- Test: `internal/stress/gpuids_test.go`
- Test: `internal/stress/persistence_test.go`
- Test: `internal/stress/arch_test.go`

**Interfaces:**
- Consumes: `internal/task`（`Executor`、`Task`、`Params`）。
- Produces:
  - `const DefaultConfigPath = "/etc/aisuan/config.json"`
  - `type Config struct { Tools map[string]string `json:"tools"` }`
  - `func LoadConfig(path string, explicit bool) (Config, error)`：读 JSON；explicit 且文件不存在→错误；explicit 且 JSON 格式错误→错误；非 explicit 且文件不存在→返回空 Config+nil；非 explicit 但文件存在且 JSON 错误→返回错误。
  - `func DefaultToolPaths() map[string]string`（gpu_burn/nvbandwidth/dcgmi/all_reduce_perf/fieldiag 的固定路径，不含 nvidia-smi）
  - `type ToolResolver struct { Config Config; Stat func(string) (os.FileInfo, error); LookPath func(string) (string, error) }`；`func NewToolResolver(cfg Config) ToolResolver`（默认 os.Stat/exec.LookPath）；`func (r ToolResolver) Resolve(required []string) (map[string]string, error)`：对每个必需工具按 配置 `tools[name]`（非空时若 Stat 不存在/不可执行则报错，不静默回退）→ 固定默认路径（Stat 存在且可执行才用）→ LookPath；缺失时聚合返回一次性列出所有缺失工具名的错误。
  - `func ParseGPUIDs(s string) ([]int, error)`：空串→nil；按逗号分割、trim；空段/非数字/负数/重复报错。
  - `func GPUIdsFromTask(t *task.Task) []int`：从 `t.Params["gpu_ids"]` 解析，兼容 `[]int`、`[]any`（JSON 解码为 float64）；忽略非法值。
  - `func CUDAVisibleDevicesEnv(t *task.Task) []string`：有 gpu_ids 时返回 `["CUDA_VISIBLE_DEVICES=<逗号列表>"]`，否则 nil。
  - `func EnablePersistence(ctx context.Context, exec task.Executor, gpuIDs []int, log io.Writer) error`：执行 `nvidia-smi [-i <ids>] -pm 1`，把命令（`$ ...`）、输出、退出码写入 log；错误则返回含退出码/输出的错误；再执行 `nvidia-smi [-i <ids>] --query-gpu=persistence_mode --format=csv,noheader`，同样记录，并要求至少一行且每行 trim 后大小写不敏感等于 `Enabled`，否则返回错误。
  - `type ArchInfo struct { Arch string; Family string; Models []string }`；`var GPUArchModels = []ArchInfo{...}` 按 spec 表：`sm_89 Ada [L4 L40 L40S RTX 4090 RTX 6000 Ada]`、`sm_90 Hopper [H100 H200 H800 GH200]`、`sm_100 Blackwell [B100 B200 GB200]`、`sm_103 Blackwell Ultra [B300 GB300]`、`sm_120 Blackwell [RTX 5090 RTX 5080 RTX PRO 6000 Blackwell]`。
  - `func ArchFromComputeCap(cap string) (string, error)`：trim 后按 `.` 分割取 major/minor 数字，返回 `sm_<major><minor>`（`9.0→sm_90`、`10.3→sm_103`、`12.0→sm_120`；格式错误报错）。
  - `func SupportedModelsText() string`（用于 --help 与错误信息，形如 `sm_89 Ada（...）；sm_90 Hopper（...）；...`）。
  - `func QueryComputeCaps(ctx context.Context, exec task.Executor, nvidiaSmi string, gpuIDs []int) ([]string, error)`：命令 `nvidia-smi [-i ids] --query-gpu=compute_cap --format=csv,noheader`，按非空行返回；返回错误/stdout 为空/退出码非 0 时错误。
  - `func CheckArchSupported(caps []string) error`：逐个 `ArchFromComputeCap` 并检查在表中；错误信息列出不支持架构与 `SupportedModelsText()`。
- [ ] **Step 1: 写失败测试**：
  - Config：临时文件中 valid JSON 可读取；explicit 不存在报错；explicit 坏 JSON 报错；非 explicit 不存在返回空 Config；非 explicit 坏 JSON 报错；`tools` 缺失字段不报错。
  - Resolver：必需工具来自 Config 优先；固定默认路径存在时命中（用临时目录与注入 Stat/LookPath 模拟）；缺失工具错误一次性包含所有缺失名；Config 指定路径不存在报错不回退。
  - GPU ids：`""→nil`、`"0,1"→[0,1]`、`" 2 "→[2]`；`"-1"`/`"a"`/`"0,,1"`/`"0,0"` 报错。
  - `GPUIdsFromTask`：测试 `Params{"gpu_ids":[]int{0,2}}` 与 JSON 反序列化后的 `[]any{float64(0),float64(2)}` 都返回 `[0,2]`；`CUDAVisibleDevicesEnv` 生成环境串。
  - Persistence（fake Executor 记录 command/cwd/env 并返回预设 stdout/exit）：无 gpu-ids 时命令为 `nvidia-smi -pm 1` 和 `nvidia-smi --query-gpu=persistence_mode --format=csv,noheader`；有 ids 时含 `-i 0,1`；验证输出 `Enabled\nEnabled\n` 成功；输出 `Enabled\nDisabled\n` 报错；`-pm 1` 返回错误/exit 非 0 时报错；日志含命令、输出与退出码。
  - Arch：映射 `9.0→sm_90`、`10.3→sm_103`、`12.0→sm_120`；`bad`/`12` 报错；`SupportedModelsText` 含 5 个架构及 `L4`/`H200`/`B300`/`RTX 5090`；`CheckArchSupported([]string{"12.0"})` nil，`{"8.0"}`/`{"12.1"}` 错误含实际架构与支持表；`QueryComputeCaps` 命令参数与错误/空输出。
- [ ] **Step 2: 运行测试确认失败** `go test ./internal/stress/ -v`。
- [ ] **Step 3: 实现** 按接口写 5 个文件；`EnablePersistence` 日志格式固定为 `$ <命令>\n<输出>\n退出码: <n>\n`；错误信息中文。
- [ ] **Step 4: 运行测试确认通过** `go test ./internal/stress/ -v`。
- [ ] **Step 5: 提交** `git add internal/stress/config.go internal/stress/tools.go internal/stress/gpuids.go internal/stress/persistence.go internal/stress/arch.go internal/stress/*_test.go && git commit -m "add stress config, tool resolution, GPU prechecks and persistence setup"`

---

### Task 6: gpuburn 适配器与实时进度采样

**Files:**
- Create: `internal/stress/gpuburn.go`
- Create: `internal/stress/gpuburn_progress.go`
- Test: `internal/stress/gpuburn_test.go`
- Test: `internal/stress/gpuburn_progress_test.go`

**Interfaces:**
- Consumes: Task 4 `task.Adapter`、Task 5 的 `QueryComputeCaps`/`CheckArchSupported`/`SupportedModelsText`/`EnablePersistence`/`GPUIdsFromTask`/`CUDAVisibleDevicesEnv`、`task.Executor`。
- Produces:
  - `type GPUBurn struct{}` 实现 `task.Adapter`；`Type()=="gpuburn"`；`RequiredTools()==[]string{"nvidia-smi","gpu_burn"}`；`Description()=="GPU 浮点/显存压力测试（gpu_burn）"`；`WorkDir(toolPath)==filepath.Dir(toolPath)`；`Env(t)==CUDAVisibleDevicesEnv(t)`；`PreRun` 调 `EnablePersistence(ctx, exec, GPUIdsFromTask(t), log)`。
  - `Validate(params task.Params) error`：`duration_sec` 若存在须为整数且 >0（接受 int/int64/float64 整数值）；`doubles`、`tensor_cores` 若存在须为 bool；允许 `gpu_ids`、`timeout_min`（由公共层写入）；其它未知 key 报错。
  - `Build(ctx, in task.BuildInput) (task.BuildResult, error)`：用 `in.Tools["nvidia-smi"]` 调 `QueryComputeCaps` + `CheckArchSupported`（预检失败错误含实际架构/支持表）；命令按 `[gpu_burn, (-d)?, (-tc)?, (<duration_sec>)?]` 顺序（先 `-d` 后 `-tc`，有秒时末尾追加）；`Tool=in.Tools["gpu_burn"]`；`ToolVersion=""`。**不传** `-m/-stts/-i`，不传 cwd（由 WorkDir 计算），不在未指定时附加 `-d -tc`。
  - `WrapStdout(dst io.Writer) io.Writer`：返回 `progressWriter`（实现 `io.Writer` 与 `Close(normal bool) error`）。
  - `ParseSummary(output string) map[string]any`：扫描 `GPU <n>: OK|FAULTY` 行，统计 `ok_gpus`/`faulty_gpus`（int）；无匹配返回 nil。
  - `progressWriter` 行为（严格按 spec 核心原则 7）：
    - 以 `\r` 和 `\n` 为分隔切分流，支持任意 chunk 边界；进度行识别正则 `^\s*([0-9]+(?:\.[0-9]+)?)%`（提取百分比）。
    - 采样阈值 `0,25,50,75,100`：首条进度行写一次作为 0 点（即使首条百分比已 >0，也同时推进所有 `pct>=threshold` 的阈值）；之后对 25/50/75 各在首个 `pct>=threshold` 的进度行原样写一条；同一行跨多个阈值时只写一次并推进所有已满足阈值；100 点写首个 `pct>=100` 的原始进度行。
    - 每个采样点写入：去 `\r`（及尾随 `\n`）后的原始进度行 + `\n`，不得改数字/文字；非进度行按原始字节（含原分隔符）写出，不丢行。
    - `Close(normal bool)`：冲刷残留未终结片段（非进度原样写出，进度按采样规则处理）；若 `normal==true` 且尚未写出 100 点，将「最后一条尚未写出的实际进度行」原样作为 100 点补写（无则不加）；`normal==false`（非零退出/取消/超时）绝不补造。
- [ ] **Step 1: 写失败测试**：
  - 帮助文本：`SupportedModelsText()` 被 gpuburn help 使用（Task 11 验证 `gpu stress gpuburn --help` 含 `sm_89`/`sm_90`/`sm_100`/`sm_103`/`sm_120` 与代表型号）；命令构造：[gpu_burn] 无参数；`-d`；`-tc`；`-d -tc`；有 duration `60`；`-d -tc 60` 顺序固定；Build 用 fake executor 返回 compute_cap 支持值成功，返回 `8.0`/`12.1`/错误/空输出时错误含实际架构与 `SupportedModelsText` 关键型号；`WorkDir("/opt/aisuan/tools/gpu-burn/gpu_burn")=="/opt/aisuan/tools/gpu-burn"`，配置覆盖路径时跟随。
  - Validate：负数/0 秒/字符串秒/非 bool flag 报错；省略 duration 合法；未知 key 报错。
  - `Env`：`gpu_ids [0,1]` 返回 `CUDA_VISIBLE_DEVICES=0,1`；无 ids 返回 nil。
  - `ParseSummary`：样例 `Tested 1 GPUs:\nGPU 0: OK\n` → `{"ok_gpus":1,"faulty_gpus":0}`；含 FAULTY 样例正确计数；无匹配 nil。
  - 进度采样（把 chunk 任意拆分喂给 writer，含大量测试）：正常进度 `0.0,10.0,25.1,49.9,50.0,60.0,75.2,80.0,100.0` → 写出 0、25.1、50.0、75.2、100.0 各一行；跨阈值（如 0→60→100）不重复不丢点；正常 EOF 且进度止于 90.0（90 未被写过）时 Close(true) 写出 90.0 原始行作为 100 点，不伪造 `100%` 数字；Close(false) 不补；提前退出不补；非进度行（`Initialized device 0`、`Summary at`、`GPU 0: OK`）逐字节保留；chunk 在 `\r` 中间/数字中间切开仍正确；进度行仅去 `\r` 补 `\n`。
- [ ] **Step 2: 运行测试确认失败** `go test ./internal/stress/ -run 'TestGPUBurn|TestProgress' -v`。
- [ ] **Step 3: 实现** `gpuburn.go` 与 `gpuburn_progress.go`；`progressWriter` 处理缓冲残余与 Close 幂等；`Close` 后忽略后续写入或报错（测试覆盖）。
- [ ] **Step 4: 运行测试确认通过** `go test ./internal/stress/ -run 'TestGPUBurn|TestProgress' -v`。
- [ ] **Step 5: 提交** `git add internal/stress/gpuburn.go internal/stress/gpuburn_progress.go internal/stress/gpuburn_test.go internal/stress/gpuburn_progress_test.go && git commit -m "add gpuburn adapter and progress sampling writer"`

---

### Task 7: nvbandwidth 适配器与三方向文本摘要

**Files:**
- Create: `internal/stress/nvbandwidth.go`
- Create: `testdata/nvbandwidth-text.txt`（真实本机输出片段 + 与工具格式一致的 2 GPU D2D 矩阵样例）
- Test: `internal/stress/nvbandwidth_test.go`

**Interfaces:**
- Consumes: Task 4 `task.Adapter`、Task 5 `EnablePersistence`/`GPUIdsFromTask`/`CUDAVisibleDevicesEnv`。
- Produces:
  - `type NVBandwidth struct{}` 实现 `task.Adapter`；`Type()=="nvbandwidth"`；`RequiredTools()==[]string{"nvidia-smi","nvbandwidth"}`；`Description()=="GPU 带宽测试（nvbandwidth，H2D/D2H/D2D）"`；`WorkDir(toolPath)==""`；`Env(t)==CUDAVisibleDevicesEnv(t)`；`PreRun` 调 `EnablePersistence`。
  - `Validate`：除 `gpu_ids`/`timeout_min` 外任何参数视为错误（无位置参数）。
  - `Build`：命令固定为 `[nvbandwidth, -p, host_to_device_memcpy, -p, host_to_device_bidirectional_memcpy, -p, device_to_host_memcpy, -p, device_to_host_bidirectional_memcpy, -p, device_to_device_memcpy, -p, device_to_device_bidirectional_memcpy]`，**不传** `--format`/`-t`/`-b`/`-i`/`--force-le-variant`；`Tool=in.Tools["nvbandwidth"]`。
  - `WrapStdout` 原样返回 dst。
  - `ParseSummary(output string) map[string]any`：
    - 摘要顶层按方向分组：`h2d`（名字以 `host_to_device_memcpy_` 或 `host_to_device_bidirectional_memcpy_` 开头）、`d2h`（`device_to_host_memcpy_` 或 `device_to_host_bidirectional_memcpy_`）、`d2d`（`device_to_device_` 开头）；每个分组是 `map[string]map[string]any`，用例名为 key，CE/SM/TMA 各自独立不合并。
    - 识别 `Running <testname>.` 段落；识别 `Waived <testname>: ...` 行 → 该用例摘要 `{"status":"waived"}`；识别文本矩阵 `... bandwidth (GB/s)` 后的数值矩阵（列头 GPU 索引；行首为行号；单元格浮点数，`N/A`/`-` 跳过）。
    - H2D/D2H 取 CPU 行（第 0 行）各 GPU 数值集合，写入 `{"status":"ok","min":x,"avg":x,"max":x,"min_gpu":<gpuIndex>}`；D2D 取所有 `row != col` 数值（排除对角线），写入 `{"status":"ok","min":x,"avg":x,"max":x,"min_pair":[row,col]}`；有段落但无数值 → `{"status":"no_data"}`。
    - 找不到任何可识别用例时返回 nil；Waived 或 no_data 不报错。
- [ ] **Step 1: 写失败测试**：
  - 命令构造严格等于 6 个 `-p` 前缀且顺序固定、无 `--format`/其他参数；无位置参数时 `Validate` 对未知参数报错。
  - 用 fixture 解析：含 H2D CE/SM/TMA（两 GPU 数值）、D2H CE（两 GPU）、D2D CE read 2×2 矩阵（对角线排除）、一条 Waived 用例；断言 `h2d["host_to_device_memcpy_ce"]` 数值 `min/avg/max/min_gpu` 正确；`d2d["device_to_device_memcpy_read_ce"]` 排除对角线且 `min_pair` 正确；waived 项只有 `{"status":"waived"}`；无数据的 Running 段落为 `no_data`；CE/SM/TMA key 分别存在未合并；空串/垃圾文本返回 nil。
  - `WorkDir` 为空；`Env` 设置 CUDA_VISIBLE_DEVICES。
- [ ] **Step 2: 运行测试确认失败** `go test ./internal/stress/ -run 'TestNVBandwidth|TestParseNVBandwidth' -v`。
- [ ] **Step 3: 实现** 写 fixture（本机运行 `/opt/aisuan/tools/nvbandwidth/nvbandwidth -b 1 -i 1 -t host_to_device_memcpy_ce` 等捕获真实片段；合成 2 GPU 矩阵按工具表头格式）与 `nvbandwidth.go` 解析器；解析器对矩阵列数/行数稳健，数值解析失败跳过单元格。
- [ ] **Step 4: 运行测试确认通过** `go test ./internal/stress/ -run 'TestNVBandwidth|TestParseNVBandwidth' -v`。
- [ ] **Step 5: 提交** `git add internal/stress/nvbandwidth.go internal/stress/nvbandwidth_test.go testdata/nvbandwidth-text.txt && git commit -m "add nvbandwidth adapter and directional text summary parser"`

---

### Task 8: dcgm 与 nccl-test 适配器

**Files:**
- Create: `internal/stress/dcgm.go`
- Create: `internal/stress/nccl.go`
- Create: `testdata/dcgmi-diag.txt`（本机 `dcgmi diag -r 1` 文本样例）
- Create: `testdata/all-reduce-perf.txt`（本机 all_reduce_perf 输出样例）
- Test: `internal/stress/dcgm_test.go`
- Test: `internal/stress/nccl_test.go`

**Interfaces:**
- Consumes: Task 4 `task.Adapter`、Task 5 `EnablePersistence`/`GPUIdsFromTask`/`CUDAVisibleDevicesEnv`。
- Produces:
  - `type DCGM struct{}`：`Type()=="dcgm"`；`RequiredTools()==[]string{"nvidia-smi","dcgmi"}`；`Description()=="GPU 诊断（dcgmi diag）"`；`WorkDir==""`；`Env==CUDAVisibleDevicesEnv`；`Validate` 要求 `params["level"]` 为整数 1..4（默认由 CLI 写入 4；缺失/越界/类型错报错；允许 `gpu_ids`、`timeout_min`，其它未知 key 报错）；`Build` 命令 `[dcgmi, "diag", "-r", <level>]`（有 GPU ids 时追加 `-i`, `"0,1"` 形式），**不传 `-j`**；`PreRun` 持久模式；`WrapStdout` 原样；`ParseSummary`：扫描输出行/表格单元格，若出现独立 `Fail`（如 `| ... | Fail |` / `GPU0: Fail`）→ `{"result":"fail"}`；否则若出现 `Pass` → `{"result":"pass"}`；都无 → nil；不得把 `Metadata` 中的版本字符串当结果。
  - `type NCCLTest struct{}`：`Type()=="nccl-test"`；`RequiredTools()==[]string{"nvidia-smi","all_reduce_perf"}`；`Description()=="NCCL all_reduce 性能测试（all_reduce_perf）"`；`WorkDir==""`；`Env==CUDAVisibleDevicesEnv`；`Validate` 拒绝除 gpu_ids/timeout_min 外参数；`Build`：GPU 数 = `len(in.GPUIds)`（>0 时）否则用 `in.Executor.Run(ctx, []string{in.Tools["nvidia-smi"], "--query-gpu=index", "--format=csv,noheader"}, "", nil)` 统计非空行数；探测失败/exit 非 0/0 行报错；命令固定 `[all_reduce_perf, "-b", "256", "-e", "20G", "-f", "2", "-g", <count>]`，不显式传 `-n/-w/-c/-d/-o/-a/-t`；`PreRun` 持久模式；`WrapStdout` 原样；`ParseSummary`：匹配 `Out of bounds values : 0 OK`（容忍空白）→ `out_of_bounds_ok: true`；匹配 `Avg bus bandwidth : <float>` → `avg_bus_bandwidth: <float64>`；无匹配 → nil。
- [ ] **Step 1: 写失败测试**：
  - dcgm 命令构造：默认/`level 1..4`、有/无 `--gpu-ids`（`-i 0,1`）、**命令中不含 `-j`**；Validate 拒绝 0/5/字符串/缺失；fixture 解析为 pass；把 fixture 中一个 `Pass` 改为 `Fail` 解析为 fail；垃圾输出 nil。
  - nccl 命令构造：无 gpu-ids 时 fake Executor 返回 `0\n1\n2\n` → `-g 3`；fake Executor 返回空/错误/exit 非 0 → Build 报错；有 `--gpu-ids` `[0,1]` → `-g 2` 且不额外查询 nvidia-smi；命令中固定 `-b 256 -e 20G -f 2` 且不含其他显式参数；fixture 解析 `out_of_bounds_ok==true`、`avg_bus_bandwidth` 数值正确；无匹配 nil。
- [ ] **Step 2: 运行测试确认失败** `go test ./internal/stress/ -run 'TestDCGM|TestNCCL' -v`。
- [ ] **Step 3: 实现** fixture 从本机实际命令输出裁剪（保留结果表格/尾部统计行）；实现两适配器与解析；解析使用正则但注意 `dcgmi` 结果表有 `GPU0: Pass` 等。
- [ ] **Step 4: 运行测试确认通过** `go test ./internal/stress/ -run 'TestDCGM|TestNCCL' -v`。
- [ ] **Step 5: 提交** `git add internal/stress/dcgm.go internal/stress/nccl.go internal/stress/dcgm_test.go internal/stress/nccl_test.go testdata/dcgmi-diag.txt testdata/all-reduce-perf.txt && git commit -m "add dcgm and nccl-test adapters"`

---

### Task 9: fieldiag 适配器与注册表

**Files:**
- Create: `internal/stress/fieldiag.go`
- Create: `internal/stress/registry.go`
- Test: `internal/stress/fieldiag_test.go`
- Test: `internal/stress/registry_test.go`

**Interfaces:**
- Consumes: Task 4 `task.Adapter`、Task 5 的 `ArchFromComputeCap`/`QueryComputeCaps`/`EnablePersistence`/`GPUIdsFromTask`。
- Produces:
  - `type FieldDiag struct{}`：`Type()=="fieldiag"`；`RequiredTools()==[]string{"nvidia-smi","fieldiag"}`；`Description()=="Hopper HGX 8-GPU 现场诊断（fieldiag）"`；`WorkDir(toolPath)==filepath.Dir(toolPath)`；`Env(t)==nil`；`PreRun` 调 `EnablePersistence(ctx, exec, GPUIdsFromTask(t), log)`。
  - `Validate`：仅允许 `timeout_min`；若存在 `gpu_ids` 且非空 → 错误 `fieldiag 不支持 --gpu-ids`；未知参数报错。
  - `Build`：
    - `tool := in.Tools["fieldiag"]`；检查 `tool` 存在且可执行（`os.Stat(tool)` 且 `mode&0111 != 0`），并检查同目录 `partnerdiag` 存在且可执行；否则错误提示 `fieldiag.sh`/`partnerdiag` 不可执行并给出 `chmod +x fieldiag.sh partnerdiag`。
    - 用 `in.Tools["nvidia-smi"]` 调 `QueryComputeCaps(ctx, in.Executor, ..., nil)`（不带 `-i`）；要求返回恰好 8 条且每条 `ArchFromComputeCap` 为 `sm_90`；否则错误说明仅支持 Hopper HGX 8-GPU（sm_90×8）并给出当前数量/架构。
    - 命令固定 `[]string{"./fieldiag.sh", "--level2", "--no_bmc"}`；`Tool=tool`。
  - `WrapStdout` 原样；`ParseSummary(output)`：识别行/独立词 `PASS`/`FAIL`/`RETEST`（大写，按最后/最明确结果；至少测试夹具），返回 `{"result":"PASS"|"FAIL"|"RETEST"}`；无匹配 nil。
  - `func Registry() []task.Adapter`（顺序固定 `gpuburn, nvbandwidth, dcgm, nccl-test, fieldiag`）；`func ByName(name string) (task.Adapter, bool)`；`func AdapterMap() map[string]task.Adapter`（worker 使用）。
- [ ] **Step 1: 写失败测试**：
  - fieldiag Validate：`Params{"gpu_ids":[]int{0}}` 报错；无 gpu_ids 合法；`timeout_min` 合法。
  - Build 预检（临时目录建可执行 stub `fieldiag.sh`/`partnerdiag` chmod 0755，fake Executor 返回 8 行 `9.0`）：命令为 `./fieldiag.sh --level2 --no_bmc`、`Tool` 为工具路径、`WorkDir` 为包目录；缺执行位（0644）报错含 `chmod +x fieldiag.sh partnerdiag`；缺 `partnerdiag` 报错；fake nvidia-smi 返回 7 行/9 行/含 `8.0` → 报错；fake Executor 错误/空输出报错；配置覆盖路径时 `Tool` 和 `WorkDir` 跟随，不访问默认路径。
  - ParseSummary：输出含 `PASS`/`FAIL`/`RETEST` 分别解析；无匹配 nil。
  - Registry：`Registry()` 长度/顺序/每个 `Type()` 与 `RequiredTools()`；`ByName` 命中与未命中；`AdapterMap()` 含 5 个 key。
- [ ] **Step 2: 运行测试确认失败** `go test ./internal/stress/ -run 'TestFieldDiag|TestRegistry' -v`。
- [ ] **Step 3: 实现** 写 `fieldiag.go` 与 `registry.go`；`Build` 使用 `os.Stat`（注意文件权限检查使用 mode.Perm()&0111）。
- [ ] **Step 4: 运行测试确认通过** `go test ./internal/stress/ -run 'TestFieldDiag|TestRegistry' -v`。
- [ ] **Step 5: 提交** `git add internal/stress/fieldiag.go internal/stress/registry.go internal/stress/fieldiag_test.go internal/stress/registry_test.go && git commit -m "add fieldiag adapter and adapter registry"`

---

### Task 10: CLI 运行时注入与 `task` 命令（含隐藏 `__worker`）

**Files:**
- Create: `internal/cli/runtime.go`
- Create: `internal/cli/task_cmd.go`
- Modify: `internal/cli/root.go`（`executeWithIO` 改为调用 `executeWithRuntime`；`newRootCmd` 包一层 runtime；`newRootCmdWithRuntime` 注入；`root.AddCommand(newTaskCmd(...))`）
- Test: `internal/cli/task_cmd_test.go`

**Interfaces:**
- Consumes: Task 1–4 的 `task` 包、`aisuan/internal/stress`（`Registry`）、现有 `rootOpts`/`exitError`。
- Produces:
  - `type runtime struct { Store *task.Store; Systemd task.Systemd; Exec task.Executor; Adapters []task.Adapter; Executable func() (string, error); Now func() time.Time; FollowInterval time.Duration }`
  - `func defaultRuntime() *runtime`：`task.DefaultStore()`、`task.NewSystemd()`、`task.NewExecutor()`、`stress.Registry()`、`os.Executable`、`time.Now`、`FollowInterval: 200*time.Millisecond`。
  - `func (r *runtime) manager() *task.Manager`（组装 `task.NewManager` 并覆盖 `Executable`/`Now`）。
  - `func (r *runtime) adapters() map[string]task.Adapter`（由 `stress.AdapterMap()` 或 Adapters 构建）。
  - `func (r *runtime) worker() *task.Worker`。
  - `func executeWithRuntime(args []string, out io.Writer, in io.Reader, rt *runtime) int` 与 `func newRootCmdWithRuntime(out io.Writer, in io.Reader, rt *runtime) *cobra.Command`；`executeWithIO` 保持原签名但委托 defaultRuntime；现有测试 `execute` 不变。需要把 `rootOpts` 指针传入新命令构造函数。
  - `newTaskCmd(out io.Writer, in io.Reader, opts *rootOpts, rt *runtime) *cobra.Command`：Use `task`；子命令：
    - `list`：`m.Store` 通过 Manager.List（含中断识别）按 StartedAt 倒序；文本表格列（ID、类型、状态、开始时间、结束时间、退出码）；`--json` 输出 `{"tasks":[…]}`；空列表输出可读提示或空表。
    - `show <id>`：`opts.json` 输出任务对象 JSON；文本显示 ID/类型/状态/参数/退出码/命令/日志路径/摘要/错误。
    - `logs <id> [-f|--follow]`：先确保 log 文件存在；`--json` 输出 `{"content":<完整原文>}`；无 `-f` 文本直接原样输出当前内容；`-f` 文本先输出当前内容再轮询追加直到任务终态并输出剩余内容；`--json -f` 等任务终态后输出一次完整文本 JSON。跟随使用 `rt.FollowInterval` 可注入的 ticker；使用 `cmd.Context()` 支持取消（取消只停止跟随，错误返回 0）。
    - `cancel <id>`：调用 Manager.Cancel，成功输出结果；`--json` 输出更新后的任务对象；不可取消返回错误退出 1。
    - `__worker <id>`：`Hidden: true`、`Args: cobra.ExactArgs(1)`；调用 `rt.worker().Run(cmd.Context(), id)`；错误退出 1（不打印 Usage）。
  - `task` 及其子命令遇到 `opts.mock == true` 返回 `exitError{code:1,msg:"..."}`。
- [ ] **Step 1: 写失败测试**（定义 `testRuntime(t, opts...)`：`task.NewStore(t.TempDir())`、`fakeSystemd`、`fakeExecutor`（默认无操作）、`stress.Registry()`、固定 `Now`/`Executable`/短 `FollowInterval`；用 `executeWithRuntime(args, &out, strings.NewReader(""), rt)` 调 CLI）：
  - `task list`：store 中预置 running/completed/failed 三任务（fakeSystemd.Active 按需），文本输出含 ID 与中文状态；`--json` 可 `json.Unmarshal` 为 `{"tasks":[...]}` 且顺序倒序；空 store 返回 0 且不报错（自动创建目录）。
  - `task show`：文本与 `--json` 输出；`<uuid>` 与 `task-<uuid>` 都工作；未知 ID 返回 1；`--mock` 返回 1。
  - `task logs`：写日志文本后输出原文（含换行/中文）；`--json` 字段 `content`；任务缺 run.log 时自动创建空文件并成功；未知 ID 返回 1；`-f` 跟随测试：启动前预置运行中任务与 log，goroutine 延迟追加内容并调用 fake systemd 置不活跃/写入 completed 状态，断言最终输出包含追加内容且退出 0；`--json -f` 断言最终输出 JSON content 含全部追加内容。
  - `task cancel`：running 任务变 canceled；completed 任务返回 1；fakeSystemd.Stop 被调用。
  - 隐藏 `__worker`：`help` 输出不含 `__worker`；用 fake adapter/executor 调 `task __worker <id>` 完成一个任务并写日志与终态。
  - `--config`/全局 flag 兼容：`--json` 作为持久 flag 放在命令任意位置被识别。
- [ ] **Step 2: 运行测试确认失败** `go test ./internal/cli/ -run 'TestTask' -v`。
- [ ] **Step 3: 实现** `runtime.go`、`task_cmd.go` 与 `root.go` 调整；文本输出用 `fmt.Fprintf(out,...)`；JSON 使用 2 空格 `json.MarshalIndent`+换行；错误沿现有 `exitError`/`SilenceUsage` 约定返回，`executeWithRuntime` 保持现有退出码处理逻辑（见 root.go `execute` 实现）。跟随循环注意不要锁死读写：每次 tick 读 manager.Show 与 log 文件增量（保留 offset），终态后再读一次到 EOF 后退出。
- [ ] **Step 4: 运行测试确认通过** `go test ./internal/cli/ -run 'TestTask' -v`。
- [ ] **Step 5: 提交** `git add internal/cli/runtime.go internal/cli/task_cmd.go internal/cli/root.go internal/cli/task_cmd_test.go && git commit -m "add task CLI commands, runtime injection and hidden worker"`

---

### Task 11: `gpu stress` CLI 与五个工具子命令

**Files:**
- Create: `internal/cli/stress_cmd.go`
- Modify: `internal/cli/root.go`（`newGPUCmd` 增加 `stress` 子命令；`executeWithRuntime` 对 gpuburn 单横线 flag 做归一化）
- Test: `internal/cli/stress_cmd_test.go`

**Interfaces:**
- Consumes: Task 4–9（`stress.Registry`、`stress.LoadConfig`、`stress.NewToolResolver`、`stress.ParseGPUIDs`、各适配器）、Task 10 `runtime`/`newRootCmdWithRuntime`。
- Produces:
  - `newGPUStressCmd(out io.Writer, in io.Reader, opts *rootOpts, rt *runtime) *cobra.Command`：Use `stress`；Parent PersistentFlags：`--gpu-ids string`、`--timeout int`、`--detach bool`；子命令 `gpuburn`、`nvbandwidth`、`dcgm`、`nccl-test`、`fieldiag`；无子命令时打印 Help 返回 nil（不报错退出 1 也可按 spec 选择帮助；实现保持与 `task` 一致）。
  - `gpuburn [秒]`：`-d`/`-tc` 支持单横线（在 `executeWithRuntime` 中对 `gpu stress gpuburn` 后的参数 token `-d`→`--d`、`-tc`→`--tc` 归一化；pflag 注册长 flag `d`/`tc`；`--d`/`--tc` 也可用）；位置参数至多 1 个，必须是正整数秒；params：`duration_sec`（省略不写）、`doubles`、`tensor_cores`、`gpu_ids`、`timeout_min`；子命令 help/Long 中列出由 `stress.SupportedModelsText()` 生成的支持架构与代表型号（与预检错误信息同源）。
  - `nvbandwidth`/`nccl-test`/`fieldiag`：`cobra.NoArgs`；`dcgm [级别]`：可选整数 1-4，默认 4，非法报错退出 1；params `level`。
  - 公共执行流程（`runGPUStress`）：
    1. `opts.mock` → 报错退出 1；
    2. 解析 `--gpu-ids`（`stress.ParseGPUIDs`；错误退出 1）、`--timeout`（<0 报错；0 表示无超时，仍写入 params）、`adapter := stress.ByName(subcmd)`；构造 params（含 `gpu_ids`、`timeout_min` 与工具参数），调用 `adapter.Validate(params)`；
    3. 配置路径：`opts.config == ""` → 用 `stress.DefaultConfigPath` 且 `explicit=false`；非空 → 该路径且 `explicit=true`；调用 `stress.LoadConfig`；错误退出 1；
    4. `stress.NewToolResolver(cfg).Resolve(adapter.RequiredTools())`；缺失工具错误退出 1；
    5. `adapter.Build(ctx, task.BuildInput{Tools: tools, Params: params, GPUIds: gpuIDs, Executor: rt.Exec})`；错误退出 1；注意 gpuburn Build 需要 `in.Tools["nvidia-smi"]` 的路径，nccl/fieldiag 同；
    6. `rt.manager().Start(ctx, task.StartSpec{Type: adapter.Type(), Params: params, Command: res.Command, Tool: res.Tool, ToolVersion: res.ToolVersion})`；错误退出 1；
    7. 输出与返回：`opts.json` → 输出任务 JSON（2 空格）+换行，返回 0（不跟随）；`--detach` 文本 → 打印任务 ID、日志路径、查看日志（`aisuan task logs <id> -f`）、取消（`aisuan task cancel <id>`）后返回 0；默认文本 → 打印启动信息（任务 ID/日志路径）后实时跟随 run.log 到终态，`completed` 返回 0，其他终态返回 1；跟随被 Ctrl-C/ctx 取消时返回 0 且任务继续。
    8. 退出码映射全部返回 `exitError` 或命令 RunE 的 error，由 `executeWithRuntime` 转成整数。
- [ ] **Step 1: 写失败测试**（使用 Task 10 的 `testRuntime`；fake executor 根据命令返回 nvidia-smi compute_cap/索引输出；fake systemd 记录 Start 并可注入成功/失败）：
  - `gpu stress gpuburn --detach`：state 中任务为 running，command 为 `[gpu_burn]`（无秒无 flag）、`tool` 为默认或配置路径、`params.duration_sec` 不存在或为 0 语义（按实现断言不传 TIME）；输出含任务 ID/日志路径/查看/取消命令；退出 0。
  - `gpu stress gpuburn -d -tc 60 --detach`：单横线 flag 归一化后成功，command 顺序 `[gpu_burn, -d, -tc, 60]`；`-d 60`、`-tc 60`、`--d --tc 60` 都正确；`gpuburn 0`/`-1`/`abc`/多余位置参数返回 1。
  - 架构预检：fake nvidia-smi 返回 `12.0` 成功；返回 `8.0` 或 `12.1` 时返回 1 且 stderr/stdout 含实际架构和 `SupportedModelsText` 关键型号；`nvidia-smi` 命令错误/空输出返回 1。
  - `--gpu-ids 0,1`：任务 params 含 `gpu_ids:[0,1]`；Build 命令和 Env 按各适配器要求（gpuburn 无 `-i`，dcgm 有 `-i 0,1`，nccl `-g 2` 不探测，fieldiag 报错）；无效 gpu-ids 返回 1。
  - `gpu stress dcgm` 默认 4 → `dcgmi diag -r 4`；`dcgm 1` → `-r 1`；`dcgm 0`/`5`/`x` 返回 1；命令行不含 `-j`。
  - `gpu stress nvbandwidth --detach`：命令严格 6 个 `-p` 前缀且无 `--format`。
  - `gpu stress nccl-test --detach`：fake nvidia-smi 返回 3 行 → `-g 3`；返回空 → 启动失败 1；有 `--gpu-ids` 时 `-g` 为 ids 数且不调用索引探测。
  - `gpu stress fieldiag`：默认路径文件不存在时工具缺失错误 1；配置 `tools.fieldiag` 指向临时可执行目录且 fake nvidia-smi 返回 8×`9.0` → Build 成功、任务 Tool 为该路径；`--gpu-ids 0` 参数错误 1。
  - `--config`：临时 config 覆盖 gpu_burn 路径到临时目录，断言任务 `tool` 与该路径、`WorkDir`（可在测试中调 `task.Worker` 或断言 Build 结果；至少断言任务保存的 tool 路径）跟随；显式不存在/坏 JSON 返回 1；默认配置缺失不报错（注意测试中应避免真的读/写 `/etc/aisuan`：通过 `--config` 指定临时路径覆盖，或测试结束后不触碰默认文件）。
  - `gpu stress gpuburn --help` 输出含 `sm_89`、`sm_120`、`B300` 等支持型号信息；`gpu stress` 无子命令输出帮助不创建任务。
  - `--mock` 返回 1；`--json --detach` 输出可解析任务对象且只输出一个 JSON、不跟随；`--json` 不跟随（即使 fake systemd 一直 active，也立即返回 0）。
  - 默认跟随：fake systemd 的 Start 启动 goroutine（短延迟）通过 worker/fake executor 写日志并置终态；断言 CLI 输出包含日志内容，任务 completed 返回 0；模拟 failed 返回 1。或直接测试共享 follow 函数与 `task logs -f` 已覆盖跟随核心，CLI 至少覆盖启动→输出路径与返回码。
- [ ] **Step 2: 运行测试确认失败** `go test ./internal/cli/ -run 'TestGPUStress|TestGpuStress' -v`。
- [ ] **Step 3: 实现** `stress_cmd.go` 与 `root.go` 接入；注意 `rootCmd` 创建顺序：`newGPUCmd` 需要 `opts` 与 rt，`newRootCmdWithRuntime` 传入；`-d`/`-tc` 归一化只在水印序列 `gpu stress gpuburn` 后替换，避免影响其它命令；使用 `cmd.Context()`（Cobra ExecuteContext 或 `Execute` 自动 context.Background；现有 execute 可保持 Execute）。默认文本跟随复用 Task 10 的日志跟随 helper（抽到 `internal/cli/follow.go` 或 runtime 方法以便复用，避免重复代码）。
- [ ] **Step 4: 运行测试确认通过** `go test ./internal/cli/ -run 'TestGPUStress|TestGpuStress' -v`。
- [ ] **Step 5: 提交** `git add internal/cli/stress_cmd.go internal/cli/root.go internal/cli/stress_cmd_test.go internal/cli/follow.go && git commit -m "add gpu stress CLI with five tool adapters"`

---

### Task 12: 更新说明书并整体验证

**Files:**
- Modify: `AISUAN_项目开发说明书.md`（命令树/示例/退出码表/日志说明/任务命令）
- Maybe: `docs/superpowers/specs/2026-12-19-gpu-stress-design.md` 状态由「待确认」更新为「已确认/已实现」仅当实现完成后（可选，不改设计内容）
- Test: 全仓测试与构建（不新增测试文件，除非发现遗漏）

**Interfaces:**
- Consumes: 全部已实现包与命令。
- Produces: 与实现一致的说明书文本；全仓验证结果。
- [ ] **Step 1: 阅读说明书相关章节**：查找 `stress gpu`、`--gpuburn`、命令树、退出码表、日志/证据/任务相关描述，列出需要替换的旧命令为 `aisuan gpu stress gpuburn [-d] [-tc] [秒]`、`nvbandwidth`、`dcgm [1-4]`、`nccl-test`、`fieldiag` 以及 `aisuan task list|show|logs|cancel`；补充 `task __worker` 为内部隐藏命令、`task logs -f`、默认跟随/`--detach`/`--json` 行为、纯文本日志与 gpuburn 进度采样、`--mock` 报错、退出码 1 规则、工具默认路径/配置覆盖/cwd 跟随、gpuburn 支持架构型号表与 nvbandwidth 三方向 22 用例摘要、nccl `-e 20G`/`-g` 自动探测、fieldiag Hopper 限制。
- [ ] **Step 2: 修改说明书并检查一致性**：确保示例命令与实际 CLI 一致（注意 `gpu stress` 不是 `stress gpu`）；不修改既有采集查询命令的行为描述。
- [ ] **Step 3: 全仓验证** 逐条运行并检查全绿：
  - `go test ./... -count=1`
  - `go vet ./...`
  - `go build ./...`
  - `git diff --check`
  - 若存在既有验收脚本（如 `.superpowers/sdd/.../acceptance.py`）运行并确认既有输出未回归（只读/临时路径，不写真实 `/var/lib/aisuan` 以免污染主机）。
- [ ] **Step 4: 真实主机验收（在具备 root/systemd/GPU 的机器上，按 spec 测试与验收节执行并记录结果；不可执行的项目注明原因）**：
  - `aisuan gpu stress dcgm 1 --detach` 或 `gpuburn` 默认实时输出；SSH 断开后任务继续；`task show/logs/list` 可查；`task cancel` 生效；运行中再次 `gpu stress` 被锁拒绝；日志含任务头与 `nvidia-smi -pm 1` 记录；杀 worker/unit 后查询标为 `interrupted`；`task logs -f` 实时跟随。
  - 本机 RTX 5060 Ti（sm_120/16 GiB）：gpuburn `-d`/`-tc`/秒数/省略时长与 0/25/50/75/100% 采样；nvbandwidth D2D 用例 `Waived` 且 rc 0；nccl-test 固定 `-e 20G` 不实际运行（只命令构造/解析/假 nvidia-smi `-g` 测试）；fieldiag 被平台预检拒绝。**注意**：真实 systemd 任务会写 `/var/lib/aisuan`，验收后按需清理或保留证据；不要在本机 16 GiB 卡上运行 `nccl-test` 真实任务。
- [ ] **Step 5: 提交** `git add AISUAN_项目开发说明书.md ... && git commit -m "docs: update manual for gpu stress and task commands"`（若改了设计文档状态也一并加入；确保不提交无关 untracked 文件）。

---

## 自检记录

- Spec 覆盖：范围/不做项、核心原则 1–9、CLI 命令与 flag、任务 JSON 字段、目录自动创建、锁与生命周期（启动/worker/cancel/中断识别）、工具适配器表与 5 个工具参数/预检/摘要、错误边界、单元测试与真实验收、说明书更新均映射到 Task 1–12。
- 类型一致性：`task.Task` 字段/JSON tag、`task.Adapter` 方法签名、`task.Executor` 返回 `(output, exitCode, err)`/`(exitCode, err)`、`task.Store`/`task.Manager`/`task.Worker` 方法在后续任务中按同签名消费；`stress` 适配器实现 `task.Adapter`，`cli` 通过 `runtime` 组装，无循环依赖。
- Review Focus 覆盖：五类边界分别已在 Task 1/3、Task 2/4、Task 5/6/9/11、Task 5–9、Task 4/6/7 的测试步骤中列出。
- 篇幅：12 个任务均为单一关注点/小步 TDD 提交；未使用真实 systemd/GPU 作为单元测试前提。
