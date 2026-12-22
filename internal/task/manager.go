package task

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"aisuan/internal/contract"
)

// interruptedTaskError 是识别到 running 任务对应 systemd unit 不活跃时写入的错误说明。
const interruptedTaskError = "任务中断：systemd unit 不活跃（节点重启或 worker 异常退出）"

// StartSpec 描述一次新任务的创建参数。
type StartSpec struct {
	Type        string
	Params      Params
	Command     []string
	Tool        string
	ToolVersion string
}

// Manager 负责任务生命周期：启动仲裁、取消、中断识别、查询与日志。
// Store 与 Systemd 可由调用方注入；Executable/Now/NewID 默认使用真实实现。
type Manager struct {
	Store      *Store
	Systemd    Systemd
	Executable func() (string, error)
	Now        func() time.Time
	NewID      func() (string, error)
}

// NewManager 返回使用默认可执行文件路径、时钟与 ID 生成器的 Manager。
func NewManager(store *Store, systemd Systemd) *Manager {
	return &Manager{
		Store:      store,
		Systemd:    systemd,
		Executable: os.Executable,
		Now:        time.Now,
		NewID:      NewID,
	}
}

func (m *Manager) executable() (string, error) {
	if m.Executable != nil {
		return m.Executable()
	}
	return os.Executable()
}

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Manager) newID() (string, error) {
	if m.NewID != nil {
		return m.NewID()
	}
	return NewID()
}

// activeLocked 查询任务 unit 是否活跃；调用方需持有任务锁。
func (m *Manager) activeLocked(t *Task) (bool, error) {
	active, err := m.Systemd.Active(UnitName(t.ID))
	if err != nil {
		return false, fmt.Errorf("检查任务 %s 的 systemd unit %s 状态失败: %w", t.ID, UnitName(t.ID), err)
	}
	return active, nil
}

// markInterruptedLocked 将 running 任务迁移为 interrupted 并保存；调用方需持有任务锁。
func (m *Manager) markInterruptedLocked(t *Task) error {
	if !contract.CanTransition(t.Status, contract.TaskInterrupted) {
		return fmt.Errorf("任务 %s 不能从状态 %s 迁移到 interrupted", t.ID, t.Status)
	}
	finished := m.now()
	t.Status = contract.TaskInterrupted
	t.FinishedAt = &finished
	t.Error = interruptedTaskError
	if err := m.Store.Save(t); err != nil {
		return fmt.Errorf("保存中断任务 %s 失败: %w", t.ID, err)
	}
	return nil
}

// refreshLocked 重新读取任务；running 任务需核对 systemd unit，不活跃则转 interrupted。
// 调用方需持有任务锁。
func (m *Manager) refreshLocked(id string) (*Task, error) {
	t, err := m.Store.Load(id)
	if err != nil {
		return nil, err
	}
	if t.Status != contract.TaskRunning {
		return t, nil
	}
	active, err := m.activeLocked(t)
	if err != nil {
		return nil, err
	}
	if active {
		return t, nil
	}
	if err := m.markInterruptedLocked(t); err != nil {
		return nil, err
	}
	return t, nil
}

// Start 在锁内核对历史 running 任务、仲裁互斥、创建任务状态并启动 systemd unit。
// systemd 启动失败时删除刚写入的状态文件。
func (m *Manager) Start(ctx context.Context, spec StartSpec) (*Task, error) {
	if err := m.Store.Ensure(); err != nil {
		return nil, fmt.Errorf("启动任务失败: %w", err)
	}
	var created *Task
	err := m.Store.WithLock(func() error {
		t, err := m.startLocked(spec)
		if err != nil {
			return err
		}
		created = t
		return nil
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

func (m *Manager) startLocked(spec StartSpec) (*Task, error) {
	tasks, err := m.Store.List()
	if err != nil {
		return nil, err
	}
	var runningID string
	for _, t := range tasks {
		if t.Status != contract.TaskRunning {
			continue
		}
		active, err := m.activeLocked(t)
		if err != nil {
			return nil, err
		}
		if active {
			if runningID == "" {
				runningID = t.ID
			}
			continue
		}
		if err := m.markInterruptedLocked(t); err != nil {
			return nil, err
		}
	}
	if runningID != "" {
		return nil, fmt.Errorf("已有压测任务在运行: %s", runningID)
	}

	executable, err := m.executable()
	if err != nil {
		return nil, fmt.Errorf("获取 aisuan 可执行文件路径失败: %w", err)
	}
	rawID, err := m.newID()
	if err != nil {
		return nil, err
	}
	id, err := NormalizeID(rawID)
	if err != nil {
		return nil, err
	}
	if err := m.Store.EnsureEvidence(id); err != nil {
		return nil, err
	}

	params := spec.Params
	if params == nil {
		params = Params{}
	}
	started := m.now()
	t := &Task{
		ID:           id,
		Type:         spec.Type,
		Params:       params,
		Status:       contract.TaskRunning,
		StartedAt:    started,
		Tool:         spec.Tool,
		ToolVersion:  spec.ToolVersion,
		Command:      append([]string(nil), spec.Command...),
		LogPath:      m.Store.LogPath(id),
		EvidencePath: m.Store.EvidencePath(id),
		Summary:      map[string]any{},
	}
	if err := m.Store.Save(t); err != nil {
		return nil, err
	}
	if err := m.Systemd.Start(UnitName(id), executable, id); err != nil {
		startErr := fmt.Errorf("启动任务 %s 失败: %w", id, err)
		if derr := m.Store.Delete(id); derr != nil {
			return nil, errors.Join(startErr, fmt.Errorf("清理任务状态文件 %s 失败: %w", id, derr))
		}
		return nil, startErr
	}
	return t, nil
}

// List 返回全部任务（按开始时间倒序），并把 unit 不活跃的 running 任务转 interrupted。
func (m *Manager) List(ctx context.Context) ([]*Task, error) {
	if err := m.Store.Ensure(); err != nil {
		return nil, fmt.Errorf("列出任务失败: %w", err)
	}
	var result []*Task
	err := m.Store.WithLock(func() error {
		tasks, err := m.Store.List()
		if err != nil {
			return err
		}
		for _, t := range tasks {
			if t.Status != contract.TaskRunning {
				continue
			}
			active, err := m.activeLocked(t)
			if err != nil {
				return err
			}
			if active {
				continue
			}
			if err := m.markInterruptedLocked(t); err != nil {
				return err
			}
		}
		result = tasks
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// Show 返回单个任务的当前状态；running 任务先核对 unit，已知任务确保证据目录与日志存在。
func (m *Manager) Show(ctx context.Context, id string) (*Task, error) {
	if err := m.Store.Ensure(); err != nil {
		return nil, fmt.Errorf("查询任务失败: %w", err)
	}
	var result *Task
	err := m.Store.WithLock(func() error {
		t, err := m.refreshLocked(id)
		if err != nil {
			return err
		}
		result = t
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := m.Store.EnsureEvidence(result.ID); err != nil {
		return nil, err
	}
	return result, nil
}

// Cancel 取消 running 任务：停止 systemd unit 后置 canceled 与 finished_at；
// 非 running 任务返回错误。
func (m *Manager) Cancel(ctx context.Context, id string) (*Task, error) {
	if err := m.Store.Ensure(); err != nil {
		return nil, fmt.Errorf("取消任务失败: %w", err)
	}
	var result *Task
	err := m.Store.WithLock(func() error {
		t, err := m.refreshLocked(id)
		if err != nil {
			return err
		}
		if t.Status != contract.TaskRunning {
			return fmt.Errorf("任务 %s 当前状态为 %s，仅运行中的任务可取消", t.ID, t.Status.Label())
		}
		if err := m.Systemd.Stop(UnitName(t.ID)); err != nil {
			return fmt.Errorf("取消任务 %s 失败: %w", t.ID, err)
		}
		if !contract.CanTransition(t.Status, contract.TaskCanceled) {
			return fmt.Errorf("任务 %s 不能从状态 %s 迁移到 canceled", t.ID, t.Status)
		}
		finished := m.now()
		t.Status = contract.TaskCanceled
		t.FinishedAt = &finished
		if err := m.Store.Save(t); err != nil {
			return fmt.Errorf("保存已取消任务 %s 失败: %w", t.ID, err)
		}
		result = t
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// Logs 返回任务日志全文；对已知任务确保证据目录与空 run.log 存在。
func (m *Manager) Logs(ctx context.Context, id string) (string, error) {
	if err := m.Store.Ensure(); err != nil {
		return "", fmt.Errorf("读取任务日志失败: %w", err)
	}
	var content string
	err := m.Store.WithLock(func() error {
		t, err := m.refreshLocked(id)
		if err != nil {
			return err
		}
		if err := m.Store.EnsureEvidence(t.ID); err != nil {
			return err
		}
		content, err = m.Store.ReadLog(t.ID)
		if err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return content, nil
}

// Refresh 重新读取任务并核对 running 任务的 unit；不活跃则转 interrupted 并保存。
func (m *Manager) Refresh(ctx context.Context, t *Task) (*Task, error) {
	if t == nil {
		return nil, errors.New("刷新任务失败：任务不能为空")
	}
	if err := m.Store.Ensure(); err != nil {
		return nil, fmt.Errorf("刷新任务失败: %w", err)
	}
	var result *Task
	err := m.Store.WithLock(func() error {
		r, err := m.refreshLocked(t.ID)
		if err != nil {
			return err
		}
		result = r
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
