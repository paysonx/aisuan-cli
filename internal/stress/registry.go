package stress

import "aisuan/internal/task"

// Registry 返回全部压测工具适配器，顺序固定为 gpuburn、nvbandwidth、dcgm、nccl-test、fieldiag。
func Registry() []task.Adapter {
	return []task.Adapter{
		GPUBurn{},
		NVBandwidth{},
		DCGM{},
		NCCLTest{},
		FieldDiag{},
	}
}

// ByName 按适配器 Type() 查找工具适配器。
func ByName(name string) (task.Adapter, bool) {
	for _, adapter := range Registry() {
		if adapter.Type() == name {
			return adapter, true
		}
	}
	return nil, false
}

// AdapterMap 返回以 Type() 为 key 的适配器映射，供 worker 按任务类型取用。
func AdapterMap() map[string]task.Adapter {
	registry := Registry()
	adapters := make(map[string]task.Adapter, len(registry))
	for _, adapter := range registry {
		adapters[adapter.Type()] = adapter
	}
	return adapters
}
