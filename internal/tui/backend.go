package tui

import (
	"context"
	"time"

	"aisuan/internal/contract"
)

// StressPlan 是 Z3 写入 stress-plan.json 的本地薄实现约定结构：
// 由压测组合与温度保护配置组成。集成时以 Track A 的 delivery/stress 实现为准，
// TUI 只通过 Backend 接口访问，不直接依赖该 JSON 结构。
type StressPlan struct {
	Profile   contract.StressProfile `json:"profile"`
	TempGuard contract.TempGuard     `json:"temp_guard"`
}

// Telemetry 是 Z4 单次温度/功耗采样结果。
type Telemetry struct {
	TempC  float64 `json:"temp_c"`
	PowerW float64 `json:"power_w"`
	Valid  bool    `json:"valid"`
	Detail string  `json:"detail,omitempty"`
	At     string  `json:"at,omitempty"`
}

// ReportArtifacts 是 Z6 报告产物路径集合。
type ReportArtifacts struct {
	Dir             string `json:"dir"`              // 报告产物根目录
	ConfigSheet     string `json:"config_sheet"`     // ConfigSheet JSON 路径
	PDF             string `json:"pdf"`              // PDF 报告路径
	EvidencePackage string `json:"evidence_package"` // 证据包（目录或 tar.gz）路径
}

// PlanProgress 是 Z4 压测计划（多工具编排）的整体进度。
type PlanProgress struct {
	Total      int                 `json:"total"`              // 计划工具总数
	Current    int                 `json:"current"`            // 已启动工具数（含当前）
	LastTaskID string              `json:"last_task_id"`       // 最近启动的任务 ID
	LastStatus contract.TaskStatus `json:"last_status"`        // 最近启动任务的状态
	Running    bool                `json:"running"`            // 计划是否仍在执行
	LastErr    string              `json:"last_err,omitempty"` // 管线错误（若有）
}

// HardwareQuery 描述一次只读硬件查询（模块与可选的 GPU 分区）。
type HardwareQuery struct {
	Module     string
	GPUSection string
}

// HardwareResult 是只读硬件查询的结果：模块级状态与纯文本渲染。
type HardwareResult struct {
	Status contract.ModuleStatus
	Text   string
}

// TestToolRequest 汇总一次压测工具启动所需的全部参数（与 stress.StartRequest 对应）。
type TestToolRequest struct {
	Tool        string
	GPUIds      []int
	TimeoutMin  int
	DurationSec *int
	Doubles     bool
	TensorCores bool
	DCGMLevel   int
}

// TaskSummary 是单个任务状态的只读摘要（供任务列表与详情页展示）。
type TaskSummary struct {
	ID           string
	Type         string
	Tool         string
	ToolVersion  string
	Status       contract.TaskStatus
	StartedAt    time.Time
	FinishedAt   *time.Time
	ExitCode     *int
	Params       map[string]any
	LogPath      string
	EvidencePath string
	Error        string
}

// ArtifactInfo 描述 run 目录下固定产物清单中的一项。
type ArtifactInfo struct {
	Name   string
	Path   string
	Exists bool
	IsDir  bool
	Files  int
}

// RunSummary 是一次交付运行目录的只读摘要。
type RunSummary struct {
	Name      string
	Path      string
	Artifacts []ArtifactInfo
	ModTime   *time.Time
}

// RunDetail 是一次交付运行的只读详情：产物摘要 + 当前机器级交付状态。
// 状态文件不存在时 DeliveryState 与 StateErr 均为 nil；损坏/权限错误时
// DeliveryState 为 nil 且 StateErr 非 nil（产物信息始终保留）。
type RunDetail struct {
	RunSummary
	DeliveryState *contract.DeliveryState
	StateErr      error
}

// Backend 抽象 TUI 六分区的底层动作。测试注入假实现，集成时替换为 Track A 的
// internal/flow + delivery + report/PDF 真实实现；页面模型只依赖本接口。
type Backend interface {
	// Precheck 执行环境预检（与 CLI check-tools 相同的底层检测）。
	// 返回可滚动显示的结果文本与落盘用说明；硬失败才返回 error。
	Precheck(ctx context.Context) (output string, detail string, err error)

	// Collect 按 names 采集模块并写入 collect-1；progress 用于进度显示。
	Collect(ctx context.Context, names []string, progress func(done, total int, name string)) (artifact string, err error)

	// LoadStressPlan 读取当前 run 的 stress-plan.json；不存在时 exists=false。
	LoadStressPlan(ctx context.Context) (plan StressPlan, exists bool, err error)
	// SaveStressPlan 写 stress-plan.json，返回文件路径。
	SaveStressPlan(ctx context.Context, plan StressPlan) (path string, err error)

	// StartStress 通过 systemd 托管任务启动压测计划，返回首个工具任务 ID。
	// 多工具计划由后台管线顺序执行（每个工具均带温度监控与 Xid 记录）。
	StartStress(ctx context.Context, plan StressPlan) (taskID string, err error)
	// StressPlanProgress 查询压测计划的整体进度（多工具编排）。
	StressPlanProgress(ctx context.Context) (PlanProgress, error)
	// StressStatus 查询任务状态。
	StressStatus(ctx context.Context, taskID string) (contract.TaskStatus, error)
	// SampleStress 采样一次温度/功耗（sampler 可注入）。
	SampleStress(ctx context.Context, taskID string) (Telemetry, error)
	// CancelStress 停止压测任务（温度超限保护触发）。
	CancelStress(ctx context.Context, taskID string) error

	// LoadCollectReport 读取 collect-<n> 报告（name 形如 "collect-1"）。
	LoadCollectReport(ctx context.Context, name string) (*contract.Report, error)
	// SecondCollect 仅采集 GPU 模块并写入 collect-2，返回产物目录。
	SecondCollect(ctx context.Context) (artifact string, err error)

	// GenerateReport 生成 ConfigSheet + PDF + 证据包。
	GenerateReport(ctx context.Context) (ReportArtifacts, error)
	// LoadReportResult 读取当前 run 已生成的报告产物；不存在时 exists=false。
	LoadReportResult(ctx context.Context) (artifacts ReportArtifacts, exists bool, err error)

	// QueryHardware 执行一次只读硬件查询（模块与可选 GPU 分区），不写任何状态。
	QueryHardware(ctx context.Context, q HardwareQuery) (HardwareResult, error)
	// StartTestTool 启动单个压测工具任务，仅启动并返回任务 ID，不写交付状态。
	StartTestTool(ctx context.Context, req TestToolRequest) (taskID string, err error)
	// ListTasks 只读列出全部任务（不刷新 running、不建目录/锁）。
	ListTasks(ctx context.Context) ([]TaskSummary, error)
	// LoadTask 只读加载单个任务。
	LoadTask(ctx context.Context, id string) (TaskSummary, error)
	// ReadTaskLog 只读读取任务日志全文。
	ReadTaskLog(ctx context.Context, id string) (string, error)
	// CancelTask 取消一个运行中的任务（唯一允许加锁/刷新状态的路径）。
	CancelTask(ctx context.Context, id string) error
	// ListRuns 只读列出全部交付运行目录及其固定产物摘要。
	ListRuns(ctx context.Context) ([]RunSummary, error)
	// LoadRun 只读加载一次交付运行的详情与当前机器级交付状态。
	LoadRun(ctx context.Context, name string) (RunDetail, error)
}
