package stress

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// DefaultToolPaths 返回压测工具的固定默认安装路径（不含通过 PATH 查找的 nvidia-smi）。
func DefaultToolPaths() map[string]string {
	return map[string]string{
		"gpu_burn":        "/opt/aisuan/tools/gpu-burn/gpu_burn",
		"nvbandwidth":     "/opt/aisuan/tools/nvbandwidth/nvbandwidth",
		"dcgmi":           "/usr/bin/dcgmi",
		"all_reduce_perf": "/opt/aisuan/tools/nccl-tests/build/all_reduce_perf",
		"fieldiag":        "/opt/aisuan/tools/fieldiag/629-24287-XXXX-FLD-40946/fieldiag.sh",
	}
}

// ToolResolver 按“配置 tools[name] → 固定默认路径 → PATH”的顺序解析必需工具。
// Stat 与 LookPath 为空时使用 os.Stat 与 exec.LookPath，便于测试注入。
type ToolResolver struct {
	Config   Config
	Stat     func(string) (os.FileInfo, error)
	LookPath func(string) (string, error)
}

// NewToolResolver 返回使用默认 os.Stat 与 exec.LookPath 的工具解析器。
func NewToolResolver(cfg Config) ToolResolver {
	return ToolResolver{
		Config:   cfg,
		Stat:     os.Stat,
		LookPath: exec.LookPath,
	}
}

// Resolve 解析全部必需工具的路径。
// 配置中显式指定的路径不存在或不可执行时直接报错，不静默回退；
// 缺失的工具名会聚合到同一条错误中一次性列出。
func (r ToolResolver) Resolve(required []string) (map[string]string, error) {
	stat := r.Stat
	if stat == nil {
		stat = os.Stat
	}
	lookPath := r.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	defaults := DefaultToolPaths()

	resolved := make(map[string]string, len(required))
	var missing []string
	var problems []string

	for _, name := range required {
		if cfgPath := r.Config.Tools[name]; cfgPath != "" {
			if reason := checkExecutable(stat, cfgPath); reason != "" {
				problems = append(problems, fmt.Sprintf("配置的工具 %s 路径 %q 不可用：%s", name, cfgPath, reason))
			} else {
				resolved[name] = cfgPath
			}
			continue
		}
		var defaultPath, defaultReason string
		if defPath, ok := defaults[name]; ok {
			reason := checkExecutable(stat, defPath)
			if reason == "" {
				resolved[name] = defPath
				continue
			}
			defaultPath, defaultReason = defPath, reason
		}
		found, err := lookPath(name)
		if err == nil && found != "" {
			resolved[name] = found
			continue
		}
		if name == "fieldiag" && defaultReason == reasonNoExecPermission {
			problems = append(problems, fmt.Sprintf("默认工具 fieldiag 路径 %q 不可用：%s；请先执行 chmod +x fieldiag.sh partnerdiag", defaultPath, defaultReason))
		}
		missing = append(missing, name)
	}

	var parts []string
	if len(missing) > 0 {
		parts = append(parts, fmt.Sprintf("缺少必需工具: %s", strings.Join(missing, ", ")))
	}
	parts = append(parts, problems...)
	if len(parts) > 0 {
		return nil, errors.New(strings.Join(parts, "；"))
	}
	return resolved, nil
}

// reasonNoExecPermission 是 checkExecutable 对“路径存在但缺少执行权限”的固定原因文本。
const reasonNoExecPermission = "没有执行权限"

// checkExecutable 检查路径存在且具备执行权限；可用时返回空串，否则返回原因。
func checkExecutable(stat func(string) (os.FileInfo, error), path string) string {
	info, err := stat(path)
	if err != nil {
		return fmt.Sprintf("不存在或无法访问: %v", err)
	}
	if info.IsDir() {
		return "路径是目录"
	}
	if info.Mode().Perm()&0o111 == 0 {
		return reasonNoExecPermission
	}
	return ""
}
