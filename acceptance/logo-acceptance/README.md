# AISUAN TUI Logo 真实验收记录

- 验收日期：2026-12-23
- 代码基线：当前工作区 `internal/tui/logo.go`、`internal/tui/styles.go`、`internal/tui/palette_test.go`（`HEAD 4d8f0c3` + 本次“方案 B：绿色为主、暖卡其辅助”配色改动）
- 运行环境：Linux x86_64；Go 1.27.5；tmux 3.4；tmux `default-terminal=xterm-256color`（256 色终端）
- 被测程序：`go build -o /tmp/aisuan-accept-bin ./cmd/aisuan`，真实运行 `aisuan tui --root /tmp/aisuan-logo-accept/root --machine m1 --run run-1`
- 自动化：`go test ./internal/tui/ -count=1` 与 `go vet ./internal/tui/` 通过；新增 `TestGreenKhakiPalette` 锁定配色与 logo 色阶映射

## 验收方法

1. 在 tmux 独立会话（`-L aisuan-accept`，120x40）中启动真实 `aisuan tui`，由 Bubble Tea 在真实 PTY 中渲染。
2. 用 `tmux capture-pane -p -e` 抓取带 SGR 颜色序列的真实屏幕输出（`captures/*.ansi`），无 `-e` 的纯文本用于核对文案（`captures/*.txt`）。
3. `render.py` 解析 `38;5;n` / `48;5;n` 与 `▀▄█` 半格字符，重建每个终端单元对应的上下两个像素，再与 `internal/tui/logo.go` 中的字形定义逐像素比对，并把屏幕还原为 PNG。
4. 通过 `tmux resize-window` 实测不同终端尺寸下的显示与回退行为；通过 `send-keys` 实测进入分区页与 `q` 退出。

## 配色（方案 B）

全部使用 xterm-256 色号，不依赖 truecolor：

| 用途 | xterm 色号 | 近似色值 |
|---|---|---|
| Logo 字面 | `114` | #87D787 浅绿 |
| Logo 紧贴暗缝 | `22` | #005F00 深绿 |
| Logo 中间投影 | `180` | #D7AF87 暖卡其 |
| Logo 最外投影 | `137` | #AF875F 深卡其 |
| TUI 标题 / 当前选中 | `35` | #00AF5F 主绿（粗体） |
| 分区标题 | `114` | #87D787 浅绿（粗体） |
| 提示 / 警告 / 已跳过 / 进行中 / 差异标记 | `180` | #D7AF87 暖卡其 |
| 成功状态 | `42` | #00D787 成功绿 |
| 错误 | `196` | 保留红色 |
| 正文 / 顶栏 / 弱化文本 / 待开始 | `252` / `244` / `241` | 保留现有灰阶 |

`images/palette-mockups.png` 为改色前展示的 A/B/C 三版预览，用户确认方案 B；其余截图均为改色后真实终端捕获。

## 实测结果

| 终端尺寸 | 结果 | 证据 |
|---|---|---|
| 120x40 | 显示 56 列 × 7 行像素块字；像素逐点比对 0 处不一致；全屏呈现绿 + 暖卡其基调 | `images/menu-120x40.png`、`images/menu-120x40-closeup.png`、`captures/menu-120x40.ansi` |
| 80x24 | 正常显示块字，6 个分区与页脚未被挤压；像素比对 0 处不一致 | `images/menu-80x24.png`、`captures/menu-80x24.ansi` |
| 58x24 | 宽度下限仍显示块字；像素比对 0 处不一致 | `images/menu-58x24-minwidth.png`、`captures/menu-58x24-minwidth.ansi` |
| 57x24 | 宽不足，退回单行标题 `AISUAN 交付工具链 · TUI 六分区` | `images/menu-57x24-fallback.png`、`captures/menu-57x24-fallback.txt` |
| 60x18 | 高不足，退回单行标题 | `images/menu-60x18-fallback.png`、`captures/menu-60x18-fallback.txt` |
| 120x23 | 高不足，退回单行标题 | `images/menu-120x23-fallback.png`、`captures/menu-120x23-fallback.txt` |
| 恢复 120x40 | 从回退尺寸恢复后重新显示块字；像素比对 0 处不一致 | `captures/menu-120x40-restore.ansi` |
| Z1 分区页（120x40） | 仅保留紧凑单行顶栏，不显示块字；保留“机器: m1” | `images/page-z1-120x40.png`、`captures/page-z1-120x40.txt` |
| 退出 | 主菜单发送 `q` 后会话 200ms 内正常结束 | 现场 tmux 检查 |

像素比对（120x40、80x24、58x24、恢复后的 120x40 均通过）：

- 期望网格：56 × 13 像素 → 56 列 × 7 行终端单元
- 逐像素不一致数：`0`
- 颜色计数（像素）：字面 `114` = 280、暗缝 `22` = 129、中间投影 `180` = 118、最外投影 `137` = 81、透明 = 120
- 真实 ANSI 捕获中出现的 256 色前景色号：`22, 35, 114, 137, 180, 241, 244, 252`；背景色号：`22, 114, 137, 180`；无任何 `38;2;` / `48;2;` truecolor 序列

## 视觉确认

- `images/compare-reference-vs-tui.png` 上方为参考原图（灰阶 UISCAN 风格），下方为本次真实 TUI 捕获（AISUAN，方案 B）。
- 字形比例、右下方向的三层硬投影（紧贴字面的暗缝 → 暖卡其中间投影 → 深卡其最外投影）与参考图一致；块字仅出现在主菜单，分区页保持紧凑顶栏。
- `images/menu-120x40-logo-crop.png` 为真实捕获的 logo 原始像素裁剪（560×140）；`images/menu-120x40-closeup.png` 为顶部区域 3 倍放大。

## 复现命令

```bash
cd /root/cli-aisuan
go build -o /tmp/aisuan-accept-bin ./cmd/aisuan
mkdir -p /tmp/aisuan-logo-accept/root
printf '%s\n' 'set -g default-terminal "xterm-256color"' 'set -g status off' > /tmp/aisuan-logo-accept/tmux.conf
tmux -L aisuan-accept -f /tmp/aisuan-logo-accept/tmux.conf \
  new-session -d -s logo -x 120 -y 40 \
  "exec /tmp/aisuan-accept-bin tui --root /tmp/aisuan-logo-accept/root --machine m1 --run run-1"
sleep 2
tmux -L aisuan-accept capture-pane -t logo -p -e > acceptance/logo-acceptance/captures/menu-120x40.ansi
CAP_W=120 CAP_H=40 python3 acceptance/logo-acceptance/render.py \
  acceptance/logo-acceptance/captures/menu-120x40.ansi \
  acceptance/logo-acceptance/images/menu-120x40.png
# 边界与回退尺寸：tmux -L aisuan-accept resize-window -t logo -x <列> -y <行>
# 无块字的尺寸渲染时加 RENDER_ONLY=1
tmux -L aisuan-accept send-keys -t logo q
```

## 说明

- 真实 256 色终端中才会呈现绿 / 暖卡其配色；在管道、日志或不支持颜色的环境中，半格字符会被剥色，仅剩 `▀▄█` 字符，不能作为视觉验收依据。
- `render.py` 直接以 `internal/tui/logo.go` 的字形定义为基准做像素级断言，并按方案 B 校验 `137/180/22/114` 四层色号，因此既验证终端实际输出，也验证落色、行高和尺寸边界。
