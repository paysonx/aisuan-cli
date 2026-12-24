#!/usr/bin/env bash
# 一键复现 CLI 验收证据：构建二进制 → 命令矩阵 → 性能对比 → ttyd 录屏与截图 → mp4。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
REPO="$(cd "$ROOT/../.." && pwd)"
BIN="/tmp/aisuan-cli-accept/aisuan"
TTYD_PORT="${TTYD_PORT:-7693}"
TTYD_SESSION="${TTYD_SESSION:-aisuan-cli-video}"
RAW_DIR="/tmp/aisuan-cli-accept/raw"

mkdir -p "$ROOT/results" "$ROOT/captures" "$ROOT/videos" "$RAW_DIR"

echo "== 1/5 构建验收二进制 =="
(cd "$REPO" && go build -o "$BIN" ./cmd/aisuan)

echo "== 2/5 运行 12 条命令验收矩阵 =="
AISUAN_BIN="$BIN" bash "$ROOT/scripts/run_commands.sh" >/dev/null
cat "$ROOT/results/summary.tsv"

echo "== 3/5 性能对比（文本 vs JSON） =="
python3 "$ROOT/scripts/bench.py" "$BIN"

echo "== 4/5 启动 ttyd 并录制终端视频/截图 =="
tmux kill-session -t "$TTYD_SESSION" 2>/dev/null || true
rm -f "$RAW_DIR"/*.webm
tmux new-session -d -s "$TTYD_SESSION" \
  "env PATH=/tmp/aisuan-cli-accept:\$PATH ttyd -i 127.0.0.1 -p $TTYD_PORT -W -t fontSize=14 bash --norc -i"
for _ in $(seq 1 30); do
  if curl -fsS "http://127.0.0.1:$TTYD_PORT/" >/dev/null 2>&1; then
    break
  fi
  sleep 0.3
done
python3 "$ROOT/scripts/record_cli.py" --raw "$RAW_DIR" --captures "$ROOT/captures"
tmux kill-session -t "$TTYD_SESSION" 2>/dev/null || true

echo "== 5/5 转码视频 =="
WEBM="$RAW_DIR/cli-acceptance.webm"
if [ -f "$WEBM" ]; then
  ffmpeg -y -loglevel error -i "$WEBM" -c:v libx264 -pix_fmt yuv420p -movflags +faststart \
    "$ROOT/videos/cli-acceptance.mp4"
  echo "生成 $ROOT/videos/cli-acceptance.mp4"
else
  echo "未找到录屏文件 $WEBM" >&2
  exit 1
fi

echo "完成：截图 $(ls "$ROOT/captures"/*.png | wc -l) 张，结果文件 $(ls "$ROOT/results" | wc -l) 个。"
