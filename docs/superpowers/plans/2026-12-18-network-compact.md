# 离线网卡清单精简 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 移除光模块采集，将 PCI 网卡展示拆成三张窄表。

**Architecture:** 采集层只删除光模块路径；展示层独立格式化同一批 PCI 记录，不修改原始 Measurement。

**Tech Stack:** Go 1.27.5，现有 CLI 和 testing。

**Spec:** `docs/superpowers/specs/2026-12-18-network-compact-design.md`

## Global Constraints

保持完整 PCI 地址、JSON 原始值和工具只读模式。不新增依赖，不改变其他硬件模块。

## Review Focus

- 有 MST 的双口卡也不执行 mlxlink。
- 空设备、模拟和真实输出均无 optics。
- 缺失接口或 VPD 不丢行。
- 非零域、未知型号或未知 PCIe 速率不误改。
- 降级标识必须可见，展示前后 JSON 一致。

---

### Task 1: 删除光模块路径并紧凑展示 PCI

**Files:** `internal/collector/network.go`、`internal/collector/network_cx.go`、`internal/cli/render.go`、`AISUAN_项目开发说明书.md`。测试：`internal/collector/network_test.go`、`internal/collector/network_cx_test.go`、`internal/cli/render_test.go`、`internal/cli/root_test.go`。

**Interfaces:** 保留 `collectNetwork(ctx context.Context, deps networkDeps) (*contract.Module, error)` 与 `renderNetwork(w io.Writer, data map[string]any)`。新增 `renderNetworkPCI(w io.Writer, nics []contract.Record)`，只用于文本输出。

- [ ] 更新 `TestNetworkCX78OfflineInventory`、空设备和 mock 用例：`if _, ok := mod.Data["optics"]; ok { t.Fatal("unexpected optics") }`；拒绝任何 mlxlink 调用，仍校验固件与协议。删除光模块专用解析测试。
- [ ] 更新 `TestRenderNetworkCXCards`、`TestRenderNetworkEmptySections`、`TestChineseMockTables`：`hasInOrder(t, out, "网卡基本信息", "15b3:1021", "网卡资产信息", "PCIe 链路信息", "Gen5 x16")`；校验 5 分区 8 表，缺失和未知值原样处理，保留降级标记、非零域号与原始 JSON。
- [ ] 运行 `go test ./internal/collector ./internal/cli -count=1`，确认旧实现因光模块调用与旧表头失败。
- [ ] 删除真实、空值、mock 的光模块字段、命令、解析与专用端口关联；保留 MST、RDMA 和 mlxconfig。按设计拆表，更新说明书。
- [ ] 运行 `go test -count=1 ./...`、`go vet ./...`、`make build`，检查实机与 mock 的 `./aisuan --network --no-pager` 宽度和 JSON，确认通过后按路径提交。
