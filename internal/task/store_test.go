package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"aisuan/internal/contract"
)

func mustID(t *testing.T) string {
	t.Helper()
	id, err := NewID()
	if err != nil {
		t.Fatalf("NewID() error = %v", err)
	}
	return id
}

func newTestTask(t *testing.T, s *Store, id string, started time.Time) *Task {
	t.Helper()
	return &Task{
		ID:           id,
		Type:         "gpuburn",
		Params:       Params{"duration_sec": 60},
		Status:       contract.TaskRunning,
		StartedAt:    started,
		Tool:         "/opt/aisuan/tools/gpu-burn/gpu_burn",
		Command:      []string{"/opt/aisuan/tools/gpu-burn/gpu_burn", "-d", "60"},
		LogPath:      s.LogPath(id),
		EvidencePath: s.EvidencePath(id),
	}
}

func TestStorePaths(t *testing.T) {
	root := t.TempDir()
	s := NewStore(root)
	id := mustID(t)
	uuid := strings.TrimPrefix(id, "task-")

	checks := []struct {
		name string
		got  string
		want string
	}{
		{"StateDir", s.StateDir(), filepath.Join(root, "state")},
		{"EvidenceDir", s.EvidenceDir(), filepath.Join(root, "evidence")},
		{"LockPath", s.LockPath(), filepath.Join(root, "state", ".lock")},
		{"TaskPath canonical", s.TaskPath(id), filepath.Join(root, "state", id+".json")},
		{"TaskPath bare uuid", s.TaskPath(uuid), filepath.Join(root, "state", id+".json")},
		{"EvidencePath canonical", s.EvidencePath(id), filepath.Join(root, "evidence", id)},
		{"EvidencePath bare uuid", s.EvidencePath(uuid), filepath.Join(root, "evidence", id)},
		{"LogPath", s.LogPath(id), filepath.Join(root, "evidence", id, "run.log")},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.name, c.got, c.want)
		}
	}

	def := DefaultStore()
	if got, want := def.StateDir(), filepath.Join("/var/lib/aisuan", "state"); got != want {
		t.Errorf("DefaultStore().StateDir() = %q, want %q", got, want)
	}
	if got, want := def.EvidenceDir(), filepath.Join("/var/lib/aisuan", "evidence"); got != want {
		t.Errorf("DefaultStore().EvidenceDir() = %q, want %q", got, want)
	}
	if got, want := def.LockPath(), filepath.Join("/var/lib/aisuan", "state", ".lock"); got != want {
		t.Errorf("DefaultStore().LockPath() = %q, want %q", got, want)
	}

	statePrefix := filepath.Clean(s.StateDir()) + string(os.PathSeparator)
	evidencePrefix := filepath.Clean(s.EvidenceDir()) + string(os.PathSeparator)
	for _, bad := range []string{"../evil", "task-../evil", "", "bad"} {
		if p := s.TaskPath(bad); !strings.HasPrefix(p, statePrefix) {
			t.Errorf("TaskPath(%q) = %q escapes state dir %q", bad, p, s.StateDir())
		}
		if p := s.EvidencePath(bad); !strings.HasPrefix(p, evidencePrefix) {
			t.Errorf("EvidencePath(%q) = %q escapes evidence dir %q", bad, p, s.EvidenceDir())
		}
		if p := s.LogPath(bad); !strings.HasPrefix(p, evidencePrefix) {
			t.Errorf("LogPath(%q) = %q escapes evidence dir %q", bad, p, s.EvidenceDir())
		}
	}
}

func TestListCreatesStateAndEvidenceDirsAndReturnsEmpty(t *testing.T) {
	root := t.TempDir()
	s := NewStore(root)

	if _, err := os.Stat(s.StateDir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("precondition: state dir stat err = %v, want os.ErrNotExist", err)
	}
	if _, err := os.Stat(s.EvidenceDir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("precondition: evidence dir stat err = %v, want os.ErrNotExist", err)
	}

	tasks, err := s.List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if tasks == nil {
		t.Errorf("List() = nil, want non-nil empty slice")
	}
	if len(tasks) != 0 {
		t.Errorf("len(List()) = %d, want 0", len(tasks))
	}

	for _, dir := range []string{s.StateDir(), s.EvidenceDir()} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("stat %s error = %v", dir, err)
		}
		if !info.IsDir() {
			t.Errorf("%s is not a directory", dir)
		}
		if got := info.Mode().Perm(); got != 0o755 {
			t.Errorf("%s permissions = %o, want 755", dir, got)
		}
	}

	if err := s.Ensure(); err != nil {
		t.Errorf("Ensure() second call error = %v", err)
	}
}

func TestSaveLoadAtomicStateAndDirs(t *testing.T) {
	root := t.TempDir()
	s := NewStore(root)
	id := mustID(t)
	started := time.Date(2026, 12, 22, 10, 0, 0, 123456789, time.UTC)
	task := newTestTask(t, s, id, started)
	task.Summary = nil // 保存时补成 {}

	if err := s.Save(task); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	for _, dir := range []string{s.StateDir(), s.EvidenceDir()} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("stat %s error = %v", dir, err)
		}
		if !info.IsDir() || info.Mode().Perm() != 0o755 {
			t.Errorf("%s isDir=%v perm=%o, want dir 755", dir, info.IsDir(), info.Mode().Perm())
		}
	}

	statePath := s.TaskPath(id)
	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read state file error = %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("state file is not valid JSON: %v\n%s", err, data)
	}
	required := []string{
		"id", "type", "params", "status", "started_at", "finished_at", "exit_code",
		"tool", "tool_version", "command", "log_path", "evidence_path", "error", "summary",
	}
	if len(raw) != len(required) {
		t.Errorf("state JSON has %d fields, want %d: %s", len(raw), len(required), data)
	}
	for _, key := range required {
		if _, ok := raw[key]; !ok {
			t.Errorf("state JSON missing field %q: %s", key, data)
		}
	}
	if got := string(raw["summary"]); got != "{}" {
		t.Errorf("state summary = %s, want {}", got)
	}
	entries, err := os.ReadDir(s.StateDir())
	if err != nil {
		t.Fatalf("ReadDir(state) error = %v", err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("Save left temporary file %q", entry.Name())
		}
	}

	loaded, err := s.Load(id)
	if err != nil {
		t.Fatalf("Load(%q) error = %v", id, err)
	}
	if loaded.ID != id || loaded.Type != task.Type || loaded.Status != contract.TaskRunning {
		t.Errorf("loaded identity/status = (%q, %q, %q), want (%q, %q, %q)",
			loaded.ID, loaded.Type, loaded.Status, id, task.Type, contract.TaskRunning)
	}
	if !loaded.StartedAt.Equal(started) {
		t.Errorf("loaded StartedAt = %v, want %v", loaded.StartedAt, started)
	}
	if loaded.FinishedAt != nil {
		t.Errorf("loaded FinishedAt = %v, want nil", loaded.FinishedAt)
	}
	if loaded.ExitCode != nil {
		t.Errorf("loaded ExitCode = %v, want nil", loaded.ExitCode)
	}
	if loaded.Tool != task.Tool || loaded.ToolVersion != "" {
		t.Errorf("loaded tool = %q/%q, want %q/empty", loaded.Tool, loaded.ToolVersion, task.Tool)
	}
	if !reflect.DeepEqual(loaded.Command, task.Command) {
		t.Errorf("loaded Command = %v, want %v", loaded.Command, task.Command)
	}
	if loaded.LogPath != task.LogPath || loaded.EvidencePath != task.EvidencePath {
		t.Errorf("loaded paths = %q/%q, want %q/%q", loaded.LogPath, loaded.EvidencePath, task.LogPath, task.EvidencePath)
	}
	if loaded.Error != "" {
		t.Errorf("loaded Error = %q, want empty", loaded.Error)
	}
	if loaded.Summary == nil || len(loaded.Summary) != 0 {
		t.Errorf("loaded Summary = %#v, want non-nil empty map", loaded.Summary)
	}
	if got := loaded.Params["duration_sec"]; got != float64(60) {
		t.Errorf("loaded Params[duration_sec] = %#v, want 60", got)
	}

	loadedByUUID, err := s.Load(strings.TrimPrefix(id, "task-"))
	if err != nil {
		t.Fatalf("Load(bare uuid) error = %v", err)
	}
	if loadedByUUID.ID != id {
		t.Errorf("Load(bare uuid).ID = %q, want %q", loadedByUUID.ID, id)
	}

	task.Status = contract.TaskCompleted
	finished := started.Add(time.Minute)
	task.FinishedAt = &finished
	code := 0
	task.ExitCode = &code
	task.Summary = map[string]any{"ok": true}
	if err := s.Save(task); err != nil {
		t.Fatalf("Save(update) error = %v", err)
	}
	updated, err := s.Load(id)
	if err != nil {
		t.Fatalf("Load(updated) error = %v", err)
	}
	if updated.Status != contract.TaskCompleted {
		t.Errorf("updated Status = %q, want completed", updated.Status)
	}
	if updated.FinishedAt == nil || !updated.FinishedAt.Equal(finished) {
		t.Errorf("updated FinishedAt = %v, want %v", updated.FinishedAt, finished)
	}
	if updated.ExitCode == nil || *updated.ExitCode != 0 {
		t.Errorf("updated ExitCode = %v, want 0", updated.ExitCode)
	}
	if updated.Summary["ok"] != true {
		t.Errorf("updated Summary = %#v, want ok=true", updated.Summary)
	}
	entries, err = os.ReadDir(s.StateDir())
	if err != nil {
		t.Fatalf("ReadDir(state) after update error = %v", err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("Save(update) left temporary file %q", entry.Name())
		}
	}
}

func TestSaveRejectsNilAndInvalidFields(t *testing.T) {
	root := t.TempDir()
	s := NewStore(root)
	makeTask := func() *Task {
		return &Task{
			ID:        mustID(t),
			Type:      "gpuburn",
			Status:    contract.TaskRunning,
			StartedAt: time.Now().UTC(),
		}
	}
	cases := []struct {
		name  string
		build func() *Task
	}{
		{"nil task", func() *Task { return nil }},
		{"empty id", func() *Task { task := makeTask(); task.ID = ""; return task }},
		{"invalid id", func() *Task { task := makeTask(); task.ID = "../x"; return task }},
		{"non-canonical id", func() *Task {
			task := makeTask()
			task.ID = strings.TrimPrefix(task.ID, "task-")
			return task
		}},
		{"empty type", func() *Task { task := makeTask(); task.Type = ""; return task }},
		{"empty status", func() *Task { task := makeTask(); task.Status = ""; return task }},
		{"unknown status", func() *Task { task := makeTask(); task.Status = "bogus"; return task }},
		{"zero started_at", func() *Task { task := makeTask(); task.StartedAt = time.Time{}; return task }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := s.Save(c.build()); err == nil {
				t.Fatalf("Save(%s) = nil error, want error", c.name)
			}
		})
	}
	entries, err := os.ReadDir(s.StateDir())
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("ReadDir(state) error = %v", err)
		}
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".tmp") {
			t.Errorf("rejected Save left file %q", name)
		}
	}
}

func TestSaveCleansTempFileOnRenameFailure(t *testing.T) {
	root := t.TempDir()
	s := NewStore(root)
	id := mustID(t)
	if err := s.Ensure(); err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}
	// 目标路径是目录，rename 必然失败。
	if err := os.MkdirAll(s.TaskPath(id), 0o755); err != nil {
		t.Fatalf("MkdirAll(target) error = %v", err)
	}
	task := newTestTask(t, s, id, time.Now().UTC())
	if err := s.Save(task); err == nil {
		t.Fatalf("Save() error = nil, want rename failure")
	}
	entries, err := os.ReadDir(s.StateDir())
	if err != nil {
		t.Fatalf("ReadDir(state) error = %v", err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("Save left temporary file %q after rename failure", entry.Name())
		}
	}
}

func TestLoadMissingInvalidAndCorrupt(t *testing.T) {
	root := t.TempDir()
	s := NewStore(root)
	s.Ensure()

	_, err := s.Load(mustID(t))
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Load(missing) error = %v, want os.ErrNotExist wrapped", err)
	}

	for _, bad := range []string{"../x", "bad", ""} {
		if _, err := s.Load(bad); err == nil {
			t.Errorf("Load(%q) error = nil, want invalid ID error", bad)
		} else if errors.Is(err, os.ErrNotExist) {
			t.Errorf("Load(%q) error wraps os.ErrNotExist, want invalid ID error: %v", bad, err)
		}
	}

	corruptID := mustID(t)
	if err := os.WriteFile(s.TaskPath(corruptID), []byte("{not json"), 0o644); err != nil {
		t.Fatalf("write corrupt state file error = %v", err)
	}
	if _, err := s.Load(corruptID); err == nil {
		t.Errorf("Load(corrupt) error = nil, want error")
	} else if errors.Is(err, os.ErrNotExist) {
		t.Errorf("Load(corrupt) error wraps os.ErrNotExist: %v", err)
	}

	badFieldID := mustID(t)
	if err := os.WriteFile(s.TaskPath(badFieldID), []byte(`{"id":"`+badFieldID+`","type":"","status":"running","started_at":"2026-12-22T10:00:00Z"}`), 0o644); err != nil {
		t.Fatalf("write invalid-field state file error = %v", err)
	}
	if _, err := s.Load(badFieldID); err == nil {
		t.Errorf("Load(invalid field) error = nil, want error")
	}
}

func TestEnsureEvidenceAndLogs(t *testing.T) {
	root := t.TempDir()
	s := NewStore(root)
	id := mustID(t)

	if _, err := os.Stat(s.EvidencePath(id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("precondition: evidence path stat err = %v, want os.ErrNotExist", err)
	}
	if err := s.EnsureEvidence(id); err != nil {
		t.Fatalf("EnsureEvidence() error = %v", err)
	}
	info, err := os.Stat(s.EvidencePath(id))
	if err != nil {
		t.Fatalf("stat evidence dir error = %v", err)
	}
	if !info.IsDir() || info.Mode().Perm() != 0o755 {
		t.Errorf("evidence dir isDir=%v perm=%o, want dir 755", info.IsDir(), info.Mode().Perm())
	}
	logInfo, err := os.Stat(s.LogPath(id))
	if err != nil {
		t.Fatalf("stat run.log error = %v", err)
	}
	if logInfo.IsDir() || logInfo.Mode().Perm() != 0o644 || logInfo.Size() != 0 {
		t.Errorf("run.log isDir=%v perm=%o size=%d, want file 644 size 0",
			logInfo.IsDir(), logInfo.Mode().Perm(), logInfo.Size())
	}

	if err := s.AppendLog(id, []byte("first\n")); err != nil {
		t.Fatalf("AppendLog(first) error = %v", err)
	}
	if err := s.EnsureEvidence(id); err != nil {
		t.Fatalf("EnsureEvidence(second) error = %v", err)
	}
	if err := s.AppendLog(id, []byte("second\n")); err != nil {
		t.Fatalf("AppendLog(second) error = %v", err)
	}
	got, err := s.ReadLog(id)
	if err != nil {
		t.Fatalf("ReadLog() error = %v", err)
	}
	if got != "first\nsecond\n" {
		t.Errorf("ReadLog() = %q, want %q", got, "first\nsecond\n")
	}
	if logInfo, err = os.Stat(s.LogPath(id)); err != nil {
		t.Fatalf("stat run.log after append error = %v", err)
	} else if logInfo.Mode().Perm() != 0o644 {
		t.Errorf("run.log permissions after append = %o, want 644", logInfo.Mode().Perm())
	}

	// AppendLog 自身也应自动创建缺失的证据目录与 run.log。
	freshID := mustID(t)
	if err := s.AppendLog(freshID, []byte("auto\n")); err != nil {
		t.Fatalf("AppendLog(fresh) error = %v", err)
	}
	if got, err := s.ReadLog(freshID); err != nil || got != "auto\n" {
		t.Errorf("ReadLog(fresh) = %q, %v; want auto\\n, nil", got, err)
	}

	if _, err := s.ReadLog(mustID(t)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ReadLog(missing) error = %v, want os.ErrNotExist wrapped", err)
	}
	for _, bad := range []string{"../x", "bad"} {
		if err := s.EnsureEvidence(bad); err == nil {
			t.Errorf("EnsureEvidence(%q) error = nil, want error", bad)
		}
		if err := s.AppendLog(bad, []byte("x")); err == nil {
			t.Errorf("AppendLog(%q) error = nil, want error", bad)
		}
		if _, err := s.ReadLog(bad); err == nil {
			t.Errorf("ReadLog(%q) error = nil, want error", bad)
		}
	}
}

func TestListSortsByStartedAtDescending(t *testing.T) {
	root := t.TempDir()
	s := NewStore(root)
	base := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

	id0 := mustID(t)
	task0 := newTestTask(t, s, id0, base)
	id1 := mustID(t)
	task1 := newTestTask(t, s, id1, base.Add(2*time.Minute))
	id2 := mustID(t)
	task2 := newTestTask(t, s, id2, base.Add(time.Minute))
	// 故意打乱保存顺序。
	for _, task := range []*Task{task0, task2, task1} {
		if err := s.Save(task); err != nil {
			t.Fatalf("Save(%s) error = %v", task.ID, err)
		}
	}
	if err := os.WriteFile(filepath.Join(s.StateDir(), ".task-stale.tmp"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write temp decoy error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(s.StateDir(), "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write decoy error = %v", err)
	}

	tasks, err := s.List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	gotIDs := make([]string, len(tasks))
	for i, task := range tasks {
		gotIDs[i] = task.ID
	}
	wantIDs := []string{id1, id2, id0}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Errorf("List() IDs = %v, want %v (StartedAt descending)", gotIDs, wantIDs)
	}
}

func TestListErrorsOnCorruptStateFile(t *testing.T) {
	root := t.TempDir()
	s := NewStore(root)
	if _, err := s.List(); err != nil {
		t.Fatalf("List() initial error = %v", err)
	}
	badID := mustID(t)
	if err := os.WriteFile(s.TaskPath(badID), []byte("{not json"), 0o644); err != nil {
		t.Fatalf("write corrupt state file error = %v", err)
	}
	tasks, err := s.List()
	if err == nil {
		t.Fatalf("List() error = nil, want corrupt state error; tasks = %v", tasks)
	}
	if errors.Is(err, os.ErrNotExist) {
		t.Errorf("List() corrupt error wraps os.ErrNotExist: %v", err)
	}
}

func TestDelete(t *testing.T) {
	root := t.TempDir()
	s := NewStore(root)
	id := mustID(t)
	if err := s.Save(newTestTask(t, s, id, time.Now().UTC())); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if err := s.Delete(id); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := s.Load(id); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Load(after Delete) error = %v, want os.ErrNotExist wrapped", err)
	}
	if _, err := os.Stat(s.TaskPath(id)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stat state file after Delete err = %v, want os.ErrNotExist", err)
	}
	if err := s.Delete(id); err == nil {
		t.Errorf("Delete(missing) error = nil, want error")
	}

	id2 := mustID(t)
	if err := s.Save(newTestTask(t, s, id2, time.Now().UTC())); err != nil {
		t.Fatalf("Save(id2) error = %v", err)
	}
	if err := s.Delete(strings.TrimPrefix(id2, "task-")); err != nil {
		t.Fatalf("Delete(bare uuid) error = %v", err)
	}
	if _, err := s.Load(id2); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Load(id2 after Delete) error = %v, want os.ErrNotExist wrapped", err)
	}

	for _, bad := range []string{"../x", "bad", ""} {
		if err := s.Delete(bad); err == nil {
			t.Errorf("Delete(%q) error = nil, want error", bad)
		}
	}
}

func TestWithLockCreatesLockFileAndPropagatesError(t *testing.T) {
	root := t.TempDir()
	s := NewStore(root)

	called := false
	err := s.WithLock(func() error {
		called = true
		info, err := os.Stat(s.LockPath())
		if err != nil {
			return fmt.Errorf("lock file missing inside callback: %w", err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("lock path is not a regular file")
		}
		if info.Mode().Perm() != 0o600 {
			return fmt.Errorf("lock file permissions = %o, want 600", info.Mode().Perm())
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WithLock() error = %v", err)
	}
	if !called {
		t.Errorf("WithLock() did not call callback")
	}
	info, err := os.Stat(s.LockPath())
	if err != nil {
		t.Fatalf("stat lock file error = %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("lock file permissions = %o, want 600", info.Mode().Perm())
	}
	if info, err := os.Stat(s.StateDir()); err != nil || !info.IsDir() {
		t.Errorf("state dir missing after WithLock: info=%v err=%v", info, err)
	}

	sentinel := errors.New("boom")
	if err := s.WithLock(func() error { return sentinel }); !errors.Is(err, sentinel) {
		t.Errorf("WithLock(callback error) = %v, want sentinel error", err)
	}
	if err := s.WithLock(func() error { return nil }); err != nil {
		t.Errorf("WithLock() after callback error = %v, want nil (lock released)", err)
	}
	if err := s.WithLock(nil); err == nil {
		t.Errorf("WithLock(nil) error = nil, want error")
	}
}

func TestWithLockMutualExclusion(t *testing.T) {
	root := t.TempDir()
	s := NewStore(root)

	firstEntered := make(chan struct{})
	releaseFirst := make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- s.WithLock(func() error {
			close(firstEntered)
			<-releaseFirst
			return nil
		})
	}()
	select {
	case <-firstEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("first WithLock did not enter callback")
	}

	secondEntered := make(chan struct{})
	secondDone := make(chan error, 1)
	go func() {
		secondDone <- s.WithLock(func() error {
			close(secondEntered)
			return nil
		})
	}()
	select {
	case <-secondEntered:
		t.Fatal("second WithLock entered while first still held the lock")
	case <-time.After(100 * time.Millisecond):
	}

	close(releaseFirst)
	select {
	case err := <-firstDone:
		if err != nil {
			t.Fatalf("first WithLock error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("first WithLock did not return after release")
	}
	select {
	case <-secondEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("second WithLock did not enter after first released")
	}
	if err := <-secondDone; err != nil {
		t.Fatalf("second WithLock error = %v", err)
	}
}

func TestStoreRootAsFileReturnsErrors(t *testing.T) {
	rootFile := filepath.Join(t.TempDir(), "rootfile")
	if err := os.WriteFile(rootFile, []byte("not a directory"), 0o644); err != nil {
		t.Fatalf("write root file error = %v", err)
	}
	s := NewStore(rootFile)
	id := mustID(t)
	task := newTestTask(t, s, id, time.Now().UTC())

	if err := s.Ensure(); err == nil {
		t.Errorf("Ensure() error = nil, want error for root file")
	} else if !strings.Contains(err.Error(), rootFile) {
		t.Errorf("Ensure() error = %q, want it to mention %q", err, rootFile)
	}
	if _, err := s.List(); err == nil {
		t.Errorf("List() error = nil, want error for root file")
	}
	if err := s.Save(task); err == nil {
		t.Errorf("Save() error = nil, want error for root file")
	} else if !strings.Contains(err.Error(), rootFile) {
		t.Errorf("Save() error = %q, want it to mention %q", err, rootFile)
	}
	if err := s.EnsureEvidence(id); err == nil {
		t.Errorf("EnsureEvidence() error = nil, want error for root file")
	}
	if err := s.AppendLog(id, []byte("x")); err == nil {
		t.Errorf("AppendLog() error = nil, want error for root file")
	}
	if err := s.Delete(id); err == nil {
		t.Errorf("Delete() error = nil, want error for root file")
	}

	callbackCalled := false
	if err := s.WithLock(func() error {
		callbackCalled = true
		return nil
	}); err == nil {
		t.Errorf("WithLock() error = nil, want error for root file")
	}
	if callbackCalled {
		t.Errorf("WithLock() called callback despite lock setup failure")
	}
}

func TestEnsureErrorsWhenStatePathIsFile(t *testing.T) {
	root := t.TempDir()
	statePath := filepath.Join(root, "state")
	if err := os.WriteFile(statePath, []byte("not a directory"), 0o644); err != nil {
		t.Fatalf("write state file error = %v", err)
	}
	s := NewStore(root)
	if err := s.Ensure(); err == nil {
		t.Errorf("Ensure() error = nil, want error when state path is a file")
	}
	id := mustID(t)
	if err := s.Save(newTestTask(t, s, id, time.Now().UTC())); err == nil {
		t.Errorf("Save() error = nil, want error when state path is a file")
	}
}
