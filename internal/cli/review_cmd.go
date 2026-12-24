package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"aisuan/internal/contract"
	"aisuan/internal/flow"
)

// newReviewCmd 构建 review 子命令：交互式确认复核结论并记录到交付状态，经办人统一为交付实施部。
const reviewerDept = "交付实施部"

func newReviewCmd(out io.Writer, in io.Reader, opts *rootOpts, rt *runtime) *cobra.Command {
	var verdictFlag, reasonFlag string
	cmd := &cobra.Command{
		Use:   "review",
		Short: "人工复核：记录通过/不通过/暂缓结论",
		Long: "记录人工复核结论（通过/不通过/暂缓）与理由（可选）。\n" +
			"默认交互式询问；也可用 --verdict 与 --reason 非交互提交（--json 必须提供 --verdict）。\n" +
			"结论不会自动生成，必须由经办人明确输入；经办人统一记为交付实施部，记录写入交付状态并把 Z5 复核分区标记为已完成。",
		Example: "  aisuan review\n" +
			"  aisuan review --verdict 通过 --reason \"烤机与二次采集结果一致\"\n" +
			"  aisuan review --verdict fail --reason \"温度超限\" --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			verdictChanged := cmd.Flags().Changed("verdict")
			reasonChanged := cmd.Flags().Changed("reason")
			var err error
			if verdictChanged || reasonChanged || (opts != nil && opts.json) {
				err = runReviewNonInteractive(out, rt, opts, verdictFlag, reasonFlag, verdictChanged)
			} else {
				err = runReview(in, out, rt, opts)
			}
			if err != nil {
				var ee *exitError
				if errors.As(err, &ee) {
					return ee
				}
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&verdictFlag, "verdict", "", "复核结论：通过/不通过/暂缓（或 1/2/3、pass/fail/hold）")
	cmd.Flags().StringVar(&reasonFlag, "reason", "", "复核理由（可选，仅用于记录）")
	return cmd
}

// reviewJSON 是 review --json 的输出结构。
type reviewJSON struct {
	SchemaVersion   string                `json:"schema_version"`
	MachineID       string                `json:"machine_id"`
	MachineIDSource string                `json:"machine_id_source"`
	StatePath       string                `json:"state_path"`
	Review          contract.ReviewRecord `json:"review"`
	Phase           contract.Phase        `json:"phase"`
	PhaseStatus     contract.PhaseStatus  `json:"phase_status"`
	NextCommand     string                `json:"next_command"`
}

// runReviewNonInteractive 使用 --verdict/--reason 完成复核（不读取交互输入）。
func runReviewNonInteractive(out io.Writer, rt *runtime, opts *rootOpts, verdictRaw, reasonRaw string, verdictChanged bool) error {
	if !verdictChanged {
		return &exitError{code: contract.ExitError, msg: "缺少复核结论：请通过 --verdict 提供（--json 不进行交互）"}
	}
	verdict, ok := parseReviewVerdict(verdictRaw)
	if !ok {
		return &exitError{code: contract.ExitError, msg: fmt.Sprintf("无法识别的复核结论 %q，请输入 1/2/3 或 通过/不通过/暂缓。", strings.TrimSpace(verdictRaw))}
	}
	reason := strings.TrimSpace(reasonRaw)
	rec, _, root, err := recordReview(rt, opts, verdict, reason)
	if err != nil {
		return err
	}
	if opts != nil && opts.json {
		id := machineIDResult(opts)
		return writeJSONResult(out, reviewJSON{
			SchemaVersion:   jsonSchemaVersion,
			MachineID:       id.ID,
			MachineIDSource: id.Source,
			StatePath:       flow.StatePath(root, id.ID),
			Review:          rec,
			Phase:           contract.PhaseReview,
			PhaseStatus:     contract.PhaseDone,
			NextCommand:     phaseCommandHint(contract.PhaseReport),
		})
	}
	fmt.Fprintf(out, "复核已记录：结论=%s，经办人=%s，时间=%s\n", rec.Verdict.Label(), rec.Reviewer, rec.ReviewedAt)
	if rec.Reason != "" {
		fmt.Fprintf(out, "理由：%s\n", rec.Reason)
	}
	fmt.Fprintln(out, "分区状态：Z5 人工复核 已完成。下一步：`aisuan report`")
	return nil
}

// recordReview 写入复核记录并标记 Z5 完成，返回记录、更新后的状态与状态文件路径。
func recordReview(rt *runtime, opts *rootOpts, verdict contract.Verdict, reason string) (contract.ReviewRecord, *contract.DeliveryState, string, error) {
	now := time.Now()
	if rt != nil && rt.Now != nil {
		now = rt.Now()
	}
	rec := contract.ReviewRecord{
		Verdict:    verdict,
		Reviewer:   reviewerDept,
		Reason:     strings.TrimSpace(reason),
		ReviewedAt: now.Format(time.RFC3339),
	}
	state, err := loadDeliveryState(opts, rt)
	if err != nil {
		return rec, nil, "", fmt.Errorf("加载交付状态失败: %w", err)
	}
	flow.SetReview(state, rec)
	detail := fmt.Sprintf("结论: %s；经办人: %s", rec.Verdict.Label(), rec.Reviewer)
	if rec.Reason != "" {
		detail += "；理由: " + rec.Reason
	}
	flow.MarkPhase(state, contract.PhaseReview, contract.PhaseDone, detail)
	if err := saveDeliveryState(rt, state); err != nil {
		return rec, nil, "", fmt.Errorf("保存交付状态失败: %w", err)
	}
	root := ""
	if rt != nil && rt.Store != nil {
		root = rt.Store.Root()
	}
	return rec, state, root, nil
}

// runReview 执行复核交互（输入流与时钟可注入以便测试）。
func runReview(in io.Reader, out io.Writer, rt *runtime, opts *rootOpts) error {
	if in == nil {
		in = os.Stdin
	}
	reader := bufio.NewReader(in)

	verdict, err := promptReviewVerdict(reader, out)
	if err != nil {
		return err
	}

	reason, err := promptOptionalLine(reader, out, "理由（可选，回车跳过）: ")
	if err != nil {
		return err
	}

	rec, _, _, err := recordReview(rt, opts, verdict, reason)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "复核已记录：结论=%s，经办人=%s，时间=%s\n", rec.Verdict.Label(), rec.Reviewer, rec.ReviewedAt)
	if rec.Reason != "" {
		fmt.Fprintf(out, "理由：%s\n", rec.Reason)
	}
	fmt.Fprintln(out, "分区状态：Z5 人工复核 已完成。下一步：`aisuan report`")
	return nil
}

var (
	errPromptNoInput = errors.New("prompt: no input")
	errPromptEmpty   = errors.New("prompt: empty input")
)

// parseReviewVerdict 把用户输入映射为复核结论（数字或中文/英文结论）。
func parseReviewVerdict(raw string) (contract.Verdict, bool) {
	text := strings.TrimSpace(raw)
	switch strings.ToLower(text) {
	case "1", "通过", "pass":
		return contract.VerdictPass, true
	case "2", "不通过", "fail":
		return contract.VerdictFail, true
	case "3", "暂缓", "hold":
		return contract.VerdictHold, true
	default:
		return "", false
	}
}

// promptReviewVerdict 循环询问合法的复核结论；空输入（EOF）直接报错，绝不自动生成结论。
func promptReviewVerdict(reader *bufio.Reader, out io.Writer) (contract.Verdict, error) {
	for {
		line, err := promptLine(reader, out, "复核结论（1=通过，2=不通过，3=暂缓；也可直接输入结论）: ")
		if err != nil {
			if errors.Is(err, errPromptNoInput) || errors.Is(err, errPromptEmpty) {
				return "", errors.New("未输入复核结论，复核取消")
			}
			return "", err
		}
		if v, ok := parseReviewVerdict(line); ok {
			return v, nil
		}
		fmt.Fprintf(out, "无法识别的复核结论 %q，请输入 1/2/3 或 通过/不通过/暂缓。\n", line)
	}
}

// promptRequiredLine 读取必填输入；EOF 且无内容返回 errPromptNoInput，仅空白返回 errPromptEmpty。
func promptRequiredLine(reader *bufio.Reader, out io.Writer, prompt string) (string, error) {
	line, err := promptLine(reader, out, prompt)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(line) == "" {
		return "", errPromptEmpty
	}
	return strings.TrimSpace(line), nil
}

// promptOptionalLine 读取可选输入；无输入或 EOF 均返回空字符串。
func promptOptionalLine(reader *bufio.Reader, out io.Writer, prompt string) (string, error) {
	fmt.Fprint(out, prompt)
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// promptLine 输出提示并读取一行；EOF 且无内容判定为无输入。
func promptLine(reader *bufio.Reader, out io.Writer, prompt string) (string, error) {
	fmt.Fprint(out, prompt)
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	line = strings.TrimSpace(line)
	if line == "" {
		if err != nil {
			return "", errPromptNoInput
		}
		return "", nil
	}
	return line, nil
}
