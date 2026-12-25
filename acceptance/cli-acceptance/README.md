# AISUAN CLI 标准验收证据包

本轮把现有 12 条命令全部照 CLI 标准改造并逐条验收：`check-tools`、`precheck`、`collect`、`presets`、`stress-prep`、`gpu`、`task`、`flow`、`second-collect`、`review`、`report`、`agent`（另含 `gpu stress` 工具子树与 `task` 子命令）。

## 1. 交付产物

| 产物 | 位置 | 说明 |
| --- | --- | --- |
| 终端录屏 | [videos/cli-acceptance.mp4](videos/cli-acceptance.mp4) | 真实 ttyd 终端 + Playwright Chromium 键盘输入录制，2.1MB，覆盖 15 个验收场景 |
| 截图（15 张） | [captures/](captures/) | 每个场景一张 1440×900 截图，从 `01-root-help.png` 到 `15-agent-once-fail-json.png` |
| 运行结果 | [results/summary.tsv](results/summary.tsv) | 12 条命令 + 全局 flag 的逐条退出码、stdout/stderr 字节数、JSON 有效性、schema_version |
| 原始输出 | [results/](results/) | 每个场景的 `.stdout`、`.stderr`、`.code`、`.argv` |
| 性能对比数据 | [results/benchmark.md](results/benchmark.md)、[results/benchmark.csv](results/benchmark.csv) | 文本模式 vs JSON 模式各 15 轮中位数耗时与输出字节数 |
| 自动化测试日志 | [results/go-test.log](results/go-test.log) | `go test ./...` 全量通过（exit 0） |
| 机器标识单测日志 | [results/machineid-test.log](results/machineid-test.log) | `go test -v ./internal/machineid/` 通过（含占位符过滤/回退用例） |
| 复现脚本 | [scripts/](scripts/) | `run_acceptance.sh`、`run_commands.sh`、`bench.py`、`record_cli.py` |
| 代码说明 | [README.md](README.md) | 本文件 |

## 2. 验收标准与实现对照

| 标准条款 | 落地方式 | 证据 |
| --- | --- | --- |
| 结果写 stdout；错误/告警/诊断写 stderr | `RunCommandWithIO(root,args,out,errOut)`；`main.go` 传入 `os.Stdout/os.Stderr`；错误与 `--verbose` 耗时都写 errOut | `14_error_streams`（stdout 0B，stderr 40B，exit 1）；`17_verbose_diagnostic`（stdout 501B，stderr 11B）；`14-verbose-stderr.png` 截图 |
| 退出码契约 | `0` 成功、`1` 失败、`2` 部分成功（采集异常/缺工具）；`exitError` 统一映射 | `summary.tsv`：正常命令 0，`report` 拒绝 mock=1，参数错误=1 |
| `--json` 稳定可解析 | 所有命令支持 `--json`；新结构统一带 `schema_version`；保持既有 JSON 消费方兼容（`collect`=Report、`task show/cancel`=Task、`task logs`=`{"content"}`、`gpu stress`=Task） | `summary.tsv` 中 `json_valid=yes` 且 `schema_version=1.0`；原始文件见 `results/*.json` 对应 `.stdout` |
| 非交互模式 | `review --verdict <通过/不通过/暂缓> [--reason]`；`stress-prep --preset/--tools/--temp-max/--temp-interval`；`presets add <JSON>`；`agent --once` | `09_review_json`、`06_stress_prep_json`、`05b_presets_add_json`、`15-agent-once-fail-json` |
| `--output <file>` | 结果 tee 到文件，stdout 与文件内容一致 | `16_output_flag`（stdout 501B 与 `results/output-flag.json` 一致） |
| `--verbose` | 耗时诊断写 stderr，不污染 stdout/JSON | `17_verbose_diagnostic`（stderr 含 `耗时:`），截图为 `14-verbose-stderr.png` |
| `--machine-id` 机器唯一性 | 显式覆盖；未给时 `internal/machineid` 自动解析，过滤 `To be filled by O.E.M.` 等占位符 | `15_machine_id_override`（`flow status --machine-id node-07` 的 `machine_id=node-07`、`machine_id_source=flag:--machine-id`）；`08_flow_status_json`（`cli-accept-demo` 状态隔离） |
| 帮助可读性 | 所有命令具有 `Short`/`Long`/`Example`；根命令说明通用约定、退出码、`--machine-id` 解析顺序 | `01_root_help`、`root_help` 截图 |
| 分页体验 | TTY 下保留自动分页，管道/`--json` 禁用；`--no-pager` 可关闭 | 原有 `pager.go` 行为回归通过（`internal/cli` 测试） |

### 2.1 12 条命令逐条验收结果

| # | 命令 | 验收场景 | 退出码 | 结论 |
| ---: | --- | --- | ---: | --- |
| 1 | `aisuan check-tools [--json]` | `02_check_tools_json` | 0 | 通过，JSON 合法 |
| 2 | `aisuan precheck [--json]` | `03_precheck_json` | 0 | 通过，JSON 合法 |
| 3 | `aisuan collect [--mock] [--json]` | `04_collect_mock_json` | 0 | 通过，JSON 合法（49943B 完整 Report） |
| 4 | `aisuan presets list/add/remove [--json]` | `05_presets_list_json`、`05b_presets_add_json` | 0 | 通过，JSON 合法 |
| 5 | `aisuan stress-prep [--preset] [--json]` | `06_stress_prep_json` | 0 | 通过，非交互 + JSON 合法 |
| 6 | `aisuan gpu <section> [--json]`、`aisuan gpu stress` | `07_gpu_info_mock_json`；`gpu stress --help` | 0 | 通过；压测执行需真实 GPU（本机无 GPU，见第 4 节） |
| 7 | `aisuan task list/show/logs/cancel [--json]` | `12_task_list_json`、`18_flow_status_text` 等 | 0 | 通过，JSON 合法；既有 Task 结构保持兼容 |
| 8 | `aisuan flow status [--json]` | `08_flow_status_json`、`18_flow_status_text` | 0 | 通过，文本表格与 JSON 双模式 |
| 9 | `aisuan second-collect [--json]` | `10_second_collect_json` | 0 | 通过，JSON 合法（含 rows 对比） |
| 10 | `aisuan review --verdict ... [--json]` | `09_review_json` | 0 | 通过，非交互 + JSON 合法 |
| 11 | `aisuan report [--json]` | `11_report_mock_rejected_json` | 1 | 通过：mock 数据拒绝生成正式报告，错误走 stderr，stdout 为空 |
| 12 | `aisuan agent [--print-unit] [--once] [--json]` | `13_agent_print_unit_json`、`15-agent-once-fail-json` | 0 / 1 | 通过：unit JSON 合法；失败事件仍输出合法 JSON 且退出码 1 |

> 说明：`report` 场景使用 `--mock` 采集数据验证“拒绝 mock 进入正式报告”的安全闸门，因此预期退出码为 1，不属于失败。

## 3. 性能对比数据（文本 vs JSON）

来自 `results/benchmark.md`（每项 15 轮，中位数）：

| 命令 | 文本中位数(ms) | JSON 中位数(ms) | 差值(ms) | 文本输出(B) | JSON 输出(B) |
| --- | ---: | ---: | ---: | ---: | ---: |
| presets-list | 1.48 | 1.40 | -0.08 | 168 | 501 |
| flow-status | 1.42 | 1.41 | -0.01 | 1293 | 2166 |
| check-tools | 1.38 | 1.38 | +0.00 | 879 | 850 |
| gpu-info-mock | 1.45 | 1.47 | +0.02 | 2580 | 4327 |
| agent-print-unit | 1.29 | 1.39 | +0.10 | 478 | 738 |
| task-list | 1.47 | 1.54 | +0.07 | 740 | 4332 |

结论：JSON 模式相对文本模式的额外耗时在 ±0.1ms 量级（亚毫秒到毫秒级），不改变 CLI 交互性能；输出体积增大换取可解析性。

## 4. 多被测机轮换系统盘的 `--machine-id` 方案

真实场景：10 台被测机、仅 5 个系统盘，系统盘会轮换到不同机器上；此时用主机名/磁盘都无法唯一标识机器。

- 命令显式指定：`aisuan collect --machine-id <机头序列号> ...`，状态文件为 `state/delivery-<machine-id>.json`，运行目录为 `delivery/<machine-id>/NNN`，互不串扰。
- 省略 `--machine-id` 时自动解析顺序（`internal/machineid`）：
  1. `/sys/class/dmi/id/product_serial`（机头/整机序列号）
  2. `/sys/class/dmi/id/board_serial`（主板序列号）
  3. `/sys/class/dmi/id/product_uuid`
  4. `/sys/class/dmi/id/chassis_serial`
  5. 若 sysfs 不可读，回退 `dmidecode -s <key>`
  6. 过滤空白与占位符（`To be filled by O.E.M.`、`Default string`、`None`、`Not Specified` 等）；占位符不会被当作唯一值
  7. 全部不可用回退 hostname（过滤 `localhost`/`unknown`），最后 `unknown`
- 本机实测：`product_serial` 为 `To be filled by O.E.M.`（被过滤），自动采用 `board_serial=07E5910_P11B057522`；`flow status --json` 的 `machine_id_source` 会标明来源（`dmi:board_serial`、`flag:--machine-id` 等）。
- 验收证据：`15_machine_id_override`（显式覆盖与状态隔离）、`internal/machineid` 单测（见 `machineid-test.log`）。

## 5. 复现方式

```bash
cd /root/cli-aisuan
bash acceptance/cli-acceptance/scripts/run_acceptance.sh
```

脚本会：构建 `/tmp/aisuan-cli-accept/aisuan` → 运行 12 条命令验收矩阵生成 `results/` → 运行性能基准 → 启动 ttyd 端口 7693 并由 Playwright 录制/截图 → ffmpeg 转码 `videos/cli-acceptance.mp4`。

## 6. 环境限制与未覆盖项（如实记录）

- 本机无 NVIDIA GPU：`gpu stress` 真实执行路径未在本机实测；`--mock`、`--plan --json` 的计划与失败分支由单元测试使用 fake 适配器覆盖。
- `report` 的真实采集→PDF/证据包正式生成路径由既有 Go 测试覆盖；本次验收矩阵 `--mock` 场景只验证拒绝 mock 的安全闸门与输出契约。
- 录屏采用 headless Chromium 录制 ttyd 终端（与既有 TUI 验收方式一致），未做人工鼠标操作录屏。
