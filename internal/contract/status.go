package contract

const (
	StatusOK          Status = "ok"
	StatusUnknown     Status = "unknown"
	StatusNoDevice    Status = "no_device"
	StatusUnsupported Status = "unsupported"
	StatusError       Status = "error"
)

const (
	ModuleOK          ModuleStatus = "ok"
	ModulePartial     ModuleStatus = "partial"
	ModuleMissing     ModuleStatus = "missing"
	ModuleLimited     ModuleStatus = "limited"
	ModuleUnsupported ModuleStatus = "unsupported"
	ModuleError       ModuleStatus = "error"
)

func (s Status) Label() string {
	switch s {
	case StatusOK:
		return "正常"
	case StatusUnknown:
		return "未知"
	case StatusNoDevice:
		return "无设备"
	case StatusUnsupported:
		return "不支持"
	case StatusError:
		return "读取失败"
	default:
		return string(s)
	}
}

func (m ModuleStatus) Label() string {
	switch m {
	case ModuleOK:
		return "正常"
	case ModulePartial:
		return "部分"
	case ModuleMissing:
		return "缺失"
	case ModuleLimited:
		return "检测受限"
	case ModuleUnsupported:
		return "不支持"
	case ModuleError:
		return "失败"
	default:
		return string(m)
	}
}
