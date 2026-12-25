#!/usr/bin/env python3
"""录制 AISUAN TUI 验收视频。

前置：本机 ttyd 已在 http://127.0.0.1:7683/ 提供 TUI。推荐用
  scripts/ttyd-wrapper.sh 启动，它传入 --root <隔离的临时 root> 并在按 q
  退出后打印退出码、保持终端 30 秒，便于录到退出画面。
由 Playwright Chromium 通过真实终端键盘事件操作 TUI，并录制桌面视频。
脚本会按场景把截图写入 captures/，原始 webm 写入 raw/ 供 ffmpeg 转码。
"""
import argparse
import shutil
from pathlib import Path

from playwright.sync_api import sync_playwright

BASE_URL = "http://127.0.0.1:7683/"

HTML = """<!doctype html><html><head><meta charset="utf-8"><style>
html,body{margin:0;width:100%;height:100%;background:#0b1016;font-family:"WenQuanYi Zen Hei","Droid Sans Fallback",sans-serif;overflow:hidden}
#hdr{height:64px;box-sizing:border-box;padding:10px 22px;background:linear-gradient(90deg,#0d1117 0%,#161b22 100%);border-bottom:1px solid #30363d;display:flex;align-items:center;gap:16px;color:#e6edf3}
#badge{background:#1f883d;color:white;font-weight:700;font-size:14px;padding:5px 10px;border-radius:5px;letter-spacing:.4px;white-space:nowrap}
#clip-title{font-size:21px;font-weight:700;letter-spacing:.2px;white-space:nowrap}
#clip-sub{font-size:14px;color:#8b949e;margin-left:auto;text-align:right}
iframe{display:block;width:1440px;height:836px;border:0;background:#0d1117}
</style></head><body>
<div id="hdr"><span id="badge">AISUAN TUI 验收</span><span id="clip-title"></span><span id="clip-sub"></span></div>
<iframe src="__BASE__"></iframe></body></html>"""


class Session:
    def __init__(self, browser, raw_dir, captures_dir, raw_root):
        self.raw_dir = Path(raw_dir)
        self.raw_dir.mkdir(parents=True, exist_ok=True)
        self.captures_dir = Path(captures_dir)
        self.captures_dir.mkdir(parents=True, exist_ok=True)
        self.browser = browser
        self.context = browser.new_context(
            viewport={"width": 1440, "height": 900},
            record_video_dir=str(self.raw_dir),
            record_video_size={"width": 1440, "height": 900},
        )
        self.page = self.context.new_page()
        self.page.set_content(HTML.replace("__BASE__", BASE_URL), wait_until="load")
        frame = None
        for _ in range(120):
            frames = [f for f in self.page.frames if BASE_URL in f.url]
            if frames:
                frame = frames[0]
                break
            self.page.wait_for_timeout(100)
        if frame is None:
            raise RuntimeError("ttyd iframe did not load")
        frame.wait_for_selector(".xterm-screen", timeout=10000)
        self.page.wait_for_timeout(1800)
        frame.locator(".xterm-screen").click(position={"x": 300, "y": 200})
        self.page.wait_for_timeout(300)
        self.raw_root = Path(raw_root)

    def header(self, title, sub=""):
        self.page.evaluate(
            "([t, s]) => { document.getElementById('clip-title').textContent = t; "
            "document.getElementById('clip-sub').textContent = s; }",
            [title, sub],
        )

    def sub(self, sub):
        self.page.evaluate(
            "(s) => { document.getElementById('clip-sub').textContent = s; }", sub
        )

    def press(self, key, wait=0.0):
        self.page.keyboard.press(key)
        if wait:
            self.page.wait_for_timeout(int(wait * 1000))

    def type(self, text, wait=0.0):
        self.page.keyboard.type(text, delay=90)
        if wait:
            self.page.wait_for_timeout(int(wait * 1000))

    def hold(self, seconds):
        self.page.wait_for_timeout(int(seconds * 1000))

    def shot(self, name):
        self.page.screenshot(path=str(self.captures_dir / name))

    def finish(self, raw_name):
        video = self.page.video
        self.context.close()
        target = self.raw_dir / raw_name
        video.save_as(str(target))
        print(f"[recorded] {target}", flush=True)


def clip1(browser, args):
    """五入口主菜单、交付流程、系统信息 CPU/GPU/NVLink。"""
    s = Session(browser, args.raw, args.captures, args.root)
    title = "01 · 五入口主菜单、交付流程与系统信息"
    s.header(title, "主菜单展示 5 个入口：交付流程 / 测试工具 / 系统信息 / 历史日志 / 退出")
    s.hold(2.2)
    s.shot("01-main-menu.png")

    s.sub("按 d → 进入交付流程（保留原 Z1–Z6 六分区）")
    s.press("d")
    s.hold(2.6)
    s.shot("02-delivery-flow.png")

    s.sub("按 Esc → 返回五入口主菜单")
    s.press("Escape")
    s.hold(1.0)

    s.sub("按 s → 进入系统信息（9 个独立硬件页面）")
    s.press("s")
    s.hold(2.0)
    s.shot("03-system-menu.png")

    s.sub("Enter 打开“处理器 CPU”（只读查询本机硬件）")
    s.press("Enter")
    s.hold(3.2)
    s.shot("04-cpu-info.png")
    s.hold(1.6)

    s.sub("Esc 返回，按 j 将光标移到“GPU 显卡 ▸”")
    s.press("Escape")
    s.hold(0.3)
    for _ in range(4):
        s.press("j", 0.22)
    s.hold(1.6)
    s.shot("05-gpu-selected.png")

    s.sub("Enter 进入 GPU 子菜单：基础信息 / NVLink / 互联拓扑 / P2P / ECC")
    s.press("Enter")
    s.hold(2.4)
    s.shot("06-gpu-submenu.png")

    s.sub("Enter 打开 GPU 基础信息（nvidia-smi 只读查询）")
    s.press("Enter")
    s.hold(3.0)
    s.shot("07-gpu-basic.png")
    s.hold(2.6)

    s.sub("Esc 返回，按 j 选择“NVLink 链路状态”后 Enter")
    s.press("Escape")
    s.hold(0.3)
    s.press("j", 0.25)
    s.press("Enter")
    s.hold(3.0)
    s.shot("08-gpu-nvlink.png")
    s.hold(2.8)

    s.sub("Esc 逐级返回：GPU 子菜单 → 系统信息 → 主菜单")
    s.press("Escape")
    s.hold(0.35)
    s.press("Escape")
    s.hold(0.35)
    s.press("Escape")
    s.hold(1.8)
    s.shot("09-main-returned.png")
    s.finish("01-main-delivery-system.webm")


def clip2(browser, args):
    """历史日志只读浏览、测试工具表单校验、退出。"""
    s = Session(browser, args.raw, args.captures, args.root)
    title = "02 · 历史日志、测试工具校验与退出"
    s.header(title, "按 l 进入历史日志")
    s.hold(1.8)

    s.press("l")
    s.hold(1.8)
    s.shot("10-history-menu.png")

    s.sub("Enter 打开“历史运行”列表（读取状态文件）")
    s.press("Enter")
    s.hold(3.2)
    s.shot("11-runs-list.png")

    s.sub("Enter 查看 run 001 详情：六分区状态、说明与产物清单")
    s.press("Enter")
    s.hold(3.8)
    s.shot("12-run-detail.png")

    s.sub("PgDn 查看产物清单（全部只读列出）")
    s.press("PageDown")
    s.hold(2.2)
    s.shot("13-run-detail-artifacts.png")

    s.sub("Esc 返回列表，再 Esc 返回历史日志，按 j 选择“压测任务”")
    s.press("Escape")
    s.hold(0.35)
    s.press("Escape")
    s.hold(0.35)
    s.press("j", 0.25)

    s.sub("Enter 打开压测任务列表（只读读取任务 JSON）")
    s.press("Enter")
    s.hold(3.0)
    s.shot("14-tasks-list.png")

    s.sub("Enter 查看任务详情：参数、退出码、日志/证据路径与 run.log 尾部")
    s.press("Enter")
    s.hold(3.5)
    s.shot("15-task-detail.png")

    s.sub("Enter 打开任务日志查看器（只读 run.log，共 51 行）")
    s.press("Enter")
    s.hold(2.6)
    s.shot("16-task-log.png")

    s.sub("PgUp 向上滚动日志")
    s.press("PageUp")
    s.hold(0.35)
    s.press("PageUp")
    s.hold(2.2)
    s.shot("17-task-log-top.png")

    s.sub("Esc 返回任务列表 → Esc 返回历史日志 → Esc 返回主菜单")
    s.press("Escape")
    s.hold(0.35)
    s.press("Escape")
    s.hold(0.35)
    s.press("Escape")
    s.hold(1.0)

    s.sub("按 t 进入测试工具（5 个工具入口）")
    s.press("t")
    s.hold(2.3)
    s.shot("18-tools-menu.png")

    s.sub("Enter 打开 GPU Burn 参数表单（仅演示校验，不启动压测）")
    s.press("Enter")
    s.hold(3.0)
    s.shot("19-gpuburn-form.png")

    s.sub("Enter 编辑“GPU 编号”，输入非法值 abc")
    s.press("Enter")
    s.hold(0.35)
    s.type("abc", 0.5)
    s.press("Enter")
    s.hold(0.8)

    s.sub("按 j 移到“开始测试”，Enter 触发校验")
    for _ in range(5):
        s.press("j", 0.22)
    s.hold(0.5)
    s.press("Enter")
    s.hold(3.0)
    s.shot("20-validation-error.png")

    s.sub("Esc 返回工具列表 → Esc 返回主菜单 → 按 q 退出 TUI（观察退出码）")
    s.press("Escape")
    s.hold(0.6)
    s.press("Escape")
    s.hold(0.9)
    s.press("q")
    s.hold(1.2)
    s.shot("21-after-quit.png")
    s.hold(0.5)
    s.finish("02-history-tools-exit.webm")


def clip3(browser, args):
    """系统信息 9 类硬件巡检（含 GPU 5 个子页）。"""
    s = Session(browser, args.raw, args.captures, args.root)
    title = "03 · 系统信息九类硬件巡检（只读）"
    s.header(title, "主菜单按 s 进入系统信息：9 类硬件各自独立查询")
    s.hold(1.8)
    s.press("s")
    s.hold(2.0)

    items = [
        ("cpu", "处理器 CPU"),
        ("memory", "内存 Memory"),
        ("disk", "磁盘 Disk"),
        ("network", "网络 Network"),
        ("gpu", "GPU 显卡 ▸"),
        ("bmc", "BMC 管理控制器"),
        ("raid", "RAID 阵列"),
        ("oem", "OEM 厂商信息"),
        ("psu", "电源 PSU"),
    ]
    subitems = [
        ("basic", "GPU 基础信息"),
        ("nvlink", "NVLink 链路状态"),
        ("topology", "GPU 互联拓扑"),
        ("p2p", "P2P 通信矩阵"),
        ("ecc", "ECC 错误统计"),
    ]
    for pos, (key, label) in enumerate(items):
        if key == "gpu":
            s.sub(f"第 {pos + 1}/9 项：{label}（Enter 进入 GPU 子菜单）")
            s.press("Enter")
            s.hold(1.6)
            s.shot("22-gpu-submenu.png")
            for sub_pos, (sub_key, sub_label) in enumerate(subitems):
                s.header(title, f"GPU 子菜单 {sub_pos + 1}/5：{sub_label}（只读查询）")
                s.press("Enter")
                s.hold(2.8)
                s.shot(f"23-gpu-{sub_key}.png")
                s.hold(1.1)
                if sub_pos < len(subitems) - 1:
                    s.press("Escape")
                    s.hold(0.3)
                    s.press("j", 0.25)
            s.press("Escape")
            s.hold(0.3)
            s.press("Escape")
            s.hold(0.3)
            s.header(title, f"第 {pos + 1}/9 项：{label} 完成，继续下一项")
        else:
            s.sub(f"第 {pos + 1}/9 项：{label}（Enter 只读查询）")
            s.press("Enter")
            s.hold(2.9)
            s.shot(f"24-hardware-{key}.png")
            s.hold(1.2)
            s.press("Escape")
            s.hold(0.3)
        if pos < len(items) - 1:
            s.press("j", 0.25)

    s.sub("Esc 返回五入口主菜单；巡检过程中未写入任何状态文件")
    s.press("Escape")
    s.hold(1.8)
    s.shot("25-after-hardware-sweep.png")
    s.finish("03-hardware-sweep.webm")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--raw", default="/tmp/aisuan-tui-video/raw")
    parser.add_argument("--captures", default="/root/cli-aisuan/acceptance/tui-acceptance/captures")
    parser.add_argument("--root", default="/tmp/aisuan-tui-video/root")
    parser.add_argument("--only", default="1,2,3")
    args = parser.parse_args()
    only = {x.strip() for x in args.only.split(",") if x.strip()}
    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True, args=["--no-sandbox", "--disable-dev-shm-usage"])
        try:
            if "1" in only:
                clip1(browser, args)
            if "2" in only:
                clip2(browser, args)
            if "3" in only:
                clip3(browser, args)
        finally:
            browser.close()


if __name__ == "__main__":
    main()
