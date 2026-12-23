"""Exercise the real editor and desktop task handlers against TestHH55AgentBrowser."""
import sys
from playwright.sync_api import sync_playwright, expect

url, pid, mode = sys.argv[1:]
assert url.startswith("http://127.0.0.1:")
with sync_playwright() as pw:
    browser = pw.chromium.launch(headless=True)
    page = browser.new_page(viewport={"width": 1580, "height": 1040})
    page.set_default_timeout(5500)
    page.route("**/*", lambda r: r.continue_() if r.request.url.startswith(url + "/") else r.abort())
    errors, routes = [], []
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.on("request", lambda r: routes.append(r.url) if r.method == "POST" else None)
    page.add_init_script("localStorage.setItem('cut-splash-off','1')")
    page.goto(url + "/?token=fixture55")
    headers = {"X-Cut-Token":"fixture55"}
    def check(duration):
        project = page.request.get(url+"/api/cut/projects/"+pid, headers=headers).json()["project"]
        assert project["script"] == "HH55 original"
        assert [c["durationUs"] for t in project["tracks"] for c in t["clips"]] == [duration]
        return project["rev"]
    def change(locked):
        return page.request.get(url+"/fixture-change?locked="+str(locked)).json()
    page.locator('[data-cut-entry="right.chat"]').click()
    box = page.locator('[data-published-agent]')
    send = box.locator("[data-chat-send]")
    def check_plan(name, digest, price):
        # The compact composer shows the rate. Verify the bound plan in the same client catalog.
        expect(send).to_have_text(f"{price}积分/次 · 发送")
        expect(box).to_have_attribute("data-published-agent", "edit")
        catalog = page.request.get(url+"/api/cut/ai/catalog", headers=headers).json()
        plan, = [p for p in catalog["release"]["plans"] if p["featureId"] == "cut.agent"]
        assert (plan["planId"], plan["planName"], plan["hash"]) == ("edit", name, digest)
    check_plan("标准调整", "old", 1)
    change(0)
    check_plan("定点裁短", "updated", 3)
    expect(page.locator('[data-cut-entry="right.chat"]')).to_have_text("对话")
    rev = check(3000000)
    text = box.locator('textarea')
    text.fill("HH55 shorten")
    panel = page.locator(".r17-agent")
    button = lambda label: panel.get_by_role("button",name=label,exact=True)
    expect(button("获取当前项目报价")).to_have_count(0)
    expect(button("2.25积分 · 发送")).to_be_enabled()
    text.fill("")
    expect(send).to_be_disabled()
    expect(button("2.25积分 · 发送")).to_have_count(0)
    assert not any("/task-confirmations" in r or "/task-run" in r for r in routes)
    turn = dict(owner="user", hash="updated", projectId=pid, instruction="changed", revision=rev)
    run = dict(projectId=pid,taskId="fixture-task",agent=turn)
    assert page.request.post(url+"/api/cut/task-run",headers=headers,data=run).status == 409
    calls = change(1)
    # Local edits remain available while cloud execution is locked.
    expect(text).to_be_enabled()
    text.fill("HH55 shorten")
    expect(send).to_be_disabled()
    box.locator(".chat-send-slot").focus()
    expect(box.locator(".chat-send-slot [role=tooltip]")).to_contain_text("站长还没有开放收费功能")
    expect(send).to_be_in_viewport()
    page.keyboard.press("Escape")
    expect(box.locator(".chat-send-slot [role=tooltip]")).to_be_hidden()
    expect(box.locator(".chat-send-slot")).to_be_focused()
    box.locator(".chat-info").click()
    scope=box.locator(".chat-info + .chat-tip")
    expect(scope).to_be_visible()
    page.mouse.move(30,30)
    page.keyboard.press("Escape")
    text.focus()
    expect(scope).to_be_hidden()
    expect(text).to_have_value("HH55 shorten")
    expect(send).to_be_disabled()
    expect(button("2.25积分 · 发送")).to_have_count(0)
    turn["instruction"] = "HH55 shorten"
    assert page.request.post(url+"/api/cut/task-run",headers=headers,data=run).status == 409
    assert change(0) == calls
    expect(text).to_be_enabled()
    text.fill("HH55 shorten")
    button("2.25积分 · 发送").click()
    if mode=="stream":
        preview=panel.locator('[data-streamed-actions="1"]')
        expect(preview).to_contain_text("先显示字幕")
        expect(button("应用")).to_have_count(0)
        assert check(3000000)==rev
        assert page.request.get(url+"/first-action").status==204
        expect(button("应用")).to_be_visible()
        expect(preview).to_have_count(0)
    else:
        expect(panel).to_contain_text("右边界裁至 1 秒")
    assert check(3000000) == rev
    # UI-03: the confirm button reads 「应用」 (secondary); its title keeps 「确认应用到时间线」.
    expect(button("应用")).to_have_attribute("title", "确认应用到时间线")
    button("应用").click()
    # UI-07a: one undo entry per round. The applied dialog edit is a plan on top of the undo stack,
    # so 「撤销整组」 sits on its plan card and the round card no longer repeats it.
    undo = button("撤销整组")
    expect(undo).to_have_count(1)
    expect(undo).to_be_visible()
    expect(panel.locator(".chat-round").get_by_role("button",name="撤销整组",exact=True)).to_have_count(0)
    assert check(1000000) == rev+1
    undo.click()
    expect(page.get_by_text("已撤销这一轮",exact=False)).to_be_visible()
    assert sum("/task-confirmations" in r for r in routes) == 1
    assert sum("/task-run" in r for r in routes) == 1
    assert check(3000000) == rev+2
    assert not any("/chat" in r for r in routes), routes
    assert not errors, errors
    print("HH55", [r.split("/")[-1] for r in routes])
    browser.close()
