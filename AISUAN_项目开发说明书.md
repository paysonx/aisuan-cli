# AISUAN 服务器交付验收平台 — 项目开发说明书（修订版）

> **文档定位**：本文是 AISUAN 项目的开发基线总文档，用来对齐产品目标、功能边界、技术选型、**数据与运行契约**、以及各里程碑的验收标准。项目主打**离线优先、精简实用、只读检测**。
>
> **修订说明**：相比上一版，本版（1）把"产品需求"与"可执行契约"分层，补齐了统一数据结构、状态机、退出码、文件布局、任务持久化、CLI 命令树等契约；（2）把版本号直线 `v0.1→v3.0` 重切为 **M1~M5 里程碑 + 能力轴**，让"先跑通单机"直接体现在里程碑结构里。全文以本 `.md` 为唯一事实来源；同目录 `.docx` 为旧版快照，待本版定稿后重新生成。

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
- **任务与压测管理**（`internal/task` + `internal/gpu`）：负责 GPU 压测的启动、停止、进度查询、日志留存和本地防重互斥。
- **配置单与报告生成**（`internal/report`）：统一生成结构化 JSON 和给人看的交付报告。

### 4. Go 项目结构（monorepo）

```
aisuan/
├── cmd/
│   ├── aisuan/           # CLI + TUI + Agent 入口
│   └── aisuan-server/    # 中央服务入口（M4 启用）
├── internal/
│   ├── contract/         # 单一事实来源：JSON schema、状态机、退出码、字段状态枚举
│   ├── collector/        # 硬件采集：cpu / memory / disk / network / gpu / bmc / raid / oem / psu
│   ├── gpu/              # gpu-burn 压测、预检、基线快照对比
│   ├── task/             # 任务管理、本地锁、状态文件、systemd 托管
│   ├── report/           # 配置单与报告生成（JSON + Markdown）
│   ├── store/            # 存储层接口 + SQLite 实现（后续可换 PostgreSQL）
│   ├── cli/              # Cobra 命令树
│   ├── tui/              # Bubble Tea 界面
│   ├── agent/            # 节点 Agent（M4 启用）
│   └── server/           # 中央服务 HTTP API + Web（M4 启用）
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

状态集合：`待执行` `运行中` `已完成` `失败` `已取消` `超时` `中断` `待核实`。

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
| `stress gpu start` | 任务启动成功 | 参数错误 / 预检失败 / 锁冲突 / 工具缺失 | 保留（暂不用） |
| `task list/show/logs` | 查询成功 | 参数错误 / 记录不存在 | — |
| `task cancel` | 取消成功 | 参数错误 / 任务不在可取消态 | — |

> 约定：`stress` 因预检失败/工具缺失拒绝启动，属于"目标没达成"，返回 `1`，与 `--check-tools` 的"工具缺失返回 `2`"区分开——后者是**查询类**命令的"结果不完整"。

### 4. 文件 / 目录布局

```
/usr/local/bin/aisuan            # 可执行文件
/etc/aisuan/                     # 配置：阈值模板、默认参数（只读配置）
/var/lib/aisuan/                 # 运行时数据（root 权限）
├── state/                       # 任务状态文件 task-<id>.json + 全局锁 .lock
├── evidence/                    # 原始证据：命令原始输出、内核日志
├── reports/                     # 生成的正式报告（JSON + Markdown）
└── mock/                        # 模拟数据（仅 mock 模式，物理隔离）
```

- **模拟隔离**：mock 数据只写 `/var/lib/aisuan/mock/`，`evidence/` 与 `reports/` 永远不写 mock 数据；报告生成器拒绝把 `mode == mock` 的记录写进正式报告。
- **锁**：`/var/lib/aisuan/state/.lock` 单一互斥锁，保证同一机器同一时间不并发跑两个冲突压测任务。

### 5. 任务持久化格式（`task-<id>.json`）

这是"重启不失忆、不乱重跑"的落地点：

```json
{
  "id": "task-<uuid>",
  "type": "gpu_burn",
  "params": {"duration_min": 30, "gpu_ids": [0,1], "mem_percent": 85},
  "status": "running",
  "started_at": "RFC3339",
  "finished_at": null,
  "exit_code": null,
  "tool_version": "gpu_burn 1.0",
  "baseline_before": {"ecc": {}, "remapped_rows": {}},
  "baseline_after":  {"ecc": {}, "remapped_rows": {}},
  "log_path": "/var/lib/aisuan/evidence/task-<uuid>.log",
  "evidence_path": "/var/lib/aisuan/evidence/task-<uuid>/"
}
```

**重启识别规则**：节点重启后首次启动/查询时，若发现状态文件存在且为 `running` 但 systemd 里已无对应进程，直接把任务标为 `中断` 或 `待核实`，**绝不自动重跑**。

---

## 四、CLI / TUI / API 契约（新增）

### 1. 命令树总览

```
aisuan [全局 flag] <查询 | 子命令>

全局 flag:  --json --output <path> --config <path> --mock --verbose --no-pager

【查询：每次只能选一个模块，或 --all】
  --cpu --memory --disk --network --gpu --bmc --raid --oem --psu --all
  模块匹配 flag:  --gpu              # GPU 查询（全量，含 ECC 详情）

【子命令】
  gpu <section>                     # 仅看 GPU 某个分区：info | nvlink | topo | p2p | ecc
  check-tools                       # 探测本机依赖工具是否齐全
  stress gpu [--gpuburn N] [--mem-percent P] [--gpu-ids 0,1]
  task list | show <id> | cancel <id> | logs <id>
  review set <结论>                  # 录入人工验收结论（待复核/通过/不通过/暂缓）
  report export [--format md|json]  # 导出报告
  tui                               # 交互界面
  agent                             # 节点 Agent（M4）
```

- **简单查询用参数，复杂动作走子命令**；参数冲突直接报错（如 `--cpu --memory` 同时给、`--json` 与 `--output` 语义冲突时给出明确提示）。
- `gpu <section>` 分区：`info`（query-gpu 与 -q：基础信息表含 SERIAL/MAX_PWR/VBIOS/IMAGE，PCIe 表按 MAX/CUR 分列展示代数与链路宽度）、`nvlink`（nvlink --status）、`topo`（topo -m）、`p2p`（topo -p2p p/n）、`ecc`（ECC 树表）。`--json` 同样只输出所选分区的数据（info/ecc 裁剪每卡字段，nvlink/topo/p2p 只含对应原始输出字段）。
- 流控制器：文本输出在真实 TTY 下自动分页（Enter 下一页 / q 退出），`--json`、重定向/管道自动禁用，`--no-pager` 可显式关闭。
- `--gpuburn N` 的 `N` 单位是**分钟**，程序内部换算成秒传给 `gpu_burn`。

### 2. 命令示例

```bash
aisuan --gpu                      # GPU 查询（全量，含 ECC 详情表）
aisuan gpu nvlink                 # 仅看 NVLink 链路状态
aisuan gpu p2p                    # 仅看 PCIe/NVLink P2P 矩阵
aisuan --all                      # 全量采集
aisuan --gpu --json               # 机器可读 JSON
aisuan --check-tools              # 依赖工具探测
aisuan stress gpu --gpuburn 30    # GPU 压测 30 分钟
aisuan task list                  # 查看后台任务
aisuan tui                        # 交互界面
```

### 3. TUI 与 CLI 一致性

TUI 是 CLI 的另一张脸，不是另一套逻辑：TUI 的每一个动作最终都调用 `internal/collector` / `internal/task` / `internal/report` 的同一套函数，读到同一套 `contract` 数据结构。**验收时以"同一台机器上 CLI 与 TUI 输出完全一致"为准**。

---

## 五、交付流程与业务规则

以**单台服务器**为最小交付单元，以**批次**管理多台机器。单机和批量跑的是同一套流程和状态定义。

### 1. 八步交付流程
1. **批次登记**：建档，填清楚批次号、客户/交付环境、责任人。
2. **装配与上电软测**：人工完成硬件组装、通电和基础系统准备。
3. **硬件采集与诊断**：跑硬件采集，留存原始输出并生成配置单，把读不到的项或异常项标出来。
4. **测试准备**：确认压测工具、目标 GPU、时长、停止条件；跑一遍预检（工具是否存在、驱动是否正常、多卡 NVSwitch 机型是否已启动 Fabric Manager、是否有冲突任务在跑）。
5. **GPU 压力测试**：执行压测，持续记录温度、功耗、进度和报错；支持随时手动停止或异常自动中断。
6. **异常与复测**：首次异常结果必须保留不能覆盖；工程师记录故障原因、处理动作后重新测试，生成新的复测记录。
7. **人工复核**：交付工程师对照配置单、诊断记录、压测结果和客户要求，手动给出最终验收结论。
8. **报告与交付**：导出结构化报告和可读报告，归档原始证据和签署记录，交接后按规定清理现场临时文件。

### 2. GPU 压测的关键细节与红线
- **唯一压测项**：项目只做 GPU 压测。一期落地 **gpu-burn**，后续按真实交付需要再补充其他 GPU 专项或组合测试，不做磁盘和网络打流压测。
- **时间与参数**：命令行传给 `aisuan` 的时长单位是**分钟**，程序内部自动换算成秒传给底层 `gpu_burn`；支持按需指定显存占比或部分卡号。
- **测变化而不只看静态值**：压测开始前和结束后，程序各采一次基线快照，重点对比 **ECC 错误增量、行重映射（Remapped Rows）**；压测期间同步记录温度、功耗、是否触发温度墙/功耗墙降频，以及内核日志（`dmesg`）里有没有 `NVRM: Xid` 报错。
- **预检与停止条件**：驱动异常、工具缺失或资源冲突时直接拒绝启动。停止阈值（如最高温度、允许错误数）由工程师在模板或参数里明确指定，程序不替人猜标准。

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

---

## 八、待确认的默认决定（作者拟定，可改）

以下是本版作者（用工程思维）直接拍板的默认选择，**写在这里等你确认**；如无异议即作为定稿：

1. **人读报告格式**：选 **Markdown**（可读、可版本控制、可随时转 PDF/HTML，不引入额外依赖，符合"离线精简"原则）；结构化证据始终用 JSON。
2. **CLI 承担人工复核**：提供 `aisuan review set` 与 `aisuan report export` 子命令，让熟练工程师也能在 CLI 完成复核与导出；TUI 复用同一套。
3. **模拟模式开关**：用全局 `--mock` flag 显式开启，数据单独写 `/var/lib/aisuan/mock/`，报告生成器拒绝把 mock 记录写进正式报告。
