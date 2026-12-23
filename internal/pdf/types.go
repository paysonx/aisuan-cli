package pdf

import "aisuan/internal/contract"

// StressToolInfo 是压测工具/参数/时长摘要。
type StressToolInfo struct {
	Name        string
	DurationSec int
	Params      string
}

// StressMetric 是单个压测工具统一结果表中的一行指标。
type StressMetric struct {
	Label string
	Value string
}

// StressToolReport 是第三章中单个工具的固定模板数据：基本信息、实测结果、
// 温度/功耗采样、NVRM Xid 与原始日志。所有工具按同一结构渲染。
type StressToolReport struct {
	Index       int
	Total       int
	Name        string
	DurationSec int
	Params      string
	Status      string

	Metrics    []StressMetric
	ResultNote string

	TempSamples   []TempSample
	TempThreshold float64

	XidSummary string
	XidLines   []string

	LogLines   []string
	LogNote    string
	LogFileTag string
}

// TempSample 是温度/功耗采样的一行。
type TempSample struct {
	Timestamp string
	GPU       int
	TempC     float64
	PowerW    float64
	HasTemp   bool
}

// CompareRow 是压测前后（首次/二次采集）对比的一行。
type CompareRow struct {
	Field  string
	First  string
	Second string
	Diff   bool
}

// ReportInput 是 PDF 六章渲染输入；渲染函数不读取外部状态，全部数据由调用方注入。
type ReportInput struct {
	Device         contract.DeviceInfo
	ModuleStatuses map[string]contract.ModuleStatus
	Sheet          *contract.ConfigSheet
	Hardware       []HardwareSection
	Anomalies      []contract.Anomaly
	Unverified     []string

	Verdict      string
	Reviewer     string
	ReviewReason string
	ReviewedAt   string
	GeneratedAt  string

	StressTools       []StressToolInfo
	StressToolReports []StressToolReport
	StressTaskID      string
	StressTaskDetail  string
	TempSamples       []TempSample
	TempThreshold     float64
	XidLines          []string
	XidSummary        string
	LogSummaries      []string

	CompareRows []CompareRow
	CompareNote string
}

// HardwareTable 是硬件清单章的一张展示表格：Headers 为表头，Rows 为数据行，
// Footers 为“汇总项/汇总值”对（在表格下方以汇总行呈现），Raw 非空时按原始
// 文本行展示（如 nvidia-smi topo/P2P 原始矩阵）。
type HardwareTable struct {
	Title   string
	Headers []string
	Rows    [][]string
	Footers [][]string
	Raw     string
}

// HardwareSection 是单个硬件模块在报告中的展示结构：模块名、状态、可选说明、
// 若干表格与备注。
type HardwareSection struct {
	Module string
	Status string
	Intro  string
	Note   string
	Tables []HardwareTable
}
