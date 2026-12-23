# AISUAN TUI 五入口重构 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 将现有单层“六分区”TUI 改为五入口主菜单（交付流程 / 测试工具 / 系统信息 / 历史日志 / 退出），复用现有六分区页面、CLI 渲染、压测适配器与任务/交付层，并保持系统信息与历史浏览严格只读。

**Architecture:** `internal/tui` 新增层级页面模型与异步请求令牌；`internal/cli/backend_seam.go` 暴露与 CLI 共用同一实现的只读硬件查询和压测工具启动 seam；`internal/stress.StartRequest` 统一压测参数构造与校验；`internal/task.Store` / `internal/delivery` 新增零副作用的只读枚举 helper。所有写操作限于现有 `Manager.Start`/`Manager.Cancel` 及用户显式确认。

**Tech Stack:** Go 1.27.5、Bubble Tea v1.3.11、Bubbles v0.20.0、Lip Gloss v1.1.0、Cobra v1.10.2；不新增依赖。

**Spec:** [`docs/superpowers/specs/2026-12-23-aisuan-tui-design.md`](../specs/2026-12-23-aisuan-tui-design.md)

**Review Focus:** (1) 所有只读路径绝不创建目录/锁/空日志、不改 stale running、不写交付状态；(2) 硬件查询状态严格取 `contract.ModuleStatus`，四种模块级状态都作为 `err==nil` 结果渲染；(3) 测试工具启动与 `aisuan gpu stress <tool>` 共用 adapter 校验/预检/Start，成功即止，不调用 plan 监控/finish/报告/状态写入；(4) 异步响应以请求令牌丢弃，离开页面不产生可见副作用；(5) 所有次级页面 `Esc` 有明确父级，输入态 Esc 先取消编辑；(6) 不修改工作区既有无关改动。

**Global constraints:**
- 工作区已有与本任务无关的改动（包括 `web/src/views/NodesView.vue`、`web/src/components/NodeDetailDrawer.vue`、`internal/gfserver/dist`、`acceptance/logo-acceptance` 等及其它已有文件）。每步开始先跑 `git status --short`；提交时只 `git add` 本任务明确列出的文件，禁止 `git add -A`/`git add .`，禁止回退无关改动。
- 不改变现有 CLI 命令、参数、输出、退出码、状态文件/任务 JSON 格式或目录布局。
- 不新增依赖、不引入假数据成功页。错误显示原始错误文本。
- 计划中的类型/函数名为约定形状；实现时若现有类型名不同，保持语义与签名调整最小并同步测试。

## Task 0: 基线确认

**Files:** 无修改。

- [ ] 运行 `git status --short`，把已有无关脏文件记入本会话清单。
- [ ] 运行 `go test ./internal/stress ./internal/cli ./internal/task ./internal/delivery ./internal/tui`，确认基线通过；若已失败，先报告再继续。

## Task 1: 共享压测工具请求构造

**Files:**
- Create: `internal/stress/request.go`, `internal/stress/request_test.go`
- Modify: `internal/cli/stress_cmd.go`, `internal/cli/stress_cmd_test.go`

**Interfaces:**
```go
// internal/stress/request.go
type StartRequest struct {
    Tool        string
    GPUIds      []int
    TimeoutMin  int
    DurationSec *int
    Doubles     bool
    TensorCores bool
    DCGMLevel   int
}
func NewStartRequest(tool string) StartRequest // DCGM 默认 level=4
func (r StartRequest) Params() (task.Params, error)
```
`Params` 构造与 CLI 相同键名的参数：始终写 `gpu_ids`（空归一化为 `[]int{}`）和 `timeout_min`；`gpuburn` 写 `doubles`/`tensor_cores`，仅 `DurationSec != nil` 时写 `duration_sec`；`dcgm` 写 `level`；`nvbandwidth`/`nccl-test`/`fieldiag` 不写特有参数。校验未知工具、负 GPU ID/重复 GPU ID、负超时、非正 `duration_sec`、`dcgm` 级别不在 1–4。`fieldiag` 非空 `gpu_ids` 保留给 adapter 校验，返回其既有错误（`fieldiag 不支持 --gpu-ids`）。

- [ ] 写表驱动失败测试：五种工具的参数键；gpuburn 空/有 duration、布尔值 true/false、GPU 空与 `[0,2]`；dcgm 默认 4 与 1/5/0；负超时/零时长/非法 GPU/未知工具；fieldiag 参数与 adapter 拒绝。
- [ ] 运行 `go test ./internal/stress -run StartRequest` 确认失败。
- [ ] 实现 `request.go`，经 `stress.ParseGPUIDs` 的错误文案保持 CLI 一致。注意 `duration_sec` 只接受 ASCII 正整数字符串由调用层解析；`Params` 接收已解析整数。
- [ ] 重构 `internal/cli/stress_cmd.go` 的五个工具子命令/`runGPUStress` 改为先构造 `stress.StartRequest`，再调用 `req.Params()` 生成参数（工具专属 flag 解析错误文案保持不变）；删除重复 map 写入。此时尚未抽出启动 helper。
- [ ] 更新/新增 `stress_cmd_test.go`，断言参数键、值、空 `gpu_ids` 序列化为 `[]`，已有 CLI 用例保持通过。
- [ ] `gofmt`，运行 `go test ./internal/stress ./internal/cli -run 'Stress|GPU'`。
- [ ] 仅暂存这两个包的本任务文件并提交：`git add internal/stress/request.go internal/stress/request_test.go internal/cli/stress_cmd.go internal/cli/stress_cmd_test.go && git commit -m "refactor: share stress tool request construction"`。

## Task 2: 只读任务与 run 枚举 helper

**Files:**
- Modify: `internal/task/store.go`
- Create: `internal/task/store_readonly_test.go`
- Modify: `internal/delivery/run.go`
- Create: `internal/delivery/run_readonly_test.go`

**Interfaces:**
```go
// internal/task
func (s Store) ListReadOnly() ([]Task, error)
// 只枚举 s.StateDir()/task-*.json，用 s.Load 校验；排序 StartedAt desc、同时间 ID desc。
// 状态目录不存在返回空切片、nil；损坏/权限/读取错误返回含文件路径的原始 error；不 Ensure、不建锁、不改任务。

// internal/delivery
func ListRunDirs(root, machineID string) ([]string, error)
// 在 DeliveryBase(root,machineID) 下列出纯数字目录的绝对路径，按数字编号 desc。
// base 不存在返回空；只读；不调用 NewRunDir/LatestRun；读取错误原样带路径返回。
```
先查看现有 `Store` 字段/方法名与 `delivery.Base` helper 并按其实际名字实现。

- [ ] 写失败测试：
  - 缺失目录调用 `ListReadOnly` 后 `state/`、`evidence/`、锁文件均不存在；
  - `task-*.json` 正常排序（StartedAt desc、ID tie-break）；`running` 任务 JSON 字节与 mtime 不变，不被改为 interrupted；
  - 损坏 JSON/非法文件名对应 JSON 返回包含完整路径的错误，不静默跳过；
  - `ListRunDirs` 缺失 base 返回空且不创建目录；混合数字/非数字目录只返回纯数字并按数值 desc；base 是文件/不可读时返回含路径错误。
- [ ] 运行对应测试确认失败。
- [ ] 实现 `ListReadOnly` 与 `ListRunDirs`，只用 `os.ReadDir`/`os.ReadFile`/既有 `Load` 与路径 helper，绝不调用 `Ensure`/`NewRunDir`/`LatestRun`/`Manager`。
- [ ] 运行 `go test ./internal/task ./internal/delivery`。
- [ ] 提交上述四个文件，commit message `feat: add read-only task and run listing helpers`。

## Task 3: 硬件查询 seam 与模块渲染导出

**Files:**
- Modify: `internal/cli/rendertext.go`（导出 `RenderModuleText`；`RenderGPUSectionText` 已存在）
- Modify: `internal/cli/backend_seam.go`
- Create: `internal/cli/hardware_query_test.go`

**Interfaces:**
```go
// internal/cli
func RenderModuleText(name string, m *contract.Module) string

type HardwareQueryResult struct {
    Status contract.ModuleStatus
    Text   string
}
func BackendQueryHardware(ctx context.Context, cfg SeamConfig, module, gpuSection string) (HardwareQueryResult, error)
```
允许模块集合：`cpu,memory,disk,network,gpu,bmc,raid,oem,psu`。允许 GPU 分段：`info,nvlink,topo,p2p,ecc`；`gpuSection` 仅在 `module=="gpu"` 时有效，非 gpu 传非空视为参数非法；gpu 传空 section 允许按基础模块渲染。

- [ ] 写失败测试：
  - 非法 module、非法/错配 gpuSection 返回非 nil error；
  - `SeamConfig{Mock:true}` 下九模块分别可查询；`gpu`+五分段分别返回文本，文本与 `RenderGPUSectionText`/`RenderModuleText` 一致且包含该分段内容/诊断；
  - 用 fake/injected collector 或 mock 状态验证仅以 `Modules[module].Status` 返回状态：四种 `ModuleOK/ModulePartial/ModuleMissing/ModuleError` 均为 `err==nil`，并分别正常渲染文本；
  - `CollectReport` 全局错误与缺模块记录返回 error（通过可注入 collect 函数或已知失败路径测试）；
  - 临时 root 下调用查询前后目录树快照一致，无 `state`/`delivery`/run 创建。
- [ ] 运行 `go test ./internal/cli -run 'HardwareQuery|RenderModuleText'` 确认失败。
- [ ] 实现：
  - `RenderModuleText` 用 `bytes.Buffer` 调用 `renderModule`，保持与 CLI 一致；GPU 分段直接复用现有 `RenderGPUSectionText`。
  - `BackendQueryHardware` 校验白名单；按 `cfg.Mock` 选择 `contract.ModeMock`/`ModeReal`；调用 `collector.CollectReport(ctx, mode, []string{module})`；若返回 error 或 `report.Modules[module]==nil` 返回 error；`gpuSection` 非空用 GPU 分段渲染，否则单模块渲染；状态原样取 `Module.Status`。为使错误/缺模块分支可测，使用包内可注入变量（如 `var hardwareCollectFn = collector.CollectReport`，仅测试替换）；不改变生产路径。
  - 不调用任何 flow/delivery/manager/Ensure 函数。
- [ ] 运行 `go test ./internal/cli -run 'HardwareQuery|RenderModuleText'` 及 `go test ./internal/cli`。
- [ ] 提交 `internal/cli/rendertext.go internal/cli/backend_seam.go internal/cli/hardware_query_test.go`。

## Task 4: 抽公共压测启动 helper 并新增 `BackendStartStressTool`

**Files:**
- Modify: `internal/cli/stress_cmd.go`, `internal/cli/backend_seam.go`, `internal/cli/stress_cmd_test.go`
- Create: `internal/cli/stress_start_test.go`（若现有测试已能承载 seam 用例则加入现有文件）

**Interfaces:**
```go
// internal/cli（非导出 helper 或导出均可）
func startStressTask(ctx context.Context, rt *runtime, typ string, params task.Params, ids []int, timeoutMin int, configPath string, explicitConfig bool) (task.Task, map[string]string, error)

func BackendStartStressTool(ctx context.Context, cfg SeamConfig, req stress.StartRequest) (taskID string, err error)
```
`startStressTask` 必须依次完成：adapter 查找（`rt.adapters()` 优先，再 `stress.ByName`）→ 写入 `gpu_ids`/`timeout_min` → `adapter.Validate(params)` → `stress.LoadConfig`（`cfg.Config` 非空作显式路径，否则 `stress.DefaultConfigPath`）→ `stress.NewToolResolver(cfg).Resolve(adapter.RequiredTools())` → `adapter.Build` → `rt.manager().Start`。返回创建的任务与 tools map；不等待任务、不做温度/Xid 监控、不 `finishStressTask`、不 `markStressPhaseDone`、不确保 run、不写交付状态。

- [ ] 写失败测试：
  - `BackendStartStressTool` 在 mock 配置返回 `stressMockMessage`；
  - 非法参数/未知工具/不支持工具的字段（如 fieldiag 非空 GPU）返回 adapter/stress 的原始错误文本；
  - 成功启动（用现有 CLI 压测测试的假工具配置/假 resolver 或可注入 runtime 挂钩）返回非空 task ID，`<root>/state/task-*.json` 存在、Type/Params 与 CLI 等价；`<root>/delivery`、`state/delivery-*` 均未创建，Z4 状态未标记、`finishStressTask` 未调用；
  - CLI `aisuan gpu stress` 原有测试全部通过（JSON 输出、`--detach`、取消、失败任务退出码等语义未变）。
- [ ] 运行相应测试确认新测试失败。
- [ ] 重构 `runGPUStress`：保留原有 mock/`--plan` 拒绝、文本/JSON 输出、`--detach`、等待、取消与错误包装；把从 adapter 查找至 `Manager.Start` 的公共段交给 `startStressTask`。保持错误文案 `没有类型为 %q 的压测适配器`、`超时时间不能为负数`、`任务 %s 未成功完成（状态：%s）` 等不变。
- [ ] `BackendStartStressTool` 使用 `req.Params()`、`seamRuntime(cfg)`；`cfg.Mock` 时直接返回 `stressMockMessage`；成功后立即返回 `t.ID`，不调用后续 finish/mark/ensure 逻辑。`ctx==nil` 时使用 `context.Background()`。
- [ ] 运行 `go test ./internal/cli`。
- [ ] 仅提交本任务涉及文件，message `feat: share stress launch path with TUI seam`。

## Task 5: 扩展 TUI Backend 接口与默认实现

**Files:**
- Modify: `internal/tui/backend.go`, `internal/tui/backend_default.go`, `internal/tui/backend_default_test.go`, `internal/tui/fake_test.go`
- Create as needed: `internal/tui/backend_test.go`

**Interfaces (in `internal/tui`):**
```go
type HardwareQuery struct { Module, GPUSection string }
type HardwareResult struct { Status contract.ModuleStatus; Text string }

type TestToolRequest struct {
    Tool        string
    GPUIds      []int
    TimeoutMin  int
    DurationSec *int
    Doubles     bool
    TensorCores bool
    DCGMLevel   int
}

type TaskSummary struct {
    ID, Type, Tool, ToolVersion string
    Status contract.TaskStatus
    StartedAt time.Time
    FinishedAt *time.Time
    ExitCode *int
    Params map[string]any
    LogPath, EvidencePath, Error string
}

type ArtifactInfo struct {
    Name, Path string
    Exists, IsDir bool
    Files int
}
type RunSummary struct {
    Name, Path string
    Artifacts []ArtifactInfo
    ModTime *time.Time
}
type RunDetail struct {
    RunSummary
    DeliveryState *contract.DeliveryState
    StateErr error
}
```
`Backend` 新增：
```go
QueryHardware(ctx context.Context, q HardwareQuery) (HardwareResult, error)
StartTestTool(ctx context.Context, req TestToolRequest) (taskID string, err error)
ListTasks(ctx context.Context) ([]TaskSummary, error)
LoadTask(ctx context.Context, id string) (TaskSummary, error)
ReadTaskLog(ctx context.Context, id string) (string, error)
CancelTask(ctx context.Context, id string) error
ListRuns(ctx context.Context) ([]RunSummary, error)
LoadRun(ctx context.Context, name string) (RunDetail, error)
```
（若现有 `task.Store.ReadLog` 返回 `[]byte` 则适配为 string；保持 spec 7.7 语义。）

- [ ] 扩展 `fakeBackend`：为每个新方法加函数字段或通用返回字段（默认返回空/零值、不 panic），保留既有字段/行为以兼容旧测试；记录调用次数供“只读”“不重复启动”断言。
- [ ] 写失败测试覆盖 defaultBackend：
  - `QueryHardware` 委托 seam，返回 `HardwareResult{Status,Text}`；
  - `ListTasks`/`LoadTask`/`ReadTaskLog` 只调用 `Store.ListReadOnly/Load/ReadLog`，在空 root 或缺失文件后断言 `state/`、`evidence/`、`.lock` 未创建，`running` 任务 JSON 未被改写；
  - `CancelTask` 仅经 `task.Manager.Cancel`（用临时 root 中合法任务或可注入 cancel 函数测试）；
  - `ListRuns` 只列纯数字 run 并填充固定产物存在性/目录计数/ModTime；`LoadRun` 读取当前机器级状态文件：先检查状态文件是否存在（用现有路径 helper 或只读 `os.Stat`，不创建目录），不存在时 `DeliveryState=nil` 且 `StateErr=nil`；存在且合法返回状态；损坏/权限错误返回 `DeliveryState=nil` 且 `StateErr!=nil`，仍保留产物信息；
  - `StartTestTool` 转换为 `stress.StartRequest` 并调用 `BackendStartStressTool`；验证不写 delivery。
- [ ] 运行测试确认失败。
- [ ] 实现 defaultBackend 方法：
  - `QueryHardware`：`cli.BackendQueryHardware(ctx, seamCfg, q.Module, q.GPUSection)`；
  - `StartTestTool`：构造 `stress.StartRequest{Tool:req.Tool, GPUIds:req.GPUIds, TimeoutMin:req.TimeoutMin, DurationSec:req.DurationSec, Doubles:req.Doubles, TensorCores:req.TensorCores, DCGMLevel:req.DCGMLevel}` 并调用 `cli.BackendStartStressTool`；defaultBackend 不补默认级别，表单/CLI 必须已显式给出 `dcgm` 的默认 `4`，`Params()` 对 0/越界报错；
  - `ListTasks/LoadTask/ReadTaskLog` 直接基于 `task.NewStore(root)` 的只读方法（不调用 Manager.List/Show/Logs）；映射完整 `TaskSummary`；
  - `CancelTask` 使用 `task.NewManager(store, task.NewSystemd()).Cancel(...)`（按现有签名适配）；只在此时才允许锁/刷新；
  - `ListRuns` 调 `delivery.ListRunDirs`；固定产物 helper 只 `os.Stat`/目录 `os.ReadDir` 计数，路径相对固定列表：`collect-1/report.json`、`stress-plan.json`、`stress/`、`collect-2/report.json`、`report.pdf`、`config-sheet.json`、`evidence-package.json`、`evidence-package.tar.gz`、`raw/`；不读内容、不改 mtime；`LoadRun` 用只读状态加载（`flow.LoadState` 若无副作用）区分状态不存在/损坏；
  - `RunSummary` 排序沿用 `ListRunDirs`，`ModTime` 取 run 目录 `Info.ModTime`（失败忽略或置 nil）。
- [ ] 运行 `go test ./internal/tui -run 'Backend'` 与 `go test ./internal/tui`（旧 fake 应编译通过）。
- [ ] 提交 `internal/tui/backend.go internal/tui/backend_default.go internal/tui/backend_default_test.go internal/tui/fake_test.go`（及新增测试）。

## Task 6: 五入口主菜单、交付流程二级页与导航层级

**Files:**
- Modify: `internal/tui/app.go`, `internal/tui/menu.go`, `internal/tui/styles.go`（仅新增必要样式，不改主题）
- Modify tests: `internal/tui/menu_test.go`, `internal/tui/logo_test.go`, `internal/tui/flow_integration_test.go`
- Create: `internal/tui/flow_menu.go`, `internal/tui/flow_menu_test.go`

**Behavior:**
- 主菜单五项顺序：`交付流程 [d]`、`测试工具 [t]`、`系统信息 [s]`、`历史日志 [l]`、`退出 [q]`。↑/↓/j/k + Enter；字母键直达；`q` 只在主菜单退出；`Esc` 主菜单无动作；`Ctrl+C` 任意界面退出。
- 保留 `renderLogo`/`logoFits` 的字标规则（仅主菜单显示）；空间足够时保留 AISUAN 字标；空间不足显示 `AISUAN 交付工具链 · TUI` 文本标题。主菜单保留 `[?] 请选择:` 提示与顶部机器/当前 run/完成数/状态文件/运行目录信息。
- 交付流程二级页显示六分区名称/状态/下一分区提示，初始光标指向 `flow.NextPhase`（不存在则第 0 项），支持 `r` 重读状态、↑↓/j/k、Enter 进入现有六个分区页面；`Esc` 返回主菜单。分区页 `Esc` 返回交付流程页并重读状态，不再直接回主菜单；完成/失败/取消后仍停留在分区页，`phaseCompleteMsg` 的写状态逻辑不变。
- 其他三个二级入口先实现页面标题与返回/退出路由；其业务内容在 Task 7–11 分别加入（本任务不实现业务 I/O）。

**Architecture:**
```go
type screen int
const (
    screenMain screen = iota
    screenFlow
    screenSystem
    screenGPU
    screenTools
    screenToolForm
    screenTaskLog
    screenHistory
    screenRuns
    screenRunDetail
    screenTasks
    screenPage // 六个现有交付分区页面
)
```
将 `screenMenu` 重命名/迁移为 `screenMain`；`appModel` 增加各屏幕模型/光标/待处理异步页的字段。新增可选接口 `escHandler interface { HandleEsc() (consumed bool, cmd tea.Cmd) }` 用于输入态先取消编辑；`Esc` 路由集中按当前 `screen` 返回父级，保留各列表离开时选择位置（从工具/历史返回等）。`r` 在交付流程/系统/菜单上的语义按各页定义。

- [ ] 写失败测试：主菜单五项与初始光标 0；`d/t/s/l/q` 路由；`q` 在次级页不退出而仅在主菜单发 `tea.Quit`；Enter 进交付流程；图标/字标在宽/窄终端行为；Esc 层级（主→无；分区→交付→主）。更新现有 `flow_integration_test.go` 的驱动顺序为先 `d` 进交付流程再 Enter 分区，完成后 Esc→交付→主；保留六分区完成/状态落盘断言。
- [ ] 运行 `go test ./internal/tui -run 'Menu|Logo|Flow|Esc'` 确认失败。
- [ ] 实现五入口菜单与 `flowMenuModel`；移动原 `renderMenuBody` 的六分区列表逻辑到 flow_menu，保留现有中文状态/徽标样式；主菜单错误提示与 `r` 重载状态保留。确保旧测试用到的辅助输出仍能按新层级更新。
- [ ] 实现 `screen` 路由与 Esc 层级；分区页 `openCurrent` 改为从交付流程页进入；`phaseCompleteMsg` 与 `completePhase` 不改变落盘语义。
- [ ] 用 `go test ./internal/tui` 全包回归并修正旧断言（只改与导航层级相关的断言，不改分区功能断言）。
- [ ] 提交 app/menu/flow_menu 及对应测试（仅本任务文件）。

## Task 7: 系统信息菜单、GPU 子菜单与只读查询结果页

**Files:**
- Create: `internal/tui/system.go`, `internal/tui/system_test.go`
- Modify: `internal/tui/app.go`, `internal/tui/pages_common.go`（如添加滚动/布局 helper）, `internal/tui/fake_test.go`

**Behavior:**
- 系统信息二级菜单九项按固定顺序：处理器 CPU、内存 Memory、磁盘 Disk、网络 Network、GPU 显卡（带 `▸` 标记）、BMC 管理控制器、RAID 阵列、OEM 厂商信息、电源 PSU；无“全部硬件/--all”入口。↑↓/j/k、Enter、Esc 回主菜单、`r` 回主菜单层级不定义。
- GPU 二级菜单五项固定顺序：GPU 基础信息 / NVLink 链路状态 / GPU 互联拓扑 / P2P 通信矩阵 / ECC 错误统计（模块名 `gpu`，分段 `info/nvlink/topo/p2p/ecc`），`Esc` 回系统信息菜单。
- 选中硬件后立即进入结果页：标题 `系统信息 › <硬件>`（GPU：`系统信息 › GPU 显卡 › <分段>`）；初始正文显示 `状态: 采集中…`；异步调用 `Backend.QueryHardware`。四种模块级状态显示为 `完成/部分异常/缺失/失败` 并展示返回的渲染文本；全局 error 显示 `状态: 失败` + 原始错误文本，不隐藏/不闪退。
- 结果页支持 ↑/↓/j/k、PgUp/PgDn 滚动；`r` 重新查询（查询中忽略并提示“正在查询”）；`Esc` 回系统信息菜单（GPU 分段回 GPU 子菜单）；旧请求响应必须按页面实例+请求令牌丢弃。新查询进入 loading 时不保留旧结果冒充新结果。
- 所有页面共用顶部 `renderTopBar`（机器/当前 run/状态/时间信息；现有 `View` 对 `screenPage` 已包 topbar，扩展所有新 screen）。结果文本只来自后端，不在 TUI 重算表格。
- 无写操作：不调用 `BackendCollect`/`BackendEnsureRun`/`flow.SaveState`/任何 manager。

**Interfaces:** 页面模型至少：
```go
type hardwareResultPage struct {
    module, section, title string
    loading bool
    result *HardwareResult
    err error
    token uint64
    offset int
    width, height int
    parent screen
}
type hardwareQueryMsg struct { token uint64; result HardwareResult; err error }
```
启动查询时递增 token；修改/离开页面时递增 token 或使 `active` 失效；`tea.Cmd` 捕获请求 token 与背景 context（不阻塞事件循环）。

- [ ] 写失败测试（fake backend 返回注入结果/延迟消息）：
  - 菜单项数量/顺序/GPU `▸`；GPU 子菜单五项语义映射；Esc 从 GPU→系统→主，从结果→对应父级；
  - Query 触发后 loading 文案；四个 `contract.ModuleStatus` 各映射文案并显示 Text；全局 error 显示失败+原文；`r` 只触发一次新查询；loading 时 `r` 被忽略并提示；旧 token 响应被丢弃；上下文取消/离开页面后响应不改变当前屏幕；
  - 长文本按宽高裁剪并可滚动；窄终端不 panic；结果页不调用任何写入型后端方法（fake 调用计数为 0）；
  - 默认后端联调测试（mock seam）验证查询后 `<root>/state`、`<root>/delivery` 未初始化、run 不存在。
- [ ] 运行 `go test ./internal/tui -run 'System|Hardware|GPU'` 确认失败。
- [ ] 实现 system/gpu 菜单与结果页；复用 `splitLines`、`scrollWindow`、`scrollIndicator` 与现有样式；按 `WindowSizeMsg` 重新计算裁剪/滚动 offset。窗口尺寸消息要在所有新 screen 转发给当前页。
- [ ] 运行 `go test ./internal/tui`。
- [ ] 提交 system.go/system_test.go 及相关路由/fake 改动。

## Task 8: 测试工具列表与参数表单（含确认/异步启动）

**Files:**
- Create: `internal/tui/tools.go`, `internal/tui/tool_form.go`, `internal/tui/tools_test.go`
- Modify: `internal/tui/app.go`, `internal/tui/fake_test.go`, `internal/tui/pages_common.go`（共用显示名若需要）

**Behavior & data:**
- 测试工具二级菜单五项顺序与显示名：`gpuburn`→GPU Burn 压力测试、`nvbandwidth`→NVBandwidth 带宽测试、`dcgm`→DCGM 诊断、`nccl-test`→NCCL 性能测试、`fieldiag`→FieldDiag 现场诊断。↑↓/j/k、Enter、Esc 回主菜单。
- 表单字段与默认：
  - `gpuburn`：GPU 编号（空）、时长秒（可空）、超时分钟（0）、`doubles`（关）、`tensor_cores`（关）；
  - `nvbandwidth` / `nccl-test`：GPU 编号（空）、超时分钟（0）；
  - `dcgm`：GPU 编号（空）、诊断级别（默认 `4`）、超时分钟（0）；
  - `fieldiag`：仅超时分钟（0），不显示/不发送 GPU 编号。
- 操作：↑↓/j/k 在字段与“开始”按钮间移动（焦点可见）；Enter 在文本字段进入编辑、在开关切换、在“开始”校验；编辑态输入可打印字符/退格，Enter 结束编辑（保留已输入值），Esc 第一次仅退出编辑态，第二次返回工具列表。空 GPU 输入→`[]int{}`；时长为空→`DurationSec=nil`；超时可为 0、拒绝负数；时长仅 ASCII 正整数字符串；级别仅整数 1–4；无效输入在原字段位置显示与 CLI 一致的错误且保留表单内容。
- 点击“开始”先同步校验，再显示内联确认 `确认开始？ y 确认 / n 取消`（默认取消，Enter/Esc 等同于取消）；只有 `y` 触发 `Backend.StartTestTool`。提交中显示 `正在预检并启动任务…` 并禁用重复提交（包括重复 Enter/y/切页）；成功后进入任务日志页（标题前缀 `测试工具 › <显示名> · 任务 <id>`），提示任务 ID 与“可在历史日志 › 压测任务再次查看”；失败留在表单、保留已输入值并显示完整错误；成功页的 Esc 返回测试工具列表。离开表单后迟到响应按请求令牌丢弃。
- `TestToolRequest` 构造与 `stress.NewStartRequest` 同默认（dcgm level 从输入解析；其余字段按上面规则）。不要直接把 raw 输入写进任务参数；最终参数由后端 `Params()` 构造。

- [ ] 写失败测试：
  - 工具列表显示名/顺序/Enter/Esc；各工具表单字段集合与默认值；
  - 合法/非法输入矩阵（GPU 空/有效/空段/负数/重复/非数字，duration 空/`0`/非数字/负数/`5`，timeout `-1`/`0`/`30`，dcgm 级别 `0/1/4/5/abc`）；断言只发送适用字段、fieldiag 无 GPU 字段且 `GPUIds` 为空；
  - 表单编辑态 Esc 第一次不返回、第二次返回；确认默认取消（n/Enter/Esc 不调用 backend）；y 仅调用一次 `StartTestTool`；成功切换到任务日志页且携带 task ID、显示提示；失败保持表单值、显示原始错误；提交中重复按键不再调用；离开页面后迟到响应不创建/切换页面；
  - fake backend 记录 `StartTestTool` 调用且断言未调用 `StartStress`/`StartStressPlan`/`BackendEnsureRun`（只读边界）。
- [ ] 运行 `go test ./internal/tui -run 'Tool|Form'` 确认失败。
- [ ] 实现 tools 菜单、表单模型与请求校验；使用 `stress.ParseGPUIDs` 保证与 CLI 一致；用本地 `validateToolForm` 纯函数便于表驱动测试，返回 `TestToolRequest`。
- [ ] 实现 `tea.Cmd` 启动流程，处理 `toolStartMsg{token, taskID, err}`；成功切换到 `screenTaskLog` 并传递任务 ID/显示名/origin/标题与“可在历史日志 › 压测任务再次查看”提示（最小状态渲染标题与 loading，Task 9 接入完整日志/取消逻辑）。
- [ ] 运行 `go test ./internal/tui`。
- [ ] 提交 tools/tool_form 及对应测试、路由改动。

## Task 9: 共用任务日志页（读取、滚动、轮询、取消确认）

**Files:**
- Create: `internal/tui/task_log.go`, `internal/tui/task_log_test.go`
- Modify: `internal/tui/app.go`, `internal/tui/fake_test.go`

**Behavior:**
- 可被测试工具成功路径（祖先返回测试工具列表）与历史任务列表（返回任务列表）复用；标题 `测试工具 › <tool> · 任务 <id>` 或 `历史日志 › 压测任务 › <id>`。进入时异步 `LoadTask` + `ReadTaskLog`，显示 loading，随后 summary+log；读取失败显示原始错误并保留 `r`。
- 摘要显示：任务 ID、类型显示名与原始 Type、humanized 状态（现有 `Status.Label()` 口径）、开始/结束时间（如有）、工具/版本（如有）、退出码（如有）、Params 可读摘要（已知 `gpu_ids/timeout_min/duration_sec/doubles/tensor_cores/level`，未知键按稳定格式化保留不丢）、日志/证据路径（TaskSummary 有则显示）。
- 日志正文读取只读，空字符串显示 `日志尚未生成/为空`，文件缺失/权限错误显示原因，不创建文件/目录。滚动：↑↓/j/k、PgUp/PgDn；默认 follow 末尾；向上滚动后停止强制跟随并保持视口，新日志不跳动；滚到底部恢复 follow；窗口大小变化重算裁剪。`r` 手动刷新。
- 运行中（`running`；含可能 `pending` 按现有状态定义确认）按可注入 `TickInterval`（默认 1s）轮询重读任务和日志；进入终态（`completed/failed/canceled/timeout/interrupted/needs_review`）后不再调度 tick。仅在页面当前且未离开时生效，旧 token/tick 消息丢弃。
- `c` 仅当当前状态为 running 时显示/可用：弹出内联 `确认取消任务 <id>？ y 确认 / n 返回`（默认返回；Enter/Esc 等同 n）；n 取消确认不发请求；y 异步调用 `Backend.CancelTask`，期间显示 busy 防重复；成功/失败都刷新/显示原始错误，成功后以只读重读状态，不假设终态已变。非 running 时 `c` 不打开确认。取消是本分支唯一任务写操作。
- `Esc`：确认态先关闭确认；否则返回来源页（测试工具列表或任务列表），不自动退回。

- [ ] 写失败测试：
  - loading→摘要/正文渲染；字段缺失时的占位；known/unknown params 摘要；空日志和读取错误文案；
  - tick 注入：running 时每次 tick 重读，到终态后不再产生新 tick/读取；离开页面后旧 tick/响应忽略；
  - follow 滚动：初始在底；上滚后新数据不改变 offset；滚到底恢复跟随；PgUp/PgDn/窗口 resize；
  - 取消：非 running 无确认；running `c` 显示确认，n/Enter/Esc 不调用；y 仅调用一次，busy 时重复 y 无效；CancelTask 错误原样显示；成功触发只读刷新；Esc 源返回正确；
  - fake backend 断言日志页仅调用 LoadTask/ReadTaskLog/CancelTask，不调用任何 Manager/状态/交付写入；路径对应的临时目录文件树不变。
- [ ] 运行 `go test ./internal/tui -run 'TaskLog'` 确认失败。
- [ ] 实现 `taskLogPage` 及 `taskLogMsg/taskLogTickMsg/taskCancelMsg`（token、loading、tickSeq）；定时器使用 `tea.Tick(interval, ...)`，离开页面/终态后不重排。Params 摘要用稳定排序遍历 map。复用 `splitLines/scrollWindow/scrollIndicator`。
- [ ] 接入 Task 8 成功路径；运行 `go test ./internal/tui`。
- [ ] 提交 task_log.go/task_log_test.go 与接入改动。

## Task 10: 历史日志菜单、历史运行列表与详情

**Files:**
- Create: `internal/tui/history.go`, `internal/tui/runs.go`, `internal/tui/runs_test.go`
- Modify: `internal/tui/app.go`, `internal/tui/fake_test.go`

**Behavior:**
- 历史日志二级菜单三项：`历史运行`、`压测任务`、`返回`（或仅两项+Esc 返回；按 spec 实现三项，Enter 返回=回主菜单）；↑↓/j/k、Enter、Esc 回主菜单。
- 历史运行列表异步 `Backend.ListRuns`：loading→ready/empty/error；空列表/不存在显示 `尚无交付运行记录`，读取/损坏错误显示带路径原始文本并可 `r` 重试。每项显示 run 名（如 `002`）、run 绝对路径、固定产物摘要（`采集1/计划/压测/采集2/报告` 的 ✓/✗/目录计数，不使用“完成”状态词）、ModTime（有则显示）；按后端 desc 顺序。↑↓/j/k、Enter 进详情、`r` 刷新、Esc 回历史菜单；刷新后保留合法 cursor，返回详情后恢复原 cursor。
- 历史运行详情异步 `Backend.LoadRun(runName)`；标题 `历史日志 › 历史运行 › <run>`；显示：
  - run 名与绝对路径；
  - 明确标注“状态文件为机器级共享，不是该 run 的独立状态”，展示当前 `DeliveryState` 六分区状态/详情/taskID；状态不存在显示 `尚无状态记录（显示为待执行）`；状态读取错误 `StateErr` 显示原始错误不隐藏；
  - 固定产物列表：`collect-1/report.json`、`stress-plan.json`、`stress/`（目录文件数/空）、`collect-2/report.json`、`report.pdf`、`config-sheet.json`、`evidence-package.json`、`evidence-package.tar.gz`、`raw/`（目录文件数/空）；存在/缺失/目录 N 文件或空；Z1 说明 `环境预检无独立文件产物`。不读取大文件内容、不修改 mtime、不创建任何文件。
  - 支持 ↑↓/j/k/PgUp/PgDn 滚动（详情可能超屏）、`r` 重读详情、`Esc` 回列表。无重跑/删除/清理/生成报告入口。
- 历史任务入口（Task 11）后续接入；Task 10 先把 `压测任务` 指向仅显示标题/loading 的最小任务列表状态，Task 11 实现枚举与渲染。

- [ ] 写失败测试：
  - 历史菜单项与 Esc 父级；runs 空态不触发任何写；列表加载成功/错误、排序展示、产物摘要在存在/缺失/目录空/非空下的文本；r 后再调用一次 ListRuns；Enter 进入 detail、Esc 回列表且 cursor 保留；
  - detail 读取：显示机器级警告、六分区状态和 taskID；state 缺失/损坏两种分支；固定 9 个产物存在与缺失、目录计数；窗口滚动；r 刷新；旧请求响应被忽略；
  - 用临时目录快照断言浏览 runs 列表/详情前后文件树/mtime 完全不变；fake backend 只调用 ListRuns/LoadRun；
  - 列表/详情 I/O 异步（loading 状态可见、Enter 不阻塞、离开后响应丢弃）。
- [ ] 运行 `go test ./internal/tui -run 'History|Runs'` 确认失败。
- [ ] 实现 history 菜单、runs 列表页和详情页；复用顶栏/滚动/状态标签/空态样式；产物标签从 `RunSummary.Artifacts` 的名称/目录计数渲染，不自行重新 Stat（仅后端负责存在性）。详情展示的 state 来自 `RunDetail`。
- [ ] 运行 `go test ./internal/tui`。
- [ ] 提交 history.go/runs.go/runs_test.go 及路由/fake 改动。

## Task 11: 历史压测任务列表并接入共用日志页

**Files:**
- Create: `internal/tui/task_list.go`, `internal/tui/task_list_test.go`
- Modify: `internal/tui/history.go`（替换最小任务列表状态）、`internal/tui/app.go`, `internal/tui/fake_test.go`, `internal/tui/tools_test.go`（如入口路由需要）

**Behavior:**
- 历史日志 → `压测任务` 进入任务列表，异步 `Backend.ListTasks`；loading→ready/empty/error。空态 `尚无压测任务`（缺失目录不创建）；损坏/权限错误显示含路径原文并可 `r`。列表保留后端顺序（StartedAt desc、同时间 ID desc）。
- 每项：完整任务 ID 或可辨识短 ID+完整 ID 详情、工具显示名与 Type、humanized 状态、开始时间、结束时间（如有）。浏览为持久化快照：不查询 systemd、不将 stale running 改为 interrupted、不生成证据/日志。`r` 手动刷新；↑↓/j/k、Enter 进入共用任务日志页（origin 历史任务列表），日志页 Esc 回任务列表并保留 cursor；列表 Esc 回历史菜单。刷新后 cursor 尽量保持（在范围 clamp）。
- 取消只在任务日志页用户确认后调用 Manager.Cancel（Task 9）；任务列表本身无取消/删除。

- [ ] 写失败测试：
  - 空 root 显示空态且全树不变（`state`/`evidence`/lock 不存在）；含任务文件的临时 root 显示默认顺序与字段（含工具/状态/时间/结束时间可选）；bad JSON 文件显示错误含路径，r 重试；
  - Enter 进入任务日志页且传正确 task ID/origin；Esc 回列表保留 cursor；后台修改任务 JSON 后 `r` 刷新不自动改写 running；
  - 列表加载期间离开/旧响应丢弃；fake backend 只调用 ListTasks，不调用 CancelTask；临时文件快照不变。
- [ ] 运行 `go test ./internal/tui -run 'TaskList'` 确认失败。
- [ ] 实现 `taskListPage` 与 `Backend.ListTasks` 调用；历史菜单的“压测任务”指向该页；复用 `taskLogPage` 和来源枚举。
- [ ] 运行 `go test ./internal/tui`。
- [ ] 提交 task_list.go/task_list_test.go 及入口路由改动。

## Task 12: 集成验收、文案/帮助与全量验证

**Files:**
- Modify: `internal/tui/app.go`（`tui` 命令 Short/Long 如仍描述“六分区”则更新为五入口/层级说明；不改变 flags）
- Create/Modify: `internal/tui/integration_test.go`（跨分支导航/只读/异步集成测试）
- No changes to unrelated files.

- [ ] 添加集成测试覆盖：
  - 主菜单五入口 → 每个二级 → 结果/详情 → Esc 逐层返回；`q` 只在主菜单退出，Ctrl+C 任意时刻退出；
  - 六分区既有流程在新层级下完成并落盘，重启后仍能恢复到正确下一分区；
  - 系统信息查询全流程不写状态/不创建 run；测试工具启动成功只经 Manager.Start、不写 Z4/流程状态；任务日志轮询到终态停止；
  - 历史 runs/tasks 浏览全流程文件树和 mtime 不变；显式确认取消才触发 Manager.Cancel；
  - 窄/宽终端、长内容滚动、陈旧异步响应不污染当前页面。
- [ ] 更新 `Command()` 文案中有关“六分区”的自述（若存在），保留 `--machine/--run/--root` 参数与行为。
- [ ] 运行 `gofmt -w` 本任务涉及文件；`go vet ./...`；`go test ./internal/stress ./internal/cli ./internal/task ./internal/delivery ./internal/tui`；最后运行 `go test ./...`。
- [ ] 检查 `git diff --check` 与 `git status --short`，确认既有无关脏文件未被修改/回退；本任务提交只包含列出的 TUI/接入层文件。
- [ ] 对照 spec 验收清单逐项核对并在最终答复报告命令结果与任何未解决风险。
