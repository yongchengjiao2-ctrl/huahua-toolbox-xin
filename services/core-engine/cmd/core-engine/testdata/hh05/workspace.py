"""HH-06 uses the HH-05 local Chromium harness with temporary account IDs."""
from playwright.sync_api import expect


def check_workspace(page, out, login, logout, uid, order, merchant):
    search = page.locator('#userSearchInput')
    rows = page.locator('[data-user-row]')
    records = page.locator('#workspaceRecords')

    def find(value, number=False):
        search.fill(value)
        if number:
            search.press('Enter')
            expect(page.locator('#lookupState')).to_contain_text('匹配 1 人')
        expect(rows).to_have_count(1)
        expect(rows.first).to_have_attribute('data-user-row',uid)

    def section(key, marker):
        page.click(f'#cfgModal [data-section="{key}"]')
        expect(records).to_contain_text(marker)
        assert 'PRIVATE' not in records.inner_text()

    for term in [uid, 'trace_client', '青竹用户']:
        find(term)
    for term in [order, merchant, 'task-006']:
        find(term, True)
    rows.first.locator('.user-name').click()
    expect(records).to_contain_text(uid)
    section('logins','device-006')
    section('wallet','¥2.00')
    section('ledger','管理员发放')
    section('orders',merchant)
    expect(records).to_contain_text(order)
    page.screenshot(path=out/'orders.png')
    section('tasks','task-006')
    expect(records).to_contain_text('未记录')
    for key, focus in [('bugs','bugRp_'),('contact','tktRp_'),('support','supInput')]:
        section('contact','公开公告样本')
        if key=='bugs':
            page.screenshot(path=out/'conversations.png')
        page.click(f'[data-jump="{key}"]')
        expect(page.locator(f'[id^="{focus}"]').first).to_be_focused()
        if key=='support':
            expect(page.locator('#supActiveTitle')).to_contain_text('青竹用户')
        page.go_back()
        expect(search).to_have_value('task-006')
        rows.first.locator('.user-name').click()
    section('contact','公开公告样本')
    page.click('[data-jump="announcements"]')
    page.wait_for_selector('[data-pane="announcements"].active')
    page.go_back()
    search.fill('task-lost')
    expect(page.locator('#lookupState')).to_contain_text('未关联有效用户')
    expect(rows).to_have_count(0)
    search.fill('empty_user')
    rows.first.locator('.user-name').click()
    section('wallet','余额未记录')
    section('tasks','暂无任务记录')
    section('orders','暂无充值订单记录')
    page.click('#cfgModalCancel')
    logout()
    page.set_viewport_size({'width':390,'height':844})
    login('nav_support','#users')
    find(merchant, True)
    rows.first.locator('.user-name').click()
    section('tasks','task-006')
    assert records.evaluate('el=>el.scrollWidth<=el.clientWidth')
    page.screenshot(path=out/'task-mobile.png')
    section('contact','反馈样本')
    expect(page.locator('[data-jump="announcements"]')).to_have_count(0)
    page.click('#cfgModalCancel')
    logout()
    login('nav_finance','#users')
    find('青竹用户')
    rows.first.locator('.user-name').click()
    section('contact','无权查看')
    expect(page.locator('[data-jump]')).to_have_count(0)
    section('orders',merchant)
