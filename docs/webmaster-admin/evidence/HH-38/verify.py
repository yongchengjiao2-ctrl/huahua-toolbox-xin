from pathlib import Path
import os, sys, tempfile, subprocess, shutil, re
from playwright.sync_api import sync_playwright, expect

out = Path(__file__).resolve().parent
root = out.parents[3]


def run():
    with tempfile.TemporaryDirectory(prefix='hh38-') as tmp:
        work = Path(tmp)
        cmd = work/'services/core-engine/cmd/core-engine'
        (cmd/'testdata').mkdir(parents=True)
        (work/'apps/workspace-web').mkdir(parents=True)
        shutil.copytree(root/'apps/webmaster-admin', work/'apps/webmaster-admin',
                        ignore=shutil.ignore_patterns('node_modules', '.env*'))
        exe = work/'hh38.test.exe'
        env = {k:v for k,v in os.environ.items() if k.upper() in {
            'SYSTEMROOT','WINDIR','PATH','USERPROFILE','APPDATA','LOCALAPPDATA','TEMP','TMP',
            'GOARCH','GOROOT','GOPATH','GOCACHE','GOMODCACHE','COMSPEC','PATHEXT','PROGRAMFILES'}}
        env.update(GOPROXY='off', HH15_BROWSER='1', HUAHUA_CUT_BILLING='0',
                   HTTP_PROXY='http://127.0.0.1:1', HTTPS_PROXY='http://127.0.0.1:1',
                   NO_PROXY='localhost,127.0.0.1')
        subprocess.run(['go','test','-c','-o',exe,'./cmd/core-engine'],
                       cwd=root/'services/core-engine', env=env, check=True)
        (cmd/'testdata/hh15_editor.py').write_text(
            f"import runpy; runpy.run_path({str(Path(__file__).resolve())!r}, run_name='__main__')",
            encoding='utf-8')
        subprocess.run([exe,'-test.run=^TestHH15FeatureEditor$', '-test.v'],
                       cwd=cmd, env=env, check=True)


def verify(base):
    assert re.fullmatch(r'http://127\.0\.0\.1:\d+', base)
    with sync_playwright() as pw:
        browser = pw.chromium.launch(headless=True)
        page = browser.new_page(viewport={'width':1440,'height':900}, service_workers='block')
        page.set_default_timeout(5000)
        errors = []
        page.on('pageerror', lambda e: errors.append(str(e)))
        page.route('**/*', lambda r: r.continue_() if r.request.url.startswith(base+'/') else r.abort())
        page.goto(base+'/admin/?tab=applications')
        page.fill('#gateUsername', 'feature_root')
        page.fill('#gatePassword', 'Test#2026!')
        page.click('#gateLoginBtn')
        page.locator('[data-edit-feature="cut.tts"]').wait_for()
        page.click('#modelConnections')
        page.wait_for_url('**/cut/admin-ui/**')
        page.wait_for_selector('#list > *')
        token = page.evaluate("sessionStorage.getItem('cut.admin.token')")

        def snap(name):
            assert not errors, errors
            assert page.evaluate('document.documentElement.scrollWidth <= innerWidth'), name
            page.screenshot(path=out/(name+'.png'), animations='disabled')

        def save(path, data):
            res = page.request.put(base+'/api/v1/cut/admin/'+path, data=data, max_redirects=0,
                                   headers={'Authorization':'Bearer '+token,'X-Admin-Reason':'configuration'})
            assert res.ok, (res.status,res.text()[:180])

        snap('empty')
        for id,name,cap,model in [('studio','剪辑工作室','copywrite','story-v2'),
                                  ('subtitle','字幕工作室','translate','translate-v1'),
                                  ('writer','文案工作室','title','headline-v3')]:
            url='https://'+id+'.invalid/v1'
            save('channels',dict(id=id,name=name,directory='manual',baseUrl=url,rev=0,
                 models=[dict(id=model,protocol='chat',kind='text',capability=cap,basePrice=1,
                              multiplier=1,source='manual',product='cut',isDefault=True)]))
            save('routes',dict(id=id+'.route',kind='chat',name=name,model=model,baseUrl=url,
                               capability=cap,channelId=id,price=1,unit='次',enabled=False,default=True))
        page.reload()
        expect(page.locator('.provider')).to_have_count(3)
        snap('channels')
        page.fill('.panelTools input','story-v2')
        expect(page.locator('.provider:visible')).to_have_count(1)
        page.fill('.panelTools input','')
        page.click('.provider >> nth=0 >> summary')
        page.set_viewport_size({'width':390,'height':844})
        snap('channels-mobile')
        page.set_viewport_size({'width':1440,'height':900})
        for id in ['defaults','routes','health','bills']:
            page.click('#'+id)
            page.wait_for_selector('#'+id+'.sel')
            page.wait_for_selector('#list > *')
            assert not errors, errors
        expect(page.locator('#title')).to_have_text('经营账单')
        page.wait_for_selector('#list .sheet')
        snap('bills')
        page.set_viewport_size({'width':390,'height':844})
        snap('bills-mobile')
        page.set_viewport_size({'width':1440,'height':900})
        page.click('#cutShortcut')
        expect(page.locator('.cutLine:visible')).to_have_count(4)
        snap('cut')
        for w in [320,360,650,768,991,1024,1280,1440]:
            page.set_viewport_size({'width':w,'height':900})
            assert page.evaluate('document.documentElement.scrollWidth <= innerWidth'), w
            assert page.locator('.cutLine:visible').evaluate_all(
                'rows=>rows.every(r=>r.scrollWidth <= r.clientWidth+1)'), w
        page.click('.groups button:nth-child(2)')
        line=page.locator('.cutLine:visible').first
        expect(line).to_contain_text('关联 Skill · 1')
        line.get_by_text('暂不支持',exact=True).click()
        expect(line.locator('.testDetail')).to_be_visible()
        page.click('#theme')
        snap('dark')
        page.click('#theme')
        line.get_by_text('关联 Skill · 1').click()
        page.click('#skillDesk [data-close]')
        page.set_viewport_size({'width':390,'height':844})
        page.fill('.panelTools input','不存在')
        expect(page.locator('.cutLine:visible')).to_have_count(0)
        page.fill('.panelTools input','')
        page.click('.groups button:first-child')
        snap('mobile')
        line.get_by_text('编辑',exact=True).click()
        expect(page.locator('#routeOn')).to_be_disabled()
        page.click('#routeEditor [data-close]')
        page.select_option('[aria-label="能力状态"]',label='已上线')
        expect(page.locator('.cutLine:visible')).to_have_count(0)
        page.select_option('[aria-label="能力状态"]',label='全部状态')
        page.click('.cutLine:visible >> nth=1 >> text=新增 API')
        expect(page.locator('#routeType')).to_be_disabled()
        assert not errors, errors
        browser.close()


if __name__ == '__main__':
    run() if len(sys.argv)==1 else verify(sys.argv[1])
