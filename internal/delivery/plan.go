package delivery

import (
	"path/filepath"

	"aisuan/internal/contract"
)

// StressPlanFileName 是压力准备阶段写入 run 目录的压测计划文件名。
const StressPlanFileName = "stress-plan.json"

// StressPlan 是 <run>/stress-plan.json 的落盘结构。
// 契约尚未定义该类型（本地类型，已在 ledger 记 Ruling，待集成时由 lead 裁决）。
type StressPlan struct {
	SchemaVersion string                 `json:"schema_version"`
	Profile       contract.StressProfile `json:"profile"`
	TempGuard     contract.TempGuard     `json:"temp_guard"`
	RunDir        string                 `json:"run_dir,omitempty"`
	CreatedAt     string                 `json:"created_at,omitempty"`
}

// StressPlanPath 返回 run 目录下 stress-plan.json 的路径。
func StressPlanPath(run string) string {
	return filepath.Join(run, StressPlanFileName)
}

// WriteStressPlan 原子写入 run 目录下的 stress-plan.json。
func WriteStressPlan(run string, plan StressPlan) error {
	return WriteJSON(StressPlanPath(run), plan)
}

// ReadStressPlan 读取并解析指定的 stress-plan.json。
func ReadStressPlan(path string) (StressPlan, error) {
	var plan StressPlan
	if err := ReadJSON(path, &plan); err != nil {
		return StressPlan{}, err
	}
	return plan, nil
}

// StressDir 返回 run 目录下的压力测试产物目录。
func StressDir(run string) string {
	return filepath.Join(run, StressDirName)
}

// TempCSVPath 返回温度/功耗采样 CSV 的路径：<run>/stress/temp-<taskID>.csv。
func TempCSVPath(run, taskID string) string {
	return filepath.Join(StressDir(run), "temp-"+sanitizeID(taskID)+".csv")
}

// XidPath 返回 dmesg Xid 摘要文件的路径：<run>/stress/xid-<taskID>.txt。
func XidPath(run, taskID string) string {
	return filepath.Join(StressDir(run), "xid-"+sanitizeID(taskID)+".txt")
}

// XidBaselinePath 返回压测前 Xid 基线的路径：<run>/stress/xid-baseline.json。
func XidBaselinePath(run string) string {
	return filepath.Join(StressDir(run), "xid-baseline.json")
}

// XidCheckPath 返回二次采集后全系统 Xid 检查记录的路径：<run>/collect-2/xid-check.json。
func XidCheckPath(run string) string {
	return filepath.Join(run, StageCollect2, "xid-check.json")
}

// SecondCollectMetaPath 返回二次采集业务快照的路径：<run>/collect-2/second-collect.json。
func SecondCollectMetaPath(run string) string {
	return filepath.Join(run, StageCollect2, "second-collect.json")
}
