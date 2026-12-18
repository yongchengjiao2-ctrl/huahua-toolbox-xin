from pathlib import Path
import re
import sys
from playwright.sync_api import sync_playwright, expect

url, pid, dest = sys.argv[1:]
assert re.fullmatch(r"http://127\.0\.0\.1:\d+", url)
with sync_playwright() as pw:
    browser = pw.chromium.launch()
    page = browser.new_page(viewport={"width": 1580, "height": 1040}, service_workers="block")
    page.route("**/*", lambda r: r.continue_() if r.request.url.startswith(url+"/") else r.abort())
    page.add_init_script("localStorage.setItem('cut-splash-off','1')")
    page.set_default_timeout(10000)
    page.goto(url+"/?token=fixture07")
    wizard = page.locator('[data-cut-entry="right.script"]')
    def shot(name):
        page.screenshot(path=Path(dest)/(name+".png"))
    def button(name):
        return wizard.get_by_role("button", name=name, exact=True)
    def clips():
        p = page.request.get(url+"/api/cut/projects/"+pid, headers={"X-Cut-Token":"fixture07"}, max_redirects=0).json()["project"]
        return [c for tr in p["tracks"] for c in tr["clips"] or []]
    try:
        wizard.locator('[data-plan-id="rough07"]').click()
        wizard.locator("input[type=file]").set_input_files(dict(name="script.txt",mimeType="text/plain",buffer="双色剧本".encode()))
        expect(wizard.locator("textarea").first).to_have_value("双色剧本")
        wizard.get_by_label("剪辑建议").fill("先蓝后红")
        button("保存剧本到项目并继续").click()
        button("获取当前项目报价").click()
        confirm = button("确认上传并执行 3 积分")
        expect(confirm).to_be_enabled(timeout=10000)
        shot("320-quote")
        confirm.click()
        apply = button("确认应用到时间线")
        expect(apply).to_be_visible(timeout=18000)
        assert not clips()
        shot("320-preview")
        with page.expect_response(lambda r: "/task-apply" in r.url and r.status == 200):
            apply.click()
        assert len(clips()) >= 4
        page.wait_for_timeout(650)
        shot("320-applied")
    except Exception:
        print(wizard.inner_text()[:700])
        shot("320-failure")
        raise

