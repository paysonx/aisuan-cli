# AISUAN TUI 验收报告

- 验收日期：2026-12-24（Asia/Shanghai）
- 被测对象：AISUAN TUI 五入口改造，worktree `/root/cli-aisuan/.worktrees/tui-five-entry`，HEAD `3441fd9`
- 验收方式：在隔离数据副本上运行真实 `aisuan tui`，用浏览器终端（ttyd + Playwright Chromium）执行真实键盘操作并录屏；同步留存 36 张关键界面截图、只读性哈希证据与复现脚本
- 结论：**通过，未发现 TUI 功能或只读性缺陷**。系统信息中 BMC 失败、RAID/PSU 缺失与主机实际硬件/工具状态一致，页面均给出明确提示且无崩溃；NVLink 不可用提示亦为正常降级。

> 修复复验：首轮验收（HEAD `11bc09b`）后发现系统信息硬件结果页表头在宽表中被截断（用户于 2026-12-24 提交截图）；`3441fd9` 将 `clipLine` 改为 ANSI/显示宽度感知截断并补充回归测试。随后重新录制了全部视频与截图、重做了只读快照，本报告内容对应修复后版本。

## 1. 验收环境

| 项目 | 值 |
| --- | --- |
| 主机 | `aisuan`，Ubuntu 24.04.5 LTS |
| CPU | AMD Ryzen 9 9950X3D 16 核 / 32 线程，AM5 |
| 内存 | 96 GB，2 条 DIMM |
| GPU | NVIDIA GeForce RTX 5060 Ti 16GB（16311 MiB） |
| 磁盘 | 2× 238.5 GB SATA SSD、ZHITAI 3.7 TB NVMe、Lexar 931.5 GB NVMe |
| 数据 | `/var/lib/aisuan` 的副本 `/tmp/aisuan-tui-video/root`：run `001` 六分区已完成（6/6）；5 个已完成压测任务；含 collect-1/collect-2、stress-plan、report.pdf、config-sheet、evidence-package 与 raw 证据 |
| 录屏栈 | ttyd 1.7.4、Playwright 1.65.3（Chromium headless）、ffmpeg 6.1.1；录制视口 1440×900 |
| 系统查询工具 | `nvidia-smi`、`lspci`、`lsblk`、`ip`、`ethtool`、`dmidecode`、`smartctl`、`ipmitool` 可用；`ipmitool` 因主机无 `/dev/ipmi0` 失败属于环境事实 |
| 未安装/未启用 | `gpu_burn`、`dcgm`、`nvbandwidth`、`stress-ng`、`storcli` 不在本机；本机 GPU 不支持 NVLink；无 RAID 卡；无 PSU 传感器 |

### 隔离方式

验收 TUI 始终以 `--root /tmp/aisuan-tui-video/root` 启动，从未把真实 `/var/lib/aisuan` 作为 TUI 数据根目录：

```bash
cp -a /var/lib/aisuan /tmp/aisuan-tui-video/root
aisuan tui --root /tmp/aisuan-tui-video/root --machine aisuan --run 001
```

> 说明：验收期间观察到真实 `/var/lib/aisuan` 的 Z6 报告产物在 10:46:20 被其他并发操作更新（当时录制用 ttyd 没有 TUI 连接）。该情况在 `evidence/readonly-check.txt` 中如实记录，且不影响隔离副本的只读性验证；详见第 5 节。

## 2. 交付物

| 路径 | 内容 |
| --- | --- |
| `videos/` | 3 个 H.264 MP4 验收视频（1440×900，25 fps，可通用播放器播放），时长合计约 2 分 33 秒 |
| `captures/` | 36 张 1440×900 PNG 关键界面截图 |
| `scripts/record_tui.py` | Playwright 录制脚本：真实键盘事件驱动 ttyd 中的 TUI，并逐场景截图 |
| `scripts/ttyd-wrapper.sh` | ttyd 运行包装：传入隔离 root，按 q 后打印 `aisuan tui 已退出，退出码 0` 并保持终端 30 秒，以便录到退出画面 |
| `scripts/make_videos.sh` | 将原始 VP9 webm 转成 H.264 MP4 |
| `evidence/readonly-check.txt` | 只读性检查结果：隔离 root 验收前后 sha256 与元数据完全一致 |
| `evidence/root-before.*`、`root-after.*` | 隔离副本验收前/后的文件清单、mtime 与 sha256（96 个文件） |
| `evidence/host-root-before.*`、`host-root-after.*` | 真实 `/var/lib/aisuan` 验收前/后的现场快照（记录到外部并发更新） |

### 验收视频

| 视频 | 时长 | 内容 |
| --- | --- | --- |
| `videos/01-main-delivery-system.mp4` | 36.80 s | 五入口主菜单 → 交付流程六分区 → 系统信息 → CPU → GPU 子菜单 → GPU 基础信息 → NVLink → 逐级 Esc 返回主菜单 |
| `videos/02-history-tools-exit.mp4` | 46.32 s | 历史日志 → 历史运行列表/run 001 详情/产物清单 → 压测任务列表/任务详情/run.log 查看器 → Esc 返回 → 测试工具 → GPU Burn 表单编辑与非法输入校验 → Esc 返回主菜单 → `q` 退出（退出码 0） |
| `videos/03-hardware-sweep.mp4` | 69.60 s | 系统信息九类硬件逐项巡检（GPU 含五个子页）→ Esc 返回主菜单 |

原始 VP9 webm 在录制时位于 `/tmp/aisuan-tui-video/raw/`，MP4 为最终交付格式；源 webm 未纳入仓库交付物，可用 `scripts/record_tui.py` 重新生成。

### 截图索引（`captures/`，共 36 张）

通用命名与主菜单一致，按验收视频叙事顺序可定位：

- 视频 01：`01-main-menu.png`、`02-delivery-flow.png`、`03-system-menu.png`、`04-cpu-info.png`、`05-gpu-selected.png`、`06-gpu-submenu.png`、`07-gpu-basic.png`、`08-gpu-nvlink.png`、`09-main-returned.png`
- 视频 02：`10-history-menu.png`、`11-runs-list.png`、`12-run-detail.png`、`13-run-detail-artifacts.png`、`14-tasks-list.png`、`15-task-detail.png`、`16-task-log.png`、`17-task-log-top.png`、`18-tools-menu.png`、`19-gpuburn-form.png`、`20-validation-error.png`、`21-after-quit.png`
- 视频 03：`22-gpu-submenu.png`、`23-gpu-basic.png`、`23-gpu-nvlink.png`、`23-gpu-topology.png`、`23-gpu-p2p.png`、`23-gpu-ecc.png`、`24-hardware-bmc.png`、`24-hardware-cpu.png`、`24-hardware-disk.png`、`24-hardware-memory.png`、`24-hardware-network.png`、`24-hardware-oem.png`、`24-hardware-psu.png`、`24-hardware-raid.png`、`25-after-hardware-sweep.png`

## 3. 逐场景验收结果

### 3.1 主菜单与五入口

- 主菜单展示 AISUAN 块字字标与五个入口：交付流程 `[d]`、测试工具 `[t]`、系统信息 `[s]`、历史日志 `[l]`、退出 `[q]`。
- 顶部两行运行信息正确：机器、当前运行 `001`、已完成 `6/6`；状态文件路径指向隔离 root（`/tmp/aisuan-tui-video/root/state/delivery-aisuan.json`），运行目录指向隔离 root 的 `delivery/aisuan/001`。
- `d/t/s/l/q` 字母直达与 Enter 进入、Esc 返回、`q` 退出均符合预期。视频 02 结尾按 `q` 后 TUI 进程正常退出并返回 shell，输出 `[aisuan tui 已退出，退出码 0]`，见 `captures/21-after-quit.png`。

### 3.2 交付流程

- `d` 进入交付流程二级菜单，显示原 Z1–Z6 六分区及状态徽标，六项均为 `[已完成]`，并显示“全部分区已完成”。
- 光标定位、Esc 返回主菜单正常；分区页入口仍保留原 TUI 行为（只在 Enter 进入后由对应页面操作触发，不因浏览列表写入数据）。
- 对应截图：`02-delivery-flow.png`。

### 3.3 历史日志（只读浏览）

- `l` 进入历史日志二级菜单（历史运行 / 压测任务 / 返回）。
- 历史运行列表显示 run `001` 的摘要、完成状态与运行路径；Enter 进入详情，显示机器级共享状态说明、六分区说明与产物清单。
- PgDn 可滚动查看产物清单；空字段、缺失文件与目录均以正常文本展示，无 panic。
- 压测任务列表显示 5 个已完成任务；任务详情显示任务 ID、类型、状态、开始/结束时间、退出码、参数、工具路径与 run.log 尾部。
- Enter 进入 `run.log` 查看器（共 51 行，起始显示尾部，PgUp 可向上翻看完整日志），Esc 按“日志 → 任务列表 → 历史菜单”逐级返回。
- 对应截图：`10-history-menu.png` 至 `17-task-log-top.png`。

### 3.4 测试工具（GPU Burn 表单校验）

- `t` 进入测试工具菜单，显示 5 个工具入口：GPU Burn / NVBandwidth / DCGM / NCCL / FieldDiag。
- Enter 打开 GPU Burn 参数表单，字段与提示完整：GPU 编号、时长、超时、双精度测试 `-d`、Tensor Core 测试 `-tc`、开始测试。
- 编辑“GPU 编号”输入模式后录入 `abc` 并按 Enter 结束编辑；再移动到“开始测试”按 Enter，页面显示校验错误：
  `非法 GPU ID "abc"：必须是非负整数`
- 校验失败被正确拦截，**没有启动压测，也没有生成/修改任务文件**；Esc 返回层级正常。
- 由于本机未安装 `gpu_burn` 等工具，本次只验收表单交互与非法输入校验，不包含实际工具执行路径。
- 对应截图：`18-tools-menu.png`、`19-gpuburn-form.png`、`20-validation-error.png`、`21-after-quit.png`。

### 3.5 系统信息（九类硬件只读查询）

`s` 入口下 9 类硬件各自独立为二级菜单项；GPU 独立子菜单包含 5 页。全部页面均可进入、滚动显示、Esc 返回，无崩溃、无状态写入：

修复复验：`3441fd9` 后，CPU、GPU 等带 ANSI 表头的宽表在 1440 视口下表头与数据列对齐完整（见 `04-cpu-info.png`、`07-gpu-basic.png`；超出终端宽度的最右列会按显示宽度截断，不再丢弃整段表头）。

| 入口 / 子页 | 显示状态 | 验收所见 |
| --- | --- | --- |
| CPU 处理器 | 完成 | Ryzen 9 9950X3D 16C/32T、AM5、缓存/频率/特性表正常 |
| 内存 Memory | 完成 | 总 96 GB；2 条 DIMM 的型号/容量/速率/插槽表正常 |
| 磁盘 Disk | 完成 | 4 块磁盘（2×SATA SSD、2×NVMe）的型号/容量/接口/序列号表正常 |
| 网络 Network | 完成 | 基础网卡（含 AQC107 等）列表正常；无 CX 网卡时对应表为空提示，不报错 |
| GPU 显卡 ▸ | 子菜单 | 进入 5 页 GPU 子菜单，见下 |
| GPU 基础信息 | 完成 | RTX 5060 Ti、PCI Bus 01:00.0、16311 MiB、驱动/频率/功耗/温度表正常 |
| NVLink 链路状态 | 完成（带提示） | 页面显示 `[不支持] nvidia-smi nvlink --status: ... Device does not have or support Nvlink`，正常降级 |
| GPU 互联拓扑 | 完成 | `nvidia-smi topo -m` 输出与连接矩阵渲染正常（本机单 GPU，GPU0 对角线 X） |
| P2P 通信矩阵 | 完成 | PCIe/NVLink P2P 矩阵渲染正常（单 GPU） |
| ECC 错误统计 | 完成 | `nvidia-smi -q -d ECC` 正常解析；本机 ECC 字段为 N/A，页面正常显示 |
| BMC 管理控制器 | 失败（带警告） | 显示 `ipmitool: Could not open device at /dev/ipmi0 ... No such file or directory`，页面保留错误详情，无崩溃 |
| RAID 阵列 | 缺失 | 显示 `[未检测到 RAID 卡]`，无崩溃 |
| OEM 厂商信息 | 完成 | 主板/BIOS/机箱等 OEM 信息表正常（MS-7E59 / AMI BIOS 等） |
| PSU 电源 | 缺失 | 显示缺失状态与提示，无崩溃 |

对应截图：`22-gpu-submenu.png`、`23-gpu-*.png`（5 页）、`24-hardware-*.png`（8 类非 GPU 硬件）、`25-after-hardware-sweep.png`。

## 4. 只读性验证

- 修复后复验开始前（2026-12-24 11:35:47）对隔离副本 `/tmp/aisuan-tui-video/root` 记录 96 个文件的相对路径、类型、权限、大小、mtime 和 sha256；录制结束后（11:38:45）按相同方式重新记录。
- 前后对比结果：**sha256 identical、metadata identical**；`diff -u` 无任何输出。
- 同一时间对真实 `/var/lib/aisuan` 同步取样：sha256 与 metadata 前后也完全一致，无外部并发变化。
- 说明：首轮验收期间曾观察到真实 `/var/lib/aisuan` 在 10:46:20 被外部并发更新，因此本次复验开始时隔离副本与当前真实目录的产物哈希不同（`root-before.sha256` 与 `host-root-before.sha256` 不相等）；本次复验全程只读隔离副本，未向任一目录写入。
- 覆盖操作包括主菜单、交付流程列表、历史运行/任务/日志只读浏览、GPU Burn 表单校验失败、九类硬件查询；所有操作完成后隔离 root 文件内容与 mtime 均未变化。未启动任何压测任务。
- 完整结果和命令输出见 `evidence/readonly-check.txt`。

### 关于真实数据目录的并发变化

修复后复验期间（11:35:47–11:38:45）对真实 `/var/lib/aisuan` 的前后快照 sha256 与 metadata 均完全一致，本次录制未观察到外部并发变化。首轮验收期间（10:46:20）曾观察到真实 `/var/lib/aisuan` 的 Z6 交付产物被外部并发更新；现场快照保留在 `evidence/host-root-*.{meta,sha256}`，该历史变化不影响隔离副本上的只读性结论。

## 5. 复现步骤

以下步骤在验收宿主 `/root/cli-aisuan` 下执行；请使用独立临时目录，不要修改 `/var/lib/aisuan`。

### 5.1 构建被测 TUI

```bash
cd /root/cli-aisuan/.worktrees/tui-five-entry
git rev-parse --short HEAD   # 3441fd9
mkdir -p /tmp/aisuan-tui-accept
go build -o /tmp/aisuan-tui-accept/aisuan ./cmd/aisuan
```

### 5.2 准备隔离数据与 ttyd

```bash
mkdir -p /tmp/aisuan-tui-video
cp -a /var/lib/aisuan /tmp/aisuan-tui-video/root

tmux -L aisuan-video new-session -d -s ttyd \
  "/usr/bin/ttyd -i 127.0.0.1 -p 7683 -W -t fontSize=16 \
   -t 'fontFamily=WenQuanYi Zen Hei Mono, DejaVu Sans Mono, monospace' \
   -t 'theme={\"background\":\"#0d1117\",\"foreground\":\"#e6edf3\",\"cursor\":\"#58a6ff\",\"selectionBackground\":\"#264f78\"}' \
   /root/cli-aisuan/acceptance/tui-acceptance/scripts/ttyd-wrapper.sh"
```

`ttyd-wrapper.sh` 默认使用 `/tmp/aisuan-tui-accept/aisuan` 与 `/tmp/aisuan-tui-video/root`，可用环境变量 `AISUAN_BIN`、`AISUAN_ROOT` 覆盖。确认监听可用：

```bash
curl -sf -o /dev/null http://127.0.0.1:7683/ && echo ready
```

### 5.3 录制视频与截图

```bash
python3 /root/cli-aisuan/acceptance/tui-acceptance/scripts/record_tui.py \
  --raw /tmp/aisuan-tui-video/raw \
  --captures /root/cli-aisuan/acceptance/tui-acceptance/captures
```

- 可用 `--only 1`、`--only 2`、`--only 3` 单独重录某个场景。
- 脚本使用 Playwright Chromium（`--no-sandbox`）录制 1440×900 桌面视频，并在关键界面保存截图。
- 原始 webm 写入 `--raw`；Playwright 还会生成 `page@*.webm` 副本，最终只用脚本另存的命名 webm。

### 5.4 转成 MP4

```bash
bash /root/cli-aisuan/acceptance/tui-acceptance/scripts/make_videos.sh \
  /tmp/aisuan-tui-video/raw \
  /root/cli-aisuan/acceptance/tui-acceptance/videos
```

### 5.5 只读快照对比

```bash
E=/root/cli-aisuan/acceptance/tui-acceptance/evidence
R=/tmp/aisuan-tui-video/root

( cd "$R" && find . -printf '%y %m %s %T@ %P\n' | sort > "$E/root-before.meta" \
  && find . -type f -print0 | sort -z | xargs -0 sha256sum > "$E/root-before.sha256" )

# ...运行验收录屏...

( cd "$R" && find . -printf '%y %m %s %T@ %P\n' | sort > "$E/root-after.meta" \
  && find . -type f -print0 | sort -z | xargs -0 sha256sum > "$E/root-after.sha256" )

diff -u "$E/root-before.sha256" "$E/root-after.sha256" && echo sha256-identical
diff -u "$E/root-before.meta" "$E/root-after.meta" && echo metadata-identical
```

### 5.6 清理临时进程

```bash
tmux -L aisuan-video kill-session -t ttyd 2>/dev/null || true
tmux -L aisuan-video kill-session -t http 2>/dev/null || true
```

说明：验收中临时启动过 `127.0.0.1:7690` 静态文件服务，仅用于本地查看截图，未参与视频录制，已在收尾时停止。

## 6. 验收边界与备注

- 本报告验收的是交互式 TUI（真实终端仿真下的键盘/渲染/导航/只读行为）；仓库单元测试与集成测试不在本次录屏范围内。
- 测试工具页面只验证了 GPU Burn 表单校验；未在本机安装 `gpu_burn`、`dcgm`、`nvbandwidth`、`stress-ng`、`storcli`，也未启动任何真实压测或采集任务，避免写入数据。
- 硬件页面中 BMC 失败、RAID/PSU 缺失、NVLink 不支持均为本机实际状态，界面表现符合“错误可见、不崩溃、不阻塞其他硬件查询”的预期。
- 录屏顶部绿色 `AISUAN TUI 验收` 条和右侧步骤说明为浏览器外层说明栏，不属于 TUI 本体；TUI 本体从标题 `AISUAN 交付工具链 · TUI` 开始。
- 所有时间均为 Asia/Shanghai；视频时长由 ffprobe 实测。
