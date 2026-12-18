# CX 网卡端口速率与通道宽度 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** 采集并分列显示 CX 网卡端口的 `Speed` 与 `Width`。

**Architecture:** 在现有 `rdma_ports` 记录上附加两个 JSON 字段；采集层按 CX 关联的 RDMA 端口调用 `mlxlink`，展示层按需聚合到 CX 网卡表的两列。采集失败保留端口记录并标记 unknown。

**Tech Stack:** Go 1.27.5，现有 CLI 和 testing。

**Spec:** `docs/superpowers/specs/2026-12-19-network-port-speed-width-design.md`

## Global Constraints

保持现有 PCI 地址索引、JSON 原始值、只读命令和光模块字段移除结果。不新增依赖，不改变其他硬件模块。

## Review Focus

- 非 CX RDMA 端口不调用 `mlxlink`。
- 单端口与多端口显示格式正确，缺失/失败字段显示 `-` 且不影响其他字段。
- `mlxlink` 只解析 Operational Info，忽略其他分区中的同名键。
- 采集测试、模拟数据和实机输出一致。

---

### Task 1: 采集并展示 CX 端口 Speed/Width

**Files:** Modify `internal/collector/network_cx.go`、`internal/collector/network.go`、`internal/cli/render.go`、`internal/collector/network_test.go`、`internal/collector/network_cx_test.go`、`internal/cli/render_test.go`、`AISUAN_项目开发说明书.md`。

**Interfaces:**
- Consumes: 现有 `collectNetwork(context.Context, networkDeps) (*contract.Module, error)`、`renderNetwork(w io.Writer, data map[string]any)`、`rdma_ports[]`。
- Produces: `parseMLXLinkOperational(out string) (speed, width contract.Measurement)`；网格 JSON `rdma_ports[]` 新增 `speed`、`width`；CX 表新增列 `网络速率`、`通道宽度`。

- [x] 编写解析测试：单端口 Operational Info 返回 `400G` 与 `4x`；缺失 Operational 字段返回 unknown；其他分区的 `Speed`/`Width` 不覆盖结果。
- [x] 运行 `go test ./internal/collector -count=1` 确认新测试因缺少实现失败。
- [x] 在 `network_cx.go` 实现 `parseMLXLinkOperational`；在 `collectNetwork` 中仅对 CX 关联的 `rdma_ports` 调用 `mlxlink -d <rdma_device> -p <port>`，写入 `speed`/`width`，失败记录 warning 和 unknown。
- [x] 更新 fake deps、模拟数据及采集断言；测试多端口值、命令失败、空值及非 CX 不调用。
- [x] 编写展示测试并更新渲染：CX 表新增分开的 `网络速率`、`通道宽度` 列；单端口显示原值，多端口显示 `端口1: ...；端口2: ...`；保留其他列与 JSON。
- [x] 运行 `go test ./... -count=1`、`go vet ./...`、`make build`，检查 mock 与实机输出，更新说明书并提交（当前环境无真实 CX 硬件，mlxlink 端口速度/宽度仅由夹具与 mock 覆盖）。
