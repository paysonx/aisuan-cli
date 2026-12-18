# 网卡模块离线静态资产设计

日期：2026-12-18
状态：已确认

## 目标

面向离线交付验收服务器，网卡模块以 PCI 设备枚举为权威主索引，关联 Linux 网络接口、RDMA 端口和 ConnectX 固件/光模块静态资产。不依赖外网、不采集协商链路速率、不做 DDM/BER/链路诊断，不修改任何网卡配置。

## 核心原则

1. `lspci -Dnn` 枚举网络类设备（class `02xx`，包含 `0200` Ethernet、`0207` InfiniBand 等），保留完整 `domain:bus:device.function`。
2. 没有驱动、没有 netdev、没有链路、无光模块、Down/Polling 都是离线服务器的正常状态，不得判为错误。
3. `lspci -Dnn` 失败时模块状态为 error，不输出虚假的 0 统计。
4. 可选工具 `ethtool`、`mlxfwmanager`、`mlxconfig`、`mlxlink`、`ibstat`、`mst` 缺失时记 unknown/warning，不中断主流程。
5. 必需工具清单只保留 `ip`、`lspci`。

## 数据分区（6 个）

1. 网卡列表（PCI）
2. ConnectX 板卡资产
3. ConnectX 网卡统计
4. RDMA 端口
5. 端口协议配置（下次启动）
6. 光模块/线缆资产

## 字段与命令

### 1. 网卡列表（PCI）

每张 PCI 网络设备（`lspci -Dnn`）：

- `pci_address` 完整 BDF
- `device_class` 设备类别（Ethernet controller / InfiniBand controller 等）
- `vendor_id`、`device_id`（lspci 方括号里的 4 位 ID）
- `vendor`、`model`
- `interface`：通过 `/sys/class/net/*/device` 关联，允许缺失
- `rdma_device`：复用 RDMA 设备名作为关联键，通过 `/sys/class/infiniband/*/device` 关联，允许缺失
- `permanent_mac`：`ethtool -P <if>`，无接口时 unknown
- `pcie_link_cap`、`pcie_link_sta`：`lspci -Dvv` 按 BDF 分段后的 `LnkCap`/`LnkSta`
- `vpd_part_number`、`serial_number`、`revision`：`lspci -Dvv` 的 VPD `[PN]`、`[SN]`、`[EC]`

不再采集/输出 `link_speed`、`pcie_bandwidth`、`pcie_speed`；`serial` 改名为 `permanent_mac`。

### 2. ConnectX 板卡资产

`mlxfwmanager --query`（或 `-d <BDF|MST> --query`），仅离线查询，禁止 `--online`/更新：

- `device_type` ← Device Type
- `part_number` ← Part Number
- `description` ← Description
- `psid` ← PSID
- `pci_device_name` ← PCI Device Name
- `base_guid` ← Base GUID
- `base_mac` ← Base MAC
- `firmware_version` ← Versions / FW / Current
- `pxe_version` ← Versions / PXE / Current
- `uefi_version` ← Versions / UEFI / Current

连同该 PCI 功能/VPD 的 `pci_address`、`pci_functions`、`vpd_part_number`、`serial_number`、`revision`。只取 Current，不依赖 Available。按 PCI Device Name/BDF/MST 绑定，不能按 Device # 顺序猜测。`mlxfwmanager` 不提供序列号。

### 3. ConnectX 统计

- `cx_count`：ConnectX 物理卡数量。优先按 `mlxfwmanager` 的 `base_guid`/`base_mac` 或 VPD 序列号分组，失败时回退 `bus:device`；VF、BlueField、PCIe Bridge 不算卡。
- `cx_function_count`：网络类 ConnectX PF 功能数（VF 不算）。

### 4. RDMA 端口

`ibstat` 只读解析：

设备表字段：`rdma_device`（CA）、`port_count`（Number of ports）、`node_guid`（Node GUID）。
端口表字段：`rdma_device`、`port`（Port N）、`port_guid`（Port GUID）、`link_layer`（Link layer）、`state`（State）、`physical_state`（Physical state）。

通过 `/sys/class/infiniband/<dev>/device` 关联 PCI，不要求 netdev。不采集 CA type/Firmware/Hardware/System image GUID/Rate/Base lid/SM lid/LMC/Capability mask/max_mtu/active_mtu；无链路 Down/Polling 不判错。

### 5. 端口协议配置（下次启动）

`mlxconfig -d <MST> q`，禁止 set/修改/重启。字段：

- `link_type_p1` ← `LINK_TYPE_P1` 的 Next Boot 列
- `link_type_p2` ← `LINK_TYPE_P2` 的 Next Boot 列

保留原值 `IB(1)`/`ETH(2)`，表格标题明确“下次启动”。当前运行协议看 RDMA 的 `link_layer`。

### 6. 光模块/线缆资产

`mlxlink -d <MST> --show_module --json`，仅静态资产字段：

- `module_type` ← Identifier
- `compliance` ← Compliance
- `cable_type` ← Cable Type
- `vendor_name` ← Vendor Name
- `module_part_number` ← Vendor Part Number
- `module_serial_number` ← Vendor Serial Number
- `revision` ← Rev
- `wavelength_nm` ← Wavelength [nm]
- `transfer_distance_m` ← Transfer Distance [m]

不采集 Module State/温度/电压/偏置/光功率/Tx Fault/Rx/Tx LOS/CDR/DDM/BER/计数；不执行 `-c`/`-e`/`--show_ber_monitor`/PRBS/eye/`--show_prr`。无模块是正常状态；工具/MST 缺失记 unknown。MST 端口映射来自 `mst status -v`，不用交换机 `-p`。

## 明确不做

- 不新增通用驱动/固件/设备映射信息：不采集 `ethtool -i` 的 driver/version，不采集 devlink dev info，不设单独驱动/固件分区。
- 不再执行 `ethtool <if>` 读取协商速率。
- 不联网、不升级固件、不修改配置。
- 不把光模块 PN/SN 当作板卡资产。

## 兼容性

- 分支：`m1-hardware-inventory`
- 现有其他模块（CPU/内存/磁盘/GPU/BMC/RAID/OEM/PSU）行为不变。
- JSON 继续使用 `Measurement` 叶子；新增字段均为 `Measurement`。
- `aisuan --network --mock` 返回确定性新样例，文本与 JSON 都覆盖 6 个分区。
- 同步更新 `AISUAN_项目开发说明书.md` 的网卡字段与命令说明。
