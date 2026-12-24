package contract

// ProgressSummary 是节点在心跳中上报的当前进度摘要，供服务端展示交付/压测进度。
type ProgressSummary struct {
	Phase   string `json:"phase"`  // 例如 "delivery" / "stress" / "idle"
	Step    string `json:"step"`   // 当前六步之一或 ""
	Status  string `json:"status"` // pending|running|success|failed
	Detail  string `json:"detail,omitempty"`
	Percent int    `json:"percent"` // 0-100
}
