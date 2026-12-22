package contract

// Verdict 是人工复核结论；机器绝不自动作出合格判定。
type Verdict string

const (
	VerdictPass Verdict = "pass" // 通过
	VerdictFail Verdict = "fail" // 不通过
	VerdictHold Verdict = "hold" // 暂缓
)

// Label 返回结论中文名。
func (v Verdict) Label() string {
	switch v {
	case VerdictPass:
		return "通过"
	case VerdictFail:
		return "不通过"
	case VerdictHold:
		return "暂缓"
	default:
		return string(v)
	}
}

// Valid 校验结论取值合法。
func (v Verdict) Valid() bool {
	switch v {
	case VerdictPass, VerdictFail, VerdictHold:
		return true
	default:
		return false
	}
}

// ReviewRecord 记录复核结论、经办人与时间，随报告进入 PDF 封面与结论栏。
type ReviewRecord struct {
	Verdict    Verdict `json:"verdict"`
	Reviewer   string  `json:"reviewer"`
	Reason     string  `json:"reason,omitempty"`
	ReviewedAt string  `json:"reviewed_at"` // RFC3339
}
