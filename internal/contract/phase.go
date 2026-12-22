// Package contract 是交付流程的单一事实来源：
// 六分区状态、复核结论、压测预设、交付产物与上报协议的数据结构定义。
package contract

import "time"

// Phase 标识交付流程的六个分区，按顺序推进；
// 每区独立启动、状态落盘、人工确认进下一区，不做一条命令走到尾。
type Phase string

const (
	PhasePrecheck   Phase = "z1_precheck"    // Z1 环境预检
	PhaseCollect    Phase = "z2_collect"     // Z2 硬件采集（九模块）
	PhaseStressPrep Phase = "z3_stress_prep" // Z3 压测准备
	PhaseStress     Phase = "z4_stress"      // Z4 压测执行
	PhaseReview     Phase = "z5_review"      // Z5 二次采集 + 人工复核
	PhaseReport     Phase = "z6_report"      // Z6 生成报告
)

// Phases 返回按顺序排列的全部分区，供遍历与"下一步"计算使用。
func Phases() []Phase {
	return []Phase{
		PhasePrecheck,
		PhaseCollect,
		PhaseStressPrep,
		PhaseStress,
		PhaseReview,
		PhaseReport,
	}
}

// Label 返回分区中文名。
func (p Phase) Label() string {
	switch p {
	case PhasePrecheck:
		return "环境预检"
	case PhaseCollect:
		return "硬件采集"
	case PhaseStressPrep:
		return "压测准备"
	case PhaseStress:
		return "压测执行"
	case PhaseReview:
		return "复核确认"
	case PhaseReport:
		return "生成报告"
	default:
		return string(p)
	}
}

// PhaseStatus 描述单个分区的工作状态。
type PhaseStatus string

const (
	PhasePending    PhaseStatus = "pending"     // 未开始
	PhaseInProgress PhaseStatus = "in_progress" // 进行中
	PhaseDone       PhaseStatus = "done"        // 已完成
	PhaseSkipped    PhaseStatus = "skipped"     // 人工跳过（如无 GPU 时跳过压测分区）
)

// PhaseRecord 记录一个分区的状态与关键产物定位。
type PhaseRecord struct {
	Status    PhaseStatus `json:"status"`
	StartedAt string      `json:"started_at,omitempty"` // RFC3339
	EndedAt   string      `json:"ended_at,omitempty"`   // RFC3339
	TaskID    string      `json:"task_id,omitempty"`    // Z4：压测任务 ID，用于追踪 systemd 托管任务
	Detail    string      `json:"detail,omitempty"`     // 人工可读的补充说明
}

// DeliveryState 是整机交付流程的落盘状态，CLI 与 TUI 共用同一份文件。
type DeliveryState struct {
	SchemaVersion string                `json:"schema_version"`
	MachineID     string                `json:"machine_id"`
	Phases        map[Phase]PhaseRecord `json:"phases"`
	Review        *ReviewRecord         `json:"review,omitempty"`
	UpdatedAt     string                `json:"updated_at"` // RFC3339
}

// Touch 更新时间戳为当前时间（RFC3339）。
func (s *DeliveryState) Touch(now time.Time) {
	s.UpdatedAt = now.Format(time.RFC3339)
}
