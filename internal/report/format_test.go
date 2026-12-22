package report

import (
	"encoding/json"
	"testing"

	"aisuan/internal/contract"
)

func TestHumanizeBytes(t *testing.T) {
	cases := []struct {
		name  string
		value any
		want  string
	}{
		{"GB 浮点", float64(256060514304), "256.06 GB"},
		{"KB 浮点", float64(4096), "4.1 KB"},
		{"TB 浮点", float64(4e12), "4 TB"},
		{"字节 json.Number", json.Number("960"), "960 B"},
		{"整数", int64(2048), "2.05 KB"},
		{"字符串数字", "5e9", "5 GB"},
		{"非法字符串", "bad", "bad"},
		{"nil", nil, "<nil>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := humanizeBytes(tc.value); got != tc.want {
				t.Fatalf("humanizeBytes(%v) = %q, want %q", tc.value, got, tc.want)
			}
		})
	}
}

func TestFormatTimeCN(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"带时区偏移", "2026-12-22T18:36:49+08:00", "2026年12月22日 18:36:49"},
		{"UTC", "2026-12-22T10:00:00Z", "2026年12月22日 10:00:00"},
		{"非法输入原样返回", "abc", "abc"},
		{"空串原样返回", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FormatTimeCN(tc.in); got != tc.want {
				t.Fatalf("FormatTimeCN(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestMeasurementValueTextHumanizesBytes(t *testing.T) {
	cases := []struct {
		name string
		m    contract.Measurement
		want string
	}{
		{"字节单位人性化", contract.NewMeasurement(float64(256060514304), "B", "real", contract.StatusOK, ""), "256.06 GB"},
		{"字节单位小数值", contract.NewMeasurement(int64(960), "B", "real", contract.StatusOK, ""), "960 B"},
		{"非字节单位保持原样", contract.NewMeasurement("96", "GB", "real", contract.StatusOK, ""), "96 GB"},
		{"无值返回空", contract.Measurement{Unit: "B"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := measurementValueText(tc.m); got != tc.want {
				t.Fatalf("measurementValueText(%+v) = %q, want %q", tc.m, got, tc.want)
			}
		})
	}
}
