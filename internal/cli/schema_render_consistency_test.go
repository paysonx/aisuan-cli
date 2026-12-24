package cli

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"aisuan/internal/contract"
)

// schemaModuleNames enumerates every module declared in contract.ModuleSchema.
var schemaModuleNames = []string{"cpu", "memory", "disk", "network", "gpu", "bmc", "raid", "oem", "psu"}

// schemaMockValue returns the sentinel placed at key's data path. The sentinel
// embeds the key so seeing it in CLI output proves the renderer consumed that
// exact measurement path, not merely a label with the same wording.
func schemaMockValue(key string) any {
	if key == "disks.capacity" {
		// disk capacity is rendered via humanBytes (numeric input only).
		return int64(64 * 1024 * 1024 * 1024)
	}
	return "v[" + key + "]"
}

// schemaExpectedOutput is the text schemaMockValue should produce in CLI output.
func schemaExpectedOutput(key string) string {
	if key == "disks.capacity" {
		return "64.0G"
	}
	return "v[" + key + "]"
}

// schemaMockData builds Module.Data with one full record for every schema field
// of the module, so any label/key the renderer fails to display is exposed.
func schemaMockData(t *testing.T, name string) map[string]any {
	t.Helper()
	fields, ok := contract.ModuleSchema(name)
	if !ok {
		t.Fatalf("contract.ModuleSchema(%q) ok = false, want true", name)
	}
	data := map[string]any{}
	for _, f := range fields {
		for _, key := range strings.Split(f.Key, "+") {
			if key == "dimms.count" {
				// 合成键：渲染为行号，Data 中没有对应测量值。
				continue
			}
			setSchemaDataPath(t, data, key, schemaMockValue(key))
		}
	}
	if name == "network" {
		linkNetworkSchemaFixture(t, data)
	}
	return data
}

// setSchemaDataPath writes one measurement into Module.Data following the
// "key" / "array.field" conventions documented on contract.ModuleField.
func setSchemaDataPath(t *testing.T, data map[string]any, key string, value any) {
	t.Helper()
	m := contract.NewMeasurement(value, "", "mock", contract.StatusOK, "")
	array, field, isArray := strings.Cut(key, ".")
	if !isArray {
		data[key] = m
		return
	}
	records, ok := data[array].([]contract.Record)
	if !ok || len(records) == 0 {
		records = append(records, contract.Record{})
	}
	records[0][field] = m
	data[array] = records
}

// linkNetworkSchemaFixture wires the cross-record references the network
// renderer uses to derive the CX RDMA and next-boot cells. The link targets
// (pci_functions, rdma_device, port, pci_address) are renderer inputs that are
// intentionally not display fields, so the schema does not declare them.
func linkNetworkSchemaFixture(t *testing.T, data map[string]any) {
	t.Helper()
	nics, ok := data["pci_nics"].([]contract.Record)
	if !ok || len(nics) == 0 {
		t.Fatal("network mock missing pci_nics record")
	}
	addr := fmt.Sprint(nics[0]["pci_address"].Value)
	rdma := fmt.Sprint(nics[0]["rdma_device"].Value)

	cards := data["cx_cards"].([]contract.Record)
	cards[0]["pci_functions"] = contract.NewMeasurement(addr, "", "mock", contract.StatusOK, "")

	ports := data["rdma_ports"].([]contract.Record)
	ports[0]["rdma_device"] = contract.NewMeasurement(rdma, "", "mock", contract.StatusOK, "")
	ports[0]["port"] = contract.NewMeasurement("1", "", "mock", contract.StatusOK, "")

	configs := data["port_configs"].([]contract.Record)
	configs[0]["pci_address"] = contract.NewMeasurement(addr, "", "mock", contract.StatusOK, "")
}

func renderSchemaModuleText(name string, data map[string]any) string {
	return stripANSI(RenderReportText(&contract.Report{
		Mode: contract.ModeMock,
		Modules: map[string]*contract.Module{
			name: {Status: contract.ModuleOK, Data: data},
		},
	}))
}

// TestModuleSchemaFieldsRenderInCLIText asserts the forward direction: every
// field the Web schema declares for a module is rendered by the CLI text
// renderer, and its value is read from the declared data path.
func TestModuleSchemaFieldsRenderInCLIText(t *testing.T) {
	for _, name := range schemaModuleNames {
		t.Run(name, func(t *testing.T) {
			if _, ok := moduleTitles[name]; !ok {
				t.Errorf("moduleTitles has no title for schema module %q", name)
			}
			fields, ok := contract.ModuleSchema(name)
			if !ok {
				t.Fatalf("contract.ModuleSchema(%q) ok = false, want true", name)
			}
			out := renderSchemaModuleText(name, schemaMockData(t, name))
			for _, f := range fields {
				if !strings.Contains(out, f.Label) {
					t.Errorf("CLI output for module %q is missing schema label %q (key %q)\n%s", name, f.Label, f.Key, out)
				}
				for _, key := range strings.Split(f.Key, "+") {
					if key == "dimms.count" {
						continue
					}
					want := schemaExpectedOutput(key)
					if !strings.Contains(out, want) {
						t.Errorf("CLI output for module %q is missing value %q for key %q (field label %q)\n%s", name, want, key, f.Label, out)
					}
				}
			}
		})
	}
}

// Labels that are structural (table columns, section titles, ECC group rows)
// rather than schema-declared display fields.
var nonFieldLabels = map[string]bool{
	"字段":     true,
	"值":      true,
	"设备":     true,
	"ECC 参数": true,

	"基础网卡":     true,
	"CX 网卡":    true,
	"基本信息":     true,
	"逻辑盘":      true,
	"物理盘":      true,
	"GPU 基本信息": true,
	"ECC 错误统计": true,

	"ECC 模式":         true,
	"ECC 错误":         true,
	"本次运行（Volatile）": true,
	"累计（Aggregate）":  true,
	"累计不可纠正 SRAM 错误来源（Aggregate）": true,
}

var (
	sectionTitleRE     = regexp.MustCompile(`^── (.+) ──$`)
	dynamicGPUHeaderRE = regexp.MustCompile(`^(?:GPU|NIC)\S+`)
)

// isRenderedFieldLabel reports whether a cell/title is a display field label
// (as opposed to a structural table header, section title, or GPU column name).
func isRenderedFieldLabel(s string) bool {
	if s == "" || nonFieldLabels[s] || dynamicGPUHeaderRE.MatchString(s) {
		return false
	}
	return true
}

func tableCells(line string) []string {
	parts := strings.Split(strings.TrimSpace(line), "│")
	if len(parts) < 2 {
		return nil
	}
	parts = parts[1 : len(parts)-1]
	cells := make([]string, len(parts))
	for i, p := range parts {
		cells[i] = strings.TrimSpace(p)
	}
	return cells
}

// renderedFieldLabels extracts the field labels the CLI text renderer actually
// displays: table headers, footer labels, section titles, OEM row labels, and
// ECC parameter row labels.
func renderedFieldLabels(t *testing.T, out string) []string {
	t.Helper()
	var labels []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if isRenderedFieldLabel(s) {
			labels = append(labels, s)
		}
	}

	const (
		stateOutside = iota
		stateExpectHeader
		stateAfterHeader
		stateBody
		stateFooter
	)
	state := stateOutside
	firstColIsLabel := false

	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "┌"):
			state = stateExpectHeader
			firstColIsLabel = false
			continue
		case strings.HasPrefix(trimmed, "└"):
			state = stateOutside
			continue
		case strings.HasPrefix(trimmed, "├"):
			switch state {
			case stateAfterHeader:
				state = stateBody
			case stateBody:
				state = stateFooter
			}
			continue
		}

		if state == stateOutside {
			if m := sectionTitleRE.FindStringSubmatch(trimmed); m != nil {
				add(m[1])
			}
			continue
		}
		if !strings.HasPrefix(trimmed, "│") {
			continue
		}
		cells := tableCells(trimmed)
		switch state {
		case stateExpectHeader:
			for _, c := range cells {
				add(c)
			}
			firstColIsLabel = len(cells) > 0 && (cells[0] == "ECC 参数" || cells[0] == "字段")
			state = stateAfterHeader
		case stateBody:
			if firstColIsLabel && len(cells) > 0 {
				add(cells[0])
			}
		case stateFooter:
			if len(cells) > 0 {
				add(cells[0])
			}
		}
	}
	return labels
}

// TestCLITextFieldsAreDeclaredInSchema asserts the reverse direction: every
// field label the CLI renderer displays is declared in contract.ModuleSchema,
// so a new CLI column cannot silently drift away from the Web schema.
func TestCLITextFieldsAreDeclaredInSchema(t *testing.T) {
	for _, name := range schemaModuleNames {
		t.Run(name, func(t *testing.T) {
			fields, ok := contract.ModuleSchema(name)
			if !ok {
				t.Fatalf("contract.ModuleSchema(%q) ok = false, want true", name)
			}
			out := renderSchemaModuleText(name, schemaMockData(t, name))

			want := make(map[string]bool, len(fields))
			for _, f := range fields {
				want[f.Label] = true
			}
			got := make(map[string]bool)
			for _, label := range renderedFieldLabels(t, out) {
				got[label] = true
				if !want[label] {
					t.Errorf("CLI renders field label %q for module %q but contract.ModuleSchema does not declare it", label, name)
				}
			}
			for _, f := range fields {
				if !got[f.Label] {
					t.Errorf("contract.ModuleSchema declares label %q for module %q but CLI text does not render it as a field label", f.Label, name)
				}
			}
		})
	}
}

// TestSchemaModuleNamesMatchRenderer guards the module count: every module the
// CLI knows how to title must have a schema, and the test list must cover all
// of them.
func TestSchemaModuleNamesMatchRenderer(t *testing.T) {
	listed := make(map[string]bool, len(schemaModuleNames))
	for _, name := range schemaModuleNames {
		listed[name] = true
		if _, ok := contract.ModuleSchema(name); !ok {
			t.Errorf("contract.ModuleSchema(%q) ok = false, want true", name)
		}
	}
	if len(listed) != len(schemaModuleNames) {
		t.Errorf("schemaModuleNames has duplicates: %v", schemaModuleNames)
	}
	for name := range moduleTitles {
		if !listed[name] {
			t.Errorf("renderer knows module %q but schemaModuleNames does not cover it", name)
		}
	}
}
