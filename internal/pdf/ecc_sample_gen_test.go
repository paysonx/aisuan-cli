package pdf

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestGenerateEightGPUECCSamplePDF 临时生成 8 GPU 构造数据样张，仅用于验收。
func TestGenerateEightGPUECCSamplePDF(t *testing.T) {
	out := strings.TrimSpace(os.Getenv("ECC_SAMPLE_OUT"))
	if out == "" {
		t.Skip("未设置 ECC_SAMPLE_OUT")
	}
	in := fullInput()
	headers := []string{"ECC 参数"}
	for i := 0; i < 8; i++ {
		headers = append(headers, fmt.Sprintf("GPU%d %02x:00.0", i, 1+2*i))
	}
	rows := sampleECCRows()
	// 补充少量计数示例，展示 tabular 数字对齐与异常计数。
	for i, val := range []string{"0", "2", "12", "0", "0", "3", "0", "0"} {
		rows[8][1+i] = val
	}
	rows[9][4] = "1"
	rows[15][4] = "1"
	rows[18][5] = "1"
	in.Hardware = []HardwareSection{{
		Module: "gpu",
		Status: "正常（ok）",
		Tables: []HardwareTable{{
			Title:   "首次 ECC 查询列表（collect-1，nvidia-smi -q -d ECC）",
			Headers: headers,
			Rows:    rows,
			ECCGrid: true,
		}},
	}}
	in.SecondECC = ECCListTable{
		Title:   "表 4-2 二次采集 ECC 查询列表（collect-2，nvidia-smi -q -d ECC）",
		Headers: headers,
		Rows:    rows,
		Note:    "ECC 查询列表取自 collect-2/report.json 的 GPU 采集记录，与 CLI `aisuan gpu ecc` 展示一致：每行一个 ECC 参数（保留分组与缩进层级），每列一张 GPU；设备返回的 N/A、Not Supported 等原值照实展示，未采集到显示“-”。",
	}
	if err := Render(out, in); err != nil {
		t.Fatalf("Render error = %v", err)
	}
}
