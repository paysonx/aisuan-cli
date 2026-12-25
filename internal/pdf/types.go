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

// StressToolReport 是第三章中单个工具的统一模板数据：工具名称、原始命令、
// 原始压测日志贴图。其余字段保留供结果采集与后续补充展示使用，不参与本章当前模板。
type StressToolReport struct {
	Index       int
	Total       int
	Name        string
	Command     string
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

// HardwareSnapshot 是第四章的一张 GPU 硬件快照表。
// 每行代表一张 GPU，Headers 为面向人工阅读的中文字段名；
// Note 在快照不可用（如尚未二次采集或二次采集为模拟数据）时说明原因。
type HardwareSnapshot struct {
	Title   string
	Headers []string
	Rows    [][]string
	Note    string
}

// ECCListTable 是第四章“复查 GPU”的二次采集 ECC 查询列表：Rows 每行依次为
// CLI `aisuan gpu ecc` 的一个 ECC 参数（保留分组与缩进层级），每列对应一张 GPU，
// 单元格保留设备返回的 N/A、Not Supported 等原始值。
type ECCListTable struct {
	Title   string
	Headers []string
	Rows    [][]string
	Note    string
}

// XidQueryRecord 是第四章“压测后的 NVRM Xid 查询记录”中的一项：
// 对应一个压测任务（或未映射到任务的 xid 文件），保留查询结论与完整原始输出，
// 无 Xid 错误时也如实记录查询结果。
type XidQueryRecord struct {
	Index    int
	Tool     string
	TaskID   string
	Status   string
	Source   string
	Summary  string
	RawLines []string
}

// ReportInput 是 PDF 五章渲染输入；渲染函数不读取外部状态，全部数据由调用方注入。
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

	AfterSnapshot   HardwareSnapshot
	SecondECC       ECCListTable
	XidQueryRecords []XidQueryRecord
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
	// ECCGrid 为 true 时使用 ECC 查询列表专用网格渲染（首列 20% + 8 个 GPU 列位
	// 各 10%，行标题两行左对齐、GPU 数据等宽数字），不参与普通硬件表列宽分配。
	ECCGrid bool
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
