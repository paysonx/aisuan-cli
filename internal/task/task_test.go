package task

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"aisuan/internal/contract"
)

var taskIDPattern = regexp.MustCompile(`^task-[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestNewIDFormatAndUniqueness(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 32; i++ {
		id, err := NewID()
		if err != nil {
			t.Fatalf("NewID() error = %v", err)
		}
		if !taskIDPattern.MatchString(id) {
			t.Errorf("NewID() = %q, want UUID v4 with task- prefix", id)
		}
		if seen[id] {
			t.Errorf("NewID() returned duplicate %q", id)
		}
		seen[id] = true
		norm, err := NormalizeID(id)
		if err != nil || norm != id {
			t.Errorf("NormalizeID(%q) = %q, %v; want %q, nil", id, norm, err, id)
		}
	}
}

func TestNormalizeID(t *testing.T) {
	uuid := "123e4567-e89b-42d3-a456-426614174000"
	cases := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{name: "task prefix", in: "task-" + uuid, want: "task-" + uuid},
		{name: "bare uuid", in: uuid, want: "task-" + uuid},
		{name: "uppercase normalized to lowercase", in: strings.ToUpper(uuid), want: "task-" + uuid},
		{name: "empty", in: "", wantErr: true},
		{name: "path traversal", in: "../x", wantErr: true},
		{name: "task path traversal", in: "task-../x", wantErr: true},
		{name: "arbitrary text", in: "bad", wantErr: true},
		{name: "missing segment", in: "task-123e4567-e89b-42d3-a456", wantErr: true},
		{name: "extra suffix", in: uuid + "x", wantErr: true},
		{name: "double prefix", in: "task-task-" + uuid, wantErr: true},
		{name: "non hex char", in: "task-123e4567-e89b-42d3-a456-42661417400g", wantErr: true},
		{name: "path separator", in: "task-123e4567-e89b-42d3-a456-426614174000/../x", wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := NormalizeID(c.in)
			if c.wantErr {
				if err == nil {
					t.Fatalf("NormalizeID(%q) = %q, want error", c.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizeID(%q) error = %v", c.in, err)
			}
			if got != c.want {
				t.Errorf("NormalizeID(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestUnitName(t *testing.T) {
	uuid := "123e4567-e89b-42d3-a456-426614174000"
	if got := UnitName("task-" + uuid); got != "aisuan-task-"+uuid {
		t.Errorf("UnitName(task-%s) = %q, want aisuan-task-%s", uuid, got, uuid)
	}
	if got := UnitName(uuid); got != "aisuan-task-"+uuid {
		t.Errorf("UnitName(%s) = %q, want aisuan-task-%s", uuid, got, uuid)
	}
}

func TestTaskJSONHasRequiredFieldsAndObjectDefaults(t *testing.T) {
	uuid := "123e4567-e89b-42d3-a456-426614174000"
	id := "task-" + uuid
	task := &Task{
		ID:           id,
		Type:         "gpuburn",
		Status:       contract.TaskRunning,
		StartedAt:    time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC),
		Tool:         "/opt/aisuan/tools/gpu-burn/gpu_burn",
		Command:      []string{"/opt/aisuan/tools/gpu-burn/gpu_burn", "-d", "60"},
		LogPath:      "/var/lib/aisuan/evidence/" + id + "/run.log",
		EvidencePath: "/var/lib/aisuan/evidence/" + id,
	}
	data, err := json.Marshal(task)
	if err != nil {
		t.Fatalf("json.Marshal(Task) error = %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("json.Unmarshal(Task JSON) error = %v", err)
	}
	required := []string{
		"id", "type", "params", "status", "started_at", "finished_at", "exit_code",
		"tool", "tool_version", "command", "log_path", "evidence_path", "error", "summary",
	}
	if len(raw) != len(required) {
		t.Errorf("Task JSON has %d fields, want %d: %s", len(raw), len(required), data)
	}
	for _, key := range required {
		if _, ok := raw[key]; !ok {
			t.Errorf("Task JSON missing field %q: %s", key, data)
		}
	}
	if got := string(raw["summary"]); got != "{}" {
		t.Errorf("summary = %s, want {} (not null)", got)
	}
	if got := string(raw["params"]); got != "{}" {
		t.Errorf("params = %s, want {} (not null)", got)
	}
	if got := string(raw["finished_at"]); got != "null" {
		t.Errorf("finished_at = %s, want null", got)
	}
	if got := string(raw["exit_code"]); got != "null" {
		t.Errorf("exit_code = %s, want null", got)
	}
}
