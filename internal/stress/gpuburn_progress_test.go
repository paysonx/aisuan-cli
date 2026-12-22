package stress

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func progressClose(t *testing.T, w io.Writer, normal bool) error {
	t.Helper()
	c, ok := w.(interface{ Close(bool) error })
	if !ok {
		t.Fatalf("WrapStdout 返回的 writer 未实现 Close(bool) error")
	}
	return c.Close(normal)
}

// runProgress 把 input 按 splits 指定的偏移切块写入进度 writer，并在最后 Close(normal)。
func runProgress(t *testing.T, input string, normal bool, splits ...int) string {
	t.Helper()
	var out bytes.Buffer
	w := (GPUBurn{}).WrapStdout(&out)
	if w == nil {
		t.Fatalf("WrapStdout 返回 nil")
	}
	prev := 0
	for _, s := range splits {
		if s < prev || s > len(input) {
			t.Fatalf("非法切分点 %d（范围 %d..%d）", s, prev, len(input))
		}
		if s == prev {
			continue
		}
		if _, err := w.Write([]byte(input[prev:s])); err != nil {
			t.Fatalf("Write(%q) error = %v", input[prev:s], err)
		}
		prev = s
	}
	if prev < len(input) {
		if _, err := w.Write([]byte(input[prev:])); err != nil {
			t.Fatalf("Write(%q) error = %v", input[prev:], err)
		}
	}
	if err := progressClose(t, w, normal); err != nil {
		t.Fatalf("Close(%v) error = %v", normal, err)
	}
	return out.String()
}

func TestProgressSamplesAtThresholds(t *testing.T) {
	input := "0.0%\r10.0%\r25.1%\r49.9%\r50.0%\r60.0%\r75.2%\r80.0%\r100.0%\r"
	want := "0.0%\n25.1%\n50.0%\n75.2%\n100.0%\n"
	for _, normal := range []bool{true, false} {
		if got := runProgress(t, input, normal); got != want {
			t.Errorf("Close(%v) 输出 = %q, want %q", normal, got, want)
		}
	}
}

func TestProgressCrossesMultipleThresholdsOncePerLine(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "0_to_60_to_100",
			input: "0.0%\r60.0%\r100.0%\r",
			want:  "0.0%\n60.0%\n100.0%\n",
		},
		{
			name:  "first_line_60_then_100",
			input: "60.0%\r100.0%\r",
			want:  "60.0%\n100.0%\n",
		},
		{
			name:  "0_to_80_to_90_to_100",
			input: "0.0%\r80.0%\r90.0%\r100.0%\r",
			want:  "0.0%\n80.0%\n100.0%\n",
		},
		{
			name:  "every_threshold_separate",
			input: "0.0%\r30.0%\r60.0%\r80.0%\r100.0%\r",
			want:  "0.0%\n30.0%\n60.0%\n80.0%\n100.0%\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runProgress(t, tc.input, true); got != tc.want {
				t.Errorf("输出 = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestProgressFirstLineAboveZero(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"50.0%\r", "50.0%\n"},
		{"100.0%\r", "100.0%\n"},
		{"10.0%\r", "10.0%\n"},
	}
	for _, tc := range cases {
		if got := runProgress(t, tc.input, true); got != tc.want {
			t.Errorf("输入 %q 输出 = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestProgressChunkBoundaries(t *testing.T) {
	input := "Initialized device 0\n" +
		"  0.0%\r10.0%\r25.1%\r49.9%\r50.0%\r60.0%\r75.2%\r80.0%\r100.0%\r" +
		"Summary at 10:00\nGPU 0: OK\n"
	want := "Initialized device 0\n" +
		"  0.0%\n25.1%\n50.0%\n75.2%\n100.0%\n" +
		"Summary at 10:00\nGPU 0: OK\n"

	if got := runProgress(t, input, true); got != want {
		t.Fatalf("一次性写入输出 = %q, want %q", got, want)
	}

	// 在每个可能位置切成两块，覆盖 \r 中间、数字中间、% 中间等边界。
	for i := 1; i < len(input); i++ {
		if got := runProgress(t, input, true, i); got != want {
			t.Fatalf("在偏移 %d 切分输出 = %q, want %q", i, got, want)
		}
	}

	// 逐字节写入。
	splits := make([]int, 0, len(input)-1)
	for i := 1; i < len(input); i++ {
		splits = append(splits, i)
	}
	if got := runProgress(t, input, true, splits...); got != want {
		t.Fatalf("逐字节写入输出 = %q, want %q", got, want)
	}
}

func TestProgressNormalCloseFillsLastUnwritten(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "terminated_stream_ends_90",
			input: "0.0%\r10.0%\r25.0%\r50.0%\r75.0%\r90.0%\r",
			want:  "0.0%\n25.0%\n50.0%\n75.0%\n90.0%\n",
		},
		{
			name:  "unterminated_residual_90",
			input: "0.0%\r25.0%\r50.0%\r75.0%\r90.0%",
			want:  "0.0%\n25.0%\n50.0%\n75.0%\n90.0%\n",
		},
		{
			name:  "last_line_already_sampled_no_backfill",
			input: "0.0%\r10.0%\r25.0%\r",
			want:  "0.0%\n25.0%\n",
		},
		{
			name:  "final_unwritten_line_after_earlier_sample",
			input: "0.0%\r10.0%\r25.0%\r40.0%\r",
			want:  "0.0%\n25.0%\n40.0%\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runProgress(t, tc.input, true)
			if got != tc.want {
				t.Errorf("输出 = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestProgressNormalCloseNoUnwrittenAddsNothing(t *testing.T) {
	input := "0.0%\r25.0%\r50.0%\r75.0%\r"
	want := "0.0%\n25.0%\n50.0%\n75.0%\n"
	if got := runProgress(t, input, true); got != want {
		t.Errorf("输出 = %q, want %q", got, want)
	}
}

func TestProgressAbnormalCloseDoesNotFabricate(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "stopped_at_40",
			input: "0.0%\r10.0%\r25.0%\r40.0%\r",
			want:  "0.0%\n25.0%\n",
		},
		{
			name:  "early_exit_with_error_line",
			input: "0.0%\r10.0%\rError: out of memory\n",
			want:  "0.0%\nError: out of memory\n",
		},
		{
			name:  "no_progress_at_all",
			input: "Initialized device 0\n",
			want:  "Initialized device 0\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runProgress(t, tc.input, false); got != tc.want {
				t.Errorf("输出 = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestProgressResidualFragmentOnClose(t *testing.T) {
	cases := []struct {
		name   string
		input  string
		normal bool
		want   string
	}{
		{"non_progress_normal", "Initialized device 0", true, "Initialized device 0"},
		{"non_progress_abnormal", "Initialized device 0", false, "Initialized device 0"},
		{"progress_40_abnormal", "0.0%\r25.0%\r40.0%", false, "0.0%\n25.0%\n"},
		{"progress_40_normal", "0.0%\r25.0%\r40.0%", true, "0.0%\n25.0%\n40.0%\n"},
		{"progress_50_hits_threshold_abnormal", "0.0%\r25.0%\r50.0%", false, "0.0%\n25.0%\n50.0%\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runProgress(t, tc.input, tc.normal); got != tc.want {
				t.Errorf("Close(%v) 输出 = %q, want %q", tc.normal, got, tc.want)
			}
		})
	}
}

func TestProgressPreservesNonProgressBytes(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "plain_lines",
			input: "Initialized device 0\nSummary at 10:00:00\nGPU 0: OK\n",
			want:  "Initialized device 0\nSummary at 10:00:00\nGPU 0: OK\n",
		},
		{
			name:  "cr_separated_non_progress",
			input: "plain\rtext\n",
			want:  "plain\rtext\n",
		},
		{
			name:  "percentage_not_at_line_start",
			input: "loaded 50% of data\n",
			want:  "loaded 50% of data\n",
		},
		{
			name:  "mixed_summary_after_progress",
			input: "0.0%\r50.0%\rSummary at 10:00\nGPU 0: OK\n",
			want:  "0.0%\n50.0%\nSummary at 10:00\nGPU 0: OK\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runProgress(t, tc.input, true); got != tc.want {
				t.Errorf("输出 = %q, want %q", got, tc.want)
			}
		})
	}
}

// realGPUBurnStream 取自真机 gpuburn60.run.log 的 GPU 输出片段：
// gpu_burn 以 \r 作为进度/Summary 记录的起始帧，记录以 \n 结束。
const realGPUBurnStream = "GPU 0: NVIDIA GeForce RTX 5060 Ti (UUID: GPU-6f0e485b-1cb6-5c10-fe66-de33dad93874)\n" +
	"Using compare file: compare.fatbin\n" +
	"Burning for 60 seconds.\n" +
	"\r6.7%  proc'd: 53 (16938 Gflop/s)   errors: 0   temps: 30 C \n" +
	"\tSummary at:   Tue Dec 22 12:27:10 PM CST 2026\n" +
	"\n" +
	"\r\tSummary at:   Tue Dec 22 12:27:17 PM CST 2026\n" +
	"\n" +
	"\r25.0%  proc'd: 212 (17550 Gflop/s)   errors: 0   temps: 58 C \n" +
	"\tSummary at:   Tue Dec 22 12:27:27 PM CST 2026\n" +
	"\n" +
	"\r50.0%  proc'd: 477 (17484 Gflop/s)   errors: 0   temps: 60 C \n" +
	"\tSummary at:   Tue Dec 22 12:27:37 PM CST 2026\n" +
	"\n" +
	"\r\tSummary at:   Tue Dec 22 12:27:47 PM CST 2026\n" +
	"\n" +
	"\r76.7%  proc'd: 689 (17477 Gflop/s)   errors: 0   temps: 60 C \n" +
	"\tSummary at:   Tue Dec 22 12:27:54 PM CST 2026\n" +
	"\n" +
	"\r100.0%  proc'd: 954 (17478 Gflop/s)   errors: 0   temps: 61 C \n" +
	"\tSummary at:   Tue Dec 22 12:28:04 PM CST 2026\n" +
	"\n" +
	"\n" +
	"Killing processes with SIGTERM (soft kill)\n" +
	"done\n" +
	"\n" +
	"Tested 1 GPUs:\n" +
	"\tGPU 0: OK\n"

func TestProgressRealGPUBurnLeadingCRFraming(t *testing.T) {
	want := strings.ReplaceAll(realGPUBurnStream, "\r", "")
	sampledLines := []string{
		"6.7%  proc'd: 53 (16938 Gflop/s)   errors: 0   temps: 30 C \n",
		"25.0%  proc'd: 212 (17550 Gflop/s)   errors: 0   temps: 58 C \n",
		"50.0%  proc'd: 477 (17484 Gflop/s)   errors: 0   temps: 60 C \n",
		"76.7%  proc'd: 689 (17477 Gflop/s)   errors: 0   temps: 60 C \n",
		"100.0%  proc'd: 954 (17478 Gflop/s)   errors: 0   temps: 61 C \n",
	}
	summaryFraming := "\tSummary at:   Tue Dec 22 12:27:10 PM CST 2026\n\n" +
		"\tSummary at:   Tue Dec 22 12:27:17 PM CST 2026\n\n"
	check := func(label, got string) {
		t.Helper()
		if strings.Contains(got, "\r") {
			t.Fatalf("%s 输出残留 CR: %q", label, got)
		}
		if got != want {
			t.Fatalf("%s 输出 = %q, want %q", label, got, want)
		}
		for _, line := range sampledLines {
			if !strings.Contains(got, line) {
				t.Errorf("%s 输出缺少采样行 %q", label, line)
			}
		}
		if !strings.Contains(got, summaryFraming) {
			t.Errorf("%s 输出未保留 Summary 与空行: %q", label, got)
		}
	}

	check("一次性写入", runProgress(t, realGPUBurnStream, true))

	for i := 1; i < len(realGPUBurnStream); i++ {
		check("切分偏移", runProgress(t, realGPUBurnStream, true, i))
	}

	splits := make([]int, 0, len(realGPUBurnStream)-1)
	for i := 1; i < len(realGPUBurnStream); i++ {
		splits = append(splits, i)
	}
	check("逐字节写入", runProgress(t, realGPUBurnStream, true, splits...))
}

func TestProgressPreservesNonProgressCRWithContent(t *testing.T) {
	if got, want := runProgress(t, "plain\rtext\n", true), "plain\rtext\n"; got != want {
		t.Errorf("输出 = %q, want %q", got, want)
	}
	if got, want := runProgress(t, "plain\rtext\n", false), "plain\rtext\n"; got != want {
		t.Errorf("Close(false) 输出 = %q, want %q", got, want)
	}
}

func TestProgressNormalizesProgressLine(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "leading_whitespace_preserved",
			input: "  25.0%\r",
			want:  "  25.0%\n",
		},
		{
			name:  "trailing_text_and_spaces_preserved",
			input: "0.0%\r 50.0%  extra text  \r",
			want:  "0.0%\n 50.0%  extra text  \n",
		},
		{
			name:  "zero_precision_preserved",
			input: "0%\r100.00%\r",
			want:  "0%\n100.00%\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runProgress(t, tc.input, true); got != tc.want {
				t.Errorf("输出 = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestProgressCRLFTerminatedLines(t *testing.T) {
	if got, want := runProgress(t, "0.0%\r\n25.0%\r\n100.0%\r\n", true), "0.0%\n25.0%\n100.0%\n"; got != want {
		t.Errorf("进度 CRLF 输出 = %q, want %q", got, want)
	}
	if got, want := runProgress(t, "hello\r\nworld\n", true), "hello\r\nworld\n"; got != want {
		t.Errorf("非进度 CRLF 输出 = %q, want %q", got, want)
	}
}

func TestProgressCloseIdempotentAndRejectsWrites(t *testing.T) {
	var out bytes.Buffer
	w := (GPUBurn{}).WrapStdout(&out)
	if _, err := w.Write([]byte("0.0%\r25.0%\r")); err != nil {
		t.Fatalf("Write error = %v", err)
	}
	if err := progressClose(t, w, true); err != nil {
		t.Fatalf("Close(true) error = %v", err)
	}
	const want = "0.0%\n25.0%\n"
	if got := out.String(); got != want {
		t.Fatalf("输出 = %q, want %q", got, want)
	}
	if err := progressClose(t, w, true); err != nil {
		t.Fatalf("第二次 Close(true) error = %v", err)
	}
	if err := progressClose(t, w, false); err != nil {
		t.Fatalf("第三次 Close(false) error = %v", err)
	}
	if got := out.String(); got != want {
		t.Errorf("幂等 Close 后输出 = %q, want %q", got, want)
	}
	n, err := w.Write([]byte("100.0%\r"))
	if err == nil {
		t.Fatalf("Close 后 Write 应返回错误")
	}
	if n != 0 {
		t.Errorf("Close 后 Write 返回 n=%d, want 0", n)
	}
	if got := out.String(); got != want {
		t.Errorf("Close 后写入改变了输出 = %q, want %q", got, want)
	}
}

type failingProgressWriter struct {
	err error
}

func (w failingProgressWriter) Write(p []byte) (int, error) {
	return 0, w.err
}

func TestProgressWriteErrorPropagates(t *testing.T) {
	writeErr := errors.New("disk full")
	w := (GPUBurn{}).WrapStdout(failingProgressWriter{err: writeErr})
	if _, err := w.Write([]byte("0.0%\r")); err == nil || !errors.Is(err, writeErr) {
		t.Errorf("Write error = %v, want errors.Is(_, %v)", err, writeErr)
	}

	w2 := (GPUBurn{}).WrapStdout(failingProgressWriter{err: writeErr})
	if _, err := w2.Write([]byte("plain")); err != nil {
		t.Fatalf("缓冲未终结片段时不应写出: %v", err)
	}
	if err := progressClose(t, w2, true); err == nil || !errors.Is(err, writeErr) {
		t.Errorf("Close error = %v, want errors.Is(_, %v)", err, writeErr)
	}
}
