# AISUAN 交付工具链 TUI：五入口主菜单、系统信息、测试工具与历史日志设计

日期：2026-12-23
范围：`internal/tui/`、TUI 与现有 CLI/任务/交付层之间的只读/接入层（`internal/cli/backend_seam.go` 及必要的小型 helper、`internal/delivery` 只读列表 helper），以及对应测试。
状态：待批准（五入口信息结构已由用户确认；本文细化交互、数据来源、边界与验收）

> 变更说明（2026-12-25）：默认首屏、硬件顺序与主菜单顺序由 [`2026-12-25-tui-system-info-default-design.md`](../specs/2026-12-25-tui-system-info-default-design.md) 更新，其余页面与约束仍适用。

## 1. 背景与意图

`aisuan` 的命令行交付能力已经成形：Z1–Z6 交付流程（环境预检/硬件采集/压测准备/压测执行/复核/报告）、`aisuan --cpu/--memory/...` 硬件查询、`aisuan gpu ...` 只读 GPU 分段查询、`aisuan gpu stress ...` 单工具压测/诊断、`aisuan gpu task ...` 任务与日志，以及可被 CLI 与 TUI 共用的 `internal/cli/backend_seam.go` 接入层。

当前 TUI 只有“六分区”单层主菜单，把这些交付流程页面直接放在首屏，既没有承载其他 CLI 能力的入口，也没有历史记录查看入口。用户参考旧版 aisuan TUI 的菜单层级后，已确认新的五入口结构：

```text
aisuan tui
├── 交付流程 [d]        ← 沿用现有 Z1–Z6 六分区
├── 测试工具 [t]        ← 单工具压测/诊断入口
├── 系统信息 [s]        ← 九个独立硬件查询入口
├── 历史日志 [l]        ← 历史 run、压测任务及日志
└── 退出 [q]
```

**为什么做**：让 TUI 成为交付工具链的完整终端入口——保留现有六分区流程，同时把已经成熟的 CLI 只读查询、压测/诊断工具和日志查看以一致、非破坏性的方式带入 TUI；系统信息必须按硬件独立查询，不再把 CPU 与内存、磁盘与网络合并；GPU 的五个查询分段收在 GPU 条目下；整体全屏交互，保留 AISUAN 字标和 `[?] 请选择:` 选择提示。

**边界**：本设计只做 TUI 及其接入层，不改变现有 CLI 命令、输出格式、状态文件格式、任务格式或报告产物；新页面复用现有 adapter、collector、渲染器和任务管理器，不另造一套口径。

## 2. 目标 / 非目标 / 反目标

### 目标

1. **一级主菜单**：五个入口（交付流程 / 测试工具 / 系统信息 / 历史日志 / 退出），支持 `d/t/s/l/q` 快捷键直达与 ↑/↓/j/k + Enter 选择；保留 AISUAN ANSI 字标（仅主菜单）和 `[?] 请选择:` 提示；顶部保留机器、当前运行、状态文件信息。
2. **交付流程**：新增“交付流程”二级菜单承载现有 Z1–Z6 六个分区页面；页面行为、状态落盘、报告产物与 CLI 共用逻辑保持不变。`Esc` 从分区页返回交付流程菜单，再返回主菜单。
3. **测试工具**：提供 gpuburn / nvbandwidth / dcgm / nccl-test / fieldiag 五个工具入口；每个工具提供参数表单，默认值、参数校验、工具解析、adapter 预检和 systemd 任务启动与 `aisuan gpu stress <tool>` 一致；启动后进入该任务日志页；可查看状态、跟随日志、经确认后取消运行中的任务。独立工具任务**不**标记 Z4、不运行交付计划温度监控、不写 Xid 证据、不写交付状态。
4. **系统信息**：九个硬件独立入口（CPU / 内存 / 磁盘 / 网络 / GPU / BMC / RAID / OEM / PSU）；GPU 下钻 CLI 的五个分段（info / nvlink / topo / p2p / ecc）。每次查询只读取并渲染所选硬件，不创建 run、不写交付状态、不写任何文件产物；结果表格/原始输出直接沿用 CLI 渲染。
5. **历史日志**：二级菜单含“历史运行”和“压测任务”。历史运行列表按 run 编号展示产物摘要，进入后展示路径、产物存在性和当前机器级六分区状态；压测任务列表展示任务状态，进入后查看详情和日志。历史浏览不修改交付状态或 run 目录。
6. **一致的全屏交互**：滚动、返回、刷新、错误提示、空态、加载态、终端尺寸变化、异步操作不阻塞界面；新页面在 Enter/Esc/r/↑/↓/j/k/PgUp/PgDn 等基础操作上保持一致，并在底部显示当前可用按键。
7. **可验证**：补充导航、只读语义、参数一致性、任务启动/日志/取消、历史列表/详情的单元与集成测试，并保证现有 TUI 与 CLI 测试通过。

### 非目标

- 不修改现有 CLI 的标志、子命令、JSON/文本输出、渲染表格列顺序或退出码；不替换 CLI 的压测计划管线。
- 不新增存储 schema、不把机器级交付状态改成每 run 独立状态、不迁移旧状态文件、不改任务 JSON 格式；不自动清理 run/任务/日志。
- 不增加“全部硬件（--all）”总览项，不把 GPU 五个分段平铺到系统信息一级，不在系统信息里提供写操作/一键采集。
- 不重做现有 Z1–Z6 页面的表单、采集选择、复核、报告生成逻辑；不重写交付状态机。
- 不新增主题/配色系统、鼠标支持、搜索/过滤/排序面板、分页组件或日志轮转。
- 不自动删除/重跑历史运行，不从历史页生成报告或修改产物；不提供任务删除。
- 不新增后台守护进程；测试任务仍通过现有任务管理器/systemd 托管，TUI 退出后任务可按既有语义继续运行。
- 不移植旧版 aisuan 的 Shell 菜单脚本或 `dialog` 调用；旧界面只作为信息层级与选择提示的参考。
- 不给系统信息/测试工具制造 mock 数据或占位成功；缺少工具、无权限、不支持架构等错误必须原样显示。

### 反目标

- 浏览系统信息或历史时修改状态文件、创建 run/产物，或“顺手”刷新状态落盘。
- 测试工具启动后误触发 `finishStressTask`（温度监控、Xid、计划跟随）、`markStressPhaseDone` 或 Z4 状态更新。
- 在 TUI 中重新实现一份硬件表格格式、GPU 工具参数规则或任务管理逻辑，与 CLI 产生口径漂移。
- 把机器级状态显示成某个历史 run 的独立状态；把产物存在等同于分区完成。
- 用假数据、空白成功页或静默吞错掩盖采集/启动失败。
- 用旧版菜单替换现有六分区页面，导致现有分区功能或测试回归。

## 3. 约束

- **Go 与依赖**：Go 1.27.5；沿用现有 `bubbletea v1.3.11`、`bubbles v0.20.0`、`lipgloss v1.1.0`、`cobra v1.10.2`；不引入新依赖。
- **全屏与 TTY**：沿用 `tea.WithAltScreen()` 与无 TTY 提示；`aisuan tui` 的 `--machine/--run/--root` 参数语义保持不变。
- **路径与配置**：默认 `Root=/var/lib/aisuan`；交付 run 在 `<root>/delivery/<machineID>/<纯数字编号>/`；状态文件 `<root>/state/delivery-<machineID>.json`；任务状态文件在 `<root>/state/task-*.json`、任务证据与日志在 `<root>/evidence/<taskID>/run.log`（现有 `task.Store` 布局，不是 `<root>/tasks/...`），由现有 `task.Store`/`task.Manager` 管理，不另选目录。
- **只读硬约束**：
  - 系统信息查询禁止调用 `BackendCollect`、`BackendEnsureRun`、`delivery.NewRunDir`、`flow.SaveState`、任务启动等任何会写状态/产物的路径，只调用 `collector.CollectReport` 和现有渲染函数；GPU 分段只改变渲染范围，不写文件。
  - 历史运行列表/详情只读 `delivery` 目录内容与状态文件；不得创建缺失文件、不改 mtime、不标记状态。
  - 历史任务浏览严格只读：默认通过 `task.Store` 的只读读取（任务 JSON 与 run.log）实现，不调用会 `Ensure()` 创建目录/锁文件或把 running 改写为 interrupted 的 `Manager.List/Show/Logs`；不得创建缺失目录/任务/证据/空日志，不得修改任务或交付状态、run 目录或 `flow.State`。只有用户显式确认取消运行时任务才调用 `Manager.Cancel`，这是该分支唯一的任务状态写操作。
- **CLI 一致性**：测试工具启动必须复用与 `aisuan gpu stress` 相同的工具解析、adapter 校验/预检/命令构建和任务启动路径；公共部分抽到共享 helper，CLI 行为回归测试必须保持。
- **平台实际情况**：适配器工具缺失（nvidia-smi、gpu_burn、dcgm、fielddiag、partnerdiag 等）、不支持架构或权限不足时，TUI 显示原始错误并允许重试/返回；不得自行降级成假数据。
- **交互环境**：全屏布局按终端宽高渲染；小终端保留可用性（主菜单字标按现有 `logoFits` 规则隐藏时，纯文本标题仍显示，不出现空白/崩溃）；新页面在编辑输入态下 Esc 先取消编辑，再按 Esc 才返回上级。
- **代码现状保护**：工作区存在与本任务无关的既有改动（`web/src/views/NodesView.vue`、`web/src/components/NodeDetailDrawer.vue`、`internal/gfserver/dist`、`acceptance/logo-acceptance` 等），不得修改或回退。
- **不阻塞事件循环**：硬件采集、工具预检/启动、任务列表/日志读取等外部 I/O 在 `tea.Cmd` 中异步执行；快速连按不重复提交；离开页面后到达的旧响应必须丢弃。

## 4. 方案比较与决定

- **方案 A：只把新入口追加到现有首屏六分区列表下方**。改动最小；但首屏混放“有状态的交付流程”和“只读/独立工具”，需要滚动且违背已确认的五入口结构，系统信息/测试工具仍无二级空间。作废。
- **方案 B（采用）：五入口主菜单 + 二级菜单 + 复用现有六分区页面与接入层**。
  - 主菜单拆出交付流程入口，交付流程二级页保留现有六分区；系统信息/测试工具/历史日志各自二级页；页面以层级返回。
  - 优点：符合已确认结构；复用现有后端、页面与 CLI 渲染，职责清晰；只读与独立工具边界可通过接入层集中约束；后续可继续扩展二级菜单。
  - 代价：需要新增多页面状态/导航栈与 Backend 方法；需要把现有页面的 `Esc` 返回目标从“主菜单”改为“交付流程菜单”；主菜单/帮助文案与相关测试需更新。
- **方案 C：按旧版 aisuan 菜单外观重写 TUI，直接调用 CLI 命令并截取 stdout**。视觉接近旧版；但丢失现有全屏状态页、滚动/输入体验，子进程/环境耦合重，参数与只读语义难保证，属高风险重写。作废。

**决定**：采用 B。用户已确认五入口结构及“系统信息九个硬件独立 + GPU 五分段在 GPU 下；系统信息只读不写状态；保留 AISUAN 字标与 `[?] 请选择:` 提示；GPU 收在 GPU 条目下；首版不设全部硬件入口”的约束。旧版参考仅用于菜单层级与提示风格，代码与结构以现代 Bubble Tea 页面为准。

## 5. 现状（改造起点）

- `internal/tui/app.go`
  - `Config{Root, MachineID, RunID, Backend, Now, TickInterval}`；`normalized()` 默认 Root、主机名、`time.Now`、默认 backend。
  - `appModel{cfg, state, loadErr, cursor, page, screen, notice, width, height}`；`screenMenu` 目前只对应六分区主菜单；`screenPage` 为相册页。
  - `Update` 全局处理 WindowSize、`phaseCompleteMsg`、Ctrl+C；`screenPage` 下把 `Esc` 直接切回 `screenMenu` 并重读状态；其余按键传给 page。
  - `completePhase` 走 `flow.MarkPhase`+`flow.SaveState`，保留 TaskID/review；`openCurrent` 直接把六个 phase 映射到对应页面；`NewApp` 把光标定位到 `flow.NextPhase`。
  - `runTUI` 检查 TTY，`tea.NewProgram(NewApp(cfg), tea.WithAltScreen(), ...)`；`Command()` 提供 `aisuan tui` 及 `--machine/--run/--root`。
- `internal/tui/menu.go`：`renderTopBarInfo` 显示机器/当前 run/完成数/状态文件/运行目录；`renderMenuHeader` 在空间足够时显示 `renderLogo` 字标，副标题当前为“交付工具链 · TUI 六分区”；`renderMenuBody` 渲染六分区状态列表与“下一分区”提示，底部提示 `↑/↓ 或 j/k 选择 · Enter 进入分区 · r 重新加载状态 · q 退出`。
- `internal/tui/logo.go` / `styles.go`：ANSI Shadow AISUAN 块字标（`renderLogo` 受宽高门限）、现有 lipgloss 配色与徽标样式，必须保留视觉语言。
- 现有六分区页面：`precheck.go`（Z1）、采集页（Z2/Z5，含采集进度与滚动）、`stressprep.go`（Z3）、`stress.go`（Z4，含计划进度、采样温度/功耗、超限停测与 `c` 取消）、复核页、`report.go`（Z6）；`pages_common.go` 提供 `splitLines`、`scrollWindow`、`scrollIndicator`、`stressToolDisplayName`、`stressToolTypes`、`moduleDisplayName`。
- `internal/tui/backend.go`：`Backend` 接口包含 `Precheck/Collect/LoadStressPlan/SaveStressPlan/StartStress/StressPlanProgress/StressStatus/SampleStress/CancelStress/LoadCollectReport/SecondCollect/GenerateReport/LoadReportResult`。
- `internal/tui/backend_default.go`：`defaultBackend` 委托 `internal/cli` 的 `Backend*` seam；压测启动走 Track A 计划管线（`BackendStartStressPlan`，带温度/功耗监控与 Xid）；现有 `startPlanFn` 注入模式可直接借鉴到测试。
- `internal/cli/backend_seam.go`：`SeamConfig{Root, MachineID, Mock, JSON, Config, Now}`，`seamRuntime/seamOpts/seamCmd`；现有 `BackendPrecheck`、`BackendCollect`、`BackendEnsureRun`、`BackendLatestRun`、`BackendSaveStressPlan`、`BackendStartStressPlan`、`BackendSecondCollect`、`BackendReview`、`BackendReport`、`BackendFlowStatus`。**尚无只读硬件查询和单工具启动 seam。**
- `internal/cli/root.go`：`--cpu/--memory/--disk/--network/--gpu/--bmc/--raid/--oem/--psu/--all` 通过 `collector.CollectReport(ctx, mode, []string{...})` 取报告，再用 `renderReport`/`renderGPUModuleSection`/`RenderReportText` 输出；GPU 子命令 `info/nvlink/topo/p2p/ecc` 通过 `runGPU` 收集 `gpu` 模块后按分段渲染，返回 `ExitPartial` 但不修改状态。
- `internal/cli/stress_cmd.go`：`stressOpts{gpuIDs, timeout, detach, plan}` 公共标志；`runGPUStress(...)` 统一解析 `--gpu-ids`、校验 `--timeout >= 0`、查 adapter、`adapter.Validate`、加载压测配置、`toolresolver.Resolve`、`adapter.Build` 预检、`Manager.Start`，之后才做 JSON/detach/等待/`finishStressTask`。
  - 工具参数：gpuburn 可选正整数时长（`duration_sec`）、`--d`（`doubles`）、`--tc`（`tensor_cores`）；dcgm 级别 1–4 默认 4（`level`）；nvbandwidth/nccl-test/fieldiag 无特有参数；fieldiag 不接受非空 `gpu_ids`。
  - `stress.ParseGPUIDs` 规则：空白→空列表；逗号分段；拒绝空段、非数字、负数、重复 ID 与溢出。
- `internal/task/`：`Manager.List/Show/Logs/Cancel/Refresh`、`Store.List/ReadLog/LogPath/EnsureEvidence` 等现成读取与取消能力；任务状态含 pending/running/completed/failed/canceled/timeout/interrupted/needs_review；任务日志/证据由任务层管理。
- `internal/delivery/run.go`：`DeliveryBase` 按机器分目录；`NewRunDir` 创建下一个数字序号（`001`、`002`…）及 `raw/`、`stress/`、`collect-1/raw/`、`collect-2/raw/`；`LatestRun`/`ResolveRun`；**尚无“列出该机器所有 run”导出函数**。
- `internal/flow/state.go`：状态文件是**机器级单文件**；`LoadState` 缺省填充 pending；`SaveState` 原子写入；`MarkPhase`/`NextPhase`。没有每 run 独立状态。
- 现有测试：`flow_integration_test.go`、`menu_test.go`、`logo_test.go`、`precheck_test.go`、`stress_test.go`、`stressprep_test.go`、`report_test.go`、`review_test.go`、`fake_test.go` 等；测试以 `fakeBackend`、临时 root 与注入的 start 函数为主。

## 6. 信息架构与页面草图

### 6.1 页面树

```text
主菜单 (AISUAN 字标 + 机器/当前run/状态文件)
├── [d] 交付流程
│   ├── Z1 环境预检
│   ├── Z2 硬件采集
│   ├── Z3 压测准备
│   ├── Z4 GPU 压测
│   ├── Z5 人工复核
│   └── Z6 交付报告
├── [t] 测试工具
│   ├── GPU Burn 压力测试 (gpuburn)
│   ├── NVBandwidth 带宽测试 (nvbandwidth)
│   ├── DCGM 诊断 (dcgm)
│   ├── NCCL 性能测试 (nccl-test)
│   ├── FieldDiag 现场诊断 (fieldiag)
│   └── 返回
├── [s] 系统信息
│   ├── 处理器 CPU
│   ├── 内存 Memory
│   ├── 磁盘 Disk
│   ├── 网络 Network
│   ├── GPU 显卡
│   │   ├── GPU 基础信息 (info)
│   │   ├── NVLink 链路状态 (nvlink)
│   │   ├── GPU 互联拓扑 (topo)
│   │   ├── P2P 通信矩阵 (p2p)
│   │   ├── ECC 错误统计 (ecc)
│   │   └── 返回
│   ├── BMC 管理控制器
│   ├── RAID 阵列
│   ├── OEM 厂商信息
│   ├── 电源 PSU
│   └── 返回
├── [l] 历史日志
│   ├── 历史运行（run 列表 → 详情：路径、产物、当前交付状态）
│   ├── 压测任务（任务列表 → 详情与日志）
│   └── 返回
└── [q] 退出
```

### 6.2 一级主菜单草图

保留 AISUAN 字标（空间不足时按现有策略隐藏）、公共顶部状态条、旧式 `[?] 请选择:` 提示。字母既可作快捷键直达，也可用方向键 + Enter。

```text
┌────────────────────────────────────────────────────────────┐
│ AISUAN 交付工具链 · TUI                                    │
│ 机器: <machine> · 当前运行: <run> · 已完成 0/6             │
│ 状态文件: /var/lib/aisuan/state/delivery-<machine>.json    │
├────────────────────────────────────────────────────────────┤
│              [AISUAN ANSI Shadow 字标，仅主菜单显示]       │
│                     交付工具链 · TUI                       │
│                                                            │
│ [?] 请选择: (↑/↓ 或 j/k 移动，Enter 确认，字母快捷键直达)  │
│                                                            │
│ ❯ 交付流程                                           [d]   │
│   测试工具                                           [t]   │
│   系统信息                                           [s]   │
│   历史日志                                           [l]   │
│   退出                                               [q]   │
├────────────────────────────────────────────────────────────┤
│ r 刷新状态 · ↑↓ 选择 · Enter 进入 · q 退出                 │
└────────────────────────────────────────────────────────────┘
```

### 6.3 二级选择菜单通用草图

用于交付流程、历史日志子菜单、系统信息（及 GPU）与测试工具列表；`?` 提示实际为终端文本 `[?]`，例如：

```text
┌ 系统信息 ──────────────────────────────────────────────────┐
│ 机器 / 当前运行 / 状态文件（公共顶部）                     │
├────────────────────────────────────────────────────────────┤
│ [?] 请选择硬件: (↑/↓ 选择，Enter 查询，Esc 返回)           │
│                                                            │
│ ❯ 处理器 CPU                                               │
│   内存 Memory                                              │
│   磁盘 Disk                                                │
│   网络 Network                                             │
│   GPU 显卡                                          ▸      │
│   BMC 管理控制器                                           │
│   RAID 阵列                                                │
│   OEM 厂商信息                                             │
│   电源 PSU                                                 │
│   返回                                                     │
├────────────────────────────────────────────────────────────┤
│ ↑↓/jk 选择 · Enter 查询/进入子菜单 · Esc 返回              │
└────────────────────────────────────────────────────────────┘
```

### 6.4 系统信息结果页草图

新页面进入即异步采集所选硬件，页面顶部有标题与状态，正文复用 CLI 渲染文本（多表模块按 CLI 顺序纵向排列；BMC 原始文本进入可滚动文本区）。

```text
┌ 系统信息 › 处理器 CPU ─────────────────────────────────────┐
│ 机器 / 当前运行 / 状态文件（公共顶部）                     │
├────────────────────────────────────────────────────────────┤
│ 状态: 采集中… / 完成 / 部分异常 / 缺失 / 失败                   │
│                                                            │
│ ┌────────┬──────────┬────────┬──────┬──────┬───────────┐   │
│ │ 插槽   │ 处理器型号│ 制造商 │ 家族 │ 核心数│ 线程数 ...│   │
│ └────────┴──────────┴────────┴──────┴──────┴───────────┘   │
│                                                            │
├────────────────────────────────────────────────────────────┤
│ ↑↓/PgUp/PgDn 滚动 · r 重新查询 · Esc 返回系统信息          │
└────────────────────────────────────────────────────────────┘
```

### 6.5 测试工具草图

```text
┌ 测试工具 ──────────────────────────────────────────────────┐
│ [?] 请选择工具: (↑/↓ 选择，Enter 进入参数，Esc 返回)       │
│                                                            │
│ ❯ GPU Burn 压力测试         gpuburn                        │
│   NVBandwidth 带宽测试      nvbandwidth                    │
│   DCGM 诊断                 dcgm                           │
│   NCCL 性能测试             nccl-test                      │
│   FieldDiag 现场诊断        fieldiag                       │
│   返回                                                     │
└────────────────────────────────────────────────────────────┘

┌ 测试工具 › GPU Burn 压力测试 ──────────────────────────────┐
│ GPU 编号（逗号分隔，留空=全部）: [                    ]    │
│ 时长（秒，留空=工具默认）:       [                    ]    │
│ 超时（分钟，0=不限制）:          [0                   ]    │
│ 双精度测试 (-d):                 [关闭]                    │
│ Tensor Core 测试 (-tc):          [关闭]                    │
│                                                            │
│ ❯ 开始测试
│   返回
├────────────────────────────────────────────────────────────┤
│ ↑↓ 选择 · Enter 编辑/开始 · 空格 切换开关 · Esc 返回       │
└────────────────────────────────────────────────────────────┘
```

### 6.6 历史日志草图

```text
┌ 历史日志 ──────────────────────────────────────────────────┐
│ [?] 请选择: (↑/↓ 选择，Enter 进入，Esc 返回)               │
│ ❯ 历史运行
│   压测任务
│   返回
└────────────────────────────────────────────────────────────┘

┌ 历史日志 › 历史运行 ───────────────────────────────────────┐
│ [?] 请选择运行: (↑/↓ 选择，Enter 查看，r 刷新，Esc 返回)   │
│ ❯ 002  采集1✓ 计划✓ 压测· 采集2✗ 报告✗  2026-12-23 10:15  │
│   001  采集1✓ 计划✓ 压测✓ 采集2✓ 报告✓  2026-12-22 18:02  │
└────────────────────────────────────────────────────────────┘

┌ 历史日志 › 历史运行 › 002 ─────────────────────────────────┐
│ 路径: /var/lib/aisuan/delivery/<machine>/002               │
│ 当前交付状态（机器级）: Z1 完成 · Z2 完成 · Z3 完成 …     │
│ 说明: 状态文件为机器级共享，以下仅为产物文件是否存在       │
│ 产物:                                                      │
│   collect-1/report.json      存在                          │
│   stress-plan.json           存在                          │
│   collect-2/report.json      缺失                          │
│   report.pdf                 缺失                          │
├────────────────────────────────────────────────────────────┤
│ ↑↓/PgUp/PgDn 滚动 · r 刷新 · Esc 返回                      │
└────────────────────────────────────────────────────────────┘

┌ 历史日志 › 压测任务 ───────────────────────────────────────┐
│ ❯ 20261223-... gpuburn    running    started 10:20         │
│   20261223-... dcgm       completed  started 09:55         │
├────────────────────────────────────────────────────────────┤
│ ↑↓ 选择 · Enter 查看日志 · r 刷新 · Esc 返回               │
└────────────────────────────────────────────────────────────┘
```

## 7. 详细设计

### 7.1 全局壳层、导航与按键约定

1. **层级与返回**：使用页面层级返回，所有界面显示公共顶部状态条（机器/当前运行/状态文件）。主菜单 `Esc` 不做事；二级菜单/结果页 `Esc` 返回上一层；输入编辑态第一次 `Esc` 只取消当前编辑，第二次 `Esc` 返回上一层。
2. **退出**：`q` 仅在一级主菜单直接退出；所有界面 `Ctrl+C` 立即退出。二级页面中的 `q` 不退出，避免在菜单/表单中误触；页面底部不宣称 `q` 可退出。
3. **选择与快捷键**：列表页支持 ↑/↓、j/k、Enter；主菜单和二级选择菜单支持字母快捷键（主菜单 `d/t/s/l/q`；子菜单可按各页定义定义首字母/命令首字母，但界面必须明示）。主菜单用 `❯` 指示当前行，接受 `Enter`。
4. **主菜单状态**：初始光标在第一项“交付流程”；进入子页面再返回时保留离开时的光标与通知（notice）。`r` 在主菜单/交付流程菜单重读状态文件；顶部状态条随重读更新。状态读取失败保留错误提示且不阻止进入只读工具/系统信息页；涉及交付状态写入的操作仍按现有逻辑拒绝写入并提示。
5. **字标与提示**：仅主菜单渲染 AISUAN ANSI 字标；`logoFits` 不满足时隐藏字标，但仍显示 `AISUAN 交付工具链 · TUI` 文本标题。`[?] 请选择:` 作为提示行文本保留，不是帮助键。
6. **新页面布局**：沿用 `renderTopBar` + 内容区高度计算和 `scrollWindow`/`scrollIndicator`；所有列表/长内容可滚动，底部显示当前按键。若窗口在加载期间改变，保留内容并重新裁剪。
7. **异步与取消**：I/O（硬件查询、启动任务、任务列表/详情、日志）都通过 `tea.Cmd` 执行；页面显示 busy 状态并防止重复提交；离开页面不等待 I/O，旧响应以请求令牌/页面实例校验后丢弃，不允许迟到结果写入当前页面。
8. **状态刷新时机**：进入历史运行、从分区页返回交付流程菜单、主菜单 `r` 时重新读取状态/列表；静态列表不自动轮询，运行中任务日志页按 `TickInterval` 轮询（默认 1 秒，测试可注入）。

### 7.2 交付流程分支

- 主菜单 `d` 或选择“交付流程”进入二级页，显示现有六分区（Z1 环境预检、Z2 硬件采集、Z3 压测准备、Z4 GPU 压测、Z5 人工复核、Z6 生成报告）的状态、当前可执行的下一分区提示与 `r` 刷新；初始光标指向 `flow.NextPhase`（不存在则第 0 项），显示原有状态徽标/文字配色。
- Enter 进入对应分区页面；六个现有页面实现与状态落盘逻辑不改。分区页的返回目标由“主菜单”改为“交付流程”二级页；`phaseCompleteMsg` 仍由 app 统一 `flow.SaveState`，分区页完成/失败/取消行为不变。
- 完成后停留在分区页并保持原有提示，不自动返回；按 `Esc` 回交付流程页时重读状态，分区状态与下一分区提示即时更新。
- 原主菜单中的“r 重新加载状态”和错误展示保留在交付流程页；主菜单顶部信息同样显示状态。
- 现有页面测试中的“Esc 回主菜单”断言需改为“先回交付流程，再回主菜单”，主菜单新增测试覆盖入口映射。

### 7.3 系统信息分支

#### 7.3.1 菜单映射

| 系统信息条目 | 查询目标（CLI 等价） | 采集模块 | 渲染 |
|---|---|---|---|
| 处理器 CPU | `aisuan --cpu` | `cpu` | 现有模块表格渲染 |
| 内存 Memory | `aisuan --memory` | `memory` | 现有模块表格渲染 |
| 磁盘 Disk | `aisuan --disk` | `disk` | 现有模块表格渲染 |
| 网络 Network | `aisuan --network` | `network` | 现有模块表格渲染 |
| GPU 显卡 | 子菜单（不直接查询） | — | — |
| BMC 管理控制器 | `aisuan --bmc` | `bmc` | 现有模块渲染（含原始文本区） |
| RAID 阵列 | `aisuan --raid` | `raid` | 现有模块表格渲染 |
| OEM 厂商信息 | `aisuan --oem` | `oem` | 现有模块表格渲染 |
| 电源 PSU | `aisuan --psu` | `psu` | 现有模块表格渲染 |

GPU 子菜单（固定五项）：

| GPU 分段 | CLI 等价 | 渲染入口 |
|---|---|---|
| GPU 基础信息 | `aisuan gpu info` | 现有 `RenderGPUSectionText(..., "info")`（或等价导出包装） |
| NVLink 链路状态 | `aisuan gpu nvlink` | `...nvlink` |
| GPU 互联拓扑 | `aisuan gpu topo` | `...topo` |
| P2P 通信矩阵 | `aisuan gpu p2p` | `...p2p` |
| ECC 错误统计 | `aisuan gpu ecc` | `...ecc` |

第一版不提供“全部硬件（--all）”入口。`GPU 显卡` 条目标记可下钻（`▸`），不与其他硬件合并。

#### 7.3.2 查询与渲染流程

1. 在系统信息菜单（或 GPU 分段菜单）选中条目按 Enter：进入结果页，标题 `系统信息 › <硬件>`（GPU 为 `系统信息 › GPU 显卡 › <分段>`），立即显示“状态: 采集中…”，并启动异步查询。
2. 查询调用 `Backend.QueryHardware(ctx, HardwareQuery{Module, GPUSection})`。默认后端走新增的只读 seam：校验 `(module, gpuSection)` 仅在允许集合内；调用 `collector.CollectReport(ctx, mode, []string{module})`（GPU 五分段收集 `gpu` 模块后按所选分段渲染）；不经过 `BackendCollect`，不创建 run、不调用 `flow.SaveState`、不写任何交付产物。
3. 渲染直接复用现有 CLI 渲染函数/包装：
   - 单模块结果使用与 CLI 相同的 `renderModule`/`renderReport` 逻辑（通过导出包装或仅含该模块的报告渲染），保持表头、列顺序、单位、缺失/异常文本不变；
   - GPU 分段使用现有 GPU 分段渲染（与 `runGPU` 相同的 `RenderGPUSectionText`/过滤逻辑），保持 `info/nvlink/topo/p2p/ecc` 输出一致；
   - 不在 TUI 重写表格数据提取/格式化。
4. 结果状态判定：仅以 `collector.CollectReport` 返回的 `report.Modules[module].Status`（`contract.ModuleStatus`）为依据，不从警告条数、文本内容或字段是否存在猜测；与 CLI `run*` 退出码口径一致：
   - `ModuleOK` → `完成`；即使 `Warnings` 非空或可选测量失败，模块状态仍为 OK；警告和异常测量由现有渲染文本展示，不降级状态；
   - `ModulePartial` → `部分异常`，正常渲染现有表格/诊断详情；
   - `ModuleMissing` → `缺失`（无该设备/数据），正常渲染现有缺失标题/诊断；
   - `ModuleError` → `失败`，正常渲染现有失败标题与 warnings/诊断文本；
   - 以上四种模块级结果（包括 `ModuleError`/`ModuleMissing`）均作为 `HardwareResult{Status, Text}` 且 Go error 为 nil 返回，页面按 `Status` 展示并显示 `Text`；不因模块级失败整页丢弃采集结果；
   - 仅全局失败才返回非 nil Go error：查询参数非法、`CollectReport` 返回 error、report 缺少所选模块记录（`Modules[module]` 不存在或 nil）；页面显示 `失败` 和原始错误；
   - GPU 子菜单的 `Status` 同样取 `Modules["gpu"].Status`（与 `runGPU` 模块级退出码口径一致），不按所选分段重新推导；分段文本仍由所选分区渲染并携带该段诊断；
   - 非空但 `ModuleOK` 的缺失字段由现有表格占位与诊断呈现；查询完成后可 `r` 重新查询（新一次采集，不复用旧结果）；查询中再次按 `r` 忽略并提示“正在查询”。
5. 只读语义：
   - seam 不持有/不修改交付状态；结果页只渲染文本；
   - 单元测试在临时 root 下调用查询并断言 `state/` 与 `delivery/` 下没有新增/变化文件，且不创建 run 目录。
6. 结果滚动：长表格/原始输出沿用 `splitLines` + 垂直滚动（↑/↓、j/k、PgUp/PgDn；如现有页面支持 g/G/Home/End 则沿用）；滚动指示器复用现有格式。缺工具/异常的错误信息同样在可滚动正文中，不遮挡。

### 7.4 测试工具分支

#### 7.4.1 工具列表与参数

界面显示名称使用现有/统一显示名（`gpuburn` 显示为 GPU Burn，类型名保留 CLI 的参数名）：gpuburn（GPU Burn 压力测试）、nvbandwidth（NVBandwidth 带宽测试）、dcgm（DCGM 诊断）、nccl-test（NCCL 性能测试）、fieldiag（FieldDiag 现场诊断）。列表支持 ↑/↓/j/k、Enter、Esc；参数表单字段按工具展示，未用字段不发送到任务参数。

| 工具 | 表单字段 | 默认 | 校验/参数构造（与 CLI 一致） |
|---|---|---|---|
| `gpuburn` | GPU 编号文本；时长秒（可空）；超时分钟；`doubles` 开关；`tensor_cores` 开关 | GPU 空；时长空；超时 0；开关关 | GPU 空→`[]int{}`；时长留空不写 `duration_sec`，非空必须是正整数秒（仅 ASCII 数字、>0）；写入 `doubles`/`tensor_cores` 布尔；`gpu_ids`、`timeout_min` 由公共层写入 |
| `nvbandwidth` | GPU 编号；超时分钟 | GPU 空；超时 0 | 不发送特有参数 |
| `dcgm` | GPU 编号；诊断级别；超时分钟 | 级别 4；GPU 空；超时 0 | 级别必须是 1–4 的整数（非数字/0/5 报错）；`params["level"]=level` |
| `nccl-test` | GPU 编号；超时分钟 | GPU 空；超时 0 | 不发送特有参数 |
| `fieldiag` | 超时分钟（不显示 GPU 编号字段） | 超时 0 | 形式同 CLI：`gpu_ids` 保持空；若程序收到非空 `gpu_ids` 由 adapter 校验以“fieldiag 不支持 --gpu-ids”拒绝 |

公共规则：
- `gpu_ids` 文本经 `stress.ParseGPUIDs` 解析；空白等价空列表；错误（空段、负数、非数字、重复、溢出）在表单内显示并阻止提交，文案沿用/贴近 CLI 错误；表单不自行限制 GPU 数量，上限由 `adapter.Validate`/平台预检决定。
- 超时分钟必须是 ≥0 的整数；负数拒绝（错误与 CLI “超时时间不能为负数”一致）；0 表示不限制。
- 表单字段错误定位到具体字段，保留用户已输入内容；修正后重新校验。开关字段以空格切换（Enter 在编辑行/开始行有明确作用）。
- 表单提交构造稳定的 `TestToolRequest`（tool、已解析 GPU IDs、timeoutMin、可选的 durationSec、doubles、tensorCores、dcgmLevel）；不把未校验的原始字符串直接当任务参数。

#### 7.4.2 启动路径与与 CLI 共用逻辑

- 新增 `Backend.StartTestTool(ctx, TestToolRequest) (taskID string, err error)`，默认实现调用新增 CLI seam（如 `cli.BackendStartStressTool`）。
- 为消除参数/预检/启动口径漂移，把 `runGPUStress` 中公共部分抽成共享 helper（建议输入 runtime、root/seam、`stressOpts` 与被 `adapter.Validate` 接受的 typed params；输出 `taskID`/precheck/build/start 信息）。CLI 函数在调用 helper 后继续原有 JSON/`--detach`/跟随日志/`finishStressTask` 逻辑；TUI seam 在 `Manager.Start` 成功后即返回 `task.ID`，**绝不**执行等待/温度监控/`finishStressTask`/`markStressPhaseDone`/`flow.SaveState`，不确保交付 run 存在。
- 启动前必须走：adapter 查找（registry）→ adapter.Validate（含公共 `gpu_ids`/`timeout_min` 与工具参数）→ 压测配置加载（默认配置路径，不暴露 CLI 配置参数）→ `toolresolver.Resolve(RequiredTools())` → `adapter.Build` 平台/工具预检 → `task.Manager.Start`。错误原样透传到表单页；不吞掉缺失工具/不支持架构/权限错误。
- 任务类型（`Type`）用 CLI 同名的 `gpuburn`/`nvbandwidth`/`dcgm`/`nccl-test`/`fieldiag`，参数 map 类型/键与 CLI 一致；`Command`/`Tool`/`ToolVersion` 来自 adapter build。TUI 不创建额外包装任务。
- 提交按钮触发确认（内联 `确认开始？ y 确认 / n 取消`，默认取消，避免误启高压测试）；确认后异步启动，显示“正在预检并启动任务…”，禁用重复提交。成功后切到该任务日志页并提示任务 ID 与“可在历史日志 › 压测任务再次查看”；失败留在表单并显示完整错误，表单内容保留。TUI 退出后任务由 systemd 继续运行，不阻塞退出。
- 独立任务的写入仅限于现有任务管理器创建的 `<root>/state/task-*.json` 与 `<root>/evidence/<taskID>/run.log`（不经 `<root>/tasks`）；不写 `delivery/<machine>/<run>`、不写 `state/delivery-<machine>.json`。测试必须断言启动路径没有调用 `finishStressTask`/Z4 标记，并覆盖 fake manager 的 Start 调用。

#### 7.4.3 任务日志页（测试工具与历史任务共用）

- 标题 `测试工具 › <tool> · 任务 <id>` 或 `历史日志 › 压测任务 › <id>`。
- 顶部摘要：任务 ID、类型中文名/类型名、状态（humanized，与 CLI/状态徽标口径一致）、开始/结束时间（有则显示）、工具与版本（有则显示）、退出码（终态有则显示）、参数摘要（从任务 Params 中可读地展示 GPU 编号/时长/超时/开关/级别，未知字段不丢或按原样格式显示）、任务证据/日志路径（如可从 task.Store 获取）。
- 正文日志通过只读后端方法 `ReadTaskLog(ctx, id)`（默认只调用 `Store.ReadLog`，不 Ensure 目录/空文件）读取；任务状态/摘要通过 `LoadTask`（默认只调用 `task.Store.Load`）读取。运行中按 `TickInterval` 重读任务状态文件和日志；终态（completed/failed/canceled/timeout/interrupted/needs_review）停止轮询；`r` 可手动刷新。空日志显示“日志尚未生成/为空”，文件缺失显示原因，不创建目录/空文件，不显示旧缓存冒充。状态以任务状态文件持久化快照为准（worker 负责写入终态），浏览不在 TUI 内改写任务状态。
- 日志滚动：↑/↓/j/k、PgUp/PgDn；默认跟随末尾；用户向上滚动后保持视口不强制跳到底部；重新回到底部时恢复跟随。长行按现有 `scrollWindow` 策略显示（不新写横向滚动/换行引擎）。
- 运行中 `c` 打开内联确认“确认取消任务 <id>？ y 确认 / n 返回”，确认后调用 `CancelTask`（默认走 `task.Manager.Cancel`），显示结果并以只读方式刷新；非 running 不提供取消，取消出错原样提示。这是历史/日志浏览分支唯一的任务状态写操作，且只有用户显式确认才发生；取消只改变任务状态，不改交付状态/run。
- `Esc` 从任务日志页返回来源页面（测试工具表单或测试工具列表按产品流：从测试工具启动后返回测试工具列表；从历史任务进入返回任务列表），保留来源上下文。测试工具启动后即使已终态也不自动退回；用户可以 `Esc` 继续。
- 同一页面组件可由两个入口复用，但标题/返回目标/是否显示取消遵循来源；不重复实现日志渲染。

### 7.5 历史日志分支

#### 7.5.1 二级菜单

`历史日志` 二级菜单两项：`历史运行`、`压测任务`，加 `返回`；↑/↓ + Enter，Esc 返回主菜单。历史页只读，不在进入时创建任何目录或状态文件。

#### 7.5.2 历史运行列表

- 数据来源：新增只读 helper 列出 `<root>/delivery/<machineID>/` 下纯数字目录（只接受 `DeliveryBase` 下的合法 run，按数字编号降序=newest first）；不要用 `LatestRun` 多次拼接，避免竞态；空目录/不存在返回空列表与提示“尚无交付运行记录”，不报错崩溃；读取目录失败显示错误和 `r` 重试。
- 每项显示：run 名（如 `002`）、目录路径（可折叠/完整路径在详情）、关键产物摘要（明确标记为“产物”存在与否，可用 `采集1/计划/压测/采集2/报告` 缩写 + ✓/✗/目录计数，不使用“完成”等状态词以免与状态混淆）、目录最近修改时间或 run 目录信息（若无可靠时间字段则不伪造）。
- 列表支持 ↑/↓/j/k、r 刷新、Esc 返回；Enter 进入详情。刷新重新读目录，不写任何文件。

#### 7.5.3 历史运行详情

- 固定展示：
  - run 名与绝对路径 `<DeliveryBase>/<run>`；
  - **当前交付状态（机器级）**：从状态文件读取当前 `DeliveryState` 的 Z1–Z6 状态/阶段详情/taskID（如有）并说明“状态文件为机器级共享，不是该 run 的独立状态”；状态文件不存在→说明“尚无状态记录（显示为待执行）”；读取失败→显示错误，不隐藏；
  - **产物列表**：固定检查以下相对路径的存在性（不把存在等同于完成）：
    - `collect-1/report.json`
    - `stress-plan.json`
    - `stress/`（目录；显示文件数量/是否为空）
    - `collect-2/report.json`
    - `report.pdf`
    - `config-sheet.json`
    - `evidence-package.json`
    - `evidence-package.tar.gz`
    - `raw/`（目录；文件数量）
  - 另可显示 Z1 说明“环境预检无独立文件产物”；如 builder 发现现有交付产物还有明确固定文件，可追加但不得扫描任意目录或写文件。
- 每个产物显示存在/缺失（目录显示“目录，N 个文件”/“空”）；不读取大文件内容，不修改 mtime；不存在显示缺失，不自动创建。`r` 重新读取状态和产物存在性；Esc 回列表。
- 不提供重跑、删除、清理、生成报告入口（如需这些操作继续走现有 CLI）。

#### 7.5.4 压测任务列表

- 数据来源：通过只读 helper 枚举 `<root>/state/task-*.json` 并用 `task.Store.Load` 校验每个任务（不调用 `task.NewManager(...).List/Show/Logs`，不 Ensure 状态/证据目录、不创建 `.lock`），列出该 root 下全部任务（含交付流程中的压测任务与独立测试工具任务），按 StartedAt 降序、同时间按 ID 降序（与 `Store.List` 既有排序一致）。状态目录不存在/无任务时为空态“尚无压测任务”且不创建目录；损坏、权限或读取失败时显示含文件路径的原始错误并可 `r` 重试，不静默跳过坏文件。
- 每项显示：任务 ID（或可辨识的短 ID+完整 ID 详情）、类型显示名、状态（中文/既有标签）、开始时间、结束时间（若有）。状态是任务 JSON 中的持久化快照：浏览不查询 systemd、不把外部已停止的 running 自动改写为 interrupted，也不生成证据/日志；任务 worker 写入终态后由 `r` 或日志页轮询自然读到。需要刷新 systemd unit 或修正 stale running 仍走现有 CLI 任务命令。界面 `r` 手动刷新，不自动轮询列表（日志页负责跟随）。
- Enter 进入共用任务日志页（见 7.4.3），返回时回到任务列表并保留选择位置；取消必须经用户确认后调用 `Manager.Cancel`，失败原样显示；取消只改任务状态，不改交付状态/run，不写其他任务文件。

### 7.6 异步、错误与状态模型

- **页面状态机**：
  - 列表/详情页：idle → loading（进入或刷新）→ ready/empty/error；不因单次失败卡死；
  - 硬件结果页：loading → ready（状态为 完成/部分异常/缺失/失败，均 `err==nil` 且展示渲染文本）/ error（仅全局失败：参数非法、`CollectReport` error、缺模块记录，页面显示原始错误）；重查重复上述；旧请求响应丢弃；
  - 表单页：idle/edit → validating/starting → 成功转日志页 / 失败回表单保留字段；
  - 任务日志页：loading → ready；running 时每次 tick 刷新，终态停止 tick。
- **错误展示**：页面正文可滚动显示原始错误（可附一行中文上下文），不得仅闪退到主菜单或静默忽略；保留 `r`/`Esc`。所有错误文案不伪造成功。
- **取消与离开**：任何异步请求离开页面后必须不可见/无副作用；Ctrl+C 退出时由 Bubble Tea 退出；不等待后台任务完成（任务由 systemd 托管）。不留下 goroutine leak/无限 tick（离开页面停止调度；测试验证 tick 只发一次/页面销毁后忽略）。
- **状态并发**：交付状态文件更新仍仅由现有 `completePhase`/seam 写；历史读到的快照允许过期，以 `r` 或重新进入刷新；历史页除用户显式确认取消任务（`Manager.Cancel`，仅任务层）外，不发起任何状态写入。
- **真实路径安全**：run 名只允许数字目录并以 `DeliveryBase` 解析后校验仍在 base 内；task ID 使用 `task.NormalizeID`/Manager 校验；不从界面输入任意文件路径读取日志/状态。

### 7.7 TUI 与接入层接口（建议形状，允许 builder 在不破坏语义下微调字段）

在 `internal/tui/backend.go` 扩展/分组 `Backend`（或拆分后由 `Backend` 嵌入，现有方法保留）：

```go
// 系统信息：严格只读，不经过 BackendCollect/run/state 写入
type HardwareQuery struct {
    Module     string // cpu|memory|disk|network|gpu|bmc|raid|oem|psu
    GPUSection string // 仅 GPU：info|nvlink|topo|p2p|ecc；其他为空
}
type HardwareResult struct {
    Text   string // 已复用 CLI 渲染的文本（可含 ANSI / 表格/原始文本）
    Status string // 完成 | 部分异常 | 缺失 | 失败；由模块 ModuleStatus（OK/Partial/Missing/Error）映射，四种均以 err==nil 返回
}
QueryHardware(ctx context.Context, q HardwareQuery) (HardwareResult, error)

// 单工具测试任务：与 CLI 共用验证/预检/Start；不写交付状态、不监控温度
type TestToolRequest struct {
    Tool       string // gpuburn|nvbandwidth|dcgm|nccl-test|fieldiag
    GPUIds     []int  // 已解析；fieldiag 必须为空
    TimeoutMin int
    DurationSec *int  // nil=不发送；仅 gpuburn
    Doubles    bool   // 仅 gpuburn
    TensorCores bool  // 仅 gpuburn
    DCGMLevel  int    // 仅 dcgm，1..4
}
StartTestTool(ctx context.Context, req TestToolRequest) (taskID string, err error)

// 任务与日志（列表/详情/日志/取消）：浏览方法只读 task.Store，不经 Manager 的 Ensure/刷新写路径；
// 仅 CancelTask（用户显式确认）调用 task.Manager.Cancel
type TaskSummary struct {
    ID, Type, Status, StartedAt, FinishedAt, Tool, ToolVersion string
    ExitCode *int
    // Params 可按界面需要保留可读副本；路径不暴露给用户直接读取
}
ListTasks(ctx context.Context) ([]TaskSummary, error)
LoadTask(ctx context.Context, id string) (TaskSummary, error)
ReadTaskLog(ctx context.Context, id string) (string, error)
CancelTask(ctx context.Context, id string) error

// 历史运行：只读目录与状态
type ArtifactInfo struct { Name string; Path string; Exists bool; IsDir bool; Files int }
type RunSummary struct { Name string; Path string; Artifacts []ArtifactInfo; ModTime time.Time }
type RunDetail struct {
    RunSummary
    DeliveryState *contract.DeliveryState // 当前机器级状态；无状态文件时按待执行展示
    StateErr      string
}
ListRuns(ctx context.Context) ([]RunSummary, error)
LoadRun(ctx context.Context, name string) (RunDetail, error)
```

默认 `defaultBackend` 的添加方法委托新 `internal/cli` seam（与现有 `Backend*` 风格一致），或内部直接调用并保持相同错误语义；**硬件查询/历史运行不得复用会创建 run 的 seam**。建议新增的 CLI seam 名：
- `BackendHardwareQuery(ctx, SeamConfig, module, gpuSection) (text, status, error)`（只读；四种模块状态 `完成/部分异常/缺失/失败` 由 `error==nil` 的结果承载，仅全局错误走 `error`）；
- `BackendStartStressTool(ctx, out, SeamConfig, TestToolRequest 等价参数) (taskID, error)`（共享 `runGPUStress` 公共 helper，止于 `Manager.Start`）；
- 任务列表/读取可按现有 seam 风格新增，或默认 backend 直接使用 `task.Store` 只读 helper（`Load`/枚举/`ReadLog`，不经 `Manager` 会 Ensure 或刷新状态落盘的写路径）；`CancelTask` 仅在用户确认后走现有 `Manager.Cancel`；无论实现位置都须可在测试中替换。
- run 列表 helper 建议放 `internal/delivery`（如 `ListRunDirs(root, machineID)`，只读返回按编号排序的目录），避免 TUI 直接拼接路径规则。

`internal/tui/fake_test.go` 扩展对应 fake 方法以供页面测试；真实 seam 用临时 root/临时任务目录测试只读与调用次数，避免依赖真实 GPU。

### 7.8 文件与模块落点

- `internal/tui/app.go`：五入口主菜单/二级页面路由或页面栈、返回语义、公共消息分发、状态重载与异步消息隔离；保留 `phaseCompleteMsg` 与六分区落盘行为。
- `internal/tui/menu.go`：新主菜单（字标、提示、顶部信息、快捷键） + 交付流程二级菜单（原六分区列表逻辑迁移/拆出，保留徽标和下一分区提示）；更新 `aisuan tui` 的 Short/Long 帮助说明（只改 TUI 自己的帮助文本，不改其他 CLI 命令/标志/输出）。
- 新增（名称可调整，职责不变）：`systeminfo.go`（菜单+结果页+查询消息）、`testtools.go`（工具列表+参数表单+构造/校验）、`tasklog.go`（共用任务详情/日志/取消页）、`history.go`（历史二级菜单、run 列表/详情、任务列表）；共享样式/滚动/提示逻辑放 `pages_common.go` 或小型 helper。
- `internal/tui/backend.go`、`backend_default.go`、`fake_test.go`：新接口类型、默认实现委托、测试 fake。
- `internal/cli/backend_seam.go`（或新增 `tui_seam.go`）与 `internal/cli/stress_cmd.go`：只读硬件查询包装、单工具启动 seam 与 `runGPUStress` 公共 helper 抽取；保持 CLI 默认路径输出/退出码完全不变。
- `internal/delivery/run.go`：新增只读 run 目录列表 helper（如需）；不改变 `NewRunDir/LatestRun/ResolveRun` 行为。
- `internal/task/store.go`：新增不调 `Ensure` 的只读任务枚举 helper（复用 `Store.Load`，目录缺失返回空列表），不改变现有 `Manager`/写方法行为，供历史任务列表与任务日志读取使用。
- 测试：更新现有 `menu_test.go`、`flow_integration_test.go`、相关页面测试的返回目标/文案断言；新增导航、系统信息只读与渲染、工具表单与 CLI 参数一致性、任务日志/取消、历史列表/详情的单测/集成测试。

## 8. 边界与错误场景清单

- 根目录/状态文件不存在、状态 JSON 损坏、delivery 目录不存在或无权限；顶部条与历史页应显示原因/空态，不能崩溃或伪造数据。
- 历史运行编号溢出/非数字目录/隐藏 `.tmp` 目录：只读数字目录，忽略其他项；run 名非法拒绝读取。
- 硬件查询：无 nvidia-smi、无 BMC/RAID 工具、部分数据采集失败、字段缺失、架构不支持、`fielddiag` 缺少可执行权限、查询耗时中用户 Esc/再次按 Enter：显示原始状态/错误或丢弃旧响应；查询过程不创建状态/run。
- GPU 子菜单选中 `info`/`nvlink`/`topo`/`p2p`/`ecc` 之外的输入（理论上 UI 不可达）：seam 仍拒绝，返回明确错误。
- 测试工具表单：非法 GPU ID（`0,,1`、`-1`、`a`、重复 `0,0`）、负超时、0 或非整数时长、dcgm 级别非 1–4、fieldiag 携带 GPU IDs、空/无工具、配置加载失败、systemd/权限失败、重复提交、确认取消。
- 任务：无任务、任务 ID 不存在、日志文件缺失/为空、运行中任务被外部标记 interrupted、取消已终态任务、日志高频写入时滚动位置保持、TUI 退出而任务继续。
- 终端：极小宽高、窄宽下字标隐藏但标题保留、列表项多于可见高度、长日志滚动、窗口尺寸调整时无 panic/错位。

## 9. 测试与验收计划

### 9.1 自动化测试（实现阶段必须补齐）

1. **导航与菜单**
   - 主菜单五项顺序/快捷键映射 `d/t/s/l/q`、↑/↓/j/k+Enter、q 退出、Ctrl+C 任意页面退出；
   - 交付流程二级菜单列出六分区、状态/下一分区提示、Esc 返回层级、返回时保留光标；
   - 字标仅在主菜单且 `logoFits` 为真时显示，窄/矮终端仍显示文本标题和可用菜单；`[?] 请选择:` 提示保留。
2. **现有页面回归**
   - 现有 `flow_integration_test` 等全部通过（返回断言按新层级更新）；
   - `phaseCompleteMsg` 仍写状态并保留 TaskID/review；分区完成不自动退回。
3. **系统信息**
   - 菜单九项与 GPU 五分段映射正确，GPU 不合并其他硬件；
   - 查询异步状态（loading/ready/partial/missing/failed/error）、`r` 重查、旧响应丢弃、错误显示；
   - 状态映射严格按 `contract.ModuleStatus`：`ModuleOK`（含 warnings）→`完成`、`ModulePartial`→`部分异常`、`ModuleMissing`→`缺失`、`ModuleError`→`失败`，四者均 `err==nil` 且渲染文本含现有诊断；参数非法/`CollectReport` error/缺模块记录才返回 Go error；
   - 使用临时 root + fake collector/backend 断言查询不改状态文件、不创建 run/产物；验证每个模块的渲染调用参数与 CLI 渲染输出一致（至少对比现有 `Render*Text` 输出）。
4. **测试工具**
   - 每种工具的字段显示/默认值/参数构造/校验与 CLI 对齐（覆盖合法与非法 GPU ID、空/非法时长、超时、dcgm 级别、fieldiag GPU IDs 拒绝、开关值）；
   - 启动 seam 只调用一次 `Manager.Start`，不调用等待/温度监控/`markStressPhaseDone`/`flow.SaveState`/`ensureRun`；错误原样返回；重复确认不重复启动；
   - 确认-取消流程；成功后进入日志页；TUI 退出不取消后台任务。
5. **任务日志与取消**
   - 轮询运行状态→终态停止、日志追加与跟随/滚动保持、缺失日志错误、`r` 手动刷新；
   - 日志与状态读取只走只读 `Store` helper：空/缺失任务目录不创建 `state/`、`.lock`、`evidence/`、`run.log`，状态以任务 JSON 快照为准；
   - 运行中取消二次确认、取消成功/失败/已终态错误；仅确认后调用 `Manager.Cancel`，取消不写交付状态；来源返回目标正确。
6. **历史日志**
   - run 目录数字排序、空目录、非数字忽略、权限/读取错误；
   - 详情展示当前状态与产物存在性分离；断言不创建缺失产物、不改 mtime、不写状态；缺少状态文件/状态错误处理；
   - 任务列表空态/错误（含坏文件路径）/按 StartedAt 与 ID 排序/选择；在全新临时 root 浏览任务列表、详情、日志、刷新后断言没有创建 `state/`、`evidence/`、`.lock`、`run.log` 或改写任务 JSON；不把 stale running 自动改为 interrupted；只读日志读取不改状态；
   - 取消（仅用户确认）走 `Manager.Cancel` 且不改交付状态。
7. **真实 seam 与 CLI 回归**
   - 新增 seam 使用临时 root/task store 的集成测试；现有 CLI 压测命令测试（`stress_cmd_test` 等）全部通过，证明共用 helper 未改变输出/参数/退出码。
   - `gofmt`/`go test ./...`（或项目既有测试入口）全通过。

### 9.2 手工验收（TTY）

- 运行 `aisuan tui`（使用项目构建命令）：首屏显示字标、五项、机器/run/状态文件与提示；按 `d/t/s/l/q` 与箭头均可操作；终端缩小到字标门限以下时标题/菜单仍可用。
- `d` 进入六分区菜单，进入任一现有分区，Esc 逐层返回；现有分区流程/状态落盘不变。
- `s` 逐项查询硬件及 GPU 五分段：显示状态、表格/原始文本、错误与滚动；查询前后对比状态文件/交付目录无新增修改。
- `t` 打开各工具表单验证字段与错误；在有条件的环境以短时长启动一个测试任务，确认任务出现在历史任务中、日志可跟随、可在确认后取消；确认未写 Z4/状态文件。
- `l` 查看历史运行详情（状态与产物分开说明）和任务日志；空/缺失场景提示明确。

### 9.3 完成定义

结构、交互、错误与测试满足以上内容，且不触碰现有 CLI 契约、六分区交付逻辑、状态格式和无关工作区改动；没有未实现的占位页面/假成功。

## 10. 已确认点与评审决议

- 已由用户确认：五入口结构；九个独立硬件系统信息入口；GPU 五分段在 GPU 下；不设全部硬件总览；系统信息只读不写状态；保留 AISUAN 字标（主菜单）与 `[?] 请选择:` 提示；测试工具独立于交付流程，不混入 Z4。
- 本设计新增的细化决定（不改变上述已确认结构）：
  1. 测试工具启动成功直接进入任务日志页；运行中提供经确认的 `c` 取消；独立任务只写任务层数据（`<root>/state/task-*.json` 与 `<root>/evidence/<taskID>/run.log`）。
  2. 历史运行的“六分区状态”如实展示当前机器级状态并明确标注，产物存在性独立列出，不伪造 per-run 状态。
  3. 历史任务浏览严格只读：只通过 `task.Store` 只读读取任务 JSON 和 run.log，不调用会 Ensure 目录/锁或把 running 改写为 interrupted 的 `Manager.List/Show/Logs/Refresh`；任务状态为持久化快照，worker 落盘后由刷新/轮询读到；只有用户显式确认取消 running 任务时才调用 `Manager.Cancel`（唯一任务状态写操作），且不触碰交付状态/run。
  4. 点击测试工具表单“开始测试”后使用内联确认，避免误启高压测试。
  5. 系统信息结果状态只按 `contract.ModuleStatus` 映射（OK→完成、Partial→部分异常、Missing→缺失、Error→失败）；含 Missing/Error 在内的模块级结果均以 `HardwareResult{Status,Text}` 且 `err==nil` 返回并保留现有诊断文本，仅参数非法、`CollectReport` 全局 error、缺模块记录等全局失败返回 Go error；GPU 子菜单沿用 `gpu` 模块级 Status（与 CLI `runGPU` 退出码口径一致）。
