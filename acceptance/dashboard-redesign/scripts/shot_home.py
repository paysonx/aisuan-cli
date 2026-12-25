import os
import sys
from playwright.sync_api import sync_playwright

BASE = os.environ.get("AISUAN_WEB_BASE", "http://127.0.0.1:8765")
OUT = os.environ.get(
    "AISUAN_WEB_CAPTURES",
    os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "captures"),
)
os.makedirs(OUT, exist_ok=True)

with sync_playwright() as p:
    browser = p.chromium.launch(headless=True)
    page = browser.new_page(viewport={"width": 1440, "height": 900})

    page.goto(BASE + "/#/login", wait_until="networkidle")
    page.wait_for_timeout(500)
    page.get_by_label("用户名").fill("admin")
    page.get_by_label("密码").fill("admin123")
    page.get_by_role("button", name="登录").click()
    page.wait_for_timeout(2000)
    print("after login url:", page.url)

    page.goto(BASE + "/#/dashboard", wait_until="networkidle")
    page.wait_for_timeout(1500)
    page.screenshot(path=os.path.join(OUT, "home.png"), full_page=True)

    body = page.inner_text("body")
    checks = {
        "机器清单": "机器清单" in body,
        "系统状态": "系统状态" in body,
        "最近报告": "最近报告" in body,
        "无-操作系统分布": "操作系统分布" not in body,
        "无-交付任务趋势": "交付任务趋势" not in body,
        "无-被测机器总数": "被测机器总数" not in body,
        "无-最新任务动态": "最新任务动态" not in body,
        "未开始=7": body.count("未开始") >= 7,
        "详情按钮=7": page.get_by_role("button", name="详情").count() == 7,
    }
    print("checks:", checks)

    page.get_by_role("button", name="详情").first.click()
    page.wait_for_timeout(1500)
    print("after detail click url:", page.url)
    page.screenshot(path=os.path.join(OUT, "home-detail.png"))
    checks["详情跳转=/nodes/:id/delivery"] = "/nodes/" in page.url and page.url.rstrip("/").endswith("/delivery")
    print("final checks:", checks)

    browser.close()
    if not all(checks.values()):
        sys.exit(1)
    print("screenshots written to", OUT)
