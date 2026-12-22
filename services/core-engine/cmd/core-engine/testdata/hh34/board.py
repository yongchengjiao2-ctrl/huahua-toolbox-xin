"""Run only against TestHH34Ops. All accounts, orders and messages are synthetic."""
from pathlib import Path
import os
import sys
import tempfile
from playwright.sync_api import sync_playwright, expect

base, merchant, folder = sys.argv[1:]
assert base.startswith("http://127.0.0.1:")
out = Path(folder).resolve()
if os.environ.get("HH35_RUN") == "1":
    assert Path(tempfile.gettempdir()).resolve() in out.parents
else:
    assert out == Path(__file__).resolve().parents[6] / "docs/webmaster-admin/evidence/HH-34"
out.mkdir(parents=True, exist_ok=True)
with sync_playwright() as pw:
    browser = pw.chromium.launch(headless=True)
    page = browser.new_page(viewport={"width": 1440, "height": 950}, timezone_id="Asia/Shanghai")
    page.set_default_timeout(5000)
    page.route("**/*", lambda r: r.continue_() if r.request.url.startswith(base + "/") else r.abort())
    errors = []
    page.on("pageerror", lambda e: errors.append(str(e)))

    def login(role):
        page.goto(base + "/admin/?legacy=1&tab=overview")
        page.fill("#gateUsername", "ops_" + role)
        page.fill("#gatePassword", "Test#2026!")
        page.click("#gateLoginBtn")
        page.wait_for_selector("[data-ops]")
        assert page.eval_on_selector("#mainScroll","e => e.scrollWidth === e.clientWidth"), role

    def snap(name):
        page.screenshot(path=str(out / (name + ".png")), animations="disabled")

    login("root")
    cards = page.locator("[data-ops]")
    expect(cards).to_have_count(12)
    expect(page.locator('[data-ops="cash"]')).to_contain_text("¥30.00")
    expect(page.locator('[data-ops="pending"]')).to_contain_text("1")
    snap("overview")
    for key in cards.evaluate_all("els=>els.map(e=>e.dataset.ops)"):
        card = page.locator('[data-ops="%s"]' % key)
        value = card.locator("strong").inner_text()
        assert ":" in card.locator(".kpi-foot").inner_text()
        card.click()
        expect(page.locator("#opsDetailTitle")).to_contain_text(value)
        count = int(page.locator("#opsPages").inner_text().split("匹配 ")[1].split(" 条")[0])
        expect(page.locator(".ops-row")).to_have_count(min(count,20))
        if key == "pending":
            expect(page.locator("#opsRows")).to_contain_text(merchant)
            page.fill("#opsSearch", "not-in-list")
            expect(page.locator(".ops-row")).to_have_count(0)
            page.fill("#opsSearch", merchant)
            expect(page.locator(".ops-row")).to_have_count(1)
            snap("pending")
            page.click("[data-ops-row]")
            expect(page.locator("#cfgModalBody")).to_contain_text(merchant)
            page.click("#cfgModalClose")
        page.click("#opsBack")
    page.click('[data-ops="cash"]')
    page.click('[data-ops-row]')
    expect(page.locator("#financeSummary")).to_contain_text("实收 ¥30.00")
    expect(page.locator("#financeNumber")).not_to_have_value("")
    page.click('[data-tab="overview"]')
    page.wait_for_selector("[data-ops]")
    page.set_viewport_size({"width":390,"height":844})
    assert page.eval_on_selector("#mainScroll","e => e.scrollWidth === e.clientWidth"), "root narrow layout"
    for role, keys in {"support":"users members active support","content":"news","ai":"tasks failed",
                       "release":"downloads releases","finance":"users members active cash issues pending"}.items():
        page.evaluate("localStorage.clear();sessionStorage.clear()")
        page.context.clear_cookies()
        login(role)
        assert set(cards.evaluate_all("els=>els.map(e=>e.dataset.ops)")) == set(keys.split()), role
        expect(page.locator("#superOverview")).to_be_hidden()
    snap("finance-mobile")
    page.click("#opsFirst")
    expect(page.locator("#cfgModalBody")).to_contain_text(merchant)
    assert page.eval_on_selector("#cfgModalBody","e => e.scrollWidth === e.clientWidth")
    snap("review-mobile")
    page.select_option("#reviewAction", "reject")
    page.fill("#rejectReason","隔离演练，无真实收款")
    page.click("#cfgModalSave")
    expect(page.locator('[data-ops="pending"] strong')).to_have_text("0")
    expect(page.locator('[data-ops="cash"] strong')).to_have_text("¥30.00")
    snap("reviewed-mobile")
    assert not errors, errors
    browser.close()
    print("HH34 browser OK: 12 details, 5 scoped roles, pending review and refresh, 390px")
