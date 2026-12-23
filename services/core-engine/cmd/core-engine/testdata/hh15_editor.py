"""Only run through TestHH15FeatureEditor with its temporary database."""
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
    page.fill('#gateUsername', 'feature_root')
    page.fill('#gatePassword', 'Test#2026!')
    page.click('#gateLoginBtn')
    edit = page.locator('[data-edit-feature="cut.tts"]')
    edit.click()
    names = ['基本信息', '入口与资源', '定价与用户试算', '配置检查与接口检测', '发布中心']
    for name in names:
        expect(page.locator('#featureDialog summary').filter(has_text=name)).to_have_count(1)
    section(page, '基本信息')
    page.fill('#draftName', '隔离配音')
    page.fill('#draftSort', '0')
    page.check('#draftHidden')
    page.click('#featureSave')
    expect(page.locator('#featureMessage')).to_contain_text('已保存')
    # AI 功能不再有「在 AI 设置中查看」按钮：关掉后从功能管理打开，两处是同一份草稿
    page.click('#featureClose')
    page.goto(base + '/admin/?legacy=1&tab=features&featureId=cut.tts')
    expect(page.locator('[data-pane="features"]')).to_have_class('tab-pane active')
    section(page, '基本信息')
    expect(page.locator('#draftName')).to_have_value('隔离配音')
    expect(page.locator('#draftHidden')).to_be_checked()
    expect(page.locator('#draftSort')).to_have_value('0')
    detail = page.locator('#featureDetail')
    section(page, '入口与资源')
    expect(detail).to_contain_text('right.tts')
    expect(detail).to_contain_text('测试配音')
    expect(detail).to_contain_text('测试声音方案')
    section(page, '定价与用户试算')
    expect(page.locator('#priceForm')).to_be_visible()
    expect(detail).to_contain_text('3 积分')
    section(page, '配置检查与接口检测')
    page.click('#checkFeature')
    expect(detail).to_contain_text('校验通过')
    release = section(page, '发布中心')
    expect(release).to_contain_text('当前修订 0')
    expect(page.locator('[data-launch]')).to_be_disabled()
    page.click('#featureClose')
    page.goto(base + '/admin/?legacy=1&tab=applications')
    first = page.locator('#featureRows tr').first
    expect(first).to_have_attribute('data-feature-id','cut.tts')
    expect(first).to_contain_text('已停用')
    edit.click()
    section(page, '基本信息')
    page.fill('#draftName','二次修改')
    page.uncheck('#draftHidden')
    page.fill('#draftSort','9999')
    page.click('#featureSave')
    expect(page.locator('#featureIdentity')).to_contain_text('v2')
    expect(page.locator('#draftName')).to_have_value('二次修改')
    expect(page.locator('#draftHidden')).not_to_be_checked()
    page.click('#featureClose')
    page.reload()
    expect(page.locator('#featureRows tr').last).to_have_attribute('data-feature-id','cut.tts')
    expect(page.locator('#featureRows tr').last).to_contain_text('二次修改')
    assert not errors, errors
    browser.close()
