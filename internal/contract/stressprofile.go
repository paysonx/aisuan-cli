package contract

// StressTool 描述压测准备中选定的单个工具及其参数。
// Duration 单位为秒；0 表示使用工具默认时长。
type StressTool struct {
	Name     string   `json:"name"`
	Duration int      `json:"duration,omitempty"`
	Args     []string `json:"args,omitempty"`
}

// StressProfile 是压测工具组合预设，Z3 选择后 Z4 按顺序执行。
type StressProfile struct {
	Name  string       `json:"name"`
	Tools []StressTool `json:"tools"`
}

// DefaultStressProfile 返回默认压测组合：单工具 gpu-burn、默认时长 30 分钟。
func DefaultStressProfile() StressProfile {
	return StressProfile{
		Name: "gpu-burn-30m",
		Tools: []StressTool{
			{Name: "gpuburn", Duration: 1800},
		},
	}
}

// TempGuard 是 Z4 温度保护配置。
type TempGuard struct {
	MaxCelsius int `json:"max_celsius"` // 温度上限，默认 85，可配置；超限立即停止压测进程，不改硬件状态
	SampleSec  int `json:"sample_sec"`  // 温度/功耗采样间隔（秒），默认 2
}

// DefaultTempGuard 返回默认温度保护配置。
func DefaultTempGuard() TempGuard {
	return TempGuard{MaxCelsius: 85, SampleSec: 2}
}
