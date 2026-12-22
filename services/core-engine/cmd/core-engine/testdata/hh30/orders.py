"""Only run with the temporary TestHH30Orders server and synthetic account."""
import sys
from playwright.sync_api import sync_playwright, expect

base, uid, order, task, snapshot = sys.argv[1:]
assert base.startswith('http://127.0.0.1:')
with sync_playwright() as pw:
    browser = pw.chromium.launch(headless=True)
    page = browser.new_page(viewport={"width": 1360, "height": 850})
    page.set_default_timeout(5000)
    page.route("**/*", lambda r: r.continue_() if r.request.url.startswith(base + "/") else r.abort())
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.goto(base + "/admin/?legacy=1&tab=users")
    page.fill("#gateUsername", "trace_root")
    page.fill("#gatePassword", "Test#2026!")
    page.click("#gateLoginBtn")
    search = page.locator('#userSearchInput')
    for key in [order, task]:
        search.fill(key)
        search.press("Enter")
        expect(page.locator("#lookupState")).to_contain_text("匹配 1 人")
        expect(page.locator("[data-user-row]")).to_have_attribute("data-user-row", uid)
    page.click('.user-name')
    page.click('[data-section="cutOrders"]')
    area = page.locator('#workspaceRecords')
    expect(area).to_contain_text("净消费 100 积分")
    amounts = area.locator('[data-order] strong').all_text_contents()
    assert len(amounts) == 4 and all("确认价 %d 积分" % a in v for a, v in zip([15, 15, 20, 50], amounts)), amounts

    def check():
        for value in [snapshot, order, task, "原始标题方案", "title-old", "channel-beta", "receipt-1",
                      "原单价", "50 积分 / 次", "步骤完成", "实际调用", "结算", "结束于"]:
            expect(area).to_contain_text(value)
        assert not any(s in area.inner_text() for s in ["PRIVATE", "新标题", "title-new", "NaN", "Invalid Date"])
    area.locator('[data-order="%s"]' % order).click()
    check()
    page.click('[data-section="ledger"]')
    page.locator('[data-trace="%s"]' % order).first.click()
    check()
    page.click('#cfgModalClose')
    page.click('[data-tab="cutBilling"]')
    page.click('[data-cut-order="%s"]' % order)
    check()
    page.click('#cfgModalClose')
    for key in [task, order]:
        page.fill('#cutOrderFind input', key)
        page.click('#cutOrderFind button')
        check()
        page.click('#cfgModalClose')
    page.click('[data-tab="users"]')
    page.click('[data-bill-user="%s"]' % uid)
    page.get_by_role("button", name="剪辑消费订单", exact=True).click()
    expect(area).to_contain_text("净消费 100 积分")
    expect(area).to_contain_text(uid)
    area.locator('[data-order="%s"]' % order).click()
    check()
    assert not errors, errors
    browser.close()
    print("HH30 browser OK: 50 + 20 + 15 + 15 = 100; lookup, ledger, orders, timeline, calls, snapshot")
