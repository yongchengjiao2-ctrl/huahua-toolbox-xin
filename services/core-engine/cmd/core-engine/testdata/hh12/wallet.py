"""Only run against TestHH12Browser's temporary BuildApp."""
import sys
from datetime import datetime, timedelta, timezone
from playwright.sync_api import sync_playwright, expect

base = sys.argv[1]
assert base.startswith('http://127.0.0.1:')
errors = []
with sync_playwright() as pw:
    browser = pw.chromium.launch(headless=True)

    def isolated():
        p = browser.new_page(timezone_id="Asia/Shanghai")
        p.set_default_timeout(4500)
        p.route("**/*", lambda r: r.continue_() if r.request.url.startswith(base + '/') else r.abort())
        p.on('pageerror', lambda e: errors.append(str(e)))
        p.on('dialog', lambda d: d.accept())
        p.on('response', lambda r: print(r.status, r.url.split('?')[0]) if r.status >= 400 else None)
        return p

    def login(name):
        p = isolated()
        p.goto(base + '/website/')
        p.click('#authBtn')
        p.fill('#loginAccount', name)
        p.fill('#loginPassword', 'Test#2026!')
        p.click('#doLoginBtn')
        p.wait_for_selector('#authBtn.logged-in')
        p.click('#authBtn')
        return p

    a = login('wallet_a')
    a.click('#authGoPay')
    a.click('#checkoutCard [data-plan="pack_30"]')
    a.click('#checkoutCard [data-pay="manual"]')
    a.click('#createLiveOrderBtn')
    expect(a.locator('#checkoutCard')).to_contain_text('Test Admin')
    a.click('#checkoutCard [data-manual-action="report"]')
    expect(a.locator('#checkoutCard')).to_contain_text('待核实')
    a.click('#checkoutCard [data-co-close]')
    a.click('#authBtn')
    a.click('[data-acc-tab="orders"]')
    expect(a.locator('#authModal')).to_contain_text('待核实')
    expect(a.locator('.bill-summary')).to_contain_text('¥0.00')
    a.context.set_offline(True)

    f = isolated()
    f.goto(base + '/admin/?tab=plans')
    f.fill('#gateUsername', 'nav_finance')
    f.fill('#gatePassword', 'Test#2026!')
    f.click('#gateLoginBtn')
    expect(f.locator('#financeSummary')).to_contain_text('待核实 1 笔')
    f.click('#reviewQueue [data-review]')
    f.select_option('#receiptChannel', 'alipay')
    f.fill('#receiptTrade', 'HH12-A')
    day = (datetime.now(timezone(timedelta(hours=8))) - timedelta(days=1)).date().isoformat()
    f.fill('#receiptTime', day + 'T12:00')
    f.fill('#receiptAmount', '30.00')
    f.check('#receiptChecked')
    f.click('#cfgModalSave')
    expect(f.locator('#financeSummary')).to_contain_text('待核实 0 笔')
    f.fill('#grantTargetUser', 'wallet_a')
    f.select_option('#grantKind', 'promotion')
    f.fill('#grantPoints', '2.125')
    f.fill('#grantNote', 'HH12 fixture')
    f.click('#submitGrantBtn')
    expect(f.locator('#changeResult')).to_contain_text('432.125')
    f.fill('#financeDay', day)
    f.fill('#financeUser', 'wallet_a')
    f.select_option('#financeChannel', 'alipay')
    f.fill('#financeNumber', 'HH12-A')
    f.click('#financeSearch')
    expect(f.locator('#financeSummary')).to_contain_text('实收 ¥30.00')
    expect(f.locator('#financeRows')).to_contain_text('HH12-A')
    expect(f.locator('#financeRows tbody tr')).to_have_count(1)
    f.fill('#financeUser', 'wallet_b')
    f.click('#financeSearch')
    expect(f.locator('#financeRows')).to_contain_text('暂无匹配记录')
    expect(f.locator('#financeSummary')).to_contain_text('实收 ¥0.00')
    f.click('#financeReset')
    expect(f.locator('#financeRows')).to_contain_text('432.125')

    a.context.set_offline(False)
    expect(a.locator('.bill-summary')).to_contain_text('¥30.00')
    a.click('[data-bill-filter="ledgers"]')
    expect(a.locator('#authModal')).to_contain_text('432.125')
    a.click('[data-acc-tab="overview"]')
    expect(a.locator('#authModal')).to_contain_text('432.125 积分')
    b = login('wallet_b')
    b.click('[data-acc-tab="orders"]')
    expect(b.locator('.bill-summary')).to_contain_text('¥0.00')
    expect(b.locator('#authModal')).not_to_contain_text('432.125')
    assert not errors, errors
    browser.close()