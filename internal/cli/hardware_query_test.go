package cli

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"aisuan/internal/collector"
	"aisuan/internal/contract"
)

// withCollectFn 用注入的采集函数替换硬件查询 seam 的采集实现，测试结束后还原。
func withCollectFn(t *testing.T, fn func(context.Context, contract.Mode, []string) (*contract.Report, error)) {
	t.Helper()
	orig := hardwareCollectFn
	hardwareCollectFn = fn
	t.Cleanup(func() { hardwareCollectFn = orig })
}

// snapshotTree 返回 root 下所有条目的相对路径 + 类型（f/d）排序后的快照，用于检测副作用。
func snapshotTree(t *testing.T, root string) []string {
	t.Helper()
	var entries []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return rerr
		}
		if rel == "." {
			return nil
		}
		kind := "f"
		if d.IsDir() {
			kind = "d"
		}
		entries = append(entries, rel+"\t"+kind)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(entries)
	return entries
}

func TestHardwareQueryInvalidModule(t *testing.T) {
	if _, err := BackendQueryHardware(context.Background(), SeamConfig{Mock: true}, "nope", ""); err == nil {
		t.Fatal("want error for unknown module, got nil")
	}
}

func TestHardwareQueryInvalidGPUSection(t *testing.T) {
	if _, err := BackendQueryHardware(context.Background(), SeamConfig{Mock: true}, "cpu", "info"); err == nil {
		t.Fatal("want error when gpuSection is set on a non-gpu module")
	}
	if _, err := BackendQueryHardware(context.Background(), SeamConfig{Mock: true}, "gpu", "bogus"); err == nil {
		t.Fatal("want error for unknown gpu section")
	}
}

func TestHardwareQueryMockModules(t *testing.T) {
	modules := []string{"cpu", "memory", "disk", "network", "gpu", "bmc", "raid", "oem", "psu"}
	for _, name := range modules {
		name := name
		t.Run(name, func(t *testing.T) {
			report, err := collector.CollectReport(context.Background(), contract.ModeMock, []string{name})
			if err != nil {
				t.Fatalf("mock collect: %v", err)
			}
			m := report.Modules[name]
			res, err := BackendQueryHardware(context.Background(), SeamConfig{Mock: true}, name, "")
			if err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
			if res.Status != contract.ModuleOK {
				t.Fatalf("Status = %q, want ok", res.Status)
			}
			want := RenderModuleText(name, m)
			if res.Text != want {
				t.Fatalf("Text mismatch\n got=%q\nwant=%q", res.Text, want)
			}
			if strings.TrimSpace(res.Text) == "" {
				t.Fatalf("empty text for %s", name)
			}
		})
	}
}

func TestHardwareQueryGPUSections(t *testing.T) {
	report, err := collector.CollectReport(context.Background(), contract.ModeMock, []string{"gpu"})
	if err != nil {
		t.Fatal(err)
	}
	m := report.Modules["gpu"]
	sections := []struct {
		name  string
		title string
	}{
		{"info", "GPU 基本信息"},
		{"nvlink", "NVLink 链路状态"},
		{"topo", "GPU 互联拓扑"},
		{"p2p", "PCIe P2P 通信矩阵"},
		{"ecc", "ECC 错误统计"},
	}
	for _, s := range sections {
		s := s
		t.Run(s.name, func(t *testing.T) {
			res, err := BackendQueryHardware(context.Background(), SeamConfig{Mock: true}, "gpu", s.name)
			if err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
			want := RenderGPUSectionText(m, s.name)
			if res.Text != want {
				t.Fatalf("Text mismatch\n got=%q\nwant=%q", res.Text, want)
			}
			if !strings.Contains(res.Text, s.title) {
				t.Fatalf("section text missing title %q: %s", s.title, res.Text)
			}
		})
	}
}

func TestHardwareQueryModuleStatuses(t *testing.T) {
	statuses := []contract.ModuleStatus{
		contract.ModuleOK,
		contract.ModulePartial,
		contract.ModuleMissing,
		contract.ModuleError,
	}
	for _, status := range statuses {
		status := status
		t.Run(string(status), func(t *testing.T) {
			withCollectFn(t, func(ctx context.Context, mode contract.Mode, names []string) (*contract.Report, error) {
				m := &contract.Module{Status: status}
				if status == contract.ModuleError {
					m.Data = map[string]any{
						"controller": contract.NewMeasurement(nil, "", "real", contract.StatusError, "fake detail"),
					}
					m.Warnings = []string{"fake warning"}
				}
				return &contract.Report{Modules: map[string]*contract.Module{"bmc": m}}, nil
			})
			got, err := BackendQueryHardware(context.Background(), SeamConfig{}, "bmc", "")
			if err != nil {
				t.Fatalf("err = %v, want nil for status %s", err, status)
			}
			if got.Status != status {
				t.Fatalf("Status = %q, want %q", got.Status, status)
			}
			if strings.TrimSpace(got.Text) == "" {
				t.Fatalf("empty text for status %s", status)
			}
			if status == contract.ModuleError && !strings.Contains(got.Text, "fake detail") {
				t.Errorf("missing diagnostic: %s", got.Text)
			}
		})
	}
}

func TestHardwareQueryCollectError(t *testing.T) {
	withCollectFn(t, func(ctx context.Context, mode contract.Mode, names []string) (*contract.Report, error) {
		return nil, context.DeadlineExceeded
	})
	if _, err := BackendQueryHardware(context.Background(), SeamConfig{}, "cpu", ""); err == nil {
		t.Fatal("want error propagated from CollectReport, got nil")
	}
}

func TestHardwareQueryMissingModuleRecord(t *testing.T) {
	withCollectFn(t, func(ctx context.Context, mode contract.Mode, names []string) (*contract.Report, error) {
		return &contract.Report{Modules: map[string]*contract.Module{}}, nil
	})
	if _, err := BackendQueryHardware(context.Background(), SeamConfig{}, "cpu", ""); err == nil {
		t.Fatal("want error when report lacks the module record, got nil")
	}
}

func TestHardwareQueryNoSideEffects(t *testing.T) {
	root := t.TempDir()
	cfg := SeamConfig{Root: root, MachineID: "m1", Mock: true}
	before := snapshotTree(t, root)
	if _, err := BackendQueryHardware(context.Background(), cfg, "gpu", "info"); err != nil {
		t.Fatal(err)
	}
	after := snapshotTree(t, root)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("filesystem changed:\nbefore=%v\nafter=%v", before, after)
	}
	for _, sub := range []string{"state", "delivery", "run"} {
		if _, err := os.Stat(filepath.Join(root, sub)); !os.IsNotExist(err) {
			t.Errorf("%s directory should not exist", sub)
		}
	}
}

func TestRenderModuleTextMatchesRenderModule(t *testing.T) {
	m := &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"controller": contract.NewMeasurement("Supermicro", "", "real", contract.StatusOK, ""),
			"firmware":   contract.NewMeasurement("1.23", "", "real", contract.StatusOK, ""),
		},
	}
	got := RenderModuleText("bmc", m)
	want := renderOne(t, "bmc", m)
	if got != want {
		t.Fatalf("RenderModuleText mismatch\n got=%q\nwant=%q", got, want)
	}
}
