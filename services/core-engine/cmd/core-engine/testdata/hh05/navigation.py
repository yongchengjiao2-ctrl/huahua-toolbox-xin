"""Headless integration against the local Go fixture only."""
import sys
from pathlib import Path
from playwright.sync_api import expect, sync_playwright

base = sys.argv[1]
assert base.startswith('http://127.0.0.1:')
out = Path(sys.argv[2])
with sync_playwright() as pw:
    browser = pw.chromium.launch(headless=True)
    page = browser.new_page(viewport={"width": 1280, "height": 800})
    page.set_default_timeout(5000)
    page.route("**/*", lambda route: route.continue_() if route.request.url.startswith(base+"/") else route.abort())
    errors = []
    denied = []
    page.on('response',lambda r: denied.append(r.url.split('?')[0]) if r.status == 403 else None)
    page.on('pageerror', lambda error: errors.append(str(error)))
    def login(name, path=''):
        page.goto(base + '/admin/?legacy=1' + path.replace('?', '&', 1))
        page.fill('#gateUsername', name)
        page.fill('#gatePassword', 'Test#2026!')
        page.click('#gateLoginBtn')
        page.wait_for_selector('#adminShell:visible')
    login('nav_root', '?tab=users')
    page.wait_for_selector('[data-user-row]')


    def tab(key):
        if page.viewport_size['width'] < 821:
            page.click('#mobileMenuBtn')
        page.click(f'[data-tab="{key}"]')
        page.wait_for_selector(f'[data-pane="{key}"].active')

    def logout():
        page.click('#switchServerBtn')
        page.wait_for_selector('#authGate:visible')

    if len(sys.argv) == 6:
        from workspace import check_workspace
        check_workspace(page, out, login, logout, *sys.argv[3:])
        assert not errors, errors
        assert not denied, denied
        browser.close()
        sys.exit(0)

    def ai(section):
        # AI 服务现在是侧栏里的一组；窄屏要先打开侧栏
        if page.viewport_size['width'] < 821:
            page.click('#mobileMenuBtn')
        page.click(f'#aiNav [data-ai="{section}"]')

    def channels():
        ai('channels')
        frame = page.locator('#aiChannels iframe')
        expect(frame).to_have_attribute('src', '/api/v1/cut/admin-ui/?embed=1')
        expect(frame.content_frame.locator('#new')).to_be_visible()

    expect(page.locator('.nav-section:visible .nav-caption')).to_have_text([
        '数据','用户管理','AI 服务','财务管理','内容管理','服务管理','系统管理'])
    expect(page.locator('[data-tab="features"]')).to_contain_text('功能管理')
    page.fill('#userSearchInput', 'sample_')
    page.click('#nextUsers')
    assert page.inner_text('#userPage') == '2 / 3'
    page.locator('.user-name').nth(8).scroll_into_view_if_needed()
    y = page.eval_on_selector('#mainScroll','el=>el.scrollTop')
    assert y > 0
    page.locator('.user-name').nth(8).click()
    page.wait_for_selector('#cfgModal[open]')
    page.screenshot(path=out/'details.png')
    page.go_back()
    page.wait_for_selector('#cfgModal',state='hidden')
    assert abs(page.eval_on_selector('#mainScroll','el=>el.scrollTop')-y)<3
    tab('announcements')
    page.go_back()
    page.wait_for_selector('[data-pane="users"].active')
    assert page.input_value('#userSearchInput')=='sample_'
    assert page.inner_text('#userPage')=='2 / 3'
    assert abs(page.eval_on_selector('#mainScroll','el=>el.scrollTop')-y)<3
    page.eval_on_selector('#mainScroll','el=>el.scrollTop=0')
    page.screenshot(path=out/'users.png')
    page.locator('.user-name').first.click()
    page.click('#cfgModal [data-quick-grant]')
    page.wait_for_selector('[data-pane="plans"].active')
    page.wait_for_function("document.querySelector('#grantTargetUser').value.startsWith('sample_')")
    assert not page.locator('#cfgModal').is_visible()
    page.go_back()
    page.wait_for_selector('[data-pane="users"].active')
    page.locator('[data-bill-user]').first.click()
    page.wait_for_url('**/cut/admin-ui/**')
    page.click('header a.btn[href="/admin/?legacy=1"]')
    page.wait_for_selector('[data-user-row]')
    assert page.input_value('#userSearchInput')=='sample_'
    assert page.inner_text('#userPage')=='2 / 3'
    tab('payments')
    page.wait_for_selector('#paymentProvidersCards [data-cfg-open]')
    page.click('[data-goto="login"]')
    page.locator('#oauthCards [data-cfg-open]').first.click()
    page.wait_for_selector('#cfgModal[open]')
    page.keyboard.press('Escape')
    page.wait_for_selector('#cfgModal',state='hidden')
    for key in ['overview','plans','entitlements','media','contact','bugs','support','website','features']:
        tab(key)
    ai('models')
    page.click('#localSkillPreview summary')
    page.click('#skillRun')
    page.wait_for_selector('#cfgModal[open]')
    assert page.inner_text('#cfgModalHint')
    page.click('#cfgModalCancel')
    channels()
    tab('cutBilling')
    page.click('#providerBills')
    page.wait_for_url('**/cut/admin-ui/?view=bills#bills')
    page.go_back()
    page.wait_for_selector('#adminShell:visible')
    assert not errors, errors
    logout()
    page.set_viewport_size({"width": 390,"height":844})
    for role,initial in [('support','support'),('finance','plans'),('content','announcements'),('ai','features'),('release','website')]:
        login('nav_'+role,'#payments')
        page.wait_for_selector(f'[data-pane="{initial}"].active')
        assert page.locator('[data-tab="payments"].hidden').count()==1
        if role=='support':
            tab('users')
            page.locator('.user-name').first.click()
            assert page.locator('[data-u-act], [data-bill-user]').count()==0
            page.screenshot(path=out/'narrow.png')
            page.click('#cfgModalCancel')
            tab('contact')
        if role=='finance':
            page.wait_for_selector('#grantTargetUser')
            tab('users')
        if role=='content':
            page.fill('#annTitle','预览测试')
            page.fill('#annContent','仅在浏览器预览')
            page.click('#annPublishBtn')
            page.wait_for_selector('#cfgModal[open]')
            assert '仅在浏览器预览' in page.inner_text('#cfgModalBody')
            page.click('#cfgModalCancel')
        if role=='ai':
            channels()
            # 侧栏不再单列「提示词偏好」，页面仍可按地址打开
            page.goto(base+'/admin/?legacy=1&tab=prompts')
            expect(page.locator('#aiPreferences [data-el="feature"]')).to_be_visible()
            ai('models')
            expect(page.locator('#featureRows [data-edit-feature]').first).to_be_visible()
            expect(page.locator('[data-tab="cutBilling"].hidden')).to_have_count(1)
        if role=='release':
            page.fill('#relVersion','7.0.1')
            page.set_input_files('#relFile',{'name':'example.zip','mimeType':'application/zip','buffer':b'test-only'})
            page.click('#uploadReleaseBtn')
            page.wait_for_selector('#cfgModal[open]')
            assert '7.0.1' in page.inner_text('#cfgModalBody')
            page.screenshot(path=out/'preview.png')
            page.click('#cfgModalCancel')
            assert not page.locator('#releaseTableBody').get_by_text('7.0.1').count()
        assert page.eval_on_selector('#mainScroll','el=>el.clientWidth === el.scrollWidth'),role
        logout()
    assert not errors, errors
    assert not denied, denied
    page.fill('#gateUsername','sample_01')
    page.fill('#gatePassword','Test#2026!')
    page.click('#gateLoginBtn')
    page.wait_for_selector('#gateMsg:visible')
    assert not page.locator('#adminShell').is_visible()
    assert denied == [base+'/api/v1/webmaster/access'], denied
    browser.close()
