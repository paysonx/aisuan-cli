# GPU 压测任务框架与工具适配设计

日期：2026-12-19
状态：待确认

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

采用「统一任务框架 + 每工具一个适配器」（用户已确认）：框架只负责任务生命周期、systemd、锁、状态文件与日志；适配器只负责必需工具、参数校验、命令构造和最小结果解析。不采用固定组合流程，也不把所有工具塞进独立脚本。

## 核心原则

1. 后台任务由 systemd 托管（transient unit，`aisuan-task-<uuid>`），CLI 启动后立即返回任务号。
2. 任务状态以 `/var/lib/aisuan/state/task-<id>.json` 为唯一事实，不使用内存状态；状态文件以临时文件 + rename 原子替换。
3. 同一机器同一时间只允许一个运行中的压测任务，冲突时拒绝启动并提示当前任务。
4. 重启或异常退出后，若状态文件为 `running` 但 systemd 中已无对应 unit，标为 `interrupted`，绝不自动重跑。
5. 每次 GPU 压测在运行工具前自动执行 `nvidia-smi` 开启持久模式，并验证/记录到任务日志。
6. 工具运行日志 `run.log` 保存完整的工具原始输出：stdout 与 stderr 原文实时追加到同一日志，不裁剪、不重编码、不做 JSON 结构包装；工具输出本身是文本就原样保留。为满足此要求，`nvbandwidth` 使用 `--format text`、`dcgmi` 不传 `-j`，其余工具保持原生文本输出。任务头、持久模式记录与工具原始输出均为纯文本。
7. 状态文件、证据/日志目录与互斥锁文件都必须保证可存在：路径不存在时自动创建（见「文件与目录自动创建」），创建失败明确报错。

## CLI 命令

```
aisuan gpu stress gpuburn [压测时长(分钟)] [--mem-percent N]
aisuan gpu stress nvbandwidth
aisuan gpu stress dcgm [级别 1-4]
aisuan gpu stress nccl-test
aisuan gpu stress fieldiag [模式] [--no-bmc] [--skip-os-check] [--fail-on-first-error]
aisuan task list
aisuan task show <id>
aisuan task logs <id>
aisuan task cancel <id>
```

公共 flag（定义在 `gpu stress` 层）：

- `--gpu-ids 0,1`：限制使用的 GPU，写入任务参数；执行时设置 `CUDA_VISIBLE_DEVICES`（`dcgm` 另外通过 `-i` 限制到对应 GPU；持久模式开启与验证也只针对这些 GPU；未指定时作用于全部 GPU）。`fieldiag` 为整机 HGX 8-GPU 级诊断，暂不支持 `--gpu-ids`，传入时参数错误退出 1。
- `--timeout N`：任务超时上限（分钟，可选）。到时 worker 终止整个进程组并把任务标为 `timeout`。
- 现有全局 flag 继续可用：`--json`、`--config`；`--mock` 对 `gpu stress`/`task` 报错。

约束：

- `gpuburn` 的位置参数单位为分钟，默认 30；内部换算为秒传给 `gpu_burn`。适配器固定传 `-d -tc`（`-d` 使用 doubles、`-tc` 尝试 Tensor cores），`--mem-percent` 取值范围 1-100，缺省不传 `-m`（使用 gpu_burn 默认 90%），传入时增加 `-m N%`。实际工具命令为 `gpu_burn -d -tc [-m N%] <秒>`。`-stts` 保持工具默认 30 秒，不额外处理。执行时工作目录取解析到的 `gpu_burn` 可执行文件所在目录（默认 `/opt/aisuan/tools/gpu-burn`；配置改路径时随之改变，不写死）。启动前自动做显卡架构预检（见「工具版本、硬件适配与固定参数」）。
- `dcgm` 的位置参数为级别 1-4，默认 4（正式流程按 Level 4）；实际工具命令为 `dcgmi diag -r <级别>`（指定 GPU 时加 `-i <ids>`），不传 `-j`。
- `nccl-test` 使用无 MPI 单进程版本（`MPI=0` 编译，不使用 `mpirun`）的 `all_reduce_perf`；命令固定为 `-b 256 -e <档位> -f 2 -g <GPU数>`，其余参数全部沿用工具默认（`-n 20 -w 1 -c 1 -d float -o sum -a 1`，`-t 1`）；`-g` 为参与 GPU 数：指定 `--gpu-ids` 时取个数，否则启动前用 `nvidia-smi` 探测可见 GPU 数（探测失败或为 0 视为预检失败）。档位见「工具版本、硬件适配与固定参数」。
- `fieldiag` 的位置参数 `模式` 可选，取值 `sit`、`level1`、`level2`、`ist`、`gpufielddiag`，分别映射到 `--sit`、`--level1`、`--level2`、`--ist`、`--gpufielddiag`；不写模式则不传模式参数，按工具默认执行全部测试 + GPU Field Diag（Level 2 + GPU Field Diag）。`--no-bmc`、`--skip-os-check`、`--fail-on-first-error` 分别映射到 `--no_bmc`、`--skip_os_check`、`--fail_on_first_error`。执行 `fieldiag.sh` 时工作目录取其所在包目录；当前包路径与平台限制见「工具版本、硬件适配与固定参数」。
- 任何 `gpu stress ...` 都是「创建任务并返回」，不在前台等待；返回文本/JSON 包含任务 ID、日志路径和查看/取消命令。

`task` 命令：

- `task list`：按开始时间倒序列出任务（ID、类型、状态、开始/结束时间、退出码）。`--json` 返回 `{"tasks": [...]}`。
- `task show <id>`：显示单个任务详情（参数、状态、退出码、命令、日志路径、摘要）；`--json` 返回任务对象。
- `task logs <id>`：输出任务日志 `run.log` 的完整原文；`--json` 时把完整日志内容作为响应的 `content` 字段返回（不改动日志文件本身）。
- `task cancel <id>`：仅 `running` 状态可取消；停止 systemd unit 并把状态置为 `canceled`，否则返回错误。
- `<id>` 接受 `task-<uuid>` 或去掉 `task-` 前缀的 `<uuid>`。

退出码沿用说明书约定：`gpu stress` 成功 0，参数错误/预检失败/工具缺失/锁冲突/启动失败为 1；`task list/show/logs` 成功 0、错误 1；`task cancel` 不可取消为 1。`task`/`gpu stress` 与查询命令的「工具缺失返回 2」不同，统一返回 1。

## 任务模型与文件布局

```
/var/lib/aisuan/
├── state/
│   ├── .lock                     # flock 互斥锁，串行化状态变更与启动仲裁
│   └── task-<uuid>.json          # 任务状态文件
└── evidence/
    └── task-<uuid>/
        └── run.log               # 任务日志（持久模式记录 + 工具完整原始输出）
```

### 文件与目录自动创建

- 访问状态的命令在操作前确保 `/var/lib/aisuan/state`、`/var/lib/aisuan/evidence` 存在（`MkdirAll`，目录权限 0755）；不存在则创建。
- `.lock` 以 `O_CREATE|O_RDWR`（0600）打开后执行 `flock`；文件不存在则创建，多个进程同时创建同一路径时按幂等处理。
- 任务开始时创建 `/var/lib/aisuan/evidence/task-<uuid>`（0755）；状态文件写入前先创建其父目录，再以同目录临时文件 + rename 原子替换。
- worker 以 `O_CREATE|O_APPEND`（0644）打开/创建 `run.log`，任务头、持久模式记录和工具原始输出全部以纯文本追加写入。
- `task list` 在状态目录不存在时先创建空目录再列出（返回空列表）；`task show`/`task logs` 对已知任务确保证据目录与日志文件存在，`run.log` 缺失时创建空文件；任务 ID 不存在仍报错退出 1。
- 任一创建/打开失败（例如非 root 权限不足）返回明确错误并退出 1，不自动提权，不留下半写入状态。

任务 JSON：

```json
{
  "id": "task-<uuid>",
  "type": "gpuburn",
  "params": {"duration_min": 30, "gpu_ids": [0], "mem_percent": 85, "timeout_min": 0},
  "status": "running",
  "started_at": "RFC3339",
  "finished_at": null,
  "exit_code": null,
  "tool": "/opt/aisuan/tools/gpu-burn/gpu_burn",
  "tool_version": "",
  "command": ["/opt/aisuan/tools/gpu-burn/gpu_burn", "-d", "-tc", "1800"],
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
  7. 启动失败则清理刚写入的状态文件并报错；成功则释放锁并输出任务信息。
- worker（`aisuan task __worker <id>`，隐藏命令）流程：
  1. 读取状态文件；若状态已是终态（例如已被取消）则直接退出；
  2. 确保证据目录存在，以创建/追加方式打开 `run.log`，写入任务头（id、工具、命令、开始时间）；
  3. 自动开启 GPU 持久模式：有 `--gpu-ids` 时执行 `nvidia-smi -i <ids> -pm 1`，否则执行 `nvidia-smi -pm 1`；把命令、输出、退出码写入日志；再执行对应的 `nvidia-smi [ -i <ids> ] --query-gpu=persistence_mode --format=csv,noheader` 验证并记录结果；若开启失败或仍有 GPU 未处于 Enabled，任务失败并写 `error`；
  4. 执行适配器命令（工具原始 stdout/stderr 完整实时追加到日志，设置 `CUDA_VISIBLE_DEVICES` 等环境）；支持 `--timeout`：超时则终止整个进程组，状态 `timeout`；
  5. 退出后按退出码映射 0→`completed`，非 0→`failed`；调用适配器最小解析写 `summary`（解析失败不影响由退出码决定的终态与完整日志）；
  6. 获取 `.lock`，重新读取状态：仅当仍为 `running` 时写入终态、`finished_at`、`exit_code`，避免覆盖取消结果。
- `task cancel`：确保 `.lock` 存在并获取；核对并加载任务；仅 `running` 可取消，执行 `systemctl stop <unit>`（停止整个 cgroup，worker 与压测子进程一起结束）；状态置 `canceled`、写 `finished_at`；释放锁。不可取消返回 1。
- 中断识别：任何 `task` 查询/取消、`gpu stress` 启动在读到 `running` 任务时，若其 systemd unit 不存在或不活跃（节点重启、异常退出），把状态改为 `interrupted` 并写 `finished_at` 与 `error`，绝不自动重跑。状态迁移复用 `internal/contract` 的合法路径（`running → interrupted` 等）。

## 工具适配器

适配器负责：名称、必需工具、参数校验、构造执行命令/环境、可选的最小输出解析。框架不关心具体工具差异。`run.log` 只记录完整原始文本，摘要单独写入状态文件 `summary`。

| 工具 | 必需工具 | 命令 | 参数/默认值 | 输出与摘要 |
| :--- | :--- | :--- | :--- | :--- |
| `gpuburn` | `nvidia-smi`、`gpu_burn` | `gpu_burn -d -tc [-m N%] <秒>`，cwd = `gpu_burn` 所在目录 | 位置参数分钟，默认 30；`--mem-percent` 1-100 可选；`CUDA_VISIBLE_DEVICES` | 完整原始文本日志；退出码；可选统计日志中的 `GPU <n>: OK` 行数 |
| `nvbandwidth` | `nvidia-smi`、`nvbandwidth` | `nvbandwidth --format text -p host_to_device_memcpy -p host_to_device_bidirectional_memcpy -p device_to_host_memcpy -p device_to_host_bidirectional_memcpy -p device_to_device_memcpy -p device_to_device_bidirectional_memcpy` | 无位置参数；`CUDA_VISIBLE_DEVICES`；只采集 H2D/D2H/D2D 三方向 22 个用例（CE/SM/TMA 全部保留），不传其它筛选/变体参数 | 完整原始文本日志（默认文本格式输出）；摘要从文本输出最小解析，按 `h2d`/`d2h`/`d2d` 分组；解析失败不影响状态 |
| `dcgm` | `nvidia-smi`、`dcgmi` | `dcgmi diag -r <级别>`（指定 GPU 时加 `-i <ids>`） | 位置参数级别 1-4，默认 4；`CUDA_VISIBLE_DEVICES` | 完整原始文本日志（不传 `-j`）；最小解析整体 Pass/Fail，解析失败不影响状态 |
| `nccl-test` | `nvidia-smi`、`all_reduce_perf` | `all_reduce_perf -b 256 -e <档位> -f 2 -g <GPU数>`（其余参数全部沿用工具默认：`-n 20 -w 1 -c 1 -d float -o sum -a 1`，`-t 1`） | 档位：每卡总显存 ≥ 68 GiB 用 `-e 20G`（H200/B300 等大显存卡统一 20G），≥ 32 GiB 用 `-e 8G`，否则 `-e 1G`；`-g` 取 `--gpu-ids` 个数或启动前探测到的可见 GPU 总数；`CUDA_VISIBLE_DEVICES` | 完整原始文本日志；解析 `Out of bounds values : 0 OK` 与 `Avg bus bandwidth` 写摘要 |
| `fieldiag` | `nvidia-smi`、`fieldiag.sh`（同目录 `partnerdiag`） | `./fieldiag.sh [模式参数] [选项]`，cwd = `fieldiag.sh` 所在包目录 | 位置参数模式可选：`sit`→`--sit`、`level1`→`--level1`、`level2`→`--level2`、`ist`→`--ist`、`gpufielddiag`→`--gpufielddiag`，默认不传模式（工具默认全部测试 + GPU Field Diag）；可选 `--no-bmc`→`--no_bmc`、`--skip-os-check`→`--skip_os_check`、`--fail-on-first-error`→`--fail_on_first_error`；不支持 `--gpu-ids` | 完整原始文本日志；摘要可选解析输出中的 `PASS`/`FAIL`/`RETEST`，解析失败不影响状态 |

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
- `run.log` 不包含适配器构造的 JSON 包装或过滤后的摘要；工具输出原样保留，`task logs` 直接输出该原始文本。

### 工具版本、硬件适配与固定参数

- `gpu_burn`（wilicc/gpu-burn，CUDA 13.5 工具链构建）：适配器固定传入 `-d -tc`；`-stts` 保持默认 30 秒。单一多架构 `compare.fatbin` 内置 native cubin `sm_89`、`sm_90`、`sm_100`、`sm_103`、`sm_120`，运行时由 CUDA 按当前 GPU 的 compute capability 自动匹配；不按架构分发多个可执行文件，也不向用户暴露架构选择。它按相对路径加载同目录的 `compare.fatbin`，因此适配器必须把子进程工作目录设为解析到的 `gpu_burn` 所在目录（默认 `/opt/aisuan/tools/gpu-burn`；`tools.gpu_burn` 指向其他目录时 cwd 随之改变，不硬编码默认目录）。二进制链接 `libcudart.so.13`，目标机需有 CUDA 13.5 兼容的驱动与运行时库；驱动/运行时过旧导致启动失败时按普通任务失败处理。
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
- `nvbandwidth` 固定为 v1.0.0 单机版本（CUDA 13.5 构建，不使用多节点/IMEX 构建）。交付工程师只关注 H2D/D2H/D2D 三个方向，默认命令为 `nvbandwidth --format text -p host_to_device_memcpy -p host_to_device_bidirectional_memcpy -p device_to_host_memcpy -p device_to_host_bidirectional_memcpy -p device_to_device_memcpy -p device_to_device_bidirectional_memcpy`（使用默认文本输出，不传 `--format json`），运行三方向共 22 个用例：H2D 5（`host_to_device_memcpy_{ce,sm,tma}`、`host_to_device_bidirectional_memcpy_{ce,sm}`）、D2H 5（`device_to_host_memcpy_{ce,sm,tma}`、`device_to_host_bidirectional_memcpy_{ce,sm}`）、D2D 12（`device_to_device_memcpy_{read,write}_{ce,sm,tma}`、`device_to_device_bidirectional_memcpy_{read,write}_{ce,sm,tma}`）。保留 CE（memcpy API / Copy Engine）、SM（kernel copy）、TMA（Hopper 及以后的 TMA 路径）三种搬运方式，不在摘要中合并；不传 `-t`、`-b`、`-i`、`--force-le-variant` 等其它筛选/变体参数。TMA 用例要求 compute capability ≥ 9.0，更老架构会自动 `Waived`；单卡或无可测试对端时相关用例也会标为 `Waived`（退出码 0，不算失败）。完整原始文本输出保留在 `run.log`；摘要按 `h2d`/`d2h`/`d2d` 分组，以用例名为 key，保留各引擎输出与 H2D/D2H 的 `min/avg/max/min_gpu`、D2D 排除对角线后的 `min/avg/max/min_pair`；`Waived` 或无数据用例只记录状态；文本解析失败时摘要可省略，不影响任务状态。运行时打印的 CUDA Runtime/Driver 版本保留在日志中便于审计。
- `nccl-test` 固定使用 `nccl-tests` 的 `MPI=0` 单进程构建（不依赖 MPI，不使用 `mpirun`）；`-g N` 是单进程使用的 GPU 数，`-t` 保持默认 1。参数固定为 `-b 256 -e <档位> -f 2 -g <GPU数>`，其余参数全部沿用工具默认（`-n 20 -w 1 -c 1 -d float -o sum -a 1`，不显式传）：从 256 B 开始逐倍扫描到最大档位（`-e 20G` 因再翻倍为 32 GiB 超过上限，实际最大测试档位为 16 GiB；`20G` 同时是缓冲区分配大小），20 次计时迭代、1 次预热、1 次正确性检查、float 求和、报告各 rank 平均值。档位：所选 GPU 每卡总显存（取 `nvidia-smi --query-gpu=memory.total --format=csv,noheader,nounits`，指定 `--gpu-ids` 时只查这些 GPU）≥ 68 GiB 用 `-e 20G`（H200 141GB、B300 288GB 等大显存卡统一 20G；约需每卡 60 GiB 缓冲：收/发/校验各 20 GiB），≥ 32 GiB 用 `-e 8G`，否则用 `-e 1G` 低显存档；实际档位写入任务 `command`/日志。`-g` 自动探测：指定 `--gpu-ids` 时取个数，否则用 `nvidia-smi --query-gpu=index --format=csv,noheader` 数可见 GPU，探测失败或为 0 视为预检失败，保证与实际参与 GPU 数一致。摘要解析 `Out of bounds values : 0 OK` 与 `Avg bus bandwidth`。
- `fieldiag` 使用 NVIDIA Hopper HGX 8-GPU Field Diagnostics 包 `629-24287-XXXX-FLD-40946`（Field Diag Version 24.03.1-25-40946，包内主要入口 `fieldiag.sh`、`partnerdiag`）：本包仅支持 Hopper HGX 8-GPU（HGX H100/H200/H800/H20），不支持 B200/B300 或 RTX 5060 Ti 等非 HGX 8-GPU 平台。工作目录必须为 `fieldiag.sh` 所在包目录（脚本通过 `$PWD/partnerdiag` 调用并在当前目录解包/生成日志）。启动前预检：`fieldiag.sh` 与同目录 `partnerdiag` 必须存在且可执行（当前安装缺少执行位时提示先执行 `chmod +x fieldiag.sh partnerdiag`）；全部可见 GPU 的 compute capability 必须为 `sm_90` 且数量为 8，否则预检失败退出 1。模式与选项按适配器表映射；不传模式时运行工具默认的全部测试 + GPU Field Diag。工具原始 stdout/stderr 完整写入 `run.log`；工具自身生成的 `logs_<timestamp>.tgz` 属于工具产物，不自动纳入 `run.log`。

## 错误处理与边界

- systemd 不可用 / `systemd-run` 失败：启动报错退出 1，不留下 `running` 僵尸任务（清理刚写入的状态文件；证据目录可保留）。
- 非 root 执行：`nvidia-smi -pm 1` 等失败，任务失败并在日志/`error` 中体现，不自动提权。
- 任务 ID 不存在：`task` 命令返回错误 1；已知任务但日志文件不存在时按「文件与目录自动创建」创建空文件后正常返回。
- 状态文件损坏：视为错误报告，不猜测修复。
- 并发启动：以 `.lock` 串行化「检查 + 创建」，保证只有一个成功；状态目录与锁文件的不存在由创建逻辑幂等处理。
- 目录/文件创建失败（权限不足、只读文件系统等）：返回明确错误并退出 1。

## 测试与验收

- 单元测试（不依赖真实 systemd/GPU）：
  - 任务存储：状态读写、原子替换、目录/锁文件/状态文件/日志自动创建、锁冲突、终态保护、取消/超时/中断迁移；
  - 适配器：5 个工具的命令构造（含 `--gpu-ids`、`--mem-percent`、gpuburn 默认 `-d -tc`、dcgm level、nccl 显存档位（20G/8G/1G）与 `-g` 自动探测、nvbandwidth 三方向文本命令与方向摘要解析、fieldiag 模式/选项映射与默认命令、不支持的 `--gpu-ids` 报错、dcgmi 不传 `-j`）与输出解析（真实样例 fixture：nvbandwidth 文本、dcgm 文本、nccl/gpuburn/fieldiag 文本）；gpuburn 架构预检（compute_cap 映射、不支持架构报错、支持型号表输出）、nccl 显存档位/GPU 数探测用假 `nvidia-smi` 输出测试，以及 fieldiag 平台/执行权限预检；
  - 日志：验证 `run.log` 完整保留工具 stdout/stderr 原始文本（不丢行、不 JSON 包装、不截断），`task logs` 返回原文；验证状态/证据目录、`.lock`、状态文件、`run.log` 缺失时自动创建；
  - 生命周期：注入假的命令执行器/systemd 控制接口，覆盖启动→完成、失败、超时、取消、unit 消失→interrupted、不自动重跑；
  - CLI：`gpu stress`/`task` 文本与 `--json` 输出、退出码、`--mock` 报错、`--config` 工具路径覆盖（含 gpuburn 与 fieldiag 的 cwd 跟随配置路径）。
- 真实验收（本机 systemd + GPU）：`gpu stress dcgm 1`（或 gpuburn）启动后立即返回；SSH 断开后任务继续；`task show/logs/list` 可查；`task cancel` 生效；运行中再次 `gpu stress` 被锁拒绝；日志包含 `nvidia-smi -pm 1` 记录；杀 worker/unit 后查询标为 `interrupted`。本机 RTX 5060 Ti（`sm_120`，16 GiB 显存）上 `nccl-test` 按显存档位自动使用 `-e 1G`；`nvbandwidth` 三方向用例中 D2D 相关用例因无对端 GPU 应为 `Waived`、退出码 0；`gpuburn` 应通过 `sm_120` 预检；`fieldiag` 当前包仅支持 Hopper HGX 8-GPU，本机会被预检拒绝，只做命令构造/平台预检测试。
- `go test ./...`、`go vet ./...`、`go build ./...` 全绿。
- 同步更新 `AISUAN_项目开发说明书.md` 的命令树/示例/退出码表（把 `stress gpu --gpuburn N` 更新为 `aisuan gpu stress <工具>` 形式，并补充 5 个工具与 `task` 命令）。不修改既有采集与查询行为。
