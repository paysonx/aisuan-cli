package gfserver

import (
	"encoding/json"
	"sort"

	"aisuan/internal/contract"
)

// parseCollectReport 解析 `aisuan collect --json` 的纯 JSON 标准输出。
// 失败返回 error，由调用方回退为任务失败。
func parseCollectReport(stdout string) (*contract.Report, error) {
	var report contract.Report
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		return nil, err
	}
	return &report, nil
}

// collectPartialSummary 返回报告中状态为 error 的模块名（按名称稳定排序）。
// 按 R1：异常模块仅 ModuleError，missing/unsupported 不计入。
func collectPartialSummary(report *contract.Report) []string {
	if report == nil {
		return nil
	}
	var names []string
	for name, module := range report.Modules {
		if module != nil && module.Status == contract.ModuleError {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// isPartialExit 判断退出码是否为 partial（存在异常模块）。
func isPartialExit(exitCode int) bool {
	return exitCode == contract.ExitPartial
}

// isPartialOutcome 判断任务类型与退出码是否应映射为 partial_success。
// 仅 collect 与 second-collect 参与该映射，其余步骤保持 failed 语义。
func isPartialOutcome(kind string, exitCode int) bool {
	if kind != "collect" && kind != "second-collect" {
		return false
	}
	return isPartialExit(exitCode)
}

// mergeReports 将仅重试异常模块得到的新报告合并到旧报告：
// 顶层字段取本次采集结果 new，被重试模块（names）以 new 覆盖，
// 其余模块保留旧报告内容；结果深拷贝，不与 old/new 共享可变指针。
func mergeReports(old, new *contract.Report, names []string) *contract.Report {
	if old == nil {
		return cloneReport(new)
	}
	if new == nil {
		return cloneReport(old)
	}
	merged := cloneReport(old)
	merged.SchemaVersion = new.SchemaVersion
	merged.Mode = new.Mode
	merged.RunDir = new.RunDir
	merged.Device = new.Device
	merged.Toolchain = cloneToolchain(new.Toolchain)
	if merged.Modules == nil {
		merged.Modules = make(map[string]*contract.Module)
	}
	for _, name := range names {
		merged.Modules[name] = cloneModule(new.Modules[name])
	}
	return merged
}

func cloneReport(r *contract.Report) *contract.Report {
	if r == nil {
		return nil
	}
	out := *r
	out.Device = r.Device
	out.Toolchain = cloneToolchain(r.Toolchain)
	if r.Modules != nil {
		out.Modules = make(map[string]*contract.Module, len(r.Modules))
		for name, module := range r.Modules {
			out.Modules[name] = cloneModule(module)
		}
	}
	return &out
}

func cloneToolchain(in map[string]contract.ToolInfo) map[string]contract.ToolInfo {
	if in == nil {
		return nil
	}
	out := make(map[string]contract.ToolInfo, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneModule(m *contract.Module) *contract.Module {
	if m == nil {
		return nil
	}
	out := *m
	out.Data = cloneData(m.Data)
	if m.Warnings != nil {
		out.Warnings = append([]string(nil), m.Warnings...)
	}
	return &out
}

func cloneData(data map[string]any) map[string]any {
	if data == nil {
		return nil
	}
	out := make(map[string]any, len(data))
	for k, v := range data {
		out[k] = cloneValue(v)
	}
	return out
}

func cloneRecord(in contract.Record) contract.Record {
	if in == nil {
		return nil
	}
	out := make(contract.Record, len(in))
	for k, v := range in {
		v.Value = cloneValue(v.Value)
		out[k] = v
	}
	return out
}

func cloneValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return cloneData(x)
	case []any:
		if x == nil {
			return nil
		}
		out := make([]any, len(x))
		for i := range x {
			out[i] = cloneValue(x[i])
		}
		return out
	case []string:
		if x == nil {
			return nil
		}
		return append([]string(nil), x...)
	case contract.Measurement:
		x.Value = cloneValue(x.Value)
		return x
	case []contract.Measurement:
		if x == nil {
			return nil
		}
		out := make([]contract.Measurement, len(x))
		for i := range x {
			x[i].Value = cloneValue(x[i].Value)
			out[i] = x[i]
		}
		return out
	case contract.Record:
		return cloneRecord(x)
	case []contract.Record:
		if x == nil {
			return nil
		}
		out := make([]contract.Record, len(x))
		for i := range x {
			out[i] = cloneRecord(x[i])
		}
		return out
	default:
		return v
	}
}
