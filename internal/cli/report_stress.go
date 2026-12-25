package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/pdf"
	"aisuan/internal/task"
)

// reportBuildStressToolReports 按压测计划顺序，为每个工具构造统一模板数据：
// 工具名称、原始命令、该工具原始压测日志（并复制进证据包）；其余采集字段仅供内部汇总。
func reportBuildStressToolReports(runDir string, plan *delivery.StressPlan, state *contract.DeliveryState, store *task.Store, legacyTaskID string, threshold float64) ([]pdf.StressToolReport, error) {
	if plan == nil || len(plan.Profile.Tools) == 0 {
		return nil, nil
	}
	stressDir := delivery.StressDir(runDir)
	if err := reportCleanRawLogs(stressDir); err != nil {
		return nil, err
	}
	refs, mapPresent, err := reportStressTaskRefs(runDir)
	if err != nil {
		return nil, err
	}
	stateTaskID := ""
	if state != nil {
		if rec, ok := state.Phases[contract.PhaseStress]; ok {
			stateTaskID = strings.TrimSpace(rec.TaskID)
		}
	}
	total := len(plan.Profile.Tools)
	out := make([]pdf.StressToolReport, 0, total)
	for i, tool := range plan.Profile.Tools {
		name := strings.TrimSpace(tool.Name)
		displayName := name
		if displayName == "" {
			displayName = "未命名工具"
		}
		tr := pdf.StressToolReport{
			Index:         i + 1,
			Total:         total,
			Name:          displayName,
			DurationSec:   tool.Duration,
			Params:        reportToolParams(tool),
			Status:        "尚无执行记录",
			TempThreshold: threshold,
		}
		taskID := ""
		var matchedRef *delivery.StressTaskRef
		if ref, ok := refs[i+1]; ok {
			if strings.TrimSpace(ref.Tool) == "" || reportToolKey(ref.Tool) == reportToolKey(name) {
				taskID = strings.TrimSpace(ref.TaskID)
				r := ref
				matchedRef = &r
			}
		}
		if taskID == "" && !mapPresent {
			// 兼容旧版本：没有 stress-tasks.json 时，单工具计划沿用原 state.TaskID/最新产物推断；
			// 多工具计划只接受与当前工具 Type 一致的那一条任务记录，绝不猜测归属。
			if total == 1 {
				taskID = strings.TrimSpace(legacyTaskID)
			} else if stateTaskID != "" {
				if st, err := reportLoadTaskByID(store, stateTaskID); err == nil && reportToolKey(st.Type) == reportToolKey(name) {
					taskID = stateTaskID
				}
			}
		}

		var tk *task.Task
		if taskID != "" {
			if loaded, err := reportLoadTaskByID(store, taskID); err == nil {
				tk = loaded
			}
		}
		if tk != nil {
			tr.Command = strings.Join(tk.Command, " ")
			tr.Status = fmt.Sprintf("%s（%s）", tk.Status.Label(), tk.Status)
			tr.Metrics = reportStressMetrics(tk.Type, tk.Summary)
			switch {
			case tk.Status != contract.TaskCompleted && len(tr.Metrics) > 0:
				tr.ResultNote = fmt.Sprintf("任务状态为 %s（%s），以下为任务记录中已保存的实测摘要。", tk.Status.Label(), tk.Status)
			case tk.Status != contract.TaskCompleted:
				tr.ResultNote = fmt.Sprintf("任务状态为 %s（%s），无可用实测摘要，详情见原始日志。", tk.Status.Label(), tk.Status)
			case len(tr.Metrics) == 0:
				tr.ResultNote = "任务记录中无可用实测摘要，详情见原始日志。"
			}
		} else if taskID == "" && matchedRef != nil && (strings.TrimSpace(matchedRef.Status) != "" || strings.TrimSpace(matchedRef.Error) != "") {
			statusText := strings.TrimSpace(matchedRef.Status)
			status := contract.TaskStatus(statusText)
			if status == "" {
				status = contract.TaskFailed
			}
			tr.Status = fmt.Sprintf("%s（%s）", status.Label(), status)
			if msg := strings.TrimSpace(matchedRef.Error); msg != "" {
				tr.ResultNote = "该工具未创建执行任务：" + msg
			} else {
				tr.ResultNote = "该工具未创建执行任务。"
			}
		} else if taskID == "" {
			tr.ResultNote = "压测计划已包含该工具，但未找到对应的执行记录（可能尚未执行）。"
		} else {
			tr.Status = "任务记录缺失"
			tr.ResultNote = "未找到该工具对应的任务记录，无法汇总实测摘要。"
		}

		if taskID != "" {
			if p := delivery.TempCSVPath(runDir, taskID); reportFileExists(p) {
				samples, err := reportReadTempCSV(p)
				if err != nil {
					return nil, fmt.Errorf("读取工具 %s 的温度采样 CSV 失败: %w", displayName, err)
				}
				tr.TempSamples = samples
			}
			if p := delivery.XidPath(runDir, taskID); reportFileExists(p) {
				lines, count, err := reportReadXidFile(p)
				if err != nil {
					return nil, fmt.Errorf("读取工具 %s 的 Xid 记录失败: %w", displayName, err)
				}
				tr.XidLines = lines
				if count > 0 {
					tr.XidSummary = fmt.Sprintf("发现 NVRM Xid 记录 %d 条。", count)
				} else {
					tr.XidSummary = "未发现 NVRM Xid 记录。"
				}
			} else {
				tr.XidSummary = "未找到该工具对应的 NVRM Xid 记录文件（可能尚未采集）。"
			}
			tr.LogLines, tr.LogFileTag, tr.LogNote, err = reportLoadToolRawLog(runDir, stressDir, taskID, i+1, displayName, store)
			if err != nil {
				return nil, err
			}
		} else {
			tr.XidSummary = "尚无执行记录，未获取 NVRM Xid 检查结果。"
			tr.LogNote = "尚无执行记录，未获取原始压测日志。"
			if matchedRef != nil && (strings.TrimSpace(matchedRef.Status) != "" || strings.TrimSpace(matchedRef.Error) != "") {
				note := tr.ResultNote
				if !strings.HasSuffix(note, "。") {
					note += "。"
				}
				tr.LogNote = note + "未获取原始压测日志。"
			}
		}
		out = append(out, tr)
	}
	return out, nil
}

// reportStressTaskRefs 读取 stress-tasks.json 的顺序映射；文件不存在时 mapPresent=false。
func reportStressTaskRefs(runDir string) (map[int]delivery.StressTaskRef, bool, error) {
	path := delivery.StressTaskMapPath(runDir)
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[int]delivery.StressTaskRef{}, false, nil
		}
		return nil, false, fmt.Errorf("检查压测任务映射 %s 失败: %w", path, err)
	}
	m, err := delivery.ReadStressTaskMap(runDir)
	if err != nil {
		return nil, true, fmt.Errorf("读取压测任务映射 %s 失败: %w", path, err)
	}
	refs := make(map[int]delivery.StressTaskRef, len(m.Tasks))
	for _, ref := range m.Tasks {
		if ref.Index < 1 {
			continue
		}
		refs[ref.Index] = ref
	}
	return refs, true, nil
}

func reportLoadTaskByID(store *task.Store, id string) (*task.Task, error) {
	if store == nil {
		return nil, errors.New("任务存储不可用")
	}
	if _, err := task.NormalizeID(id); err != nil {
		return nil, err
	}
	return store.Load(id)
}

func reportToolParams(tool contract.StressTool) string {
	if len(tool.Args) > 0 {
		return "参数 " + strings.Join(tool.Args, " ")
	}
	return "默认参数"
}

func reportFileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// reportLoadToolRawLog 读取任务 run.log，剥离 aisuan 任务头后作为贴图文本；
// 同时把完整 run.log（含任务头）复制到 <run>/stress/raw-NN-<tool>.log 进证据包。
func reportLoadToolRawLog(runDir, stressDir, taskID string, index int, toolName string, store *task.Store) ([]string, string, string, error) {
	if store == nil {
		return nil, "", "任务存储不可用，无法读取原始压测日志。", nil
	}
	if _, err := task.NormalizeID(taskID); err != nil {
		return nil, "", "任务记录不可用，未找到原始压测日志。", nil
	}
	path := store.LogPath(taskID)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, "", "未找到该工具的原始日志（可能尚未运行或日志缺失）。", nil
		}
		return nil, "", "", fmt.Errorf("读取工具 %s 的原始日志失败: %w", toolName, err)
	}
	lines := reportSplitLogLines(string(reportStripTaskLogHeader(data)))
	rawName := fmt.Sprintf("raw-%02d-%s.log", index, reportSafeToolFile(toolName))
	if err := os.MkdirAll(stressDir, 0o755); err != nil {
		return nil, "", "", fmt.Errorf("创建压测产物目录 %s 失败: %w", stressDir, err)
	}
	if err := reportWriteRawLog(filepath.Join(stressDir, rawName), data); err != nil {
		return nil, "", "", fmt.Errorf("归档工具 %s 的原始日志失败: %w", toolName, err)
	}
	note := fmt.Sprintf("完整原始日志已归档于证据包（stress/%s）。", rawName)
	if len(lines) == 0 {
		note = fmt.Sprintf("原始日志仅包含任务头，无工具输出（完整 run.log 已归档于证据包 stress/%s）。", rawName)
	}
	return lines, rawName, note, nil
}

func reportStripTaskLogHeader(data []byte) []byte {
	s := string(data)
	const start = "===== aisuan task =====\n"
	const end = "========================\n"
	if strings.HasPrefix(s, start) {
		if idx := strings.Index(s, end); idx >= 0 {
			s = s[idx+len(end):]
			s = strings.TrimPrefix(s, "\n")
		}
	}
	return []byte(s)
}

func reportSplitLogLines(s string) []string {
	s = strings.TrimRight(s, "\r\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func reportSafeToolFile(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "tool"
	}
	return out
}

func reportWriteRawLog(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func reportCleanRawLogs(stressDir string) error {
	entries, err := os.ReadDir(stressDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("读取压测产物目录 %s 失败: %w", stressDir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, "raw-") && strings.HasSuffix(name, ".log") {
			if err := os.Remove(filepath.Join(stressDir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("清理旧日志贴图原件 %s 失败: %w", name, err)
			}
		}
	}
	return nil
}

// reportToolKey 统一计划里的工具名与适配器 Type 的写法，避免 gpu_burn/gpuburn 等别名误配。
func reportToolKey(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = strings.ReplaceAll(s, "_", "-")
	switch s {
	case "gpu-burn", "gpuburn", "gpu-burn-gpu":
		return "gpuburn"
	case "nccl", "nccl-test", "nccltest":
		return "nccl-test"
	case "field-diag", "fielddiag":
		return "fieldiag"
	case "nv-bandwidth", "nvbandwidth":
		return "nvbandwidth"
	case "dcgm", "dcgmi":
		return "dcgm"
	default:
		return s
	}
}

// reportStressMetrics 把任务 Summary 转成“指标/实测值”表行。所有工具都走同一套
// 确定性输出：已知工具按固定顺序与中文标签，未知键按字母序兜底，不编造缺失值。
func reportStressMetrics(toolName string, summary map[string]any) []pdf.StressMetric {
	if len(summary) == 0 {
		return nil
	}
	key := reportToolKey(toolName)
	out := make([]pdf.StressMetric, 0, len(summary)+2)
	used := map[string]bool{}
	addKnown := func(k, label string) {
		v, ok := summary[k]
		if !ok {
			return
		}
		used[k] = true
		out = append(out, pdf.StressMetric{Label: label, Value: reportSummaryScalar(v)})
	}
	switch key {
	case "gpuburn":
		addKnown("ok_gpus", "正常 GPU 数（ok_gpus）")
		addKnown("faulty_gpus", "异常 GPU 数（faulty_gpus）")
	case "dcgm", "fieldiag":
		addKnown("result", "诊断结果（result）")
	case "nccl-test":
		addKnown("out_of_bounds_ok", "越界校验（out_of_bounds_ok）")
		addKnown("avg_bus_bandwidth", "平均总线带宽（avg_bus_bandwidth）")
	}
	if key == "nvbandwidth" || reportHasNVBGroups(summary) {
		out = append(out, reportNVBMetrics(summary, used)...)
	}
	rest := make([]string, 0, len(summary))
	for k := range summary {
		if !used[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	for _, k := range rest {
		out = append(out, pdf.StressMetric{Label: k, Value: reportSummaryScalar(summary[k])})
	}
	return out
}

func reportHasNVBGroups(summary map[string]any) bool {
	for _, g := range []string{"h2d", "d2h", "d2d"} {
		if _, ok := summary[g]; ok {
			return true
		}
	}
	return false
}

func reportNVBMetrics(summary map[string]any, used map[string]bool) []pdf.StressMetric {
	out := make([]pdf.StressMetric, 0, 8)
	for _, group := range []string{"h2d", "d2h", "d2d"} {
		raw, ok := summary[group]
		if !ok {
			continue
		}
		used[group] = true
		groupKey := strings.ToUpper(group)
		cases := reportNVBGroupCases(raw)
		if len(cases) == 0 {
			out = append(out, pdf.StressMetric{Label: groupKey, Value: reportSummaryScalar(raw)})
			continue
		}
		names := make([]string, 0, len(cases))
		for name := range cases {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			out = append(out, pdf.StressMetric{Label: groupKey + " " + name, Value: reportNVBValue(cases[name])})
		}
	}
	return out
}

func reportNVBGroupCases(raw any) map[string]map[string]any {
	out := map[string]map[string]any{}
	switch groups := raw.(type) {
	case map[string]map[string]any:
		for name, c := range groups {
			out[name] = c
		}
	case map[string]any:
		for name, v := range groups {
			if c, ok := v.(map[string]any); ok {
				out[name] = c
			}
		}
	}
	return out
}

func reportNVBValue(c map[string]any) string {
	status, _ := c["status"].(string)
	switch status {
	case "waived":
		return "跳过（waived）"
	case "no_data":
		return "无有效数据（no_data）"
	case "ok":
		bw := make([]string, 0, 3)
		for _, item := range []struct{ key, label string }{
			{"min", "最小"},
			{"avg", "平均"},
			{"max", "最大"},
		} {
			if v, ok := c[item.key]; ok {
				bw = append(bw, item.label+" "+reportSummaryScalar(v))
			}
		}
		extras := make([]string, 0, 2)
		if v, ok := c["min_gpu"]; ok {
			extras = append(extras, "最差 GPU "+reportSummaryScalar(v))
		}
		if v, ok := c["min_pair"]; ok {
			extras = append(extras, "最差 GPU 对 "+reportSummaryScalar(v))
		}
		parts := make([]string, 0, 2)
		if len(bw) > 0 {
			parts = append(parts, strings.Join(bw, " / ")+" GB/s")
		}
		if len(extras) > 0 {
			parts = append(parts, strings.Join(extras, "，"))
		}
		if len(parts) == 0 {
			return "完成（ok）"
		}
		return strings.Join(parts, "；")
	default:
		return reportSummaryScalar(c)
	}
}

func reportSummaryScalar(v any) string {
	switch x := v.(type) {
	case nil:
		return "（空）"
	case string:
		if strings.TrimSpace(x) == "" {
			return "（空）"
		}
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case uint:
		return strconv.FormatUint(uint64(x), 10)
	case json.Number:
		return x.String()
	case []int:
		parts := make([]string, 0, len(x))
		for _, n := range x {
			parts = append(parts, strconv.Itoa(n))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case []any:
		parts := make([]string, 0, len(x))
		for _, item := range x {
			parts = append(parts, reportSummaryScalar(item))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		encoded, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprintf("%v", x)
		}
		return string(encoded)
	default:
		return fmt.Sprintf("%v", x)
	}
}
