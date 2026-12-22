package stress

import (
	"reflect"
	"testing"
)

func TestRegistryOrderAndMetadata(t *testing.T) {
	reg := Registry()
	wantTypes := []string{"gpuburn", "nvbandwidth", "dcgm", "nccl-test", "fieldiag"}
	wantTools := [][]string{
		{"nvidia-smi", "gpu_burn"},
		{"nvidia-smi", "nvbandwidth"},
		{"nvidia-smi", "dcgmi"},
		{"nvidia-smi", "all_reduce_perf"},
		{"nvidia-smi", "fieldiag"},
	}
	if len(reg) != len(wantTypes) {
		t.Fatalf("Registry() 长度 = %d, want %d", len(reg), len(wantTypes))
	}
	for i, adapter := range reg {
		if adapter == nil {
			t.Fatalf("Registry()[%d] = nil", i)
		}
		if got := adapter.Type(); got != wantTypes[i] {
			t.Errorf("Registry()[%d].Type() = %q, want %q", i, got, wantTypes[i])
		}
		if got := adapter.RequiredTools(); !reflect.DeepEqual(got, wantTools[i]) {
			t.Errorf("Registry()[%d].RequiredTools() = %#v, want %#v", i, got, wantTools[i])
		}
	}

	// Registry 每次返回新切片，调用方修改不应影响后续调用。
	reg[0] = nil
	if Registry()[0] == nil {
		t.Error("Registry() 返回了共享切片：修改后再次调用结果被污染")
	}
}

func TestRegistryByName(t *testing.T) {
	for _, want := range Registry() {
		got, ok := ByName(want.Type())
		if !ok || got == nil {
			t.Errorf("ByName(%q) = (%#v, %v), want adapter", want.Type(), got, ok)
			continue
		}
		if got.Type() != want.Type() {
			t.Errorf("ByName(%q).Type() = %q", want.Type(), got.Type())
		}
	}

	for _, name := range []string{"", "unknown", "GPUBURN", "gpu_burn", "nccl_test"} {
		got, ok := ByName(name)
		if ok || got != nil {
			t.Errorf("ByName(%q) = (%#v, %v), want (nil, false)", name, got, ok)
		}
	}
}

func TestRegistryAdapterMap(t *testing.T) {
	m := AdapterMap()
	wantKeys := []string{"gpuburn", "nvbandwidth", "dcgm", "nccl-test", "fieldiag"}
	if len(m) != len(wantKeys) {
		t.Fatalf("AdapterMap() 长度 = %d, want %d", len(m), len(wantKeys))
	}
	for _, key := range wantKeys {
		adapter, ok := m[key]
		if !ok || adapter == nil {
			t.Errorf("AdapterMap()[%q] 缺失", key)
			continue
		}
		if adapter.Type() != key {
			t.Errorf("AdapterMap()[%q].Type() = %q", key, adapter.Type())
		}
	}

	// AdapterMap 每次返回新 map，调用方修改不应影响后续调用。
	m["fieldiag"] = nil
	if AdapterMap()["fieldiag"] == nil {
		t.Error("AdapterMap() 返回了共享 map：修改后再次调用结果被污染")
	}
}
