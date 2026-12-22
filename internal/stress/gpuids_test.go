package stress

import (
	"encoding/json"
	"reflect"
	"testing"

	"aisuan/internal/task"
)

func TestParseGPUIDs(t *testing.T) {
	valid := []struct {
		in   string
		want []int
	}{
		{"", nil},
		{"   ", nil},
		{"0,1", []int{0, 1}},
		{" 2 ", []int{2}},
		{" 0 , 1 , 2 ", []int{0, 1, 2}},
		{"7", []int{7}},
	}
	for _, c := range valid {
		got, err := ParseGPUIDs(c.in)
		if err != nil {
			t.Errorf("ParseGPUIDs(%q) error = %v, want nil", c.in, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("ParseGPUIDs(%q) = %#v, want %#v", c.in, got, c.want)
		}
	}

	invalid := []string{"-1", "a", "0,,1", "0,0", "0,", ",1", "1.5", "0,a", "0,-1", "0, 0"}
	for _, in := range invalid {
		if got, err := ParseGPUIDs(in); err == nil {
			t.Errorf("ParseGPUIDs(%q) = %v, want error", in, got)
		}
	}
}

func TestGPUIdsFromTask(t *testing.T) {
	if got := GPUIdsFromTask(nil); got != nil {
		t.Errorf("GPUIdsFromTask(nil) = %v, want nil", got)
	}
	noIDs := &task.Task{Params: task.Params{"duration_sec": 60}}
	if got := GPUIdsFromTask(noIDs); got != nil {
		t.Errorf("GPUIdsFromTask(no gpu_ids) = %v, want nil", got)
	}
	ints := &task.Task{Params: task.Params{"gpu_ids": []int{0, 2}}}
	if got, want := GPUIdsFromTask(ints), []int{0, 2}; !reflect.DeepEqual(got, want) {
		t.Errorf("GPUIdsFromTask([]int) = %#v, want %#v", got, want)
	}
	anys := &task.Task{Params: task.Params{"gpu_ids": []any{float64(0), float64(2)}}}
	if got, want := GPUIdsFromTask(anys), []int{0, 2}; !reflect.DeepEqual(got, want) {
		t.Errorf("GPUIdsFromTask([]any float64) = %#v, want %#v", got, want)
	}

	// JSON 反序列化后的 Params 中 gpu_ids 为 []any（float64）。
	raw := `{"gpu_ids":[0,2]}`
	var params task.Params
	if err := json.Unmarshal([]byte(raw), &params); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	fromJSON := &task.Task{Params: params}
	if got, want := GPUIdsFromTask(fromJSON), []int{0, 2}; !reflect.DeepEqual(got, want) {
		t.Errorf("GPUIdsFromTask(JSON) = %#v, want %#v", got, want)
	}

	// 非法值忽略。
	mixed := &task.Task{Params: task.Params{"gpu_ids": []any{float64(1), "x", float64(2.5), float64(-3), float64(3)}}}
	if got, want := GPUIdsFromTask(mixed), []int{1, 3}; !reflect.DeepEqual(got, want) {
		t.Errorf("GPUIdsFromTask(mixed) = %#v, want %#v", got, want)
	}
	wrongType := &task.Task{Params: task.Params{"gpu_ids": "0,1"}}
	if got := GPUIdsFromTask(wrongType); got != nil {
		t.Errorf("GPUIdsFromTask(string) = %v, want nil", got)
	}
}

func TestCUDAVisibleDevicesEnv(t *testing.T) {
	withIDs := &task.Task{Params: task.Params{"gpu_ids": []int{0, 2}}}
	want := []string{"CUDA_VISIBLE_DEVICES=0,2"}
	if got := CUDAVisibleDevicesEnv(withIDs); !reflect.DeepEqual(got, want) {
		t.Errorf("CUDAVisibleDevicesEnv(ids) = %#v, want %#v", got, want)
	}
	noIDs := &task.Task{Params: task.Params{}}
	if got := CUDAVisibleDevicesEnv(noIDs); got != nil {
		t.Errorf("CUDAVisibleDevicesEnv(no ids) = %#v, want nil", got)
	}
	fromJSON := &task.Task{Params: task.Params{"gpu_ids": []any{float64(1)}}}
	if got, want := CUDAVisibleDevicesEnv(fromJSON), []string{"CUDA_VISIBLE_DEVICES=1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("CUDAVisibleDevicesEnv(JSON ids) = %#v, want %#v", got, want)
	}
}
