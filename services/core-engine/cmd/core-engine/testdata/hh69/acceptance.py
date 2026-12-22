"""HH69 synthetic integration only. No production authentication or third-party requests."""
import json
import re
import sys
from pathlib import Path
from urllib.parse import urlsplit
from playwright.sync_api import sync_playwright, expect

base, phase, mode, folder = sys.argv[1:]
assert re.fullmatch(r"http://127\.0\.0\.1:\d+", base)
assert phase in ("write", "restart") and mode in ("prepare", "final")
out = Path(folder)
admin = "/api/v1/cut/admin/"
features = ["title", "agent", "copywrite", "vision", "translate", "asr", "tts"]
errors, checks, trace = [], [], []
expect.set_options(timeout=4500)


def check(label, passed=True):
    checks.append(("PASS " if passed else "FAIL ") + label)
    print(checks[-1], flush=True)
    if not passed:
        errors.append(label)


def response(res):
    path = urlsplit(res.url).path
    trace.append(f"{res.request.method} {path} {res.status}")
    if res.status >= 400:
        check(trace[-1], False)


def guard(route):
    if re.search(r"[?&](?:token|authorization|access_token)=",route.request.url,re.I) or route.request.method=="POST" and "/cut/" in route.request.url:
        check("blocked credential URL or downstream action",False)
        return route.abort()
    if route.request.url.startswith(base + "/"):
        return route.continue_()
    check("external request blocked", False)
    route.abort()


def call(path, body=None, expected=200, public=False):
    assert path.startswith("/api/v1/")
    res = client.fetch(base + path, method="GET" if body is None else "PUT",
                       headers={} if public else headers, data=body, max_redirects=0)
    trace.append(f"{'GET' if body is None else 'PUT'} {urlsplit(path).path} {res.status}")
    assert res.status == expected, trace[-1]
    return res.json()


def api_fixtures():
    channels = call(admin + "channels")
    assert channels["billingLocked"]
    items = {v["id"]: v for v in channels["items"]}
    assert len(items) == (11 if phase=='write' else 12) and not items["a6old"].get("hasKey")
    assert "401" in channels["checks"]["a6old"]["message"]
    for i in range(1, 11):
        assert items[f"demo{i:02}"]["hasKey"]
    routes = call(admin + "routes")["routes"]
    assert len([r for r in routes if r["enabled"]]) == 10
    assert {r["id"] for r in routes if not r["enabled"]} == {f"legacy.off{i}" for i in range(1, 4)}
    assert "local-fixture-only" not in json.dumps([items, routes])
    check("ten configured services, A6 without credential, three disabled custom services retained")
    rows = call(admin + "edit-skills")
    legacy = next(s for s in rows["skills"] if s["id"] == "legacy62")
    assert legacy["featureId"] == "cut.copywrite" and legacy["prompt"] == "按原稿保留对白。"
    check("legacy missing featureId read as cut.copywrite")
    usage = call(admin + "skill-usage")["items"]
    assert usage == [dict(featureId="cut.copywrite", skillId="legacy62", users=2, calls=3)]
    check("history 2 users / 3 calls, excluding failed, simulated, preview, refunded and incomplete")
    if phase == "write":
        mismatch = dict(legacy, serviceIds=["route.demo01"])
        result = call(admin + "edit-skills?draft=1", dict(rev=rows["rev"], skill=mismatch), 400)
        assert "功能" in json.dumps(result, ensure_ascii=False)
        assert call(admin + "edit-skills")["rev"] == rows["rev"]
        check("incompatible API rejected with no revision change")
    assert call("/api/v1/cut/ai/catalog", public=True)["billingLocked"]
    return call("/api/v1/cut/edit-skills", public=True)


def shot(name):
    page.screenshot(path=out / f"{phase}-{width}-{name}.png", animations="disabled",
                    mask_color="#c8cbd3", mask=[f.locator('input[type=password]:visible') for f in page.frames])


def layout(name):
    shot(name)
    bad = page.evaluate("""() => [...document.querySelectorAll(
      'html,body,#mainScroll,.tab-pane.active,dialog[open],dialog[open] form,#apiList,.hh-config'
    )].filter(n=>n.clientWidth && n.scrollWidth>n.clientWidth+1)
    .map(n=>[n.id||n.tagName,n.scrollWidth-n.clientWidth])""")
    check(f"{width} {name} overflow={bad}", not bad)


def menu(tab):
    toggle = page.locator("#mobileMenuBtn")
    if toggle.is_visible() and not page.locator("#sidebar.open").count():
        toggle.click()
    page.locator(f'#sidebar [data-tab="{tab}"]').click()
    expect(page.locator(f'[data-pane="{tab}"].active')).to_be_visible()


def save(button, path):
    with page.expect_response(lambda r: urlsplit(r.url).path == admin + path and r.request.method == "PUT") as done:
        button.click()
    assert done.value.status == 200


def form_save(fid, editing=False, staged=False):
    form = dialog.locator(".hh-skill-form")
    name = form.locator('[name="name"]')
    prompt = form.locator('[name="prompt"]')
    if editing:
        expect(name).to_have_value("验收-" + fid)
        expect(prompt).to_have_value("隔离演练初稿-" + fid)
    name.fill("验收-" + fid)
    prompt.fill(("隔离演练修订-" if editing else "隔离演练初稿-") + fid)
    form.locator('input[type=checkbox]').check()
    button = form.locator('button[type=submit]')
    if staged:
        with page.expect_response(lambda r: urlsplit(r.url).path == admin+"workflows" and r.request.method=="PUT") as flow:
            save(button, "edit-skills")
        assert flow.value.status == 200
    else:
        save(button, "edit-skills")
    expect(form).to_have_count(0)
    expect(dialog.locator("#featureClose")).to_be_enabled()


def workflow(fid, skill_id):
    data = call(admin + "workflows?featureId=cut." + fid)
    return next(item for item in data["items"] if item["planId"] == skill_id)



def start():
    page.goto(base+"/admin/?legacy=1")
    page.fill("#gateUsername","hh62_root")
    page.fill("#gatePassword","Test#2026!")
    page.click("#gateLoginBtn")
    page.wait_for_selector("#adminShell:visible")
    for tab, ready in [("overview","#opsBoard button"),("users",'[data-pane="users"]'),("businessReport","#businessResults > *")]:
        menu(tab)
        expect(page.locator(ready).first).to_be_visible()
        page.wait_for_load_state("networkidle")
        layout(tab)


def channels():
    menu("features")
    sidebar=page.locator("#sidebar")
    expect(sidebar.locator('[data-tab="features"]')).to_contain_text(re.compile(r"AI\s*设置"))
    expect(sidebar.locator('[data-tab="apiLibrary"]:visible')).to_have_count(0)
    frame=page.locator('iframe[src*="/cut/admin-ui/"]')
    expect(frame).to_be_visible()
    assert frame.get_attribute("src")=="/api/v1/cut/admin-ui/?embed=1"
    expect(page.locator("#aiNav [data-ai]")).to_have_count(3)
    expect(page.locator('#aiNav svg path[d="undefined"]')).to_have_count(0)
    expect(page.locator('#aiNav button svg')).to_have_count(3)
    rect=frame.bounding_box()
    check(f"{width} embedded viewport {round(rect['width'])}x{round(rect['height'])}",
          rect['height']>=420 and rect['width']>=min(320,width-48))
    f=frame.element_handle().content_frame()
    expect(f.locator("#list .channelName").first).to_be_visible()
    assert not any("token" in urlsplit(x.url).query.lower() for x in page.frames)
    page.evaluate("""() => {
      const data={type:'hh:configure',featureId:'cut.title',routeId:'route.demo09',channelId:'demo09',modelId:'model-demo09'};
      const child=document.querySelector('#aiChannels iframe').contentWindow;
      for(const [source,origin] of [[window,location.origin],[child,'https://invalid.invalid']])
        window.dispatchEvent(new MessageEvent('message',{source,origin,data}));
    }""")
    page.evaluate("() => new Promise(done=>requestAnimationFrame(()=>requestAnimationFrame(()=>done())))")
    expect(dialog).not_to_be_visible()
    expect(frame).to_be_visible()
    return f


def inspect_frame(f,name):
    layout(name)
    overflow=f.evaluate("""() => [...document.querySelectorAll('html,body,main,dialog[open],dialog[open] .scroll')]
        .filter(n=>n.clientWidth && n.scrollWidth>n.clientWidth+1).map(n=>[n.id||n.tagName,n.scrollWidth-n.clientWidth])""")
    check(f"{width} {name} frame overflow={overflow}",not overflow)


def channel_test(f):
    rows=f.locator("article.provider")
    expect(f.locator('[data-channel="demo01"]')).to_have_count(1)
    for i in range(1,11):
        expect(f.locator(f'[data-channel="demo{i:02}"]')).to_have_count(1)
    expect(rows.filter(has_text="A6 旧渠道")).to_contain_text("未配置密钥")
    for i in range(1,4):
        expect(rows.filter(has_text=f"旧自定义{i}")).to_contain_text("已停用")
    inspect_frame(f,"channels")
    a6=rows.filter(has_text="A6 旧渠道")
    a6.locator(".channelName").click()
    a6.locator(".channelName").scroll_into_view_if_needed()
    inspect_frame(f,"a6")
    check(f"{width} A6 401 diagnostic visible","401" in a6.inner_text())
    a6.locator(".channelName").click()
    if phase=="write" and width==1440:
        f.click("#new")
        f.fill("#name","隔离渠道69")
        f.locator("#directories").get_by_text("手动录入").click()
        f.fill("#customURL","https://127.0.0.1:18469/v1")
        f.click("#pick")
        f.fill("#search","hh69-local-chat")
        f.click("#manual")
        f.click("#choose")
        f.locator("#models button").first.click()
        f.click("#finish")
        save(f.locator("#save"),"channels")
        item=rows.filter(has_text="隔离渠道69")
        item.locator(".providerActions").get_by_role("button",name=re.compile("编辑")).click()
        expect(f.locator("#customURL")).to_have_value("https://127.0.0.1:18469/v1")
        f.fill("#name","验收渠道69")
        save(f.locator("#save"),"channels")
        page.goto(base+"/admin/?legacy=1")
        page.wait_for_selector("#adminShell:visible")
        f=channels()
    item=f.locator("article.provider").filter(has_text="验收渠道69")
    expect(item).to_have_count(1)
    saved=next(c for c in call(admin+"channels")["items"] if c["name"]=="验收渠道69")
    assert not saved.get("hasKey") and saved["models"][0]["id"]=="hh69-local-chat"
    item.locator(".providerActions").get_by_role("button",name=re.compile("编辑")).click()
    expect(f.locator("#name")).to_have_value("验收渠道69")
    expect(f.locator("#models")).to_contain_text("hh69-local-chat")
    f.locator("#name").scroll_into_view_if_needed()
    expect(f.locator("#save")).to_be_in_viewport(ratio=1)
    inspect_frame(f,"channel-dialog")
    f.locator("#models button").first.scroll_into_view_if_needed()
    inspect_frame(f,"model-list")
    f.locator("#models button").first.click()
    expect(f.locator("#config")).to_be_visible()
    inspect_frame(f,"model-dialog")
    for sel in ("#config #basicForm","#config #finish"):
        check(f"{width} visible model control {sel}",f.locator(sel).evaluate("""n=>{
            const b=n.getBoundingClientRect()
            if (n.id==='finish') return b.height>0 && b.top>=0 && b.bottom<=innerHeight && b.left>=0 && b.right<=innerWidth && n.contains(document.elementFromPoint(b.x+b.width/2,b.y+b.height/2))
            return b.height>0 && b.top<innerHeight && b.bottom>0
        }"""))
    f.locator("#config [data-close]").first.click()
    f.locator("#edit [data-close]").first.click()
    check(f"{width} channel and model persisted")
    return f


def interaction(f):
    # Select the second compatible service by ID, not the default or the list position.
    writing = phase=="write" and width==1440
    row=f.locator("article.provider").filter(has=f.locator('[data-channel="demo09"]'))
    row.locator(".channelName").click()
    row.locator(".row").filter(has=f.locator(".rowMain b",has_text="model-demo09")).get_by_role("button",name="选择功能").click()
    expect(dialog).to_be_visible()
    route=dialog.locator('[data-route="route.demo09"]:visible')
    expect(route).to_have_attribute("aria-pressed","true")
    expect(dialog.locator(".hh-bound").first).to_have_text("model-demo09")
    expect(dialog.locator('[data-route="route.demo02"]')).to_have_count(0)
    expect(dialog.locator('[data-route="legacy.off1"]:visible')).to_be_disabled()
    expect(dialog.locator('[data-skill="legacy62"]')).to_have_count(0)
    layout("selection")
    pick=dialog.locator("[data-skill]").filter(has_text="验收-title")
    if writing:
        expect(pick).to_have_count(0)
        dialog.get_by_role("button",name="确认选择",exact=True).click()
        form_save("title",staged=True)
    expect(pick).to_have_attribute("aria-pressed","true")
    sid=pick.get_attribute("data-skill")
    w=workflow("title",sid)
    assert w["steps"][0]["primary"]["routeId"]=="route.demo09"
    dialog.get_by_role("button",name="提示词偏好",exact=True).click()
    pref=page.locator("#aiPreferences")
    expect(pref).to_be_visible()
    expect(pref.locator('[data-el="feature"]')).to_have_value("cut.title")
    expect(pref.locator('[data-el="skill"]')).to_have_value(sid)
    expect(pref.locator('[data-el="skill"] option[value="legacy62"]')).to_have_count(0)
    editor=pref.locator('[data-el="editor"]')
    revision="隔离验收修订正文 · HH69"
    expect(editor).to_have_value("隔离演练初稿-title" if writing else revision)
    if writing:
        pref.locator('[data-mode="custom"]').click()
        editor.fill(revision)
        save(pref.locator('[data-el="save"]'),"edit-skills")
        expect(pref.locator('[data-el="status"]')).to_contain_text("草稿已保存")
    expect(editor).to_have_value(revision)
    layout("preferences")
    pref.locator('[data-el="back"]').click()
    expect(dialog).to_be_visible()
    expect(route).to_have_attribute("aria-pressed","true")
    expect(pick).to_have_attribute("aria-pressed","true")
    assert workflow("title",sid)==w
    assert any(s["id"]==sid and s["prompt"]==revision for s in call(admin+"edit-skills")["skills"])
    dialog.locator("#featureClose").click()
    layout("models")
    page.goto(base+"/admin/?legacy=1&tab=features&featureId=cut.copywrite")
    expect(dialog).to_be_visible()
    expect(dialog.locator('[data-skill="legacy62"]')).to_contain_text(re.compile(r"2\s*人\s*/\s*3\s*次"))
    layout("legacy")
    check(f"{width} {phase} channel → model → scoped prompt → model, compatible workflow persisted, old link and usage")


def acceptance():
    start()
    f=channel_test(channels())
    if mode=="final":
        interaction(f)
    assert previous["rev"]==7
    assert not any(row.startswith("POST /api/v1/webmaster/config") for row in trace)
    check("no draft activated")


def run(label, fn):
    try:
        return fn()
    except Exception as exc:
        tb = exc.__traceback__
        while tb.tb_next and tb.tb_next.tb_frame.f_code.co_filename == __file__:
            tb = tb.tb_next
        check(f"{label} {type(exc).__name__} line={tb.tb_lineno} {str(exc).splitlines()[0][:90] if str(exc) else ''}", False)


with sync_playwright() as pw:
    client = pw.request.new_context(timeout=6000)
    login = client.post(base + "/api/v1/auth/login", data={"username":"hh62_root","password":"Test#2026!"}, max_redirects=0)
    assert login.status == 200
    headers = {"Authorization": "Bearer " + login.json()["token"], "X-Admin-Reason": "configuration"}
    previous = run("API fixtures", api_fixtures)
    browser = pw.chromium.launch(headless=True, args=["--disable-background-networking",
        "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1"])
    for width in ([1440, 925, 390] if phase == "write" else [1440]):
        ctx = browser.new_context(viewport={"width":width,"height":900}, service_workers="block")
        ctx.route("**/*", guard)
        ctx.route_web_socket("**/*", lambda ws: ws.connect_to_server() if ws.url.startswith(base.replace("http:", "ws:") + "/") else ws.close())
        page = ctx.new_page()
        page.set_default_timeout(5000)
        dialog = page.locator("#featureDialog")
        page.on("response", response)
        page.on("pageerror", lambda e: check("JS exception", False))
        page.on("console", lambda m: check("SVG path error" if "attribute d:" in m.text else "JS console error", False) if m.type == "error" else None)
        run(f"{width} integration", acceptance)
        if errors and not page.locator("#gatePassword:visible").count():
            shot("diagnostic")
        ctx.close()
    browser.close()
    if previous is not None:
        check("public catalog unchanged", previous == call("/api/v1/cut/edit-skills", public=True))
    client.dispose()
(out / f"{phase}.txt").write_text("\n".join(checks + trace) + "\n", encoding="utf8")
sys.exit(int(bool(errors)))

