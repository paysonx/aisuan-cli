# M1 单机硬件盘点 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 交付 `aisuan` 可执行文件，使 `aisuan --all`（及任一 `--<模块>`）在 Ubuntu 24.04 上输出完整 JSON/表格，字段能跟原生命令手工核对，离线可用、模拟隔离、能探测缺失工具。

**Architecture:** Go 单体仓库，M1 只产出 `aisuan` 一个二进制。`internal/contract` 是唯一事实来源（数据类型、状态枚举、退出码、状态机）；`internal/collector` 用统一 `Collector` 接口注册八大采集器，真实模式跑系统/厂商命令、mock 模式返回确定性样本；`internal/checktools` 只做工具探测（叶子包）；`internal/cli` 用 Cobra 拼命令树并做退出码映射。依赖方向单一：`cli → collector → checktools → contract`，无环。

**Tech Stack:** Go 1.27（本机 1.27.5）、Cobra v1.10.2、标准库（`text/tabwriter`、`encoding/json`、`os/exec`）。无 TUI（M3）、无服务端（M4）。

**Spec:** `AISUAN_项目开发说明书.md`（本仓库根目录，修订版；M1 = 说明书第七节"里程碑路线"的 M1 行）。

## Global Constraints

- 工具链：Go 1.27.5（`go version` 已确认）；`go.mod` 模块名 `aisuan`。
- **Go 依赖下载必须走 `GOPROXY=https://goproxy.cn,direct`**：本机 `proxy.golang.org` 不可达（已实测超时），`goproxy.cn` 可用。所有 `go get`/`go mod tidy` 前设置此环境变量。
- 唯一外部依赖是 `github.com/spf13/cobra v1.10.2`（spec 指定 CLI 用 Cobra）；其余只用标准库，不新增依赖。
- 退出码（`internal/contract`）：`ExitOK=0`、`ExitError=1`、`ExitPartial=2`；退出码只表示命令结果，绝不表示硬件是否合格。
- 字段状态枚举（`Status`）：`ok / unknown / no_device / unsupported / error`；叶子 `measurement` 的 `value` 在 `status != ok` 时必须为 `null`，绝不用 `0` 或猜测值。
- 模式（`Mode`）：`real / mock`；mock 必须显式用 `--mock` 开启，报告顶层 `mode=="mock"`，mock 数据不得写入 `evidence/`、`reports/`。
- 文件布局：运行时数据根目录 `/var/lib/aisuan/`，配置 `/etc/aisuan/`；M1 只实现采集与探测，暂不写任务/证据/报告目录（M2 引入）。
- 字段名、JSON key 一律用英文 snake_case；中文标签只出现在 TUI/表格显示层，由 `contract` 的 `Label()` 方法集中提供。
- 仓库根有 `.gitignore`，忽略 `.venv/` 与构建产物 `/aisuan`。

## Review Focus

1. **多设备模块**：磁盘/网卡/GPU/内存条可能为 0 个或多个。`disks`/`interfaces`/`gpus`/`dimms` 必须用列表承载；0 个设备时模块 `status=missing`、列表为空，而不是报错或给单数占位。→ Task 5/6/7/4 各加一条"空列表 + status=missing"断言。
2. **工具缺失 vs 读取失败**：`ipmitool`、`storcli` 缺失时，BMC/RAID 采集必须返回模块级 `status=error` 且每个叶子 `status=error`（detail 写明工具缺失），而不是 `no_device`；退出码走 `2`。→ Task 8/9 各加"工具不存在"断言。
3. **`--ecc` 已移除**：`--gpu` 始终采集完整 ECC 详情，并在输出中新增以 `PCI` 为唯一标识列的 ECC 表格；`aisuan --ecc` 作为未知参数 exit 1。→ Task 7/12。
4. **互相冲突的查询 flag**：`aisuan --cpu --memory` 必须 exit 1；`--all` 与任一单项同给也必须 exit 1。→ Task 12。
5. **mock 数据混入真实输出**：`mode=real` 时绝不出现 `source=="mock"` 的 measurement；`mode=mock` 的报告顶层必须 `"mode":"mock"` 且不能写进正式报告路径。→ Task 12 加"real 模式下无 mock 来源"与"mock 报告 mode 字段"断言。

---

### Task 1: Go 模块与 contract 契约包

**Files:**
- Create: `go.mod`, `go.sum`, `.gitignore`（内容：`.venv/`、`/aisuan`）
- Create: `internal/contract/types.go`
- Create: `internal/contract/status.go`
- Create: `internal/contract/exitcode.go`
- Create: `internal/contract/statemachine.go`
- Test: `internal/contract/contract_test.go`

**Interfaces:**
- Produces（后续所有任务依赖的类型）：
  - `type Status string`（常量 `StatusOK/StatusUnknown/StatusNoDevice/StatusUnsupported/StatusError`）
  - `type ModuleStatus string`（常量 `ModuleOK/ModulePartial/ModuleMissing/ModuleError`）
  - `type Mode string`（常量 `ModeReal="real"`, `ModeMock="mock"`）
  - `type Measurement struct { Value any; Unit string; Source string; Status Status; Detail string }`（json tag 同名字）
  - `type Record map[string]Measurement`
  - `type Module struct { Status ModuleStatus; Data map[string]any; Warnings []string }`
  - `type DeviceInfo struct { Identity, Hostname, OS, CollectedAt string }`
  - `type ToolInfo struct { Present bool; Version string }`
  - `type Report struct { SchemaVersion string; Mode Mode; Device DeviceInfo; Toolchain map[string]ToolInfo; Modules map[string]*Module }`
  - `const ExitOK=0, ExitError=1, ExitPartial=2`
  - `type TaskStatus string` / `type ReviewStatus string`（枚举见 statemachine.go）
  - `func CanTransition(from, to TaskStatus) bool`
  - `func CanReviewTransition(from, to ReviewStatus) bool`
  - `func (s Status) Label() string`、`func (m ModuleStatus) Label() string`、`func (t TaskStatus) Label() string`、`func (r ReviewStatus) Label() string`（返回中文标签）

- [ ] **Step 1: 写失败测试** `internal/contract/contract_test.go`，断言：
  - `StatusOK=="ok"`、`StatusNoDevice=="no_device"`、`StatusUnsupported=="unsupported"`、`StatusError=="error"`、`StatusUnknown=="unknown"`；
  - `ModuleMissing=="missing"`、`ModulePartial=="partial"`、`ModuleError=="error"`、`ModuleOK=="ok"`；
  - `ExitOK==0 && ExitError==1 && ExitPartial==2`；
  - `contract.CanTransition(TaskPending, TaskRunning)==true`、`CanTransition(TaskRunning, TaskCompleted)==true`、`CanTransition(TaskCompleted, TaskRunning)==false`、`CanTransition(TaskRunning, TaskPending)==false`；
  - `CanReviewTransition(ReviewPending, ReviewApproved)==true`、`CanReviewTransition(ReviewApproved, ReviewPending)==false`；
  - `StatusOK.Label()=="正常"`、`StatusNoDevice.Label()=="无设备"`（中文标签在此定死）。

- [ ] **Step 2: 运行测试确认失败** `go test ./internal/contract/ -v`，预期 FAIL（包不存在/类型未定义）。

- [ ] **Step 3: 实现契约** 建 `go mod init aisuan`；在 `internal/contract/` 写上述类型与常量。`CanTransition` 按说明书第三节迁移表实现：`pending→running|canceled`、`running→completed|failed|timeout|canceled|interrupted`、`completed|failed|timeout|interrupted→needs_review`、`needs_review→canceled`；`CanReviewTransition`：`pending_review→approved|rejected|deferred`、`deferred→pending_review`、`rejected→pending_review`。TaskStatus 枚举：`TaskPending/TaskRunning/TaskCompleted/TaskFailed/TaskCanceled/TaskTimeout/TaskInterrupted/TaskNeedsReview`；ReviewStatus 枚举：`ReviewPending/ReviewApproved/ReviewRejected/ReviewDeferred`。中文标签映射：pending=待执行、running=运行中、completed=已完成、failed=失败、canceled=已取消、timeout=超时、interrupted=中断、needs_review=待核实；pending_review=待复核、approved=人工通过、rejected=人工不通过、deferred=暂缓交付；ok=正常、unknown=未知、no_device=无设备、unsupported=不支持、error=读取失败。

- [ ] **Step 4: 运行测试确认通过** `go test ./internal/contract/ -v`，预期 PASS。

- [ ] **Step 5: 提交** `git init && git add go.mod internal/contract .gitignore && git commit -m "add contract package (types/status/exit codes/state machine)"`。

---

### Task 2: Collector 接口、注册表与命令执行助手

**Files:**
- Create: `internal/collector/collector.go`
- Create: `internal/collector/exec.go`
- Test: `internal/collector/collector_test.go`

**Interfaces:**
- Consumes: `contract.Mode`, `contract.Module`（Task 1）。
- Produces:
  - `type Collector interface { Name() string; RequiredTools() []string; Collect(ctx context.Context, mode contract.Mode) (*contract.Module, error) }`
  - `func All() []Collector`（顺序固定：cpu, memory, disk, network, gpu, bmc, raid, motherboard）
  - `func ByName(name string) (Collector, bool)`
  - `func RequiredTools() []string`（对 `All()` 各采集器的 `RequiredTools` 去重合并）
  - `func run(ctx context.Context, name string, args ...string) (stdout string, err error)`（失败时 err 携带 stderr）

- [ ] **Step 1: 写失败测试** `internal/collector/collector_test.go`：用内联 fake collector 断言 `All()` 返回 8 个且顺序正确；`ByName("cpu")` 命中且 `Name()=="cpu"`；`ByName("nope")` 返回 `ok==false`；`RequiredTools()` 去重后含 `lscpu` 且无重复项；`run` 对 `echo hello` 返回 `"hello"`，对不存在命令返回非 nil err。

- [ ] **Step 2: 运行测试确认失败** `go test ./internal/collector/ -v`。

- [ ] **Step 3: 实现** `All()` 返回按顺序构造的八大采集器；`ByName` 线性查找；`RequiredTools` 汇总去重。`run` 用 `exec.CommandContext` 组合 stdout，失败时把 stderr 拼进 error。

- [ ] **Step 4: 运行测试确认通过** `go test ./internal/collector/ -v`。

- [ ] **Step 5: 提交** `git add internal/collector/collector.go internal/collector/exec.go internal/collector/collector_test.go && git commit -m "add collector interface, registry, exec helper"`。

---

### Task 3: CPU 采集器（模板）

**Files:**
- Create: `internal/collector/cpu.go`
- Create: `testdata/lscpu.json`（执行时用 `lscpu -J > testdata/lscpu.json` 捕获本机真实输出）
- Test: `internal/collector/cpu_test.go`

**Interfaces:**
- Consumes: `Collector`, `contract.*`（Task 1/2）。
- Produces: `type CPU struct{}` 实现 `Collector`；`func parseLscpu(out string) *contract.Module`。
- 字段映射（`Data` 的 key，全部是叶子 `Measurement`）：`model`←`Model name`(string)、`sockets`←`Socket(s)`(int)、`cores`←`Core(s) per socket`(int)、`threads`←`Thread(s) per core`(int)、`base_clock_mhz`←`CPU max MHz`(float)。`RequiredTools()==[]string{"lscpu"}`。mock：`mockModule()` 返回一套含 `model/sockets/cores/threads/base_clock_mhz`、`status=ok`、`source="mock"` 的样本。

- [ ] **Step 1: 写失败测试** `cpu_test.go`：读 `testdata/lscpu.json`，`parseLscpu` 后断言 `Data["model"].Value` 等于样本里的 model 字符串、`Data["sockets"].Value` 为样本整数、`Data["base_clock_mhz"].Status==contract.StatusOK`、模块 `Status==contract.ModuleOK`；`CPU{}.Name()=="cpu"`、`RequiredTools()` 含 `lscpu`；`Collect(ctx, ModeMock)` 返回 `Status==ModuleOK` 且 `Data["model"].Source=="mock"`。

- [ ] **Step 2: 运行测试确认失败** `go test ./internal/collector/ -run CPU -v`。

- [ ] **Step 3: 实现** `Collect` 里 `if mode==ModeMock { return c.mockModule(), nil }`；真实分支 `run(ctx, "lscpu", "-J")` 后调 `parseLscpu`。`lscpu -J` 顶层是 `{"lscpu":[{"field":"Model name","data":"..."},...]}`，用 `encoding/json` 解成 `[]struct{Field,Data string}` 再建映射。

- [ ] **Step 4: 运行测试确认通过** `go test ./internal/collector/ -run CPU -v`。

- [ ] **Step 5: 提交** `git add internal/collector/cpu.go internal/collector/cpu_test.go testdata/lscpu.json && git commit -m "add CPU collector"`。

> 后续 4~10 号采集器沿用本任务模式：`Name()/RequiredTools()/Collect/parse*/mockModule()` 四件套 + `testdata/<命令>` 样本回放测试。以下各任务只写差异（字段映射与命令），步骤与 CPU 任务一致。

---

### Task 4: 内存采集器

**Files:** `internal/collector/memory.go`, `testdata/dmidecode-memory.txt`（`dmidecode -t memory` 捕获）, `internal/collector/memory_test.go`

**Interfaces:** `type Memory struct{}` 实现 `Collector`；`func parseDmidecodeMemory(out string) *contract.Module`。`RequiredTools()==[]string{"dmidecode"}`。
- `Data` 结构：`dimms`（`[]contract.Record`，每元素字段 `slot`←`Locator`、`type`←`Type`、`capacity`←`Size`、`speed`←`Speed`、`part_number`←`Part Number`、`serial`←`Serial Number`、`vendor`←`Manufacturer`）、`total_modules`（`Measurement`，已安装条数）、`total_capacity`（`Measurement`，单位 GB，所有 `Size` 求和）。`Size=="No Module Installed"` 的槽位不进入 `dimms`，也不计入 total。
- **Review Focus 1 断言**：无 DIMM 样本时 `dimms` 为 `[]contract.Record{}`、`total_modules.Value==0`、模块 `Status==ModuleMissing`。

---

### Task 5: 磁盘采集器

**Files:** `internal/collector/disk.go`, `testdata/lsblk.json`（`lsblk -d -J -o NAME,MODEL,SIZE,SERIAL,TRAN,FIRMWARE` 捕获）, `testdata/smartctl.txt`（`smartctl -a /dev/<disk>` 捕获，执行时按机器实际盘选一例）, `internal/collector/disk_test.go`

**Interfaces:** `type Disk struct{}` 实现 `Collector`；`func parseDisks(lsblkJSON string) *contract.Module`；`func attachSMART(m *contract.Module, smartctlOut string) *contract.Module`。`RequiredTools()==[]string{"lsblk","smartctl"}`。
- `Data`：`disks`（`[]contract.Record`，每元素 `name`←`NAME`、`model`←`MODEL`、`capacity`←`SIZE`（字节数）、`serial`←`SERIAL`、`interface`←`TRAN`、`firmware`←`FIRMWARE`、`power_on_hours`←SMART `Power_On_Hours`、`temperature`←SMART `Temperature_Celsius`、`smart_errors`←SMART 错误计数）。SMART 读取失败时 `power_on_hours/temperature/smart_errors` 用 `status=error` + detail。
- **Review Focus 1 断言**：空 `lsblk`（无磁盘）时 `disks` 空、模块 `Status==ModuleMissing`。

---

### Task 6: 网卡采集器

**Files:** `internal/collector/network.go`, `testdata/ip-link.json`（`ip -j link` 捕获）, `testdata/lspci.txt`（`lspci -vv` 捕获）, `internal/collector/network_test.go`

**Interfaces:** `type Network struct{}` 实现 `Collector`；`func parseNetwork(ipLinkJSON string) *contract.Module`。`RequiredTools()==[]string{"ip","ethtool"}`。
- `Data`：`interfaces`（`[]contract.Record`，仅含物理网卡，排除 `lo` 与虚拟口；每元素 `name`←`ifname`、`link_speed`←`ethtool <if>` 的 `Speed`、`pcie_bandwidth`/`pcie_speed`←`lspci -vv` 的 `LnkCap`/`LnkSta`、`serial`←`ethtool -P <if>` 的永久 MAC）。`ethtool`/`lspci` 缺失或读不到时对应叶子 `status=error`。
- **Review Focus 1 断言**：仅 `lo` 时 `interfaces` 空、模块 `Status==ModuleMissing`。

---

### Task 7: GPU 采集器

**Files:** `internal/collector/gpu.go`, `testdata/nvidia-smi.csv`（`nvidia-smi --query-gpu=name,memory.total,power.draw,temperature.gpu,ecc.mode.current --format=csv,noheader` 捕获）, `testdata/nvidia-smi-topo.txt`（`nvidia-smi topo -m` 捕获）, `testdata/nvidia-smi-q.txt`（`nvidia-smi -q` 捕获，含 ECC Errors 段）, `internal/collector/gpu_test.go`

**Interfaces:** `type GPU struct{}` 实现 `Collector`；`func parseGPU(csv string) *contract.Module`；`func applyGPUQBlocks(gpus []contract.Record, blocks []gpuQBlock)`；`func applyGPUECCBlocks(gpus []contract.Record, blocks []gpuQBlock)`；`func parseECCBlock(out string) contract.Record`。`RequiredTools()==[]string{"nvidia-smi"}`。
- `Data`：`gpus`（`[]contract.Record`，每元素 `index`、`model`←`name`、`pci_bus_id`、`memory`←`memory.total`（MiB）、`power`←`power.draw`、`temperature`←`temperature.gpu`、`ecc_status`←`ecc.mode.current`（Enabled/Disabled）、`pcie_info`←`nvidia-smi -q` 的 PCIe 字段，以及始终采集的 ECC 详情字段：`ecc_mode_current`、`ecc_mode_pending`、`ecc_volatile_sram_correctable`、`ecc_volatile_sram_uncorrectable_parity`、`ecc_volatile_sram_uncorrectable_sec_ded`、`ecc_volatile_dram_correctable`、`ecc_volatile_dram_uncorrectable`、`ecc_aggregate_sram_correctable`、`ecc_aggregate_sram_uncorrectable_parity`、`ecc_aggregate_sram_uncorrectable_sec_ded`、`ecc_aggregate_dram_correctable`、`ecc_aggregate_dram_uncorrectable`、`ecc_aggregate_sram_threshold_exceeded`、`ecc_aggregate_sram_sources_l2`、`ecc_aggregate_sram_sources_sm`、`ecc_aggregate_sram_sources_microcontroller`、`ecc_aggregate_sram_sources_pcie`、`ecc_aggregate_sram_sources_other`、`ecc_channel_repair_pending`、`ecc_tpc_repair_pending`、`ecc_unrepairable_memory`）；模块级 `nvlink_topology`←`topo -m` 输出文本。ECC 详情通过 `nvidia-smi -q -d ECC` 按 GPU 块采集。表格输出新增 ECC 树形表：第一列表头 `ECC PARAMETER`（固定嵌套参数层级，用缩进区分分组），其后每张 GPU 一列（表头 `GPU<index> <pci_bus_id>`）。`nvidia-smi` 返回 "No devices were found" 时模块 `Status==ModuleMissing`。
- **Review Focus 1 断言**：无 GPU 样本时 `gpus` 空、模块 `Status==ModuleMissing`。

---

### Task 8: BMC 采集器

**Files:** `internal/collector/bmc.go`, `testdata/ipmitool-mc.txt`（`ipmitool mc info` 捕获）、`testdata/ipmitool-sdr.txt`（`ipmitool sdr` 捕获）、`testdata/ipmitool-sel.txt`（`ipmitool sel elist` 捕获，可为空文件）, `internal/collector/bmc_test.go`

**Interfaces:** `type BMC struct{}` 实现 `Collector`；`func parseBMC(mcInfo, sdr, sel string) *contract.Module`。`RequiredTools()==[]string{"ipmitool"}`。
- `Data`：`controller`（`Measurement`，`mc info` 的 `Product Name`/`Manufacturer`）、`firmware`（`Firmware Revision`）、`sensors`（`map[string][]Measurement`：`temperature`/`power`/`fan` 三条，从 `sdr` 解析）、`sel_log`（`Measurement`，`sel elist` 条数或原文摘要）。工具缺失（`exec.LookPath` 失败）时模块 `Status==ModuleError`、每个叶子 `status=error`、detail=`"ipmitool 未安装"`。
- **Review Focus 2 断言**：模拟工具缺失路径（注入不存在的命令名）→ 模块 `Status==ModuleError`、叶子 `status=error`。

---

### Task 9: RAID 采集器

**Files:** `internal/collector/raid.go`, `testdata/storcli-show.txt`（`storcli /c0 show all` 捕获，若本机无卡则用文档样本）, `internal/collector/raid_test.go`

**Interfaces:** `type RAID struct{}` 实现 `Collector`；`func parseRAID(out string) *contract.Module`。`RequiredTools()==[]string{"storcli"}`。
- `Data`：`controller_model`、`firmware`、`logical_drives`（`[]contract.Record`）、`physical_drives`（`[]contract.Record`）、`raid_level`、`health`。工具缺失 → `Status==ModuleError` + 叶子 `status=error` + detail `"storcli 未安装"`（**Review Focus 2**）。

---

### Task 10: 主板采集器

**Files:** `internal/collector/motherboard.go`, `testdata/dmidecode-baseboard.txt`（`dmidecode -t baseboard` 捕获）、`testdata/dmidecode-bios.txt`（`dmidecode -t bios` 捕获）, `internal/collector/motherboard_test.go`

**Interfaces:** `type Motherboard struct{}` 实现 `Collector`；`func parseMotherboard(baseboard, bios string) *contract.Module`。`RequiredTools()==[]string{"dmidecode"}`。
- `Data`：`serial`←baseboard `Serial Number`、`vendor`←`Manufacturer`、`bios_version`←bios `Version`。

---

### Task 11: `check-tools` 工具探测（叶子包）

**Files:**
- Create: `internal/checktools/checktools.go`
- Test: `internal/checktools/checktools_test.go`

**Interfaces:**
- Consumes: `contract.ToolInfo`, `contract.ExitOK/ExitPartial`（Task 1）。
- Produces:
  - `type LookPathFn func(string) (string, error)`
  - `func Detect(tools []string, lookPath LookPathFn) map[string]contract.ToolInfo`（lookPath 为 nil 时用 `exec.LookPath`）
  - `func Status(tools map[string]contract.ToolInfo) int`（有缺失 → `ExitPartial`，否则 `ExitOK`）

- [ ] **Step 1: 写失败测试** `checktools_test.go`：用 fake `LookPathFn`（对 `"lscpu"` 返回路径、对 `"storcli"` 返回 error）断言 `Detect([]string{"lscpu","storcli"}, fake)["lscpu"].Present==true`、`["storcli"].Present==false`、`Status(...)==contract.ExitPartial`。

- [ ] **Step 2: 运行测试确认失败** `go test ./internal/checktools/ -v`。

- [ ] **Step 3: 实现** `Detect` 逐工具 `lookPath`，成功则 `Present=true`（版本探测 M1 留空 `Version`，`--check-tools` 只报有无）。

- [ ] **Step 4: 运行测试确认通过** `go test ./internal/checktools/ -v`。

- [ ] **Step 5: 提交** `git add internal/checktools && git commit -m "add check-tools dependency detection"`。

---

### Task 12: CLI 命令树与退出码

**Files:**
- Create: `internal/cli/root.go`
- Create: `internal/cli/render.go`（表格渲染，`text/tabwriter`）
- Create: `internal/collector/report.go`（`CollectReport` 组装）
- Test: `internal/cli/root_test.go`

**Interfaces:**
- Consumes: `contract.Report/Mode`, `collector.All/ByName/CollectReport/RequiredTools`, `checktools.Detect/Status`（Task 1/2/11）。
- Produces:
  - `func Execute() int`（返回进程退出码；`cmd/aisuan/main.go` 调它后 `os.Exit`）
  - `func CollectReport(ctx context.Context, mode contract.Mode, names []string) (*contract.Report, error)`（在 `internal/collector` 包；`names` 空=全模块；组装 `device`（hostname + DMI system-uuid，失败回退 hostname）、`toolchain`（`checktools.Detect(RequiredTools(), nil)`）、`modules`）
- 命令树：根 `aisuan` 挂持久 flag `--mock --json --output --config --verbose`；查询 flag `--cpu --memory --disk --network --gpu --bmc --raid --motherboard --all`（互斥，恰好一个）；`--gpu` 自动采集并渲染 ECC 详情表（无单独 `--ecc` flag）；子命令 `check-tools`（`checktools.Detect(collector.RequiredTools(), nil)` + 打印 + `checktools.Status`）。`stress/task/review/report/tui/agent` 留到 M2/M3/M4，M1 不注册。默认输出表格，`--json` 输出 `contract.Report` 的 JSON。

- [ ] **Step 1: 写失败测试** `root_test.go`（全部用 `--mock`，不依赖真实硬件）：
  - `Execute()` 场景：`--cpu --memory` → 返回 `1`；`--ecc`（已移除的未知参数）→ 返回 `1`；`--all` 与 `--cpu` 同给 → 返回 `1`（**Review Focus 3/4**）；
  - `--gpu --json --mock` → 返回 `0`，stdout 可 `json.Unmarshal` 成 `contract.Report` 且 `Mode==ModeMock`；
  - `--all --json --mock` → 返回 `0`，`len(Modules)==8`；
  - 断言 mock 报告的 `Modules["cpu"].Data["model"].(contract.Measurement).Source=="mock"`（**Review Focus 5**）。

- [ ] **Step 2: 运行测试确认失败** `go test ./internal/cli/ -v`。

- [ ] **Step 3: 实现** 用 Cobra 建根命令，`Args`/`PreRunE` 校验 flag 互斥（`--ecc` 已移除）；查询分支按选中模块调用 `CollectReport`，映射模块 `ModuleStatus` 到退出码（任一非 `ModuleOK` → `2`，否则 `0`）；参数校验失败 → `1`。`render.go` 用 `text/tabwriter` 输出对齐表格。测试里捕获 stdout 用注入的 `Execute` 变体（`Execute` 内部把输出写到可注入的 `io.Writer`，默认 `os.Stdout`）。

- [ ] **Step 4: 运行测试确认通过** `go test ./internal/cli/ -v`。

- [ ] **Step 5: 提交** `git add internal/cli internal/collector/report.go && git commit -m "add CLI command tree, renderer, report assembly, exit-code mapping"`。

---

### Task 13: 入口与端到端

**Files:**
- Create: `cmd/aisuan/main.go`
- Create: `Makefile`（`build` 目标：`GOPROXY=https://goproxy.cn,direct go build -o aisuan ./cmd/aisuan`；`test` 目标：`go test ./...`）
- Test: 端到端脚本（手动验证，不入单测）

**Interfaces:**
- Consumes: `cli.Execute`（Task 12）。
- Produces: `cmd/aisuan/main.go` 的 `func main()`：`os.Exit(cli.Execute())`。

- [ ] **Step 1: 实现 `main.go` 与 `Makefile`** `main.go` 仅调用 `cli.Execute()` 并 `os.Exit`。

- [ ] **Step 2: 构建** 运行 `make build`，预期产出 `./aisuan`（无报错）。

- [ ] **Step 3: 端到端验证** 依次运行并核对：
  - `./aisuan --all --json --mock | python3 -c "import sys,json; d=json.load(sys.stdin); assert d['mode']=='mock' and len(d['modules'])==8; print('OK')"` → `OK`，exit 0；
  - `./aisuan --cpu`（真实模式）与 `lscpu` 手工比对 model/sockets 一致；
  - `./aisuan check-tools` 报告 `lscpu/dmidecode/smartctl/lspci/nvidia-smi/lsblk` present、`ipmitool/storcli` missing，exit 2；
  - `./aisuan --cpu --memory` → exit 1 且报参数冲突。

- [ ] **Step 4: 全量测试** 运行 `make test`，预期全部 PASS。

- [ ] **Step 5: 提交** `git add cmd/aisuan/main.go Makefile && git commit -m "add entry point and Makefile; M1 end-to-end verified"`。
