#!/usr/bin/env python3
"""录制 CLI 标准验收视频与关键步骤截图。

前置：ttyd 已在 http://127.0.0.1:7693/ 提供只读演示 shell，且 PATH 包含验收二进制：
  tmux new-session -d -s aisuan-cli-video \
    "env PATH=/tmp/aisuan-cli-accept:$PATH ttyd -i 127.0.0.1 -p 7693 -W \
     -t fontSize=14 bash --norc -i"

脚本通过 Playwright Chromium 向真实终端发送键盘输入，逐条执行 12 条命令的
验收场景，保存截图到 captures/ 并将原始 webm 写入临时目录供 ffmpeg 转码。
"""
import argparse
from pathlib import Path

from playwright.sync_api import sync_playwright

BASE_URL = "http://127.0.0.1:7693/"

HTML = """<!doctype html><html><head><meta charset="utf-8"><style>
html,body{margin:0;width:100%;height:100%;background:#0b1016;font-family:"WenQuanYi Zen Hei","Droid Sans Fallback",sans-serif;overflow:hidden}
#hdr{height:64px;box-sizing:border-box;padding:10px 22px;background:linear-gradient(90deg,#0d1117 0%,#161b22 100%);border-bottom:1px solid #30363d;display:flex;align-items:center;gap:16px;color:#e6edf3}
#badge{background:#1f6feb;color:white;font-weight:700;font-size:14px;padding:5px 10px;border-radius:5px;letter-spacing:.4px;white-space:nowrap}
#clip-title{font-size:20px;font-weight:700;letter-spacing:.2px;white-space:nowrap}
#clip-sub{font-size:14px;color:#8b949e;margin-left:auto;text-align:right}
iframe{display:block;width:1440px;height:836px;border:0;background:#0d1117}
</style></head><body>
<div id="hdr"><span id="badge">AISUAN CLI 验收</span><span id="clip-title"></span><span id="clip-sub"></span></div>
<iframe src="__BASE__"></iframe></body></html>"""

STEPS = [
    ("01-root-help", "01 · 全局约定与帮助", "aisuan --help", 1.8),
    ("02-presets-add-json", "02 · presets add --json", "aisuan presets add '{\"name\":\"demo\",\"tools\":[{\"name\":\"gpuburn\",\"duration\":120}]}' --json", 1.6),
    ("03-stress-prep-json", "03 · stress-prep 非交互 --json", "aisuan stress-prep --mock --preset demo --json --machine-id cli-accept-demo | python3 -m json.tool --no-ensure-ascii", 1.8),
    ("04-flow-status-text", "04 · flow status 文本输出", "aisuan flow status --machine-id cli-accept-demo", 1.6),
    ("05-flow-status-json", "05 · flow status --json", "aisuan flow status --json --machine-id cli-accept-demo | python3 -m json.tool --no-ensure-ascii", 1.8),
    ("06-gpu-info-json", "06 · gpu info --mock --json", "aisuan gpu info --mock --json --machine-id cli-accept-demo | head -c 700; echo", 1.6),
    ("07-collect-json", "07 · collect --mock --json（合法 JSON 校验）", "aisuan collect --mock --json --machine-id cli-accept-demo | python3 -c 'import json,sys; d=json.load(sys.stdin); print(\"mode:\",d[\"mode\"],\"modules:\",len(d[\"modules\"]),\"schema:\",d[\"schema_version\"])'; echo \"exit=${PIPESTATUS[0]}\"", 2.0),
    ("08-second-collect-json", "08 · second-collect --json", "aisuan second-collect --json --machine-id cli-accept-demo | python3 -m json.tool --no-ensure-ascii | head -25; echo \"exit=${PIPESTATUS[0]}\"", 2.2),
    ("09-review-json", "09 · review 非交互 --verdict/--json", "aisuan review --verdict pass --reason 验收演示 --json --machine-id cli-accept-demo | python3 -m json.tool --no-ensure-ascii", 1.8),
    ("10-report-mock-rejected", "10 · report 拒绝 mock 数据（退出码 1，错误走 stderr）", "aisuan report --json --machine-id cli-accept-demo; echo \"exit=$?\"", 1.8),
    ("11-error-stderr", "11 · 参数错误写 stderr，退出码 1", "aisuan --cpu --memory; echo \"exit=$?\"", 1.6),
    ("12-machine-id-isolation", "12 · --machine-id 覆盖与状态隔离", "aisuan flow status --json --machine-id node-07 | head -c 420; echo", 1.6),
    ("13-agent-print-unit", "13 · agent --print-unit --json", "aisuan agent --print-unit --json --server http://10.0.0.1:8080 | head -c 720; echo", 1.6),
    ("14-verbose-stderr", "14 · --verbose 诊断写 stderr，不污染 stdout", "aisuan presets list --json --verbose >/dev/null", 1.4),
    ("15-agent-once-fail-json", "15 · agent --once --json 失败事件", "timeout 8 aisuan agent --once --json --server http://127.0.0.1:9; echo \"exit=$?\"", 2.0),
]


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--raw", default="/tmp/aisuan-cli-accept/raw")
    parser.add_argument("--captures", default=str(Path(__file__).resolve().parent.parent / "captures"))
    args = parser.parse_args()
    Path(args.raw).mkdir(parents=True, exist_ok=True)
    Path(args.captures).mkdir(parents=True, exist_ok=True)

    with sync_playwright() as pw:
        browser = pw.chromium.launch(headless=True)
        context = browser.new_context(
            viewport={"width": 1440, "height": 900},
            record_video_dir=args.raw,
            record_video_size={"width": 1440, "height": 900},
        )
        page = context.new_page()
        page.set_content(HTML.replace("__BASE__", BASE_URL), wait_until="load")
        frame = None
        for _ in range(120):
            frames = [f for f in page.frames if BASE_URL in f.url]
            if frames:
                frame = frames[0]
                break
            page.wait_for_timeout(100)
        if frame is None:
            raise RuntimeError("ttyd iframe did not load")
        frame.wait_for_selector(".xterm-screen", timeout=15000)
        page.wait_for_timeout(1500)
        frame.locator(".xterm-screen").click(position={"x": 300, "y": 200})
        page.wait_for_timeout(300)
        # 清屏并等待 shell 提示符稳定。
        page.keyboard.type("clear", delay=30)
        page.keyboard.press("Enter")
        page.wait_for_timeout(600)

        for name, title, command, wait in STEPS:
            page.evaluate(
                "([t]) => { document.getElementById('clip-title').textContent = t; }",
                [title],
            )
            page.keyboard.type(command, delay=12)
            page.wait_for_timeout(250)
            page.keyboard.press("Enter")
            page.wait_for_timeout(int(wait * 1000))
            page.screenshot(path=str(Path(args.captures) / f"{name}.png"))
            print(f"[captured] {name}", flush=True)

        page.wait_for_timeout(800)
        video = page.video
        context.close()
        target = Path(args.raw) / "cli-acceptance.webm"
        video.save_as(str(target))
        print(f"[recorded] {target}", flush=True)
        browser.close()


if __name__ == "__main__":
    main()
