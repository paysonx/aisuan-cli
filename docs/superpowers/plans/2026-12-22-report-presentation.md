# 报告呈现改进 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让正式 PDF 报告去掉内部任务 ID、中文时间、连续排版无空白页、硬件清单改表格、落款统一"交付实施部"。

**Architecture:** 展示数据在构建层（internal/cli/report_cmd.go + internal/report）清洗干净，PDF 渲染层（internal/pdf）只负责排版：新增 buildReportInput 纯函数统一构造渲染输入；render.go 去除分章强制换页并新增表格绘制助手；review 交互（CLI/TUI）固定部门落款。六章标题与章节序号不变。

**Tech Stack:** Go 1.27.5；gopdf（CJK DroidSansFallbackFull + 拉丁 DejaVu 双字体嵌入，不得改动字体加载）；contract 契约冻结（不改任何已有类型形状）。

**Spec:** `docs/superpowers/specs/2026-12-22-report-presentation-design.md`（已获用户"开干"批准）

## Global Constraints

- 红线不变：mock 数据拒绝进入正式报告；工具不自动判定合格；未实机验证声明保留。
- PDF 双字体嵌入机制（`/BaseFont /droid`、`/BaseFont /dejavu`）不得破坏；六章标题与章节序号（第一章～第六章）不变。
- 证据包归档内容不变：任务 ID 仍保留在证据包/状态（state Phases[stress].TaskID 照写），只从"展示文本"移除。
- config-sheet.json 的字段提取规则（internal/report/sheet.go SheetRules）不变；仅"值文本"人性化（B→GB/TB），结构不增删。
- 时间格式统一 `2006年01月02日 15:04:05`，按时间戳自身时区渲染（parse 后不转 Local，保证确定性）。
- 经办部门统一 `交付实施部`（cli 与 tui 两包各自定义同名常量，值必须完全一致）。
- Go 版本 1.27.5；不新增依赖；遵循既有测试风格（Go 原生 testing，无第三方断言库）。

## Review Focus

1. 超长值（型号/序列号）在表格单元格内必须折行不溢出、渲染不报错 — Task 2 测试：宽值 smoke render。
2. 模块无任何配置单字段（如 psu 缺失）仍输出一行说明，不得产生空页 — Task 2 测试：缺失模块 smoke render。
3. 非法/空时间字符串必须原样回退、不得 panic — Task 1 测试：FormatTimeCN 非法输入。
4. 未压测直接出报告（TaskID 为空）时，工具编号行与日志摘要不得出现 "task-" 字样 — Task 3 测试：reportLoadStress 空状态。
5. 压测中断/失败时进度详情仍累积记录且不含任务 ID — Task 3 测试：stressProgressDetail 纯函数。

---

### Task 1: 值人性化与时间格式化（internal/report）

**Files:**
- Create: `internal/report/format.go`
- Create: `internal/report/format_test.go`
- Modify: `internal/report/sheet.go`（measurementValueText 调 humanizeBytes）

**Interfaces:**
- Produces:
  - `func humanizeBytes(value any) string`（unexported）：解析 value（float64/json.Number/int/字符串数字）为字节数，1000 进制选单位（B/KB/MB/GB/TB，<1000 → "%.0f B"），格式 `%.2f` 后去除尾零，如 `256060514304 → "256.06 GB"`、`4e12 → "4 TB"`；解析失败回退 `fmt.Sprintf("%v", value)`。
  - `func FormatTimeCN(s string) string`（exported）：`time.Parse(time.RFC3339, s)` 成功 → `t.Format("2006年01月02日 15:04:05")`（保持原 offset，不转 Local）；失败/空 → 原样返回 s。

- [ ] **Step 1: Write the failing test** — `internal/report/format_test.go`：`TestHumanizeBytes`（用例：float64(256060514304)→"256.06 GB"、float64(4096)→"4.10 KB"、float64(4e12)→"4 TB"、json.Number("960")→"960 B"、"bad"→"bad"）与 `TestFormatTimeCN`（`"2026-12-22T18:36:49+08:00"`→`"2026年12月22日 18:36:49"`、`"2026-12-22T10:00:00Z"`→`"2026年12月22日 10:00:00"`、`"abc"`→`"abc"`、`""`→`""`）。

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/report/ -run 'TestHumanizeBytes|TestFormatTimeCN' -v`
Expected: FAIL（undefined: humanizeBytes / FormatTimeCN）

- [ ] **Step 3: Implement both funcs in `internal/report/format.go`**

humanizeBytes 的数值解析顺序：float64 → json.Number → int64 → 字符串 ParseFloat。单位表：B/KB/MB/GB/TB，阈值 1e3/1e6/1e9/1e12。

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/report/ -run 'TestHumanizeBytes|TestFormatTimeCN' -v`
Expected: PASS

- [ ] **Step 5: Modify `measurementValueText`（internal/report/sheet.go:250-260）**：`m.Unit == "B"` 时 text = humanizeBytes(m.Value) 且不再追加单位；其余逻辑不变。跑 `go test ./internal/report/ ./internal/cli/ -count=1` 全绿。

- [ ] **Step 6: Commit**

```bash
git add internal/report/format.go internal/report/format_test.go internal/report/sheet.go
git commit -m "report: 值人性化（B→GB/TB）与中文时间格式化"
```

### Task 2: PDF 渲染器（internal/pdf/render.go）

**Files:**
- Modify: `internal/pdf/render.go`
- Modify: `internal/pdf/pdf_test.go`

**Interfaces:**
- Consumes: 无（本任务不改 ReportInput 类型）
- Produces:
  - `func (d *pageDoc) writeAtX(x float64, text string, size float64, col rgb)`：现 writeAt（render.go:212-233）改造为调用 writeAtX(d.margin, …)。
  - `func (d *pageDoc) table(cols []string, widths []float64, rows [][]string, size float64)`：表头浅灰底（填充色 rgb{238,241,246}）+ colTitle 文字；每行按列宽 wrapLines 折行，行高 = max 折行数 × size×1.55，跨页前 ensure(行高+表头高) 并在新页重画表头；行间画 0.6pt 浅灰横线；单元格水平留 4pt 内边距，文本经 writeAtX 混排渲染。

- [ ] **Step 1: Write the failing test** — `internal/pdf/pdf_test.go` 新增 `TestRenderHardwareTableSmoke`：构造 fullInput() 后追加 3 条超长值 item（60+ 字符型号、含 CJK+ASCII 混排、value 为空一条），Render 成功且文件 >5000 字节；再构造仅 bmc 模块（ModuleStatuses 仅 bmc=Missing、Sheet 空）渲染成功。两例 Render 均不得 error（表格折行/缺失模块路径）。

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/pdf/ -run TestRenderHardwareTableSmoke -v`
Expected: FAIL 或渲染崩（当前 bullet 版对超长行也存活，若 PASS 则检查断言是否有意义，改为断言文件体积与 `%PDF-`/`%%EOF`，然后进入 Step 3；此测试真正的价值是表格改版后仍存活——测试先行固定行为面）

- [ ] **Step 3: Implement `writeAtX` 重构与 `table` 助手 in `internal/pdf/render.go`**

writeAtX = writeAt 的 x 参数化；table 的列宽由调用方传入总宽 `d.pageW-2*d.margin` 的比例数组。不触碰字体加载与 splitRuns/measureWidth/wrapLines。

- [ ] **Step 4: Modify `Render`（render.go:47-57）**：仅保留 `renderCover` 后的 `d.newPage()`；renderHardware/renderStress/renderCompare/renderAnomalies/renderNotes 之间连续排版不换页。

- [ ] **Step 5: Modify `renderHardware`（render.go:314-372）**：每模块 items 非空时以 `d.table([]string{"字段","值","状态"}, widths{0.30,0.50,0.20}, rows, 9.5)` 渲染，行数据 `{it.Field, value, it.Status.Label()}`（value 空 → "（无可信值）"）；模块头 `d.subHeading` 保持；无 items 模块的"（未提取到配置单字段）"一行保持原样。

- [ ] **Step 6: Modify `renderStress`（render.go:374-464）**：工具列表改为 `d.bullet(fmt.Sprintf("%d/%d %s · %s · %s", i+1, len(in.StressTools), tool.Name, 时长文本, params), 10, colBody)`，时长文本 = DurationSec>0 ? fmt.Sprintf("%d 秒", DurationSec) : "默认时长"；删除"任务 ID："整行（render.go:390-395 仅保留"任务记录："行）；render.go:414 与 :461 的 `stress/temp-*.csv`、`stress/xid-*.txt` 字样替换为"（原始记录归档于证据包）"。

- [ ] **Step 7: Modify `renderNotes`（render.go:519-520）**：签名行改为 `经办部门：交付实施部    复核结论：____________    日期：____________`。

- [ ] **Step 8: Run all pdf tests**

Run: `go test ./internal/pdf/ -count=1 -v`
Expected: 全 PASS（含既有 TestRenderPDFHeaderAndSixChapters/TestRenderPDFEmbedsBothFonts/TestRenderMinimalAndEmptyInput）

- [ ] **Step 9: Commit**

```bash
git add internal/pdf/render.go internal/pdf/pdf_test.go
git commit -m "pdf: 分章连续排版、硬件表格、去任务ID、部门落款"
```

### Task 3: 构建层清洗与压测详情去 ID（internal/cli）

**Files:**
- Modify: `internal/cli/report_cmd.go`
- Modify: `internal/cli/stress_plan.go`
- Modify: `internal/cli/report_cmd_test.go`

**Interfaces:**
- Produces:
  - `func buildReportInput(rep *contract.Report, state *contract.DeliveryState, sheet *contract.ConfigSheet, anomalies []contract.Anomaly, unverified []string, stress reportStressArtifacts, compareRows []pdf.CompareRow, compareNote string, now time.Time) pdf.ReportInput`（internal/cli/report_cmd.go）：Device 按值拷贝并 `CollectedAt = report.FormatTimeCN(rep.Device.CollectedAt)`；Verdict/Reason 保持现有 fallback（"未复核"/""）；`Reviewer = "交付实施部"`（无论 state.Review 是否为空——空时 verdict "未复核" 不变）；ReviewedAt/GeneratedAt 均 `report.FormatTimeCN(...)`；其余字段直传。runReport 改为调用它。
  - `func stressProgressDetail(planName string, done []string) string`（internal/cli/stress_plan.go）：`"计划 %s；" + strings.Join(done, "、")`，done 元素为 `"%s（%s）"`（工具名, 状态 Label）。

- [ ] **Step 1: Write the failing test** — `internal/cli/report_cmd_test.go` 新增 `TestReportLoadStressCleansTaskIDs`：构造临时 runDir（stress/temp-task-x.csv 两行、stress/xid-task-x.txt 一行含 NVRM Xid 条数）、state（Phases[stress].TaskID="task-x"、Detail 任意）、plan（单工具 gpuburn 90s），调用 reportLoadStress；断言：LogSummaries 与 XidSummary 中不含 `"task-"`、不含 `"stress/"`；art.TaskID 仍 == "task-x"（仅展示清洗，内部保留）；art.Tools 长度 1。另新增 `TestBuildReportInputFormatsTimesAndReviewer`：rep.Device.CollectedAt="2026-12-22T10:00:00Z"、state.Review{ReviewedAt:"2026-12-22T18:36:49+08:00"}，now=固定时间，断言 in.Device.CollectedAt=="2026年12月22日 10:00:00"、in.ReviewedAt=="2026年12月22日 18:36:49"、in.GeneratedAt 含"年"、in.Reviewer=="交付实施部"。另新增 `TestStressProgressDetail`：两个 done 元素 → `"计划 P；gpu_burn（已完成）、gpuburn（已完成）"`。

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/cli/ -run 'TestReportLoadStressCleansTaskIDs|TestBuildReportInputFormatsTimesAndReviewer|TestStressProgressDetail' -v`
Expected: FAIL（undefined）

- [ ] **Step 3: Implement `buildReportInput` + clean summaries in `report_cmd.go`**

reportLoadStress 中三处摘要改为：温度采样 `"温度/功耗采样 %d 条（原始 CSV 归档于证据包）"`；Xid `"NVRM Xid 记录 %d 条（原始记录归档于证据包）"`；XidSummary 改为 `"发现 NVRM Xid 记录 %d 条。"` / `"未发现 NVRM Xid 记录。"`（去掉 filepath.Base 展示，读取路径逻辑不动）。runReport 的 input 构造段（report_cmd.go:121-150）替换为 buildReportInput 调用。

- [ ] **Step 4: Implement `stressProgressDetail` + detail 累积 in `stress_plan.go`**

runGPUStressPlan 循环（stress_plan.go:274 附近）：声明 `done := []string{}`，每次 finishStressTask 后 `done = append(done, fmt.Sprintf("%s（%s）", name, final.Status.Label()))`；interrupted 分支与失败分支在 return 前调用 `markStressPhaseDone(rt, opts, final, stressProgressDetail(plan.Profile.Name, done))`；循环结束后把最后一次 markStressPhaseDone 的 detail 也换为该函数。删除 detail 中的 `final.ID`（当前格式 `计划 %s 工具 %d/%d：任务 %s（%s）`）。

- [ ] **Step 5: Run cli tests**

Run: `go test ./internal/cli/ -count=1`
Expected: 全 PASS（若既有用例断言旧 detail 格式/旧摘要文案，按新文案更新断言，不放松语义）

- [ ] **Step 6: Commit**

```bash
git add internal/cli/report_cmd.go internal/cli/stress_plan.go internal/cli/report_cmd_test.go
git commit -m "cli: 构建层清洗任务ID与时间，压测详情去ID"
```

### Task 4: 复核落款统一"交付实施部"（CLI + TUI）

**Files:**
- Modify: `internal/cli/review_cmd.go`
- Modify: `internal/cli/second_collect_review_test.go`
- Modify: `internal/tui/review.go`
- Modify: `internal/tui/review_test.go`
- Modify: `internal/tui/flow_integration_test.go`

**Interfaces:**
- Produces: 各包内 `const reviewerDept = "交付实施部"`（cli 与 tui 各自定义，值一致）。CLI 的 `runReview` 不再读入经办人（Reviewer 固定 reviewerDept）；TUI reviewPage 的 `reviewer` 字段在 newReviewPage 初始化为 reviewerDept 且不再有 reviewer 输入模式。

- [ ] **Step 1: Write the failing tests**

  - `internal/cli/second_collect_review_test.go`：改 `TestRunReviewInputsRecordState`——输入流只含结论与理由两行，断言 `state.Review.Reviewer == "交付实施部"`；改 `TestRunReviewRejectsMissingInputs`——删除"空经办人"子用例，保留结论类拒绝路径。
  - `internal/tui/review_test.go`：删除经 reviewer 输入模式填写"张三"的用例路径，断言提交后 `comp.review.Reviewer == "交付实施部"`；新增用例：新页面初始 `p.reviewer == "交付实施部"`。
  - `internal/tui/flow_integration_test.go:267`：期望 Reviewer 从 "张三" 改为 "交付实施部"，并删除驱动 reviewer 输入模式的按键序列。

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/cli/ -run 'TestRunReview' -v && go test ./internal/tui/ -run 'Review|Flow' -v`
Expected: FAIL（旧实现仍读入姓名/"张三"）

- [ ] **Step 3: Implement CLI in `review_cmd.go`**

删除 runReview 中 promptRequiredLine 经办人段（review_cmd.go:51-60）；`rec.Reviewer = reviewerDept`；detail/输出文案"经办人: %s"保留（值为交付实施部）。

- [ ] **Step 4: Implement TUI in `review.go`**

newReviewPage 设 `p.reviewer = reviewerDept`；删除 confirmInput 的 "reviewer" 分支（review.go:294-302）；删除打开 reviewer 输入的按键绑定与视图提示（"e 输入经办人"/"经办人未填写"等文案，实现时 grep `openInput("reviewer"` 与 `reviewer` 定位全部触点）；submit() 的空经办人检查（review.go:319-322）改为直接使用 p.reviewer。

- [ ] **Step 5: Run cli+tui tests**

Run: `go test ./internal/cli/ ./internal/tui/ -count=1`
Expected: 全 PASS

- [ ] **Step 6: Commit**

```bash
git add internal/cli/review_cmd.go internal/cli/second_collect_review_test.go internal/tui/review.go internal/tui/review_test.go internal/tui/flow_integration_test.go
git commit -m "review: 落款统一交付实施部，CLI/TUI 不再录入个人姓名"
```

### Task 5: 全量回归与真机复验

**Files:** 无新增（必要时修回归）

- [ ] **Step 1: 全量静态与单测**

Run: `gofmt -l internal/ && go vet ./... && go test ./... -count=1`
Expected: gofmt 无输出；vet 与全部包测试 PASS

- [ ] **Step 2: 重新生成 001 报告**（复用 /var/lib/aisuan 下既有 run-001，若已破坏则重跑六分区）

Run: `/tmp/aisuan report`（或 make build 后的二进制）
Expected: 生成 report.pdf，输出无任务 ID 相关文案

- [ ] **Step 3: pdftotext 人工核验**

Run: `pdftotext <run>/report.pdf - | head -100`
Expected：①封面出现 `经办人：交付实施部`、`2026年X月X日 HH:MM:SS`；②硬件清单出现表格式三列内容与 `256.06 GB` 类人性化值；③全文无 `task-` 前缀与 `stress/temp-`/`stress/xid-` 文件名；④无仅一行内容的空白页（`pdftotext` 按页抽检每页字符数）。

- [ ] **Step 4: Commit any regression fixes**

```bash
git add -A && git commit -m "fix: 报告呈现回归修复"
```
