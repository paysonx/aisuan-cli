package task

import (
	"errors"
	"reflect"
	"testing"
)

type recordedCall struct {
	name string
	args []string
}

func TestSystemdCommandConstruction(t *testing.T) {
	t.Run("Start Stop Active argument sequences", func(t *testing.T) {
		var calls []recordedCall
		sys := NewSystemd()
		es, ok := sys.(*ExecSystemd)
		if !ok {
			t.Fatalf("NewSystemd() type = %T, want *ExecSystemd", sys)
		}
		es.runCommand = func(name string, args ...string) (string, int, error) {
			calls = append(calls, recordedCall{name: name, args: append([]string(nil), args...)})
			if name == "systemctl" && len(args) > 0 && args[0] == "is-active" {
				return "active\n", 0, nil
			}
			return "", 0, nil
		}

		if err := sys.Start("aisuan-task-x", "/path/aisuan", "task-x"); err != nil {
			t.Fatalf("Start() err = %v, want nil", err)
		}
		if err := sys.Stop("aisuan-task-x"); err != nil {
			t.Fatalf("Stop() err = %v, want nil", err)
		}
		active, err := sys.Active("aisuan-task-x")
		if err != nil {
			t.Fatalf("Active() err = %v, want nil", err)
		}
		if !active {
			t.Fatal("Active() = false, want true")
		}

		want := []recordedCall{
			{name: "systemd-run", args: []string{"--unit=aisuan-task-x", "--collect", "--quiet", "--", "/path/aisuan", "task", "__worker", "task-x"}},
			{name: "systemctl", args: []string{"stop", "aisuan-task-x"}},
			{name: "systemctl", args: []string{"is-active", "aisuan-task-x"}},
		}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("commands = %#v, want %#v", calls, want)
		}
	})

	t.Run("Active status outcomes", func(t *testing.T) {
		cases := []struct {
			name   string
			output string
			code   int
			want   bool
			wantER bool
		}{
			{"active", "active\n", 0, true, false},
			{"activating", "activating\n", 0, true, false},
			{"activating with non-zero exit", "activating\n", 3, true, false},
			{"inactive", "inactive\n", 3, false, false},
			{"unknown", "unknown\n", 4, false, false},
			{"inactive with zero exit", "inactive\n", 0, false, false},
			{"empty with zero exit", "", 0, false, false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var gotCall *recordedCall
				es := &ExecSystemd{runCommand: func(name string, args ...string) (string, int, error) {
					gotCall = &recordedCall{name: name, args: append([]string(nil), args...)}
					return tc.output, tc.code, nil
				}}
				got, err := es.Active("aisuan-task-x")
				if tc.wantER {
					if err == nil {
						t.Fatal("Active() err = nil, want non-nil")
					}
				} else if err != nil {
					t.Fatalf("Active() err = %v, want nil", err)
				}
				if got != tc.want {
					t.Fatalf("Active() = %v, want %v", got, tc.want)
				}
				want := &recordedCall{name: "systemctl", args: []string{"is-active", "aisuan-task-x"}}
				if gotCall == nil || !reflect.DeepEqual(gotCall, want) {
					t.Fatalf("Active command = %#v, want %#v", gotCall, want)
				}
			})
		}
	})

	t.Run("start failure and non-zero exit errors", func(t *testing.T) {
		startErr := errors.New("systemd-run not found")
		es := &ExecSystemd{runCommand: func(name string, args ...string) (string, int, error) {
			return "", -1, startErr
		}}
		if err := es.Start("aisuan-task-x", "/path/aisuan", "task-x"); err == nil {
			t.Fatal("Start() err = nil, want non-nil on command start failure")
		}
		if err := es.Stop("aisuan-task-x"); err == nil {
			t.Fatal("Stop() err = nil, want non-nil on command start failure")
		}
		if _, err := es.Active("aisuan-task-x"); err == nil {
			t.Fatal("Active() err = nil, want non-nil on command start failure")
		}

		es = &ExecSystemd{runCommand: func(name string, args ...string) (string, int, error) {
			return "Failed to start transient service unit: permission denied\n", 1, nil
		}}
		err := es.Start("aisuan-task-x", "/path/aisuan", "task-x")
		if err == nil {
			t.Fatal("Start() err = nil, want non-nil on non-zero systemd-run exit")
		}
		if err := es.Stop("aisuan-task-x"); err == nil {
			t.Fatal("Stop() err = nil, want non-nil on non-zero systemctl exit")
		}
	})
}

func TestParseActiveStatus(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"active", "active", true},
		{"active newline", "active\n", true},
		{"active padded", "  active  \n", true},
		{"activating padded mixed case", "\tActivating\r\n", true},
		{"active upper", "ACTIVE", true},
		{"inactive", "inactive\n", false},
		{"unknown", "unknown\n", false},
		{"failed", "failed\n", false},
		{"empty", "", false},
		{"whitespace only", " \n\t", false},
		{"prefix only", "active-extra", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseActiveStatus(tc.in); got != tc.want {
				t.Fatalf("parseActiveStatus(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}
