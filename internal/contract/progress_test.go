package contract

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProgressSummaryJSON(t *testing.T) {
	p := ProgressSummary{Phase: "stress", Step: "stress", Status: "running", Percent: 40}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want := `{"phase":"stress","step":"stress","status":"running","percent":40}`
	if string(b) != want {
		t.Fatalf("json = %s, want %s", b, want)
	}
	var got ProgressSummary
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got != p {
		t.Fatalf("roundtrip = %+v, want %+v", got, p)
	}

	p2 := ProgressSummary{Phase: "idle", Status: "pending", Detail: "空闲", Percent: 0}
	b2, err := json.Marshal(p2)
	if err != nil {
		t.Fatalf("marshal with detail: %v", err)
	}
	if !strings.Contains(string(b2), `"detail":"空闲"`) {
		t.Fatalf("detail 未序列化: %s", b2)
	}
}

func TestNodeReportProgressOptional(t *testing.T) {
	// 不带 Progress 时 JSON 中不应出现 progress 字段（向后兼容老节点）。
	plain := NodeReport{MachineID: "m-1", Hostname: "h", IPs: []string{"10.0.0.1"}, OS: "Ubuntu", SentinelAt: "2026-12-24T00:00:00Z"}
	b, err := json.Marshal(plain)
	if err != nil {
		t.Fatalf("marshal plain: %v", err)
	}
	if strings.Contains(string(b), `"progress"`) {
		t.Fatalf("Progress 为 nil 时不应输出 progress 字段: %s", b)
	}
	var back NodeReport
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("unmarshal plain: %v", err)
	}
	if back.Progress != nil {
		t.Fatalf("Progress 应为 nil，实际 %+v", back.Progress)
	}

	withProgress := plain
	withProgress.Progress = &ProgressSummary{Phase: "delivery", Step: "collect", Status: "success", Detail: "完成", Percent: 100}
	b2, err := json.Marshal(withProgress)
	if err != nil {
		t.Fatalf("marshal with progress: %v", err)
	}
	if !strings.Contains(string(b2), `"progress":{"phase":"delivery","step":"collect","status":"success","detail":"完成","percent":100}`) {
		t.Fatalf("progress 字段序列化不对: %s", b2)
	}
	var back2 NodeReport
	if err := json.Unmarshal(b2, &back2); err != nil {
		t.Fatalf("unmarshal with progress: %v", err)
	}
	if back2.Progress == nil || back2.Progress.Step != "collect" || back2.Progress.Percent != 100 {
		t.Fatalf("progress 反序列化不对: %+v", back2.Progress)
	}

	// 老节点载荷（无 progress 字段）仍可解析。
	var legacy NodeReport
	if err := json.Unmarshal([]byte(`{"machine_id":"m-2","hostname":"h2","ips":[],"os":"Ubuntu","sentinel_at":"t"}`), &legacy); err != nil {
		t.Fatalf("unmarshal legacy: %v", err)
	}
	if legacy.MachineID != "m-2" || legacy.Progress != nil {
		t.Fatalf("legacy 解析不对: %+v", legacy)
	}
}
