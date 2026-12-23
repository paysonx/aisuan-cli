package tui

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/stress"
)

// toolFormField 描述参数表单中的一个字段或"开始测试"按钮。
type toolFormField struct {
	key   string // 稳定键：gpu_ids/duration_sec/timeout_min/level/doubles/tensor_cores/start
	label string
	kind  string // "text" / "bool" / "start"
}

// toolFormModel 是单个测试工具的参数表单模型。
type toolFormModel struct {
	tool  string // 类型名
	label string // 显示名

	gpuIDs      string
	durationSec string
	timeoutMin  string
	dcgmLevel   string
	doubles     bool
	tensorCores bool

	fields     []toolFormField
	cursor     int
	editing    bool
	confirming bool
	submitting bool

	fieldErr string // 绑定字段的校验错误
	errField string // 出错字段键（空=无）
	startErr string // 启动失败完整错误

	backend Backend
	token   uint64
}

// toolStartMsg 是 StartTestTool 异步完成消息；form 标识页面实例，token 标识启动序号。
type toolStartMsg struct {
	form   *toolFormModel
	token  uint64
	taskID string
	err    error
}

// buildToolFields 按工具返回字段集合（固定顺序，"开始测试"恒在末尾）。
func buildToolFields(tool string) []toolFormField {
	switch tool {
	case "gpuburn":
		return []toolFormField{
			{"gpu_ids", "GPU 编号（逗号分隔，留空=全部）", "text"},
			{"duration_sec", "时长（秒，留空=工具默认）", "text"},
			{"timeout_min", "超时（分钟，0=不限制）", "text"},
			{"doubles", "双精度测试 (-d)", "bool"},
			{"tensor_cores", "Tensor Core 测试 (-tc)", "bool"},
			{"start", "开始测试", "start"},
		}
	case "nvbandwidth", "nccl-test":
		return []toolFormField{
			{"gpu_ids", "GPU 编号（逗号分隔，留空=全部）", "text"},
			{"timeout_min", "超时（分钟，0=不限制）", "text"},
			{"start", "开始测试", "start"},
		}
	case "dcgm":
		return []toolFormField{
			{"gpu_ids", "GPU 编号（逗号分隔，留空=全部）", "text"},
			{"level", "诊断级别（1-4）", "text"},
			{"timeout_min", "超时（分钟，0=不限制）", "text"},
			{"start", "开始测试", "start"},
		}
	case "fieldiag":
		return []toolFormField{
			{"timeout_min", "超时（分钟，0=不限制）", "text"},
			{"start", "开始测试", "start"},
		}
	default:
		return nil
	}
}

// newToolFormModel 构造工具表单（默认值：GPU 空、时长空、超时 0、开关关、dcgm 级别 4）。
func newToolFormModel(tool string, backend Backend) *toolFormModel {
	m := &toolFormModel{
		tool:       tool,
		label:      toolMenuLabel(tool),
		timeoutMin: "0",
		backend:    backend,
	}
	if tool == "dcgm" {
		m.dcgmLevel = "4"
	}
	m.fields = buildToolFields(tool)
	return m
}

func (m *toolFormModel) fieldValue(key string) string {
	switch key {
	case "gpu_ids":
		return m.gpuIDs
	case "duration_sec":
		return m.durationSec
	case "timeout_min":
		return m.timeoutMin
	case "level":
		return m.dcgmLevel
	default:
		return ""
	}
}

func (m *toolFormModel) setFieldValue(key, v string) {
	switch key {
	case "gpu_ids":
		m.gpuIDs = v
	case "duration_sec":
		m.durationSec = v
	case "timeout_min":
		m.timeoutMin = v
	case "level":
		m.dcgmLevel = v
	}
}

func (m *toolFormModel) toggleBool(key string) {
	switch key {
	case "doubles":
		m.doubles = !m.doubles
	case "tensor_cores":
		m.tensorCores = !m.tensorCores
	}
}

func (m *toolFormModel) boolValue(key string) bool {
	switch key {
	case "doubles":
		return m.doubles
	case "tensor_cores":
		return m.tensorCores
	default:
		return false
	}
}

func (m *toolFormModel) clearFieldErr() {
	m.fieldErr = ""
	m.errField = ""
}

// formFieldError 携带出错字段键，便于表单在具体字段位置显示错误。
type formFieldError struct {
	field string
	err   error
}

func (e *formFieldError) Error() string { return e.err.Error() }
func (e *formFieldError) Unwrap() error { return e.err }

func fieldErrorf(field string, err error) error {
	return &formFieldError{field: field, err: err}
}

// fieldOf 返回错误携带的字段键；无则空字符串。
func fieldOf(err error) string {
	var fe *formFieldError
	if errors.As(err, &fe) {
		return fe.field
	}
	return ""
}

// parsePositiveSeconds 与 CLI 相同：仅 ASCII 数字、>0。
func parsePositiveSeconds(s string) (int, error) {
	if s == "" {
		return 0, fmt.Errorf("时长必须为正整数（秒）: %q", s)
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("时长必须为正整数（秒）: %q", s)
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("时长必须为正整数（秒）: %q", s)
	}
	return n, nil
}

// parseDCGMLevel 与 CLI 相同：仅整数 1-4。
func parseDCGMLevel(s string) (int, error) {
	n, err := parsePositiveSeconds(s)
	if err != nil || n > 4 {
		return 0, fmt.Errorf("诊断级别必须为 1-4 的整数: %q", s)
	}
	return n, nil
}

// parseTimeoutMin 解析超时分钟：空等价 0，负数拒绝（与 CLI 一致），非负整数。
func parseTimeoutMin(s string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	if strings.HasPrefix(s, "-") {
		return 0, errors.New("超时时间不能为负数")
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("超时时间必须为非负整数: %q", s)
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("超时时间必须为非负整数: %q", s)
	}
	return n, nil
}

// validateToolForm 校验表单并构造 TestToolRequest（纯函数，便于表驱动测试）。
// 错误携带字段键（fieldOf）；不把原始字符串写入请求，最终参数由后端 Params() 构造。
func validateToolForm(m *toolFormModel) (TestToolRequest, error) {
	var req TestToolRequest
	req.Tool = m.tool

	if m.tool == "fieldiag" {
		req.GPUIds = []int{} // fieldiag 不发送 GPU 编号
	} else {
		ids, err := stress.ParseGPUIDs(m.gpuIDs)
		if err != nil {
			return req, fieldErrorf("gpu_ids", err)
		}
		if ids == nil {
			ids = []int{}
		}
		req.GPUIds = ids
	}

	timeout, err := parseTimeoutMin(m.timeoutMin)
	if err != nil {
		return req, fieldErrorf("timeout_min", err)
	}
	req.TimeoutMin = timeout

	switch m.tool {
	case "gpuburn":
		req.Doubles = m.doubles
		req.TensorCores = m.tensorCores
		if m.durationSec != "" {
			sec, err := parsePositiveSeconds(m.durationSec)
			if err != nil {
				return req, fieldErrorf("duration_sec", err)
			}
			req.DurationSec = &sec
		}
	case "dcgm":
		level, err := parseDCGMLevel(m.dcgmLevel)
		if err != nil {
			return req, fieldErrorf("level", err)
		}
		req.DCGMLevel = level
	}
	return req, nil
}

// HandleEsc 实现 escHandler：提交中切页被禁用；确认/编辑态先取消；否则返回工具列表。
func (m *toolFormModel) HandleEsc() (bool, tea.Cmd) {
	if m.submitting {
		return true, nil // 提交中禁用切页
	}
	if m.confirming {
		m.confirming = false
		return true, nil
	}
	if m.editing {
		m.editing = false
		return true, nil
	}
	return false, nil
}

// Update 处理表单按键（确认/提交/编辑/导航分态）。
func (m *toolFormModel) Update(msg tea.Msg) (*toolFormModel, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	switch {
	case m.submitting:
		return m, nil
	case m.confirming:
		return m.updateConfirm(key)
	case m.editing:
		return m.updateEditing(key)
	default:
		return m.updateNavigate(key)
	}
}

func (m *toolFormModel) updateConfirm(key tea.KeyMsg) (*toolFormModel, tea.Cmd) {
	switch key.String() {
	case "y":
		m.confirming = false
		return m, m.start()
	case "n", "enter":
		m.confirming = false
		return m, nil
	}
	return m, nil
}

func (m *toolFormModel) updateEditing(key tea.KeyMsg) (*toolFormModel, tea.Cmd) {
	f := m.fields[m.cursor]
	switch key.String() {
	case "enter":
		m.editing = false
		return m, nil
	case "backspace":
		r := []rune(m.fieldValue(f.key))
		if len(r) > 0 {
			m.setFieldValue(f.key, string(r[:len(r)-1]))
		}
		return m, nil
	default:
		if key.Type == tea.KeyRunes {
			m.setFieldValue(f.key, m.fieldValue(f.key)+key.String())
		}
		return m, nil
	}
}

func (m *toolFormModel) updateNavigate(key tea.KeyMsg) (*toolFormModel, tea.Cmd) {
	switch key.String() {
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
		m.clearFieldErr()
		return m, nil
	case "down", "j":
		if m.cursor < len(m.fields)-1 {
			m.cursor++
		}
		m.clearFieldErr()
		return m, nil
	case "enter":
		return m.activate()
	case " ":
		if m.fields[m.cursor].kind == "bool" {
			m.toggleBool(m.fields[m.cursor].key)
			m.clearFieldErr()
		}
		return m, nil
	}
	return m, nil
}

func (m *toolFormModel) activate() (*toolFormModel, tea.Cmd) {
	f := m.fields[m.cursor]
	switch f.kind {
	case "text":
		m.editing = true
		m.clearFieldErr()
	case "bool":
		m.toggleBool(f.key)
		m.clearFieldErr()
	case "start":
		return m.tryStart()
	}
	return m, nil
}

// tryStart 同步校验；通过后进入内联确认（默认取消）。
func (m *toolFormModel) tryStart() (*toolFormModel, tea.Cmd) {
	if _, err := validateToolForm(m); err != nil {
		m.fieldErr = err.Error()
		m.errField = fieldOf(err)
		m.startErr = ""
		return m, nil
	}
	m.clearFieldErr()
	m.startErr = ""
	m.confirming = true
	return m, nil
}

// start 递增 token 并异步启动；提交中禁用重复提交。
func (m *toolFormModel) start() tea.Cmd {
	req, err := validateToolForm(m)
	if err != nil {
		m.startErr = err.Error()
		return nil
	}
	m.token++
	token := m.token
	m.submitting = true
	return func() tea.Msg {
		taskID, err := m.backend.StartTestTool(context.Background(), req)
		return toolStartMsg{form: m, token: token, taskID: taskID, err: err}
	}
}

// View 渲染参数表单。
func (m *toolFormModel) View(width, height int) string {
	var b strings.Builder
	b.WriteString(sectionStyle.Render("测试工具 › "+m.label) + "\n\n")
	for i, f := range m.fields {
		cursor := "  "
		if i == m.cursor {
			cursor = selectedStyle.Render("❯ ")
		}
		row := cursor + m.renderField(f, i == m.cursor)
		if i == m.cursor {
			row = selectedStyle.Render(row)
		}
		b.WriteString(row + "\n")
		if m.errField == f.key && m.fieldErr != "" {
			b.WriteString("   " + errorStyle.Render(m.fieldErr) + "\n")
		}
	}
	if m.confirming {
		b.WriteString("\n" + warnStyle.Render("确认开始？ y 确认 / n 取消") + "\n")
	}
	if m.submitting {
		b.WriteString("\n" + noticeStyle.Render("正在预检并启动任务…") + "\n")
	}
	if m.startErr != "" {
		b.WriteString("\n" + errorStyle.Render(m.startErr) + "\n")
	}
	b.WriteString("\n" + footerStyle.Render(m.footerText()))
	return b.String()
}

func (m *toolFormModel) renderField(f toolFormField, focused bool) string {
	switch f.kind {
	case "text":
		val := m.fieldValue(f.key)
		if m.editing && focused {
			val += "█"
		}
		return fmt.Sprintf("%s: [%s]", f.label, val)
	case "bool":
		on := "关"
		if m.boolValue(f.key) {
			on = "开"
		}
		return fmt.Sprintf("%s: [%s]", f.label, on)
	case "start":
		return f.label
	default:
		return f.label
	}
}

func (m *toolFormModel) footerText() string {
	switch {
	case m.editing:
		return "输入中 · Enter 结束编辑 · Backspace 退格 · Esc 取消编辑"
	case m.confirming:
		return "y 确认 · n/Enter/Esc 取消"
	case m.submitting:
		return "正在预检并启动任务…"
	default:
		return "↑/↓ 或 j/k 选择 · Enter 编辑/开始 · 空格 切换开关 · Esc 返回"
	}
}

// taskLogModel 是任务日志页的最小模型：Task 8 仅渲染标题、启动提示与加载态；
// Task 9 在此接入完整日志读取、滚动与取消逻辑。
type taskLogModel struct {
	title   string
	origin  screen // Esc 返回来源页面
	notice  string // 启动成功提示（任务 ID 与历史日志入口）
	loading bool
}

// View 渲染任务日志页占位。
func (m *taskLogModel) View(width, height int) string {
	var b strings.Builder
	b.WriteString(sectionStyle.Render(m.title) + "\n\n")
	if m.notice != "" {
		b.WriteString(okStyle.Render(m.notice) + "\n\n")
	}
	if m.loading {
		b.WriteString(noticeStyle.Render("状态: 加载中…") + "\n")
	}
	b.WriteString("\n" + footerStyle.Render("Esc 返回"))
	return b.String()
}
