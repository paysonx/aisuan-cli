package task

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"aisuan/internal/contract"
)

// fixedID 返回确定性的合法 task-<uuid>，便于控制排序与 tie-break。
// suffix 必须是 12 位十六进制（UUID 第五组）。
func fixedID(suffix string) string {
	return "task-00000000-0000-4000-8000-" + suffix
}

func TestListReadOnlyMissingStateDirReturnsEmptyAndCreatesNothing(t *testing.T) {
	root := t.TempDir()
	s := NewStore(root)

	tasks, err := s.ListReadOnly()
	if err != nil {
		t.Fatalf("ListReadOnly() error = %v", err)
	}
	if tasks == nil {
		t.Errorf("ListReadOnly() = nil, want non-nil empty slice")
	}
	if len(tasks) != 0 {
		t.Errorf("len(ListReadOnly()) = %d, want 0", len(tasks))
	}
	// 只读：不得创建 state/evidence/锁。
	for _, p := range []string{s.StateDir(), s.EvidenceDir(), s.LockPath()} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("stat %s = %v, want os.ErrNotExist (read-only must not create)", p, err)
		}
	}
}

func TestListReadOnlySortsStartedAtDescThenIDDesc(t *testing.T) {
	root := t.TempDir()
	s := NewStore(root)
	base := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

	// 故意打乱保存顺序；含 StartedAt 相同的一对以验证 ID 降序 tie-break。
	type row struct {
		id      string
		started time.Time
	}
	rows := []row{
		{"000000000001", base}, // 最早
		{"000000000002", base.Add(2 * time.Minute)},
		{"000000000003", base.Add(time.Minute)},
		{"000000000004", base.Add(2 * time.Minute)}, // tie 组
		{"000000000005", base.Add(2 * time.Minute)}, // tie 组（ID 最大）
	}
	for i := len(rows) - 1; i >= 0; i-- {
		id := fixedID(rows[i].id)
		task := newTestTask(t, s, id, rows[i].started)
		if err := s.Save(task); err != nil {
			t.Fatalf("Save(%s) error = %v", id, err)
		}
	}
	// 干扰项：临时文件、非 task 文件、子目录。
	if err := os.WriteFile(filepath.Join(s.StateDir(), ".task-stale.tmp"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.StateDir(), "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(s.StateDir(), "task-decoy.json"), 0o755); err != nil {
		t.Fatal(err)
	}

	tasks, err := s.ListReadOnly()
	if err != nil {
		t.Fatalf("ListReadOnly() error = %v", err)
	}
	got := make([]string, len(tasks))
	for i, task := range tasks {
		got[i] = task.ID
	}
	// T2 组（005, 004, 002，ID 降序）→ T1（003）→ T0（001）。
	want := []string{
		fixedID("000000000005"),
		fixedID("000000000004"),
		fixedID("000000000002"),
		fixedID("000000000003"),
		fixedID("000000000001"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListReadOnly() IDs = %v, want %v", got, want)
	}
}

func TestListReadOnlyRunningTaskBytesAndMtimeUnchanged(t *testing.T) {
	root := t.TempDir()
	s := NewStore(root)
	id := mustID(t)
	task := newTestTask(t, s, id, time.Now().UTC()) // status = running
	if err := s.Save(task); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	path := s.TaskPath(id)
	beforeBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	beforeInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	tasks, err := s.ListReadOnly()
	if err != nil {
		t.Fatalf("ListReadOnly() error = %v", err)
	}
	if len(tasks) != 1 {
		t.Fatalf("len(ListReadOnly()) = %d, want 1", len(tasks))
	}
	if tasks[0].Status != contract.TaskRunning {
		t.Errorf("status = %q, want running (must not be changed to interrupted)", tasks[0].Status)
	}

	afterBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	afterInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforeBytes, afterBytes) {
		t.Errorf("task JSON bytes changed by ListReadOnly")
	}
	if !beforeInfo.ModTime().Equal(afterInfo.ModTime()) {
		t.Errorf("task mtime changed by ListReadOnly")
	}
}

func TestListReadOnlyErrorsOnCorruptJSON(t *testing.T) {
	root := t.TempDir()
	s := NewStore(root)
	if err := s.Ensure(); err != nil {
		t.Fatal(err)
	}
	id := mustID(t)
	path := s.TaskPath(id)
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := s.ListReadOnly()
	if err == nil {
		t.Fatal("ListReadOnly() error = nil, want corrupt JSON error")
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("error = %q, want it to contain full path %q", err, path)
	}
}

func TestListReadOnlyErrorsOnInvalidFilename(t *testing.T) {
	root := t.TempDir()
	s := NewStore(root)
	if err := s.Ensure(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.StateDir(), "task-not-a-uuid.json")
	if err := os.WriteFile(path, []byte(`{"id":"task-not-a-uuid","type":"gpuburn","status":"running","started_at":"2026-12-22T10:00:00Z"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := s.ListReadOnly()
	if err == nil {
		t.Fatal("ListReadOnly() error = nil, want invalid filename error")
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("error = %q, want it to contain full path %q", err, path)
	}
}
