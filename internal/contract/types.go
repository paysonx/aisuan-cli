package contract

// Status is the field-level measurement status.
type Status string

// ModuleStatus is the status of an entire hardware module.
type ModuleStatus string

// Mode selects real (run system commands) or mock (deterministic sample) collection.
type Mode string

const (
	ModeReal Mode = "real"
	ModeMock Mode = "mock"
)

// Measurement is a single leaf value: the only shape allowed at a leaf of Module.Data.
type Measurement struct {
	Value  any    `json:"value"`
	Unit   string `json:"unit"`
	Source string `json:"source"`
	Status Status `json:"status"`
	Detail string `json:"detail"`
}

// NewMeasurement builds a Measurement, forcing Value to nil when status != StatusOK
// so a non-ok measurement never carries a guessed or default value.
func NewMeasurement(v any, unit, source string, status Status, detail string) Measurement {
	if status != StatusOK {
		v = nil
	}
	return Measurement{Value: v, Unit: unit, Source: source, Status: status, Detail: detail}
}

// Record is a set of named measurements (a per-device object).
type Record map[string]Measurement

// Module is one hardware module's result. Data is a tree whose leaves are
// Measurement and whose containers are []Measurement / []Record / Record / nested maps.
type Module struct {
	Status   ModuleStatus   `json:"status"`
	Data     map[string]any `json:"data"`
	Warnings []string       `json:"warnings"`
}

// DeviceInfo identifies the machine under test.
type DeviceInfo struct {
	Identity    string `json:"identity"`
	Hostname    string `json:"hostname"`
	OS          string `json:"os"`
	CollectedAt string `json:"collected_at"`
}

// ToolInfo records whether a required tool is present (and its version, when known).
type ToolInfo struct {
	Present bool   `json:"present"`
	Version string `json:"version"`
}

// Report is the top-level JSON document produced by a collection run.
type Report struct {
	SchemaVersion string              `json:"schema_version"`
	Mode          Mode                `json:"mode"`
	RunDir        string              `json:"run_dir,omitempty"`
	Device        DeviceInfo          `json:"device"`
	Toolchain     map[string]ToolInfo `json:"toolchain"`
	Modules       map[string]*Module  `json:"modules"`
}
