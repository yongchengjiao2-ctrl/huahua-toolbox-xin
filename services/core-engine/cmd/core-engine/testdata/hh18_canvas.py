"""Only run through TestHH18Canvas with its temporary database."""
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
    page.goto(base + '/admin/?legacy=1&tab=applications')
    page.fill('#gateUsername', 'canvas_root')
    page.fill('#gatePassword', 'Test#2026!')
    page.click('#gateLoginBtn')
    rows = page.locator('#canvasRows tr')
    expect(rows).to_have_count(6)
    expect(rows.filter(has_text='canvas.graph')).to_contain_text('graph.dag')
    expect(rows.filter(has_text='canvas.image')).to_contain_text('未接入')
    rows.filter(has_text='canvas.audio').locator('button').click()
    expect(page.locator('#serviceMicros0')).to_have_value('2')
    page.fill('#quoteUser', sys.argv[2])
    page.click('#quoteForm button')
    expect(page.locator('#quoteResult')).to_contain_text('预览合计 2 积分')
    expect(page.locator('#quoteResult')).to_contain_text('画布开发中')
    page.click('#closeCanvasPrice')
    page.click('[data-edit-feature="cut.tts"]')
    section(page, '定价与用户试算')
    expect(page.locator('#serviceMicros0')).to_have_value('6')
    assert not errors, errors
    browser.close()
