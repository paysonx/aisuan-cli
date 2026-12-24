#!/usr/bin/env bash
# 逐条执行 12 条命令的验收矩阵，记录 stdout/stderr/退出码，便于复现与审计。
set -u

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BIN="${AISUAN_BIN:-/tmp/aisuan-cli-accept/aisuan}"
OUT="$ROOT/results"
MID="cli-accept-demo"

mkdir -p "$OUT"
rm -f "$OUT"/*.stdout "$OUT"/*.stderr "$OUT"/*.code "$OUT"/summary.tsv

# 隔离本次验收使用的交付运行目录与状态文件（只清理本演示 machine-id）。
rm -rf "/var/lib/aisuan/delivery/$MID"
rm -f "/var/lib/aisuan/state/delivery-$MID.json"

run_case() {
  name="$1"; shift
  "$@" >"$OUT/$name.stdout" 2>"$OUT/$name.stderr"
  code=$?
  printf '%s\n' "$code" >"$OUT/$name.code"
  printf '%s\n' "$*" >"$OUT/$name.argv"
}

run_case 01_root_help "$BIN" --help
run_case 02_check_tools_json "$BIN" check-tools --json --machine-id "$MID"
run_case 03_precheck_json "$BIN" precheck --json --machine-id "$MID"
run_case 04_collect_mock_json "$BIN" collect --mock --json --machine-id "$MID"
run_case 05_presets_list_json "$BIN" presets list --json
run_case 05b_presets_add_json "$BIN" presets add '{"name":"demo","tools":[{"name":"gpuburn","duration":120}]}' --json
run_case 06_stress_prep_json "$BIN" stress-prep --mock --preset demo --json --machine-id "$MID"
run_case 07_gpu_info_mock_json "$BIN" gpu info --mock --json --machine-id "$MID"
run_case 08_flow_status_json "$BIN" flow status --json --machine-id "$MID"
run_case 09_review_json "$BIN" review --verdict pass --reason "验收演示" --json --machine-id "$MID"
run_case 10_second_collect_json "$BIN" second-collect --json --machine-id "$MID"
run_case 11_report_mock_rejected_json "$BIN" report --json --machine-id "$MID"
run_case 12_task_list_json "$BIN" task list --json
run_case 13_agent_print_unit_json "$BIN" agent --print-unit --json --server http://127.0.0.1:8080
run_case 14_error_streams "$BIN" --cpu --memory
run_case 15_machine_id_override "$BIN" flow status --json --machine-id node-07
run_case 16_output_flag "$BIN" presets list --json --output "$OUT/output-flag.json"
run_case 17_verbose_diagnostic "$BIN" presets list --json --verbose
run_case 18_flow_status_text "$BIN" flow status --machine-id "$MID"

printf 'case\texit\tstdout_bytes\tstderr_bytes\tjson_valid\tschema_version\targv\n' >"$OUT/summary.tsv"
for f in "$OUT"/*.stdout; do
  name="$(basename "$f" .stdout)"
  code="$(cat "$OUT/$name.code" 2>/dev/null || echo -)"
  out_bytes="$(wc -c <"$f")"
  err_bytes="$(wc -c <"$OUT/$name.stderr" 2>/dev/null || echo 0)"
  json_valid="-"
  schema="-"
  case "$name" in
    *json*|15_machine_id_override*|16_output_flag*)
      parse="$(python3 - "$f" <<'PY'
import json, sys
try:
    with open(sys.argv[1], encoding="utf-8") as fh:
        data = json.load(fh)
    if isinstance(data, dict):
        print("yes\t" + str(data.get("schema_version", "-")))
    else:
        print("yes\t-")
except Exception:
    print("no\t-")
PY
)"
      json_valid="$(printf '%s' "$parse" | cut -f1)"
      schema="$(printf '%s' "$parse" | cut -f2)"
      ;;
  esac
  argv="$(cat "$OUT/$name.argv" 2>/dev/null || true)"
  printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "$name" "$code" "$out_bytes" "$err_bytes" "$json_valid" "$schema" "$argv" >>"$OUT/summary.tsv"
done

cat "$OUT/summary.tsv"
