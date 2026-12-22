package report

import (
	"fmt"
	"sort"
	"strings"

	"aisuan/internal/contract"
)

// CollectAnomalies 归集采集报告中的异常：
// 模块状态 missing/error → error 级别；partial → warning 级别；
// 模块的每条 Warning 均生成一条 warning 级别异常。
// 输出按模块名排序，模块内先状态异常后警告，保持确定性。
func CollectAnomalies(rep *contract.Report) []contract.Anomaly {
	out := make([]contract.Anomaly, 0)
	if rep == nil {
		return out
	}
	names := make([]string, 0, len(rep.Modules))
	for name := range rep.Modules {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		mod := rep.Modules[name]
		if mod == nil {
			out = append(out, contract.Anomaly{Module: name, Level: "error", Message: "模块结果为空（未采集）"})
			continue
		}
		if mod.Status != contract.ModuleOK {
			level := "warning"
			switch mod.Status {
			case contract.ModuleMissing, contract.ModuleError:
				level = "error"
			}
			out = append(out, contract.Anomaly{
				Module:  name,
				Level:   level,
				Message: fmt.Sprintf("模块状态：%s（%s）", mod.Status.Label(), mod.Status),
			})
		}
		for _, warning := range mod.Warnings {
			text := strings.TrimSpace(warning)
			if text == "" {
				continue
			}
			out = append(out, contract.Anomaly{Module: name, Level: "warning", Message: text})
		}
	}
	return out
}

// DefaultUnverified 返回当前版本未在目标真机上逐项验证的能力声明，逐条写入证据包与 PDF 附注章。
func DefaultUnverified() []string {
	return []string{
		"温度保护触发后的实机停止闭环：温度/功耗采样与超温取消压测任务仅通过注入式测试验证，尚未在全部目标 GPU 机型上实机验证。",
		"长时间压测稳定性：gpu-burn 等工具的 30 分钟/长时压测仅验证了命令编排与日志跟随，未完成全部机型的长时间真机验证。",
		"NVRM Xid 捕获依赖内核 dmesg 权限与驱动日志格式，未在所有内核/驱动版本上实机验证。",
		"BMC、RAID、电源（PSU）与智能网卡的部分带外/固件类字段依赖厂商工具输出格式，未在全部型号上实机枚举验证。",
		"节点心跳上报（aisuan agent）与 Web 服务端真实网络链路未在目标生产内网环境验证。",
		"mock 模式采集数据仅用于流程演练，未纳入本正式报告；所有配置单条目均来自 real 模式采集。",
	}
}

// EvidenceInput 是构建证据包清单的输入。
type EvidenceInput struct {
	RunDir      string
	Sheet       *contract.ConfigSheet
	Anomalies   []contract.Anomaly
	Unverified  []string
	PDF         string
	RawLogs     string
	ConfigSheet string
}

// BuildEvidencePackage 生成证据包清单（相对路径 + 异常列表 + 未验证声明）。
func BuildEvidencePackage(in EvidenceInput) *contract.EvidencePackage {
	pdfPath := in.PDF
	if strings.TrimSpace(pdfPath) == "" {
		pdfPath = "report.pdf"
	}
	rawLogs := in.RawLogs
	if strings.TrimSpace(rawLogs) == "" {
		rawLogs = "raw"
	}
	configSheet := in.ConfigSheet
	if strings.TrimSpace(configSheet) == "" {
		configSheet = "config-sheet.json"
	}
	anomalies := in.Anomalies
	if anomalies == nil {
		anomalies = []contract.Anomaly{}
	}
	unverified := in.Unverified
	if unverified == nil {
		unverified = DefaultUnverified()
	}
	return &contract.EvidencePackage{
		Dir:         in.RunDir,
		PDF:         pdfPath,
		RawLogs:     rawLogs,
		ConfigSheet: configSheet,
		Anomalies:   anomalies,
		Unverified:  append([]string(nil), unverified...),
	}
}
