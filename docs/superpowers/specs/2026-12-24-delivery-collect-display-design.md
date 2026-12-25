# 交付流程与采集结果展示优化（设计）

> 状态：定稿（v1）。来源：/grill-me 交互 + 用户确认 Q1–Q4。
> 关联计划：`docs/superpowers/plans/2026-12-24-delivery-collect-display.md`

## 背景

用户按演示真实接入被测机后，在"第一次采集"失败，且认为 Web 展示的是 JSON 原文、没有直观的表格数据；交付流程界面也不够好。经诊断，根因有三：

1. **状态语义错**：`aisuan collect` 存在异常模块时退出码为 2（partial），但服务端 `runSyncCommandTask` 把任何非零退出码都判为 `failed`，于是"6 模块正常 + 3 模块异常"被标记成"执行失败（退出码 2）"。
2. **BMC 误报 error**：无 BMC 的机器上 `ipmitool mc info` 报 "Could not open device"，被 `CollectReport` 包装成 `ModuleError`，而按语义应是 `missing`（机器本来就没有 BMC）。
3. **无表格展示**：服务端只把采集输出截断成 8KB 日志（`maxTaskLogBytes=8000`），Web 只能看到原始 JSON 片段，没有结构化的硬件表格。

## 需求（v1 定稿）

### 1. 状态模型
- 任务/步骤级：`pending / running / success / partial_success / failed / canceled`。
- 模块级：`ok / error / missing / unsupported`。
- **BMC 未检测到 = missing（非 error）**，因部分机器无 BMC；missing/unsupported 单独标注、不视为故障。
- 仅当存在 error 或"必采模块缺失"时，才判为 partial_success 或 failed。
- partial_success 默认停步，并提供"查看结果 / 仅重试异常模块 / 继续流程"。

### 2. 采集结果展示
- 数据契约单一事实来源；按模块展示 Data Table（CPU/内存/磁盘/网络/GPU/BMC/电源/RAID/OEM）。
- 顶部总览：状态、模块数、异常清单、run id、时间、来源主机。
- 异常优先、正常模块在后；行可展开；原始 JSON 仅作折叠/下载的诊断视图。
- 复用 CLI 硬件表格渲染逻辑，保证观感一致。

### 3. 交付流程 UI
- 时间线/流水线视图，每步显示状态 + 耗时 + run id + 错误摘要 + 可操作建议（"为什么 + 影响哪些模块 + 下一步"）。

### 4. 数据契约
- 后端 report schema 单一来源，Web/CLI 只做视图渲染；字段/模块/状态枚举一致。

### 5. 重试与幂等
- 默认只重试失败/异常模块、复用成功结果；全量重采需明确选择 + 新 run id；不重复创建并发任务。

### 6. 非目标
- 不改 SSH 登录/凭据模型；不强行图形化低频字段。

### 7. 验收标准
- exit 2 + 6 ok / 3 异常 → `partial_success` + 异常清单 + BMC 缺失=missing。
- 结果页有总览 + 表格 + 行展开 + 原始 JSON/日志单独查看下载。
- 重试仅异常模块、复用成功、无重复并发。
- CLI 与 Web 字段/模块数/异常清单一致。

## 关键决策

| # | 决策 | 理由 |
|---|------|------|
| D1 | 新增 `partial_success` 状态（StepStatus + TaskStatus） | 精确表达"流程跑完但有异常模块"，不再误标 failed |
| D2 | BMC 未检测到（无设备 / ipmitool 未安装）→ `ModuleMissing` | 用户明确：部分机器无 BMC；missing 不视为故障 |
| D3 | 服务端从 `collect --json` 的 stdout 解析并落盘 `contract.Report` | CLI 已输出完整 Report JSON 到 stdout（stderr 为空），无需新增远端命令 |
| D4 | 新增 `delivery_reports` 表（machine_id, step）按最新覆盖 | report 属于步骤结果，独立于任务日志，可被重试覆盖 |
| D5 | `contract.Report` 新增 `run_dir` 字段 | 总览需 run id；CLI 已在 NewRunDir 时确定 run 名 |
| D6 | 每模块字段 schema（顺序 + 标签）收敛到契约层，CLI/Web 共用 | 保证字段/列名一致 |
| D7 | partial_success 仅用于 report 承载步骤（collect / second-collect） | 预检/stress/report 语义不同，保持现状避免越界 |

## 改动点总览

- `internal/contract/types.go`：`Report` 增 `RunDir string`（json `run_dir,omitempty`）。
- `internal/contract/status.go`：`ModuleStatus` 增 `ModuleUnsupported`（若有；缺失则补）。
- `internal/collector/bmc.go`：BMC 未检测到 → `ModuleMissing`（区分"工具未装"与"无设备"，均视为 missing）。
- `internal/server/store.go`：`StepStatus`/`TaskStatus` 增 `partial_success`；新增 `delivery_reports` 表 + `SaveReport/GetReport`。
- `internal/gfserver/delivery.go`：`runSyncCommandTask` 对 collect/second-collect 的 exit 2 映射为 partial_success，并解析 stdout 报告落盘。
- `internal/gfserver/`（API）：新增 `GET /api/v1/nodes/:id/report?step=collect|second-collect`。
- `internal/cli/collect_cmd.go` + `backend_seam.go`：写入 `report.RunDir`。
- `web/src/types/api.ts`：`StepStatus`/`TaskStatus` 增 `partial_success`；新增 report 类型。
- `web/src/utils/delivery.ts`：partial_success 标签/颜色。
- `web/src/views/NodeDeliveryView.vue`：partial_success 步渲染 + 查看结果入口。
- `web/src/views/`（新组件）：采集结果表格视图（总览 + 模块表 + 行展开 + 原始 JSON）。
