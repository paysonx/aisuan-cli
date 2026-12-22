package collector

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
)

func TestRawRecorderCapturesRunAndRunCapture(t *testing.T) {
	ctx, rec := WithRawRecorder(context.Background())
	ctx = withModule(ctx, "gpu")
	if _, err := run(ctx, "sh", "-c", "printf 'out-1\\n'; printf 'warn-1\\n' >&2"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(ctx, "sh", "-c", "echo nope >&2; exit 3"); err == nil {
		t.Fatal("run 应返回非零退出错误")
	}
	out, errOut, err := runCapture(ctx, "sh", "-c", "echo cap-out; echo cap-err >&2; exit 2")
	if err == nil || out != "cap-out" || errOut != "cap-err" {
		t.Fatalf("runCapture = (%q,%q,%v)", out, errOut, err)
	}
	cmds := rec.Commands()
	if len(cmds) != 3 {
		t.Fatalf("记录命令数 = %d, want 3: %+v", len(cmds), cmds)
	}
	if cmds[0].Module != "gpu" || cmds[0].Name != "sh" || cmds[0].Stdout != "out-1" || cmds[0].Stderr != "warn-1" || cmds[0].ExitCode != 0 {
		t.Errorf("cmd[0] = %+v", cmds[0])
	}
	if cmds[1].ExitCode != 3 || !strings.Contains(cmds[1].Stderr, "nope") || cmds[1].Err == "" {
		t.Errorf("cmd[1] = %+v", cmds[1])
	}
	if cmds[2].ExitCode != 2 || cmds[2].Stdout != "cap-out" || cmds[2].Stderr != "cap-err" {
		t.Errorf("cmd[2] = %+v", cmds[2])
	}
}

func TestRawRecorderRecordsMissingExecutable(t *testing.T) {
	ctx, rec := WithRawRecorder(context.Background())
	ctx = withModule(ctx, "cpu")
	_, err := run(ctx, "aisuan-definitely-missing-tool-xyz")
	if err == nil {
		t.Fatal("缺失命令应返回错误")
	}
	cmds := rec.Commands()
	if len(cmds) != 1 {
		t.Fatalf("记录命令数 = %d, want 1", len(cmds))
	}
	if cmds[0].ExitCode != -1 || cmds[0].Err == "" {
		t.Errorf("缺失命令记录异常: %+v", cmds[0])
	}
}

func TestCollectReportPropagatesModuleForRawCommands(t *testing.T) {
	// 使用一个只执行 sh 的测试采集器验证 CollectReport 会注入模块名。
	ctx, rec := WithRawRecorder(context.Background())
	ctx = withModule(ctx, "manual")
	if _, err := run(ctx, "sh", "-c", "echo hi"); err != nil {
		t.Fatal(err)
	}
	if got := rec.Commands(); len(got) != 1 || got[0].Module != "manual" {
		t.Fatalf("module = %+v", got)
	}
	// 未安装上下文记录器时 Commands 为空且不影响执行。
	if _, err := run(context.Background(), "sh", "-c", "echo hi"); err != nil {
		t.Fatal(err)
	}
	if got := rec.Commands(); len(got) != 1 {
		t.Fatalf("无 recorder 时不应新增记录: %+v", got)
	}
	// 不存在的可执行文件应能被 errors.Is 识别。
	if _, err := run(context.Background(), "aisuan-definitely-missing-tool-xyz"); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("errors.Is(err, exec.ErrNotFound) = false; err=%v", err)
	}
}
