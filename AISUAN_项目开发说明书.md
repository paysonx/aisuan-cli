# AISUAN 服务器交付验收平台 — 项目开发说明书（修订版）

> **文档定位**：本文是 AISUAN 项目的开发基线总文档，用来对齐产品目标、功能边界、技术选型、**数据与运行契约**、以及各里程碑的验收标准。项目主打**离线优先、精简实用、只读检测**。
>
> **修订说明**：相比上一版，本版（1）把"产品需求"与"可执行契约"分层，补齐了统一数据结构、状态机、退出码、文件布局、任务持久化、CLI 命令树等契约；（2）把版本号直线 `v0.1→v3.0` 重切为 **M1~M5 里程碑 + 能力轴**，让"先跑通单机"直接体现在里程碑结构里；（3）**2026-12-22 交付冲刺版**：按与产品负责人反复对齐后定稿的范围，落地 **Z1~Z6 六分区交付流程**（环境预检 → 硬件采集 → 压测准备 → 压测执行 → 二次采集与人工复核 → 报告与证据包），CLI 与 TUI 全流程走通，Web 服务端交付内网基础版（节点上报/SSH 终端/文件/报告归档在线查看），并在真实开发机（AMD 9950X3D + RTX 5060 Ti 16GB）上完成一轮真实验收（90 秒 gpu_burn + 温度/功耗采样 + Xid 采集 + 六章 PDF 报告）。（4）报告呈现改进：分章连续排版、硬件清单表格化、容量人性化、正文去除任务 ID、落款统一"交付实施部"。全文以本 `.md` 为唯一事实来源；同目录 `.docx` 由本版自动生成。

---

## 一、产品定义

### 1. 我们要做什么
把一台服务器从进场登记、人工装机、通电测试、硬件核对、生成配置单、GPU 压测到人工确认并出报告的全过程，串成一套**可重复、可追溯**的标准工具链。

针对不同使用场景提供三个入口，底层共用同一套采集和测试能力：
- **熟练工程师**：用 **CLI** 命令行快速查硬件、跑压测、导数据。
- **一线/初级工程师**：用 **TUI** 终端界面按菜单引导操作，不容易漏项或输错命令。
- **批量交付工程师**：用 **Web 服务端** 集中管理多台机器、批量下发任务和归档报告。

### 2. 适用范围与绝对红线

| 维度 | 明确界定 |
| :--- | :--- |
| 目标机器 | x86_64 OEM 服务器；首个支持系统为 **Ubuntu Server 24.04 LTS**；先做有盘场景，后续扩展无盘（PXE）启动。 |
| 运行环境与权限 | 车间、客户现场或隔离内网，**核心功能完全离线可用**。工具默认以 **root 权限**运行（保证能直接读取各类硬件底层信息）。 |
| 覆盖硬件 | CPU、内存、磁盘、网卡（优先支持 ConnectX）、GPU（优先支持 NVIDIA 数据中心卡）、BMC、RAID 卡、服务器 OEM 信息、电源（PSU）。 |
| 业务范围 | 硬件信息采集、配置单生成、基础参数核对、GPU 压力测试、人工复核录入、交付报告生成、批量节点管理。 |
| **明确不做的事** | **1. 不自动判定整机合格**：软件只出数据和异常提示，最终合格与否必须由交付工程师人工确认。<br>**2. 不改动硬件状态**："只读检测"的意思是只查信息，**严禁自动刷固件、改 BIOS/RAID 配置、擦除数据或自动修复**。<br>**3. 不做大而全的运维平台**：不写非 GPU 压测（如磁盘写入压测、网络打流），也不做复杂的工作流引擎或多余的后台兜底服务。 |

### 3. 开发原则
- **先跑通单机，再做集群**：先把单台服务器的采集和 GPU 压测做稳，再扩多机批量管理。
- **三端逻辑一致**：CLI、TUI 和中央服务看到的数据口径、状态定义和业务规则必须一致；实现上强制三端共用同一套 `internal/contract` 与 `internal/collector`，不允许各自维护一份状态定义。
- **不掺水、不造假**：模拟模式只用来开发调试，绝对不能混进正式客户报告；实机上没测过的功能，不能对外宣称支持。
- **模块化扩展**：新硬件或新功能尽量做成独立模块往里接，尽量不动已经稳定的老代码；如果确实需要调整公共代码，改完必须跑通已有功能测试。

---

## 二、架构与技术选型

### 1. 两个交付程序，三个操作入口
整个项目只交付**两个可执行文件**，保持部署极简：
1. **`aisuan`**（装在被测服务器上）：自带 **CLI**、**TUI** 和 **Agent** 三种运行模式。单机交付时只装这一个程序就能干活，不依赖中央服务。
2. **`aisuan-server`**（装在控制机上）：提供 Web 管理界面、HTTP API、任务下发和报告集中存储。中央服务挂了，不影响被测机上已经跑起来的本地测试。

### 2. 技术栈约定
- **开发语言与界面**：统一用 **Go** 开发核心逻辑、CLI、TUI、Agent 和服务端。CLI 用 **Cobra**，TUI 用 **Bubble Tea + Bubbles**。
- **后台长任务**：Linux 上的 GPU 压测等长任务交给 **systemd** 托管，这样 SSH 断开不会中断任务。
- **数据库**：中央服务首版用单体服务 + **SQLite**（开启 WAL 模式提高并发读性能）。数据读写封装在独立存储层 `internal/store` 里，后续节点规模上来出现写入瓶颈时，再平滑迁到 **PostgreSQL**。

### 3. 核心共享模块
业务层只做真正需要共用的东西，不提前过度设计：
- **硬件采集与基础诊断**（`internal/collector`）：调用系统或厂商工具读硬件参数，保留原始输出、数据来源和报错信息。
- **任务与压测管理**（`internal/task` + `internal/stress`）：`internal/task` 负责任务生命周期、本地锁、状态文件、systemd 托管与日志留存；`internal/stress` 负责工具解析、GPU 预检、持久模式开启与五个压测/诊断工具适配。
- **交付流程编排**（`internal/flow` + `internal/delivery`）：`internal/flow` 维护 Z1~Z6 六分区状态（`state/delivery-<machine>.json`，契约见 `internal/contract/phase.go`）；`internal/delivery` 负责 run 目录（`delivery/<machine>/<序号>/`）、压测计划 stress-plan.json、温度采样 CSV、Xid 采集、配置单/异常归集与证据包打包。
- **配置单与报告生成**（`internal/report` + `internal/pdf`）：`internal/report` 生成结构化 JSON 配置单与异常/未实机验证归集；`internal/pdf` 用 gopdf 渲染六章中文 PDF（内嵌 Droid CJK 与 DejaVu 拉丁双字体，纯 Go 温度曲线）。
- **服务端**（`internal/server` + `internal/webui`）：HTTP API（节点心跳/节点列表/报告归档/在线查看）、SSH 终端（websocket + xterm.js）、SFTP 文件上下传、SQLite 存储；`internal/webui` 内嵌静态 Web 界面。

### 4. Go 项目结构（monorepo）

```
aisuan/
├── cmd/
│   ├── aisuan/           # CLI + TUI + Agent 入口
│   └── aisuan-server/    # 中央服务入口（内网基础版已交付）
├── internal/
│   ├── contract/         # 单一事实来源：JSON schema、状态机、退出码、六分区、复核结论、压测预设
│   ├── collector/        # 硬件采集：cpu / memory / disk / network / gpu / bmc / raid / oem / psu（含原始输出落盘）
│   ├── stress/           # GPU 压测工具适配、预检、持久模式与进度采样
│   ├── task/             # 任务管理、本地锁、状态文件、systemd 托管
│   ├── flow/             # Z1~Z6 六分区交付流程状态机与落盘
│   ├── delivery/         # run 目录、压测计划、温度/Xid 监控、配置单、证据包
│   ├── report/           # 配置单生成、异常与未实机验证归集
│   ├── pdf/              # 六章中文 PDF 渲染（gopdf，双字体内嵌）
│   ├── cli/              # Cobra 命令树（六分区命令 + 采集 + 压测 + 任务）
│   ├── tui/              # Bubble Tea 六分区交互界面
│   ├── server/           # HTTP API：心跳/节点/归档/SSH 终端/文件（SQLite）
│   └── webui/            # 内嵌 Web 界面（xterm.js 终端）
├── internal/mock/        # 模拟数据源（与真实采集隔离）
├── testdata/             # 脱敏后的真实命令输出样本（用于单测与解析回归）
├── go.mod
└── go.sum
```

---

## 三、数据与运行契约（新增，核心）

> 这一层是"三端逻辑一致"的落地，也是 v0.1 骨架必须首先冻结的东西。所有硬件字段、状态、退出码、文件路径只在这里定义一次，CLI / TUI / Agent / Server 一律引用 `internal/contract`。

### 1. 统一 JSON 数据结构

#### 1.1 叶子值统一编码：`measurement`

每一个最小数据项都是同一个形状，**绝不用 `0` 或猜测值糊弄**：

```json
{
  "value":  2400,          // number | string | null；status != ok 时为 null
  "unit":   "MHz",         // 无单位给空字符串 ""
  "source": "lscpu",       // 来源命令 / 工具
  "status": "ok",          // 见下方枚举
  "detail": ""             // status != ok 时的原因文本
}
```

字段状态枚举 `status`（对应说明书"未知/无设备/不支持/读取失败"四种，外加正常态）：

| status | 含义 | value | detail |
| :--- | :--- | :--- | :--- |
| `ok` | 有值且可信 | 有效值 | 空 |
| `unknown` | 未知：工具未给出该字段 | null | 说明 |
| `no_device` | 无设备：本机没有该硬件 | null | 说明 |
| `unsupported` | 不支持：系统/工具不支持此项 | null | 说明 |
| `error` | 读取失败：工具报错 | null | 错误信息 |

#### 1.2 模块结构

每个硬件模块是 `{ status, data, warnings }`。`data` 是一棵树：**叶子永远是 `measurement`**，但多设备模块（内存条、磁盘、网卡、GPU）用**列表/嵌套对象**承载，例如：

```json
{
  "status": "ok",            // ok | partial | missing | error（模块级）
  "data": {
    "model": { "value":"...", "unit":"", "source":"lscpu", "status":"ok" },           // 叶子
    "disks": [ { "name":{...}, "serial":{...} }, { "name":{...}, "serial":{...} } ]   // 多设备用列表
  },
  "warnings": ["..."]        // 人类可读的异常提示，可为空数组
}
```

`data` 值允许四类：`measurement`（叶子）、`[]measurement`（同类叶子列表）、`[]record`（设备记录列表，`record = map[string]measurement`）、嵌套 `object`（用于扩展分组）。

模块级 `status` 规则：
- `ok`：所有叶子 `ok`；
- `partial`：至少一个叶子非 `ok`，但模块整体有数据；
- `missing`：无设备（如无 GPU）；
- `error`：模块整体读不到（工具缺失 / 全部失败）。

#### 1.3 顶层报告

```json
{
  "schema_version": "1.0",
  "mode": "real",                     // real | mock（mock 必须显式、且不写进正式报告）
  "device": {
    "identity": "mobo-uuid+mac 指纹",  // 硬件指纹，不依赖 IP
    "hostname": "node-01",
    "os": "Ubuntu 24.04 LTS",
    "collected_at": "2026-01-01T00:00:00Z"
  },
  "toolchain": { "lscpu": {"present": true, "version": "..."}, "smartctl": {"present": false, "version": ""} },
  "modules": { "cpu": {}, "memory": {}, "disk": {}, "network": {}, "gpu": {}, "bmc": {}, "raid": {}, "oem": {}, "psu": {} }
}
```

#### 1.4 九大模块采集字段

| 模块 | 字段（`--<模块>`） | 备注 |
| :--- | :--- | :--- |
| CPU | cpus(socket / model / manufacturer / family / cores / threads / logical_threads / core_count / core_enabled / thread_count / thread_enabled / max_clock_mhz / min_clock_mhz) / model / sockets / cores / threads / total_cores / total_threads / max_clock_mhz / min_clock_mhz | 规格来自 lscpu；插槽列表与 manufacturer / family / core_count / core_enabled / thread_count / thread_enabled 来自 `dmidecode -t 4` 文本输出（该命令无 JSON 输出）；`dmidecode` 缺块时不伪造 CPU 行，模块记 partial；`logical_threads` 为每路线程数（cores × threads），`total_cores` / `total_threads` 汇总已安装插槽 |
| 内存 | dimms(locator / serial / part_number / type / size / configured_speed / speed / manufacturer) / total_modules / total_capacity | 采集全量槽位占位；`size` 原样保留 `数值+单位`（不转换单位）；`total_capacity` 由已安装条目的 size 相加得到；当前频率取 `Configured Memory Speed`，最大频率取 `Speed`；表格列顺序为槽位/序列号/物料号/类型/容量/当前频率/最大频率/厂商/计数，厂商列直接显示原始值，计数按槽位行显示 1..N |
| 磁盘 | name / model / capacity / serial / interface / firmware / power_on_hours / power_cycles / unsafe_shutdowns / temperature / smart_test_result | 采集时排除传输接口为 usb 的设备；基本信息与 SMART 信息合并为一张表，SMART 测试结果显示 PASSED 或 不合格 |
| 网卡 | pci_nics / cx_cards / cx_count / cx_function_count / rdma_devices / rdma_ports / port_configs | 离线静态资产，按完整 PCI 地址关联。下表列出各分区字段与命令。 |
| GPU | gpus(index / model / pci_bus_id / serial / memory / power / current_power_limit / temperature / vbios_version / image_version / ecc_status / pcie_info / pcie_gen_max / pcie_gen_current / pcie_link_width_max / pcie_link_width_current / ECC 详情字段，含 Aggregate Uncorrectable SRAM Sources 的 SRAM L2/SM/Microcontroller/PCIE/Other) / nvlink_topology / nvlink_status / p2p_pcie / p2p_nvlink | `--gpu` 始终采集 ECC 详情；ECC 单独成一张树形表：行是固定嵌套参数层级（ECC Mode、ECC Errors→Volatile/Aggregate/Aggregate Uncorrectable SRAM Sources 等），列是各 GPU（表头含 busid），ECC 值直接输出原始值（不翻译为中文）。info 表展示序列号（位于 NAME 后一列）、当前最大功耗（`current_power_limit`，来自 `power.limit` / `Current Power Limit`）、VBIOS、Image Version；PCIe 代数与链路宽度的 Max/Current 分列展示；仅接受 10 列 CSV 输出，`nvidia-smi -q` / `-q -d ECC` 缺少 `GPU <busid>` 头行时不整段当作单卡；展示层对 PCI 地址去掉全 0 domain 前缀（如 `00000000:01:00.0` → `01:00.0`），JSON 保留原始值。nvlink_status（`nvidia-smi nvlink --status`）、p2p_pcie（`topo -p2p p`）、p2p_nvlink（`topo -p2p n`）保留原始输出文本与 status/source；不支持或失败记 unsupported/unknown，不中断模块采集 |
| BMC | controller / firmware / sensors（`ipmitool sdr` 原始输出） / sel_log（`ipmitool sel elist` 原始输出） / fru（`ipmitool fru print` 原始输出） | 用 ipmitool 采集；传感器不分类，保留原始输出；SEL 与 FRU 保留原文；不假设厂商固定值 |
| RAID | controller_model / serial_number / firmware_version / firmware_package_build / logical_drives / physical_drives / raid_level / controller_status | 解析 `storcli64 /c0 show all`；`firmware_version` 取 `Firmware Version`，`firmware_package_build` 取 `Firmware Package Build`；逻辑盘与物理盘状态显示原始值；`controller_status` 只取 `Controller Status` 原始值，不兜底不映射（缺失时为空），且不在基本信息表展示 |
| OEM | server_name / serial / server_version / server_vendor / bios_version / bios_vendor / bios_release_date / board_model / board_version / board_serial | 服务器名称、唯一序列号、服务器与版本信息；按顺序采集 `dmidecode -t system`、`dmidecode -t bios`、`dmidecode -t baseboard`，以纵向“字段/值”两列表格展示，字段按命令顺序排列；不采集服务器 UUID |
| 电源（PSU） | psus(location / name / manufacturer / serial_number / revision / type / max_power_capacity / status / plugged / hot_replaceable) | 通过 `dmidecode -t 39` 采集；无 System Power Supply 条目时记为缺失 |

> 多设备模块（CPU、内存、磁盘、网卡、GPU、电源）在 `data` 里用列表字段承载：CPU `cpus`、内存 `dimms`、磁盘 `disks`、网卡 `pci_nics`、GPU `gpus`、电源 `psus`，每个列表元素是一条 `record`（`map[string]measurement`），另配总量字段（如 `total_modules` / `total_capacity`）。见 1.2。
>
> **GPU 物理槽位说明**：PCIe 可插拔显卡和 NVLink 基板模组均没有通用的物理槽位查询命令；GPU 侧以 `pci_bus_id`（BDF）作为定位标识，不新增物理槽位字段（`dmidecode -t 9`、`/sys/bus/pci/slots`、`lspci`、`nvidia-smi platform.*` 仅为平台侧间接信息，不保证可用）。

##### 网卡离线验收（`--network`）

以 `lspci -Dnn` 的网络类设备（`02xx`）为准，保留完整 `domain:bus:device.function`。没有驱动或 Linux 接口也保留设备。文本共两个分区、两张表，JSON 路径为 `modules.network.data`；JSON 保留完整原始采集数据与字段。

- **基础网卡**：列出所有 PCI 网卡（含 ConnectX），列顺序为 PCI 地址、厂商、型号、网络接口、永久 MAC、PCIe 链路。合并原网卡基本信息、网卡资产信息、PCIe 链路信息三张表。PCIe 链路显示 `最大 / 当前`（如 `Gen5 x16 / Gen3 x1 (downgraded)`）；速率或宽度无法识别时保持原文，缺失显示 `-`。仅文本精简已识别的厂商、型号和 PCIe 代际；PCI ID、VPD 部件号、序列号、修订版本保留在 JSON，不在基础表默认展示。
- **CX 网卡**：只展示 ConnectX 物理卡，列顺序为 PCI 地址、设备类型、序列号、部件号、固件 / PXE / UEFI、RDMA 设备、网络速率、通道宽度、下次启动协议。固件、PXE、UEFI 取 Current 值合并显示；RDMA 设备按同一物理卡下的 PCI 功能关联；网络速率和通道宽度分别取 `mlxlink -d <RDMA 设备> -p <端口>` Operational Info 的 `Speed` 与 `Width`，单端口直接显示原值，同一卡多端口显示为 `端口1: 400G；端口2: 200G` 与 `端口1: 4x；端口2: 2x`；下次启动协议来自 `mlxconfig` 的 Next Boot（`link_type_p1`/`link_type_p2`）。统计、PSID、基准 GUID/MAC、PCI 设备名称、VPD 修订版本和 RDMA 端口明细保留在 JSON，不再单独占表格。

下表列出 JSON 中保留的字段与命令。

| JSON 数据 | JSON 字段 | 本机只读来源 |
| :--- | :--- | :--- |
| 基础网卡 | `pci_nics[]`：`pci_address`、`device_class`、`vendor_id`、`device_id`、`vendor`、`model`、`interface`、`rdma_device`、`permanent_mac`、`pcie_link_cap`、`pcie_link_sta`、`vpd_part_number`、`serial_number`、`revision` | `lspci -Dnn` 的地址、类别、ID 和描述；`/sys/class/net/*/device` 关联接口；`ethtool -P <接口>` 取 Permanent address；一次 `lspci -Dvv` 按地址分段读取 LnkCap、LnkSta、VPD [PN]/[SN]/[EC]。 |
| ConnectX 板卡资产 | `cx_cards[]`：`pci_address`、`pci_functions`、`vpd_part_number`、`serial_number`、`revision`、`device_type`、`part_number`、`description`、`psid`、`pci_device_name`、`base_guid`、`base_mac`、`firmware_version`、`pxe_version`、`uefi_version` | `mlxfwmanager --query` 按 PCI Device Name（BDF 或 `mst status -v` 对应的 MST 路径）绑定，FW/PXE/UEFI 只取 Current。板卡序列号来自 VPD。 |
| ConnectX 统计 | `cx_count`、`cx_function_count` | 分别统计物理卡、网络类 PF；排除 VF、BlueField 和桥。按有效 Base GUID、Base MAC、VPD 序列号识别跨总线同卡；标识缺失时用含域号的 PCI 总线和设备号归并，此时物理卡数是估计值。 |
| RDMA 端口 | `rdma_devices[]`：`rdma_device`、`port_count`、`node_guid`；`rdma_ports[]`：`rdma_device`、`port`、`port_guid`、`link_layer`、`state`、`physical_state`、`speed`、`width` | `ibstat` 的 CA 与 Port 段，`/sys/class/infiniband/<设备>/device` 关联 PCI；`mlxlink -d <RDMA 设备> -p <端口>` 的 Operational Info 读取 `Speed`、`Width`（仅 CX 端口）。Down/Polling 为正常离线状态；查询失败保留端口记录并将对应字段记为 unknown。 |
| 端口协议配置（下次启动） | `port_configs[]`：`pci_address`、`link_type_p1`、`link_type_p2` | `mlxconfig -d <MST> q` 的 LINK_TYPE_P1/P2 仅取 Next Boot，保留 `IB(1)`、`ETH(2)` 等原值；当前协议看 `link_layer`。 |

**迁移**：旧 `interfaces` 表合入 `pci_nics`，`name` 改为 `interface`，`serial` 改为 `permanent_mac`，`pcie_bandwidth` / `pcie_speed` 改为 `pcie_link_cap` / `pcie_link_sta`。删除协商速率 `link_speed` 与光模块 `optics`（不再返回空数组）。不联网、不写配置、不升级固件。

**依赖与状态**：基础工具清单保留 `ip`、`lspci`。主枚举失败记 `error`，不报零卡；未发现网络设备记 `missing`。可选工具缺失时保留 PCI 信息，字段为 `unknown` 并记录警告。未接网线或没有接口不判故障。

### 2. 状态机（含合法迁移表）

两套状态互相独立、互不替代。

#### 2.1 任务执行状态

状态集合：`待执行`（`pending`） `运行中`（`running`） `已完成`（`completed`） `失败`（`failed`） `已取消`（`canceled`） `超时`（`timeout`） `中断`（`interrupted`） `待核实`（`needs_review`）。CLI 文本输出使用中文标签，状态文件与 `--json` 使用英文枚举值。

合法迁移表（未列出的迁移一律禁止）：

| 从 | 到 | 触发条件 |
| :--- | :--- | :--- |
| 待执行 | 运行中 | 任务被启动 |
| 待执行 | 已取消 | 启动前被取消 |
| 运行中 | 已完成 | 正常结束 |
| 运行中 | 失败 | 运行报错退出 |
| 运行中 | 超时 | 超过设定时限 |
| 运行中 | 已取消 | 人工主动停止 |
| 运行中 | 中断 | 崩溃/断电；重启后检测到 systemd 无进程但状态文件仍在 |
| 已完成/失败/超时/中断 | 待核实 | 人工标记需要核实 |
| 待核实 | 已取消 | 核实后判定作废 |

约束：
- `已完成/失败/超时/中断/已取消` 为终态，**不能自行回到运行中**；
- **"已完成"只说明压测跑完了，不等于机器合格**；
- 异常后的复测**新建一条任务记录**，不改写、不覆盖原记录的终态（原始证据保留）。

#### 2.2 人工验收状态

状态集合：`待复核` `人工通过` `人工不通过` `暂缓交付`。

| 从 | 到 | 触发条件 |
| :--- | :--- | :--- |
| 待复核 | 人工通过 | 人工判定通过 |
| 待复核 | 人工不通过 | 人工判定不通过 |
| 待复核 | 暂缓交付 | 暂缓 |
| 暂缓交付 | 待复核 | 恢复复核 |
| 人工不通过 | 待复核 | 复测后重新复核（生成新记录） |

`人工通过` 为终态；其余判定追加新记录、不改写历史。

### 3. 退出码约定

退出码只表示**这次命令的结果**，绝不表示硬件是否合格。

| 退出码 | 含义 |
| :--- | :--- |
| `0` | 请求的动作完整成功，数据完整可用。 |
| `1` | 参数错误、被预检/锁拒绝、或执行彻底失败，目标没达成。 |
| `2` | 动作完成了，但结果不完整：部分数据缺失 / 无设备 / 工具未就绪 / 有异常提示。 |

按命令的退出码矩阵：

| 命令 | `0` | `1` | `2` |
| :--- | :--- | :--- | :--- |
| `--cpu` 等单项查询 | 该模块 `ok` | 参数冲突 / 未知 flag / 致命错误 | 该模块 `partial/missing/error` |
| `--all` | 所有模块 `ok` | 参数错误 | 至少一个模块非 `ok` |
| `--check-tools` | 所有依赖工具就绪 | 参数错误 | 有工具缺失 |
| `gpu stress <工具>`（默认跟随） | 任务 `completed` | 参数错误 / 预检失败 / 工具缺失 / 锁冲突 / 启动失败；或任务终态为 `failed`/`timeout`/`canceled`/`interrupted` | — |
| `gpu stress ... --detach` 或 `--json` | 任务启动成功 | 参数错误 / 预检失败 / 工具缺失 / 锁冲突 / 启动失败 | — |
| `task list/show/logs` | 查询/读取成功（目标任务失败时 `task logs` 仍返回 0） | 参数错误 / 记录不存在 | — |
| `task cancel` | 取消成功 | 参数错误 / 任务不在可取消态 | — |
| `precheck` | 全部必需工具就绪 | 致命错误 | 有工具缺失 |
| `collect` / `second-collect` | 采集完成且所有模块 `ok` | 致命错误 | 有模块非 `ok`（partial/missing/error） |
| `stress-prep` | 计划写入成功 | 参数错误 / 输入结束 / 拒绝保存 | — |
| `gpu stress --plan` | 计划内全部工具任务 `completed` | 预检失败 / 启动失败 / 任一任务终态失败或超温停测 | — |
| `review` | 结论写入成功 | 非法结论 / 输入结束 | — |
| `report` | 报告与证据包生成成功 | mock 数据拒绝 / 数据缺失 / 渲染失败 | — |
| `agent` | 心跳循环正常退出（Ctrl-C/SIGTERM） | 参数错误（如缺少 --server） | — |

> 约定：`gpu stress` 因预检失败/工具缺失拒绝启动，属于"目标没达成"，返回 `1`，与 `--check-tools` 的"工具缺失返回 `2`"区分开——后者是**查询类**命令的"结果不完整"。`gpu stress` 与 `task` 命令遇到 `--mock` 时明确报错并返回 `1`，不创建假任务、不写假状态。

### 4. 文件 / 目录布局

```
/usr/local/bin/aisuan            # 可执行文件
/etc/aisuan/config.json          # 可选只读配置（默认路径；tools 字段可覆盖压测工具路径）
/var/lib/aisuan/                 # 运行时数据（root 权限）
├── state/                       # 任务状态文件 task-<uuid>.json + 全局锁 .lock
│   └── delivery-<machine>.json  # Z1~Z6 六分区交付流程状态
├── evidence/                    # 原始证据：task-<uuid>/run.log（任务日志）
├── delivery/                    # 交付流程数据（真实模式）
│   └── <machine>/<NNN>/         # 每次采集一个递增序号 run 目录：
│       ├── collect-1/report.json + raw/<模块>.json   # 首次九模块采集
│       ├── collect-2/report.json + raw/<模块>.json   # 压测后 GPU 二次采集
│       ├── stress-plan.json      # Z3 压测计划（工具组合/时长/温度保护）
│       ├── stress/temp-<taskID>.csv / xid-<taskID>.txt
│       ├── config-sheet.json     # 实测配置单
│       ├── report.pdf            # 六章中文交付报告
│       ├── evidence-package.json # 证据包清单（异常/未实机验证声明）
│       └── evidence-package.tar.gz
└── mock/                        # 模拟数据（仅 mock 模式，物理隔离）
```

- **模拟隔离**：mock 数据只写 `/var/lib/aisuan/mock/`，`evidence/` 与 `delivery/` 永远不写 mock 数据；报告生成器拒绝把 `mode == mock` 的记录写进正式报告（明确报错退出 `1`）。GPU 压测与 `task` 命令不支持 `--mock`，遇到即报错退出 `1`。
- **自动创建**：`state/`、`evidence/` 目录按 `0755` 创建；`state/task-<uuid>.json` 以临时文件 + rename 原子写入；`evidence/task-<uuid>/run.log` 以 `O_CREATE|O_APPEND`（`0644`）创建并实时 flush；任一创建失败明确报错退出 1，不自动提权。`task list` 在状态目录不存在时先创建目录并返回空列表；已知任务的 `task show`/`task logs` 会确保其证据目录与空 `run.log` 存在。
- **配置**：默认读取 `/etc/aisuan/config.json`（不存在则忽略，视为未配置覆盖）；显式传入 `--config` 但文件不存在或 JSON 非法时，命令报错退出 1。
- **锁**：`/var/lib/aisuan/state/.lock` 单一互斥锁（`flock(LOCK_EX)`，仅在创建任务的临界区持有），保证同一机器同一时间不并发跑两个压测任务。

### 5. 任务持久化格式（`task-<id>.json`）

这是"重启不失忆、不乱重跑"的落地点：

```json
{
  "id": "task-<uuid>",
  "type": "gpuburn",
  "params": {"duration_sec": 60, "doubles": false, "tensor_cores": false, "gpu_ids": [0,1], "timeout_min": 30},
  "status": "running",
  "started_at": "2026-12-22T12:00:00+08:00",
  "finished_at": null,
  "exit_code": null,
  "tool": "/opt/aisuan/tools/gpu-burn/gpu_burn",
  "tool_version": "",
  "command": ["/opt/aisuan/tools/gpu-burn/gpu_burn", "60"],
  "log_path": "/var/lib/aisuan/evidence/task-<uuid>/run.log",
  "evidence_path": "/var/lib/aisuan/evidence/task-<uuid>",
  "error": "",
  "summary": {}
}
```

- `params` 中 `gpu_ids` 始终是数组（未指定为空数组），`timeout_min` 为 0 表示不限制；工具参数见下表：`gpuburn` 使用 `duration_sec`（省略时不写）、`doubles`、`tensor_cores`；`dcgm` 使用 `level`（1-4）；其余工具只使用公共参数。
- `finished_at`、`exit_code` 在任务结束前为 `null`；`tool_version` 当前无法从工具取得时为空字符串 `""`；`error` 无错误时为空字符串；`summary` 未解析或解析失败时为 `{}`，不是 `null`。任务创建时状态即为 `running`。
- **重启识别规则**：节点重启或异常退出后首次启动/查询时，若发现状态文件存在且为 `running` 但对应 systemd unit 已不存在或不活跃，直接把任务标为 `中断`（`interrupted`），写入完成时间与错误原因，**绝不自动重跑**。取消只对运行中的任务生效；worker 结束时不会覆盖已被取消的终态。

---

## 四、CLI / TUI / API 契约（新增）

### 1. 命令树总览

```
aisuan [全局 flag] <查询 | 子命令>

全局 flag:  --json --output <path> --config <path> --mock --verbose --no-pager --machine-id <id>

【查询：每次只能选一个模块，或 --all】
  --cpu --memory --disk --network --gpu --bmc --raid --oem --psu --all
  模块匹配 flag:  --gpu              # GPU 查询（全量，含 ECC 详情）

【六分区交付流程子命令（Z1~Z6）】
  flow status                        # 查看六分区状态与下一步提示
  precheck                           # Z1 环境预检：探测必需工具并记录分区状态
  collect                            # Z2 九模块全量采集：写 collect-1 报告与原始输出
  stress-prep                        # Z3 压测准备：选择预设/增删工具/改时长/温度保护，写 stress-plan.json
  gpu stress --plan                  # Z4 压测执行：按 stress-plan.json 顺序执行工具，温度采样+超限停测+Xid 采集
  second-collect                     # Z5 二次采集：GPU 模块再采并与首次并列对比
  review                             # Z5 人工复核：通过/不通过/暂缓 + 理由（经办人统一记为"交付实施部"）
  report                             # Z6 生成报告：配置单 + 六章 PDF + 证据包
  presets list|add|remove            # 管理压测预设组合
  agent --server <url>               # 节点心跳上报（POST /api/v1/beacon）
  agent --print-unit                 # 打印 systemd unit 模板文本

【GPU 子命令】
  gpu <section>                        # 仅看 GPU 某个分区：info | nvlink | topo | p2p | ecc
  gpu stress <工具> [参数] [flags]      # 提交 GPU 压测/诊断后台任务，默认实时跟随日志
    gpuburn [-d] [-tc] [时长秒]          # GPU 浮点/显存压力测试（gpu_burn）
    nvbandwidth                          # H2D/D2H/D2D 带宽测试（nvbandwidth）
    dcgm [级别]                          # GPU 诊断，级别 1-4，默认 4（dcgmi diag -r）
    nccl-test                            # NCCL all_reduce 性能测试（all_reduce_perf）
    fieldiag                             # Hopper HGX 8-GPU 现场诊断（fieldiag.sh）
    # gpu stress 公共 flags：
    #   --gpu-ids 0,1   # 限制 GPU（fieldiag 为整机诊断，不支持）
    #   --timeout N     # 超时上限（分钟，0 表示不限制）
    #   --detach        # 仅启动并返回，不跟随日志
    #   --plan <file>   # 按压测计划文件执行（Z4 分区模式，含温度监控与 Xid 采集）

【其他子命令】
  check-tools                          # 探测本机依赖工具是否齐全
  task list                            # 列出任务（文本表或 --json）
  task show <id>                       # 查看任务详情（参数/状态/命令/日志路径/摘要）
  task logs <id> [-f|--follow]         # 输出任务日志原文；-f 持续跟随直到任务终态
  task cancel <id>                     # 取消运行中的任务
  task __worker <id>                   # 隐藏内部子命令：由 systemd unit 执行单个任务
  tui                                  # 交互式交付流程界面（六分区）
```

- **简单查询用参数，复杂动作走子命令**；参数冲突直接报错（如 `--cpu --memory` 同时给、`--json` 与 `--output` 语义冲突时给出明确提示）。
- `gpu <section>` 分区：`info`（query-gpu 与 -q：基础信息表含 SERIAL/MAX_PWR/VBIOS/IMAGE，PCIe 表按 MAX/CUR 分列展示代数与链路宽度）、`nvlink`（nvlink --status）、`topo`（topo -m）、`p2p`（topo -p2p p/n）、`ecc`（ECC 树表）。`--json` 同样只输出所选分区的数据（info/ecc 裁剪每卡字段，nvlink/topo/p2p 只含对应原始输出字段）。
- 流控制器：文本输出在真实 TTY 下自动分页（Enter 下一页 / q 退出），`--json`、重定向/管道自动禁用，`--no-pager` 可显式关闭。
- `gpu stress` 与 `task` 命令不支持 `--mock`：遇到即报中文错误并退出 `1`，不创建假任务或假状态；`--mock` 只用于硬件采集查询。
- `gpu stress` 默认跟随日志：先输出任务 ID、日志路径、查看命令、取消命令，再把 `run.log` 实时输出到终端直到任务进入终态（`completed` 返回 `0`，`failed`/`timeout`/`canceled`/`interrupted` 返回 `1`）。`--detach` 只输出上述中文启动信息并立即返回 `0`；`--json`（可与 `--detach` 同用）只输出任务 JSON 并返回 `0`，不跟随日志。跟随过程中 Ctrl-C 或 SSH 断开只结束本地跟随，systemd 后台任务继续运行；重连后用 `aisuan task logs <id> -f` 继续查看（不要依赖 Ctrl-C 的退出码）。
- `--gpu-ids`：`gpuburn`/`nvbandwidth`/`dcgm`/`nccl-test` 可传，写入参数并通过 `CUDA_VISIBLE_DEVICES` 限制工具可见 GPU（`dcgm` 另外追加 `-i <ids>`；`gpuburn` 的预检与持久模式仅作用于这些 GPU；`nccl-test` 的 `-g` 取个数）；`fieldiag` 是整机诊断，传入非空 `--gpu-ids` 直接报错退出 `1`。未指定时作用于全部可见 GPU。
- `--timeout N` 的 `N` 单位是**分钟**（`0` 表示不限制）；到时 worker 终止整个进程组并把任务标为 `timeout`，退出码返回 `1`。`gpuburn` 的位置参数时长单位是**秒**（正整数，省略时不带 `TIME`，由 `gpu_burn` 使用其默认时长）。

### 2. 命令示例

```bash
aisuan --gpu                            # GPU 查询（全量，含 ECC 详情表）
aisuan gpu nvlink                       # 仅看 NVLink 链路状态
aisuan gpu p2p                          # 仅看 PCIe/NVLink P2P 矩阵
aisuan --all                            # 全量采集
aisuan --gpu --json                     # 机器可读 JSON
aisuan --check-tools                    # 依赖工具探测
aisuan gpu stress gpuburn 300           # GPU 压测 300 秒，默认实时跟随日志
aisuan gpu stress gpuburn -d -tc 60 --gpu-ids 0,1 --timeout 30
aisuan gpu stress nvbandwidth --detach  # 只启动带宽测试并立即返回任务信息
aisuan gpu stress dcgm 1 --gpu-ids 0    # 仅对 GPU 0 做级别 1 诊断
aisuan gpu stress nccl-test --gpu-ids 0,1
aisuan gpu stress fieldiag              # 仅支持 Hopper HGX 8-GPU
aisuan gpu stress gpuburn 60 --json     # 只输出任务 JSON，不跟随
aisuan --config /path/to/config.json gpu stress gpuburn 60  # 用配置覆盖工具路径
aisuan task list                        # 查看后台任务
aisuan task show task-<uuid>            # 查看单个任务详情（--json 返回任务对象）
aisuan task logs task-<uuid>            # 查看日志原文（--json 返回 {"content": "..."}）
aisuan task logs task-<uuid> -f         # 实时跟随日志直到任务结束
aisuan task cancel task-<uuid>          # 取消运行中的任务
aisuan flow status                       # 查看六分区状态与下一步
aisuan precheck                          # Z1 环境预检
aisuan collect                           # Z2 九模块全量采集
aisuan stress-prep                       # Z3 选择压测预设与温度保护
aisuan gpu stress --plan                 # Z4 按压测计划执行（温度监控+超温停测+Xid）
aisuan second-collect                    # Z5 GPU 二次采集并与首次对比
aisuan review                            # Z5 录入人工结论（通过/不通过/暂缓）
aisuan report                            # Z6 六章 PDF + 证据包（默认最近一次运行）
aisuan report --run 2                    # 指定历史运行编号 001/002/... 或运行目录绝对路径重新生成报告
aisuan agent --server http://10.0.0.1:8080   # 节点心跳上报
aisuan tui                               # 交互式六分区界面
```

> 注意：`-d` 是 `gpuburn` 的双精度 FP64 开关，与 `--detach` 无关；`--detach` 输出中文启动信息，只有 `--json` 输出任务 JSON。`--json` 与 `--detach` 同时使用时同样只输出任务 JSON 并返回。

### 3. TUI 与 CLI 一致性

TUI 是 CLI 的另一张脸，不是另一套逻辑：TUI 的每一个动作最终都调用 `internal/collector` / `internal/task` / `internal/report` 的同一套函数，读到同一套 `contract` 数据结构。**验收时以"同一台机器上 CLI 与 TUI 输出完全一致"为准**。

### 4. GPU 压测任务（`gpu stress` 与 `task`）

#### 4.1 工具、固定参数与摘要

| 工具 | 必需工具 | 实际命令 | 参数与预检 | 摘要（写入状态文件 `summary`） |
| :--- | :--- | :--- | :--- | :--- |
| `gpuburn` | `nvidia-smi`、`gpu_burn` | `gpu_burn [-d] [-tc] [<秒>]`；cwd 为 `gpu_burn` 所在目录 | 位置参数秒可选（正整数，省略则命令不带 `TIME`，使用 `gpu_burn` 默认时长）；`-d`（FP64）与 `-tc`（Tensor Core）可单选/组合透传，不附加 `-m`/`-stts`/`-i` 等；启动前对参与 GPU 用 `compute_cap` 做架构预检 | `ok_gpus`、`faulty_gpus`（统计日志中的 `GPU <n>: OK`/`FAULTY` 行）；解析失败不影响状态 |
| `nvbandwidth` | `nvidia-smi`、`nvbandwidth` | `nvbandwidth -p host_to_device_memcpy -p host_to_device_bidirectional_memcpy -p device_to_host_memcpy -p device_to_host_bidirectional_memcpy -p device_to_device_memcpy -p device_to_device_bidirectional_memcpy` | 无位置参数；只采集 H2D/D2H/D2D 三方向 22 个用例；不传 `--format`（保留工具默认文本输出），也不传 `-t`/`-b`/`-i`/`--force-le-variant` 等其它参数 | 按 `h2d`/`d2h`/`d2d` 分组、以用例名为 key；保留各引擎结果，不合并 CE/SM/TMA；每用例记录 `min`/`avg`/`max`，H2D/D2H 带 `min_gpu`，D2D 排除对角线后带 `min_pair`；`Waived`/无数据只记录 `status`；解析失败可省略摘要 |
| `dcgm` | `nvidia-smi`、`dcgmi` | `dcgmi diag -r <级别>`；指定 `--gpu-ids` 时追加 `-i <ids>` | 位置参数级别 1-4，默认 4；不传 `-j` | 整体 `Pass`/`Fail` → `result`；解析失败不影响状态 |
| `nccl-test` | `nvidia-smi`、`all_reduce_perf` | `all_reduce_perf -b 256 -e 20G -f 2 -g <GPU数>` | 无位置参数；`MPI=0` 单进程构建，不使用 `mpirun`；其余参数沿用工具默认（`-n 20 -w 1 -c 1 -d float -o sum -a 1`、`-t 1`，不显式传）；`-g` 取 `--gpu-ids` 个数，否则启动前探测可见 GPU 数；固定 `-e 20G` 不自动降档 | 解析 `Out of bounds values : 0 OK`（`out_of_bounds_ok`）与 `Avg bus bandwidth`（`avg_bus_bandwidth`） |
| `fieldiag` | `nvidia-smi`、`fieldiag.sh`（同目录 `partnerdiag`） | `./fieldiag.sh --level2 --no_bmc`；cwd 为 `fieldiag.sh` 所在包目录 | 无其它参数；不支持 `--gpu-ids`；仅支持 Hopper HGX 8-GPU（H100/H200/H800/H20），启动前做平台与执行权限预检 | 可选解析输出中的 `PASS`/`FAIL`/`RETEST` → `result`；解析失败不影响状态 |

**`nvbandwidth` 三方向 22 个用例**（CE=memcpy API/Copy Engine，SM=kernel copy，TMA=Hopper 及以后的 TMA 路径）：

- H2D 5 个：`host_to_device_memcpy_{ce,sm,tma}`、`host_to_device_bidirectional_memcpy_{ce,sm}`。
- D2H 5 个：`device_to_host_memcpy_{ce,sm,tma}`、`device_to_host_bidirectional_memcpy_{ce,sm}`。
- D2D 12 个：`device_to_device_memcpy_{read,write}_{ce,sm,tma}`、`device_to_device_bidirectional_memcpy_{read,write}_{ce,sm,tma}`。
- TMA 用例要求 compute capability ≥ 9.0，更老架构会自动 `Waived`；单卡或无可测试对端时相关用例也会标为 `Waived`（退出码 0，不算失败）。

**`gpuburn` 支持的 GPU 架构**（启动前对参与 GPU 执行 `nvidia-smi [-i <ids>] --query-gpu=compute_cap --format=csv,noheader`，把 `major.minor` 映射为 `sm_<major><minor>`；全部在集合 `{sm_89, sm_90, sm_100, sm_103, sm_120}` 内才继续，否则预检失败退出 `1`，错误信息列出当前架构与受支持的架构/代表型号）：

| 架构 | 代表型号 |
| :--- | :--- |
| `sm_89`（Ada） | L4、L40、L40S、RTX 4090、RTX 6000 Ada |
| `sm_90`（Hopper） | H100、H200、H800、GH200 |
| `sm_100`（Blackwell） | B100、B200、GB200 |
| `sm_103`（Blackwell Ultra） | B300、GB300 |
| `sm_120`（Blackwell） | RTX 5090、RTX 5080、RTX PRO 6000 Blackwell |

- 不支持 `sm_121`（DGX Spark / GB10）以及 `sm_89` 之前的架构（如 A100 `sm_80`、T4 `sm_75`）。
- `gpu_burn` 使用单一多架构 `compare.fatbin`，内置上述五种架构的 cubin，由 CUDA 运行时自动匹配；不提供架构切换参数。它按相对路径加载同目录的 `compare.fatbin`，所以适配器必须把子进程工作目录设为解析到的 `gpu_burn` 所在目录；`tools.gpu_burn` 指向其它目录时 cwd 随之改变，不写死默认目录。二进制链接 `libcudart.so.13`，驱动/运行时过旧导致启动失败时按普通任务失败处理。

**`nccl-test` 的 GPU 数探测与资源要求**：

- 指定 `--gpu-ids` 时，`-g` 取列表长度，不再探测；未指定时用 `nvidia-smi --query-gpu=index --format=csv,noheader` 统计可见 GPU 数，探测失败或为 0 视为预检失败（退出 `1`）。
- `-e 20G` 为缓冲区分配上限（因按 2 倍扫描，最大实际测试尺寸约 16 GiB；约需每卡 60 GiB 缓冲：收/发/校验各 20 GiB），不按显存自动降档。16 GiB 卡（如 RTX 5060 Ti）不实际运行该档，只做命令构造/解析与假 `nvidia-smi` 的 `-g` 测试；大显存目标卡（H200/B300 等）直接运行。

**`fieldiag` 平台限制与预检**：

- 使用 NVIDIA Hopper HGX 8-GPU Field Diagnostics 包 `629-24287-XXXX-FLD-40946`（Field Diag Version 24.03.1-25-40946，主要入口 `fieldiag.sh`、`partnerdiag`）；固定执行 `./fieldiag.sh --level2 --no_bmc`。
- 预检要求 `fieldiag.sh` 与同目录 `partnerdiag` 存在且可执行（缺执行位时提示先执行 `chmod +x fieldiag.sh partnerdiag`），且全部可见 GPU 的 compute capability 必须为 `sm_90`、数量必须为 8，否则预检失败退出 `1`。本包不支持 B200/B300 或 RTX 5060 Ti 等非 HGX 8-GPU 平台。
- 工作目录必须为 `fieldiag.sh` 所在包目录（脚本通过 `$PWD/partnerdiag` 调用并在当前目录解包/生成日志）；工具自身生成的 `logs_<timestamp>.tgz` 属于工具产物，不自动纳入 `run.log`。

#### 4.2 工具路径、配置与工作目录

- **工具路径解析顺序**：`--config` 指定的配置（默认 `/etc/aisuan/config.json`）中的 `tools.<工具名>` → 固定默认路径（存在且可执行时） → `exec.LookPath(<工具名>)`。`nvidia-smi` 是所有 GPU 压测的必需工具（持久模式开启/验证），按配置或 `PATH` 解析。
- **固定默认路径**：
  - `gpu_burn`：`/opt/aisuan/tools/gpu-burn/gpu_burn`
  - `nvbandwidth`：`/opt/aisuan/tools/nvbandwidth/nvbandwidth`
  - `dcgmi`：`/usr/bin/dcgmi`
  - `all_reduce_perf`：`/opt/aisuan/tools/nccl-tests/build/all_reduce_perf`
  - `fieldiag`：`/opt/aisuan/tools/fieldiag/629-24287-XXXX-FLD-40946/fieldiag.sh`
- **配置**为只读 JSON，最小内容示例：`{"tools": {"gpu_burn": "/opt/aisuan/tools/gpu-burn/gpu_burn", "nvbandwidth": "/opt/aisuan/tools/nvbandwidth/nvbandwidth", "dcgmi": "/usr/bin/dcgmi", "all_reduce_perf": "/opt/aisuan/tools/nccl-tests/build/all_reduce_perf", "fieldiag": "/opt/aisuan/tools/fieldiag/629-24287-XXXX-FLD-40946/fieldiag.sh"}}`。显式 `--config` 文件不存在或格式错误报错退出 `1`；默认配置不存在则忽略。配置中显式指定的工具路径不存在/不可执行时直接报错，不静默回退到默认路径；缺失工具汇总为 `缺少必需工具: ...` 并退出 `1`。
- **工作目录**：`gpuburn` 与 `fieldiag` 的 cwd 跟随解析到的工具路径所在目录（不硬编码默认目录）；其余工具继承 worker 的当前目录。`run.log` 开头会记录实际工作目录。
- **工具版本**：状态文件 `tool_version` 当前无法从工具取得时为空字符串 `""`；摘要解析失败不影响由退出码决定的终态与完整日志。

#### 4.3 任务生命周期、互斥、持久模式与日志

1. **提交**：`gpu stress` 先校验参数并拒绝 `--mock`，加载配置、解析工具并执行适配器预检，然后构造命令/环境。通过后确保状态/证据目录存在、在 `state/.lock` 锁内核对历史任务并创建状态为 `running` 的任务（`task-<uuid>`；`params` 至少含 `gpu_ids` 与 `timeout_min`，`summary` 初始为 `{}`）。若已有活跃的运行中任务，报锁冲突并退出 `1`，同一时间只允许一个压测任务。
2. **systemd 托管**：以 transient unit 启动 `aisuan-task-<uuid>`：`systemd-run --unit=aisuan-task-<uuid> --collect --quiet -- <aisuan 可执行文件> task __worker <id>`。启动失败则清理刚写入的状态文件并报错退出 `1`；之后释放锁。
3. **worker 流程**（隐藏命令 `aisuan task __worker <id>`）：读取任务（仅 `running` 状态执行），确保证据目录存在并以 `O_CREATE|O_APPEND`（`0644`）打开/创建 `run.log`；写入任务头（任务 ID、工具说明、原始命令、工作目录、开始时间，纯文本）；自动开启并验证 GPU 持久模式；执行适配器命令，stdout/stderr 实时写入并 flush；退出后按退出码映射终态（`0` → `completed`，非 `0` → `failed`），调用适配器最小解析写 `summary`（解析失败不影响终态与日志），写入 `finished_at`/`exit_code`/`error`。worker 结束写终态时在锁内重读状态，仅当任务仍为 `running` 才写入，不覆盖已被取消的终态。
4. **GPU 持久模式**：每次 GPU 压测在运行工具前自动执行 `nvidia-smi -i <ids> -pm 1`（未指定 `--gpu-ids` 时为 `nvidia-smi -pm 1`），把命令、输出、退出码写入日志；随后执行对应的 `nvidia-smi [ -i <ids> ] --query-gpu=persistence_mode --format=csv,noheader` 验证，要求每条输出均为 `Enabled`。开启失败或仍有 GPU 未处于 `Enabled` 时任务失败并写 `error`，不自动提权。持久模式任务结束后保持开启，不自动关闭。
5. **日志格式**：`run.log` 为纯文本，开头由 worker 追加 aisuan 任务头（`===== aisuan task =====`、任务 ID、工具说明、原始命令、工作目录、开始时间），随后是持久模式的命令/输出/退出码与验证记录，再之后是工具原始输出。除 `gpuburn` 的进度采样外，`nvbandwidth`、`dcgm`、`nccl-test`、`fieldiag` 的 stdout/stderr **原样完整保留**，不裁剪、不过滤、不重编码、不做 JSON 结构包装；`nvbandwidth` 保持工具默认文本输出（不传 `--format json`），`dcgmi` 不传 `-j`。日志由 worker 边运行边追加并 flush；`task logs` 直接输出该日志文本，`--json` 返回 `{"content": "..."}`（不修改日志文件）。摘要只写状态文件 `summary`，不写进日志。
6. **`gpuburn` 进度采样**：实时解析 `gpu_burn` 的 `\r` 进度流，按压测进度 0%、25%、50%、75%、100% 采集：0% 采首条进度行；25%/50%/75% 分别采首个百分比 ≥ 阈值的原始进度行；100% 采首个 ≥100% 的进度行。正常结束前若未出现 100.0%，读到 EOF 时把最后一条尚未写出的实际进度行原样作为 100% 采样点；提前退出、取消或超时未到达的阈值不补造。每个采样点把原始进度行转为独立行写入（仅去掉 `\r` 并补换行，不改数字/文字）；非进度输出（启动信息、错误、`Summary at`、结束时的 `Tested .../GPU x: OK|FAULTY` 等）原样保留。
7. **超时、取消与中断**：`--timeout N` 分钟到时由 worker 终止整个进程组并标为 `timeout`；`task cancel <id>` 仅对运行中任务生效，调用 `systemctl stop` 后标为 `canceled`，非运行态任务取消返回 `1`。节点重启或 worker/unit 异常消失后，任何 `task` 查询/取消或 `gpu stress` 启动在发现状态为 `running` 但对应 systemd unit 不存在或不活跃时，把任务标为 `interrupted` 并写入 `finished_at` 与 `error`，**绝不自动重跑**。
8. **实时跟随**：默认跟随与 `task logs -f/--follow` 都先输出当前已有内容，再持续追加直到任务进入终态并输出完剩余内容后退出。`--detach` 立即返回任务信息；`gpu stress --json` 只返回任务对象、不跟随；`task logs --json` 返回 `{"content": "..."}`，不加 `-f` 时返回当前已有日志，与 `-f` 同用时等任务结束后返回最终完整文本 JSON。跟随进程收到 Ctrl-C 或 SSH 断开只结束本地跟随，systemd 任务继续运行；SSH 重连后用 `aisuan task logs <id> -f` 继续查看。

---

## 五、交付流程与业务规则

以**单台服务器**为最小交付单元，以**批次**管理多台机器。单机和批量跑的是同一套流程和状态定义。

### 1. 六分区交付流程（Z1~Z6）

以**单台服务器**为最小交付单元。全程不搞"一条命令走到尾"：**每区独立启动、状态落盘、人工确认后再进下一区**，压测这类高风险动作由人把住关卡。分区状态与迁移契约见 `internal/contract/phase.go`，运行时状态存 `/var/lib/aisuan/state/delivery-<machine>.json`（`flow status` 查看）。

| 分区 | 名称 | 内容 | 人工关卡 |
| :--- | :--- | :--- | :--- |
| **Z1** | 环境预检 | `precheck`：探测必需工具（nvidia-smi / gpu_burn / dmidecode 等 9 项） | 工具不齐时不往下走 |
| **Z2** | 硬件采集 | `collect`：九模块全量采集，写 `collect-1/report.json` 与各模块原始输出 | 人对照配置单核对硬件参数 |
| **Z3** | 压测准备 | `stress-prep`：人工选工具组合与时长、GPU 预检、温度保护阈值，写 `stress-plan.json` | **人决定压测内容与时长** |
| **Z4** | 压测执行 | `gpu stress --plan`：systemd 后台逐个执行计划工具，全程温度/功耗采样（默认 2s/次），温度超阈值（默认 85℃）**立即停止压测进程**（不动硬件），结束后抓取 `NVRM: Xid` | 可随时 `task cancel` |
| **Z5** | 二次采集与复核 | `second-collect`：GPU 模块再采集并与 Z2 结果**并列标差异**；`review`：程序询问**通过/不通过/暂缓** + 理由（经办人统一记为"交付实施部"；**判定只能由人给出**，程序绝不自动判合格） | **人拍板结论** |
| **Z6** | 生成报告 | `report`：六章 PDF（封面/硬件清单/压测结果/压测前后对比/异常清单/附注）+ 证据包 `evidence-package.tar.gz`（含两次采集原始输出、压测日志、温度 CSV、Xid、配置单） | 交接前人工核验文档 |

### 2. 八步业务流程（产品视角）

六分区是**软件流程**；对应产品视角的业务过程仍是八步，其中第 1~2 步是前置人工环节，不在本工具范围内：

1. **批次登记**：建档，填清楚批次号、客户/交付环境、责任人。（人工）
2. **装配与上电软测**：人工完成硬件组装、通电和基础系统准备。（人工）
3. **硬件采集与诊断** → Z1+Z2：预检 + 九模块采集 + 配置单，异常项标出。
4. **测试准备** → Z3：人工定工具组合与时长、温度阈值。
5. **GPU 压力测试** → Z4：systemd 后台执行，温度/功耗采样、超限自动停测、Xid 采集。
6. **异常与复测**：首次异常结果保留不覆盖；复测生成新任务记录与新的二次采集。
7. **人工复核** → Z5：二次采集并列对比 + 人工结论（通过/不通过/暂缓）。
8. **报告与交付** → Z6：六章 PDF + 证据包归档，交接后按规定清理现场临时文件。

### 3. GPU 压测的关键细节与红线
- **压测范围**：项目只做 GPU 压测，不做磁盘和网络打流压测。当前已接入 5 个工具：`gpuburn`、`nvbandwidth`、`dcgm`、`nccl-test`、`fieldiag`（`p2pbandwidth` 因 CUDA 13.5 已移除，不做）；每个工具的参数、预检和摘要见「四、4」。
- **时间与参数**：`gpuburn` 的位置参数是**秒**（省略则由 `gpu_burn` 使用默认时长），支持 `-d`/`-tc` 透传；`--gpu-ids` 可按需限制 GPU（`fieldiag` 除外）；任务超时用 `--timeout` 指定，单位是**分钟**（`0` 表示不限制）。
- **后台与日志**：压测任务由 systemd 托管，SSH 断开不中断；状态以 `/var/lib/aisuan/state/task-<uuid>.json` 为唯一事实；日志以纯文本实时写入 `/var/lib/aisuan/evidence/task-<uuid>/run.log`（任务头 + 持久模式记录 + 工具输出；`gpuburn` 按 0/25/50/75/100% 采样进度，其它工具原文完整保留）。
- **持久模式与预检**：每次 `gpu stress` 在运行工具前自动执行并验证 GPU 持久模式，记录到日志，任务结束后保持开启；工具缺失、`nvidia-smi` 不可用、GPU 架构/平台不满足（`gpuburn` 仅支持 `sm_89/90/100/103/120`，`fieldiag` 仅支持 `sm_90×8` 且入口有执行位）或已有压测任务运行时直接拒绝启动；任务超时由 `--timeout` 控制，到时终止进程组并标为 `timeout`。
- **温度保护与 Xid（Z4 计划模式）**：按 stress-plan.json 的 `temp_guard`（默认 85℃，采样 2s/次）后台采样各 GPU 温度/功耗写 `stress/temp-<taskID>.csv`；任一 GPU 温度**超过阈值立即停止压测进程**（只停进程，绝不改动硬件）；每个工具结束后执行 Xid 采集写 `stress/xid-<taskID>.txt`，报告第六章附 Xid 原始行与说明。
- **仍未实现（有意识不做/后续）**：ECC/Remapped 基线快照对比（红线：只出实测值不做基线判定）、多节点批量调度与多机压测编排、离线安装包与升级回滚、无盘 PXE；均在发布说明中明确划出范围。

---

## 六、测试、发布与现场运维约定

### 1. 两层验收（拆开跟踪）

**软件行为验收**（发版门槛，不涉及具体硬件型号）与**真机硬件核对**（"支持某型号"的声明门槛）是两件不同的事，分开列表。

#### 软件行为验收（每里程碑通用）
1. **单测与样本回放**：收集脱敏后的真实硬件命令输出样本，用来测文本/JSON 解析、单位换算和异常分支。
2. **模拟联调**：构造各种正常和报错场景，跑通模块协作、并发互斥、接口契约。
3. **Ubuntu 24.04 实机验证**：在目标系统上测离线安装、命令探测、SSH 断开保活、TUI 交互、断网重连和版本升级回滚。

#### 真机硬件核对（按型号逐项声明）
按实际支持的服务器型号、GPU（PCIe/SXM）、NVLink、网卡、BMC 和 RAID 卡逐项核对；**没在真机上核对过的组合，在发布说明里明确划出范围**，标注"未实机验证"。

### 2. 发布门槛与交付物
- **阻塞发版的底线**：出现严重安全漏洞、测试数据丢失、误操作改动了硬件配置、给出了错误的验收结论、或核心流程走不通，一律不准发版。
- **发布包里有什么**：编译好的程序（`aisuan` / `aisuan-server`）、可合法分发的离线依赖包、文件完整性校验值（SHA256）、版本说明、已实机验证的硬件清单和操作指引。

### 3. 现场运维与数据保存
- **上线与升级**：新现场先拿少量节点试跑通，再铺开批量；升级前先停接新任务、等在跑任务安全结束、备份中央数据库和配置，出问题直接回退旧程序和对应数据备份。
- **数据备份与保存期限**：中央数据库、配置和正式报告每天备份到独立介质，上线前必须演练过恢复。除非客户另有更严格的要求，**正式交付报告和审计记录默认保存 12 个月，过程临时日志保存 90 天**；未经批准不执行删除。
- **交付退场**：确认客户签收且报告归档后，吊销临时节点凭证、停掉现场服务、按要求清理或销毁临时数据。

### 4. 数据真实性、任务安全与外部工具合规
- **设备身份不绑 IP**：每台服务器用物理网卡/BMC MAC 等硬件特征做唯一标识（尤其是无盘启动时，绝不能依赖易变的 IP 或系统镜像里重复的 `machine-id`）。每次交付单独建档，关联批次和责任人。
- **实事求是**：硬件字段必须记下数值、单位、来源命令、采集时间和状态；"未知/无设备/不支持/读取失败"分开标（见第三节状态枚举）。
- **保留原始证据与改版留痕**：每条测试记下任务 ID、参数、工具版本、起止时间、退出码和原始日志；人工修改结论或复测时追加新记录，不覆盖历史记录。
- **本地防冲突**：CLI、TUI 和 Agent 共用一套本地任务锁和状态文件。
- **断网与防重下发**：中央下发的任务带唯一 ID，Agent 收到重复指令直接忽略；断网期间已授权的本地任务照常执行，结果暂存本地，恢复连接后自动同步。
- **通信与权限**：中央服务和 Agent 之间走加密通信和独立节点凭证；Web 端区分管理员、操作员、审核员、只读人员四类角色；批量下发任务前必须二次确认目标节点和参数；**严禁通过服务端下发任意远程 Shell 命令**，不许明文存密码或把密钥打进日志。
- **关键审计**：节点注册、任务下发/取消、模板修改、人工签署、报告导出都必须留审计记录。对外交付报告按客户要求做脱敏，严禁把现场数据传到公网。
- **外部工具打包原则**：开源及系统工具（如 `dmidecode`、`smartctl`、`ipmitool`、`mstflint` 等）随离线依赖清单提供；像 Broadcom `storcli64`、NVIDIA 专有驱动/工具等带分发限制的厂商软件，**有合法分发权且符合协议要求才打包，无分发权的一律在文档里说明由现场提前装好或按客户授权提供**，在 `--check-tools` 时检测其是否存在。

---

## 七、里程碑路线（M1 ~ M5，重切版）

> 把原来的 `v0.1→v3.0` 直线重切为**里程碑 + 能力轴**：每个里程碑是一个端到端能用、能验收的东西，内部再列技术切片。M1→M2→M3 是串行强依赖的"单机线"；M4、M5 是单机稳定后可并行的独立轴。

| 里程碑 | 交付能力 | 对应原版本 | 依赖 |
| :--- | :--- | :--- | :--- |
| **M1 单机硬件盘点** | 装一台机，`aisuan --all` 出完整 JSON+表格，字段能跟原生命令核对 | v0.1~v0.3 合并 | — |
| **M2 单机验收闭环** | gpu-burn 压测 + 预检 + ECC 基线对比 + 配置单 + 人工结论 + 报告，一台机器端到端走通 | v0.4+v0.5 合并 | M1 |
| **M3 单机正式版** | TUI + 离线安装包 + 升级回滚 + 使用说明 | v1.0 | M2 |
| **M4 批量管理** | Agent + 中央服务 + Web + 批次调度 | v1.1+v2.0 合并 | M2 后并行 |
| **M5 无盘规模化** | PXE 无盘启动 | v3.0 | M2 后并行 |

### 各里程碑内部切片与验收标准

| 里程碑 | 内部技术切片 | 怎么算验收过关 |
| :--- | :--- | :--- |
| **M1** | ① Go 项目骨架 + `contract`（schema/状态/退出码）<br>② Cobra CLI 骨架 + 全命令树<br>③ 工具探测 `--check-tools`<br>④ 模拟数据源 + `--mock` 隔离<br>⑤ 九大模块采集器逐一接入 | 能离线运行；能准确报出缺了哪些外部工具；模拟与真实完全隔离；基础单测可重复通过；**真实 Ubuntu 24.04 上采集结果与原生命令手工核对一致**。 |
| **M2** | ① gpu-burn 接入 + 预检<br>② systemd 后台任务 + 状态文件<br>③ ECC/Remapped 基线对比<br>④ 配置单生成<br>⑤ 人工复核录入 `review`<br>⑥ 报告导出 `report` | SSH 断开后压测继续跑；能正常停止和超时结束；预检拦得住异常；异常重启识别为中断；一台真实服务器完整走通"采集→配置单→压测→人工结论→导报告"，异常项和未测项清晰可见。 |
| **M3** | ① Bubble Tea TUI<br>② 离线安装包 + SHA256<br>③ 升级/回滚<br>④ 使用说明 | 同一台机器上 CLI 和 TUI 查出的结果、执行规则完全一致；新手按 TUI 提示能独立完成单机交付；离线安装和回滚验证通过。 |
| **M4** | ① 节点 Agent + 凭证认证<br>② 心跳 + 远程下发<br>③ 结果同步（断网缓存、恢复补传）<br>④ Web 界面 + 批次调度<br>⑤ 角色权限 + 审计 + 集中报告 | 至少 2 台节点联调通过；断网时本地任务继续跑且结果缓存，恢复后自动补传；重复指令不触发重复压测；3 台节点同时跑完端到端批量流程；单台节点挂掉不影响其他节点；中央数据库备份恢复有效。 |
| **M5** | ① PXE 无盘启动 + 测试镜像<br>② 硬件指纹注册（非 IP）<br>③ 临时节点自动接入 + 数据回传<br>④ 安全退出 | 隔离网络里多台无盘节点自动启动、按硬件指纹注册身份、跑完检测、数据归档到服务端并安全退出，不误触业务网。 |

### 2026-12-22 交付冲刺快照（24 小时版）

按与产品负责人对齐的定稿范围，一天内完成一轮可验收交付。**已交付**：

- **单机六分区全流程（CLI + TUI）**：`precheck → collect → stress-prep → gpu stress --plan → second-collect → review → report` 端到端走通，TUI 六分区菜单与 CLI 行为一致（共用 `internal/flow`/`internal/delivery`/`internal/collector` 同一套逻辑）。
- **GPU 压测计划模式**：多工具按 stress-plan.json 顺序执行（systemd 后台、逐个工具独立任务）、温度/功耗采样 CSV、超温自动停测、每个工具结束抓 Xid。
- **配置单与六章 PDF 报告**：`config-sheet.json` + 中文 PDF（封面/硬件清单/压测结果/压测前后对比/异常清单/附注未实机验证声明）+ `evidence-package.tar.gz` 证据包。
- **Web 服务端内网基础版**（`aisuan-server`）：节点心跳注册/在线状态、SSH 终端（xterm.js + websocket）、SFTP 文件上传下载、报告归档与在线查看；Docker 部署、原生部署、源码迭代三种形态；**无鉴权（仅限可信内网），README 已声明**。
- **节点上报模式**：`aisuan agent --server <url>` 拿到局域网 IP 后主动上报心跳（POST /api/v1/beacon），`--print-unit` 输出 systemd 托管模板。
- **真机验收一轮**：开发机（AMD Ryzen 9 9950X3D + RTX 5060 Ti 16GB，Ubuntu 24.04）真实跑通 90 秒 gpu_burn、双采集对比 210 项、人工复核、PDF 报告与证据包生成。
- **测试与质量**：全仓 `go vet` + `go test ./...` 全绿（含服务端本地 sshd 端到端测试、TUI 状态联调、PDF 双字体回归、采集解析回放）。

**未交付（发布说明必须划出范围）**：

- ECC/Remapped 基线快照对比（红线：只出实测值、不做基线判定）。
- 多节点批量调度、多机压测编排、角色权限与审计（服务端基础版无鉴权）。
- 离线安装包 + SHA256、升级/回滚、无盘 PXE（M5）。
- 多卡/NVLink/Hopper HGX/数据中心网卡/BMC/RAID 卡未在真机核对 → 标注"未实机验证"（报告附注章自动带出声明）。
- GeForce 卡 `nvidia-smi` 序列号为 `0` 属厂商输出限制；`nccl-test -e 20G` 仅大显存卡可实跑。

---

## 八、定稿记录（原"待确认的默认决定"）

以下决策经与产品负责人逐条对齐后定稿（原"作者拟定可改"清单全部确认，并有两处修改）：

1. **人读报告格式**：~~Markdown~~ → **中文 PDF**（六章固定结构：封面/硬件清单/压测结果/压测前后对比/异常清单/附注），由 `internal/pdf` 内嵌字体离线渲染；结构化证据始终用 JSON。**（修改项：Q17 明确要 PDF 简洁排版，Markdown 仅作为过程记录）**
2. **CLI 承担人工复核**：`aisuan review`（交互询问通过/不通过/暂缓 + 理由，经办人统一记为"交付实施部"）与 `aisuan report` 已落地；TUI 复用同一套逻辑。**（确认）**
3. **模拟模式开关**：全局 `--mock` flag 显式开启，数据单独写 `/var/lib/aisuan/mock/`，报告生成器拒绝把 mock 记录写进正式报告；**`gpu stress` 与 `task` 命令不支持 `--mock`**，遇到即明确报错退出 `1`。**（确认）**
4. **不做"一条命令走到尾"**：六分区各自独立启动、状态落盘、人工确认进下一区；压测工具组合与时长由人决定（Q14）。**（新增）**
5. **Web 服务端形态**：固定装内网控制机 Linux；支持 Docker、原生部署、源码迭代三形态；首版无鉴权（Q29），凭据（密码优先，密钥亦可）由 Web 登记后存服务端本地 SQLite（0700 目录）。**（新增，Q26/Q29/Q35 微调）**
6. **节点发现与下发方向**：服务器端不主动发现；被测机拿到局域网 IP 后主动上报（Q34 微调）；任务下发走服务器 SSH 到被测机执行 aisuan 命令；回传走被测机主动推送。**（新增）**
