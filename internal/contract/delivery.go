package contract

// Anomaly 是交付过程中的一条异常记录，按模块归集，进入 PDF 异常清单章。
type Anomaly struct {
	Module  string `json:"module"`
	Level   string `json:"level"` // warning | error
	Message string `json:"message"`
}

// SheetItem 是实测配置单的一行。
type SheetItem struct {
	Module string `json:"module"`
	Field  string `json:"field"`
	Value  string `json:"value"`
	Unit   string `json:"unit"`
	Source string `json:"source"` // 数据来源（命令/文件路径）
	Status Status `json:"status"` // 复用采集状态：仅 ok 表示该行数据可信
}

// ConfigSheet 是实测配置单：只记录实测值，不做任何基线比对。
type ConfigSheet struct {
	SchemaVersion string      `json:"schema_version"`
	Device        DeviceInfo  `json:"device"`
	GeneratedAt   string      `json:"generated_at"` // RFC3339
	Items         []SheetItem `json:"items"`
}

// EvidencePackage 是 Z6 生成的证据包清单，随证据包一同归档。
type EvidencePackage struct {
	Dir         string    `json:"dir"`          // 证据包根目录（绝对路径）
	PDF         string    `json:"pdf"`          // 报告 PDF 相对路径
	RawLogs     string    `json:"raw_logs"`     // 硬件 raw 日志目录相对路径
	ConfigSheet string    `json:"config_sheet"` // 配置单 JSON 相对路径
	Anomalies   []Anomaly `json:"anomalies"`
	Unverified  []string  `json:"unverified"` // 未实机验证能力声明，仅写入证据包（PDF 不再展示附注章）
}
