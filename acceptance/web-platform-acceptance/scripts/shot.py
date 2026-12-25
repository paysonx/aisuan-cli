import os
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

    page.goto(BASE + "/", wait_until="networkidle")
    page.wait_for_timeout(800)
    page.screenshot(path=os.path.join(OUT, "01-login.png"))

    page.get_by_label("用户名").fill("admin")
    page.get_by_label("密码").fill("admin123")
    page.get_by_role("button", name="登录").click()
    page.wait_for_timeout(1800)
    page.screenshot(path=os.path.join(OUT, "02-dashboard.png"))

    page.goto(BASE + "/#/nodes", wait_until="networkidle")
    page.wait_for_timeout(1200)
    page.screenshot(path=os.path.join(OUT, "03-nodes.png"))

    page.goto(BASE + "/#/presets", wait_until="networkidle")
    page.wait_for_timeout(1200)
    page.screenshot(path=os.path.join(OUT, "04-presets.png"))

    page.goto(BASE + "/#/audit", wait_until="networkidle")
    page.wait_for_timeout(1200)
    page.screenshot(path=os.path.join(OUT, "05-audit.png"))

    page.goto(BASE + "/#/users", wait_until="networkidle")
    page.wait_for_timeout(1200)
    page.screenshot(path=os.path.join(OUT, "06-users.png"))

    page.goto(BASE + "/#/nodes/srv-gpu-001/delivery", wait_until="networkidle")
    page.wait_for_timeout(1500)
    page.screenshot(path=os.path.join(OUT, "07-node-delivery.png"))

    page.goto(BASE + "/#/tasks", wait_until="networkidle")
    page.wait_for_timeout(1200)
    page.screenshot(path=os.path.join(OUT, "08-tasks.png"))

    browser.close()
    print("screenshots written to", OUT)
