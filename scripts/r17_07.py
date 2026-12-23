"""Run through TestR17Browser07 only. All browser traffic stays on the two ephemeral origins."""
import os
import re
import sys
from pathlib import Path
from playwright.sync_api import sync_playwright, expect

base, uid, directory, desktop, capability = sys.argv[1:]
feature = "cut." + capability
label = "标题" if capability == "title" else "粗剪"
if not all(re.fullmatch(r"http://127\.0\.0\.1:\d+", x) for x in (base, desktop)):
    raise ValueError("expected loopback")
out = Path(directory)
out.mkdir(exist_ok=False)
admin = "/api/v1/cut/admin/"
release = "/api/v1/webmaster/config-release"
client = "/api/v1/cut/client-config?appId=cut&schema=1&version=6.9.17&feature=" + feature
failures = []


def check(case, ok):
    print(case, "PASS" if ok else "FAIL", flush=True)
    if not ok:
        failures.append(case)


def run(browser):
    context = browser.new_context(viewport={"width": 1580, "height": 1040}, service_workers="block")
    context.route("**/*", lambda r: r.continue_() if r.request.url.startswith((base+"/", desktop+"/")) else r.abort())
    context.set_default_timeout(6500)
    page = context.new_page()
    page.goto(base + "/admin/?legacy=1")
    page.fill("#gateUsername", "r17_root")
    page.fill("#gatePassword", "Local#1707!")
    page.click("#gateLoginBtn")
    expect(page.locator("#authGate")).to_be_hidden()
    token = page.evaluate("localStorage.getItem('hh-webmaster-admin-token')")
    guest = os.environ["R17_MEMBER"]

    def api(path, body=None, who=token):
        method = "GET" if body is None else "POST" if path == release else "PUT"
        r = page.request.fetch(base+path, method=method, data=body, max_redirects=0,
                               headers={"Authorization":"Bearer "+who, "X-Admin-Reason":"publishing"})
        if r.status != 200:
            raise RuntimeError((method, path, r.status, r.text()[:180]))
        return r.json()

    api("/api/v1/webmaster/dashboard")
    page.screenshot(path=out/"305.png")
    check("R305", bool(token))
    channel = next(c for c in api(admin+"channels")["items"] if c["id"] == "demo")
    check("R306", channel["name"] == "R17" and "fixture-key" not in str(channel))
    check("R307", {m["id"] for m in channel["models"]} == {"mock", "next"})
    skills = [dict(id=f"r17-{i}", skillId=f"r17-{i}", featureId=feature, name=f"{label}方案{i}",
                   category="自由", description=f"介绍{i}", summary=f"介绍{i}", prompt="仅测试", enabled=True,
                   selected=i < 3, inputs=dict(script="required", suggestion="optional", duration="hidden",
                                               voice="hidden", sound="hidden", subtitle="optional"),
                   pricing=dict(unit="call", points=10*i, basis="input", rounding="ceil"))
              for i in range(1, 5)]
    path = admin+"edit-skills"

    def save():
        api(path+"?draft=1", dict(rev=api(path)["rev"], rules=[], skills=skills))
        return {s["id"]: s for s in api(path)["skills"]}

    saved = save()
    check("R309", all(saved[s["id"]].get(k) == s[k] for s in skills for k in
                      ("pricing","inputs","selected","description","category","skillId","featureId")))
    for s in skills[:2]:
        primary = dict(routeId="test.title", accountId="channel:demo", model="mock", supplierId="https://mock.invalid/v1")
        step = dict(id="write", featureId=feature, skillId=s["id"], primary=primary,
                    parameters=dict(temperature=0.5), onFailure="stop")
        api(admin+"workflows", dict(featureId=feature, planId=s["id"], minClientVersion="6.9.17", steps=[step]))

    def act(action):
        state = api(release)
        keys = [dict(FeatureID=feature, PlanID=s["id"]) for s in skills if s["selected"]]
        api(release, dict(Action=action, Tester=uid, Plans=keys, Seq=state["Seq"], Revision=state["Live"]["Revision"]))

    def plans(user=token):
        result = api(client, who=user)
        assert "fixture-key" not in str(result) and "仅测试" not in str(result)
        return {s["planId"]:s for s in (result.get("plans") or [])}

    def publish():
        act("preview")
        act("pilot")
        pilot = plans()
        if len(skills) == 4 and skills[0]["name"] == f"{label}方案1":
            check("R315", len(pilot) == 2 and not plans(guest))
        act("pass")
        act("full")
        return plans(guest)

    first = publish()
    check("R310", set(first) == {"r17-1","r17-2"})
    page.locator('[data-tab="configRelease"]').first.click()
    expect(page.locator("#configRelease")).to_contain_text("r17-1")
    page.screenshot(path=out/"310.png")
    ui = context.new_page()
    ui.add_init_script("localStorage.setItem('cut-splash-off','1')")
    ui.goto(desktop+"/?token=fixture07")
    ui.locator('[data-cut-entry="left.tab.ai"]').click()
    panel = ui.locator('[aria-label="已发布方案"]')
    wizard = panel if capability == "title" else ui.locator('[data-cut-entry="right.script"]')
    cards = wizard.locator("[data-plan-id]")
    if capability != "title":
        # 粗剪向导在 Agent 抽屉的第二个分页，默认打开的是「对话」
        ui.locator('[data-cut-entry="right.rough"]').click()

    def refresh(offline=False):
        result = ui.request.post(desktop+"/fixture07?offline="+str(int(offline)),
                                 headers={"X-Cut-Token":"fixture07"}, max_redirects=0)
        assert result.ok

    try:
        expect(cards).to_have_count(2)
        check("R311", set(cards.evaluate_all("els=>els.map(x=>x.dataset.planId)")) == set(first))
        ui.screenshot(path=out/"311.png")
        refresh(True)
        expect(panel).to_contain_text("离线缓存")
        ui.screenshot(path=out/"316-offline.png")
        skills[0].update(name="新版"+label, description="新版介绍", summary="新版介绍")
        skills[0]["pricing"]["points"] = 17
        save()
        updated = publish()
        expect(wizard).not_to_contain_text("新版"+label)
        refresh()
        expect(wizard).to_contain_text("新版"+label)
        expect(panel).not_to_contain_text("离线缓存")
        check("R316", True)
        card = wizard.locator('[data-plan-id="r17-1"]')
        if capability == "title":
            # 「云端方案」分组默认收起（6.9.18 之后的界面），先展开分组再展开方案
            group = ui.locator("details.ai-cloud")
            if group.get_attribute("open") is None:
                group.locator("> summary").click()
            card.locator("summary").click()
        item = updated["r17-1"]
        check("R312", item.get("description") == "新版介绍" and "新版介绍" in card.inner_text())
        print("R313 client-config pricing", item.get("pricing"), "UI", card.inner_text(), flush=True)
        check("R313", item.get("pricing") == skills[0]["pricing"] and bool(re.search(r"17\s*积分", card.inner_text())))
        ui.screenshot(path=out/"313.png")
        del skills[0]
        remaining = save()
        after = publish()
        refresh()
        expect(cards).to_have_count(1)
        check("R314", "r17-1" not in remaining and set(after) == {"r17-2"} and card.count() == 0)
        ui.screenshot(path=out/"314.png")
        act("rollback")
        refresh()
        expect(cards).to_have_count(2)
        check("R317", plans(guest) == updated and "新版"+label in wizard.inner_text())
        ui.screenshot(path=out/"317.png")
        if capability == "title":
            assert not failures, failures
            return
        choice = wizard.locator('[data-plan-id="r17-1"]')
        print("R313 wizard", choice.inner_text())
        check("R313-wizard", "17 积分/次" in choice.inner_text())
        choice.click()
        script = "红色开场，绿色转场，蓝色收尾。"
        wizard.locator('input[type=file]').first.set_input_files(
            dict(name="r17.txt", mimeType="text/plain", buffer=script.encode()))
        expect(wizard.locator("textarea").first).to_have_value(script)
        suggestion = wizard.get_by_label("剪辑建议")
        if suggestion.count():
            suggestion.first.fill("开头保留一秒")
        check("R318-input", suggestion.count() > 0 and suggestion.first.input_value() == "开头保留一秒")
        ui.screenshot(path=out/"318.png")
        expect(ui.locator('[data-cut-entry="right.sound"]')).to_have_count(0)
        ui.locator('[data-cut-entry="left.tab.music"]').click()
        ui.locator('[data-cut-entry="left.music.cloud"]').click()
        ui.screenshot(path=out/"323-panel.png")
    except Exception:
        ui.screenshot(path=out/"failure.png")
        raise
    assert not failures, failures


with sync_playwright() as pw:
    run(pw.chromium.launch(headless=True))
