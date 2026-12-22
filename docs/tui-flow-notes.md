# TUI 六分区与共用状态说明

本文说明 `aisuan tui`（Bubble Tea 六分区）与 CLI 共用交付状态的约定、各分区写入时机及恢复行为。TUI 内的分区页只负责交互与渲染，所有状态读写统一经由 `internal/flow`，便于集成时直接使用 Track A 交付的同签名实现。

## 状态文件与路径

- 状态文件：`<root>/state/delivery-<machineID>.json`，由 `flow.StatePath(root, machineID)` 计算。
- 默认值：`<root>` 为 `/var/lib/aisuan`，`<machineID>` 默认取主机名，`<run>` 默认 `run-1`；可分别用 `aisuan tui --root`、`--machine`、`--run` 覆盖，当前机器标识与 run 显示在 TUI 顶部。
- 运行产物目录：`<root>/delivery/<machineID>/<run>/`。Z1–Z6 的采集、压测计划、任务与报告产物都在该目录下（压力任务由 `task.Manager` 的 systemd 存储管理）。
- 写入方式：`flow.SaveState` 先写临时文件再 `rename` 原子落盘；`flow.LoadState` 在文件不存在时返回契约初始空状态（六分区均为 `pending`），文件损坏时返回错误而不是静默覆盖。

## 各分区写入时机

只有分区动作成功后才写状态；失败、取消、未完成或缺少产物时不会标记 `done`。页面发出 `phaseCompleteMsg`，由 `appModel.completePhase` 统一执行：克隆当前状态 → 若含复核记录先 `flow.SetReview` → `flow.MarkPhase(phase, done, detail)` → 若含 Z4 TaskID 再写入 `PhaseRecord.TaskID` → `flow.SaveState`。落盘失败时保留旧的内存状态并显示提示，不把未落盘的进度当成功。

| 分区 | 成功动作 | 落盘的 PhaseRecord / 其它字段 |
| --- | --- | --- |
| Z1 环境预检 | 预检执行成功，输出展示在页面 | `PhasePrecheck=done`，detail=预检摘要 |
| Z2 硬件采集 | 九模块勾选后采集成功，写 `collect-1` | `PhaseCollect=done`，detail 含采集模块数与产物目录 |
| Z3 压测准备 | 预设/工具/时长/TempGuard 校验通过并保存 `stress-plan.json` | `PhaseStressPrep=done`，detail 含计划文件路径 |
| Z4 压测 | 启动 systemd 托管任务，状态跟踪至 `TaskCompleted` | `PhaseStress=done`，`TaskID` 记录任务 ID（追踪用），detail 只含计划名与各工具状态、不含任务 ID；超限只停测，不自动判合格 |
| Z5 复核 | 先完成 GPU 二次采集（写 `collect-2`），人工选择结论并填写理由（可选）后提交（经办人统一记为交付实施部） | `Review` 写入 `verdict/reason/reviewed_at`（reviewer 固定为交付实施部）；`PhaseReview=done`。结论绝不自动生成 |
| Z6 报告 | 报告生成返回 ConfigSheet、PDF、证据包三项产物路径 | `PhaseReport=done`，detail 含产物路径；缺任一产物不算完成 |

补充：
- Z4 的 TaskID 通过 `phaseCompleteMsg.taskID` 在 `MarkPhase` 后写入 `Phases[z4_stress].TaskID`，再随同一次 `SaveState` 落盘，不依赖状态机是否保留该字段。
- 页面在以下情况不会写状态：Z1/Z2/Z3 的 Backend 返回错误；Z4 任务未完成（非 `TaskCompleted`）或启动失败；Z5 未二次采集或未选结论；Z6 生成失败或三项产物不完整。
- 报告由 Track A 的 `internal/report` 与 `internal/pdf` 管线生成；`defaultBackend.GenerateReport` 失败时明确返回错误，不写入占位或 mock 报告，Z6 页面与状态语义不变。

## 重进、恢复与 CLI 一致性

- 启动 TUI 时 `NewApp` 调用 `flow.LoadState`，并通过 `flow.NextPhase` 将菜单光标定位到第一个未完成分区；按 `r` 或从分区页按 `Esc` 返回主菜单时重新读盘，因此能看到 CLI 或其它进程刚写入的状态。
- 状态文件读取失败时页面显示错误；为避免覆盖磁盘内容，`completePhase` 在读取错误未通过 `r` 恢复前不会写入状态。
- CLI 应通过同一套 `internal/flow` API 与状态文件路径读写：CLI 用 `MarkPhase` / `SetReview` 后落盘，TUI 重进或按 `r` 即刷新；TUI 完成分区后，CLI 再次 `LoadState` 可见相同 `PhaseRecord`、`Review` 和 `TaskID`。
- 本 worktree（`delivery-tui`）内的 `internal/flow/state.go` 按已约定的函数签名实现，供 TUI 开发与测试使用；与 Track A 的 `delivery` 分支集成时以 Track A 版本替换，页面不直接读写状态文件。
- 自动化验证：`internal/tui/flow_integration_test.go` 覆盖两条链路——TUI 逐区完成 Z1–Z6 后重进恢复（`TestAppSixPhaseFlowPersistsAndRestores`），以及 CLI 写状态 → TUI 定位并续做 Z3 → CLI 重新读取（`TestAppLoadsCLIWrittenState`）。

## 注入点与测试约束

- 所有分区页只依赖 `internal/tui/backend.go` 定义的 `Backend` 接口：预检、采集、压测计划、systemd 任务状态/取消、温度功耗采样、二次采集、报告产物。真实环境由 `defaultBackend` 复用现有 CLI/collector/task/stress 能力；测试使用 `fakeBackend` 注入，不启动真实压测、不依赖 GPU。
- 无 TTY（管道或重定向输入）时 `aisuan tui` 输出中文提示并返回错误码，不启动 Bubble Tea；交互界面与按键路径由无 TTY 的模型测试覆盖。
