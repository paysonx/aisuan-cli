# AISUAN TUI 默认进入系统信息 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让 `aisuan tui` 启动后直接进入系统信息硬件列表（OEM 第一），保留五入口主菜单及交付流程/测试工具/历史日志，并把未合并的 `tui-five-entry` 实现安全落到当前主线。

**Architecture:** 在独立的 `.worktrees/tui-five-entry` 工作树（分支 `tui-five-entry`）把当前主线 `m1-hardware-inventory` 合入，解决少量重叠；随后只改 `internal/tui` 的启动路由、系统信息顺序、主菜单顺序/快捷键与测试/文档，最后把分支合回主线。CLI、数据契约、只读接入层和现有页面逻辑不变。

**Tech Stack:** Go 1.27.5、Bubble Tea v1.3.11、Bubbles v0.20.0、Lip Gloss v1.1.0、Cobra v1.10.2；不新增依赖。

**Spec:** [`docs/superpowers/specs/2026-12-25-tui-system-info-default-design.md`](../specs/2026-12-25-tui-system-info-default-design.md)

## Global Constraints

- 主线 `/root/cli-aisuan` 存在其他会话的未提交改动（包括与分支重叠的 `internal/cli/backend_seam.go`、`internal/cli/stress_cmd.go`、`internal/tui/app.go` 等），绝不覆盖、回退、stash 或提交它们；本任务实现只在 `/root/cli-aisuan/.worktrees/tui-five-entry` 进行，Task 5 合回主线前重新检查状态，遇阻塞先停下报告。
- 禁止 `git add -A` / `git add .`；每次提交只 `git add` 明确列出的路径；不回退任何无关改动。
- 不改任何 CLI 命令、参数、输出、退出码；不改 `internal/contract`、`internal/collector`、`internal/flow`、`internal/task`、`internal/report`、`internal/pdf`、Web 端；不改变状态文件、任务 JSON、run 目录布局与报告产物。
- 系统信息查询只读：只调用 `collector.CollectReport` 和现有渲染入口，不写状态、不创建 run/产物；保持 `TestHardwareResultNoWriteCalls`、`TestHardwareQueryDefaultBackendNoSideEffects` 等断言。
- 设计时基线：merge-base `69bdce3`；分支 `3441fd9`；主线 `m1-hardware-inventory` `f08a548`；`git merge-tree --write-tree tui-five-entry m1-hardware-inventory` 预演无冲突；实际执行以最新仓库状态为准。
- Go 1.27.5；不新增依赖。所有测试命令在工作树 `/root/cli-aisuan/.worktrees/tui-five-entry` 下执行，统一带 `-count=1`。
- 本地 `aisuan` 命令由 `/usr/local/bin/aisuan -> /root/cli-aisuan/aisuan` 提供；最终 Task 5 必须重建 `/root/cli-aisuan/aisuan` 才能让 `aisuan tui` 生效。

## Review Focus

- `q` 只在主菜单与系统信息硬件列表退出；在硬件结果页、交付流程、测试工具、历史日志等页面按 `q` 不得误退出（Task 2 的 `TestQuitOnlyOnMainAndSystemList`、Task 3 保留的页面测试）。
- 硬件列表移动光标后按 `Esc`，主菜单光标必须始终落在系统信息；`s`/Enter 返回硬件列表时光标重置到第 0 项 OEM，不能错位或崩溃（Task 3 的 `TestSystemMenuEscOpensMainMenuAtSystemInfo`）。
- 窄/矮终端（60×18）启动首屏仍显示系统信息硬件列表和 OEM 首项，不显示像素字标、不 panic（Task 3 的 `TestNewAppStartupNarrowTerminal`）。
- 入口/菜单顺序变化不能破坏硬件结果的只读、异步过期响应、重新查询与滚动断言；Task 3 全量 TUI 测试与 Task 4 集成回归必须保持通过。

---

### Task 1: 把当前主线合入 `tui-five-entry` 工作树

**Files:**
- Modify: 无手写文件（只产生合并提交）
- Workdir: `/root/cli-aisuan/.worktrees/tui-five-entry`

**Interfaces:**
- Consumes: 分支 `tui-five-entry` 与主线 `m1-hardware-inventory`。
- Produces: 含五入口实现和当前主线文档/修复的干净工作树，供 Task 2–4 提交。

- [ ] **Step 1: 确认工作树干净并跑基线测试**

Run:
```bash
cd /root/cli-aisuan/.worktrees/tui-five-entry
git status --short
go test ./internal/tui ./internal/cli ./internal/stress ./internal/task ./internal/delivery -count=1
```
Expected: `git status --short` 为空；所有包 `ok`（若某包在基线就失败，先停下报告具体输出）。

- [ ] **Step 2: 合入当前主线**

Run:
```bash
git merge --no-edit m1-hardware-inventory
```
Expected: 自动合并并产生 merge commit；`go.mod`、`internal/cli/backend_seam.go`、`internal/cli/stress_cmd.go`、`internal/tui/app.go` 自动合并或最多出现行级冲突。冲突时逐文件保留“主线现有行为”和“五入口 TUI 新增能力”双方语义，解决后 `git add <冲突文件>` 并 `git merge --continue`；语义无法判断时停下报告。

- [ ] **Step 3: 验证合并结果**

Run:
```bash
git status --short
go test ./internal/tui ./internal/cli ./internal/stress ./internal/task ./internal/delivery -count=1
git log -1 --oneline
```
Expected: 工作树干净；全部 `ok`；最新提交为 merge commit（若自动合并没有提交，只提交合并涉及文件）。不需要额外手动改动。

---

### Task 2: 调整系统信息硬件顺序、页脚提示与列表内 `q` 退出

**Files:**
- Modify: `internal/tui/system.go`
- Test: `internal/tui/system_test.go`, `internal/tui/menu_test.go`

**Interfaces:**
- `var systemMenuItems = []systemMenuItem{ ... }` 顺序固定为：`OEM 厂商信息`（module `"oem"`）、`处理器 CPU`（`"cpu"`）、`内存 Memory`（`"memory"`）、`GPU 显卡`（`"gpu"`, `hasSub: true`）、`磁盘 Disk`（`"disk"`）、`RAID 阵列`（`"raid"`）、`网络 Network`（`"network"`）、`BMC 管理控制器`（`"bmc"`）、`电源 PSU`（`"psu"`）。
- `func (m appModel) updateSystemMenu(msg tea.KeyMsg) (tea.Model, tea.Cmd)`：新增 `case "q": return m, tea.Quit`；其余按键保持。
- `func renderSystemMenuBody(m appModel) string` 页脚：`↑/↓ 或 j/k 选择 · Enter 进入 · Esc 返回主菜单 · q 退出`。
- 测试辅助（放在 `internal/tui/menu_test.go`，Task 3 复用）：
```go
func openMainMenu(t *testing.T, m appModel) appModel {
    t.Helper()
    if m.screen == screenSystem {
        m = appKey(t, m, tea.KeyEsc)
    }
    if m.screen != screenMain {
        t.Fatalf("应处于主菜单: screen=%v", m.screen)
    }
    return m
}

func enterSystemMenu(t *testing.T, m appModel) appModel {
    t.Helper()
    if m.screen == screenMain {
        m = appRune(t, m, "s")
    }
    if m.screen != screenSystem || m.systemMenu == nil {
        t.Fatalf("应处于系统信息菜单: screen=%v", m.screen)
    }
    return m
}
```

- [ ] **Step 1: 写失败测试**

在 `internal/tui/system_test.go`：
```go
// 更新 TestSystemMenuItemsFixedOrder 的 want：
want := []struct {
    label  string
    hasSub bool
}{
    {"OEM 厂商信息", false},
    {"处理器 CPU", false},
    {"内存 Memory", false},
    {"GPU 显卡", true},
    {"磁盘 Disk", false},
    {"RAID 阵列", false},
    {"网络 Network", false},
    {"BMC 管理控制器", false},
    {"电源 PSU", false},
}

// 新增：
func TestSystemMenuQuitsOnQAndFooterHint(t *testing.T) {
    m := enterSystemMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
    view := m.View()
    for _, want := range []string{"Esc 返回主菜单", "q 退出"} {
        if !strings.Contains(view, want) {
            t.Fatalf("系统信息菜单缺少 %q:\n%s", want, view)
        }
    }
    _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
    if cmd == nil || cmd() != tea.Quit() {
        t.Fatal("系统信息硬件列表按 q 应退出")
    }
}
```
在 `internal/tui/menu_test.go` 添加上述两个辅助函数，并把已有 `TestQuitKeyOnlyOnMainMenu` 改写为 `TestQuitOnlyOnMainAndSystemList`，至少覆盖：主菜单 `q` 退出；系统信息硬件列表 `q` 退出；交付流程菜单 `q` 不退出；硬件结果页 `q` 不退出（硬件结果页用 `enterSystemMenu` 后按 Enter 进入，进入时返回的查询命令忽略）。
同时把 `TestSystemMenuRendersNineItemsAndGPUArrow` 中进入系统信息的 `appRune(t, m, "s")` 替换为 `enterSystemMenu(t, ...)`，并在期望文本中加入 `"q 退出"`。

- [ ] **Step 2: 运行测试确认失败**

Run:
```bash
go test ./internal/tui -run 'TestSystemMenuItemsFixedOrder|TestSystemMenuQuitsOnQAndFooterHint|TestQuitOnlyOnMainAndSystemList' -count=1
```
Expected: FAIL（顺序、页脚或 q 行为尚未实现）。

- [ ] **Step 3: 实现 `internal/tui/system.go` 改动**

- 按上面顺序重排 `systemMenuItems`。
- `updateSystemMenu` 增加 `case "q": return m, tea.Quit`。
- `renderSystemMenuBody` 页脚改为 `↑/↓ 或 j/k 选择 · Enter 进入 · Esc 返回主菜单 · q 退出`。

- [ ] **Step 4: 按新顺序调整现有系统信息测试并验证**

更新 `internal/tui/system_test.go` 中使用 `NewApp` 后按 `"s"` 进入系统信息的测试为使用 `enterSystemMenu`；按新索引调整选择目标：OEM=0、CPU=1、GPU=3（GPU 子菜单仍 5 项不变）。至少把 `TestGPUMenuEscHierarchy` 与 `TestGPUResultTitleAndEscReturnsToGPU` 的 GPU 下移次数从 4 改为 3；`TestSystemResultEscReturnsToSystem` 在 Enter 前先 `KeyDown` 一次选中 CPU。其余断言保持不变。

Run:
```bash
go test ./internal/tui -count=1
```
Expected: PASS。

- [ ] **Step 5: 提交**

Run:
```bash
git add internal/tui/system.go internal/tui/system_test.go internal/tui/menu_test.go
git commit -m "feat(tui): reorder system info hardware list"
```
Expected: 只提交这三个文件。

---

### Task 3: 启动直接进入系统信息、主菜单重排与快捷键

**Files:**
- Modify: `internal/tui/app.go`, `internal/tui/menu.go`
- Test: `internal/tui/menu_test.go`, `internal/tui/system_test.go`, `internal/tui/logo_test.go`, `internal/tui/flow_menu_test.go`, `internal/tui/flow_integration_test.go`, `internal/tui/integration_test.go`，以及所有其他以 `NewApp` 起手却假定主菜单为初始页的 TUI 测试（用 `grep -rn 'NewApp(' internal/tui/*_test.go` 逐一确认）

**Interfaces:**
- `var mainMenuItems = []mainMenuItem{ {"系统信息","s"}, {"交付流程","d"}, {"测试工具","t"}, {"历史日志","l"}, {"退出","q"} }`。
- `func NewApp(cfg Config) appModel`：`reloadState()` 与 `m.cursor = 0` 后，设置 `m.screen = screenSystem`、`m.systemMenu = &systemMenuModel{cursor: 0}`。
- `func (m appModel) updateMainMenu(msg tea.KeyMsg) (tea.Model, tea.Cmd)`：`s` 设 `m.cursor=0` 后 `openSystemMenu()`；`d` 设 `m.cursor=1` 后 `openFlow()`；`t` 设 `m.cursor=2` 后 `openToolsMenu()`；`l` 设 `m.cursor=3` 后 `openHistoryMenu()`；`q` 仍退出。
- `func (m appModel) openMainCurrent() (tea.Model, tea.Cmd)`：索引 `0→openSystemMenu()`、`1→openFlow()`、`2→openToolsMenu()`、`3→openHistoryMenu()`、`4→tea.Quit`。
- `func (m appModel) updateSystemMenu(msg tea.KeyMsg) (tea.Model, tea.Cmd)`：`esc` 时在切 `screenMain`、清空 `systemMenu` 的同时执行 `m.cursor = 0`（主菜单光标落在系统信息）。

- [ ] **Step 1: 写失败测试**

在 `internal/tui/system_test.go` 新增：
```go
func TestNewAppStartsOnSystemInfoList(t *testing.T) {
    m := appResize(t, NewApp(testConfig(t)), 120, 40)
    if m.screen != screenSystem || m.systemMenu == nil || m.systemMenu.cursor != 0 {
        t.Fatalf("首屏应在系统信息硬件列表且光标在 OEM: screen=%v systemMenu=%v", m.screen, m.systemMenu)
    }
    view := m.View()
    for _, want := range []string{"系统信息", "OEM 厂商信息"} {
        if !strings.Contains(view, want) {
            t.Fatalf("首屏缺少 %q:\n%s", want, view)
        }
    }
    if strings.Contains(view, "[?] 请选择:") {
        t.Fatalf("首屏不应显示主菜单提示:\n%s", view)
    }
}

func TestNewAppStartupNarrowTerminal(t *testing.T) {
    m := appResize(t, NewApp(testConfig(t)), 60, 18)
    view := m.View()
    for _, want := range []string{"系统信息", "OEM 厂商信息"} {
        if !strings.Contains(view, want) {
            t.Fatalf("窄终端首屏缺少 %q:\n%s", want, view)
        }
    }
    if strings.Contains(view, "█") || strings.Contains(view, "▀") {
        t.Fatalf("窄终端首屏不应显示像素字标:\n%s", view)
    }
}
```
在 `internal/tui/menu_test.go` 新增或改写：
```go
func TestSystemMenuEscOpensMainMenuAtSystemInfo(t *testing.T) {
    m := enterSystemMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
    m = appKey(t, m, tea.KeyDown)
    m = appKey(t, m, tea.KeyDown)
    m = appKey(t, m, tea.KeyEsc)
    if m.screen != screenMain || m.cursor != 0 || m.systemMenu != nil {
        t.Fatalf("硬件列表 Esc 后应到主菜单且光标在系统信息: screen=%v cursor=%d systemMenu=%v", m.screen, m.cursor, m.systemMenu)
    }
    view := m.View()
    last := -1
    for _, label := range []string{"系统信息", "交付流程", "测试工具", "历史日志", "退出"} {
        i := strings.Index(view, label)
        if i < 0 || i <= last {
            t.Fatalf("主菜单顺序或内容错误，%q index=%d last=%d:\n%s", label, i, last, view)
        }
        last = i
    }
    m = appRune(t, m, "s")
    if m.screen != screenSystem || m.systemMenu == nil || m.systemMenu.cursor != 0 {
        t.Fatalf("主菜单 s 应回到系统信息硬件列表且光标在 OEM: screen=%v systemMenu=%v", m.screen, m.systemMenu)
    }
}

func TestMainMenuOrderAndShortcuts(t *testing.T) {
    want := []mainMenuItem{
        {"系统信息", "s"}, {"交付流程", "d"}, {"测试工具", "t"},
        {"历史日志", "l"}, {"退出", "q"},
    }
    if len(mainMenuItems) != len(want) {
        t.Fatalf("主菜单项数=%d, want %d", len(mainMenuItems), len(want))
    }
    for i, w := range want {
        if mainMenuItems[i] != w {
            t.Fatalf("主菜单第 %d 项=%+v, want %+v", i, mainMenuItems[i], w)
        }
    }
}
```
并改写已有主菜单测试（先 `openMainMenu` 再操作）：`TestMainMenuShowsFiveEntriesAndPrompt`、`TestMainMenuInitialCursor`、`TestMainMenuLetterKeysRoute`、`TestMainMenuEnterRoutesByCursor`、`TestMainMenuNavigateClamp`、`TestMainMenuEscNoAction`、`TestMainMenuReloadPicksUpExternalWrite`。其中：
- `TestMainMenuLetterKeysRoute` 的每个子用例都从 `openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))` 开始，期望不变（`d→screenFlow`、`t→screenTools`、`s→screenSystem`、`l→screenHistory`、`q→tea.Quit`）。
- `TestMainMenuEnterRoutesByCursor` 改为按新顺序验证：光标 0 回车→`screenSystem`；重新打开主菜单后按 `down` 一次（光标 1）回车→`screenFlow`；下移 4 次到“退出”回车→`tea.Quit`。

- [ ] **Step 2: 运行测试确认失败**

Run:
```bash
go test ./internal/tui -run 'TestNewAppStartsOnSystemInfoList|TestNewAppStartupNarrowTerminal|TestSystemMenuEscOpensMainMenuAtSystemInfo|TestMainMenuOrderAndShortcuts|TestMainMenuLetterKeysRoute|TestMainMenuEnterRoutesByCursor' -count=1
```
Expected: FAIL（默认仍在主菜单、主菜单顺序/索引仍旧）。

- [ ] **Step 3: 实现 `internal/tui/menu.go` 与 `internal/tui/app.go` 改动**

- `menu.go`：按上面顺序重排 `mainMenuItems`。
- `app.go` 的 `NewApp`：在 `m.reloadState()`、`m.cursor = 0` 后设置默认系统信息屏和模型。
- `app.go` 的 `updateMainMenu`：按新索引更新 `s/d/t/l` 的 `m.cursor` 值和目标页调用。
- `app.go` 的 `openMainCurrent`：按新索引调用对应入口，4 为退出。
- `app.go` 的 `updateSystemMenu`：`case "esc"` 设 `m.cursor = 0` 后切 `screenMain`、`m.systemMenu = nil`、`m.notice = ""`。

- [ ] **Step 4: 适配所有从主菜单起手的现有测试**

- 在 `logo_test.go`、`flow_menu_test.go`（`enterFlowMenu` 内）中把“`NewApp` 后直接按键”改为先 `openMainMenu(t, ...)`；`TestMenuShowsLogoOnLargeTerminal` / `TestMenuFallsBackToSingleLineTitle` 验证主菜单时也先 `openMainMenu`。
- 在 `flow_integration_test.go` 与 `integration_test.go` 中，对每个以 `NewApp` 创建后按主菜单快捷键的场景，在创建并发送 `WindowSizeMsg` 后先用 `openMainMenu(t, m)`；保留测试原本的功能断言与只读/存在性断言。`grep -rn 'NewApp(' internal/tui/*_test.go` 检查所有命中的测试文件，确保没有遗漏“假定初始是主菜单”的用例；明确要验证默认首屏的测试不要套 `openMainMenu`。
- `system_test.go` 中已有 `enterSystemMenu` 调用在默认首屏改动后仍兼容；检查不再有测试依赖“`NewApp` 初始按 `s` 才能进入系统信息”，对该类断言修正为直接验证系统信息屏。

- [ ] **Step 5: 运行 TUI 测试确认通过**

Run:
```bash
go test ./internal/tui -count=1
```
Expected: PASS（全部菜单、系统信息、历史、测试工具、集成测试通过）。

- [ ] **Step 6: 提交**

Run:
```bash
git status --short
git add internal/tui/app.go internal/tui/menu.go internal/tui/menu_test.go internal/tui/system_test.go internal/tui/logo_test.go internal/tui/flow_menu_test.go internal/tui/flow_integration_test.go internal/tui/integration_test.go
git commit -m "feat(tui): start on system info and reorder main menu"
```
Expected: 只提交本次改动文件；若实际还修改了其他 TUI 测试文件，用 `git status --short` 核对后仅把该文件加入 `git add`，不含无关文件。

---

### Task 4: 更新帮助文案与文档，并完成 TUI 全量验证

**Files:**
- Modify: `internal/tui/app.go`（包注释与 `Command()` 文案）
- Modify: `docs/superpowers/specs/2026-12-23-aisuan-tui-design.md`（旧设计稿顶部变更说明）
- Modify: `docs/superpowers/specs/2026-12-25-tui-system-info-default-design.md`（状态改为“已批准”）
- Test: 不新增功能代码测试（跑已有 + 新增测试 + 手工 TTY 验收）

**Interfaces:**
- `func Command() *cobra.Command` 的 `Short` / `Long` 说明新的默认首屏与按键；`TestCommandHasFlags` 仍须通过（`Use == "tui"`、`--machine/--run/--root` 存在、`Hidden` 状态由主线决定）。

- [ ] **Step 1: 更新 `internal/tui/app.go` 注释与帮助**

- 包注释改为描述默认系统信息硬件列表与五入口主菜单（系统信息 / 交付流程 / 测试工具 / 历史日志 / 退出）。
- `Command()` 的 `Short` 改为 `"进入交互式交付工具链界面（默认系统信息）"`，`Long` 改为说明：启动直接进入系统信息硬件列表（OEM / CPU / 内存 / GPU / 磁盘 / RAID / 网络 / BMC / PSU），`Esc` 打开五入口主菜单，列表内 `Enter` 进入、`Esc` 返回主菜单、`q` 退出，主菜单 `s/d/t/l/q` 直达。

- [ ] **Step 2: 更新两份设计文档**

- 在 `docs/superpowers/specs/2026-12-23-aisuan-tui-design.md` 标题/元信息下添加一行变更说明：2026-12-25 起默认首屏、硬件顺序与主菜单顺序由 [`2026-12-25-tui-system-info-default-design.md`](../specs/2026-12-25-tui-system-info-default-design.md) 更新，其余页面与约束仍适用。
- 将 `docs/superpowers/specs/2026-12-25-tui-system-info-default-design.md` 的 `状态：待批准` 改为 `状态：已批准`。

- [ ] **Step 3: 全量自动验证**

Run:
```bash
cd /root/cli-aisuan/.worktrees/tui-five-entry
gofmt -l internal/tui
go test ./internal/tui -count=1
go test ./internal/cli ./internal/stress ./internal/task ./internal/delivery -count=1
go test ./... -count=1
go vet ./internal/tui/...
```
Expected: `gofmt -l` 无输出；所有测试 `ok`；`go vet` 无输出。`go test ./...` 若出现非本任务导致的环境性失败，停下报告失败包与输出，不宣称全部通过。

- [ ] **Step 4: 手工 TTY 验收**

Run:
```bash
go build -o /tmp/aisuan-tui-accept ./cmd/aisuan
tmp=$(mktemp -d)
tmux new-session -d -s tui-accept "/tmp/aisuan-tui-accept tui --root '$tmp' --machine accept"
sleep 1
tmux capture-pane -p -t tui-accept
```
Expected 首屏（tmux 捕获）：显示 `系统信息` 列表，首项高亮为 `OEM 厂商信息`，包含 `Esc 返回主菜单` 与 `q 退出`，不显示 `[?] 请选择:`；不显示旧六分区列表。

继续在 tmux 中验证并捕获：
```bash
tmux send-keys -t tui-accept Escape; sleep 0.5; tmux capture-pane -p -t tui-accept
```
Expected: 出现五入口主菜单，顺序为系统信息 / 交付流程 / 测试工具 / 历史日志 / 退出，`系统信息` 高亮；包含 `[?] 请选择:`。再发送 `s` 应回到硬件列表，发送 `Enter` 应进入 `OEM 厂商信息` 只读结果页，发送 `Escape` 回硬件列表；在硬件列表发送 `q` 后 `tmux has-session -t tui-accept` 返回非零（会话退出）；最后：
```bash
find "$tmp" -maxdepth 4 -type f
```
Expected: 无文件（启动与只读系统查询不创建状态/run/产物）。结束后 `tmux kill-session -t tui-accept 2>/dev/null || true`。

- [ ] **Step 5: 提交**

Run:
```bash
git add internal/tui/app.go docs/superpowers/specs/2026-12-23-aisuan-tui-design.md docs/superpowers/specs/2026-12-25-tui-system-info-default-design.md
git commit -m "docs(tui): document system info default landing"
```
Expected: 只提交上述三个文件（若 Step 3/4 修正了其他已被本任务包含的文件，只添加本任务实际改动的文件，不含无关改动）。

---

### Task 5: 合回当前主线并验证 `aisuan tui` 实际生效

**Files:**
- Modify: 无新增源码（合并提交 + 重建本地二进制）
- Workdir: `/root/cli-aisuan`（主线）

**Interfaces:**
- Consumes: Task 1–4 的 `tui-five-entry` 分支。
- Produces: 主线上包含五入口默认系统信息 TUI，且 `/root/cli-aisuan/aisuan` 二进制已重建。

- [ ] **Step 1: 检查主线状态**

Run:
```bash
cd /root/cli-aisuan
git branch --show-current
git status --short
```
Expected: 当前分支 `m1-hardware-inventory`。记录所有已有脏文件；若其中有任何文件与 `tui-five-entry` 相对主线的改动文件重叠（已知包括 `internal/cli/backend_seam.go`、`internal/cli/stress_cmd.go`、`internal/tui/app.go`），**停止并报告**：列出 `git status --short` 和重叠路径，等待用户决定（可先只读备份 `git diff -- <files> > /tmp/aisuan-main-dirty.patch`）；不得 stash、覆盖、提交或回退其他会话改动。若只有不重叠的无关脏文件，可继续。

- [ ] **Step 2: 合并分支**

Run:
```bash
git merge --no-ff tui-five-entry -m "merge: TUI default system info landing"
```
Expected: 无冲突完成合并（分支已包含主线历史）；若出现冲突，按设计文档约束逐文件保留双方语义并停下报告无法判断的冲突。合并后 `git status --short` 中无关脏文件应与 Step 1 完全一致。

- [ ] **Step 3: 主线测试**

Run:
```bash
go test ./internal/tui ./internal/cli ./internal/stress ./internal/task ./internal/delivery -count=1
go test ./... -count=1
git log -1 --oneline
```
Expected: 测试全部通过；最新提交为合并提交。若失败先定位是否本任务改动导致，不能通过则停下报告。

- [ ] **Step 4: 重建本地 `aisuan` 二进制并冒烟**

Run:
```bash
cd /root/cli-aisuan
go build -o /root/cli-aisuan/aisuan ./cmd/aisuan
/root/cli-aisuan/aisuan tui --help
ls -l /usr/local/bin/aisuan
```
Expected: 构建成功；`tui --help` 文案包含“默认系统信息”与 `Esc`/`q` 说明；`/usr/local/bin/aisuan` 仍指向 `/root/cli-aisuan/aisuan`。随后用临时 root 在 tmux 中运行 `/root/cli-aisuan/aisuan tui --root "$(mktemp -d)" --machine accept`，确认首屏为系统信息硬件列表（OEM 第一）并按 Task 4 的验收序列走通后退出。该二进制不属于 Git 跟踪文件，不提交。

- [ ] **Step 5: 最终报告**

给出实际合并提交 hash、测试命令与结果、Task 4 手工 TTY 验收结果、重建后的 `aisuan` 路径与时间；若 Step 1 因主线脏文件阻塞，明确报告未合并及其原因。
