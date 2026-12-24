package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"aisuan/internal/contract"
	"aisuan/internal/task"
)

// runStd 通过标准的 stdout/stderr 分离入口执行命令，验证 CLI 契约。
func runStd(t *testing.T, rt *runtime, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var outBuf, errBuf bytes.Buffer
	root := newRootCmdWithRuntime(&outBuf, strings.NewReader(""), rt)
	code = RunCommandWithIO(root, args, &outBuf, &errBuf)
	return code, outBuf.String(), errBuf.String()
}

func assertJSONObject(t *testing.T, label, s string) map[string]any {
	t.Helper()
	got := assertJSONValue(t, label, s)
	if _, ok := got["schema_version"]; !ok {
		t.Errorf("%s: JSON 缺少 schema_version 字段:\n%s", label, s)
	}
	return got
}

func assertJSONValue(t *testing.T, label, s string) map[string]any {
	t.Helper()
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		t.Fatalf("%s: stdout 为空，期望 JSON", label)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(trimmed), &got); err != nil {
		t.Fatalf("%s: stdout 不是合法 JSON 对象: %v\n%s", label, err, s)
	}
	return got
}

func TestStandardTwelveCommandsHelpHaveExamplesAndJSON(t *testing.T) {
	rt := testRuntime(t)
	root := newRootCmdWithRuntime(&bytes.Buffer{}, strings.NewReader(""), rt)
	wantTop := []string{"check-tools", "precheck", "collect", "presets", "stress-prep", "gpu", "task", "flow", "second-collect", "review", "report", "agent"}
	for _, name := range wantTop {
		if c, _, err := root.Find([]string{name}); err != nil || c == nil || c.Name() != name {
			t.Errorf("缺少顶层命令 %q: %v", name, err)
		}
	}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if sub.Hidden {
				continue
			}
			if strings.TrimSpace(sub.Example) == "" {
				t.Errorf("命令 %q 缺少 Example", sub.CommandPath())
			}
			if strings.TrimSpace(sub.Long) == "" {
				t.Errorf("命令 %q 缺少 Long 说明", sub.CommandPath())
			}
			if f := sub.InheritedFlags().Lookup("json"); f == nil {
				t.Errorf("命令 %q 无法继承 --json", sub.CommandPath())
			}
			if f := sub.InheritedFlags().Lookup("machine-id"); f == nil {
				t.Errorf("命令 %q 无法继承 --machine-id", sub.CommandPath())
			}
			walk(sub)
		}
	}
	walk(root)
}

func TestStandardErrorsGoToStderrAndExitCode(t *testing.T) {
	rt := testRuntime(t)
	code, stdout, stderr := runStd(t, rt, "--cpu", "--memory")
	if code != contract.ExitError {
		t.Errorf("exit = %d, want %d", code, contract.ExitError)
	}
	if strings.TrimSpace(stdout) != "" {
		t.Errorf("错误场景 stdout 应为空，实际: %q", stdout)
	}
	if !strings.Contains(stderr, "互斥") {
		t.Errorf("stderr 应包含中文错误信息，实际: %q", stderr)
	}
}

func TestStandardJSONOutputsForAllCommands(t *testing.T) {
	rt := testRuntime(t)
	rt.AgentTransport = agentTransportFunc(func(ctx context.Context, endpoint string, rep contract.NodeReport) error { return nil })

	// collect --mock 落盘 collect-1 与 Z2 状态，供后续 second-collect/report 校验。
	code, out, errOut := runStd(t, rt, "collect", "--mock", "--json", "--machine-id", "node-07")
	if code != contract.ExitOK {
		t.Fatalf("collect --mock --json exit = %d, stderr=%s", code, errOut)
	}
	got := assertJSONObject(t, "collect", out)
	if got["mode"] != "mock" {
		t.Errorf("collect mode = %v, want mock", got["mode"])
	}
	if errOut != "" {
		t.Errorf("collect 成功时 stderr 应为空，实际: %q", errOut)
	}

	// check-tools / precheck：允许 0 或 2（本机工具齐全程度不同），但必须输出合法 JSON。
	for _, argv := range [][]string{
		{"check-tools", "--json", "--machine-id", "node-07"},
		{"precheck", "--json", "--machine-id", "node-07"},
		{"presets", "list", "--json"},
		{"presets", "add", `{"name":"quick","tools":[{"name":"gpuburn","duration":60}]}`, "--json"},
		{"stress-prep", "--mock", "--json", "--preset", "gpu-burn-30m", "--machine-id", "node-07"},
		{"gpu", "info", "--mock", "--json", "--machine-id", "node-07"},
		{"task", "list", "--json", "--machine-id", "node-07"},
		{"flow", "status", "--json", "--machine-id", "node-07"},
		{"review", "--verdict", "pass", "--reason", "测试通过", "--json", "--machine-id", "node-07"},
		{"agent", "--print-unit", "--json", "--server", "http://127.0.0.1:8080"},
		{"agent", "--once", "--json", "--server", "http://127.0.0.1:8080"},
	} {
		code, out, errOut := runStd(t, rt, argv...)
		if code != contract.ExitOK && code != contract.ExitPartial {
			t.Errorf("%v exit = %d, want 0 或 2; stdout=%q stderr=%q", argv, code, out, errOut)
			continue
		}
		assertJSONObject(t, strings.Join(argv, " "), out)
	}

	// second-collect --json（mock 数据会返回 2-partial，但必须输出合法 JSON）。
	code, out, errOut = runStd(t, rt, "second-collect", "--json", "--machine-id", "node-07")
	if code != contract.ExitOK && code != contract.ExitPartial {
		t.Fatalf("second-collect --json exit = %d stderr=%s", code, errOut)
	}
	got = assertJSONObject(t, "second-collect", out)
	if _, ok := got["rows"]; !ok {
		t.Errorf("second-collect JSON 缺少 rows: %s", out)
	}

	// report --json 遇到 mock 数据必须拒绝（exit 1，错误写 stderr，stdout 为空）。
	code, out, errOut = runStd(t, rt, "report", "--json", "--machine-id", "node-07")
	if code != contract.ExitError {
		t.Errorf("report mock exit = %d, want 1", code)
	}
	if strings.TrimSpace(out) != "" {
		t.Errorf("report mock stdout 应为空: %q", out)
	}
	if !strings.Contains(errOut, "拒绝生成正式报告") {
		t.Errorf("report mock stderr 缺少拒绝说明: %q", errOut)
	}

	// agent --once 失败时仍输出 JSON 事件且退出码为 1。
	rt.AgentTransport = agentTransportFunc(func(ctx context.Context, endpoint string, rep contract.NodeReport) error {
		return context.DeadlineExceeded
	})
	code, out, errOut = runStd(t, rt, "agent", "--once", "--json", "--server", "http://127.0.0.1:8080")
	if code != contract.ExitError {
		t.Errorf("agent --once 失败 exit = %d, want 1", code)
	}
	ev := assertJSONObject(t, "agent --once 失败事件", out)
	if ok, _ := ev["ok"].(bool); ok {
		t.Errorf("agent --once 失败事件 ok 应为 false: %s", out)
	}
}

func TestStandardOutputFlagAndVerboseStderr(t *testing.T) {
	rt := testRuntime(t)
	target := filepath.Join(t.TempDir(), "collect-out.json")
	code, stdout, stderr := runStd(t, rt, "collect", "--mock", "--json", "--output", target, "--verbose")
	if code != contract.ExitOK {
		t.Fatalf("collect --output exit = %d, stderr=%s", code, stderr)
	}
	assertJSONObject(t, "collect stdout", stdout)
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("读取 --output 文件失败: %v", err)
	}
	if string(data) != stdout {
		t.Errorf("--output 文件内容应与 stdout 一致")
	}
	if !strings.Contains(stderr, "耗时:") {
		t.Errorf("--verbose 应在 stderr 输出耗时诊断，实际: %q", stderr)
	}
	if strings.Contains(stdout, "[verbose]") {
		t.Errorf("--verbose 诊断不应污染 stdout")
	}
}

func TestStandardMachineIDFlagAndValidation(t *testing.T) {
	rt := testRuntime(t)
	code, out, errOut := runStd(t, rt, "flow", "status", "--json", "--machine-id", "node-07")
	if code != contract.ExitOK {
		t.Fatalf("flow status --machine-id exit = %d stderr=%s", code, errOut)
	}
	got := assertJSONObject(t, "flow status", out)
	if got["machine_id"] != "node-07" {
		t.Errorf("machine_id = %v, want node-07", got["machine_id"])
	}
	if got["machine_id_source"] != "flag:--machine-id" {
		t.Errorf("machine_id_source = %v, want flag:--machine-id", got["machine_id_source"])
	}

	code, out, errOut = runStd(t, rt, "flow", "status", "--json", "--machine-id", "   ")
	if code != contract.ExitError {
		t.Errorf("空白 --machine-id exit = %d, want 1", code)
	}
	if strings.TrimSpace(out) != "" {
		t.Errorf("空白 --machine-id stdout 应为空: %q", out)
	}
	if !strings.Contains(errOut, "--machine-id") {
		t.Errorf("空白 --machine-id stderr 应说明原因: %q", errOut)
	}
}

func TestStandardTaskCommandsJSON(t *testing.T) {
	systemd := newCLIFakeSystemd()
	rt := testRuntime(t, withTestSystemd(systemd))
	tsk := seedStoredTask(t, rt.Store, task.Task{
		Status: contract.TaskRunning,
	})
	systemd.setTaskActive(tsk.ID, true)
	code, out, errOut := runStd(t, rt, "task", "show", tsk.ID, "--json")
	if code != contract.ExitOK {
		t.Fatalf("task show exit = %d stderr=%s", code, errOut)
	}
	got := assertJSONValue(t, "task show", out)
	if got["id"] != tsk.ID {
		t.Errorf("task show id = %v, want %s", got["id"], tsk.ID)
	}
	code, out, _ = runStd(t, rt, "task", "logs", tsk.ID, "--json")
	if code != contract.ExitOK {
		t.Fatalf("task logs exit = %d", code)
	}
	var logs struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &logs); err != nil {
		t.Errorf("task logs --json 应为 {\"content\":...}: %v\n%s", err, out)
	}
	code, out, errOut = runStd(t, rt, "task", "cancel", tsk.ID, "--json")
	if code != contract.ExitOK {
		t.Fatalf("task cancel exit = %d stderr=%s", code, errOut)
	}
	assertJSONValue(t, "task cancel", out)
}
