package checktools

import (
	"os/exec"

	"aisuan/internal/contract"
)

// LookPathFn 是可注入的 PATH 查找函数（测试用 fake，nil 时用 exec.LookPath）。
type LookPathFn func(string) (string, error)

// Detect 逐工具探测是否存在。lookPath 为 nil 时回退 exec.LookPath。
// M1 只探测有无，Version 留空。
func Detect(tools []string, lookPath LookPathFn) map[string]contract.ToolInfo {
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	result := make(map[string]contract.ToolInfo, len(tools))
	for _, name := range tools {
		if _, err := lookPath(name); err == nil {
			result[name] = contract.ToolInfo{Present: true}
		} else {
			result[name] = contract.ToolInfo{Present: false}
		}
	}
	return result
}

// Status 返回工具探测的退出码：任一缺失 → ExitPartial，否则 ExitOK。
func Status(tools map[string]contract.ToolInfo) int {
	for _, info := range tools {
		if !info.Present {
			return contract.ExitPartial
		}
	}
	return contract.ExitOK
}
