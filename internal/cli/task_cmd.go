package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"aisuan/internal/contract"
	"aisuan/internal/task"
)

const taskMockMessage = "task 命令不支持 --mock（压测任务只能在真实环境运行）"

// newTaskCmd 构建 `aisuan task` 命令树：list/show/logs/cancel 与隐藏的 __worker。
func newTaskCmd(out io.Writer, in io.Reader, opts *rootOpts, rt *runtime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "task",
		Short: "查看与管理 GPU 压测任务",
		Long:  "查看与管理通过 systemd 后台运行的 GPU 压测任务。",
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			if opts != nil && opts.mock {
				return &exitError{code: contract.ExitError, msg: taskMockMessage}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return &exitError{code: contract.ExitError, msg: fmt.Sprintf("未知 task 子命令 %q", args[0])}
			}
			return cmd.Help()
		},
	}
	cmd.AddCommand(
		newTaskListCmd(out, opts, rt),
		newTaskShowCmd(out, opts, rt),
		newTaskLogsCmd(out, opts, rt),
		newTaskCancelCmd(out, opts, rt),
		newTaskWorkerCmd(rt),
	)
	return cmd
}

func newTaskListCmd(out io.Writer, opts *rootOpts, rt *runtime) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "列出全部压测任务",
		Args:  taskNoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			tasks, err := rt.manager().List(cmd.Context())
			if err != nil {
				return taskCommandError(err)
			}
			if opts != nil && opts.json {
				if tasks == nil {
					tasks = []*task.Task{}
				}
				return writeTaskJSON(out, struct {
					Tasks []*task.Task `json:"tasks"`
				}{Tasks: tasks})
			}
			if len(tasks) == 0 {
				fmt.Fprintln(out, "暂无任务")
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\t类型\t状态\t开始时间\t结束时间\t退出码")
			for _, t := range tasks {
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
					t.ID, t.Type, t.Status.Label(),
					formatTaskTime(&t.StartedAt), formatTaskTime(t.FinishedAt), formatTaskExitCode(t.ExitCode))
			}
			if err := tw.Flush(); err != nil {
				return taskCommandError(err)
			}
			return nil
		},
	}
}

func newTaskShowCmd(out io.Writer, opts *rootOpts, rt *runtime) *cobra.Command {
	return &cobra.Command{
		Use:   "show <id>",
		Short: "显示单个压测任务详情",
		Args:  taskOneArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			t, err := rt.manager().Show(cmd.Context(), args[0])
			if err != nil {
				return taskCommandError(err)
			}
			if opts != nil && opts.json {
				return writeTaskJSON(out, t)
			}
			fmt.Fprintf(out, "任务 ID: %s\n", t.ID)
			fmt.Fprintf(out, "类型: %s\n", t.Type)
			fmt.Fprintf(out, "状态: %s\n", t.Status.Label())
			fmt.Fprintf(out, "参数: %s\n", compactTaskValue(t.Params))
			fmt.Fprintf(out, "开始时间: %s\n", formatTaskTime(&t.StartedAt))
			fmt.Fprintf(out, "结束时间: %s\n", formatTaskTime(t.FinishedAt))
			fmt.Fprintf(out, "退出码: %s\n", formatTaskExitCode(t.ExitCode))
			fmt.Fprintf(out, "命令: %s\n", strings.Join(t.Command, " "))
			fmt.Fprintf(out, "日志路径: %s\n", t.LogPath)
			fmt.Fprintf(out, "摘要: %s\n", compactTaskValue(t.Summary))
			if t.Error == "" {
				fmt.Fprintln(out, "错误: -")
			} else {
				fmt.Fprintf(out, "错误: %s\n", t.Error)
			}
			return nil
		},
	}
}

func newTaskLogsCmd(out io.Writer, opts *rootOpts, rt *runtime) *cobra.Command {
	var follow bool
	cmd := &cobra.Command{
		Use:   "logs <id>",
		Short: "输出压测任务日志",
		Args:  taskOneArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTaskLogs(cmd, out, opts, rt, args[0], follow)
		},
	}
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "持续跟随任务日志直到任务结束")
	return cmd
}

func newTaskCancelCmd(out io.Writer, opts *rootOpts, rt *runtime) *cobra.Command {
	return &cobra.Command{
		Use:   "cancel <id>",
		Short: "取消运行中的压测任务",
		Args:  taskOneArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			t, err := rt.manager().Cancel(cmd.Context(), args[0])
			if err != nil {
				return taskCommandError(err)
			}
			if opts != nil && opts.json {
				return writeTaskJSON(out, t)
			}
			fmt.Fprintf(out, "已取消任务 %s（状态：%s）\n", t.ID, t.Status.Label())
			return nil
		},
	}
}

func newTaskWorkerCmd(rt *runtime) *cobra.Command {
	return &cobra.Command{
		Use:    "__worker <id>",
		Short:  "执行单个压测任务（内部使用）",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.worker().Run(cmd.Context(), args[0]); err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			return nil
		},
	}
}

// taskNoArgs 与 taskOneArg 提供中文参数错误信息。
func taskNoArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("不接受位置参数")
	}
	return nil
}

func taskOneArg(cmd *cobra.Command, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("需要且仅需要 1 个任务 ID 参数")
	}
	return nil
}

func taskCommandError(err error) error {
	if err == nil {
		return nil
	}
	var ee *exitError
	if errors.As(err, &ee) {
		return err
	}
	return &exitError{code: contract.ExitError, msg: err.Error()}
}

func writeTaskJSON(out io.Writer, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return taskCommandError(err)
	}
	if _, err := fmt.Fprintf(out, "%s\n", b); err != nil {
		return taskCommandError(err)
	}
	return nil
}

func compactTaskValue(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

func formatTaskTime(t *time.Time) string {
	if t == nil || t.IsZero() {
		return "-"
	}
	return t.Format(time.RFC3339)
}

func formatTaskExitCode(code *int) string {
	if code == nil {
		return "-"
	}
	return strconv.Itoa(*code)
}

type taskLogContent struct {
	Content string `json:"content"`
}

func runTaskLogs(cmd *cobra.Command, out io.Writer, opts *rootOpts, rt *runtime, id string, follow bool) error {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	m := rt.manager()
	asJSON := opts != nil && opts.json
	if !follow {
		content, err := m.Logs(ctx, id)
		if err != nil {
			return taskCommandError(err)
		}
		if asJSON {
			return writeTaskJSON(out, taskLogContent{Content: content})
		}
		if _, err := io.WriteString(out, content); err != nil {
			return taskCommandError(err)
		}
		return nil
	}
	return followTaskLogs(ctx, out, asJSON, rt, m, id)
}

// followTaskLogs 先输出已有日志，再按 FollowInterval 轮询增量与任务状态，
// 直到任务进入终态并读完剩余内容；ctx 取消时只停止跟随并返回成功。
func followTaskLogs(ctx context.Context, out io.Writer, asJSON bool, rt *runtime, m *task.Manager, id string) error {
	t, err := m.Show(ctx, id)
	if err != nil {
		return taskCommandError(err)
	}
	logPath := m.Store.LogPath(t.ID)
	var offset int64
	var full strings.Builder
	emit := func() error {
		data, err := readLogFrom(logPath, offset)
		if err != nil {
			return err
		}
		if len(data) == 0 {
			return nil
		}
		offset += int64(len(data))
		if asJSON {
			full.Write(data)
			return nil
		}
		_, err = out.Write(data)
		return err
	}
	finish := func() error {
		if asJSON {
			return writeTaskJSON(out, taskLogContent{Content: full.String()})
		}
		return nil
	}

	if err := emit(); err != nil {
		return taskCommandError(err)
	}
	if taskStatusTerminal(t.Status) {
		if err := emit(); err != nil {
			return taskCommandError(err)
		}
		return finish()
	}

	interval := rt.FollowInterval
	if interval <= 0 {
		interval = 200 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = emit()
			_ = finish()
			return nil
		case <-ticker.C:
			next, err := m.Show(ctx, t.ID)
			if err != nil {
				if ctx.Err() != nil {
					_ = emit()
					_ = finish()
					return nil
				}
				return taskCommandError(err)
			}
			t = next
			if err := emit(); err != nil {
				return taskCommandError(err)
			}
			if taskStatusTerminal(t.Status) {
				if err := emit(); err != nil {
					return taskCommandError(err)
				}
				return finish()
			}
		}
	}
}

func taskStatusTerminal(status contract.TaskStatus) bool {
	return status != contract.TaskPending && status != contract.TaskRunning
}

// readLogFrom 读取日志文件从 offset 开始的新增内容；文件不存在时视为无新增。
func readLogFrom(path string, offset int64) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("读取任务日志 %s 失败: %w", path, err)
	}
	if offset < 0 {
		offset = 0
	}
	if offset >= int64(len(data)) {
		return nil, nil
	}
	return data[offset:], nil
}
