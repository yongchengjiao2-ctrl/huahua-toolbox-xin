"""TestR17RetailLedger only. Block every non-fixture request."""
import csv
import sys
from playwright.sync_api import sync_playwright, expect

base = sys.argv[1]
assert base.startswith("http://127.0.0.1:")
with sync_playwright() as pw:
    browser = pw.chromium.launch(headless=True)
    page = browser.new_page(timezone_id="Asia/Shanghai")
    page.set_default_timeout(10000)
    page.route("**/*", lambda r: r.continue_() if r.request.url.startswith(base + "/") else r.abort())
    page.goto(base + "/admin/?legacy=1&tab=businessReport")
    page.fill("#gateUsername", "quote_root")
    page.fill("#gatePassword", "Test#2026!")
    page.click("#gateLoginBtn")
    page.wait_for_selector("#businessResults > *")
    panel = page.locator("details").filter(has=page.locator("[data-export]"))
    panel.locator("summary").click()
    panel.locator("[name=search]").fill("quote_ro")
    panel.locator("[name=featureId]").fill("cut.copywrite")
    panel.locator("[name=skillId]").fill("talk-clear")
    panel.get_by_text("查询流水", exact=True).click()
    expect(panel.locator("[aria-live]")).to_contain_text("消费 0.5")
    expect(panel.locator("tbody tr")).to_have_count(2)
    expect(panel.locator("tbody")).to_contain_text("asr-old")
    with page.expect_download() as download:
        panel.locator("[data-export]").click()
    with download.value.path().open(encoding="utf-8-sig", newline="") as f:
        data = list(csv.DictReader(f))
    assert len(data) == 2 and sum(int(x["消费微积分"]) for x in data) == 500000
    browser.close()
