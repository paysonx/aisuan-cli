# Final Fix Report — Review Focus #5（Esc 输入态取消）

## 背景

整分支评审发现：`stressPrepPage`（Z3）与 `reviewPage`（Z5）均带文本输入态
（`inputMode`），但未实现可选的 `escHandler` 接口（`internal/tui/app.go`），
导致 `updatePage` 在输入态直接把 Esc 交给 `screenFlow`，丢弃用户未保存的页面编辑。
本次按 `tool_form.go` 既有模式补齐两页的 Esc 输入态取消。

## 变更内容

- `internal/tui/stressprep.go`：新增 `(*stressPrepPage).HandleEsc() (bool, tea.Cmd)`；
  输入态 Esc 清空 `inputMode`、`input.Blur()`、清 `errMsg` 并返回 `consumed=true`，
  非输入态返回 `false`。修正输入提示为「Enter 确认输入 · Esc 取消当前输入」。
- `internal/tui/review.go`：新增 `(*reviewPage).HandleEsc() (bool, tea.Cmd)`，语义同上，
  保留已选结论与理由。
- `internal/tui/app.go`：修正 `updateTaskLog` 的陈旧注释（Esc 先关确认、否则返回来源页；
  取消请求进行中也可离开，迟到结果由 token 守卫丢弃）。

## 测试

新增/新增断言（均在 `go test ./internal/tui` 通过）：

- `internal/tui/esc_handler_test.go`
  - `TestAppStressPrepEscCancelsInputThenReturnsFlow`（app 层：Z3 第一次 Esc 仅取消输入、
    保留已编辑时长、清除非法输入 errMsg；第二次 Esc 返回交付流程菜单）
  - `TestAppReviewEscCancelsReasonInputThenReturnsFlow`（app 层：Z5 第一次 Esc 仅取消理由输入、
    保留结论；第二次 Esc 返回交付流程菜单）
- `internal/tui/stressprep_test.go`：`TestStressPrepHandleEscOnlyInInputMode`
- `internal/tui/review_test.go`：`TestReviewHandleEscOnlyInInputMode`

## 验证

- `go test ./internal/tui` → PASS
- `go vet ./internal/tui` → 无告警
- `gofmt -l`（改动文件）→ 无输出
- `git diff --check` → 无输出

## Commit

- `134b58f` — `tui: Esc cancels input field before leaving stress-prep/review pages`
