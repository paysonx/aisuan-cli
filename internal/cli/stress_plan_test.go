package cli

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/flow"
	"aisuan/internal/task"
)

func TestPlanToolParams(t *testing.T) {
	ids := []int{0, 1}
	so := &stressOpts{timeout: 30}
	cases := []struct {
		name    string
		tool    contract.StressTool
		want    task.Params
		wantErr string
	}{
		{
			name: "gpuburn_duration_only",
			tool: contract.StressTool{Name: "gpuburn", Duration: 600},
			want: task.Params{"gpu_ids": ids, "timeout_min": 30, "duration_sec": 600, "doubles": false, "tensor_cores": false},
		},
		{
			name: "gpuburn_args_flags",
			tool: contract.StressTool{Name: "gpuburn", Args: []string{"-d", "--tc"}},
			want: task.Params{"gpu_ids": ids, "timeout_min": 30, "doubles": true, "tensor_cores": true},
		},
		{
			name:    "gpuburn_unknown_arg",
			tool:    contract.StressTool{Name: "gpuburn", Args: []string{"-i", "0"}},
			wantErr: "不支持的计划附加参数",
		},
		{
			name: "dcgm_default_level",
			tool: contract.StressTool{Name: "dcgm", Duration: 120},
			want: task.Params{"gpu_ids": ids, "timeout_min": 30, "level": 4},
		},
		{
			name: "dcgm_level_arg",
			tool: contract.StressTool{Name: "dcgm", Args: []string{"2"}},
			want: task.Params{"gpu_ids": ids, "timeout_min": 30, "level": 2},
		},
		{
			name:    "dcgm_level_invalid",
			tool:    contract.StressTool{Name: "dcgm", Args: []string{"5"}},
			wantErr: "诊断级别必须为 1-4",
		},
		{
			name:    "dcgm_too_many_args",
			tool:    contract.StressTool{Name: "dcgm", Args: []string{"1", "2"}},
			wantErr: "最多接受 1 个",
		},
		{
			name: "nvbandwidth_no_args",
			tool: contract.StressTool{Name: "nvbandwidth", Duration: 300},
			want: task.Params{"gpu_ids": ids, "timeout_min": 30},
		},
		{
			name:    "nvbandwidth_rejects_args",
			tool:    contract.StressTool{Name: "nvbandwidth", Args: []string{"-d"}},
			wantErr: "不支持计划附加参数",
		},
		{
			name: "fieldiag_no_args",
			tool: contract.StressTool{Name: "fieldiag"},
			want: task.Params{"gpu_ids": ids, "timeout_min": 30},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := planToolParams(tc.tool, so, ids)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want contains %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("planToolParams error = %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("params = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestResolveStressPlanPath(t *testing.T) {
	rt := testRuntime(t)
	opts := &rootOpts{machineID: "node-x"}
	so := &stressOpts{}

	if _, err := resolveStressPlanPath(rt, opts, so); err == nil || !strings.Contains(err.Error(), "未找到可用的交付运行目录") {
		t.Fatalf("无 run 时 error = %v, want 未找到可用的交付运行目录", err)
	}

	run, err := delivery.NewRunDir(rt.Store.Root(), "node-x")
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	plan := delivery.StressPlan{
		SchemaVersion: "1.0",
		Profile:       contract.DefaultStressProfile(),
		TempGuard:     contract.DefaultTempGuard(),
		RunDir:        run,
	}
	if err := delivery.WriteStressPlan(run, plan); err != nil {
		t.Fatalf("WriteStressPlan error = %v", err)
	}

	got, err := resolveStressPlanPath(rt, opts, so)
	if err != nil {
		t.Fatalf("默认解析 error = %v", err)
	}
	if got != delivery.StressPlanPath(run) {
		t.Errorf("默认计划路径 = %q, want %q", got, delivery.StressPlanPath(run))
	}

	so.plan = "latest"
	got, err = resolveStressPlanPath(rt, opts, so)
	if err != nil || got != delivery.StressPlanPath(run) {
		t.Errorf("latest 解析 = %q, %v", got, err)
	}

	so.plan = run
	got, err = resolveStressPlanPath(rt, opts, so)
	if err != nil || got != delivery.StressPlanPath(run) {
		t.Errorf("目录解析 = %q, %v", got, err)
	}

	so.plan = delivery.StressPlanPath(run)
	got, err = resolveStressPlanPath(rt, opts, so)
	if err != nil || got != delivery.StressPlanPath(run) {
		t.Errorf("显式文件解析 = %q, %v", got, err)
	}

	so.plan = filepath.Join(run, "missing-plan.json")
	if _, err := resolveStressPlanPath(rt, opts, so); err == nil || !strings.Contains(err.Error(), "读取压测计划失败") {
		t.Errorf("缺失计划文件 error = %v, want 读取压测计划失败", err)
	}
}

func TestNormalizeStressPlanArgs(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"bare_plan", []string{"gpu", "stress", "--plan"}, []string{"gpu", "stress", "--plan=latest"}},
		{"plan_before_flag", []string{"gpu", "stress", "--plan", "--detach"}, []string{"gpu", "stress", "--plan=latest", "--detach"}},
		{"plan_with_path", []string{"gpu", "stress", "--plan", "/tmp/p.json"}, []string{"gpu", "stress", "--plan", "/tmp/p.json"}},
		{"plan_equals", []string{"gpu", "stress", "--plan=/tmp/p.json"}, []string{"gpu", "stress", "--plan=/tmp/p.json"}},
		{"plan_then_tool", []string{"gpu", "stress", "--plan", "gpuburn", "60"}, []string{"gpu", "stress", "--plan=latest", "gpuburn", "60"}},
		{"other_commands_untouched", []string{"collect", "--plan"}, []string{"collect", "--plan"}},
		{"after_double_dash_untouched", []string{"gpu", "stress", "--plan", "--", "--plan"}, []string{"gpu", "stress", "--plan=latest", "--", "--plan"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizeStressPlanArgs(tc.in)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("normalize = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func waitForNewRunningTask(t *testing.T, rt *runtime, seen map[string]bool) *task.Task {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		tasks := listStressTasks(t, rt)
		for _, tk := range tasks {
			if !seen[tk.ID] && tk.Status == contract.TaskRunning {
				return tk
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待新任务启动超时，seen=%v", seen)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func appendTaskLog(t *testing.T, rt *runtime, id, text string) {
	t.Helper()
	f, err := os.OpenFile(rt.Store.LogPath(id), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("打开任务日志: %v", err)
	}
	if _, err := f.WriteString(text); err != nil {
		t.Fatalf("写入任务日志: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("关闭任务日志: %v", err)
	}
}

func stressPhase(t *testing.T, root, machineID string) contract.PhaseRecord {
	t.Helper()
	state, err := flow.LoadState(root, machineID)
	if err != nil {
		t.Fatalf("LoadState error = %v", err)
	}
	p, ok := state.Phases[contract.PhaseStress]
	if !ok {
		t.Fatalf("未找到 Z4 压测分区: %+v", state.Phases)
	}
	return p
}

func TestStressPlanRunSequentialWithMonitor(t *testing.T) {
	var mu sync.Mutex
	dmesgCalls := 0
	runFn := func(ctx context.Context, command []string) (string, int, error) {
		joined := strings.Join(command, " ")
		switch {
		case strings.Contains(joined, "temperature.gpu,power.draw"):
			return "40.5, 120.0\n41.0, 130.0\n", 0, nil
		case len(command) > 0 && command[0] == "dmesg":
			mu.Lock()
			dmesgCalls++
			mu.Unlock()
			return "[ 1.0] NVRM: Xid (PCI:0000:01:00): 79, pid=42, name=gpu_burn\n[ 1.1] unrelated line\n", 0, nil
		default:
			return fakeNvidiaSmi([]string{"9.0"}, []string{"0", "1"})(ctx, command)
		}
	}
	cfg, tools := stressConfigFor(t, "nvidia-smi", "gpu_burn", "nvbandwidth")
	rt := testRuntime(t, withStressRun(runFn))
	run, err := delivery.NewRunDir(rt.Store.Root(), "node-plan")
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	plan := delivery.StressPlan{
		SchemaVersion: "1.0",
		Profile: contract.StressProfile{
			Name: "plan-test",
			Tools: []contract.StressTool{
				{Name: "gpuburn", Duration: 60, Args: []string{"-d"}},
				{Name: "nvbandwidth", Duration: 300},
			},
		},
		TempGuard: contract.TempGuard{MaxCelsius: 85, SampleSec: 2},
		RunDir:    run,
	}
	if err := delivery.WriteStressPlan(run, plan); err != nil {
		t.Fatalf("WriteStressPlan error = %v", err)
	}

	done := make(chan stressResult, 1)
	go func() {
		code, out := runWithRuntime(rt, "--config", cfg, "--machine-id", "node-plan", "gpu", "stress", "--plan")
		done <- stressResult{code: code, out: out}
	}()

	seen := map[string]bool{}
	first := waitForNewRunningTask(t, rt, seen)
	seen[first.ID] = true
	if first.Type != "gpuburn" {
		t.Errorf("第一个任务 type = %q, want gpuburn", first.Type)
	}
	assertStressCommand(t, first.Command, []string{tools["gpu_burn"], "-d", "60"})
	assertStressParam(t, first.Params, "duration_sec", "60")
	assertStressParam(t, first.Params, "doubles", "true")
	assertStressParam(t, first.Params, "tensor_cores", "false")
	assertStressParam(t, first.Params, "gpu_ids", "[]")
	assertStressParam(t, first.Params, "timeout_min", "0")
	appendTaskLog(t, rt, first.ID, "gpuburn: 100% pass\n")
	if err := finishStoredTask(rt.Store, first.ID, contract.TaskCompleted, 0); err != nil {
		t.Fatalf("结束第一个任务: %v", err)
	}

	second := waitForNewRunningTask(t, rt, seen)
	seen[second.ID] = true
	if second.Type != "nvbandwidth" {
		t.Errorf("第二个任务 type = %q, want nvbandwidth", second.Type)
	}
	if len(second.Command) == 0 || second.Command[0] != tools["nvbandwidth"] {
		t.Errorf("第二个任务 command = %v, want 以 %q 开头", second.Command, tools["nvbandwidth"])
	}
	if _, ok := second.Params["duration_sec"]; ok {
		t.Errorf("nvbandwidth 参数不应包含 duration_sec: %v", second.Params)
	}
	appendTaskLog(t, rt, second.ID, "nvbandwidth: done\n")
	if err := finishStoredTask(rt.Store, second.ID, contract.TaskCompleted, 0); err != nil {
		t.Fatalf("结束第二个任务: %v", err)
	}

	var res stressResult
	select {
	case res = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("计划模式未在任务结束后退出")
	}
	if res.code != contract.ExitOK {
		t.Fatalf("exit = %d, want 0; out=%s", res.code, res.out)
	}
	for _, want := range []string{"计划工具 1/2: gpuburn", "计划工具 2/2: nvbandwidth", first.ID, second.ID} {
		if !strings.Contains(res.out, want) {
			t.Errorf("输出缺少 %q:\n%s", want, res.out)
		}
	}
	taskMap, err := delivery.ReadStressTaskMap(run)
	if err != nil {
		t.Fatalf("读取 stress-tasks.json 失败: %v", err)
	}
	if len(taskMap.Tasks) != 2 ||
		taskMap.Tasks[0].Index != 1 || taskMap.Tasks[0].Tool != "gpuburn" || taskMap.Tasks[0].TaskID != first.ID ||
		taskMap.Tasks[1].Index != 2 || taskMap.Tasks[1].Tool != "nvbandwidth" || taskMap.Tasks[1].TaskID != second.ID {
		t.Errorf("stress-tasks.json 映射 = %+v, want 按计划顺序绑定两次任务", taskMap.Tasks)
	}

	tasks := listStressTasks(t, rt)
	if len(tasks) != 2 {
		t.Fatalf("任务数 = %d, want 2", len(tasks))
	}
	rec := stressPhase(t, rt.Store.Root(), "node-plan")
	if rec.Status != contract.PhaseDone || rec.TaskID != second.ID {
		t.Errorf("Z4 分区 = %+v, want done & TaskID=%s", rec, second.ID)
	}
	entries, err := os.ReadDir(filepath.Join(rt.Store.Root(), "delivery", "node-plan"))
	if err != nil {
		t.Fatalf("读取 delivery 目录: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "001" {
		t.Errorf("delivery/node-plan 条目 = %v, want 仅 001", entries)
	}
	for _, id := range []string{first.ID, second.ID} {
		csvPath := delivery.TempCSVPath(run, id)
		data, err := os.ReadFile(csvPath)
		if err != nil {
			t.Fatalf("读取温度 CSV %s: %v", csvPath, err)
		}
		if !strings.Contains(string(data), "timestamp,gpu,temp_c,power_w") || !strings.Contains(string(data), ",0,40.5,120.0") || !strings.Contains(string(data), ",1,41.0,130.0") {
			t.Errorf("温度 CSV 内容不符 %s:\n%s", csvPath, data)
		}
		xidPath := delivery.XidPath(run, id)
		xdata, err := os.ReadFile(xidPath)
		if err != nil {
			t.Fatalf("读取 Xid 文件 %s: %v", xidPath, err)
		}
		for _, want := range []string{"NVRM Xid 条数: 1", "Xid (PCI:0000:01:00): 79"} {
			if !strings.Contains(string(xdata), want) {
				t.Errorf("Xid 文件 %s 缺少 %q:\n%s", xidPath, want, xdata)
			}
		}
	}
	mu.Lock()
	calls := dmesgCalls
	mu.Unlock()
	if calls != 3 {
		t.Errorf("dmesg 调用次数 = %d, want 3（1 次压测前基线 + 2 次任务后采集）", calls)
	}
	if _, err := os.Stat(delivery.XidBaselinePath(run)); err != nil {
		t.Errorf("缺少压测前 Xid 基线文件: %v", err)
	}
}

func TestStressPlanModeRejectsFlags(t *testing.T) {
	rt := testRuntime(t)
	run, err := delivery.NewRunDir(rt.Store.Root(), "node-reject")
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	plan := delivery.StressPlan{
		SchemaVersion: "1.0",
		Profile:       contract.DefaultStressProfile(),
		TempGuard:     contract.DefaultTempGuard(),
		RunDir:        run,
	}
	if err := delivery.WriteStressPlan(run, plan); err != nil {
		t.Fatalf("WriteStressPlan error = %v", err)
	}

	t.Run("mock", func(t *testing.T) {
		code, out := runWithRuntime(rt, "--mock", "--machine-id", "node-reject", "gpu", "stress", "--plan")
		if code != contract.ExitError || !strings.Contains(out, "mock") {
			t.Fatalf("mock 计划 exit = %d, out=%s", code, out)
		}
		assertNoStressTask(t, rt)
	})
	t.Run("detach", func(t *testing.T) {
		code, out := runWithRuntime(rt, "--machine-id", "node-reject", "gpu", "stress", "--plan", "--detach")
		if code != contract.ExitError || !strings.Contains(out, "不支持 --detach") {
			t.Fatalf("detach 计划 exit = %d, out=%s", code, out)
		}
		assertNoStressTask(t, rt)
	})
	t.Run("json", func(t *testing.T) {
		code, out := runWithRuntime(rt, "--json", "--machine-id", "node-reject", "gpu", "stress", "--plan")
		if code != contract.ExitError || !strings.Contains(out, `"schema_version"`) || !strings.Contains(out, `"all_completed": false`) {
			t.Fatalf("json 计划 exit = %d, out=%s", code, out)
		}
		assertNoStressTask(t, rt)
	})
	t.Run("mixed_tool_subcommand", func(t *testing.T) {
		code, out := runWithRuntime(rt, "--machine-id", "node-reject", "gpu", "stress", "--plan", "gpuburn", "60")
		if code != contract.ExitError || !strings.Contains(out, "不要同时指定工具子命令") {
			t.Fatalf("混用子命令 exit = %d, out=%s", code, out)
		}
		assertNoStressTask(t, rt)
	})
	t.Run("missing_latest_plan", func(t *testing.T) {
		rt2 := testRuntime(t)
		code, out := runWithRuntime(rt2, "gpu", "stress", "--plan")
		if code != contract.ExitError || !strings.Contains(out, "未找到可用的交付运行目录") {
			t.Fatalf("无 run 计划 exit = %d, out=%s", code, out)
		}
		assertNoStressTask(t, rt2)
	})
	t.Run("empty_tools_plan", func(t *testing.T) {
		runEmpty, _ := delivery.NewRunDir(rt.Store.Root(), "node-empty")
		if err := delivery.WriteStressPlan(runEmpty, delivery.StressPlan{SchemaVersion: "1.0", Profile: contract.StressProfile{Name: "empty"}, TempGuard: contract.DefaultTempGuard(), RunDir: runEmpty}); err != nil {
			t.Fatalf("WriteStressPlan error = %v", err)
		}
		code, out := runWithRuntime(rt, "--machine-id", "node-empty", "gpu", "stress", "--plan")
		if code != contract.ExitError || !strings.Contains(out, "不包含任何工具") {
			t.Fatalf("空工具计划 exit = %d, out=%s", code, out)
		}
		assertNoStressTask(t, rt)
	})
}

func TestLegacyGPUStressWritesMonitorAndState(t *testing.T) {
	runFn := func(ctx context.Context, command []string) (string, int, error) {
		joined := strings.Join(command, " ")
		switch {
		case strings.Contains(joined, "temperature.gpu,power.draw"):
			return "42, 150.0\n43, 140.0\n", 0, nil
		case len(command) > 0 && command[0] == "dmesg":
			return "[ 5.0] NVRM: Xid (PCI:0000:0b:00): 31\n", 0, nil
		default:
			return fakeNvidiaSmi([]string{"9.0"}, []string{"0", "1"})(ctx, command)
		}
	}
	rt, cfg, _ := newStressRuntime(t, runFn, "nvidia-smi", "gpu_burn")
	done := make(chan stressResult, 1)
	go func() {
		code, out := runWithRuntime(rt, "--config", cfg, "--machine-id", "node-legacy", "gpu", "stress", "gpuburn", "60")
		done <- stressResult{code: code, out: out}
	}()
	tsk := waitForNewRunningTask(t, rt, map[string]bool{})
	appendTaskLog(t, rt, tsk.ID, "gpuburn: 100% pass\n")
	if err := finishStoredTask(rt.Store, tsk.ID, contract.TaskCompleted, 0); err != nil {
		t.Fatalf("结束任务: %v", err)
	}
	var res stressResult
	select {
	case res = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("gpu stress 未在任务结束后退出")
	}
	if res.code != contract.ExitOK {
		t.Fatalf("exit = %d, want 0; out=%s", res.code, res.out)
	}
	run, err := delivery.LatestRun(rt.Store.Root(), "node-legacy")
	if err != nil {
		t.Fatalf("LatestRun error = %v", err)
	}
	csvData, err := os.ReadFile(delivery.TempCSVPath(run, tsk.ID))
	if err != nil {
		t.Fatalf("读取温度 CSV: %v", err)
	}
	if !strings.Contains(string(csvData), ",0,42,150.0") {
		t.Errorf("温度 CSV 内容不符:\n%s", csvData)
	}
	xidData, err := os.ReadFile(delivery.XidPath(run, tsk.ID))
	if err != nil {
		t.Fatalf("读取 Xid 文件: %v", err)
	}
	if !strings.Contains(string(xidData), "Xid (PCI:0000:0b:00): 31") {
		t.Errorf("Xid 文件内容不符:\n%s", xidData)
	}
	rec := stressPhase(t, rt.Store.Root(), "node-legacy")
	if rec.Status != contract.PhaseDone || rec.TaskID != tsk.ID {
		t.Errorf("Z4 分区 = %+v, want done & TaskID=%s", rec, tsk.ID)
	}
}

// TestMarkStressPhaseDonePersistsWithoutFinalTask 回归：任务中断/失败时 finishStressTask
// 可能返回 nil 任务，但 Z4 分区详情仍须落盘（不能因为 final==nil 而丢失进度）。
func TestMarkStressPhaseDonePersistsWithoutFinalTask(t *testing.T) {
	rt := testRuntime(t)
	opts := &rootOpts{machineID: "node-plan"}
	if err := markStressPhaseDone(rt, opts, "", "计划 X；gpu_burn（已取消）"); err != nil {
		t.Fatalf("markStressPhaseDone error = %v", err)
	}
	state, err := loadDeliveryState(opts, rt)
	if err != nil {
		t.Fatalf("loadDeliveryState error = %v", err)
	}
	rec, ok := state.Phases[contract.PhaseStress]
	if !ok {
		t.Fatal("PhaseStress 未写入")
	}
	if rec.Status != contract.PhaseDone {
		t.Errorf("rec.Status = %q, want done", rec.Status)
	}
	if rec.TaskID != "" {
		t.Errorf("rec.TaskID = %q，中断时任务对象可能为 nil，不应写 ID", rec.TaskID)
	}
	if rec.Detail != "计划 X；gpu_burn（已取消）" {
		t.Errorf("rec.Detail = %q", rec.Detail)
	}
	// 再次调用带上任务 ID：TaskID 应落盘
	if err := markStressPhaseDone(rt, opts, "task-z", "计划 X；gpu_burn（已完成）"); err != nil {
		t.Fatalf("第二次 markStressPhaseDone error = %v", err)
	}
	state, err = loadDeliveryState(opts, rt)
	if err != nil {
		t.Fatal(err)
	}
	if rec := state.Phases[contract.PhaseStress]; rec.TaskID != "task-z" {
		t.Errorf("rec.TaskID = %q, want task-z", rec.TaskID)
	}
}

func TestStressPlanContinuesAfterToolFailureAndReportsFailed(t *testing.T) {
	runFn := func(ctx context.Context, command []string) (string, int, error) {
		joined := strings.Join(command, " ")
		switch {
		case strings.Contains(joined, "temperature.gpu,power.draw"):
			return "40.5, 120.0\n", 0, nil
		case len(command) > 0 && command[0] == "dmesg":
			return "", 0, nil
		default:
			return fakeNvidiaSmi([]string{"9.0"}, []string{"0"})(ctx, command)
		}
	}
	cfg, _ := stressConfigFor(t, "nvidia-smi", "gpu_burn", "nvbandwidth")
	rt := testRuntime(t, withStressRun(runFn))
	run, err := delivery.NewRunDir(rt.Store.Root(), "node-plan-fail")
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	plan := delivery.StressPlan{
		SchemaVersion: "1.0",
		Profile: contract.StressProfile{
			Name: "plan-fail-test",
			Tools: []contract.StressTool{
				{Name: "gpuburn", Duration: 60, Args: []string{"-d"}},
				{Name: "fieldiag"},
				{Name: "nvbandwidth", Duration: 300},
			},
		},
		TempGuard: contract.TempGuard{MaxCelsius: 85, SampleSec: 2},
		RunDir:    run,
	}
	if err := delivery.WriteStressPlan(run, plan); err != nil {
		t.Fatalf("WriteStressPlan error = %v", err)
	}

	done := make(chan stressResult, 1)
	go func() {
		code, out := runWithRuntime(rt, "--config", cfg, "--machine-id", "node-plan-fail", "gpu", "stress", "--plan")
		done <- stressResult{code: code, out: out}
	}()

	seen := map[string]bool{}
	first := waitForNewRunningTask(t, rt, seen)
	seen[first.ID] = true
	appendTaskLog(t, rt, first.ID, "gpuburn: failed\n")
	if err := finishStoredTask(rt.Store, first.ID, contract.TaskFailed, 1); err != nil {
		t.Fatalf("结束失败任务: %v", err)
	}

	// fieldiag 缺少可执行文件，预检失败后仍应继续执行计划内下一个工具。
	third := waitForNewRunningTask(t, rt, seen)
	seen[third.ID] = true
	if third.Type != "nvbandwidth" {
		t.Fatalf("失败后继续执行的任务 type = %q, want nvbandwidth", third.Type)
	}
	appendTaskLog(t, rt, third.ID, "nvbandwidth: done\n")
	if err := finishStoredTask(rt.Store, third.ID, contract.TaskCompleted, 0); err != nil {
		t.Fatalf("结束完成任务: %v", err)
	}

	var res stressResult
	select {
	case res = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("包含失败工具的计划未在后续任务结束后退出")
	}
	if res.code != contract.ExitError {
		t.Fatalf("exit = %d, want %d; out=%s", res.code, contract.ExitError, res.out)
	}
	for _, want := range []string{
		"计划工具 1/3: gpuburn",
		"计划工具 3/3: nvbandwidth",
		"压测计划 plan-fail-test 已执行完毕（成功 1/3，失败 2）",
		"fieldiag",
	} {
		if !strings.Contains(res.out, want) {
			t.Errorf("输出缺少 %q:\n%s", want, res.out)
		}
	}
	taskMap, err := delivery.ReadStressTaskMap(run)
	if err != nil {
		t.Fatalf("读取 stress-tasks.json 失败: %v", err)
	}
	if len(taskMap.Tasks) != 3 {
		t.Fatalf("stress-tasks.json 条目数 = %d, want 3", len(taskMap.Tasks))
	}
	if taskMap.Tasks[0].Tool != "gpuburn" || taskMap.Tasks[0].TaskID != first.ID ||
		taskMap.Tasks[0].Status != string(contract.TaskFailed) {
		t.Errorf("gpuburn 映射 = %+v", taskMap.Tasks[0])
	}
	if taskMap.Tasks[1].Tool != "fieldiag" || taskMap.Tasks[1].TaskID != "" ||
		taskMap.Tasks[1].Status != string(contract.TaskFailed) || taskMap.Tasks[1].Error == "" {
		t.Errorf("fieldiag 预检失败映射 = %+v", taskMap.Tasks[1])
	}
	if taskMap.Tasks[2].Tool != "nvbandwidth" || taskMap.Tasks[2].TaskID != third.ID ||
		taskMap.Tasks[2].Status != string(contract.TaskCompleted) {
		t.Errorf("nvbandwidth 映射 = %+v", taskMap.Tasks[2])
	}
	rec := stressPhase(t, rt.Store.Root(), "node-plan-fail")
	if rec.Status != contract.PhaseDone || !strings.Contains(rec.Detail, "gpuburn（失败") || !strings.Contains(rec.Detail, "fieldiag（失败") {
		t.Errorf("Z4 分区 = %+v, want done 且详情记录各工具失败", rec)
	}
}
