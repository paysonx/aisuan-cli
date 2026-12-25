package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/stress"
)

const presetsFileName = "stress-presets.json"

// presetsFilePath 返回用户预设文件路径：<root>/state/stress-presets.json。
func presetsFilePath(root string) string {
	return filepath.Join(root, "state", presetsFileName)
}

// loadUserPresets 读取用户自定义预设（StressProfile 数组）；文件不存在视为空列表。
func loadUserPresets(root string) ([]contract.StressProfile, error) {
	path := presetsFilePath(root)
	var presets []contract.StressProfile
	if err := delivery.ReadJSON(path, &presets); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []contract.StressProfile{}, nil
		}
		return nil, fmt.Errorf("读取用户预设失败: %w", err)
	}
	if presets == nil {
		presets = []contract.StressProfile{}
	}
	return presets, nil
}

// saveUserPresets 原子写入用户自定义预设。
func saveUserPresets(root string, presets []contract.StressProfile) error {
	if presets == nil {
		presets = []contract.StressProfile{}
	}
	return delivery.WriteJSON(presetsFilePath(root), presets)
}

// validateStressProfile 校验新增预设：名称非空且不与内置/已有预设重名，
// 至少一个工具，工具须为受支持的压测工具且时长非负。
func validateStressProfile(p contract.StressProfile, existing []contract.StressProfile) error {
	name := strings.TrimSpace(p.Name)
	if name == "" {
		return errors.New("预设名称不能为空")
	}
	if name != p.Name {
		return fmt.Errorf("预设名称不能包含首尾空白: %q", p.Name)
	}
	builtin := contract.DefaultStressProfile()
	if name == builtin.Name || name == "默认" {
		return fmt.Errorf("预设名称 %q 与内置默认预设重名", name)
	}
	for _, e := range existing {
		if e.Name == name {
			return fmt.Errorf("预设名称 %q 已存在", name)
		}
	}
	if len(p.Tools) == 0 {
		return errors.New("预设至少包含一个压测工具")
	}
	for i, tool := range p.Tools {
		if _, ok := stress.ByName(tool.Name); !ok {
			return fmt.Errorf("第 %d 个工具 %q 不受支持（可用：%s）", i+1, tool.Name, supportedToolNames())
		}
		if tool.Duration < 0 {
			return fmt.Errorf("工具 %s 的时长不能为负数: %d", tool.Name, tool.Duration)
		}
	}
	return nil
}

// supportedToolNames 返回受支持压测工具名（按注册顺序）。
func supportedToolNames() string {
	adapters := stress.Registry()
	names := make([]string, 0, len(adapters))
	for _, a := range adapters {
		names = append(names, a.Type())
	}
	return strings.Join(names, ", ")
}

// formatToolSpec 把单个工具格式化为 "名称 时长s [args: ...]"。
func formatToolSpec(t contract.StressTool) string {
	dur := fmt.Sprintf("%ds", t.Duration)
	if t.Duration == 0 {
		dur = "默认时长"
	}
	spec := t.Name + " " + dur
	if len(t.Args) > 0 {
		spec += " [args: " + strings.Join(t.Args, " ") + "]"
	}
	return spec
}

// profileToolsSummary 把工具组合格式化为逗号分隔摘要。
func profileToolsSummary(p contract.StressProfile) string {
	parts := make([]string, 0, len(p.Tools))
	for _, t := range p.Tools {
		parts = append(parts, formatToolSpec(t))
	}
	return strings.Join(parts, ", ")
}

// profileTotalDuration 返回组合总时长（秒）；含 0 时长（工具默认）时第二返回值为 false。
func profileTotalDuration(p contract.StressProfile) (int, bool) {
	total := 0
	for _, t := range p.Tools {
		if t.Duration <= 0 {
			return 0, false
		}
		total += t.Duration
	}
	return total, true
}

// renderPresetList 输出内置默认预设与用户预设列表。
func renderPresetList(out io.Writer, user []contract.StressProfile) {
	fmt.Fprintln(out, "可用压测预设（默认预设不可删除）：")
	renderOnePreset(out, 1, "默认", contract.DefaultStressProfile())
	for i, p := range user {
		renderOnePreset(out, i+2, "用户", p)
	}
	if len(user) == 0 {
		fmt.Fprintln(out, "  （暂无用户预设，可用 `aisuan presets add` 添加）")
	}
}

func renderOnePreset(out io.Writer, idx int, source string, p contract.StressProfile) {
	total := "含工具默认时长"
	if secs, ok := profileTotalDuration(p); ok {
		total = fmt.Sprintf("%ds", secs)
	}
	fmt.Fprintf(out, "  %d. [%s] %s: %s（总时长 %s）\n", idx, source, p.Name, profileToolsSummary(p), total)
}

// newPresetsCmd 构建 `aisuan presets` 命令树：list / add / remove。
func newPresetsCmd(out io.Writer, in io.Reader, opts *rootOpts, rt *runtime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "presets",
		Short: "管理压测预设组合（list / add / remove）",
		Long:  "管理 GPU 压测预设组合：内置默认预设不可删除，用户预设保存在状态目录。",
		Example: "  aisuan presets list\n" +
			"  aisuan presets list --json\n" +
			"  aisuan presets add '{\"name\":\"quick\",\"tools\":[{\"name\":\"gpuburn\",\"duration\":600}]}'\n" +
			"  aisuan presets remove quick",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(
		newPresetsListCmd(out, rt, opts),
		newPresetsAddCmd(out, in, rt, opts),
		newPresetsRemoveCmd(out, rt, opts),
	)
	return cmd
}

// presetListEntryJSON 是 presets list --json 的单个预设条目。
type presetListEntryJSON struct {
	contract.StressProfile
	Source        string `json:"source"`
	TotalDuration int    `json:"total_duration,omitempty"`
}

// presetsListJSON 是 presets list --json 的输出结构。
type presetsListJSON struct {
	SchemaVersion string                `json:"schema_version"`
	PresetsFile   string                `json:"presets_file"`
	Presets       []presetListEntryJSON `json:"presets"`
}

// buildPresetsListJSON 组装 preset list JSON（默认预设在前，用户预设在后）。
func buildPresetsListJSON(root string, user []contract.StressProfile) presetsListJSON {
	out := presetsListJSON{
		SchemaVersion: jsonSchemaVersion,
		PresetsFile:   presetsFilePath(root),
		Presets:       make([]presetListEntryJSON, 0, len(user)+1),
	}
	defEntry := presetListEntryJSON{StressProfile: contract.DefaultStressProfile(), Source: "default"}
	if secs, ok := profileTotalDuration(defEntry.StressProfile); ok {
		defEntry.TotalDuration = secs
	}
	out.Presets = append(out.Presets, defEntry)
	for _, p := range user {
		entry := presetListEntryJSON{StressProfile: p, Source: "user"}
		if secs, ok := profileTotalDuration(p); ok {
			entry.TotalDuration = secs
		}
		out.Presets = append(out.Presets, entry)
	}
	return out
}

func newPresetsListCmd(out io.Writer, rt *runtime, opts *rootOpts) *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Short:   "列出内置默认预设与用户预设",
		Long:    "列出内置默认预设与用户预设（含工具组合与总时长）。使用 --json 输出含 schema_version/presets 的结构化结果。",
		Example: "  aisuan presets list\n  aisuan presets list --json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			root := rt.Store.Root()
			user, err := loadUserPresets(root)
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			if opts != nil && opts.json {
				return writeJSONResult(out, buildPresetsListJSON(root, user))
			}
			renderPresetList(out, user)
			return nil
		},
	}
}

// presetsMutationJSON 是 presets add/remove --json 的输出结构。
type presetsMutationJSON struct {
	SchemaVersion string                   `json:"schema_version"`
	PresetsFile   string                   `json:"presets_file"`
	Added         []contract.StressProfile `json:"added,omitempty"`
	Removed       string                   `json:"removed,omitempty"`
	UserPresets   []contract.StressProfile `json:"user_presets"`
	Count         int                      `json:"count"`
}

func newPresetsAddCmd(out io.Writer, in io.Reader, rt *runtime, opts *rootOpts) *cobra.Command {
	var data string
	cmd := &cobra.Command{
		Use:   "add [JSON 预设]",
		Short: "添加用户预设（JSON 参数或交互式问询）",
		Long: "添加用户自定义压测预设。\n\n" +
			"两种方式：\n" +
			"  1. JSON 参数：作为位置参数或 --data 传入 StressProfile（或数组），如\n" +
			"     aisuan presets add '{\"name\":\"quick\",\"tools\":[{\"name\":\"gpuburn\",\"duration\":600}]}'\n" +
			"  2. 交互式问询：不带参数运行，按提示输入预设名称并编辑工具组合。\n\n" +
			"使用 --json 时必须以位置参数或 --data 提供 JSON，并输出机器可读结果（不进行交互）。",
		Example: "  aisuan presets add '{\"name\":\"quick\",\"tools\":[{\"name\":\"gpuburn\",\"duration\":600}]}'\n" +
			"  aisuan presets add --data '{\"name\":\"quick\",\"tools\":[{\"name\":\"gpuburn\",\"duration\":600}]}' --json",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 {
				return fmt.Errorf("最多接受 1 个 JSON 参数（也可用 --data 传入）")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			root := rt.Store.Root()
			existing, err := loadUserPresets(root)
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			raw := strings.TrimSpace(data)
			if raw != "" && len(args) == 1 {
				return &exitError{code: contract.ExitError, msg: "--data 与位置 JSON 参数只能提供一个"}
			}
			if raw == "" && len(args) == 1 {
				raw = strings.TrimSpace(args[0])
			}
			asJSON := opts != nil && opts.json
			if raw == "" && asJSON {
				return &exitError{code: contract.ExitError, msg: "presets add --json 需要提供 JSON 参数或 --data（--json 不进行交互）"}
			}
			if raw != "" {
				profiles, err := parsePresetJSON(raw)
				if err != nil {
					return &exitError{code: contract.ExitError, msg: err.Error()}
				}
				combined := append([]contract.StressProfile{}, existing...)
				for _, p := range profiles {
					if err := validateStressProfile(p, combined); err != nil {
						return &exitError{code: contract.ExitError, msg: err.Error()}
					}
					combined = append(combined, p)
				}
				if err := saveUserPresets(root, combined); err != nil {
					return &exitError{code: contract.ExitError, msg: err.Error()}
				}
				if asJSON {
					return writeJSONResult(out, presetsMutationJSON{
						SchemaVersion: jsonSchemaVersion,
						PresetsFile:   presetsFilePath(root),
						Added:         profiles,
						UserPresets:   combined,
						Count:         len(combined),
					})
				}
				for _, p := range profiles {
					fmt.Fprintf(out, "已添加预设 %q（工具 %d 个）：%s\n", p.Name, len(p.Tools), profileToolsSummary(p))
				}
				fmt.Fprintf(out, "当前用户预设 %d 个，保存于 %s\n", len(combined), presetsFilePath(root))
				return nil
			}

			p, err := interactAddPreset(in, out, existing)
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			if err := validateStressProfile(p, existing); err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			combined := append(append([]contract.StressProfile{}, existing...), p)
			if err := saveUserPresets(root, combined); err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			fmt.Fprintf(out, "已添加预设 %q（工具 %d 个）：%s\n", p.Name, len(p.Tools), profileToolsSummary(p))
			fmt.Fprintf(out, "当前用户预设 %d 个，保存于 %s\n", len(combined), presetsFilePath(root))
			return nil
		},
	}
	cmd.Flags().StringVar(&data, "data", "", "以 JSON 字符串传入预设（对象或数组）")
	return cmd
}

// parsePresetJSON 解析单个预设对象或预设数组。
func parsePresetJSON(raw string) ([]contract.StressProfile, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("预设 JSON 不能为空")
	}
	if strings.HasPrefix(trimmed, "[") {
		var arr []contract.StressProfile
		if err := json.Unmarshal([]byte(trimmed), &arr); err != nil {
			return nil, fmt.Errorf("解析预设 JSON 数组失败: %w", err)
		}
		if len(arr) == 0 {
			return nil, errors.New("预设 JSON 数组不能为空")
		}
		return arr, nil
	}
	var p contract.StressProfile
	if err := json.Unmarshal([]byte(trimmed), &p); err != nil {
		return nil, fmt.Errorf("解析预设 JSON 失败: %w", err)
	}
	return []contract.StressProfile{p}, nil
}

func newPresetsRemoveCmd(out io.Writer, rt *runtime, opts *rootOpts) *cobra.Command {
	return &cobra.Command{
		Use:     "remove <预设名>",
		Short:   "删除用户预设（内置默认预设不可删除）",
		Long:    "按名称删除一个用户自定义压测预设。内置默认预设与「默认」不可删除；使用 --json 输出删除结果与剩余用户预设。",
		Example: "  aisuan presets remove quick\n  aisuan presets remove quick --json",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := strings.TrimSpace(args[0])
			if name == contract.DefaultStressProfile().Name || name == "默认" {
				return &exitError{code: contract.ExitError, msg: fmt.Sprintf("内置默认预设 %q 不可删除", contract.DefaultStressProfile().Name)}
			}
			root := rt.Store.Root()
			existing, err := loadUserPresets(root)
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			outPresets := make([]contract.StressProfile, 0, len(existing))
			found := false
			for _, p := range existing {
				if p.Name == name {
					found = true
					continue
				}
				outPresets = append(outPresets, p)
			}
			if !found {
				return &exitError{code: contract.ExitError, msg: fmt.Sprintf("用户预设 %q 不存在", name)}
			}
			if err := saveUserPresets(root, outPresets); err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			if opts != nil && opts.json {
				return writeJSONResult(out, presetsMutationJSON{
					SchemaVersion: jsonSchemaVersion,
					PresetsFile:   presetsFilePath(root),
					Removed:       name,
					UserPresets:   outPresets,
					Count:         len(outPresets),
				})
			}
			fmt.Fprintf(out, "已删除预设 %q，剩余用户预设 %d 个。\n", name, len(outPresets))
			return nil
		},
	}
}

// promptSession 封装交互输入输出，便于测试注入。
type promptSession struct {
	in  *bufio.Reader
	out io.Writer
}

func newPromptSession(in io.Reader, out io.Writer) *promptSession {
	if in == nil {
		in = strings.NewReader("")
	}
	if out == nil {
		out = io.Discard
	}
	return &promptSession{in: bufio.NewReader(in), out: out}
}

// readLine 输出提示并读取一行（去除首尾空白）；EOF 且无数据时返回中文错误。
func (s *promptSession) readLine(prompt string) (string, error) {
	fmt.Fprint(s.out, prompt)
	line, err := s.in.ReadString('\n')
	if err != nil {
		if errors.Is(err, io.EOF) {
			if line == "" {
				return "", errors.New("输入结束（缺少交互输入）")
			}
			return strings.TrimSpace(line), nil
		}
		return "", fmt.Errorf("读取交互输入失败: %w", err)
	}
	return strings.TrimSpace(line), nil
}

// parsePositiveIntInput 解析正整数输入。
func parsePositiveIntInput(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%q 不是正整数", s)
	}
	return n, nil
}

// promptIndex 读取 1..n 的序号，空输入取默认值 def。
func (s *promptSession) promptIndex(prompt string, n, def int) (int, error) {
	line, err := s.readLine(prompt)
	if err != nil {
		return 0, err
	}
	if line == "" {
		return def, nil
	}
	idx, perr := parsePositiveIntInput(line)
	if perr != nil || idx < 1 || idx > n {
		return 0, fmt.Errorf("序号必须为 1-%d 的整数: %q", n, line)
	}
	return idx, nil
}

// cloneStressProfile 深拷贝预设（包含工具参数切片）。
func cloneStressProfile(p contract.StressProfile) contract.StressProfile {
	out := contract.StressProfile{Name: p.Name, Tools: make([]contract.StressTool, len(p.Tools))}
	for i, t := range p.Tools {
		out.Tools[i] = contract.StressTool{Name: t.Name, Duration: t.Duration, Args: append([]string(nil), t.Args...)}
	}
	return out
}

// renderCurrentProfile 显示当前工具组合与温度保护。
func renderCurrentProfile(out io.Writer, p contract.StressProfile, guard *contract.TempGuard, allowGuard bool) {
	fmt.Fprintf(out, "当前组合: %s\n", profileToolsSummary(p))
	if allowGuard && guard != nil {
		fmt.Fprintf(out, "温度保护: 上限 %d°C，采样间隔 %ds\n", guard.MaxCelsius, guard.SampleSec)
	}
}

// editToolsInteractive 交互式增删工具、改时长（可选改温度保护），空行结束。
func editToolsInteractive(s *promptSession, p *contract.StressProfile, guard *contract.TempGuard, allowGuard bool) error {
	hint := "a 添加 / r 删除（可增删工具） / d 改时长"
	if allowGuard {
		hint += " / g 改温度保护"
	}
	hint += " / 回车 完成"
	for {
		renderCurrentProfile(s.out, *p, guard, allowGuard)
		op, err := s.readLine("操作 [" + hint + "]: ")
		if err != nil {
			return err
		}
		switch strings.ToLower(op) {
		case "":
			return nil
		case "a":
			if err := addToolInteractive(s, p); err != nil {
				return err
			}
		case "r":
			if err := removeToolInteractive(s, p); err != nil {
				return err
			}
		case "d":
			if err := editToolDurationInteractive(s, p); err != nil {
				return err
			}
		case "g":
			if !allowGuard || guard == nil {
				return fmt.Errorf("未知操作 %q（可用：a/r/d/回车）", op)
			}
			if err := editTempGuardInteractive(s, guard); err != nil {
				return err
			}
		default:
			allowed := "a/r/d/回车"
			if allowGuard {
				allowed = "a/r/d/g/回车"
			}
			return fmt.Errorf("未知操作 %q（可用：%s）", op, allowed)
		}
	}
}

// addToolInteractive 从工具清单选择一个工具，询问时长与可选参数并追加。
func addToolInteractive(s *promptSession, p *contract.StressProfile) error {
	adapters := stress.Registry()
	fmt.Fprintln(s.out, "可用工具：")
	for i, a := range adapters {
		fmt.Fprintf(s.out, "  %d. %s  %s\n", i+1, a.Type(), a.Description())
	}
	idx, err := s.promptIndex(fmt.Sprintf("选择工具序号（1-%d，默认 1）: ", len(adapters)), len(adapters), 1)
	if err != nil {
		return fmt.Errorf("工具序号无效: %w", err)
	}
	durLine, err := s.readLine("时长（秒，默认 1800）: ")
	if err != nil {
		return err
	}
	dur := 1800
	if durLine != "" {
		n, perr := parsePositiveIntInput(durLine)
		if perr != nil {
			return fmt.Errorf("时长（秒）必须为正整数: %w", perr)
		}
		dur = n
	}
	argsLine, err := s.readLine("附加参数（可选，空格分隔，回车跳过）: ")
	if err != nil {
		return err
	}
	tool := contract.StressTool{Name: adapters[idx-1].Type(), Duration: dur}
	if strings.TrimSpace(argsLine) != "" {
		tool.Args = strings.Fields(argsLine)
	}
	p.Tools = append(p.Tools, tool)
	return nil
}

// removeToolInteractive 删除指定序号的工具；至少保留一个。
func removeToolInteractive(s *promptSession, p *contract.StressProfile) error {
	if len(p.Tools) <= 1 {
		return errors.New("至少保留一个压测工具，不能删除最后一个")
	}
	idx, err := s.promptIndex(fmt.Sprintf("选择要删除的工具序号（1-%d）: ", len(p.Tools)), len(p.Tools), 1)
	if err != nil {
		return fmt.Errorf("工具序号无效: %w", err)
	}
	p.Tools = append(p.Tools[:idx-1], p.Tools[idx:]...)
	return nil
}

// editToolDurationInteractive 修改指定工具的时长。
func editToolDurationInteractive(s *promptSession, p *contract.StressProfile) error {
	idx, err := s.promptIndex(fmt.Sprintf("选择要改时长的工具序号（1-%d，默认 1）: ", len(p.Tools)), len(p.Tools), 1)
	if err != nil {
		return fmt.Errorf("工具序号无效: %w", err)
	}
	line, err := s.readLine(fmt.Sprintf("工具 %s 新时长（秒）: ", p.Tools[idx-1].Name))
	if err != nil {
		return err
	}
	n, perr := parsePositiveIntInput(line)
	if perr != nil {
		return fmt.Errorf("时长（秒）必须为正整数: %w", perr)
	}
	p.Tools[idx-1].Duration = n
	return nil
}

// editTempGuardInteractive 修改温度上限与采样间隔，空输入保留当前值。
func editTempGuardInteractive(s *promptSession, guard *contract.TempGuard) error {
	line, err := s.readLine(fmt.Sprintf("温度上限（°C，默认 %d）: ", guard.MaxCelsius))
	if err != nil {
		return err
	}
	if line != "" {
		n, perr := parsePositiveIntInput(line)
		if perr != nil {
			return fmt.Errorf("温度上限必须为正整数: %w", perr)
		}
		guard.MaxCelsius = n
	}
	line, err = s.readLine(fmt.Sprintf("采样间隔（秒，默认 %d）: ", guard.SampleSec))
	if err != nil {
		return err
	}
	if line != "" {
		n, perr := parsePositiveIntInput(line)
		if perr != nil {
			return fmt.Errorf("采样间隔必须为正整数秒: %w", perr)
		}
		guard.SampleSec = n
	}
	return nil
}

// interactStressPrep 交互式选择预设并编辑工具/时长/温度保护。
// 输入输出可注入，纯交互逻辑便于测试。
func interactStressPrep(in io.Reader, out io.Writer, presets []contract.StressProfile, guard contract.TempGuard) (contract.StressProfile, contract.TempGuard, error) {
	if len(presets) == 0 {
		return contract.StressProfile{}, guard, errors.New("没有可用的压测预设")
	}
	if guard.MaxCelsius <= 0 {
		guard.MaxCelsius = contract.DefaultTempGuard().MaxCelsius
	}
	if guard.SampleSec <= 0 {
		guard.SampleSec = contract.DefaultTempGuard().SampleSec
	}
	s := newPromptSession(in, out)
	idx, err := s.promptIndex(fmt.Sprintf("选择预设序号（1-%d，默认 1）: ", len(presets)), len(presets), 1)
	if err != nil {
		return contract.StressProfile{}, guard, fmt.Errorf("预设序号无效: %w", err)
	}
	p := cloneStressProfile(presets[idx-1])
	if err := editToolsInteractive(s, &p, &guard, true); err != nil {
		return contract.StressProfile{}, guard, err
	}
	return p, guard, nil
}

// interactAddPreset 交互式创建用户预设：询问名称，从默认组合开始编辑工具与时长。
func interactAddPreset(in io.Reader, out io.Writer, existing []contract.StressProfile) (contract.StressProfile, error) {
	s := newPromptSession(in, out)
	name, err := s.readLine("预设名称（非空）: ")
	if err != nil {
		return contract.StressProfile{}, err
	}
	if name == "" {
		return contract.StressProfile{}, errors.New("预设名称不能为空")
	}
	builtin := contract.DefaultStressProfile()
	p := contract.StressProfile{Name: name, Tools: cloneStressProfile(builtin).Tools}
	fmt.Fprintln(out, "从默认组合开始编辑（可增删工具、改时长）：")
	if err := editToolsInteractive(s, &p, nil, false); err != nil {
		return contract.StressProfile{}, err
	}
	return p, nil
}
