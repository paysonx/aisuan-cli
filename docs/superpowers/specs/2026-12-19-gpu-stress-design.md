# GPU 压测任务框架与工具适配设计

日期：2026-12-19（2026-12-21 按 CLI 参数与日志要求修订）
状态：已确认/已实现

## 目标

在 `aisuan` 内用统一任务框架运行 GPU 压测工具：任务由 systemd 托管在后台运行，SSH 断开不中断；同一时间只允许一个压测任务；状态落盘，重启后可识别中断且不自动重跑；启动 GPU 压测时自动开启 GPU 持久模式并写入日志。

本次交付范围（已确认）：

- 任务框架：任务创建、互斥锁、状态文件、systemd 后台运行、worker、重启/异常识别、取消、查询、日志。
- 5 个工具适配器：`gpuburn`、`nvbandwidth`、`dcgm`、`nccl-test`、`fieldiag`（`p2pbandwidth` 因 CUDA 13.5 已移除，不做）。
- CLI：`aisuan gpu stress <工具>` 与 `aisuan task list|show|logs|cancel`。

明确不做（留待后续 M2 切片或更远）：

- ECC/Remapped 基线采集与对比、配置单生成、`review` 人工复核、`report` 导出、`tui`、`agent`。
- 多节点集群调度、磁盘/网络压测。
- `check-tools` 不加入压测工具（压测命令自行做工具预检）。
- `--mock` 对 `gpu stress`/`task` 暂不支持（命令遇到 `--mock` 明确报错，避免假任务与真实 systemd 任务混淆）。

## 方案

采用「统一任务框架 + 每工具一个适配器」（用户已确认）：框架只负责任务生命周期、systemd、锁、状态文件与日志；适配器只负责必需工具、参数校验、命令构造、实时输出处理（`gpuburn` 进度采样）和最小结果解析。不采用固定组合流程，也不把所有工具塞进独立脚本。

## 核心原则

1. 后台任务由 systemd 托管（transient unit，`aisuan-task-<uuid>`）。`aisuan gpu stress ...` 默认启动任务后由 CLI 实时跟随日志输出，直到任务结束；`--detach` 立即返回任务号。
2. 任务状态以 `/var/lib/aisuan/state/task-<id>.json` 为唯一事实，不使用内存状态；状态文件以临时文件 + rename 原子替换。
3. 同一机器同一时间只允许一个运行中的压测任务，冲突时拒绝启动并提示当前任务。
4. 重启或异常退出后，若状态文件为 `running` 但 systemd 中已无对应 unit，标为 `interrupted`，绝不自动重跑。
5. 每次 GPU 压测在运行工具前自动执行 `nvidia-smi` 开启持久模式，并验证/记录到任务日志。
6. 实时输出与原始保留：CLI 运行 GPU 工具时，工具原始 stdout/stderr 必须实时产生并写入任务日志 `run.log`（不得等进程结束后一次性追加）；日志开头追加纯文本的 aisuan 任务头：任务 ID、工具说明、原始命令、工作目录、开始时间。除 `gpuburn` 外，所有工具（`nvbandwidth`、`dcgm`、`nccl-test`、`fieldiag`）的 stdout/stderr 原样完整保留，不裁剪、不过滤、不重编码、不做 JSON 结构包装；`nvbandwidth` 保持工具默认文本输出（不传 `--format json`），`dcgmi` 不传 `-j`。
7. `gpuburn` 日志采样：其进度输出量很大，按压测进度 0%、25%、50%、75%、100% 实时采集。适配器实时解析 `gpu_burn` 的 `\r` 进度流：0% 采首条进度行，25%/50%/75% 分别采首个进度百分比 ≥ 阈值的原始进度行，100% 采首个 ≥100% 的进度行（正常结束前若未出现 100.0%，在读到 EOF 时把最后一条尚未写出的实际进度行原样作为 100% 采样点；提前退出/取消/超时未到达的阈值不补造）。每个采样点把原始进度行转为独立行写入（仅去掉 `\r` 并补换行，不改数字/文字）。非进度输出（启动信息、错误、`Summary at`、结束时的 `Tested .../GPU x: OK|FAULTY` 等）原样保留。其他工具原样保留日志，不做任何处理。
8. 实时跟随：日志文件由 worker 边运行边追加并 flush；`aisuan gpu stress ...` 默认跟随 `run.log` 实时输出到终端直到任务结束（SSH 断开/Ctrl-C 只结束本地跟随，systemd 任务继续；重新连接用 `aisuan task logs <id> -f`）；`--detach` 立即返回；`--json` 只返回任务对象、不跟随；`aisuan task logs <id> -f|--follow` 可实时跟随日志。
9. 状态文件、证据/日志目录与互斥锁文件都必须保证可存在：路径不存在时自动创建（见「文件与目录自动创建」），创建失败明确报错。

## CLI 命令

```
aisuan gpu stress gpuburn [-d] [-tc] [压测时长(秒)]
aisuan gpu stress nvbandwidth
aisuan gpu stress dcgm [级别 1-4]
aisuan gpu stress nccl-test
aisuan gpu stress fieldiag
aisuan task list
aisuan task show <id>
aisuan task logs <id> [-f|--follow]
aisuan task cancel <id>
```

公共 flag（定义在 `gpu stress` 层）：

- `--gpu-ids 0,1`：限制使用的 GPU，写入任务参数；执行时设置 `CUDA_VISIBLE_DEVICES`（`dcgm` 另外通过 `-i` 限制到对应 GPU；持久模式开启与验证也只针对这些 GPU；未指定时作用于全部 GPU）。`fieldiag` 为整机 HGX 8-GPU 级诊断，暂不支持 `--gpu-ids`，传入时参数错误退出 1。
- `--timeout N`：任务超时上限（分钟，可选）。到时 worker 终止整个进程组并把任务标为 `timeout`。
- `--detach`：启动 systemd 任务后不跟随日志，立即输出任务 ID、日志路径和查看/取消命令并退出。
- `--json`、`--config`：现有全局 flag 继续可用；`gpu stress --json` 只输出任务对象并返回（不跟随）。`--mock` 对 `gpu stress`/`task` 报错。

约束（CLI 命令与原始命令的对应关系）：

- `gpuburn`：位置参数为压测时长（秒），可选；给定则作为 `TIME` 原样传给 `gpu_burn`，省略则命令不带 `TIME`（`gpu_burn` 自身默认 10 秒并打印未指定时长提示）。CLI 支持 `-d`、`-tc` 两个可选布尔 flag（可单独或同时传入），分别原样透传；最终工具命令为 `gpu_burn [-d] [-tc] [<秒>]`（先按传入的 flag，再按需跟秒数；不附加 `-m`、`-stts`、`-i` 等其它参数，`-stts` 保持工具默认 30 秒）。执行时 cwd 取解析到的 `gpu_burn` 可执行文件所在目录（当前 `/opt/aisuan/tools/gpu-burn`；`tools.gpu_burn` 指向其他位置时 cwd 随之改变，不写死默认目录）。日志按 0/25/50/75/100% 进度采样（见核心原则 7）。启动前自动做显卡架构预检（见下）。
- `nvbandwidth`：`aisuan gpu stress nvbandwidth` → `nvbandwidth -p host_to_device_memcpy -p host_to_device_bidirectional_memcpy -p device_to_host_memcpy -p device_to_host_bidirectional_memcpy -p device_to_device_memcpy -p device_to_device_bidirectional_memcpy`（不传 `--format`，保留工具默认文本输出；不传其它筛选/变体参数）。
- `dcgm`：位置参数为级别 1-4（`dcgm 1` → `dcgmi diag -r 1`，2/3/4 同理；默认 4）。实际工具命令为 `dcgmi diag -r <级别>`（指定 `--gpu-ids` 时加 `-i <ids>`），不传 `-j`。
- `nccl-test`：使用无 MPI 单进程版本（`MPI=0` 编译，不使用 `mpirun`）的 `all_reduce_perf`；实际命令固定为 `all_reduce_perf -b 256 -e 20G -f 2 -g <GPU数>`，其余参数全部沿用工具默认（`-n 20 -w 1 -c 1 -d float -o sum -a 1`，不显式传；`-t 1`）；`-g` 为参与 GPU 数：指定 `--gpu-ids` 时取个数，否则启动前用 `nvidia-smi` 探测可见 GPU 数（探测失败或为 0 视为预检失败）。不按显存自动改档位；`-e 20G` 需要每卡约 60 GiB 缓冲（本机 16 GiB RTX 5060 Ti 不实际运行该档，只做命令构造/解析测试）。
- `fieldiag`：固定执行 `./fieldiag.sh --level2 --no_bmc`（不暴露模式或其它选项）；执行时工作目录取其所在包目录；当前包路径与平台限制/预检见「工具版本、硬件适配与固定参数」。
- 除上述列出的参数外，未知参数/取值按参数错误处理，退出 1。

`gpu stress` 运行方式：

- 任何 `gpu stress ...` 都先创建 systemd 任务；默认模式下 CLI 输出任务信息后实时跟随任务日志 `run.log` 到终端，直到任务进入终态再退出（`completed` 返回 0，`failed`/`timeout`/`canceled`/`interrupted` 返回 1）。跟随进程收到 Ctrl-C 或 SSH 断开只结束本地跟随，systemd 任务继续运行；重新连接用 `task logs -f <id>` 查看。
- `--detach` 或 `--json`：启动成功即返回 0（输出任务信息/任务对象），不在前台跟随；之后用 `task logs [-f] <id>` 查看。

`task` 命令：

- `task list`：按开始时间倒序列出任务（ID、类型、状态、开始/结束时间、退出码）。`--json` 返回 `{"tasks": [...]}`。
- `task show <id>`：显示单个任务详情（参数、状态、退出码、命令、日志路径、摘要）；`--json` 返回任务对象。
- `task logs <id> [-f|--follow]`：输出任务日志 `run.log` 的完整原文（当前内容）；带 `-f/--follow` 时先输出现有内容，再持续跟随追加，直到任务进入终态并输出完剩余内容后退出。`--json` 时把完整日志内容作为响应的 `content` 字段返回（不改动日志文件本身；与 `-f` 同用时等任务结束后返回最终完整文本 JSON）。
- `task cancel <id>`：仅 `running` 状态可取消；停止 systemd unit 并把状态置为 `canceled`，否则返回错误。
- `<id>` 接受 `task-<uuid>` 或去掉 `task-` 前缀的 `<uuid>`。

退出码：`gpu stress` 参数错误/预检失败/工具缺失/锁冲突/启动失败为 1；默认跟随模式下任务 `completed` 返回 0，其余终态返回 1；`--detach`/`--json` 启动成功返回 0。`task list/show/logs` 成功 0、错误 1（即使目标任务失败，`task logs` 自身读取成功也返回 0）；`task cancel` 不可取消为 1。`task`/`gpu stress` 与查询命令的「工具缺失返回 2」不同，统一返回 1。

## 任务模型与文件布局

```
/var/lib/aisuan/
├── state/
│   ├── .lock                     # flock 互斥锁，串行化状态变更与启动仲裁
│   └── task-<uuid>.json          # 任务状态文件
└── evidence/
    └── task-<uuid>/
        └── run.log               # 任务日志（任务头 + 持久模式记录 + 工具输出）
```

### 文件与目录自动创建

- 访问状态的命令在操作前确保 `/var/lib/aisuan/state`、`/var/lib/aisuan/evidence` 存在（`MkdirAll`，目录权限 0755）；不存在则创建。
- `.lock` 以 `O_CREATE|O_RDWR`（0600）打开后执行 `flock`；文件不存在则创建，多个进程同时创建同一路径时按幂等处理。
- 任务开始时创建 `/var/lib/aisuan/evidence/task-<uuid>`（0755）；状态文件写入前先创建其父目录，再以同目录临时文件 + rename 原子替换。
- worker 以 `O_CREATE|O_APPEND`（0644）打开/创建 `run.log`，任务头、持久模式记录和工具输出全部以纯文本边运行边追加写入并 flush。
- `task list` 在状态目录不存在时先创建空目录再列出（返回空列表）；`task show`/`task logs` 对已知任务确保证据目录与日志文件存在，`run.log` 缺失时创建空文件；任务 ID 不存在仍报错退出 1。
- 任一创建/打开失败（例如非 root 权限不足）返回明确错误并退出 1，不自动提权，不留下半写入状态。

任务 JSON：

```json
{
  "id": "task-<uuid>",
  "type": "gpuburn",
  "params": {"duration_sec": 60, "doubles": false, "tensor_cores": false, "gpu_ids": [0], "timeout_min": 0},
  "status": "running",
  "started_at": "RFC3339",
  "finished_at": null,
  "exit_code": null,
  "tool": "/opt/aisuan/tools/gpu-burn/gpu_burn",
  "tool_version": "",
  "command": ["/opt/aisuan/tools/gpu-burn/gpu_burn", "-d", "-tc", "60"],
  "log_path": "/var/lib/aisuan/evidence/task-<uuid>/run.log",
  "evidence_path": "/var/lib/aisuan/evidence/task-<uuid>",
  "error": "",
  "summary": {}
}
```

- `type` 取 `gpuburn` / `nvbandwidth` / `dcgm` / `nccl-test` / `fieldiag`。
- 创建任务即写入 `status: running`（`pending` 本次不使用）；`started_at` 为启动时间。
- `summary` 为适配器解析出的最小摘要；`command`/`tool` 为实际执行的命令，便于审计与复现；`tool_version` 能取到则填，取不到留空。
- 本次不包含说明书原 schema 中的 `baseline_before/baseline_after` 字段（基线对比属后续 M2 切片）。

## 锁与任务生命周期

- `.lock` 使用 `flock(LOCK_EX)`，只在写入状态/启动仲裁/取消等临界区持有，不跨任务整个执行周期持有（避免 systemd 进程的文件描述符继承问题）。运行中任务的唯一性由状态文件 + systemd unit 状态判定。
- `gpu stress ...` 启动流程：
  1. 加载配置、解析并校验参数；
  2. 解析所需工具（`nvidia-smi` + 适配器工具），缺失则报错退出 1；
  3. 确保状态目录存在并打开/创建 `.lock` 文件，获取 `.lock`，先对历史 `running` 任务做一次核对（systemd unit 不存在/不活跃 → 标 `interrupted`）；
  4. 若存在 `running` 任务，报「已有压测任务在运行: <id>」，退出 1；
  5. 生成任务 ID（`task-<uuid>`，UUID v4，用 crypto/rand 实现，不引入新依赖）、创建证据目录（不存在则创建）、写入状态文件；
  6. 启动 systemd transient unit：`systemd-run --unit=aisuan-task-<uuid> --collect --quiet -- <aisuan 可执行文件> task __worker <id>`（`__worker` 为隐藏子命令）；
  7. 启动失败则清理刚写入的状态文件并报错；成功则释放锁并输出任务信息（默认模式随后跟随日志，`--detach`/`--json` 直接返回）。
- worker（`aisuan task __worker <id>`，隐藏命令）流程：
  1. 读取状态文件；若状态已是终态（例如已被取消）则直接退出；
  2. 确保证据目录存在，以创建/追加方式打开 `run.log`（flush），写入任务头：任务 ID、工具说明、原始命令、工作目录、开始时间；
  3. 自动开启 GPU 持久模式：有 `--gpu-ids` 时执行 `nvidia-smi -i <ids> -pm 1`，否则执行 `nvidia-smi -pm 1`；把命令、输出、退出码写入日志；再执行对应的 `nvidia-smi [ -i <ids> ] --query-gpu=persistence_mode --format=csv,noheader` 验证并记录结果；若开启失败或仍有 GPU 未处于 Enabled，任务失败并写 `error`；
  4. 执行适配器命令：stdout/stderr 通过流式管道实时写入 `run.log` 并 flush；除 `gpuburn` 原样保留原始输出外，`gpuburn` 使用实时进度流解析器按 0/25/50/75/100% 采样（见核心原则 7）；设置 `CUDA_VISIBLE_DEVICES` 等环境；支持 `--timeout`：超时则终止整个进程组，状态 `timeout`；
  5. 退出后按退出码映射 0→`completed`，非 0→`failed`；调用适配器最小解析写 `summary`（解析失败不影响由退出码决定的终态与完整日志）；
  6. 获取 `.lock`，重新读取状态：仅当仍为 `running` 时写入终态、`finished_at`、`exit_code`，避免覆盖取消结果。
- `task cancel`：确保 `.lock` 存在并获取；核对并加载任务；仅 `running` 可取消，执行 `systemctl stop <unit>`（停止整个 cgroup，worker 与压测子进程一起结束）；状态置 `canceled`、写 `finished_at`；释放锁。不可取消返回 1。
- 中断识别：任何 `task` 查询/取消、`gpu stress` 启动在读到 `running` 任务时，若其 systemd unit 不存在或不活跃（节点重启、异常退出），把状态改为 `interrupted` 并写 `finished_at` 与 `error`，绝不自动重跑。状态迁移复用 `internal/contract` 的合法路径（`running → interrupted` 等）。

## 工具适配器

适配器负责：名称、必需工具、参数校验、构造执行命令/环境、实时输出处理（仅 `gpuburn` 进度采样）与可选的最小输出解析。框架不关心具体工具差异。`run.log` 只记录纯文本：任务头 + 持久模式记录 + 工具原始文本（`gpuburn` 进度采样），摘要单独写入状态文件 `summary`。

| 工具 | 必需工具 | 命令 | 参数/默认值 | 输出与摘要 |
| :--- | :--- | :--- | :--- | :--- |
| `gpuburn` | `nvidia-smi`、`gpu_burn` | `gpu_burn [-d] [-tc] [<秒>]`，cwd = `gpu_burn` 所在目录 | 位置参数秒可选；`-d`、`-tc` 可单选/组合透传；省略时长时命令不带 `TIME`；不附加 `-m`/`-stts`/`-i`；`CUDA_VISIBLE_DEVICES` | 开头写任务头（工具说明+原始命令等）；`\r` 进度行按 0/25/50/75/100% 实时采样（每点一条原始进度行），非进度输出（启动信息、错误、Summary、结束时 `Tested/OK/FAULTY` 等）原样保留；退出码；可选统计日志中的 `GPU <n>: OK` 行数 |
| `nvbandwidth` | `nvidia-smi`、`nvbandwidth` | `nvbandwidth -p host_to_device_memcpy -p host_to_device_bidirectional_memcpy -p device_to_host_memcpy -p device_to_host_bidirectional_memcpy -p device_to_device_memcpy -p device_to_device_bidirectional_memcpy` | 无位置参数；`CUDA_VISIBLE_DEVICES`；只采集 H2D/D2H/D2D 三方向 22 个用例（CE/SM/TMA 全部保留），不传其它筛选/变体参数 | 开头写任务头；工具原始文本输出完整实时保留（工具默认文本格式，不做任何处理）；摘要从文本输出最小解析，按 `h2d`/`d2h`/`d2d` 分组；解析失败不影响状态 |
| `dcgm` | `nvidia-smi`、`dcgmi` | `dcgmi diag -r <级别>`（指定 GPU 时加 `-i <ids>`） | 位置参数级别 1-4，默认 4；`CUDA_VISIBLE_DEVICES` | 开头写任务头；工具原始文本输出完整实时保留（不传 `-j`，不做任何处理）；最小解析整体 Pass/Fail，解析失败不影响状态 |
| `nccl-test` | `nvidia-smi`、`all_reduce_perf` | `all_reduce_perf -b 256 -e 20G -f 2 -g <GPU数>`（其余参数全部沿用工具默认：`-n 20 -w 1 -c 1 -d float -o sum -a 1`，`-t 1`） | `-g` 取 `--gpu-ids` 个数或启动前探测到的可见 GPU 总数；固定 `-e 20G`，不自动降档；`CUDA_VISIBLE_DEVICES` | 开头写任务头；工具原始文本输出完整实时保留；解析 `Out of bounds values : 0 OK` 与 `Avg bus bandwidth` 写摘要 |
| `fieldiag` | `nvidia-smi`、`fieldiag.sh`（同目录 `partnerdiag`） | `./fieldiag.sh --level2 --no_bmc`，cwd = `fieldiag.sh` 所在包目录 | 无其它参数；不支持 `--gpu-ids` | 开头写任务头；工具原始文本输出完整实时保留；摘要可选解析输出中的 `PASS`/`FAIL`/`RETEST`，解析失败不影响状态 |

补充：

- GPU 工具统一存放在源码目录 `/opt/aisuan/tools/`，保留完整原始源码与构建产物，不使用任何软链接：
  - `gpu_burn`：`/opt/aisuan/tools/gpu-burn/gpu_burn`
  - `nvbandwidth`：`/opt/aisuan/tools/nvbandwidth/nvbandwidth`
  - `all_reduce_perf`：`/opt/aisuan/tools/nccl-tests/build/all_reduce_perf`
  - `fieldiag`：`/opt/aisuan/tools/fieldiag/629-24287-XXXX-FLD-40946/fieldiag.sh`
- `nvidia-smi`、`dcgmi` 由系统驱动/软件包管理，通过 PATH 查找（`/usr/bin`），不复制、不建软链。
- 工具路径解析顺序：`--config` 指定的配置（默认 `/etc/aisuan/config.json`）中的 `tools.<工具名>` → 上述固定路径 → `exec.LookPath(<工具名>)`。配置为只读 JSON，最小内容示例：`{"tools": {"gpu_burn": "/opt/aisuan/tools/gpu-burn/gpu_burn", "nvbandwidth": "/opt/aisuan/tools/nvbandwidth/nvbandwidth", "dcgmi": "/usr/bin/dcgmi", "all_reduce_perf": "/opt/aisuan/tools/nccl-tests/build/all_reduce_perf", "fieldiag": "/opt/aisuan/tools/fieldiag/629-24287-XXXX-FLD-40946/fieldiag.sh"}}`。显式 `--config` 文件不存在或格式错误报错；默认配置不存在则忽略。
- 必需工具缺失时 `gpu stress` 拒绝启动（退出 1），错误信息列出缺失工具名。
- `nvidia-smi` 是所有 GPU 压测的必需工具（持久模式开启/验证）；持久模式不自动关闭，任务结束后保持开启。
- 日志开头任务头为 aisuan 添加的纯文本说明（工具说明、原始命令、工作目录、开始时间等）；之后工具原始输出（除 `gpuburn` 进度采样外）原样保留，不包含 JSON 包装或过滤后的摘要；`task logs` 直接输出该日志文本。

### 工具版本、硬件适配与固定参数

- `gpu_burn`（wilicc/gpu-burn，CUDA 13.5 工具链构建）：适配器只透传 CLI 的 `-d`/`-tc` 与可选秒数，不固定附加 `-d -tc`，也不附加 `-m`/`-stts`/`-i`；`-stts` 保持默认 30 秒。日志按核心原则 7 进度采样。单一多架构 `compare.fatbin` 内置 native cubin `sm_89`、`sm_90`、`sm_100`、`sm_103`、`sm_120`，运行时由 CUDA 按当前 GPU 的 compute capability 自动匹配；不按架构分发多个可执行文件，也不向用户暴露架构选择。它按相对路径加载同目录的 `compare.fatbin`，因此适配器必须把子进程工作目录设为解析到的 `gpu_burn` 所在目录（当前 `/opt/aisuan/tools/gpu-burn`；`tools.gpu_burn` 指向其他目录时 cwd 随之改变，不硬编码默认目录）。二进制链接 `libcudart.so.13`，目标机需有 CUDA 13.5 兼容的驱动与运行时库；驱动/运行时过旧导致启动失败时按普通任务失败处理。
- `gpu_burn` 支持架构与代表 GPU 型号（唯一来源：gpuburn 适配器包中的 Go 常量表；`aisuan gpu stress gpuburn --help` 与预检失败错误信息由该表生成；重建 fatbin 增删架构时同步更新此表）：

  | 架构 | 代表 GPU 型号 |
  | :--- | :--- |
  | `sm_89`（Ada） | L4、L40、L40S、RTX 4090、RTX 6000 Ada |
  | `sm_90`（Hopper） | H100、H200、H800、GH200 |
  | `sm_100`（Blackwell） | B100、B200、GB200 |
  | `sm_103`（Blackwell Ultra） | B300、GB300（HGX B300、DGX GB300） |
  | `sm_120`（Blackwell） | RTX 5090、RTX 5080、RTX PRO 6000 Blackwell |

  不在支持范围：`sm_121`（DGX Spark / GB10）以及 `sm_89` 之前的架构（如 A100 `sm_80`、T4 `sm_75`）。
- `gpuburn` 启动前预检：对参与测试的 GPU 执行 `nvidia-smi [-i <ids>] --query-gpu=compute_cap --format=csv,noheader`，把 `major.minor` 映射为 `sm_<major><minor>`；全部 GPU 都在支持集合 `{sm_89, sm_90, sm_100, sm_103, sm_120}` 内才继续，否则预检失败（退出 1），错误信息列出当前架构与受支持的架构/代表型号。
- `nvbandwidth` 固定为 v1.0.0 单机版本（CUDA 13.5 构建，不使用多节点/IMEX 构建）。交付工程师只关注 H2D/D2H/D2D 三个方向，实际命令为 `nvbandwidth -p host_to_device_memcpy -p host_to_device_bidirectional_memcpy -p device_to_host_memcpy -p device_to_host_bidirectional_memcpy -p device_to_device_memcpy -p device_to_device_bidirectional_memcpy`（不传 `--format` 等其它参数，保持工具默认文本输出），运行三方向共 22 个用例：H2D 5（`host_to_device_memcpy_{ce,sm,tma}`、`host_to_device_bidirectional_memcpy_{ce,sm}`）、D2H 5（`device_to_host_memcpy_{ce,sm,tma}`、`device_to_host_bidirectional_memcpy_{ce,sm}`）、D2D 12（`device_to_device_memcpy_{read,write}_{ce,sm,tma}`、`device_to_device_bidirectional_memcpy_{read,write}_{ce,sm,tma}`）。保留 CE（memcpy API / Copy Engine）、SM（kernel copy）、TMA（Hopper 及以后的 TMA 路径）三种搬运方式，不在摘要中合并；不传 `-t`、`-b`、`-i`、`--force-le-variant` 等其它筛选/变体参数。TMA 用例要求 compute capability ≥ 9.0，更老架构会自动 `Waived`；单卡或无可测试对端时相关用例也会标为 `Waived`（退出码 0，不算失败）。完整原始文本输出保留在 `run.log`；摘要按 `h2d`/`d2h`/`d2d` 分组，以用例名为 key，保留各引擎输出与 H2D/D2H 的 `min/avg/max/min_gpu`、D2D 排除对角线后的 `min/avg/max/min_pair`；`Waived` 或无数据用例只记录状态；文本解析失败时摘要可省略，不影响任务状态。运行时打印的 CUDA Runtime/Driver 版本保留在日志中便于审计。
- `nccl-test` 固定使用 `nccl-tests` 的 `MPI=0` 单进程构建（不依赖 MPI，不使用 `mpirun`）；`-g N` 是单进程使用的 GPU 数，`-t` 保持默认 1。实际命令固定为 `all_reduce_perf -b 256 -e 20G -f 2 -g <GPU数>`，其余参数全部沿用工具默认（`-n 20 -w 1 -c 1 -d float -o sum -a 1`，不显式传）：从 256 B 开始逐倍扫描；`-e 20G` 是缓冲区分配上限（实际最大测试尺寸因翻倍为 16 GiB；约需每卡 60 GiB 缓冲：收/发/校验各 20 GiB），不按显存自动降档。`-g` 自动探测：指定 `--gpu-ids` 时取个数，否则用 `nvidia-smi --query-gpu=index --format=csv,noheader` 数可见 GPU，探测失败或为 0 视为预检失败，保证与实际参与 GPU 数一致。本机 RTX 5060 Ti（16 GiB）不实际运行 20G 档，仅做命令构造/解析与假 `nvidia-smi` 的 `-g` 测试；大显存目标卡（H200/B300 等）直接运行。摘要解析 `Out of bounds values : 0 OK` 与 `Avg bus bandwidth`。
- `fieldiag` 使用 NVIDIA Hopper HGX 8-GPU Field Diagnostics 包 `629-24287-XXXX-FLD-40946`（Field Diag Version 24.03.1-25-40946，包内主要入口 `fieldiag.sh`、`partnerdiag`）：固定执行 `./fieldiag.sh --level2 --no_bmc`；本包仅支持 Hopper HGX 8-GPU（HGX H100/H200/H800/H20），不支持 B200/B300 或 RTX 5060 Ti 等非 HGX 8-GPU 平台。工作目录必须为 `fieldiag.sh` 所在包目录（脚本通过 `$PWD/partnerdiag` 调用并在当前目录解包/生成日志）。启动前预检：`fieldiag.sh` 与同目录 `partnerdiag` 必须存在且可执行（当前安装缺少执行位时提示先执行 `chmod +x fieldiag.sh partnerdiag`）；全部可见 GPU 的 compute capability 必须为 `sm_90` 且数量为 8，否则预检失败退出 1。工具原始 stdout/stderr 完整实时写入 `run.log`；工具自身生成的 `logs_<timestamp>.tgz` 属于工具产物，不自动纳入 `run.log`。

## 错误处理与边界

- systemd 不可用 / `systemd-run` 失败：启动报错退出 1，不留下 `running` 僵尸任务（清理刚写入的状态文件；证据目录可保留）。
- 非 root 执行：`nvidia-smi -pm 1` 等失败，任务失败并在日志/`error` 中体现，不自动提权。
- 任务 ID 不存在：`task` 命令返回错误 1；已知任务但日志文件不存在时按「文件与目录自动创建」创建空文件后正常返回。
- 状态文件损坏：视为错误报告，不猜测修复。
- 并发启动：以 `.lock` 串行化「检查 + 创建」，保证只有一个成功；状态目录与锁文件的不存在由创建逻辑幂等处理。
- 目录/文件创建失败（权限不足、只读文件系统等）：返回明确错误并退出 1。
- 跟随日志的本地进程退出/SSH 断开不影响 systemd 任务；重连后用 `task logs -f <id>` 继续查看。

## 测试与验收

- 单元测试（不依赖真实 systemd/GPU）：
  - 任务存储：状态读写、原子替换、目录/锁文件/状态文件/日志自动创建、锁冲突、终态保护、取消/超时/中断迁移；
  - 适配器：5 个工具的命令构造（含 `--gpu-ids`、gpuburn 可选 `-d`/`-tc` 与秒数透传、省略时长、两者组合、dcgm level、nccl 固定 `-e 20G` 与 `-g` 自动探测、nvbandwidth 三方向文本命令与方向摘要解析、fieldiag 固定命令与不支持的 `--gpu-ids` 报错、dcgmi 不传 `-j`）与输出解析（真实样例 fixture：nvbandwidth 文本、dcgm 文本、nccl/gpuburn/fieldiag 文本）；gpuburn 架构预检（compute_cap 映射、不支持架构报错、支持型号表输出）、nccl `-g` 探测用假 `nvidia-smi` 输出测试，以及 fieldiag 平台/执行权限预检；
  - 日志：验证任务头包含工具说明与原始命令；验证除 gpuburn 外原始 stdout/stderr 完整、不丢行、不截断、不做 JSON 包装；验证 gpuburn 的 `\r` 进度流按 0/25/50/75/100% 采样（每点一条、非进度输出保留、提前退出不伪造、正常结束补齐 100% 点）；验证工具运行中即可读到已写出的内容（实时 flush）、`task logs` 原文输出及 `-f/--follow` 跟随；验证状态/证据目录、`.lock`、状态文件、`run.log` 缺失时自动创建；
  - 生命周期：注入假的命令执行器/systemd 控制接口，覆盖启动→完成、失败、超时、取消、unit 消失→interrupted、不自动重跑；
  - CLI：`gpu stress`（默认跟随、`--detach`、`--json`）/`task` 文本与 `--json` 输出、退出码、`--mock` 报错、`--config` 工具路径覆盖（含 gpuburn 与 fieldiag 的 cwd 跟随配置路径）。
- 真实验收（本机 systemd + GPU）：`gpu stress dcgm 1`（或 gpuburn）默认实时输出日志；SSH 断开后任务继续；`task show/logs/list` 可查；`task cancel` 生效；运行中再次 `gpu stress` 被锁拒绝；日志包含任务头与 `nvidia-smi -pm 1` 记录；杀 worker/unit 后查询标为 `interrupted`；`task logs -f` 可实时跟随。
  - 本机 RTX 5060 Ti（`sm_120`，16 GiB 显存）：`gpuburn` 验证 `-d`/`-tc`/秒数透传、省略时长以及 0/25/50/75/100% 进度采样日志；`nvbandwidth` 三方向用例中 D2D 相关用例因无对端 GPU 应为 `Waived`、退出码 0；`nccl-test` 固定 `-e 20G` 不实际运行（仅命令构造/解析与假 `nvidia-smi` 的 `-g` 测试）；`fieldiag` 当前包仅支持 Hopper HGX 8-GPU，本机会被预检拒绝，只做命令构造/平台预检测试。
- `go test ./...`、`go vet ./...`、`go build ./...` 全绿。
- 同步更新 `AISUAN_项目开发说明书.md` 的命令树/示例/退出码表（更新为 `aisuan gpu stress ...` 的 5 个工具命令、`task logs -f`、实时日志与 gpuburn 进度采样行为）。不修改既有采集与查询行为。
