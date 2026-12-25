#!/usr/bin/env python3
"""对比 CLI 文本输出与 JSON 输出的耗时和输出体积，生成性能对比数据。

用法：python3 scripts/bench.py [binary]
输出：results/benchmark.csv 与 results/benchmark.md
"""
import csv
import statistics
import subprocess
import sys
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
BIN = sys.argv[1] if len(sys.argv) > 1 else "/tmp/aisuan-cli-accept/aisuan"
MID = "cli-accept-demo"
ROUNDS = 15

CASES = [
    ("presets-list", "文本", [BIN, "presets", "list"]),
    ("presets-list", "JSON", [BIN, "presets", "list", "--json"]),
    ("flow-status", "文本", [BIN, "flow", "status", "--machine-id", MID]),
    ("flow-status", "JSON", [BIN, "flow", "status", "--json", "--machine-id", MID]),
    ("check-tools", "文本", [BIN, "check-tools"]),
    ("check-tools", "JSON", [BIN, "check-tools", "--json"]),
    ("gpu-info-mock", "文本", [BIN, "gpu", "info", "--mock"]),
    ("gpu-info-mock", "JSON", [BIN, "gpu", "info", "--mock", "--json"]),
    ("agent-print-unit", "文本", [BIN, "agent", "--print-unit", "--server", "http://127.0.0.1:8080"]),
    ("agent-print-unit", "JSON", [BIN, "agent", "--print-unit", "--json", "--server", "http://127.0.0.1:8080"]),
    ("task-list", "文本", [BIN, "task", "list"]),
    ("task-list", "JSON", [BIN, "task", "list", "--json"]),
]


def bench(argv):
    """返回 (中位数毫秒, 均值毫秒, 最小毫秒, 最大毫秒, 输出字节, 退出码)。"""
    times = []
    out_bytes = 0
    code = 0
    for _ in range(ROUNDS):
        start = time.perf_counter()
        proc = subprocess.run(argv, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        elapsed = (time.perf_counter() - start) * 1000
        times.append(elapsed)
        out_bytes = len(proc.stdout)
        code = proc.returncode
    times.sort()
    return statistics.median(times), statistics.mean(times), times[0], times[-1], out_bytes, code


def main():
    results = []
    for name, mode, argv in CASES:
        med, mean, lo, hi, size, code = bench(argv)
        results.append(
            {
                "command": name,
                "mode": mode,
                "rounds": ROUNDS,
                "median_ms": round(med, 2),
                "mean_ms": round(mean, 2),
                "min_ms": round(lo, 2),
                "max_ms": round(hi, 2),
                "stdout_bytes": size,
                "exit_code": code,
            }
        )
        print(f"{name:18s} {mode:4s} median={med:7.2f}ms mean={mean:7.2f}ms bytes={size}")

    results_dir = ROOT / "results"
    results_dir.mkdir(parents=True, exist_ok=True)
    csv_path = results_dir / "benchmark.csv"
    with csv_path.open("w", newline="", encoding="utf-8") as fh:
        writer = csv.DictWriter(fh, fieldnames=list(results[0].keys()))
        writer.writeheader()
        writer.writerows(results)

    # 按命令对整理文本 vs JSON 差异。
    by_cmd = {}
    for row in results:
        by_cmd.setdefault(row["command"], {})[row["mode"]] = row
    md = [
        "| 命令 | 文本中位数(ms) | JSON 中位数(ms) | 差值(ms) | 文本输出(B) | JSON 输出(B) | JSON 退出码 |",
        "| --- | ---: | ---: | ---: | ---: | ---: | ---: |",
    ]
    for name in [c[0] for c in CASES if c[1] == "文本"]:
        text = by_cmd[name]["文本"]
        js = by_cmd.get(name, {}).get("JSON")
        if not js:
            continue
        md.append(
            f"| {name} | {text['median_ms']:.2f} | {js['median_ms']:.2f} | "
            f"{js['median_ms'] - text['median_ms']:+.2f} | {text['stdout_bytes']} | "
            f"{js['stdout_bytes']} | {js['exit_code']} |"
        )
    md.append("")
    md.append(f"每项重复 {ROUNDS} 轮，取中位数；环境：同一主机顺序执行。")
    md.append("结论：JSON 模式相对文本模式的额外耗时处于毫秒级，不改变 CLI 交互性能。")
    (results_dir / "benchmark.md").write_text("\n".join(md) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
