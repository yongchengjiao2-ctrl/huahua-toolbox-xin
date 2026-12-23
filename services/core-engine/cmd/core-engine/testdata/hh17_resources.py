"""Only run through TestHH17Resources with its temporary database."""
import sys
from playwright.sync_api import expect, sync_playwright

from legacy_editor import section

base = sys.argv[1]
assert base.startswith('http://127.0.0.1:')
with sync_playwright() as pw:
    browser = pw.chromium.launch(headless=True)
    page = browser.new_page(viewport={'width': 1280, 'height': 840})
    page.set_default_timeout(5000)
    errors = []
    page.on('pageerror', lambda e: errors.append(str(e)))
    page.route('**/*', lambda route: route.continue_() if route.request.url.startswith(base + '/') else route.abort())
    page.goto(base + '/admin/?legacy=1&tab=media')
    page.fill('#gateUsername', 'resource_root')
    page.fill('#gatePassword', 'Test#2026!')
    page.click('#gateLoginBtn')
    rows = page.locator('#resourceRows tr')
    page.select_option('#resourceKind', 'template')
    expect(rows).to_have_count(6)
    page.select_option('#resourceKind', 'music')
    page.fill('#resourceSearch', 'music.lx.grass')
    expect(rows).to_have_count(1)
    rows.locator('summary').click()
    expect(rows).to_contain_text('不转云端')
    rows.locator('[data-resource-ref="cut.music.lx"]').click()
    expect(rows).to_have_count(3)
    page.locator('#musicRows [data-op=remove]').first.click()
    dialogs = []

    def cancel(dialog):
        dialogs.append(dialog.message)
        dialog.dismiss()

    page.once('dialog', cancel)
    page.click('#saveChannels')
    expect(page.locator('#channelSummary')).to_have_text('已取消，原资源未变')
    assert 'cut.music.lx' in dialogs[0]
    page.click('#resetChannels')
    expect(page.locator('#musicRows select')).to_have_count(2)
    page.click('[data-goto="announcements"]:visible')
    expect(page.locator('[data-pane="announcements"]')).to_have_class('tab-pane active')
    page.click('[data-tab="applications"]')
    page.click('[data-edit-feature="cut.music.lx"]')
    section(page, '入口与资源')
    expect(page.locator('#featureDetail')).to_contain_text('music.lx.grass')
    assert not errors, errors
    browser.close()
