package cli

import (
	"os"
	"time"

	"aisuan/internal/checktools"
	"aisuan/internal/stress"
	"aisuan/internal/task"
)

// runtime 汇总 CLI 运行时依赖，测试可注入假 Store/Systemd/Executor/适配器/时钟。
type runtime struct {
	Store          *task.Store
	Systemd        task.Systemd
	Exec           task.Executor
	Adapters       []task.Adapter
	Executable     func() (string, error)
	Now            func() time.Time
	FollowInterval time.Duration
	// LookPath 是工具预检的 PATH 查找函数（nil 时使用 exec.LookPath）。
	LookPath checktools.LookPathFn
	// Stat 是压测默认工具路径的存在性检查（nil 时使用 os.Stat）。
	Stat func(string) (os.FileInfo, error)
	// StressConfig 加载压测工具配置（nil 时使用 stress.LoadConfig）。
	StressConfig func(path string, explicit bool) (stress.Config, error)
	// AgentTransport 是节点心跳上报传输（nil 时使用真实 HTTP 传输）。
	AgentTransport agentTransport
	// OnStressTask 在压测计划每个工具任务成功启动后回调（供 TUI/Web 跟踪多工具进度）。
	OnStressTask func(idx, total int, name, taskID string)
}

// defaultRuntime 返回使用真实实现的运行时。
func defaultRuntime() *runtime {
	return &runtime{
		Store:          task.DefaultStore(),
		Systemd:        task.NewSystemd(),
		Exec:           task.NewExecutor(),
		Adapters:       stress.Registry(),
		Executable:     os.Executable,
		Now:            time.Now,
		FollowInterval: 200 * time.Millisecond,
	}
}

// lookPath 返回注入的 PATH 查找函数；未注入时返回 nil（checktools 回退 exec.LookPath）。
func (r *runtime) lookPath() checktools.LookPathFn {
	if r == nil {
		return nil
	}
	return r.LookPath
}

// stat 返回注入的文件 stat 函数；未注入时返回 nil（工具解析器回退 os.Stat）。
func (r *runtime) stat() func(string) (os.FileInfo, error) {
	if r == nil {
		return nil
	}
	return r.Stat
}

// loadStressConfig 加载压测工具配置；未注入时使用 stress.LoadConfig。
func (r *runtime) loadStressConfig(path string, explicit bool) (stress.Config, error) {
	if r != nil && r.StressConfig != nil {
		return r.StressConfig(path, explicit)
	}
	return stress.LoadConfig(path, explicit)
}

// manager 用当前 runtime 的 Store/Systemd 组装任务管理器，并覆盖可执行文件与时钟注入。
func (r *runtime) manager() *task.Manager {
	m := task.NewManager(r.Store, r.Systemd)
	if r.Executable != nil {
		m.Executable = r.Executable
	}
	if r.Now != nil {
		m.Now = r.Now
	}
	return m
}

// adapters 由 runtime 注入的 Adapters 构建按类型索引的适配器表；
// 未注入 Adapters 时回退到 stress.AdapterMap()。
func (r *runtime) adapters() map[string]task.Adapter {
	if r.Adapters != nil {
		adapters := make(map[string]task.Adapter, len(r.Adapters))
		for _, adapter := range r.Adapters {
			if adapter != nil {
				adapters[adapter.Type()] = adapter
			}
		}
		return adapters
	}
	return stress.AdapterMap()
}

// worker 用当前 runtime 的 Store/适配器/Executor 组装任务 worker，并注入时钟。
func (r *runtime) worker() *task.Worker {
	w := task.NewWorker(r.Store, r.adapters(), r.Exec)
	if r.Now != nil {
		w.Now = r.Now
	}
	return w
}
