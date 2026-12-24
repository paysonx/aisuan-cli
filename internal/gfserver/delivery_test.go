package gfserver

import (
	"context"
	"strings"
	"testing"
	"time"

	"aisuan/internal/server"
)

func TestRunStepRejectsDuplicateActiveKind(t *testing.T) {
	fixed := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	admin := loginAs(t, base, "admin", "admin123")
	prepareRemoteNode(t, base, "m1")
	s.dialer = &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
		return &fakeSSHConn{exec: func(ctx context.Context, cmd string) (server.SSHExec, error) {
			return server.SSHExec{ExitCode: 0, Stdout: `{"ok":true}`}, nil
		}}, nil
	}}

	// 预置一条 running 的 collect 任务。
	activeTask, err := s.store.CreateTask(server.Task{MachineID: "m1", Kind: "collect", Status: server.TaskRunning})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	// 同机器同 kind → 409，且不创建新任务。
	status, body := doAs(t, "POST", base+"/api/v1/nodes/m1/steps/collect/run", admin, nil)
	if status != 409 || !strings.Contains(string(body), "该节点已有进行中的同类型任务") {
		t.Fatalf("同机同 kind 应 409，得到 %d %s", status, body)
	}
	tasks, err := s.store.ListTasks("m1", 50)
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(tasks) != 1 || tasks[0].ID != activeTask.ID {
		t.Fatalf("409 不应创建新任务: %+v", tasks)
	}

	// 同机器不同 kind → 允许（不返回 409）。
	status, body = doAs(t, "POST", base+"/api/v1/nodes/m1/steps/precheck/run", admin, nil)
	if status != 200 {
		t.Fatalf("不同 kind 不应被阻塞，得到 %d %s", status, body)
	}
	precheckTask := decodeBody[struct {
		Task server.Task `json:"task"`
	}](t, body).Task
	if got := waitTaskTerminal(t, base, admin, precheckTask.ID, 3*time.Second); got.Status != server.TaskSuccess {
		t.Fatalf("precheck 任务应成功，得到 %+v", got)
	}

	// 已结束的同 kind 任务不阻塞合法重试。
	activeTask.Status = server.TaskSuccess
	if err := s.store.UpdateTask(activeTask); err != nil {
		t.Fatalf("UpdateTask: %v", err)
	}
	status, body = doAs(t, "POST", base+"/api/v1/nodes/m1/steps/collect/run", admin, nil)
	if status != 200 {
		t.Fatalf("已结束任务不应阻塞重试，得到 %d %s", status, body)
	}
	collectTask := decodeBody[struct {
		Task server.Task `json:"task"`
	}](t, body).Task
	if got := waitTaskTerminal(t, base, admin, collectTask.ID, 3*time.Second); got.Status != server.TaskSuccess {
		t.Fatalf("collect 重试任务应成功，得到 %+v", got)
	}

	// pending 的同 kind 任务同样阻塞。
	if _, err := s.store.CreateTask(server.Task{MachineID: "m1", Kind: "second-collect", Status: server.TaskPending}); err != nil {
		t.Fatalf("CreateTask pending: %v", err)
	}
	status, body = doAs(t, "POST", base+"/api/v1/nodes/m1/steps/second-collect/run", admin, nil)
	if status != 409 {
		t.Fatalf("pending 同 kind 应 409，得到 %d %s", status, body)
	}
}
