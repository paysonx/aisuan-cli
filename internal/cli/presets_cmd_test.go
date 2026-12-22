package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
)

func runWithInput(t *testing.T, rt *runtime, input string, args ...string) (int, string) {
	t.Helper()
	var buf bytes.Buffer
	code := executeWithRuntime(args, &buf, strings.NewReader(input), rt)
	return code, buf.String()
}

func TestPresetsListShowsBuiltinDefault(t *testing.T) {
	rt := testRuntime(t)
	code, out := runWithRuntime(rt, "presets", "list")
	if code != contract.ExitOK {
		t.Fatalf("presets list exit = %d, want 0; out=%s", code, out)
	}
	for _, want := range []string{"gpu-burn-30m", "默认", "gpuburn", "1800", "总时长"} {
		if !strings.Contains(out, want) {
			t.Errorf("presets list 输出缺少 %q:\n%s", want, out)
		}
	}
}

func TestPresetsAddJSONListRemove(t *testing.T) {
	rt := testRuntime(t)
	payload := `{"name":"quick","tools":[{"name":"gpuburn","duration":300,"args":["-d"]}]}`
	code, out := runWithRuntime(rt, "presets", "add", payload)
	if code != contract.ExitOK {
		t.Fatalf("presets add exit = %d, want 0; out=%s", code, out)
	}
	if !strings.Contains(out, "quick") {
		t.Errorf("presets add 输出应包含预设名:\n%s", out)
	}
	path := filepath.Join(rt.Store.Root(), "state", "stress-presets.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("用户预设文件未写入 %s: %v", path, err)
	}
	var saved []contract.StressProfile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatalf("用户预设文件非法 JSON: %v\n%s", err, data)
	}
	if len(saved) != 1 || saved[0].Name != "quick" || len(saved[0].Tools) != 1 {
		t.Fatalf("保存的预设 = %+v", saved)
	}
	if saved[0].Tools[0].Duration != 300 || len(saved[0].Tools[0].Args) != 1 || saved[0].Tools[0].Args[0] != "-d" {
		t.Errorf("工具参数未保留: %+v", saved[0].Tools[0])
	}

	code, out = runWithRuntime(rt, "presets", "list")
	if code != contract.ExitOK || !strings.Contains(out, "quick") || !strings.Contains(out, "用户") || !strings.Contains(out, "-d") {
		t.Errorf("presets list 未显示用户预设: code=%d\n%s", code, out)
	}

	// 重名（含内置默认与用户预设）拒绝。
	for _, dup := range []string{`{"name":"quick","tools":[{"name":"gpuburn","duration":60}]}`, `{"name":"gpu-burn-30m","tools":[{"name":"gpuburn","duration":60}]}`} {
		code, out = runWithRuntime(rt, "presets", "add", dup)
		if code != contract.ExitError {
			t.Errorf("重复预设添加应失败: code=%d out=%s", code, out)
		}
	}
	// 非法：无工具 / 未知工具 / 负时长 / 空名。
	for _, bad := range []string{
		`{"name":"empty","tools":[]}`,
		`{"name":"badtool","tools":[{"name":"nope","duration":60}]}`,
		`{"name":"neg","tools":[{"name":"gpuburn","duration":-1}]}`,
		`{"name":"","tools":[{"name":"gpuburn","duration":60}]}`,
		`not-json`,
	} {
		code, _ = runWithRuntime(rt, "presets", "add", bad)
		if code != contract.ExitError {
			t.Errorf("非法预设应拒绝: %s (code=%d)", bad, code)
		}
	}

	code, out = runWithRuntime(rt, "presets", "remove", "quick")
	if code != contract.ExitOK {
		t.Fatalf("presets remove exit = %d; out=%s", code, out)
	}
	code, out = runWithRuntime(rt, "presets", "list")
	if code != contract.ExitOK || strings.Contains(out, "quick") {
		t.Errorf("remove 后 list 仍包含 quick: code=%d\n%s", code, out)
	}
	// 内置预设不可删除，未知预设报错。
	for _, name := range []string{"gpu-burn-30m", "ghost"} {
		code, _ = runWithRuntime(rt, "presets", "remove", name)
		if code != contract.ExitError {
			t.Errorf("remove %q 应失败，code=%d", name, code)
		}
	}
	// 缺少名称时拒绝。
	code, _ = runWithRuntime(rt, "presets", "remove")
	if code != contract.ExitError {
		t.Errorf("remove 无参数应失败，code=%d", code)
	}
}

func TestPresetsAddJSONArrayAndFileLoop(t *testing.T) {
	rt := testRuntime(t)
	arr := `[{"name":"p-one","tools":[{"name":"gpuburn","duration":120}]},{"name":"p-two","tools":[{"name":"gpuburn","duration":60},{"name":"dcgm","duration":1}]}]`
	code, out := runWithRuntime(rt, "presets", "add", arr)
	if code != contract.ExitOK {
		t.Fatalf("presets add array exit = %d; out=%s", code, out)
	}
	path := filepath.Join(rt.Store.Root(), "state", "stress-presets.json")
	data, _ := os.ReadFile(path)
	var saved []contract.StressProfile
	if err := json.Unmarshal(data, &saved); err != nil || len(saved) != 2 {
		t.Fatalf("数组添加后保存 = %+v (err=%v)", saved, err)
	}
	// 损坏的用户预设文件应报错而非静默覆盖。
	if err := os.WriteFile(path, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out = runWithRuntime(rt, "presets", "list")
	if code != contract.ExitError {
		t.Errorf("损坏的预设文件应报错: code=%d out=%s", code, out)
	}
	code, out = runWithRuntime(rt, "presets", "add", `{"name":"x","tools":[{"name":"gpuburn","duration":1}]}`)
	if code != contract.ExitError {
		t.Errorf("损坏文件时 add 应报错: code=%d out=%s", code, out)
	}
}

func TestPresetsAddInteractive(t *testing.T) {
	rt := testRuntime(t)
	input := "my-preset\nd\n1\n600\n\n"
	code, out := runWithInput(t, rt, input, "presets", "add")
	if code != contract.ExitOK {
		t.Fatalf("交互式 presets add exit = %d; out=%s", code, out)
	}
	user, err := loadUserPresets(rt.Store.Root())
	if err != nil {
		t.Fatal(err)
	}
	if len(user) != 1 || user[0].Name != "my-preset" || len(user[0].Tools) != 1 || user[0].Tools[0].Name != "gpuburn" || user[0].Tools[0].Duration != 600 {
		t.Fatalf("交互式添加结果 = %+v", user)
	}
	for _, want := range []string{"预设名称", "当前组合", "600"} {
		if !strings.Contains(out, want) {
			t.Errorf("交互式 add 输出缺少 %q:\n%s", want, out)
		}
	}
}

func TestInteractAddPresetRejectsEmptyNameAndBadEdits(t *testing.T) {
	cases := []struct {
		name  string
		input string
	}{
		{"空名", "\n\n"},
		{"无工具", "x\nr\n1\n\n"},
		{"未知操作", "x\nq\n\n"},
		{"非法时长", "x\nd\n1\n0\n\n"},
		{"非法工具序号", "x\na\n9\n\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if _, err := interactAddPreset(strings.NewReader(tc.input), &out, nil); err == nil {
				t.Errorf("期望失败，实际成功；输出:\n%s", out.String())
			}
		})
	}
	// 输入提前结束。
	var out bytes.Buffer
	if _, err := interactAddPreset(strings.NewReader(""), &out, nil); err == nil {
		t.Error("空输入应报错")
	}
}

func TestPresetsAddRejectsDataAndPositionalTogether(t *testing.T) {
	rt := testRuntime(t)
	code, _ := runWithRuntime(rt, "presets", "add", "--data", `{"name":"a","tools":[{"name":"gpuburn","duration":1}]}`, `{"name":"b","tools":[{"name":"gpuburn","duration":1}]}`)
	if code != contract.ExitError {
		t.Errorf("--data 与位置 JSON 同时提供应失败，code=%d", code)
	}
	code, _ = runWithRuntime(rt, "presets", "add", "--data", `{"name":"a","tools":[{"name":"gpuburn","duration":1}]}`)
	if code != contract.ExitOK {
		t.Errorf("--data JSON 应成功，code=%d", code)
	}
}

func TestStressPresetPlanRoundTrip(t *testing.T) {
	run := t.TempDir()
	plan := delivery.StressPlan{
		SchemaVersion: "1.0",
		Profile:       contract.DefaultStressProfile(),
		TempGuard:     contract.DefaultTempGuard(),
		RunDir:        run,
		CreatedAt:     "2026-12-22T12:00:00Z",
	}
	if err := delivery.WriteStressPlan(run, plan); err != nil {
		t.Fatal(err)
	}
	got, err := delivery.ReadStressPlan(delivery.StressPlanPath(run))
	if err != nil {
		t.Fatal(err)
	}
	if got.Profile.Name != plan.Profile.Name || len(got.Profile.Tools) != 1 || got.TempGuard != plan.TempGuard || got.RunDir != run {
		t.Errorf("stress-plan 往返不一致: %+v", got)
	}
}
