package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/task"
)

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
