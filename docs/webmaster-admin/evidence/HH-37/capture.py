"""Run with Python Playwright, Go and Chromium. Reuse TestHH34Ops without editing Go sources."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

out = Path(__file__).resolve().parent


def run_fixture():
    service = out.parents[3] / "services/core-engine"
    test = service / "cmd/core-engine/hh34_ops_test.go"
    body = test.read_text(encoding="utf-8")
    marker = 'if os.Getenv("HH34_BROWSER") == "1" {'
    assert body.count(marker) == 1
    hook = '''cmd37 := exec.Command("python", "-B", filepath.Join(os.Getenv("HH37_DIR"), "capture.py"), srv.URL)
    cmd37.Stdout, cmd37.Stderr = os.Stdout, os.Stderr
    must(cmd37.Run())
    '''
    with tempfile.TemporaryDirectory(dir=out) as tmp:
        fixture = Path(tmp) / "fixture.go"
        fixture.write_text(body.replace(marker, hook + marker), encoding="utf-8")
        overlay = Path(tmp) / "overlay.json"
        overlay.write_text(json.dumps({"Replace": {str(test): str(fixture)}}), encoding="utf-8")
        subprocess.run(["go", "test", "-overlay", str(overlay), "./cmd/core-engine",
                        "-run", "^TestHH34Ops$", "-count=1", "-v"], cwd=service, check=True,
                       env=dict(os.environ, HH37_DIR=str(out), HH34_BROWSER="0"))


if len(sys.argv) == 1:
    run_fixture()
    sys.exit()

from playwright.sync_api import sync_playwright, expect

base = sys.argv[1]
assert base.startswith("http://127.0.0.1:") and os.environ["HH37_DIR"] == str(out)
with sync_playwright() as pw:
    browser = pw.chromium.launch(headless=True)
    page = browser.new_page(viewport={"width": 1440, "height": 950}, timezone_id="Asia/Shanghai")
    page.set_default_timeout(5000)
    page.route("**/*", lambda r: r.continue_() if r.request.url.startswith(base + "/") else r.abort())
    errors = []
    page.on("pageerror", lambda e: errors.append(str(e)))

    def snap(name):
        page.screenshot(path=out / (name + ".png"), animations="disabled")
        for selector in ("#mainScroll", "dialog[open] .modal-body", ".topbar"):
            for region in page.locator(selector).all():
                assert region.evaluate("e=>e.scrollWidth<=e.clientWidth+1"), (name, selector)

    page.goto(base + "/admin/?tab=overview")
    page.fill("#gateUsername", "ops_root")
    page.fill("#gatePassword", "Test#2026!")
    page.click("#gateLoginBtn")
    expect(page.locator("[data-ops]")).to_have_count(12)
    expect(page.locator('#mainNav [aria-current=page]')).to_have_count(1)
    page.wait_for_selector(".toast-item", state="hidden", timeout=7000)
    page.mouse.move(0, 0)
    if os.environ.get("HH37_PLANS") == "1":
        page.click('[data-tab="plans"]')
        page.wait_for_selector("#billingCatalogBody tr")
        page.wait_for_selector("#financeRows table")
        for width in (925, 390, 821, 1120, 1440):
            page.set_viewport_size({"width": width, "height": 920})
            page.locator("#saveBillingBtn").scroll_into_view_if_needed()
            sizes = page.evaluate("""() => Array.from(document.querySelectorAll(
                'html,body,#mainScroll,.tab-pane.active,[data-pane=plans] .split-2-1 > .panel'
            ), el => [el.id || el.className || el.tagName, el.scrollWidth - el.clientWidth])""")
            print(width, sizes, flush=True)
            assert all(dx == 0 for _, dx in sizes), width
            table = page.locator(".table-wrap").filter(has=page.locator("#billingCatalogBody"))
            assert table.evaluate("""e => {
                e.scrollLeft = e.scrollWidth;
                const end = e.querySelector("th:last-child").getBoundingClientRect();
                const visible = end.right <= e.getBoundingClientRect().right + 1;
                e.scrollLeft = 0;
                return visible;
            }""")
            if width == 925:
                snap("plans-925")
        assert not errors, errors
        browser.close()
        sys.exit()
    snap("overview")
    toggle = page.locator(".nav-caption button").nth(1)
    toggle.press("Enter")
    expect(page.locator('[data-tab="users"]')).to_be_hidden()
    toggle.press("Space")
    expect(toggle).to_have_attribute("aria-expanded", "true")
    for summary in page.locator("#superOverview .panel > details > summary").all():
        summary.press("Enter")
        assert summary.evaluate("e=>e.parentElement.open")
        summary.press("Enter")
    page.click('[data-tab="users"]')
    page.wait_for_selector("[data-user-row]")
    expect(page.locator('[data-tab="users"]')).to_have_attribute("aria-current", "page")
    snap("users")
    page.click('[data-tab="features"]')
    page.click('[data-edit-feature="cut.tts"]')
    page.wait_for_selector("#draftName")
    snap("editor")
    page.set_viewport_size({"width":925, "height":820})
    page.locator("#featureTabs button").nth(4).click()
    page.wait_for_selector("#priceBase")
    snap("pricing-925")
    page.set_viewport_size({"width":390, "height":844})
    snap("pricing-mobile")
    page.keyboard.press("Escape")
    snap("features-mobile")
    page.click("#mobileMenuBtn")
    expect(page.locator("#mobileMenuBtn")).to_have_attribute("aria-expanded", "true")
    expect(page.locator("#mainNav .active")).to_be_focused()
    snap("menu-mobile")
    page.keyboard.press("Escape")
    expect(page.locator("#mobileMenuBtn")).to_be_focused()
    page.click("#mobileMenuBtn")
    page.click('[data-tab="overview"]')
    page.wait_for_selector("[data-ops]")
    expect(page.locator("#sidebar")).to_have_attribute("inert", "")
    snap("overview-mobile")
    page.set_viewport_size({"width":925, "height":900})
    page.click("#themeToggleBtn")
    expect(page.locator("html")).to_have_attribute("data-theme", "night")
    snap("overview-night-925")
    page.click("#switchServerBtn")
    page.fill("#gateUsername", "ops_ai")
    page.fill("#gatePassword", "Test#2026!")
    page.click("#gateLoginBtn")
    page.click("#opsPriorityAction")
    expect(page.locator("#opsDetailTitle")).to_contain_text("异常任务")
    page.click("#opsBack")
    expect(page.locator('[data-ops="failed"]')).to_be_focused()
    expect(page.locator("[data-ops]")).to_have_count(2)
    assert not errors, errors
    browser.close()
    print("HH37 OK: 1440, 925, 390, day/night, keyboard and navigation")
