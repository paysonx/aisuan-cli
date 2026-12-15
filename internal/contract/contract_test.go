package contract

import "testing"

func TestStatusConstants(t *testing.T) {
	cases := []struct {
		got  Status
		want string
	}{
		{StatusOK, "ok"},
		{StatusUnknown, "unknown"},
		{StatusNoDevice, "no_device"},
		{StatusUnsupported, "unsupported"},
		{StatusError, "error"},
	}
	for _, c := range cases {
		if string(c.got) != c.want {
			t.Errorf("status %q != %q", c.got, c.want)
		}
	}
}

func TestModuleStatusConstants(t *testing.T) {
	cases := []struct {
		got  ModuleStatus
		want string
	}{
		{ModuleOK, "ok"},
		{ModulePartial, "partial"},
		{ModuleMissing, "missing"},
		{ModuleError, "error"},
	}
	for _, c := range cases {
		if string(c.got) != c.want {
			t.Errorf("module status %q != %q", c.got, c.want)
		}
	}
}

func TestExitCodes(t *testing.T) {
	if ExitOK != 0 || ExitError != 1 || ExitPartial != 2 {
		t.Errorf("exit codes wrong: %d %d %d", ExitOK, ExitError, ExitPartial)
	}
}

func TestCanTransition(t *testing.T) {
	cases := []struct {
		from, to TaskStatus
		want     bool
	}{
		{TaskPending, TaskRunning, true},
		{TaskRunning, TaskCompleted, true},
		{TaskCompleted, TaskRunning, false},
		{TaskRunning, TaskPending, false},
	}
	for _, c := range cases {
		if got := CanTransition(c.from, c.to); got != c.want {
			t.Errorf("CanTransition(%q, %q) = %v, want %v", c.from, c.to, got, c.want)
		}
	}
}

func TestCanReviewTransition(t *testing.T) {
	cases := []struct {
		from, to ReviewStatus
		want     bool
	}{
		{ReviewPending, ReviewApproved, true},
		{ReviewApproved, ReviewPending, false},
	}
	for _, c := range cases {
		if got := CanReviewTransition(c.from, c.to); got != c.want {
			t.Errorf("CanReviewTransition(%q, %q) = %v, want %v", c.from, c.to, got, c.want)
		}
	}
}

func TestLabels(t *testing.T) {
	if StatusOK.Label() != "正常" {
		t.Errorf("StatusOK.Label() = %q, want 正常", StatusOK.Label())
	}
	if StatusNoDevice.Label() != "无设备" {
		t.Errorf("StatusNoDevice.Label() = %q, want 无设备", StatusNoDevice.Label())
	}
}

func TestNewMeasurement(t *testing.T) {
	ok := NewMeasurement("x", "", "", StatusOK, "")
	if ok.Value != "x" {
		t.Errorf("ok measurement Value = %v, want x", ok.Value)
	}
	err := NewMeasurement(0, "", "", StatusError, "boom")
	if err.Value != nil {
		t.Errorf("error measurement Value = %v, want nil", err.Value)
	}
	if err.Status != StatusError {
		t.Errorf("error measurement Status = %q, want error", err.Status)
	}
}
