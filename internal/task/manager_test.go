package task

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"aisuan/internal/contract"
)

const testExecutable = "/usr/local/bin/aisuan"

var testManagerNow = time.Date(2026, 12, 22, 10, 30, 0, 0, time.UTC)

type fakeStartCall struct {
	unit       string
	executable string
	taskID     string
}

// fakeSystemd 是可注入的 Systemd 假实现：记录调用、维护 active 状态、可注入错误。
type fakeSystemd struct {
	mu          sync.Mutex
	active      map[string]bool
	startCalls  []fakeStartCall
	stopCalls   []string
	activeCalls []string
	startErr    error
	stopErr     error
	activeErr   error
}

func newFakeSystemd() *fakeSystemd {
	return &fakeSystemd{active: map[string]bool{}}
}

func (f *fakeSystemd) Start(unit, executable, taskID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startCalls = append(f.startCalls, fakeStartCall{unit: unit, executable: executable, taskID: taskID})
	if f.startErr != nil {
		return f.startErr
	}
	f.active[unit] = true
	return nil
}

func (f *fakeSystemd) Stop(unit string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopCalls = append(f.stopCalls, unit)
	if f.stopErr != nil {
		return f.stopErr
	}
	f.active[unit] = false
	return nil
}

func (f *fakeSystemd) Active(unit string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.activeCalls = append(f.activeCalls, unit)
	if f.activeErr != nil {
		return false, f.activeErr
	}
	return f.active[unit], nil
}

func (f *fakeSystemd) setActive(unit string, active bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active[unit] = active
}

func (f *fakeSystemd) setStartErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startErr = err
}

func (f *fakeSystemd) setStopErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopErr = err
}

func (f *fakeSystemd) setActiveErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.activeErr = err
}

func (f *fakeSystemd) starts() []fakeStartCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeStartCall(nil), f.startCalls...)
}

func (f *fakeSystemd) stops() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.stopCalls...)
}

func (f *fakeSystemd) actives() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.activeCalls...)
}

func newManagerFixture(t *testing.T) (*Manager, *Store, *fakeSystemd) {
	t.Helper()
	store := NewStore(t.TempDir())
	sys := newFakeSystemd()
	m := NewManager(store, sys)
	m.Executable = func() (string, error) { return testExecutable, nil }
	m.Now = func() time.Time { return testManagerNow }
	return m, store, sys
}

func managerTestSpec() StartSpec {
	return StartSpec{
		Type:        "gpuburn",
		Params:      Params{"duration_sec": 60, "doubles": true},
		Command:     []string{"/opt/aisuan/tools/gpu-burn/gpu_burn", "-d", "60"},
		Tool:        "/opt/aisuan/tools/gpu-burn/gpu_burn",
		ToolVersion: "13.5",
	}
}

func managerCompletedTask(store *Store, id string) *Task {
	finished := testManagerNow.Add(-time.Minute)
	return &Task{
		ID:           id,
		Type:         "gpuburn",
		Params:       Params{"duration_sec": 60},
		Status:       contract.TaskCompleted,
		StartedAt:    testManagerNow.Add(-2 * time.Minute),
		FinishedAt:   &finished,
		Tool:         "/opt/aisuan/tools/gpu-burn/gpu_burn",
		Command:      []string{"/opt/aisuan/tools/gpu-burn/gpu_burn", "60"},
		LogPath:      store.LogPath(id),
		EvidencePath: store.EvidencePath(id),
		Summary:      map[string]any{},
	}
}

func managerStateJSONFiles(t *testing.T, s *Store) []string {
	t.Helper()
	entries, err := os.ReadDir(s.StateDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		t.Fatalf("ReadDir(%s) error = %v", s.StateDir(), err)
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && strings.HasPrefix(name, "task-") && strings.HasSuffix(name, ".json") {
			names = append(names, name)
		}
	}
	return names
}

func TestNewManagerDefaults(t *testing.T) {
	store := NewStore(t.TempDir())
	sys := newFakeSystemd()
	m := NewManager(store, sys)
	if m.Store != store {
		t.Errorf("NewManager().Store = %p, want %p", m.Store, store)
	}
	if m.Systemd != sys {
		t.Errorf("NewManager().Systemd = %T, want the provided fake", m.Systemd)
	}
	if m.Executable == nil || m.Now == nil || m.NewID == nil {
		t.Fatalf("NewManager() defaults not set: Executable=%t Now=%t NewID=%t", m.Executable != nil, m.Now != nil, m.NewID != nil)
	}
	exe, err := m.Executable()
	if err != nil {
		t.Fatalf("default Executable() error = %v", err)
	}
	if exe == "" {
		t.Error("default Executable() returned empty path")
	}
	if now := m.Now(); now.IsZero() {
		t.Error("default Now() returned zero time")
	}
	id, err := m.NewID()
	if err != nil {
		t.Fatalf("default NewID() error = %v", err)
	}
	if norm, err := NormalizeID(id); err != nil || norm != id {
		t.Errorf("default NewID() = %q, invalid canonical id (err=%v)", id, err)
	}
}

func TestManagerStartSuccess(t *testing.T) {
	m, store, sys := newManagerFixture(t)
	spec := managerTestSpec()

	got, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if got == nil {
		t.Fatal("Start() task = nil")
	}
	norm, err := NormalizeID(got.ID)
	if err != nil {
		t.Fatalf("Start() ID %q invalid: %v", got.ID, err)
	}
	if norm != got.ID {
		t.Errorf("Start() ID %q is not canonical (%q)", got.ID, norm)
	}
	if got.Status != contract.TaskRunning {
		t.Errorf("Start() Status = %q, want running", got.Status)
	}
	if got.StartedAt.IsZero() || !got.StartedAt.Equal(testManagerNow) {
		t.Errorf("Start() StartedAt = %v, want %v", got.StartedAt, testManagerNow)
	}
	if got.FinishedAt != nil {
		t.Errorf("Start() FinishedAt = %v, want nil", got.FinishedAt)
	}
	if got.ExitCode != nil {
		t.Errorf("Start() ExitCode = %v, want nil", got.ExitCode)
	}
	if got.Type != spec.Type {
		t.Errorf("Start() Type = %q, want %q", got.Type, spec.Type)
	}
	if !reflect.DeepEqual(got.Params, spec.Params) {
		t.Errorf("Start() Params = %#v, want %#v", got.Params, spec.Params)
	}
	if !reflect.DeepEqual(got.Command, spec.Command) {
		t.Errorf("Start() Command = %#v, want %#v", got.Command, spec.Command)
	}
	if got.Tool != spec.Tool || got.ToolVersion != spec.ToolVersion {
		t.Errorf("Start() tool/tool_version = %q/%q, want %q/%q", got.Tool, got.ToolVersion, spec.Tool, spec.ToolVersion)
	}
	if got.Summary == nil || len(got.Summary) != 0 {
		t.Errorf("Start() Summary = %#v, want non-nil empty map", got.Summary)
	}
	if got.Error != "" {
		t.Errorf("Start() Error = %q, want empty", got.Error)
	}
	if got.LogPath != store.LogPath(got.ID) || got.EvidencePath != store.EvidencePath(got.ID) {
		t.Errorf("Start() paths = %q/%q, want %q/%q", got.LogPath, got.EvidencePath, store.LogPath(got.ID), store.EvidencePath(got.ID))
	}

	if _, err := os.Stat(store.TaskPath(got.ID)); err != nil {
		t.Errorf("state file missing after Start: %v", err)
	}
	logInfo, err := os.Stat(store.LogPath(got.ID))
	if err != nil {
		t.Errorf("run.log missing after Start: %v", err)
	} else if logInfo.IsDir() || logInfo.Size() != 0 {
		t.Errorf("run.log isDir=%v size=%d, want empty regular file", logInfo.IsDir(), logInfo.Size())
	}
	evInfo, err := os.Stat(store.EvidencePath(got.ID))
	if err != nil {
		t.Errorf("evidence dir missing after Start: %v", err)
	} else if !evInfo.IsDir() {
		t.Errorf("evidence path is not a directory")
	}

	wantStarts := []fakeStartCall{{unit: UnitName(got.ID), executable: testExecutable, taskID: got.ID}}
	if starts := sys.starts(); !reflect.DeepEqual(starts, wantStarts) {
		t.Errorf("Systemd.Start calls = %#v, want %#v", starts, wantStarts)
	}

	loaded, err := store.Load(got.ID)
	if err != nil {
		t.Fatalf("Load(started task) error = %v", err)
	}
	if loaded.Status != contract.TaskRunning {
		t.Errorf("loaded Status = %q, want running", loaded.Status)
	}
	if !loaded.StartedAt.Equal(testManagerNow) {
		t.Errorf("loaded StartedAt = %v, want %v", loaded.StartedAt, testManagerNow)
	}
	if loaded.Summary == nil || len(loaded.Summary) != 0 {
		t.Errorf("loaded Summary = %#v, want non-nil empty map", loaded.Summary)
	}
	if got := loaded.Params["duration_sec"]; got != float64(60) {
		t.Errorf("loaded Params[duration_sec] = %#v, want 60", got)
	}
	if !reflect.DeepEqual(loaded.Command, spec.Command) {
		t.Errorf("loaded Command = %#v, want %#v", loaded.Command, spec.Command)
	}
}

func TestManagerStartConflictWhenRunningUnitActive(t *testing.T) {
	m, store, sys := newManagerFixture(t)
	ctx := context.Background()

	first, err := m.Start(ctx, managerTestSpec())
	if err != nil {
		t.Fatalf("first Start() error = %v", err)
	}

	second, err := m.Start(ctx, managerTestSpec())
	if err == nil {
		t.Fatalf("second Start() error = nil, want running-task conflict")
	}
	if second != nil {
		t.Errorf("second Start() task = %v, want nil", second)
	}
	if !strings.Contains(err.Error(), "已有压测任务在运行") {
		t.Errorf("second Start() error = %q, want it to contain %q", err, "已有压测任务在运行")
	}
	if !strings.Contains(err.Error(), first.ID) {
		t.Errorf("second Start() error = %q, want it to mention existing task ID %s", err, first.ID)
	}
	if starts := sys.starts(); len(starts) != 1 {
		t.Errorf("Systemd.Start called %d times, want 1", len(starts))
	}
	files := managerStateJSONFiles(t, store)
	wantFiles := []string{first.ID + ".json"}
	if !reflect.DeepEqual(files, wantFiles) {
		t.Errorf("state files = %v, want %v", files, wantFiles)
	}
	loaded, err := store.Load(first.ID)
	if err != nil {
		t.Fatalf("Load(first) error = %v", err)
	}
	if loaded.Status != contract.TaskRunning {
		t.Errorf("first Status = %q, want running", loaded.Status)
	}
}

func TestManagerStartMarksInactiveRunningTaskInterrupted(t *testing.T) {
	m, store, sys := newManagerFixture(t)
	ctx := context.Background()

	first, err := m.Start(ctx, managerTestSpec())
	if err != nil {
		t.Fatalf("first Start() error = %v", err)
	}
	// 模拟 unit 已消失（节点重启/异常退出）。
	sys.setActive(UnitName(first.ID), false)

	second, err := m.Start(ctx, managerTestSpec())
	if err != nil {
		t.Fatalf("second Start() error = %v, want success after marking old task interrupted", err)
	}
	if second.ID == first.ID {
		t.Errorf("second Start() reused ID %s", second.ID)
	}

	old, err := store.Load(first.ID)
	if err != nil {
		t.Fatalf("Load(old) error = %v", err)
	}
	if old.Status != contract.TaskInterrupted {
		t.Errorf("old Status = %q, want interrupted", old.Status)
	}
	if old.FinishedAt == nil || !old.FinishedAt.Equal(testManagerNow) {
		t.Errorf("old FinishedAt = %v, want %v", old.FinishedAt, testManagerNow)
	}
	if old.Error == "" {
		t.Error("old Error is empty, want non-empty interruption reason")
	}

	loadedNew, err := store.Load(second.ID)
	if err != nil {
		t.Fatalf("Load(new) error = %v", err)
	}
	if loadedNew.Status != contract.TaskRunning {
		t.Errorf("new Status = %q, want running", loadedNew.Status)
	}

	starts := sys.starts()
	if len(starts) != 2 {
		t.Fatalf("Systemd.Start calls = %d, want 2", len(starts))
	}
	if starts[0].taskID != first.ID || starts[1].taskID != second.ID {
		t.Errorf("Systemd.Start task IDs = %q, %q; want %q, %q", starts[0].taskID, starts[1].taskID, first.ID, second.ID)
	}
}

func TestManagerStartFailureCleansStateAndAllowsRetry(t *testing.T) {
	m, store, sys := newManagerFixture(t)
	ctx := context.Background()
	startErr := errors.New("systemd-run: permission denied")
	sys.setStartErr(startErr)

	got, err := m.Start(ctx, managerTestSpec())
	if err == nil {
		t.Fatal("Start() error = nil, want systemd start failure")
	}
	if got != nil {
		t.Errorf("Start() task = %v, want nil on failure", got)
	}
	if !errors.Is(err, startErr) {
		t.Errorf("Start() error = %v, want it to wrap %v", err, startErr)
	}
	if files := managerStateJSONFiles(t, store); len(files) != 0 {
		t.Errorf("state files after failed Start = %v, want none", files)
	}
	tasks, err := m.List(ctx)
	if err != nil {
		t.Fatalf("List() after failed Start error = %v", err)
	}
	if len(tasks) != 0 {
		t.Errorf("List() after failed Start returned %d tasks, want 0", len(tasks))
	}
	if starts := sys.starts(); len(starts) != 1 {
		t.Errorf("Systemd.Start calls after failure = %d, want 1", len(starts))
	}

	sys.setStartErr(nil)
	retried, err := m.Start(ctx, managerTestSpec())
	if err != nil {
		t.Fatalf("retry Start() error = %v, want success", err)
	}
	if retried.Status != contract.TaskRunning {
		t.Errorf("retried Status = %q, want running", retried.Status)
	}
	files := managerStateJSONFiles(t, store)
	wantFiles := []string{retried.ID + ".json"}
	if !reflect.DeepEqual(files, wantFiles) {
		t.Errorf("state files after retry = %v, want %v", files, wantFiles)
	}
}

func TestManagerStartExecutableErrorCreatesNoState(t *testing.T) {
	m, store, sys := newManagerFixture(t)
	execErr := errors.New("cannot resolve executable")
	m.Executable = func() (string, error) { return "", execErr }

	got, err := m.Start(context.Background(), managerTestSpec())
	if err == nil {
		t.Fatal("Start() error = nil, want executable resolution failure")
	}
	if got != nil {
		t.Errorf("Start() task = %v, want nil", got)
	}
	if !errors.Is(err, execErr) {
		t.Errorf("Start() error = %v, want it to wrap %v", err, execErr)
	}
	if files := managerStateJSONFiles(t, store); len(files) != 0 {
		t.Errorf("state files = %v, want none", files)
	}
	if starts := sys.starts(); len(starts) != 0 {
		t.Errorf("Systemd.Start called %d times, want 0", len(starts))
	}
}

func TestManagerStartPropagatesActiveError(t *testing.T) {
	m, store, sys := newManagerFixture(t)
	ctx := context.Background()
	activeErr := errors.New("systemctl not found")

	id := mustID(t)
	if err := store.Save(newTestTask(t, store, id, testManagerNow)); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	sys.setActiveErr(activeErr)

	got, err := m.Start(ctx, managerTestSpec())
	if err == nil {
		t.Fatal("Start() error = nil, want Active error")
	}
	if got != nil {
		t.Errorf("Start() task = %v, want nil", got)
	}
	if !errors.Is(err, activeErr) {
		t.Errorf("Start() error = %v, want it to wrap %v", err, activeErr)
	}
	if starts := sys.starts(); len(starts) != 0 {
		t.Errorf("Systemd.Start called %d times, want 0", len(starts))
	}
	if files := managerStateJSONFiles(t, store); len(files) != 1 {
		t.Errorf("state files = %v, want only the existing running task", files)
	}
	loaded, err := store.Load(id)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if loaded.Status != contract.TaskRunning {
		t.Errorf("running task Status = %q, want unchanged running", loaded.Status)
	}
}

func TestManagerCancelRunningTask(t *testing.T) {
	m, store, sys := newManagerFixture(t)
	ctx := context.Background()

	started, err := m.Start(ctx, managerTestSpec())
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	got, err := m.Cancel(ctx, started.ID)
	if err != nil {
		t.Fatalf("Cancel() error = %v", err)
	}
	if got == nil {
		t.Fatal("Cancel() task = nil")
	}
	if got.Status != contract.TaskCanceled {
		t.Errorf("Cancel() Status = %q, want canceled", got.Status)
	}
	if got.FinishedAt == nil || !got.FinishedAt.Equal(testManagerNow) {
		t.Errorf("Cancel() FinishedAt = %v, want %v", got.FinishedAt, testManagerNow)
	}
	wantStops := []string{UnitName(started.ID)}
	if stops := sys.stops(); !reflect.DeepEqual(stops, wantStops) {
		t.Errorf("Systemd.Stop calls = %v, want %v", stops, wantStops)
	}

	loaded, err := store.Load(started.ID)
	if err != nil {
		t.Fatalf("Load(canceled) error = %v", err)
	}
	if loaded.Status != contract.TaskCanceled {
		t.Errorf("loaded Status = %q, want canceled", loaded.Status)
	}
	if loaded.FinishedAt == nil || !loaded.FinishedAt.Equal(testManagerNow) {
		t.Errorf("loaded FinishedAt = %v, want %v", loaded.FinishedAt, testManagerNow)
	}

	// 取消后不再有 running 任务，可以启动新任务。
	next, err := m.Start(ctx, managerTestSpec())
	if err != nil {
		t.Fatalf("Start() after cancel error = %v", err)
	}
	if next.Status != contract.TaskRunning {
		t.Errorf("Start() after cancel Status = %q, want running", next.Status)
	}
}

func TestManagerCancelAcceptsBareUUID(t *testing.T) {
	m, _, _ := newManagerFixture(t)
	ctx := context.Background()
	started, err := m.Start(ctx, managerTestSpec())
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	got, err := m.Cancel(ctx, strings.TrimPrefix(started.ID, "task-"))
	if err != nil {
		t.Fatalf("Cancel(bare uuid) error = %v", err)
	}
	if got.ID != started.ID || got.Status != contract.TaskCanceled {
		t.Errorf("Cancel(bare uuid) = (%q, %q), want (%q, canceled)", got.ID, got.Status, started.ID)
	}
}

func TestManagerCancelRejectsNonRunningTask(t *testing.T) {
	m, store, sys := newManagerFixture(t)
	ctx := context.Background()

	id := mustID(t)
	completed := managerCompletedTask(store, id)
	if err := store.Save(completed); err != nil {
		t.Fatalf("Save(completed) error = %v", err)
	}

	got, err := m.Cancel(ctx, id)
	if err == nil {
		t.Fatal("Cancel(completed) error = nil, want error")
	}
	if got != nil {
		t.Errorf("Cancel(completed) task = %v, want nil", got)
	}
	if stops := sys.stops(); len(stops) != 0 {
		t.Errorf("Systemd.Stop called %d times, want 0", len(stops))
	}
	if actives := sys.actives(); len(actives) != 0 {
		t.Errorf("Systemd.Active called %d times for a non-running task, want 0", len(actives))
	}

	loaded, err := store.Load(id)
	if err != nil {
		t.Fatalf("Load(completed) error = %v", err)
	}
	if loaded.Status != contract.TaskCompleted {
		t.Errorf("completed Status changed to %q, want completed", loaded.Status)
	}
	if loaded.FinishedAt == nil || !loaded.FinishedAt.Equal(*completed.FinishedAt) {
		t.Errorf("completed FinishedAt = %v, want unchanged %v", loaded.FinishedAt, completed.FinishedAt)
	}
	if loaded.Error != "" {
		t.Errorf("completed Error = %q, want unchanged empty", loaded.Error)
	}
}

func TestManagerCancelUnknownAndInvalidID(t *testing.T) {
	m, _, sys := newManagerFixture(t)
	ctx := context.Background()

	for _, id := range []string{mustID(t), "bad", ""} {
		got, err := m.Cancel(ctx, id)
		if err == nil {
			t.Errorf("Cancel(%q) error = nil, want error", id)
		}
		if got != nil {
			t.Errorf("Cancel(%q) task = %v, want nil", id, got)
		}
	}
	if stops := sys.stops(); len(stops) != 0 {
		t.Errorf("Systemd.Stop called %d times, want 0", len(stops))
	}
}

func TestManagerCancelInactiveRunningTaskMarksInterrupted(t *testing.T) {
	m, store, sys := newManagerFixture(t)
	ctx := context.Background()

	id := mustID(t)
	if err := store.Save(newTestTask(t, store, id, testManagerNow)); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	// fakeSystemd 默认 inactive。

	got, err := m.Cancel(ctx, id)
	if err == nil {
		t.Fatal("Cancel(inactive running) error = nil, want error")
	}
	if got != nil {
		t.Errorf("Cancel(inactive running) task = %v, want nil", got)
	}
	if stops := sys.stops(); len(stops) != 0 {
		t.Errorf("Systemd.Stop called %d times for inactive unit, want 0", len(stops))
	}

	loaded, err := store.Load(id)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if loaded.Status != contract.TaskInterrupted {
		t.Errorf("Status = %q, want interrupted", loaded.Status)
	}
	if loaded.FinishedAt == nil || loaded.Error == "" {
		t.Errorf("interrupted task FinishedAt=%v Error=%q, want non-nil/non-empty", loaded.FinishedAt, loaded.Error)
	}
}

func TestManagerCancelStopFailureKeepsTaskRunning(t *testing.T) {
	m, store, sys := newManagerFixture(t)
	ctx := context.Background()

	started, err := m.Start(ctx, managerTestSpec())
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	stopErr := errors.New("systemctl stop failed")
	sys.setStopErr(stopErr)

	got, err := m.Cancel(ctx, started.ID)
	if err == nil {
		t.Fatal("Cancel() error = nil, want Stop error")
	}
	if got != nil {
		t.Errorf("Cancel() task = %v, want nil", got)
	}
	if !errors.Is(err, stopErr) {
		t.Errorf("Cancel() error = %v, want it to wrap %v", err, stopErr)
	}
	if stops := sys.stops(); len(stops) != 1 {
		t.Errorf("Systemd.Stop called %d times, want 1", len(stops))
	}
	loaded, err := store.Load(started.ID)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if loaded.Status != contract.TaskRunning {
		t.Errorf("Status = %q, want running after failed Stop", loaded.Status)
	}
	if loaded.FinishedAt != nil {
		t.Errorf("FinishedAt = %v, want nil after failed Stop", loaded.FinishedAt)
	}
}

func TestManagerInterruptionDetection(t *testing.T) {
	ops := []struct {
		name string
		run  func(t *testing.T, m *Manager, id string)
	}{
		{
			name: "Show",
			run: func(t *testing.T, m *Manager, id string) {
				got, err := m.Show(context.Background(), id)
				if err != nil {
					t.Fatalf("Show() error = %v", err)
				}
				if got.Status != contract.TaskInterrupted {
					t.Errorf("Show() Status = %q, want interrupted", got.Status)
				}
				if got.FinishedAt == nil || got.Error == "" {
					t.Errorf("Show() FinishedAt=%v Error=%q, want non-nil/non-empty", got.FinishedAt, got.Error)
				}
			},
		},
		{
			name: "List",
			run: func(t *testing.T, m *Manager, id string) {
				tasks, err := m.List(context.Background())
				if err != nil {
					t.Fatalf("List() error = %v", err)
				}
				var found *Task
				for _, task := range tasks {
					if task.ID == id {
						found = task
					}
				}
				if found == nil {
					t.Fatalf("List() did not include task %s", id)
				}
				if found.Status != contract.TaskInterrupted {
					t.Errorf("List() Status = %q, want interrupted", found.Status)
				}
				if found.FinishedAt == nil || found.Error == "" {
					t.Errorf("List() FinishedAt=%v Error=%q, want non-nil/non-empty", found.FinishedAt, found.Error)
				}
			},
		},
		{
			name: "Logs",
			run: func(t *testing.T, m *Manager, id string) {
				content, err := m.Logs(context.Background(), id)
				if err != nil {
					t.Fatalf("Logs() error = %v", err)
				}
				if content != "" {
					t.Errorf("Logs() = %q, want empty", content)
				}
			},
		},
	}
	for _, op := range ops {
		t.Run(op.name, func(t *testing.T) {
			m, store, _ := newManagerFixture(t)
			id := mustID(t)
			if err := store.Save(newTestTask(t, store, id, testManagerNow)); err != nil {
				t.Fatalf("Save() error = %v", err)
			}
			// 默认 fakeSystemd active=false。
			op.run(t, m, id)

			saved, err := store.Load(id)
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if saved.Status != contract.TaskInterrupted {
				t.Errorf("saved Status = %q, want interrupted", saved.Status)
			}
			if saved.FinishedAt == nil || !saved.FinishedAt.Equal(testManagerNow) {
				t.Errorf("saved FinishedAt = %v, want %v", saved.FinishedAt, testManagerNow)
			}
			if saved.Error == "" {
				t.Error("saved Error is empty, want non-empty")
			}
		})
	}
}

func TestManagerActiveRunningTaskStaysRunning(t *testing.T) {
	m, store, sys := newManagerFixture(t)
	ctx := context.Background()

	id := mustID(t)
	if err := store.Save(newTestTask(t, store, id, testManagerNow)); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	sys.setActive(UnitName(id), true)

	shown, err := m.Show(ctx, id)
	if err != nil {
		t.Fatalf("Show() error = %v", err)
	}
	if shown.Status != contract.TaskRunning {
		t.Errorf("Show() Status = %q, want running", shown.Status)
	}
	if shown.FinishedAt != nil || shown.Error != "" {
		t.Errorf("Show() FinishedAt=%v Error=%q, want nil/empty", shown.FinishedAt, shown.Error)
	}

	tasks, err := m.List(ctx)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(tasks) != 1 || tasks[0].Status != contract.TaskRunning {
		t.Errorf("List() = %+v, want one running task", tasks)
	}

	content, err := m.Logs(ctx, id)
	if err != nil {
		t.Fatalf("Logs() error = %v", err)
	}
	if content != "" {
		t.Errorf("Logs() = %q, want empty", content)
	}

	saved, err := store.Load(id)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if saved.Status != contract.TaskRunning {
		t.Errorf("saved Status = %q, want running", saved.Status)
	}
	if saved.FinishedAt != nil || saved.Error != "" {
		t.Errorf("saved FinishedAt=%v Error=%q, want nil/empty", saved.FinishedAt, saved.Error)
	}

	actives := sys.actives()
	if len(actives) != 3 {
		t.Errorf("Systemd.Active calls = %d, want 3 (Show, List, Logs)", len(actives))
	}
	for _, unit := range actives {
		if unit != UnitName(id) {
			t.Errorf("Systemd.Active unit = %q, want %q", unit, UnitName(id))
		}
	}
}

func TestManagerActiveErrorPropagates(t *testing.T) {
	m, store, sys := newManagerFixture(t)
	ctx := context.Background()

	id := mustID(t)
	if err := store.Save(newTestTask(t, store, id, testManagerNow)); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	stale, err := store.Load(id)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	activeErr := errors.New("systemctl not found")
	sys.setActiveErr(activeErr)

	checks := []struct {
		name string
		call func() error
	}{
		{"Show", func() error { _, err := m.Show(ctx, id); return err }},
		{"List", func() error { _, err := m.List(ctx); return err }},
		{"Logs", func() error { _, err := m.Logs(ctx, id); return err }},
		{"Cancel", func() error { _, err := m.Cancel(ctx, id); return err }},
		{"Refresh", func() error { _, err := m.Refresh(ctx, stale); return err }},
		{"Start", func() error { _, err := m.Start(ctx, managerTestSpec()); return err }},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			err := c.call()
			if err == nil {
				t.Fatalf("%s error = nil, want Active error", c.name)
			}
			if !errors.Is(err, activeErr) {
				t.Errorf("%s error = %v, want it to wrap %v", c.name, err, activeErr)
			}
		})
	}

	if starts := sys.starts(); len(starts) != 0 {
		t.Errorf("Systemd.Start called %d times, want 0", len(starts))
	}
	if stops := sys.stops(); len(stops) != 0 {
		t.Errorf("Systemd.Stop called %d times, want 0", len(stops))
	}
	saved, err := store.Load(id)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if saved.Status != contract.TaskRunning || saved.FinishedAt != nil || saved.Error != "" {
		t.Errorf("task mutated on Active error: status=%q finished=%v error=%q", saved.Status, saved.FinishedAt, saved.Error)
	}
}

func TestManagerShowUnknownAndInvalidID(t *testing.T) {
	m, _, _ := newManagerFixture(t)
	ctx := context.Background()
	for _, id := range []string{mustID(t), "bad", ""} {
		got, err := m.Show(ctx, id)
		if err == nil {
			t.Errorf("Show(%q) error = nil, want error", id)
		}
		if got != nil {
			t.Errorf("Show(%q) task = %v, want nil", id, got)
		}
	}
}

func TestManagerShowEnsuresEvidenceForKnownTask(t *testing.T) {
	m, store, _ := newManagerFixture(t)
	id := mustID(t)
	if err := store.Save(managerCompletedTask(store, id)); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if _, err := os.Stat(store.EvidencePath(id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("precondition: evidence dir stat err = %v, want os.ErrNotExist", err)
	}

	got, err := m.Show(context.Background(), id)
	if err != nil {
		t.Fatalf("Show() error = %v", err)
	}
	if got.ID != id {
		t.Errorf("Show() ID = %q, want %q", got.ID, id)
	}
	info, err := os.Stat(store.EvidencePath(id))
	if err != nil {
		t.Errorf("evidence dir missing after Show: %v", err)
	} else if !info.IsDir() {
		t.Error("evidence path is not a directory after Show")
	}
	logInfo, err := os.Stat(store.LogPath(id))
	if err != nil {
		t.Errorf("run.log missing after Show: %v", err)
	} else if logInfo.IsDir() || logInfo.Size() != 0 {
		t.Errorf("run.log isDir=%v size=%d, want empty regular file", logInfo.IsDir(), logInfo.Size())
	}
}

func TestManagerLogs(t *testing.T) {
	m, store, sys := newManagerFixture(t)
	ctx := context.Background()

	id := mustID(t)
	if err := store.Save(newTestTask(t, store, id, testManagerNow)); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	sys.setActive(UnitName(id), true)
	if _, err := os.Stat(store.EvidencePath(id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("precondition: evidence dir stat err = %v, want os.ErrNotExist", err)
	}

	content, err := m.Logs(ctx, id)
	if err != nil {
		t.Fatalf("Logs() error = %v", err)
	}
	if content != "" {
		t.Errorf("Logs() = %q, want empty string", content)
	}
	info, err := os.Stat(store.EvidencePath(id))
	if err != nil {
		t.Fatalf("evidence dir missing after Logs: %v", err)
	}
	if !info.IsDir() || info.Mode().Perm() != 0o755 {
		t.Errorf("evidence dir isDir=%v perm=%o, want dir 755", info.IsDir(), info.Mode().Perm())
	}
	logInfo, err := os.Stat(store.LogPath(id))
	if err != nil {
		t.Fatalf("run.log missing after Logs: %v", err)
	}
	if logInfo.IsDir() || logInfo.Size() != 0 || logInfo.Mode().Perm() != 0o644 {
		t.Errorf("run.log isDir=%v size=%d perm=%o, want file 644 size 0", logInfo.IsDir(), logInfo.Size(), logInfo.Mode().Perm())
	}

	const want = "任务头 line1\nsecond line\n\tindented\r\n第三行\n"
	if err := store.AppendLog(id, []byte(want)); err != nil {
		t.Fatalf("AppendLog() error = %v", err)
	}
	content, err = m.Logs(ctx, id)
	if err != nil {
		t.Fatalf("Logs() after write error = %v", err)
	}
	if content != want {
		t.Errorf("Logs() = %q, want %q (byte-for-byte)", content, want)
	}

	// 接受去掉 task- 前缀的裸 UUID。
	content, err = m.Logs(ctx, strings.TrimPrefix(id, "task-"))
	if err != nil {
		t.Fatalf("Logs(bare uuid) error = %v", err)
	}
	if content != want {
		t.Errorf("Logs(bare uuid) = %q, want %q", content, want)
	}

	for _, bad := range []string{mustID(t), "bad", ""} {
		got, err := m.Logs(ctx, bad)
		if err == nil {
			t.Errorf("Logs(%q) error = nil, want error", bad)
		}
		if got != "" {
			t.Errorf("Logs(%q) = %q, want empty string on error", bad, got)
		}
	}
}

func TestManagerRefresh(t *testing.T) {
	ctx := context.Background()

	t.Run("inactive running becomes interrupted and saved", func(t *testing.T) {
		m, store, sys := newManagerFixture(t)
		id := mustID(t)
		task := newTestTask(t, store, id, testManagerNow)
		if err := store.Save(task); err != nil {
			t.Fatalf("Save() error = %v", err)
		}
		got, err := m.Refresh(ctx, task)
		if err != nil {
			t.Fatalf("Refresh() error = %v", err)
		}
		if got.Status != contract.TaskInterrupted {
			t.Errorf("Refresh() Status = %q, want interrupted", got.Status)
		}
		if got.FinishedAt == nil || got.Error == "" {
			t.Errorf("Refresh() FinishedAt=%v Error=%q, want non-nil/non-empty", got.FinishedAt, got.Error)
		}
		saved, err := store.Load(id)
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if saved.Status != contract.TaskInterrupted || saved.FinishedAt == nil || saved.Error == "" {
			t.Errorf("saved task not interrupted: status=%q finished=%v error=%q", saved.Status, saved.FinishedAt, saved.Error)
		}
		if actives := sys.actives(); !reflect.DeepEqual(actives, []string{UnitName(id)}) {
			t.Errorf("Systemd.Active calls = %v, want [%s]", actives, UnitName(id))
		}
	})

	t.Run("active running stays running", func(t *testing.T) {
		m, store, sys := newManagerFixture(t)
		id := mustID(t)
		task := newTestTask(t, store, id, testManagerNow)
		if err := store.Save(task); err != nil {
			t.Fatalf("Save() error = %v", err)
		}
		sys.setActive(UnitName(id), true)
		got, err := m.Refresh(ctx, task)
		if err != nil {
			t.Fatalf("Refresh() error = %v", err)
		}
		if got.Status != contract.TaskRunning {
			t.Errorf("Refresh() Status = %q, want running", got.Status)
		}
		if got.FinishedAt != nil || got.Error != "" {
			t.Errorf("Refresh() FinishedAt=%v Error=%q, want nil/empty", got.FinishedAt, got.Error)
		}
		saved, err := store.Load(id)
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if saved.Status != contract.TaskRunning {
			t.Errorf("saved Status = %q, want running", saved.Status)
		}
	})

	t.Run("non-running task is returned without systemd check", func(t *testing.T) {
		m, store, sys := newManagerFixture(t)
		id := mustID(t)
		task := managerCompletedTask(store, id)
		if err := store.Save(task); err != nil {
			t.Fatalf("Save() error = %v", err)
		}
		got, err := m.Refresh(ctx, task)
		if err != nil {
			t.Fatalf("Refresh() error = %v", err)
		}
		if got.Status != contract.TaskCompleted {
			t.Errorf("Refresh() Status = %q, want completed", got.Status)
		}
		if actives := sys.actives(); len(actives) != 0 {
			t.Errorf("Systemd.Active called %d times for non-running task, want 0", len(actives))
		}
	})

	t.Run("re-reads state from store", func(t *testing.T) {
		m, store, _ := newManagerFixture(t)
		id := mustID(t)
		if err := store.Save(newTestTask(t, store, id, testManagerNow)); err != nil {
			t.Fatalf("Save() error = %v", err)
		}
		stale := &Task{ID: id, Status: contract.TaskCompleted}
		got, err := m.Refresh(ctx, stale)
		if err != nil {
			t.Fatalf("Refresh() error = %v", err)
		}
		if got.Status != contract.TaskInterrupted {
			t.Errorf("Refresh(stale) Status = %q, want interrupted from re-read state", got.Status)
		}
	})

	t.Run("nil task returns error", func(t *testing.T) {
		m, _, _ := newManagerFixture(t)
		if got, err := m.Refresh(ctx, nil); err == nil || got != nil {
			t.Errorf("Refresh(nil) = (%v, %v), want (nil, error)", got, err)
		}
	})
}

func TestManagerListCreatesDirsAndReturnsEmpty(t *testing.T) {
	m, store, _ := newManagerFixture(t)
	if _, err := os.Stat(store.StateDir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("precondition: state dir stat err = %v, want os.ErrNotExist", err)
	}
	tasks, err := m.List(context.Background())
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if tasks == nil || len(tasks) != 0 {
		t.Errorf("List() = %#v, want non-nil empty slice", tasks)
	}
	for _, dir := range []string{store.StateDir(), store.EvidenceDir()} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("stat %s error = %v", dir, err)
		}
		if !info.IsDir() || info.Mode().Perm() != 0o755 {
			t.Errorf("%s isDir=%v perm=%o, want dir 755", dir, info.IsDir(), info.Mode().Perm())
		}
	}
}

func TestManagerStartConcurrent(t *testing.T) {
	m, store, sys := newManagerFixture(t)
	ctx := context.Background()

	const n = 2
	start := make(chan struct{})
	results := make([]*Task, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = m.Start(ctx, managerTestSpec())
		}(i)
	}
	close(start)
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("concurrent Start did not finish within 5s (possible lock deadlock)")
	}

	var success *Task
	failures := 0
	for i := 0; i < n; i++ {
		if errs[i] == nil {
			if results[i] == nil {
				t.Errorf("goroutine %d: Start() returned nil task with nil error", i)
				continue
			}
			if success != nil {
				t.Errorf("more than one Start() succeeded: %s and %s", success.ID, results[i].ID)
			}
			success = results[i]
			continue
		}
		failures++
		if results[i] != nil {
			t.Errorf("goroutine %d: Start() returned task %v alongside error %v", i, results[i], errs[i])
		}
		if !strings.Contains(errs[i].Error(), "已有压测任务在运行") {
			t.Errorf("goroutine %d: error = %q, want running-task conflict", i, errs[i])
		}
	}
	if success == nil {
		t.Fatal("no Start() succeeded")
	}
	if failures != 1 {
		t.Fatalf("Start() failures = %d, want exactly 1", failures)
	}
	for i := 0; i < n; i++ {
		if errs[i] != nil && !strings.Contains(errs[i].Error(), success.ID) {
			t.Errorf("failed Start() error = %q, want it to mention running task %s", errs[i], success.ID)
		}
	}
	if starts := sys.starts(); len(starts) != 1 {
		t.Errorf("Systemd.Start called %d times, want 1", len(starts))
	}
	files := managerStateJSONFiles(t, store)
	wantFiles := []string{success.ID + ".json"}
	if !reflect.DeepEqual(files, wantFiles) {
		t.Errorf("state files = %v, want %v", files, wantFiles)
	}
	loaded, err := store.Load(success.ID)
	if err != nil {
		t.Fatalf("Load(success) error = %v", err)
	}
	if loaded.Status != contract.TaskRunning {
		t.Errorf("successful task Status = %q, want running", loaded.Status)
	}
}
