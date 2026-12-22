package stress

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"aisuan/internal/task"
)

// ArchInfo 描述 gpuburn 支持的一个 GPU 架构及其代表型号。
type ArchInfo struct {
	Arch   string
	Family string
	Models []string
}

// GPUArchModels 是 gpuburn 支持架构的唯一来源（与 spec 表一致）。
var GPUArchModels = []ArchInfo{
	{Arch: "sm_89", Family: "Ada", Models: []string{"L4", "L40", "L40S", "RTX 4090", "RTX 6000 Ada"}},
	{Arch: "sm_90", Family: "Hopper", Models: []string{"H100", "H200", "H800", "GH200"}},
	{Arch: "sm_100", Family: "Blackwell", Models: []string{"B100", "B200", "GB200"}},
	{Arch: "sm_103", Family: "Blackwell Ultra", Models: []string{"B300", "GB300"}},
	{Arch: "sm_120", Family: "Blackwell", Models: []string{"RTX 5090", "RTX 5080", "RTX PRO 6000 Blackwell"}},
}

// SupportedModelsText 返回用于 --help 与预检错误信息的支持架构/代表型号文本。
func SupportedModelsText() string {
	entries := make([]string, 0, len(GPUArchModels))
	for _, a := range GPUArchModels {
		entries = append(entries, fmt.Sprintf("%s %s（%s）", a.Arch, a.Family, strings.Join(a.Models, "、")))
	}
	return strings.Join(entries, "；")
}

// ArchFromComputeCap 把 compute capability（如 "9.0"、"10.3"）映射为 sm_<major><minor>。
func ArchFromComputeCap(cap string) (string, error) {
	s := strings.TrimSpace(cap)
	parts := strings.Split(s, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", fmt.Errorf("无法解析 GPU compute capability %q：需要 major.minor 格式", cap)
	}
	major, err := parseComputePart(parts[0])
	if err != nil {
		return "", fmt.Errorf("无法解析 GPU compute capability %q：%w", cap, err)
	}
	minor, err := parseComputePart(parts[1])
	if err != nil {
		return "", fmt.Errorf("无法解析 GPU compute capability %q：%w", cap, err)
	}
	return fmt.Sprintf("sm_%d%d", major, minor), nil
}

func parseComputePart(s string) (int, error) {
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%q 不是非负整数", s)
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("%q 不是有效数字: %w", s, err)
	}
	return n, nil
}

// QueryComputeCaps 通过 nvidia-smi 查询参与 GPU 的 compute capability，按非空行返回。
func QueryComputeCaps(ctx context.Context, exec task.Executor, nvidiaSmi string, gpuIDs []int) ([]string, error) {
	command := toolCommand(nvidiaSmi, gpuIDs, "--query-gpu=compute_cap", "--format=csv,noheader")
	stdout, exitCode, err := exec.Run(ctx, command, "", nil)
	if err != nil || exitCode != 0 {
		return nil, fmt.Errorf("查询 GPU 架构失败（退出码 %d）: %s", exitCode, describeFailure(err, stdout))
	}
	lines := nonEmptyLines(stdout)
	if len(lines) == 0 {
		return nil, fmt.Errorf("查询 GPU 架构失败：nvidia-smi 未返回任何 compute capability")
	}
	return lines, nil
}

// CheckArchSupported 校验所有 GPU 架构均在支持表中。
func CheckArchSupported(caps []string) error {
	supported := make(map[string]bool, len(GPUArchModels))
	for _, a := range GPUArchModels {
		supported[a.Arch] = true
	}
	var unsupported []string
	for _, cap := range caps {
		arch, err := ArchFromComputeCap(cap)
		if err != nil {
			return err
		}
		if !supported[arch] {
			unsupported = append(unsupported, arch)
		}
	}
	if len(unsupported) == 0 {
		return nil
	}
	return fmt.Errorf("不支持的 GPU 架构: %s。支持的架构及代表型号: %s", strings.Join(unsupported, ", "), SupportedModelsText())
}
