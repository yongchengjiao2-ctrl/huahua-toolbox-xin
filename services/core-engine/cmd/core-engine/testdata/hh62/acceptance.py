"""HH62 synthetic integration only. No production authentication or third-party requests."""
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
    assert len(items) == 11 and not items["a6old"].get("hasKey")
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
                    mask=[page.locator('input[type=password]:visible')])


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


def feature(fid):
    page.locator(f'[data-pane="features"] [data-edit-feature="cut.{fid}"]:visible').first.click()
    expect(dialog).to_be_visible()
    expect(dialog.get_by_role("button", name="新增 Skill", exact=True)).to_be_visible()


def navigate():
    page.goto(base + "/admin/?legacy=1")
    page.fill("#gateUsername", "hh62_root")
    page.fill("#gatePassword", "Test#2026!")
    page.click("#gateLoginBtn")
    page.wait_for_selector("#adminShell:visible")
    sidebar = page.locator("#sidebar")
    nav = sidebar.text_content()
    assert re.search(r"AI\s*设置",nav)
    assert not re.search(r"花花剪辑\s*(Skill|API)|剪辑\s*Skill|模型与账单|接口库", nav, re.I)
    menu("features")
    page.locator('#aiNav [data-ai="channels"]').click()
    embedded=page.frame_locator("#aiChannels iframe")
    providers=embedded.locator("article.provider")
    for i in range(1,11):
        expect(embedded.locator(f'[data-channel="demo{i:02}"]')).to_have_count(1)
    for i in range(1,4):
        expect(providers.filter(has_text=f"旧自定义{i}")).to_contain_text("已停用")
    a6=providers.filter(has_text="A6 旧渠道")
    expect(a6).to_contain_text("401")
    expect(a6).to_contain_text("未配置密钥")
    expect(embedded.get_by_role("button",name=re.compile("全部 Skill|全局 Skill"))).to_have_count(0)
    expect(embedded.locator('[data-channel="demo01"]')).to_contain_text(re.compile("仅本地校验|未开放在线探测"))
    layout("channels")
    page.goto(base+"/admin/?legacy=1&tab=features&featureId=cut.title")
    expect(dialog).to_be_visible()
    expect(dialog.locator('[data-route="route.demo01"]:visible')).to_be_enabled()
    layout("deeplink")
    dialog.locator("#featureClose").click()
    page.locator('#aiNav [data-ai="models"]').click()
    layout("features")
    feature("copywrite")
    expect(dialog.locator('[data-skill="legacy62"]')).to_contain_text(re.compile(r"2\s*人\s*/\s*3\s*次"))
    layout("legacy")
    dialog.locator("#featureClose").click()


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


def editor_check(fid):
    writing = phase == "write" and width == 1440
    feature(fid)
    entries = dialog.locator('[data-skill]')
    api_choice = features.index(fid)+1 if fid in features else None
    route_id = f"route.demo{api_choice:02}" if api_choice else None
    route = dialog.locator(f'[data-route="{route_id}"]:visible')
    pick = entries.filter(has_text="验收-" + fid)
    if fid != "copywrite":
        expect(dialog.locator('[data-skill="legacy62"]')).to_have_count(0)
    if fid == "title":
        expect(dialog.locator('[data-route="route.demo02"]')).to_have_count(0)
        expect(dialog.locator('[data-route="legacy.off1"]:visible')).to_be_disabled()
        expect(dialog.locator('[data-route="route.demo09"]:visible')).to_be_enabled()
    if writing:
        expect(pick).to_have_count(0)
        direct = fid == "title"
        if direct:
            route.click()
        else:
            dialog.get_by_role("button",name="新增 Skill",exact=True).click()
        form_save(fid, staged=direct)
        expect(pick).to_have_count(1)
        if route_id and not direct:
            pick.click()
            route.click()
            save(dialog.locator("[data-save-binding]"), "workflows")
            expect(dialog.locator("[data-save-binding]")).to_be_disabled()
        pick.locator("..").get_by_role("button",name="编辑",exact=True).click()
        form_save(fid, editing=True)
        dialog.locator("#featureClose").click()
        page.reload()
        page.wait_for_selector("#adminShell:visible")
        menu("features")
        page.locator('#aiNav [data-ai="models"]').click()
        feature(fid)
    expect(pick).to_have_count(1)
    skill_id = pick.get_attribute("data-skill")
    pick.click()
    if route_id:
        expect(route).to_have_attribute("aria-pressed","true")
        w = workflow(fid,skill_id)
        assert w["featureId"] == "cut." + fid and w["steps"][0]["primary"]["routeId"] == route_id
        if writing and fid=="agent":
            wrong = json.loads(json.dumps(w))
            wrong["steps"][0]["primary"] = dict(routeId="route.demo01",accountId="channel:demo01",
                model="model-demo01",supplierId="https://127.0.0.1:18001/v1")
            call(admin+"workflows",wrong,400)
            assert workflow(fid,skill_id) == w
            check("wrong channel in workflow rejected, prior workflow unchanged")
    allowed = {s["id"] for s in call(admin+"edit-skills")["skills"] if s["featureId"]=="cut."+fid}
    assert set(entries.evaluate_all("nodes=>nodes.map(n=>n.dataset.skill)")) == allowed
    pick.locator("..").get_by_role("button",name="编辑",exact=True).click()
    form = dialog.locator(".hh-skill-form")
    expect(form.locator('[name="prompt"]')).to_have_value("隔离演练修订-" + fid)
    if fid != "copywrite":
        expect(form.locator('select[name="category"]:visible')).to_have_count(0)
    if fid in ("title","sfx.text","vision"):
        layout(fid)
    form.get_by_role("button",name="取消",exact=True).click()
    dialog.locator("#featureClose").click()
    check(f"{width} {phase} {fid} scoped Skill, persistent prompt and compatible binding")


def acceptance():
    assert previous is not None and previous["rev"] == 7
    group = features + ["sfx.text"] if mode=="final" else ["title","copywrite"]
    for fid in group:
        editor_check(fid)
    if mode=="final":
        page.locator('[data-pane="features"] [data-edit-feature="cut.cover"]:visible').first.click()
        expect(dialog).to_contain_text("尚未接入云端执行协议")
        expect(dialog.locator("[data-route]:enabled")).to_have_count(0)
        layout("unsupported-cover")
        dialog.locator("#featureClose").click()
        music=page.locator('[data-feature-id="cut.music.plan"]')
        expect(music).to_contain_text("本机作曲")
        expect(music).to_contain_text("云端未适配")
        music.locator("[data-edit-feature]").click()
        expect(dialog).to_contain_text(re.compile(r"云端音乐生成尚未适配"))
        expect(dialog.locator("[data-route]:enabled")).to_have_count(0)
        layout("music")
        dialog.locator("#featureClose").click()
    assert not any(row.startswith("POST /api/v1/webmaster/config") for row in trace)
    check("no draft activated")


def run(label, fn):
    try:
        return fn()
    except Exception as exc:
        tb = exc.__traceback__
        while tb.tb_next and tb.tb_next.tb_frame.f_code.co_filename == __file__:
            tb = tb.tb_next
        check(f"{label} {type(exc).__name__} line={tb.tb_lineno}", False)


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
        page.on("console", lambda m: check("JS console error", False) if m.type == "error" else None)
        run(f"{width} navigation", navigate)
        if not page.locator('[data-pane="features"].active').count() or dialog.is_visible():
            if not page.locator("#gatePassword:visible").count():
                shot("navigation-failure")
            page.goto(base+"/admin/?legacy=1")
            page.wait_for_selector("#adminShell:visible")
            menu("features")
        page.locator('#aiNav [data-ai="models"]').click()
        run(f"{width} editor", acceptance)
        if errors and not page.locator("#gatePassword:visible").count():
            shot("diagnostic")
        ctx.close()
    browser.close()
    if previous is not None:
        check("public catalog unchanged", previous == call("/api/v1/cut/edit-skills", public=True))
    client.dispose()
(out / f"{phase}.txt").write_text("\n".join(checks + trace) + "\n", encoding="utf8")
sys.exit(int(bool(errors)))

