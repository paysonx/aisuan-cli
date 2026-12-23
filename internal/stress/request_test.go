package stress

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"aisuan/internal/task"
)

func TestNewStartRequestDefaults(t *testing.T) {
	req := NewStartRequest("dcgm")
	if req.Tool != "dcgm" {
		t.Errorf("Tool = %q, want dcgm", req.Tool)
	}
	if req.DCGMLevel != 4 {
		t.Errorf("DCGMLevel = %d, want 4", req.DCGMLevel)
	}
}

func TestStartRequestParams(t *testing.T) {
	sec := 60
	cases := []struct {
		name string
		req  StartRequest
		want task.Params
	}{
		{
			name: "gpuburn_empty",
			req:  NewStartRequest("gpuburn"),
			want: task.Params{"gpu_ids": []int{}, "timeout_min": 0, "doubles": false, "tensor_cores": false},
		},
		{
			name: "gpuburn_full",
			req: StartRequest{
				Tool: "gpuburn", GPUIds: []int{0, 2}, TimeoutMin: 30,
				DurationSec: &sec, Doubles: true, TensorCores: true,
			},
			want: task.Params{"gpu_ids": []int{0, 2}, "timeout_min": 30, "doubles": true, "tensor_cores": true, "duration_sec": 60},
		},
		{
			name: "gpuburn_bools_false",
			req:  StartRequest{Tool: "gpuburn", Doubles: false, TensorCores: false},
			want: task.Params{"gpu_ids": []int{}, "timeout_min": 0, "doubles": false, "tensor_cores": false},
		},
		{
			name: "dcgm_default",
			req:  NewStartRequest("dcgm"),
			want: task.Params{"gpu_ids": []int{}, "timeout_min": 0, "level": 4},
		},
		{
			name: "dcgm_level_1",
			req:  StartRequest{Tool: "dcgm", DCGMLevel: 1},
			want: task.Params{"gpu_ids": []int{}, "timeout_min": 0, "level": 1},
		},
		{
			name: "nvbandwidth",
			req:  NewStartRequest("nvbandwidth"),
			want: task.Params{"gpu_ids": []int{}, "timeout_min": 0},
		},
		{
			name: "nccl_test",
			req:  NewStartRequest("nccl-test"),
			want: task.Params{"gpu_ids": []int{}, "timeout_min": 0},
		},
		{
			name: "fieldiag",
			req:  NewStartRequest("fieldiag"),
			want: task.Params{"gpu_ids": []int{}, "timeout_min": 0},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.req.Params()
			if err != nil {
				t.Fatalf("Params() error = %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Params() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestStartRequestParamsGPUIDsEmptySerializesToArray(t *testing.T) {
	params, err := NewStartRequest("gpuburn").Params()
	if err != nil {
		t.Fatalf("Params() error = %v", err)
	}
	raw, ok := params["gpu_ids"]
	if !ok {
		t.Fatal("params 缺少 gpu_ids")
	}
	if raw == nil {
		t.Fatal("gpu_ids 应为非 nil 空切片")
	}
	if ids, ok := raw.([]int); !ok || len(ids) != 0 {
		t.Fatalf("gpu_ids = %#v, want 非 nil 空 []int", raw)
	}
	b, err := json.Marshal(params)
	if err != nil {
		t.Fatalf("marshal params: %v", err)
	}
	if !strings.Contains(string(b), `"gpu_ids":[]`) {
		t.Errorf("params JSON 未把空 gpu_ids 序列化为 []: %s", b)
	}
}

func TestStartRequestParamsValidation(t *testing.T) {
	zeroSec := 0
	negSec := -1
	cases := []struct {
		name    string
		req     StartRequest
		wantSub string
	}{
		{"unknown_tool", StartRequest{Tool: "unknown"}, "未知压测工具"},
		{"negative_gpu", StartRequest{Tool: "gpuburn", GPUIds: []int{-1}}, "非法 GPU ID"},
		{"duplicate_gpu", StartRequest{Tool: "gpuburn", GPUIds: []int{0, 0}}, "重复"},
		{"negative_timeout", StartRequest{Tool: "gpuburn", TimeoutMin: -1}, "超时时间不能为负数"},
		{"zero_duration", StartRequest{Tool: "gpuburn", DurationSec: &zeroSec}, "duration_sec"},
		{"negative_duration", StartRequest{Tool: "gpuburn", DurationSec: &negSec}, "duration_sec"},
		{"dcgm_level_0", StartRequest{Tool: "dcgm", DCGMLevel: 0}, "level"},
		{"dcgm_level_5", StartRequest{Tool: "dcgm", DCGMLevel: 5}, "level"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.req.Params()
			if err == nil {
				t.Fatalf("Params() error = nil, want error containing %q", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("Params() error = %q, want substring %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestStartRequestFieldiagRejectsGPUIds(t *testing.T) {
	req := StartRequest{Tool: "fieldiag", GPUIds: []int{0}}
	params, err := req.Params()
	if err != nil {
		t.Fatalf("Params() error = %v，fieldiag 非空 gpu_ids 应留给 adapter 校验", err)
	}
	if err := (FieldDiag{}).Validate(params); err == nil {
		t.Fatal("FieldDiag.Validate() error = nil, want fieldiag 不支持 --gpu-ids")
	} else if !strings.Contains(err.Error(), "fieldiag 不支持 --gpu-ids") {
		t.Errorf("FieldDiag.Validate() error = %q, want fieldiag 不支持 --gpu-ids", err.Error())
	}
}
