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
