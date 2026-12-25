# ECC 查询列表表格样式验收

本目录记录 ECC 查询列表（首次 `collect-1` 与二次采集 `collect-2`）按“1 个行标题列 + 8 个 GPU 数据列”网格重排后的样张与截图。

## 布局参数与行为

- 首列固定占版心 20%（实测内容宽 `widths[0] - 左右内边距`），8 个 GPU 列位各占版心 10%；最多同时展示 8 列，超过 8 张 GPU 时多出的 GPU 列等分 80% 版心。
- 1 GPU 时表格总宽仍为 20% + 10% = 30% 版心，剩余列位留白；GPU 数据列不会吃掉未使用的宽度。
- 单行数据行高 19pt，两行数据行高 31pt（`2 × 12pt 行距 + 7pt 垂直内边距`）；表头与两行字段行行高一致。
- 行标题左对齐、最多两行、优先按空白/括号/复合词语义断行；超长标签（如“累计不可纠正 SRAM 错误来源（Aggregate）”）先保持语义两行，必要时对该行标题逐级缩小字号而不溢出到 GPU 列。
- GPU 数据列统一居中、使用等宽拉丁字体，数字 `0/1/2/3/12` 等宽对齐；`N/A`、`Not Supported`、`No`、`-` 保持原值。
- 表题、表头与首行数据同页；剩余空间不足时整体移到下一页；跨页时重复表头且不拆分单行；表头单元格 `GPU0 01:00.0` 折为两行不压列。
- 表尾与下一节之间保留留白；二次采集 ECC 表下方的说明与表格之间保留间距。

相关实现：`internal/pdf/ecc_grid.go`、`internal/pdf/font.go`（嵌入 `DejaVuSansMono`）、`internal/pdf/render.go`、`internal/pdf/hardware.go`。

## 样张

| 文件 | 来源 | 页数 | 大小 | 说明 |
| --- | --- | --- | --- | --- |
| `sample-1gpu-report.pdf` | 真机 1 GPU（RTX 5060 Ti，机器 ID `accept-e2e-5060ti`，run 002） | 14 | 636487 B | 首次 ECC 在第二章 GPU 基本信息下；二次 ECC 在第四章表 4-2（第 11~12 页，跨页重复表头） |
| `sample-8gpu-report.pdf` | 8 GPU 构造数据样张 | 6 | 120369 B | 首次 ECC 在第 2 页；二次 ECC 在第 4~5 页（跨页重复表头），含不同 ECC 计数值、`Not Supported`、`No` 等示例 |

对应截图（110 DPI，`pdftoppm -r 110 -png`）：

- `preview-1gpu/page-03.png`：1 GPU 首次 ECC 表（页面顶部、表题/表头/首行同页）。
- `preview-1gpu/page-11.png`：1 GPU 第四章复查 GPU 与二次 ECC 表（表头 `GPU0 01:00.0` 两行）。
- `preview-1gpu/page-12.png`：跨页后重复表头并继续余下行，无单行拆分。
- `preview-8gpu/page-2.png`：8 GPU 首次 ECC 列表，满版心 9 列等宽，计数值等宽居中。
- `preview-8gpu/page-4.png`：8 GPU 第四章二次 ECC 表前半部分。
- `preview-8gpu/page-5.png`：跨页重复表头后的剩余行与表下说明、Xid 记录。

## 复现命令

```sh
go build -o /tmp/aisuan-ecc ./cmd/aisuan
/tmp/aisuan-ecc --machine-id accept-e2e-5060ti report --run 002 --json
cp /var/lib/aisuan/delivery/accept-e2e-5060ti/002/report.pdf acceptance/ecc-table/sample-1gpu-report.pdf

ECC_SAMPLE_OUT=$PWD/acceptance/ecc-table/sample-8gpu-report.pdf \
  go test ./internal/pdf -run TestGenerateEightGPUECCSamplePDF -count=1

pdftoppm -r 110 -png acceptance/ecc-table/sample-1gpu-report.pdf /tmp/ecc1/page
pdftoppm -r 110 -png acceptance/ecc-table/sample-8gpu-report.pdf /tmp/ecc8/page
```

## 自动化测试

- `internal/pdf/ecc_grid_test.go`：列宽 20% / 10% 与 8 GPU 槽位、1 GPU 总宽 30%、单/双行行高、表头两行折行、语义断行与超长标签缩字、1 GPU 与 8 GPU 跨页重复表头、表题/表头/首行同页迁移。
- 已有测试同步更新：`internal/pdf/pdf_test.go`（五章结构与第四章复查 GPU ECC 表渲染）、`internal/cli/report_cmd_test.go` / `hardware_tables_test.go`。
- 全量回归：`go test ./...` 全部通过（`internal/cli`、`internal/pdf`、`internal/gfserver` 等）。
