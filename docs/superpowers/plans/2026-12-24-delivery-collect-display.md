# 交付流程与采集结果展示优化（实施计划）

## Goal

让 Web 交付流程正确区分"部分成功"与"失败"，把采集到的硬件数据以表格形式直观展示，并复用 CLI 的数据契约，保证 CLI 与 Web 字段、模块数、异常清单一致。

## Architecture

- **状态语义**：任务/步骤新增 `partial_success`，表达"流程执行完成但存在异常模块"；模块级 `missing`/`unsupported` 不视为故障。
- **数据单一来源**：`contract.Report`（`aisuan collect --json` 输出的完整 JSON）是 CLI 与 Web 共同的展示数据源。
- **报告通道**：服务端执行 `collect --json` 时，从 stdout 解析 `contract.Report` 并落盘到新表 `delivery_reports`（独立于 8KB 截断日志）；Web 通过新接口读取并渲染。
- **展示复用**：每模块字段 schema（顺序 + 标签）收敛到契约层，CLI 表格与 Web 数据表共用，并由一致性测试守住。
- **重试幂等**：`partial_success` 默认只重试异常模块、复用成功结果；全量重采需显式选择；同机同类并发任务去重。

## Tech Stack

- 服务端：Go + gogf/gf/v2（`internal/gfserver`），SQLite via modernc（`internal/server/store.go`）。
- CLI：cobra（`internal/cli`），采集器（`internal/collector`），契约（`internal/contract`）。
- Web：Vue 3 + Element Plus + TypeScript（`web/src`），Vite。

## Spec

见 `docs/superpowers/specs/2026-12-24-delivery-collect-display-design.md`（需求 v1 定稿 + 关键决策 D1–D7 + 验收标准）。

## Global Constraints

- 全程 TDD：先写失败测试 → 确认 RED → 实现 → 确认 GREEN → 提交（每个任务）。
- 不修改 SSH 登录/凭据模型（`server.Credentials` / 凭据登记 API 不变）。
- 不新增危险远端命令；`internal/gfserver/remote.go` 白名单仅增加"固定模块标志拼装"的受控变体。
- `collect --json` 输出契约向后兼容（新增字段仅 `omitempty`）。
- 现有状态值保持有效；`partial_success` 纯增量，不破坏既有 `success`/`failed` 逻辑。
- 服务端任务日志仍走 `truncateTail`（8KB）不变；完整报告走独立 `delivery_reports` 表。

## Review Focus

- 报告解析必须用干净的 stdout（collect 的 stderr 应为空），不能解析被 `combinedOutput` 合并+截断的日志。
- exit 2 → partial_success 的映射必须只作用于 collect/second-collect，不得影响 stress/report/precheck 的既有语义。
- BMC 未检测到 → missing 的判定不得吞掉真实错误（区分"工具未装"与"无设备"两种 missing，且都附 warnings）。
- 重试仅异常模块的合并逻辑必须正确：只覆盖被重试的模块、保留其它成功模块、重算异常清单。
- 并发去重不能误杀合法重试（跨步骤任务不受影响，只去重同 machine+kind）。
- CLI 与 Web 字段/模块数/异常清单必须一致（用同一 `contract.Report` 与模块 schema + 一致性测试保证）。

## Tasks

### 1. 契约：Report.RunDir + ModuleUnsupported + 模块 schema

- [ ] `internal/contract/types.go`：`Report` 增 `RunDir string \`json:"run_dir,omitempty"\``。
- [ ] `internal/contract/status.go`：补 `ModuleUnsupported ModuleStatus = "unsupported"`（并进 `Label()`/`Valid()` 映射）。
- [ ] 新增 `internal/contract/module_schema.go`：`ModuleField{Key, Label string}` 与 `ModuleSchema(name string) ([]ModuleField, bool)`，覆盖 cpu/memory/disk/network/gpu/bmc/raid/oem/psu + 未知模块 fallback（字段顺序与 `internal/cli/render.go` 现渲染顺序一致）。
- [ ] TDD：`internal/contract/contract_test.go` 增加 RunDir 往返 + `ModuleUnsupported` 枚举 + `ModuleSchema` 九模块齐全测试 → RED → 实现 → GREEN。

### 2. Store：partial_success 状态 + delivery_reports 表

- [ ] `internal/server/store.go`：`StepStatus` 增 `StepPartialSuccess = "partial_success"`；`TaskStatus` 增 `TaskPartialSuccess = "partial_success"`。
- [ ] 新增 `delivery_reports(machine_id TEXT, step TEXT, report_json TEXT, updated_at INTEGER, PRIMARY KEY(machine_id, step))`；`SaveReport(machineID, step string, reportJSON string) error`、`GetReport(machineID, step string) (string, error)`（不存在返回 `ErrNotFound`）。
- [ ] TDD：`internal/server/store_test.go` 增部分成功状态持久化 + SaveReport/GetReport 覆盖测试 → RED → 实现 → GREEN。

### 3. Collector：BMC 未检测到 → missing

- [ ] `internal/collector/bmc.go`：`Collect` 中 `ipmitool mc info` 非 not-found 失败（如 "Could not open device"）不再 `return nil, err`，改为产出 `ModuleMissing`（`parseBMC` 空输入路径）+ warnings；`bmcMissingTool()` 由 `ModuleError` 改为 `ModuleMissing`（附 "ipmitool 未安装" warning）。
- [ ] TDD：`internal/collector/bmc_test.go` 用 PATH 注入假 ipmitool（退出非零且 stderr 含 "Could not open device"）断言 `ModuleMissing`；未装 ipmitool 断言 `ModuleMissing` → RED → 实现 → GREEN。

### 4. Server：exit 2 → partial_success + 报告落盘

- [ ] `internal/gfserver/delivery.go`：`runSyncCommandTask` 在 `res.ExitCode != 0` 分支前，若 `task.Kind ∈ {collect, second-collect}` 且 `res.ExitCode == 2`，按 partial 处理：collect 解析 `res.Stdout` 为 `contract.Report` 并 `SaveReport`，从报告推导异常模块清单写入 detail；`updateTask(TaskPartialSuccess)` + `setStep(StepPartialSuccess)`。second-collect 仅映射状态（不落报告）。其余步骤保持原 `failed` 逻辑。
- [ ] 抽纯函数 `parseCollectReport(stdout string) (*contract.Report, error)` 与 `collectPartialSummary(*contract.Report) []string` 便于单测。
- [ ] TDD：对 `parseCollectReport` + `collectPartialSummary` + 退出码→状态映射函数写单测（含 stdout 非法 JSON 回退 failed）→ RED → 实现 → GREEN。

### 5. Server API：采集报告查询

- [ ] 新增 `GET /api/v1/nodes/:id/report?step=collect`（collect 报告；无报告返回 404）；返回 `{report: <contract.Report 对象>, schema: {<module>: [{key,label}]}}`；仅 admin/operator。
- [ ] 路由注册到 `internal/gfserver`（沿用现有 `/nodes/:id/...` 组）。
- [ ] TDD：handler 测试（有报告 / 无报告 / 非法 step / 权限）→ RED → 实现 → GREEN。

### 6. CLI：写入 report.RunDir

- [ ] `internal/cli/collect_cmd.go` 与 `internal/cli/backend_seam.go`：在 `delivery.NewRunDir` 后设置 `report.RunDir = filepath.Base(run)`。
- [ ] TDD：`collect_cmd` 相关测试断言 `--json` 输出含 `"run_dir"` → RED → 实现 → GREEN。

### 7. Web：类型与工具函数

- [ ] `web/src/types/api.ts`：`StepStatus`、`TaskStatus` 增 `'partial_success'`；新增 `CollectReport`/`ModuleField`/`ReportResponse` 类型（对齐 `contract.Report` JSON）。
- [ ] `web/src/api/index.ts`：新增 `fetchReport(machineId, step)`。
- [ ] `web/src/utils/delivery.ts`：partial_success 标签（"部分成功"）与 tag 颜色（warning）、`stepElStatus`（partial_success → 保持 process/warning）。
- [ ] 前端类型/构建校验（`pnpm typecheck` 或等价）通过。

### 8. Web：NodeDeliveryView 部分成功步渲染 + 重试入口

- [ ] `web/src/views/NodeDeliveryView.vue`：partial_success 步骤卡片以 warning 态渲染，detail 显示异常模块摘要；提供"查看结果"入口（链接到结果视图）。
- [ ] 重试按钮对 partial_success 的 collect 默认发送"仅异常模块"（`modules=异常模块列表`）；提供独立的"全量重新采集"显式入口。
- [ ] 运行 `pnpm build`（或 dev 校验）确认无类型错误。

### 9. Web：采集结果表格视图

- [ ] 新建 `web/src/views/` 组件（如 `CollectReportView` 或 NodeDeliveryView 内嵌面板）：拉取 `fetchReport`，渲染总览（状态/模块数/异常清单/run id/时间/来源主机）+ 每模块 Data Table（异常优先，行可展开）+ 原始 JSON 折叠/下载。
- [ ] 模块表格按 `schema`（每模块 `{key,label}`）渲染，保证与 CLI 字段一致。
- [ ] 运行 `pnpm build` 校验。

### 10. Server：同机同类并发任务去重

- [ ] `internal/gfserver/delivery.go` `handleRunStep`：创建任务前检查同 (machine_id, kind) 是否存在 running/pending 任务，存在则返回 409"该节点已有进行中的同类型任务"。
- [ ] TDD：handler 测试（已存在 running 任务 → 409；不同 kind 不阻塞）→ RED → 实现 → GREEN。

### 11. Server：仅重试异常模块 + 复用成功结果

- [ ] `internal/gfserver/remote.go`：新增受控变体 `collectCommandModules(names []string) (string, error)`，校验模块名 ∈ 固定允许集合并拼装 `aisuan collect --<mod>... --json --no-pager`（固定顺序，不拼用户输入）。
- [ ] `runStepRequest` 增 `Modules []string`；collect 且 `Modules` 非空时使用模块变体命令。
- [ ] 完成后合并报告：`GetReport` 旧报告 → 用新报告覆盖对应模块、保留其它模块 → 重算异常清单 → `SaveReport`（抽纯函数 `mergeReports(old, new *contract.Report, names []string) *contract.Report`）。
- [ ] TDD：`collectCommandModules` 校验/拼装 + `mergeReports` 单测 → RED → 实现 → GREEN。

### 12. CLI/Web 字段一致性测试

- [ ] 新增一致性测试：对每个模块用 mock 报告渲染 CLI 文本（`internal/cli`），断言 `contract.ModuleSchema` 中每个 label 都出现在 CLI 输出里（反之 CLI 独有字段也回填到 schema），守住字段不漂移。
- [ ] TDD：先写测试暴露当前差异（若有）→ RED → 补齐 schema 与 render.go 对齐 → GREEN。

## 提交

- 每个任务独立提交（TDD RED/GREEN 各一步，提交信息描述改动）。
- 全部完成后运行 `go test ./...` 与前端构建，并跑一次真实接入回归（可选）。
