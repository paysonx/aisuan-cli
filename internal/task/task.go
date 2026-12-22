package task

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"aisuan/internal/contract"
)

// Params 保存工具相关的任务参数。
type Params map[string]any

// Task 是落盘的任务状态。
type Task struct {
	ID           string              `json:"id"`
	Type         string              `json:"type"`
	Params       Params              `json:"params"`
	Status       contract.TaskStatus `json:"status"`
	StartedAt    time.Time           `json:"started_at"`
	FinishedAt   *time.Time          `json:"finished_at"`
	ExitCode     *int                `json:"exit_code"`
	Tool         string              `json:"tool"`
	ToolVersion  string              `json:"tool_version"`
	Command      []string            `json:"command"`
	LogPath      string              `json:"log_path"`
	EvidencePath string              `json:"evidence_path"`
	Error        string              `json:"error"`
	Summary      map[string]any      `json:"summary"`
}

// MarshalJSON 保证 params 与 summary 始终序列化为 JSON 对象，而不是 null。
func (t Task) MarshalJSON() ([]byte, error) {
	type taskAlias Task
	out := taskAlias(t)
	if out.Params == nil {
		out.Params = Params{}
	}
	if out.Summary == nil {
		out.Summary = map[string]any{}
	}
	return json.Marshal(out)
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// NewID 使用 crypto/rand 生成 UUID v4，返回 task-<uuid>。
func NewID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("生成任务 ID 失败: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40 // UUID 版本 4
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 4122 变体
	return fmt.Sprintf("task-%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// NormalizeID 接受 task-<uuid> 或 <uuid>，校验 UUID 格式并返回规范的 task-<uuid>。
func NormalizeID(id string) (string, error) {
	raw := strings.TrimPrefix(id, "task-")
	if !uuidPattern.MatchString(raw) {
		return "", fmt.Errorf("非法任务 ID %q：需要 task-<uuid> 或 <uuid> 格式", id)
	}
	return "task-" + strings.ToLower(raw), nil
}

// UnitName 返回任务对应的 systemd transient unit 名称 aisuan-task-<uuid>。
func UnitName(id string) string {
	return "aisuan-task-" + strings.TrimPrefix(id, "task-")
}

func validateTask(t *Task) error {
	if t == nil {
		return errors.New("任务不能为空")
	}
	norm, err := NormalizeID(t.ID)
	if err != nil {
		return err
	}
	if norm != t.ID {
		return fmt.Errorf("任务 ID %q 不是规范格式 %q", t.ID, norm)
	}
	if t.Type == "" {
		return errors.New("任务类型不能为空")
	}
	if t.StartedAt.IsZero() {
		return errors.New("任务开始时间不能为空")
	}
	if t.Status == "" {
		return errors.New("任务状态不能为空")
	}
	if !validTaskStatus(t.Status) {
		return fmt.Errorf("非法任务状态 %q", t.Status)
	}
	return nil
}

func validTaskStatus(status contract.TaskStatus) bool {
	switch status {
	case contract.TaskPending, contract.TaskRunning, contract.TaskCompleted, contract.TaskFailed,
		contract.TaskCanceled, contract.TaskTimeout, contract.TaskInterrupted, contract.TaskNeedsReview:
		return true
	default:
		return false
	}
}
