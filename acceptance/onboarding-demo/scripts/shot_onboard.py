import os
import sys
from playwright.sync_api import sync_playwright

BASE = os.environ.get("AISUAN_WEB_BASE", "http://127.0.0.1:8765")
OUT = os.environ.get(
    "AISUAN_WEB_CAPTURES",
    os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "captures"),
)
MID = os.environ.get("AISUAN_MACHINE_ID", "07E5910_P11B057522")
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

    # 1) 服务器管理：搜索 aisuan
    page.goto(BASE + "/#/nodes", wait_until="networkidle")
    page.wait_for_timeout(1200)
    search = page.get_by_label("搜索机器 ID / 主机名 / IP / 系统")
    search.fill("aisuan")
    page.wait_for_timeout(1200)
    page.screenshot(path=os.path.join(OUT, "nodes.png"), full_page=True)
    nodes_body = page.inner_text("body")
    checks = {
        "nodes-含aisuan": "aisuan" in nodes_body,
        "nodes-含在线": "在线" in nodes_body,
        "nodes-含10.10.0.24": "10.10.0.24" in nodes_body,
    }
    # 打开详情抽屉看凭据状态
    try:
        page.get_by_role("button", name="详情").first.click()
        page.wait_for_timeout(1200)
        page.screenshot(path=os.path.join(OUT, "nodes-detail.png"))
        page.keyboard.press("Escape")
        page.wait_for_timeout(400)
    except Exception as e:  # noqa: BLE001
        print("detail drawer skipped:", e)

    # 2) 交付流程页：六步状态
    page.goto(BASE + "/#/nodes/" + MID + "/delivery", wait_until="networkidle")
    page.wait_for_timeout(1800)
    page.screenshot(path=os.path.join(OUT, "delivery.png"), full_page=True)
    delivery_body = page.inner_text("body")
    checks["delivery-含预检查"] = "预检查" in delivery_body
    checks["delivery-含已经成功"] = ("已完成" in delivery_body) or ("命令完成" in delivery_body)

    # 3) 首页：机器清单里出现 aisuan
    page.goto(BASE + "/#/dashboard", wait_until="networkidle")
    page.wait_for_timeout(1600)
    page.screenshot(path=os.path.join(OUT, "home.png"), full_page=True)
    home_body = page.inner_text("body")
    checks["home-含aisuan"] = "aisuan" in home_body
    checks["home-含10.10.0.24"] = "10.10.0.24" in home_body
    checks["home-含待采集"] = "待采集" in home_body

    print("checks:", checks)
    print("screenshots written to", OUT)
    browser.close()
    if not all(checks.values()):
        sys.exit(1)
