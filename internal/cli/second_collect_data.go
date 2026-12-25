package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/task"
)

// Xid 检查状态与数据源常量。
const (
	XidStatusClean    = "clean"
	XidStatusFound    = "found"
	XidStatusFailed   = "failed"
	XidStatusSkipped  = "skipped"
	XidStatusNotRun   = "not_run"
	XidSourceAuto     = "auto"
	XidSourceDmesg    = "dmesg"
	XidSourceJournal  = "journalctl"
	secondMetaVersion = "1.0"
)

// validXidSource 判断 --xid-source 的取值是否受支持。
func validXidSource(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case XidSourceAuto, XidSourceDmesg, XidSourceJournal:
		return true
	default:
		return false
	}
}

func normalizeXidSource(s string) string {
	v := strings.ToLower(strings.TrimSpace(s))
	if v == "" {
		return XidSourceAuto
	}
	return v
}

// xidCommandResult 是一次 Xid 数据源命令执行的结果，记录实际使用的数据源与错误。
type xidCommandResult struct {
	Source   string
	Command  string
	Output   string
	ExitCode int
	Err      error
}

// xidCheckSnapshot 是 collect-2/xid-check.json 的结构，表达压测后全系统 Xid 检查结果。
type xidCheckSnapshot struct {
	SchemaVersion      string   `json:"schema_version"`
	Status             string   `json:"status"`
	Source             string   `json:"source,omitempty"`
	Command            string   `json:"command,omitempty"`
	CheckedAt          string   `json:"checked_at,omitempty"`
	ExitCode           int      `json:"exit_code,omitempty"`
	Error              string   `json:"error,omitempty"`
	Reason             string   `json:"reason,omitempty"`
	BaselineAvailable  bool     `json:"baseline_available"`
	BaselineCount      int      `json:"baseline_count"`
	BaselineCapturedAt string   `json:"baseline_captured_at,omitempty"`
	BaselineError      string   `json:"baseline_error,omitempty"`
	CurrentCount       int      `json:"current_count"`
	FilteredCount      int      `json:"filtered_count"`
	NewCount           int      `json:"new_count"`
	NewLines           []string `json:"new_lines"`
}

// xidBaseline 是压测开始前记录的 NVRM Xid 基线（<run>/stress/xid-baseline.json）。
type xidBaseline struct {
	SchemaVersion string   `json:"schema_version"`
	Status        string   `json:"status"`
	CapturedAt    string   `json:"captured_at,omitempty"`
	Source        string   `json:"source,omitempty"`
	Command       string   `json:"command,omitempty"`
	ExitCode      int      `json:"exit_code,omitempty"`
	Error         string   `json:"error,omitempty"`
	Count         int      `json:"count"`
	Lines         []string `json:"lines,omitempty"`
}

// secondCollectECC 是二次采集 ECC 快照的元数据。
type secondCollectECC struct {
	Status     string `json:"status"`
	CapturedAt string `json:"captured_at,omitempty"`
	GPUs       int    `json:"gpus"`
	Command    string `json:"command"`
	Note       string `json:"note,omitempty"`
	Error      string `json:"error,omitempty"`
}

// secondCollectMeta 是 collect-2/second-collect.json 的结构，统一归档二次采集的 ECC/Xid 业务数据。
type secondCollectMeta struct {
	SchemaVersion   string                `json:"schema_version"`
	MachineID       string                `json:"machine_id"`
	MachineIDSource string                `json:"machine_id_source"`
	RunDir          string                `json:"run_dir"`
	Mode            contract.Mode         `json:"mode"`
	Mock            bool                  `json:"mock"`
	GPUStatus       contract.ModuleStatus `json:"gpu_status,omitempty"`
	CollectedAt     string                `json:"collected_at"`
	ECC             secondCollectECC      `json:"ecc"`
	Xid             xidCheckSnapshot      `json:"xid"`
}

// runXidCommand 执行压测后 Xid 数据采集：auto 先尝试 dmesg，失败后回退 journalctl -k。
func runXidCommand(ctx context.Context, rt *runtime, source string) xidCommandResult {
	if ctx == nil {
		ctx = context.Background()
	}
	src := normalizeXidSource(source)
	runOne := func(kind string) xidCommandResult {
		var argv []string
		var label string
		switch kind {
		case XidSourceJournal:
			argv = []string{"journalctl", "-k", "-b", "--no-pager", "-o", "short-iso"}
			label = "journalctl -k -b --no-pager -o short-iso"
		default:
			argv = []string{"dmesg"}
			label = "dmesg"
		}
		res := xidCommandResult{Source: kind, Command: label}
		if rt == nil || rt.Exec == nil {
			res.ExitCode = -1
			res.Err = fmt.Errorf("未配置命令执行器，无法执行 %s", label)
			return res
		}
		stdout, code, err := rt.Exec.Run(ctx, argv, "", nil)
		res.Output = stdout
		res.ExitCode = code
		switch {
		case err != nil:
			res.Err = fmt.Errorf("执行 %s 失败: %w", label, err)
		case code != 0:
			detail := strings.TrimSpace(stdout)
			if detail == "" {
				detail = "无输出"
			}
			res.Err = fmt.Errorf("%s 退出码 %d: %s", label, code, compactPlanError(detail))
		}
		return res
	}
	switch src {
	case XidSourceDmesg, XidSourceJournal:
		return runOne(src)
	default:
		first := runOne(XidSourceDmesg)
		if first.Err == nil {
			return first
		}
		second := runOne(XidSourceJournal)
		if second.Err == nil {
			return second
		}
		return xidCommandResult{
			Source:   XidSourceAuto,
			Command:  "dmesg / journalctl -k -b --no-pager -o short-iso",
			ExitCode: second.ExitCode,
			Err:      fmt.Errorf("dmesg 失败（%v）；回退 journalctl 失败（%v）", first.Err, second.Err),
		}
	}
}

// captureXidBaseline 在压测开始前记录全系统 NVRM Xid 基线；采集失败也落盘状态，不返回命令错误。
func captureXidBaseline(ctx context.Context, rt *runtime, runDir, source string) error {
	now := currentTime(rt).Format(time.RFC3339)
	res := runXidCommand(ctx, rt, source)
	base := xidBaseline{
		SchemaVersion: secondMetaVersion,
		Status:        "ok",
		CapturedAt:    now,
		Source:        res.Source,
		Command:       res.Command,
		ExitCode:      res.ExitCode,
	}
	if res.Err != nil {
		base.Status = "failed"
		base.Error = res.Err.Error()
		base.Lines = []string{}
	} else {
		base.Lines = extractNVRNXids(res.Output)
		if base.Lines == nil {
			base.Lines = []string{}
		}
		base.Count = len(base.Lines)
	}
	if err := delivery.WriteJSON(delivery.XidBaselinePath(runDir), base); err != nil {
		return fmt.Errorf("写入压测前 Xid 基线失败: %w", err)
	}
	return nil
}

// readXidBaseline 读取压测前 Xid 基线；文件不存在返回 (nil, nil)。
func readXidBaseline(runDir string) (*xidBaseline, error) {
	path := delivery.XidBaselinePath(runDir)
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var base xidBaseline
	if err := delivery.ReadJSON(path, &base); err != nil {
		return nil, err
	}
	return &base, nil
}

// diffXidLines 从当前匹配行中扣减基线已出现的行（按出现次数），返回压测后新增行。
func diffXidLines(current, baseline []string) []string {
	counts := make(map[string]int, len(baseline))
	for _, line := range baseline {
		counts[line]++
	}
	out := make([]string, 0, len(current))
	for _, line := range current {
		if counts[line] > 0 {
			counts[line]--
			continue
		}
		out = append(out, line)
	}
	return out
}

// xidSnapshotLabel 返回 Xid 检查状态的中文标签。
func xidSnapshotLabel(s xidCheckSnapshot) string {
	switch s.Status {
	case XidStatusClean:
		return "无异常（未发现压测后 NVRM Xid）"
	case XidStatusFound:
		return fmt.Sprintf("发现压测后 NVRM Xid %d 条", s.NewCount)
	case XidStatusFailed:
		return "Xid 检查失败"
	case XidStatusSkipped:
		return "已跳过（未执行 Xid 检查）"
	default:
		return "未检查"
	}
}

// performSecondCollectXid 执行压测后全系统 Xid 检查并写入 collect-2/xid-check.json。
// mock/no-xid 情况下写入 skipped 快照；Xid 命令采集失败写入 failed 快照且不返回 I/O 错误。
func performSecondCollectXid(ctx context.Context, rt *runtime, runDir, source string, opts secondCollectOptions) (xidCheckSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	now := currentTime(rt).Format(time.RFC3339)
	snap := xidCheckSnapshot{
		SchemaVersion: secondMetaVersion,
		Status:        XidStatusSkipped,
		CheckedAt:     now,
		NewLines:      []string{},
	}
	skip := func(reason string) (xidCheckSnapshot, error) {
		snap.Reason = reason
		snap.NewLines = []string{}
		if err := writeXidCheckSnapshot(runDir, &snap); err != nil {
			return snap, err
		}
		return snap, nil
	}
	if opts.Mock {
		return skip("模拟模式不执行压测后 Xid 检查")
	}
	if opts.NoXid {
		return skip("已按 --no-xid 跳过压测后 Xid 检查")
	}
	res := runXidCommand(ctx, rt, source)
	snap.Source = res.Source
	snap.Command = res.Command
	snap.ExitCode = res.ExitCode
	if res.Err != nil {
		snap.Status = XidStatusFailed
		snap.Error = res.Err.Error()
		if err := writeXidCheckSnapshot(runDir, &snap); err != nil {
			return snap, err
		}
		return snap, nil
	}
	var baselineLines []string
	if base, err := readXidBaseline(runDir); err != nil {
		snap.BaselineError = err.Error()
	} else if base != nil {
		snap.BaselineCount = base.Count
		snap.BaselineCapturedAt = base.CapturedAt
		if base.Status == "ok" {
			snap.BaselineAvailable = true
			baselineLines = base.Lines
		} else {
			snap.BaselineError = "压测前基线采集失败：" + strings.TrimSpace(base.Error)
		}
	}
	current := extractNVRNXids(res.Output)
	snap.CurrentCount = len(current)
	newLines := current
	if snap.BaselineAvailable {
		newLines = diffXidLines(current, baselineLines)
	}
	if newLines == nil {
		newLines = []string{}
	}
	snap.NewLines = newLines
	snap.NewCount = len(newLines)
	snap.FilteredCount = snap.CurrentCount - snap.NewCount
	if snap.NewCount > 0 {
		snap.Status = XidStatusFound
	} else {
		snap.Status = XidStatusClean
	}
	if err := writeXidCheckSnapshot(runDir, &snap); err != nil {
		return snap, err
	}
	return snap, nil
}

func writeXidCheckSnapshot(runDir string, snap *xidCheckSnapshot) error {
	if snap == nil {
		return fmt.Errorf("写入 Xid 检查记录失败：快照为空")
	}
	if snap.NewLines == nil {
		snap.NewLines = []string{}
	}
	if err := delivery.WriteJSON(delivery.XidCheckPath(runDir), snap); err != nil {
		return fmt.Errorf("写入压测后 Xid 检查记录失败: %w", err)
	}
	return nil
}

// eccPlaceholderValue 判断 ECC 单元格是否为设备不支持/无有效值的占位内容。
func eccPlaceholderValue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "-", "n/a", "na", "not supported", "not supported.", "disabled", "unknown", "不支持", "未采集", "未找到":
		return true
	}
	return false
}

// eccMeasurementText 将 ECC 测量值转成文本，兼容内存契约与 JSON 反序列化后的 map 形态。
func eccMeasurementText(v any) string {
	switch m := v.(type) {
	case contract.Measurement:
		return measurementText(m)
	case map[string]any:
		if dec, ok := decodeMeasurementMap(m); ok {
			return measurementText(dec)
		}
	}
	if v == nil {
		return ""
	}
	return fmt.Sprintf("%v", v)
}

// summarizeECCValues 统计 GPU 记录中的 ECC 字段与有效数值，用于说明设备不支持 ECC 的情况。
func summarizeECCValues(gpus []contract.Record) (fieldCount, meaningful int) {
	countOne := func(v any) {
		fieldCount++
		switch m := v.(type) {
		case contract.Measurement:
			if m.Status != contract.StatusOK {
				return
			}
		case map[string]any:
			if dec, ok := decodeMeasurementMap(m); ok && dec.Status != contract.StatusOK {
				return
			}
		}
		text := strings.TrimSpace(eccMeasurementText(v))
		if !eccPlaceholderValue(text) {
			meaningful++
		}
	}
	for _, gpu := range gpus {
		for k, v := range gpu {
			if strings.HasPrefix(k, "ecc_") {
				countOne(v)
			}
		}
	}
	return fieldCount, meaningful
}

// evaluateSecondCollectECC 根据二次采集的 GPU 报告生成 ECC 快照元数据。
func evaluateSecondCollectECC(rep *contract.Report, mode contract.Mode, now time.Time) secondCollectECC {
	ecc := secondCollectECC{
		Status:     "captured",
		CapturedAt: now.Format(time.RFC3339),
		Command:    "nvidia-smi -q -d ECC",
	}
	gpus := reportGPUECCData(rep)
	ecc.GPUs = len(gpus)
	if mode == contract.ModeMock {
		ecc.Status = "mock"
		ecc.Note = "模拟模式数据不纳入正式报告"
		return ecc
	}
	if rep == nil {
		ecc.Status = "failed"
		ecc.Error = "GPU 二次采集报告为空"
		return ecc
	}
	mod := rep.Modules["gpu"]
	if mod == nil {
		ecc.Status = "failed"
		ecc.Error = "二次采集未返回 GPU 模块数据"
		return ecc
	}
	if mod.Status != contract.ModuleOK {
		ecc.Status = "failed"
		ecc.Error = fmt.Sprintf("GPU 模块状态为 %s（%s）", mod.Status.Label(), mod.Status)
		return ecc
	}
	for _, w := range mod.Warnings {
		if strings.Contains(w, "nvidia-smi -q -d ECC 失败") {
			ecc.Status = "failed"
			ecc.Error = strings.TrimSpace(w)
			return ecc
		}
	}
	if len(gpus) == 0 {
		ecc.Status = "failed"
		ecc.Error = "GPU 二次采集报告未包含 GPU 记录"
		return ecc
	}
	fields, meaningful := summarizeECCValues(gpus)
	if fields == 0 {
		ecc.Status = "failed"
		ecc.Error = "GPU 采集记录缺少 ECC 字段（ecc_*）"
		return ecc
	}
	if meaningful == 0 {
		ecc.Note = "设备返回 N/A/Not Supported 等原值（当前设备不支持或未启用 ECC），已照实采集"
	} else {
		ecc.Note = fmt.Sprintf("已采集 ECC 字段 %d 项，其中有效值 %d 项", fields, meaningful)
	}
	return ecc
}

// eccStatusLabel 返回二次采集 ECC 状态的中文标签。
func eccStatusLabel(ecc secondCollectECC) string {
	switch ecc.Status {
	case "captured":
		return "已采集"
	case "mock":
		return "模拟（不纳入正式报告）"
	case "failed":
		return "采集失败"
	default:
		return ecc.Status
	}
}

// readSecondCollectMeta 读取 collect-2/second-collect.json；不存在返回 (nil, nil)。
func readSecondCollectMeta(runDir string) (*secondCollectMeta, error) {
	path := delivery.SecondCollectMetaPath(runDir)
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var meta secondCollectMeta
	if err := delivery.ReadJSON(path, &meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

// secondCollectOptions 是 second-collect 的可选业务开关（面向人工/Xid 检查）。
type secondCollectOptions struct {
	NoXid  bool
	Mock   bool
	Source string
}

// activeStressTasks 返回仍处于 pending/running 的未结束压测任务。
func activeStressTasks(store *task.Store) ([]*task.Task, error) {
	if store == nil {
		return nil, fmt.Errorf("任务存储不可用，无法确认是否存在未结束的压测任务")
	}
	tasks, err := store.List()
	if err != nil {
		return nil, err
	}
	active := make([]*task.Task, 0)
	for _, t := range tasks {
		if t == nil {
			continue
		}
		if t.Status == contract.TaskPending || t.Status == contract.TaskRunning {
			active = append(active, t)
		}
	}
	return active, nil
}

// formatActiveTasks 把未结束任务格式化为简短列表。
func formatActiveTasks(tasks []*task.Task) string {
	parts := make([]string, 0, len(tasks))
	for _, t := range tasks {
		parts = append(parts, fmt.Sprintf("%s（%s %s）", t.ID, t.Type, t.Status.Label()))
	}
	return strings.Join(parts, "、")
}
