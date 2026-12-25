#!/bin/bash
# ttyd 运行包装：执行 TUI 后打印退出码并短暂保持终端，
# 使浏览器端能拍到按 q 退出后的画面，而不是 ttyd 立刻重连出新的 TUI。
set -u
: "${AISUAN_BIN:=/tmp/aisuan-tui-accept/aisuan}"
: "${AISUAN_ROOT:=/tmp/aisuan-tui-video/root}"
: "${AISUAN_MACHINE:=aisuan}"
: "${AISUAN_RUN:=001}"

"$AISUAN_BIN" tui --root "$AISUAN_ROOT" --machine "$AISUAN_MACHINE" --run "$AISUAN_RUN"
code=$?
printf '\n[aisuan tui 已退出，退出码 %d]\n' "$code"
sleep 30
