package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/task"
)

// extractNVRNXids 从 dmesg 文本中提取 NVIDIA NVRM Xid 记录行。
func extractNVRNXids(dmesg string) []string {
	var out []string
	for _, raw := range strings.Split(dmesg, "\n") {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.Contains(lower, "nvrm") && strings.Contains(lower, "xid") {
			out = append(out, line)
		}
	}
	return out
}

// writeXidReport 将任务结束后的 dmesg NVRM Xid 提取结果写入指定文件。
func writeXidReport(path, taskID string, status contract.TaskStatus, dmesgOut string, dmesgErr error, now time.Time) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建 Xid 记录目录失败: %w", err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# 任务 %s 结束后 dmesg NVRM Xid 记录\n", taskID)
	fmt.Fprintf(&b, "# 任务状态: %s（%s）\n", status, status.Label())
	fmt.Fprintf(&b, "# 采集时间: %s\n", now.Format(time.RFC3339))
	if dmesgErr != nil {
		fmt.Fprintf(&b, "# dmesg 采集失败: %v\n", dmesgErr)
		b.WriteString("# NVRM Xid 条数: 0\n")
		b.WriteString("（未发现 NVRM Xid）\n")
	} else {
		xids := extractNVRNXids(dmesgOut)
		fmt.Fprintf(&b, "# NVRM Xid 条数: %d\n", len(xids))
		if len(xids) == 0 {
			b.WriteString("（未发现 NVRM Xid）\n")
		} else {
			for _, line := range xids {
				b.WriteString(line)
				b.WriteString("\n")
			}
		}
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return fmt.Errorf("写入 Xid 记录 %s 失败: %w", path, err)
	}
	return nil
}

// writeTaskXid 在任务结束后执行 dmesg 并写入 stress/xid-<taskid>.txt；dmesg 失败只记录不阻断。
func writeTaskXid(ctx context.Context, rt *runtime, runDir string, t *task.Task) error {
	if t == nil {
		return fmt.Errorf("写入 Xid 记录失败：任务为空")
	}
	var out string
	var derr error
	if rt == nil || rt.Exec == nil {
		derr = fmt.Errorf("未配置命令执行器，无法执行 dmesg")
	} else {
		stdout, code, err := rt.Exec.Run(ctx, []string{"dmesg"}, "", nil)
		switch {
		case err != nil:
			derr = err
		case code != 0:
			derr = fmt.Errorf("dmesg 退出码 %d: %s", code, strings.TrimSpace(stdout))
		default:
			out = stdout
		}
	}
	var now time.Time
	if rt != nil && rt.Now != nil {
		now = rt.Now()
	} else {
		now = time.Now()
	}
	return writeXidReport(delivery.XidPath(runDir, t.ID), t.ID, t.Status, out, derr, now)
}
