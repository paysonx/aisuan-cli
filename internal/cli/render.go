package cli

import (
	"fmt"
	"io"
	"sort"
	"text/tabwriter"

	"aisuan/internal/contract"
)

// flatRow is one flattened leaf of a module's data tree, for table rendering.
type flatRow struct {
	path   string
	value  string
	status string
	detail string
}

// renderReport 用 text/tabwriter 输出对齐的模块表格。
func renderReport(w io.Writer, r *contract.Report) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "MODULE\tSTATUS\tFIELD\tVALUE\tDETAIL")

	names := make([]string, 0, len(r.Modules))
	for name := range r.Modules {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		m := r.Modules[name]
		rows := flattenModule(m.Data)
		if len(rows) == 0 {
			fmt.Fprintf(tw, "%s\t%s\t-\t-\t-\n", name, m.Status.Label())
			continue
		}
		for _, row := range rows {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", name, m.Status.Label(), row.path, row.value, row.detail)
		}
	}
	tw.Flush()
}

// flattenModule 递归展开 Module.Data 树，叶子 Measurement 展开为一行。
func flattenModule(data map[string]any) []flatRow {
	var rows []flatRow
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		switch t := v.(type) {
		case contract.Measurement:
			value := ""
			if t.Status == contract.StatusOK && t.Value != nil {
				value = fmt.Sprintf("%v", t.Value)
			}
			rows = append(rows, flatRow{prefix, value, t.Status.Label(), t.Detail})
		case contract.Record:
			for k, m := range t {
				walk(joinKey(prefix, k), m)
			}
		case map[string]any:
			for k, sub := range t {
				walk(joinKey(prefix, k), sub)
			}
		case []contract.Record:
			for i, rec := range t {
				walk(fmt.Sprintf("%s[%d]", prefix, i), rec)
			}
		case []contract.Measurement:
			for i, m := range t {
				walk(fmt.Sprintf("%s[%d]", prefix, i), m)
			}
		default:
			rows = append(rows, flatRow{prefix, fmt.Sprintf("%v", t), "", ""})
		}
	}
	for k, v := range data {
		walk(k, v)
	}
	return rows
}

func joinKey(prefix, k string) string {
	if prefix == "" {
		return k
	}
	return prefix + "." + k
}

// renderToolchain 输出 check-tools 的工具探测表。
func renderToolchain(w io.Writer, tools map[string]contract.ToolInfo) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "TOOL\tPRESENT\tVERSION")

	names := make([]string, 0, len(tools))
	for name := range tools {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		info := tools[name]
		present := "no"
		if info.Present {
			present = "yes"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\n", name, present, info.Version)
	}
	tw.Flush()
}
