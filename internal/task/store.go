package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

const defaultRoot = "/var/lib/aisuan"

// Store 管理任务状态文件、证据/日志目录与互斥锁。
// 写操作的加锁由调用方通过 WithLock 包住。
type Store struct {
	root string
}

// NewStore 返回以 root 为根目录的 Store。
func NewStore(root string) *Store {
	return &Store{root: root}
}

// DefaultStore 返回使用固定状态根 /var/lib/aisuan 的 Store。
func DefaultStore() *Store {
	return NewStore(defaultRoot)
}

// Root 返回状态根目录（交付流程等共享状态文件也位于其下）。
func (s *Store) Root() string { return s.root }

func (s *Store) StateDir() string    { return filepath.Join(s.root, "state") }
func (s *Store) EvidenceDir() string { return filepath.Join(s.root, "evidence") }
func (s *Store) LockPath() string    { return filepath.Join(s.StateDir(), ".lock") }

// TaskPath 返回任务状态文件路径。非法 ID 会映射到安全的占位文件名，
// 存储方法在读写前都会校验 ID 并返回错误。
func (s *Store) TaskPath(id string) string {
	return filepath.Join(s.StateDir(), s.idComponent(id)+".json")
}

// EvidencePath 返回任务证据目录路径。非法 ID 会映射到安全的占位目录名。
func (s *Store) EvidencePath(id string) string {
	return filepath.Join(s.EvidenceDir(), s.idComponent(id))
}

// LogPath 返回任务日志 run.log 的路径。非法 ID 会映射到安全的占位目录名。
func (s *Store) LogPath(id string) string {
	return filepath.Join(s.EvidencePath(id), "run.log")
}

func (s *Store) idComponent(id string) string {
	norm, err := NormalizeID(id)
	if err != nil {
		return "invalid-id"
	}
	return norm
}

// ensureDir 在目录不存在时创建并设置权限；已存在的目录不改变权限。
func ensureDir(path string, perm os.FileMode) error {
	info, err := os.Stat(path)
	if err == nil {
		if !info.IsDir() {
			return fmt.Errorf("%s 不是目录", path)
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(path, perm); err != nil {
		return err
	}
	// MkdirAll 的权限会被 umask 削减，刚创建的目录显式校正为期望权限。
	return os.Chmod(path, perm)
}

// Ensure 幂等地创建 state 与 evidence 根目录（0755）。
func (s *Store) Ensure() error {
	if err := ensureDir(s.StateDir(), 0o755); err != nil {
		return fmt.Errorf("创建状态目录 %s 失败: %w", s.StateDir(), err)
	}
	if err := ensureDir(s.EvidenceDir(), 0o755); err != nil {
		return fmt.Errorf("创建证据目录 %s 失败: %w", s.EvidenceDir(), err)
	}
	return nil
}

// Save 校验任务并以同目录临时文件 + rename 原子写入状态文件。
func (s *Store) Save(t *Task) error {
	if err := validateTask(t); err != nil {
		return fmt.Errorf("保存任务失败: %w", err)
	}
	if err := s.Ensure(); err != nil {
		return fmt.Errorf("保存任务 %s 失败: %w", t.ID, err)
	}
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化任务 %s 失败: %w", t.ID, err)
	}
	data = append(data, '\n')

	f, err := os.CreateTemp(s.StateDir(), ".task-*.tmp")
	if err != nil {
		return fmt.Errorf("创建任务状态临时文件失败: %w", err)
	}
	tmp := f.Name()
	defer func() {
		f.Close()
		os.Remove(tmp)
	}()

	if err := f.Chmod(0o644); err != nil {
		return fmt.Errorf("设置任务状态文件权限失败: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("写入任务状态文件失败: %w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("同步任务状态文件失败: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("关闭任务状态文件失败: %w", err)
	}
	target := s.TaskPath(t.ID)
	if err := os.Rename(tmp, target); err != nil {
		return fmt.Errorf("替换任务状态文件 %s 失败: %w", target, err)
	}
	return nil
}

// Load 读取任务状态文件。任务不存在时返回包装 os.ErrNotExist 的错误，
// 文件损坏或字段非法时返回不包装 os.ErrNotExist 的错误。
func (s *Store) Load(id string) (*Task, error) {
	norm, err := NormalizeID(id)
	if err != nil {
		return nil, fmt.Errorf("加载任务失败: %w", err)
	}
	path := s.TaskPath(norm)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("任务不存在: %s: %w", norm, err)
		}
		return nil, fmt.Errorf("读取任务状态 %s 失败: %w", path, err)
	}
	var t Task
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("任务状态文件 %s 损坏: %w", path, err)
	}
	if err := validateTask(&t); err != nil {
		return nil, fmt.Errorf("任务状态文件 %s 损坏: %w", path, err)
	}
	if t.ID != norm {
		return nil, fmt.Errorf("任务状态文件 %s 损坏: 任务 ID %q 与文件名不一致", path, t.ID)
	}
	if t.Params == nil {
		t.Params = Params{}
	}
	if t.Summary == nil {
		t.Summary = map[string]any{}
	}
	return &t, nil
}

// List 确保目录存在并按 StartedAt 倒序返回全部任务；无任务时返回空切片。
func (s *Store) List() ([]*Task, error) {
	if err := s.Ensure(); err != nil {
		return nil, fmt.Errorf("列出任务失败: %w", err)
	}
	entries, err := os.ReadDir(s.StateDir())
	if err != nil {
		return nil, fmt.Errorf("读取状态目录 %s 失败: %w", s.StateDir(), err)
	}
	tasks := make([]*Task, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "task-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		t, err := s.Load(id)
		if err != nil {
			return nil, fmt.Errorf("读取任务状态文件 %s 失败: %w", name, err)
		}
		tasks = append(tasks, t)
	}
	sort.Slice(tasks, func(i, j int) bool {
		if !tasks[i].StartedAt.Equal(tasks[j].StartedAt) {
			return tasks[i].StartedAt.After(tasks[j].StartedAt)
		}
		return tasks[i].ID > tasks[j].ID
	})
	return tasks, nil
}

// ListReadOnly 只枚举 s.StateDir() 下的 task-*.json，用 Load 校验后返回，
// 排序 StartedAt 倒序、同时间 ID 倒序。状态目录不存在返回空切片、nil；
// 损坏/权限/读取错误返回含文件路径的错误。只读：不 Ensure、不建锁、不改任务。
func (s *Store) ListReadOnly() ([]Task, error) {
	entries, err := os.ReadDir(s.StateDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []Task{}, nil
		}
		return nil, fmt.Errorf("读取状态目录 %s 失败: %w", s.StateDir(), err)
	}
	tasks := make([]Task, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "task-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		t, err := s.Load(id)
		if err != nil {
			return nil, fmt.Errorf("读取任务状态文件 %s 失败: %w", filepath.Join(s.StateDir(), name), err)
		}
		tasks = append(tasks, *t)
	}
	sort.Slice(tasks, func(i, j int) bool {
		if !tasks[i].StartedAt.Equal(tasks[j].StartedAt) {
			return tasks[i].StartedAt.After(tasks[j].StartedAt)
		}
		return tasks[i].ID > tasks[j].ID
	})
	return tasks, nil
}

// Delete 删除任务状态文件；不删除证据目录。
func (s *Store) Delete(id string) error {
	norm, err := NormalizeID(id)
	if err != nil {
		return fmt.Errorf("删除任务失败: %w", err)
	}
	path := s.TaskPath(norm)
	if err := os.Remove(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("任务不存在: %s: %w", norm, err)
		}
		return fmt.Errorf("删除任务状态 %s 失败: %w", path, err)
	}
	return nil
}

// EnsureEvidence 幂等地创建任务证据目录（0755）并确保 run.log（0644）存在。
func (s *Store) EnsureEvidence(id string) error {
	norm, err := NormalizeID(id)
	if err != nil {
		return fmt.Errorf("创建任务证据目录失败: %w", err)
	}
	if err := s.Ensure(); err != nil {
		return fmt.Errorf("创建任务证据目录失败: %w", err)
	}
	dir := s.EvidencePath(norm)
	if err := ensureDir(dir, 0o755); err != nil {
		return fmt.Errorf("创建任务证据目录 %s 失败: %w", dir, err)
	}
	logPath := s.LogPath(norm)
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("创建任务日志 %s 失败: %w", logPath, err)
	}
	if err := f.Chmod(0o644); err != nil {
		f.Close()
		return fmt.Errorf("设置任务日志权限 %s 失败: %w", logPath, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("关闭任务日志 %s 失败: %w", logPath, err)
	}
	return nil
}

// ReadLog 读取任务日志全文；日志不存在时返回包装 os.ErrNotExist 的错误。
func (s *Store) ReadLog(id string) (string, error) {
	norm, err := NormalizeID(id)
	if err != nil {
		return "", fmt.Errorf("读取任务日志失败: %w", err)
	}
	path := s.LogPath(norm)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("任务日志不存在: %s: %w", path, err)
		}
		return "", fmt.Errorf("读取任务日志 %s 失败: %w", path, err)
	}
	return string(data), nil
}

// AppendLog 以 O_CREATE|O_APPEND（0644）追加写入任务日志并立即落盘可见。
func (s *Store) AppendLog(id string, p []byte) error {
	norm, err := NormalizeID(id)
	if err != nil {
		return fmt.Errorf("写入任务日志失败: %w", err)
	}
	if err := s.EnsureEvidence(norm); err != nil {
		return fmt.Errorf("写入任务日志失败: %w", err)
	}
	path := s.LogPath(norm)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("打开任务日志 %s 失败: %w", path, err)
	}
	if _, err := f.Write(p); err != nil {
		f.Close()
		return fmt.Errorf("写入任务日志 %s 失败: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("关闭任务日志 %s 失败: %w", path, err)
	}
	return nil
}

// WithLock 打开/创建 .lock（0600），持有 flock LOCK_EX 执行 fn，然后释放并关闭。
func (s *Store) WithLock(fn func() error) (err error) {
	if fn == nil {
		return errors.New("锁回调不能为空")
	}
	if err := s.Ensure(); err != nil {
		return fmt.Errorf("获取任务锁失败: %w", err)
	}
	lockPath := s.LockPath()
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("打开锁文件 %s 失败: %w", lockPath, err)
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return fmt.Errorf("设置锁文件权限 %s 失败: %w", lockPath, err)
	}
	if err := flockExclusive(f); err != nil {
		f.Close()
		return fmt.Errorf("锁定 %s 失败: %w", lockPath, err)
	}
	defer func() {
		if uerr := syscall.Flock(int(f.Fd()), syscall.LOCK_UN); uerr != nil && err == nil {
			err = fmt.Errorf("释放锁 %s 失败: %w", lockPath, uerr)
		}
		if cerr := f.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("关闭锁文件 %s 失败: %w", lockPath, cerr)
		}
	}()
	return fn()
}

func flockExclusive(f *os.File) error {
	fd := int(f.Fd())
	for {
		err := syscall.Flock(fd, syscall.LOCK_EX)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		return err
	}
}
