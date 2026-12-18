# 网卡离线静态资产 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 以 PCI 为主索引重构网卡采集，输出离线静态资产 6 个分区，删除 link_speed。

**Architecture:** `internal/collector` 拆出 PCI 解析、ConnectX 固件/配置/光模块解析、RDMA 解析；`Network.Collect` 只做命令调度和错误降级；`internal/cli/render.go` 按 6 个分区渲染。

**Tech Stack:** Go 1.27, cobra, `contract.Measurement` JSON tree.

**Spec:** `docs/superpowers/specs/2026-12-18-network-asset-design.md`

## 执行说明

采集器与测试共享同名解析函数，任务 1–3 一并交付，任务 4 单独交付。基础解析、编排、展示均有回归测试；中断后补充的失败用例覆盖双口 MST、跨域 PCI、重复序列号、无模块、缺失依赖及空表。没有 CX7/CX8 真机，相关验证使用模拟输出。适配卡使用 `mlxlink -d <MST> --show_module --json`，不传交换机的 `-p` 参数。

## Global Constraints

- 必需工具清单：`ip`, `lspci`；其余工具可选，缺失为 unknown/warning。
- `lspci -Dnn` 失败必须返回 error（模块 error），不得输出 0 统计。
- 不执行任何联网/写入/修改配置命令；不采集 `link_speed`。
- 所有测量叶子必须是 `contract.Measurement`，状态非 ok 时 Value 为 nil。
- 保留完整 PCI BDF；无 netdev/无链路/无模块/CDR/DDM 不判错。
- 文本与 JSON 输出字段保持一致；mock 输出确定。

## Review Focus

- 同一张多端口 CX 卡的 `cx_count` 不能按功能号重复计数；VF 不能计入 PF 功能数。
- lspci 失败与 `mlxfwmanager` 缺失必须产生不同状态（error vs ok+warning/unknown）。
- 离线无网卡接口的 PCI 设备仍必须出现在列表中，且 `interface` 可为空。
- `mlxconfig` 只能取 Next Boot 列，不能误取 Current/Default 列。
- 光模块只输出静态字段，不能出现温度/光功率/DDM/BER；无模块时输出正常空资产而非 error。

---

### Task 1: PCI 资产解析

**Files:**
- Create: `internal/collector/network_pci.go`
- Modify: `internal/collector/network.go`
- Test: `internal/collector/network_test.go`

**Interfaces:**
- `type pciNetworkDevice struct { Address, ClassCode, ClassName, VendorID, DeviceID, Vendor, Model string; VF bool }`
- `parsePCINetworkDevices(out string) []pciNetworkDevice`
- `parsePCILinkAndVPD(section string) (cap, sta, pn, sn, ec contract.Measurement)`
- `parsePermanentMAC(out string) contract.Measurement`（保留）

- [x] **Step 1:** 写解析测试：`lspci -Dnn` 混合 CX/Aquantia/Realtek、完整 domain、class `0200`/`0207`；VPD `[PN]/[SN]/[EC]`；`LnkCap/LnkSta`；ethtool 永久 MAC。
- [x] **Step 2:** 实现 `network_pci.go` 的解析函数和 `Network.RequiredTools()` 返回 `{"ip","lspci"}`。
- [x] **Step 3:** 运行 `go test ./internal/collector -run 'TestParsePCI|TestParsePermanentMAC'`确认 PASS。

### Task 2: ConnectX 固件/配置/光模块解析

**Files:**
- Create: `internal/collector/network_cx.go`
- Test: `internal/collector/network_cx_test.go`

**Interfaces:**
- `parseMLXFWManager(out string) map[string]cxFirmware`（key 为完整/规范化 BDF）
- `parseMLXConfig(out string) (p1, p2 contract.Measurement)`
- `parseMLXLinkModule(out string) map[string]contract.Measurement`（9 个静态字段）
- `parseMSTDevices(out string) map[string]string`（BDF → `/dev/mst/...`）
- `type cxFirmware struct { ... }` 或字段 map，但必须与 `contract.Measurement` 转换兼容。

- [x] **Step 1:** 写测试：mlxfwmanager 多设备、Versions Current 三行、BDF/MST 绑定；mlxconfig 三列取 Next Boot；mlxlink JSON 嵌套 `Module Info` 与静态字段；mst status -v 映射。
- [x] **Step 2:** 实现解析函数；mlxlink JSON 递归兼容嵌套 object；不解析时间/温度/光功率字段。
- [x] **Step 3:** 运行 `go test ./internal/collector -run 'TestParseMLX|TestParseMST'` 确认 PASS。

### Task 3: RDMA + 采集编排

**Files:**
- Create: `internal/collector/network_rdma.go`
- Modify: `internal/collector/network.go`
- Test: `internal/collector/network_test.go`

**Interfaces:**
- `parseIBStat(out string) ([]contract.Record, []contract.Record)`（设备表、端口表）
- `type networkDeps struct { run func(context.Context,string,...string)(string,error); netdevAddr func(string) string; rdmaAddr func(string) string; isVF func(string) bool; sysfs... }`（具体函数名可调整，但测试可注入命令和 sysfs）
- `Collect` 数据键：`pci_nics`, `cx_cards`, `cx_count`, `cx_function_count`, `rdma_devices`, `rdma_ports`, `port_configs`, `optics`。

- [x] **Step 1:** 写测试：lspci -Dnn 失败返回 error；无设备 missing；无 netdev PCI 保留；VPD/mlxfwmanager 分组计数；VF 排除；mlxconfig 绑定 MST；光模块两端口；ibstat 多 CA/多 port；无模块正常。
- [x] **Step 2:** 实现 `network_rdma.go` 与 `Collect`：command runner 可注入，`lspci -Dnn` 主索引，`lspci -Dvv`、`ethtool -P`、`mlxfwmanager`、`mst status -v`、`mlxconfig`、`mlxlink`、`ibstat` 可选降级；mock 返回 6 分区样例。
- [x] **Step 3:** 运行 `go test ./internal/collector -run 'TestNetwork|TestParseIB|TestParseMLX|TestParsePCI'` 确认 PASS。

### Task 4: CLI 渲染与文档

**Files:**
- Modify: `internal/cli/render.go`
- Modify: `internal/cli/render_test.go`
- Modify: `AISUAN_项目开发说明书.md`
- Test: `internal/cli/render_test.go`

**Interfaces:**
- `renderNetwork` 输出 6 个分区：网卡列表（PCI）、ConnectX 板卡资产、ConnectX 网卡统计、RDMA 端口、端口协议配置（下次启动）、光模块/线缆资产。
- 不渲染 `link_speed`；完整 PCI BDF；空表仍保留分区。

- [x] **Step 1:** 更新/新增渲染测试：断言六个分区、新字段、`link_speed` 不出现、无表格数据时分区仍存在、Next Boot 标题。
- [x] **Step 2:** 实现 `renderNetwork` 六分区渲染并更新开发说明书字段表。
- [x] **Step 3:** 运行 `go test ./...` 确认全绿。
