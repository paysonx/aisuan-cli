package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"aisuan/internal/collector"
	"aisuan/internal/contract"
)

// exitError 携带进程退出码与（可选）错误消息，由 execute 统一映射。
type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

// NewExitError 构造一个携带退出码的错误，供其他包（如 tui）通过 RunCommand 返回。
func NewExitError(code int, msg string) error {
	return &exitError{code: code, msg: msg}
}

// rootOpts 汇总根命令的全部 flag。
type rootOpts struct {
	mock, json, verbose, noPager bool
	output, config               string
	machineID                    string
	run                          string

	cpu, memory, disk, network, gpu, bmc, raid, oem, psu, all bool
}

// Execute 是 CLI 的进程入口：os.Exit(cli.Execute())。
func Execute() int {
	return executeWithIO(os.Args[1:], os.Stdout, os.Stdin)
}

// execute 以注入参数与输出执行 CLI，返回进程退出码（测试用）。
func execute(args []string, out io.Writer) int {
	return executeWithIO(args, out, strings.NewReader(""))
}

func executeWithIO(args []string, out io.Writer, in io.Reader) int {
	return executeWithRuntime(args, out, in, defaultRuntime())
}

// executeWithRuntime 以注入运行时执行 CLI，返回进程退出码。
func executeWithRuntime(args []string, out io.Writer, in io.Reader, rt *runtime) int {
	root := newRootCmdWithRuntime(out, in, rt)
	return RunCommand(root, args, out)
}

// RunCommand 执行一个已构建好的命令树，并把 exitError 统一映射成进程退出码。
func RunCommand(root *cobra.Command, args []string, out io.Writer) int {
	args = normalizeStressArgs(args)
	root.SetArgs(args)
	root.SetOut(out)
	root.SetErr(out)
	root.SilenceUsage = true
	root.SilenceErrors = true

	if err := root.Execute(); err != nil {
		var ee *exitError
		if errors.As(err, &ee) {
			if ee.msg != "" {
				fmt.Fprintln(out, ee.msg)
			}
			return ee.code
		}
		fmt.Fprintln(out, err.Error())
		return contract.ExitError
	}
	return contract.ExitOK
}

// NewRootCmd 构建使用默认真实运行时的命令树并注入输出/输入。
// tui 子命令不在此处注册（避免 cli 反向依赖 tui），由入口按需挂载。
func NewRootCmd(out io.Writer, in io.Reader) *cobra.Command {
	return newRootCmdWithRuntime(out, in, defaultRuntime())
}

// newRootCmdWithRuntime 构建命令树并注入输出/输入与运行时。
func newRootCmdWithRuntime(out io.Writer, in io.Reader, rt *runtime) *cobra.Command {
	if rt == nil {
		rt = defaultRuntime()
	}
	var opts rootOpts

	root := &cobra.Command{
		Use:   "aisuan",
		Short: "Ubuntu Server 服务器交付验收与硬件诊断工具",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			return runCollect(&opts, out, in)
		},
	}

	// 持久 flag（--output/--config 为 M2 预留，M1 不生效）。
	root.PersistentFlags().BoolVar(&opts.mock, "mock", false, "使用模拟数据（确定性样例）")
	root.PersistentFlags().BoolVar(&opts.json, "json", false, "输出 JSON 报告")
	root.PersistentFlags().BoolVar(&opts.verbose, "verbose", false, "输出详细日志（M1 预留）")
	root.PersistentFlags().StringVar(&opts.output, "output", "", "报告输出路径（M2 预留）")
	root.PersistentFlags().StringVar(&opts.config, "config", "", "配置文件路径（M2 预留）")
	root.PersistentFlags().BoolVar(&opts.noPager, "no-pager", false, "关闭终端分页（默认 TTY 下自动分页）")
	root.PersistentFlags().StringVar(&opts.machineID, "machine-id", "", "交付流程使用的机器标识（默认取主机名）")

	// 查询 flag（互斥，恰好一个）。设为持久 flag 以便新子命令与根命令兼容。
	root.PersistentFlags().BoolVar(&opts.cpu, "cpu", false, "采集 CPU 模块")
	root.PersistentFlags().BoolVar(&opts.memory, "memory", false, "采集内存模块")
	root.PersistentFlags().BoolVar(&opts.disk, "disk", false, "采集磁盘模块")
	root.PersistentFlags().BoolVar(&opts.network, "network", false, "采集网卡模块")
	root.PersistentFlags().BoolVar(&opts.gpu, "gpu", false, "采集 GPU 模块")
	root.PersistentFlags().BoolVar(&opts.bmc, "bmc", false, "采集 BMC 模块")
	root.PersistentFlags().BoolVar(&opts.raid, "raid", false, "采集 RAID 模块")
	root.PersistentFlags().BoolVar(&opts.oem, "oem", false, "采集服务器 OEM 信息模块")
	root.PersistentFlags().BoolVar(&opts.psu, "psu", false, "采集电源（PSU）模块")
	root.PersistentFlags().BoolVar(&opts.all, "all", false, "采集全部模块")

	root.AddCommand(
		newCheckToolsCmd(out, rt),
		newPrecheckCmd(out, &opts, rt),
		newCollectCmd(out, &opts, rt),
		newPresetsCmd(out, in, &opts, rt),
		newStressPrepCmd(out, in, &opts, rt),
		newGPUCmd(out, in, &opts, rt),
		newTaskCmd(out, in, &opts, rt),
		newFlowCmd(out, &opts, rt),
		newSecondCollectCmd(out, &opts, rt),
		newReviewCmd(out, in, &opts, rt),
		newReportCmd(out, &opts, rt),
		newAgentCmd(out, &opts, rt),
	)
	return root
}

const gpuSectionsHelp = "info, nvlink, topo, p2p, ecc"

func validGPUSection(section string) bool {
	switch section {
	case "info", "nvlink", "topo", "p2p", "ecc":
		return true
	}
	return false
}

// newGPUCmd 构建 `aisuan gpu <section>` 子命令，只渲染 GPU 的某个数据分区；
// 同时挂载 `aisuan gpu stress` 压测命令树。
func newGPUCmd(out io.Writer, in io.Reader, opts *rootOpts, rt *runtime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gpu <section>",
		Short: "仅查看 GPU 的某个数据分区，或运行 GPU 压测",
		Long: "仅查看 GPU 的某个数据分区。\n\n可用分区:\n" +
			"  info    GPU 基础信息（query-gpu 与 nvidia-smi -q）\n" +
			"  nvlink  NVLink 链路状态（nvidia-smi nvlink --status）\n" +
			"  topo    整机拓扑矩阵（nvidia-smi topo -m）\n" +
			"  p2p     PCIe/NVLink P2P 矩阵（topo -p2p p/n）\n" +
			"  ecc     ECC 参数树表（nvidia-smi -q -d ECC）\n\n" +
			"压测与诊断子命令见 `aisuan gpu stress --help`。",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return cmd.Help()
			}
			section := args[0]
			if !validGPUSection(section) {
				return &exitError{
					code: contract.ExitError,
					msg:  fmt.Sprintf("未知 GPU 分区 %q（可选: %s）", section, gpuSectionsHelp),
				}
			}
			return runGPU(opts, out, in, section)
		},
	}
	cmd.AddCommand(newGPUStressCmd(out, in, opts, rt))
	return cmd
}

// newCheckToolsCmd 构建 check-tools 子命令。
func newCheckToolsCmd(out io.Writer, rt *runtime) *cobra.Command {
	return &cobra.Command{
		Use:   "check-tools",
		Short: "检测依赖工具是否存在",
		RunE: func(cmd *cobra.Command, args []string) error {
			_, code := runToolDetection(rt, out)
			return &exitError{code: code}
		},
	}
}

// runCollect 校验参数、采集、渲染，并映射退出码。
func runCollect(o *rootOpts, out io.Writer, in io.Reader) error {
	names, err := o.selectedModules()
	if err != nil {
		return &exitError{code: contract.ExitError, msg: err.Error()}
	}
	mode := contract.ModeReal
	if o.mock {
		mode = contract.ModeMock
	}

	report, err := collector.CollectReport(context.Background(), mode, names)
	if err != nil {
		return &exitError{code: contract.ExitError, msg: err.Error()}
	}

	if o.json {
		if err := writeReportJSON(out, report); err != nil {
			return &exitError{code: contract.ExitError, msg: err.Error()}
		}
	} else {
		var text bytes.Buffer
		renderReport(&text, report)
		writePagedOutput(out, in, text.String(), o.noPager)
	}

	for _, m := range report.Modules {
		if m.Status != contract.ModuleOK {
			return &exitError{code: contract.ExitPartial}
		}
	}
	return nil
}

// runGPU 采集 GPU 模块并只渲染指定分区。
func runGPU(o *rootOpts, out io.Writer, in io.Reader, section string) error {
	mode := contract.ModeReal
	if o.mock {
		mode = contract.ModeMock
	}
	report, err := collector.CollectReport(context.Background(), mode, []string{"gpu"})
	if err != nil {
		return &exitError{code: contract.ExitError, msg: err.Error()}
	}

	if o.json {
		if err := writeReportJSON(out, filterGPUReportBySection(report, section)); err != nil {
			return &exitError{code: contract.ExitError, msg: err.Error()}
		}
	} else {
		var text bytes.Buffer
		renderGPUModuleSection(&text, report.Modules["gpu"], section)
		writePagedOutput(out, in, text.String(), o.noPager)
	}

	if m := report.Modules["gpu"]; m != nil && m.Status != contract.ModuleOK {
		return &exitError{code: contract.ExitPartial}
	}
	return nil
}

func writeReportJSON(out io.Writer, report *contract.Report) error {
	b, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	fmt.Fprintln(out, string(b))
	return nil
}

// gpuInfoJSONKeys 是 info 分区 JSON 中每张 GPU 保留的字段
// （query-gpu 基础信息与 -q 的 PCIe 字段）。
var gpuInfoJSONKeys = []string{
	"index", "model", "architecture", "serial", "pci_bus_id", "memory", "power", "current_power_limit",
	"temperature", "vbios_version", "image_version", "ecc_status",
	"pcie_info", "pcie_gen_max", "pcie_gen_current",
	"pcie_link_width_max", "pcie_link_width_current",
}

// filterGPUReportBySection 返回只包含 gpu 指定分区数据的报告副本，
// 使 `gpu <section> --json` 与对应文本输出表达同一分区，而不是整个 GPU 模块。
func filterGPUReportBySection(report *contract.Report, section string) *contract.Report {
	if report == nil {
		return nil
	}
	m, ok := report.Modules["gpu"]
	if !ok || m == nil {
		return report
	}
	cloned := *report
	cloned.Modules = make(map[string]*contract.Module, len(report.Modules))
	for name, mod := range report.Modules {
		cloned.Modules[name] = mod
	}
	gm := *m
	gm.Data = filterGPUSectionData(m.Data, section)
	cloned.Modules["gpu"] = &gm
	return &cloned
}

// filterGPUSectionData 按分区裁剪 gpu 模块的 Data；非 ok 模块保留原始数据以便仍能看到错误原因。
func filterGPUSectionData(data map[string]any, section string) map[string]any {
	out := map[string]any{}
	if data == nil {
		return out
	}
	if !hasOKMeasurement(data) {
		for k, v := range data {
			out[k] = v
		}
		return out
	}
	return selectGPUSectionData(data, section)
}

// selectGPUSectionData selects section fields even when every measurement failed.
func selectGPUSectionData(data map[string]any, section string) map[string]any {
	out := map[string]any{}
	switch section {
	case "info":
		out["gpus"] = filterGPURecords(data["gpus"], gpuInfoJSONKeys)
	case "ecc":
		keys := []string{"index", "model", "pci_bus_id"}
		for _, row := range eccTreeRows {
			if row.key != "" {
				keys = append(keys, row.key)
			}
		}
		out["gpus"] = filterGPURecords(data["gpus"], keys)
	case "nvlink":
		copyGPUDataKeys(out, data, "nvlink_status")
	case "topo":
		copyGPUDataKeys(out, data, "nvlink_topology")
	case "p2p":
		copyGPUDataKeys(out, data, "p2p_pcie", "p2p_nvlink")
	default:
		for k, v := range data {
			out[k] = v
		}
	}
	return out
}

// filterGPURecords 按字段集合裁剪 GPU 记录。
func filterGPURecords(raw any, keys []string) []contract.Record {
	gpus, _ := raw.([]contract.Record)
	result := make([]contract.Record, 0, len(gpus))
	for _, g := range gpus {
		rec := contract.Record{}
		for _, k := range keys {
			if v, ok := g[k]; ok {
				rec[k] = v
			}
		}
		result = append(result, rec)
	}
	return result
}

// copyGPUDataKeys 复制 Data 中指定键（不存在则跳过）。
func copyGPUDataKeys(dst, src map[string]any, keys ...string) {
	for _, k := range keys {
		if v, ok := src[k]; ok {
			dst[k] = v
		}
	}
}

// gpuDiagnosticSources matches the command prefixes used by the GPU collector.
// Raw command measurements store their results directly in the module data.
var gpuDiagnosticSources = []struct {
	section, command, key string
}{
	{"info", "nvidia-smi -q", ""},
	{"ecc", "nvidia-smi -q -d ECC", ""},
	{"topo", "nvidia-smi topo -m", "nvlink_topology"},
	{"nvlink", "nvidia-smi nvlink --status", "nvlink_status"},
	{"p2p", "nvidia-smi topo -p2p p", "p2p_pcie"},
	{"p2p", "nvidia-smi topo -p2p n", "p2p_nvlink"},
}

func gpuSectionWarnings(warnings []string, section string) []string {
	var selected []string
	for _, warning := range warnings {
		command, _, _ := strings.Cut(warning, " 失败: ")
		include := true
		for _, source := range gpuDiagnosticSources {
			if source.command == command {
				include = source.section == section
				break
			}
		}
		if include {
			selected = append(selected, warning)
		}
	}
	return selected
}

// renderGPUModuleSection 输出 GPU 模块头、指定分区内容与告警。
func renderGPUModuleSection(w io.Writer, m *contract.Module, section string) {
	if m == nil {
		writeModuleTitle(w, "gpu", contract.ModuleMissing)
		return
	}
	writeModuleTitle(w, "gpu", m.Status)
	if m.Status == contract.ModuleOK || hasOKMeasurement(m.Data) {
		renderGPUSection(w, section, m.Data)
	}
	writeModuleDiagnostics(w, m.Status, selectGPUSectionData(m.Data, section), gpuSectionWarnings(m.Warnings, section))
}

// selectedModules 解析互斥的查询 flag，返回要采集的模块名（空切片表示全部）。
func (o *rootOpts) selectedModules() ([]string, error) {
	names := []string{}
	if o.cpu {
		names = append(names, "cpu")
	}
	if o.memory {
		names = append(names, "memory")
	}
	if o.disk {
		names = append(names, "disk")
	}
	if o.network {
		names = append(names, "network")
	}
	if o.gpu {
		names = append(names, "gpu")
	}
	if o.bmc {
		names = append(names, "bmc")
	}
	if o.raid {
		names = append(names, "raid")
	}
	if o.oem {
		names = append(names, "oem")
	}
	if o.psu {
		names = append(names, "psu")
	}

	if o.all {
		if len(names) > 0 {
			return nil, fmt.Errorf("--all 与单项查询 flag 互斥")
		}
		return nil, nil
	}
	switch len(names) {
	case 0:
		return nil, fmt.Errorf("需指定一个查询模块（--all 或 --<模块>）")
	case 1:
		return names, nil
	default:
		return nil, fmt.Errorf("查询 flag 互斥，只能指定一个")
	}
}
