"""Only run through TestHH16Pricing with its temporary database."""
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
    page.fill('#gateUsername', 'price_root')
    page.fill('#gatePassword', 'Test#2026!')
    page.click('#gateLoginBtn')
    edit = page.locator('[data-edit-feature="cut.tts"]')
    edit.click()
    section(page, '定价与用户试算')
    expect(page.locator('#priceRevision')).to_have_text("1")
    expect(page.locator('#priceBase')).to_have_value('7')
    expect(page.locator('#serviceMicros0')).to_have_value('6')
    expect(page.locator('#schemeMicros0')).to_have_value('5')
    page.fill('#memberMicros0', '4.123456')
    page.fill('#promoPrice', '4.5')
    page.fill('#promoStart', '2020-01-01T00:00')
    page.fill('#promoEnd', '2099-01-01T00:00')
    page.click('#featureSave')
    expect(page.locator('#priceRevision')).to_have_text('2')
    page.fill('#quoteUser', sys.argv[2])
    page.select_option('#quoteScheme','fixture.voice')
    page.fill('#quoteUnits','1.5')
    page.click('#quoteForm button')
    result = page.locator('#quoteResult')
    expect(result).to_contain_text('预览合计 6.185184 积分')
    for text in ['模型覆盖价','方案覆盖价','会员固定价','活动候选价','未扣费']:
        expect(result).to_contain_text(text)
    page.click('#featureClose')
    page.goto(base + '/admin/?legacy=1&tab=features&featureId=cut.tts')
    section(page, '定价与用户试算')
    expect(page.locator('#memberMicros0')).to_have_value('4.123456')
    page.fill('#promoPrice', '0')
    page.click('#featureSave')
    expect(page.locator('#priceRevision')).to_have_text('3')
    page.fill('#quoteUser',sys.argv[2])
    page.click('#quoteForm button')
    expect(result).to_contain_text('预览合计 0 积分')
    page.click('#featureClose')
    page.goto(base + '/admin/?legacy=1&tab=applications')
    page.click('[data-edit-feature="cut.music.lx"]')
    section(page, '定价与用户试算')
    expect(page.locator('#featureDetail')).to_contain_text('免费项目')
    expect(page.locator('#priceForm')).to_have_count(0)
    assert not errors, errors
    browser.close()
