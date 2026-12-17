# CLI 专业中文化 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 九模块、GPU 分区和工具探测使用中文标题和表头，保留原始诊断信息。

**Architecture:** 仅修改 CLI 文本渲染，共用模块标题、分区标题和状态显示函数。保留现有细线表格和 visibleWidth 计宽，按字段翻译值，不对完整输出作字符串替换。

**Tech Stack:** Go、已有 ANSI 样式及测试工具，无新增依赖。

**Spec:** [已确认的展示方案](../specs/2026-12-16-cli-chinese-display-design.md)

## Global Constraints

不改采集、JSON、退出码、分页、硬件标识和厂商原文。标题亮黄双线，分区亮青单线，表头青色加粗，命令暗灰且只以 `$` 开头。仅对明确状态着色，不能推断整机结论。

## Review Focus

1. 空 CPU 插槽仍有一行，核心与线程含义准确。
2. 中文、颜色混排和内存合并行宽度一致，不串色。
3. GPU 子命令与完整输出一致，分区不串表。
4. 同一英文词作为序列号、厂商原文或未知状态码时不误译。
5. 部分、缺失、失败保留原因，JSON 不出现展示层文字或转义码。

### Task 1: 中文层级、表头和 ECC 树

**Files:** 修改 `internal/cli/render.go`、`internal/cli/root.go`、`internal/cli/render_test.go`、`internal/cli/root_test.go`；新增 `internal/cli/display.go`。

**Interfaces:** `writeModuleTitle(w io.Writer, name string, status contract.ModuleStatus)`、`writeSection(w io.Writer, title string)`、`writeGPUSection(w io.Writer, title, command string)`。

- [ ] 1. 更新原有标题和列名断言，保留数据顺序、空插槽和原始输出断言。增加 `TestChineseMockTables` 覆盖九个标题及所有表格可见宽度；`TestGPUSubcommandSections` 对比分区标题和命令。例如 `hasInOrder(t, out, "插槽", "处理器型号", "每路核心数", "每核线程数")`、`hasInOrder(t, out, "══════ 显卡信息（GPU）══════", "── ECC 错误统计 ──", "$ nvidia-smi -q -d ECC")`。
- [ ] 2. `go test ./internal/cli -count=1` 确认英文标题导致断言失败。
- [ ] 3. 在 display.go 定义标题和样式，两个模块入口共用；翻译九模块、工具及后备表头，保留 CPU 插槽行、GPU 卡号与总线地址。多表区分基本信息与子表；ECC 保留 Volatile、Aggregate、Parity、SEC-DED。内存汇总显示已安装条数、总容量。
- [ ] 4. `go test ./internal/cli -count=1` 通过，包括原有分页和 JSON 分区测试。
- [ ] 5. 只提交上述 CLI 变更：`git commit -m 'localize CLI table headers and section hierarchy' -- internal/cli`（先暂存新增文件）。

### Task 2: 状态翻译和数据边界

**Files:** 修改 `internal/cli/display.go`、`internal/cli/render.go`、`internal/cli/root.go` 和对应 `internal/cli/render_test.go`、`internal/cli/root_test.go`。

**Interfaces:** `displayStatus(key, value string) string`，只用于状态或已知枚举字段；沿用 Task 1 的标题函数。

- [ ] 1. 新增 `TestDisplayStatus`、`TestStatusIsolation`、`TestModuleWarnings`。用 `hasInOrder(t, stripANSI(out), "最优（Optl）", "在线（Onln）")` 验收 RAID；测试正常绿、警告黄、失败红及 reset，未知码照原样、序列号 Enabled 不翻译。`TestAllJSONMock` 验证 JSON 的 ECC 仍为 `Enabled`，无 ANSI。
- [ ] 2. `go test ./internal/cli -count=1` 确认未翻译状态导致失败。
- [ ] 3. 按字段显示 ECC、PSU、RAID、依赖工具及未知状态；复用状态标签，保留错误信息和 BMC 原文。不要将普通布尔选项或错误计数标为合格。
- [ ] 4. `go test ./... -count=1 && go vet ./... && make build` 成功；运行 `./aisuan --mock --all --no-pager`、五个 `gpu <section> --mock --no-pager` 并对比 `--json`，核对九个模块、五个分区及原始值。
- [ ] 5. 复核 `git diff --check` 及限定路径的差异，提交 `git commit -m 'translate CLI status values without changing raw data' -- internal/cli`。
