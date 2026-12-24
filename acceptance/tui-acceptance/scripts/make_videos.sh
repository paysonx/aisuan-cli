#!/bin/bash
# 将录制的原始 webm 转成便于播放的 H.264 MP4。
set -euo pipefail
RAW_DIR=${1:-/tmp/aisuan-tui-video/raw}
OUT_DIR=${2:-$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)/videos}
mkdir -p "$OUT_DIR"
for name in 01-main-delivery-system 02-history-tools-exit 03-hardware-sweep; do
  ffmpeg -y -hide_banner -loglevel error \
    -i "$RAW_DIR/$name.webm" \
    -c:v libx264 -preset medium -crf 20 -pix_fmt yuv420p \
    -movflags +faststart -an "$OUT_DIR/$name.mp4"
  echo "converted $OUT_DIR/$name.mp4"
done
