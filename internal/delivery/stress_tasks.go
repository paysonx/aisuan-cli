package delivery

import "path/filepath"

// StressTaskMapFileName 记录压测计划工具与任务 ID 的顺序映射（不写入正文）。
const StressTaskMapFileName = "stress-tasks.json"

// StressTaskRef 是压测计划中单个工具对应的任务引用。
// Status/Error 用于记录未创建任务即失败的条目（例如工具预检失败），
// 使报告能区分"预检失败"与"尚未执行"。
type StressTaskRef struct {
	Index  int    `json:"index"` // 计划中的工具序号，从 1 开始
	Tool   string `json:"tool"`
	TaskID string `json:"task_id"`
	Status string `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
}

// StressTaskMap 是 <run>/stress-tasks.json 的落盘结构，供报告按工具加载任务摘要与原始日志。
type StressTaskMap struct {
	SchemaVersion string          `json:"schema_version"`
	Tasks         []StressTaskRef `json:"tasks"`
}

// StressTaskMapPath 返回 run 目录下 stress-tasks.json 的路径。
func StressTaskMapPath(run string) string {
	return filepath.Join(run, StressTaskMapFileName)
}

// WriteStressTaskMap 原子写入 run 目录下的 stress-tasks.json。
func WriteStressTaskMap(run string, m StressTaskMap) error {
	if m.SchemaVersion == "" {
		m.SchemaVersion = "1.0"
	}
	if m.Tasks == nil {
		m.Tasks = []StressTaskRef{}
	}
	return WriteJSON(StressTaskMapPath(run), m)
}

// ReadStressTaskMap 读取并解析 run 目录下的 stress-tasks.json。
func ReadStressTaskMap(run string) (StressTaskMap, error) {
	var m StressTaskMap
	if err := ReadJSON(StressTaskMapPath(run), &m); err != nil {
		return StressTaskMap{}, err
	}
	return m, nil
}
