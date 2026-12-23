"""Headless acceptance. The Go test owns both the server and all synthetic accounts."""
from pathlib import Path
import re
import sys
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from legacy_editor import section

base, phase, folder = sys.argv[1:]
assert re.fullmatch(r"http://127\.0\.0\.1:\d+", base)
assert phase in ("write", "restart")
out = Path(folder).resolve()
CHANNEL = "隔离验收渠道"
ADDRESS = "https://hh39.invalid/v1"
SKILL = "隔离验收方案"
PROMPT = "先核对镜头，再按原稿保留对白。"
RENAME = "验收配音"
trace = []
checks = []
failed = []
expect.set_options(timeout=4000)


def record(message, bad=False):
    line = ("FAIL " if bad else "OK ") + message
    checks.append(line)
    if bad:
        failed.append(line)
    print(line, flush=True)


def response(res):
    path = urlsplit(res.url).path
    if not res.url.startswith(base + "/"):
        return
    # No URLs with query/fragment, auth headers, payloads or response bodies.
    path = re.sub(r"[a-zA-Z0-9_-]{25,}", "{id}", path)
    row = f"{res.request.method} {path} {res.status}"
    trace.append(row)
    if res.status >= 400:
        record(row, True)


def guard(route):
    if route.request.url.startswith(base + "/"):
        return route.continue_()
    record("blocked external request", True)
    route.abort()


def console(msg):
    if msg.type == "error":
        source = urlsplit(msg.location.get("url", "")).path
        kind = "resource" if "Failed to load resource" in msg.text else "script"
        record("console.error " + kind + " " + source.split("/")[-1][:48], True)


def layout(label, shot=False, scope=None):
    view = scope or page
    sizes = view.evaluate("""() => {
      const nodes = [document.documentElement,document.body,
        ...document.querySelectorAll('#mainScroll,.tab-pane.active,dialog[open],main')];
      return nodes.filter(n=>n.clientWidth).map(n=>[n.id||n.tagName,n.scrollWidth-n.clientWidth]);
    }""")
    problems = [(n, dx) for n, dx in sizes if dx > 0]
    if problems:
        edges = view.evaluate("""() => {
          const pane = document.querySelector('.tab-pane.active') || document.querySelector('main');
          if (!pane) return [];
          const right = pane.getBoundingClientRect().right;
          return Array.from(pane.querySelectorAll('*'))
            .filter(e => e.getBoundingClientRect().right > right + 1 && !e.closest('.table-wrap'))
            .slice(0, 6).map(e => [e.id || e.className || e.tagName,
               Math.round(e.getBoundingClientRect().right - right)]);
        }""")
        record(f"{width} {label} overflow={problems} edges={edges}", True)
    else:
        record(f"{width} {label} overflow=[]")
    if shot and phase == "write":
        page.screenshot(path=out / f"{width}-{label}.png", animations="disabled",
                        mask=[view.locator('input[type=password]:visible')])


def click_menu(key):
    page.wait_for_selector("#adminShell:visible")
    button = page.locator(f'[data-tab="{key}"]')
    menu = page.locator("#mobileMenuBtn")
    if menu.is_visible() and not page.locator("#sidebar.open").count():
        menu.click()
    button.click()
    expect(page.locator(f'[data-pane="{key}"].active')).to_be_visible()


def ai(page_key):
    # 渠道与模型、功能管理现在是侧栏里的两项；提示词偏好没有侧栏入口，按地址打开
    if page_key == "prompts":
        page.goto(base + "/admin/?legacy=1&tab=prompts")
    else:
        page.wait_for_selector("#adminShell:visible")
        menu = page.locator("#mobileMenuBtn")
        if menu.is_visible() and not page.locator("#sidebar.open").count():
            menu.click()
        page.click(f'#aiNav [data-ai="{page_key}"]')
    expect(page.locator(f'[data-ai-page="{page_key}"]')).to_be_visible()
    if page_key == "models":
        page.select_option("#featureKind", "")
        expect(page.locator("#featureRows [data-edit-feature]").first).to_be_visible()


def channels():
    ai("channels")
    frame = page.locator("#aiChannels iframe")
    expect(frame).to_have_attribute("src", "/api/v1/cut/admin-ui/?embed=1")
    child = frame.element_handle().content_frame()
    expect(child.locator("#statusLine")).to_contain_text("付费调用未开放")
    return child


def save(button, path):
    with page.expect_response(lambda r: urlsplit(r.url).path == path and r.request.method == "PUT") as req:
        button.click()
    assert req.value.status == 200


def users():
    click_menu("users")
    expect(page.locator("#adminUsersBody")).to_contain_text("验收普通用户")
    layout("users", True)


def plans():
    click_menu("plans")
    expect(page.locator("#reviewTitle")).to_be_visible()
    expect(page.locator("#billingCatalogBody tr").first).to_be_visible()
    layout("plans", True)


def readback(field, value):
    stage = "restart" if phase == "restart" else ("reload" if writing else "fresh-login")
    record(f"{width} {stage} {field}={value}")


def feature():
    ai("models")
    edit = page.locator('[data-edit-feature="cut.tts"]')
    edit.click()
    section(page, "基本信息")
    if writing:
        original = page.input_value("#draftName")
        assert original.strip() and original != RENAME
        record(f"{width} before cut.tts={original}")
        layout("feature-before", True)
        page.fill("#draftName", RENAME)
        save(page.locator("#featureSave"), "/api/v1/webmaster/features")
        expect(page.locator("#featureMessage")).to_contain_text("已保存")
        page.click("#featureClose")
        page.goto(base + "/admin/?legacy=1&tab=applications")
        expect(page.locator('[data-pane="applications"].active')).to_be_visible()
        page.locator('[data-pane="applications"] [data-edit-feature="cut.tts"]').click()
        section(page, "基本信息")
        expect(page.locator("#draftName")).to_have_value(RENAME)
        page.click("#featureClose")
        page.reload()
        ai("models")
        edit.click()
        section(page, "基本信息")
    expect(page.locator("#draftName")).to_have_value(RENAME)
    readback("cut.tts", page.input_value("#draftName"))
    layout("feature", True)
    page.click("#featureClose")
    layout("features")


def skill():
    ai("models")
    dialog = page.locator("#featureDialog")
    launch = page.locator('[data-edit-feature="cut.copywrite"]:visible').first
    launch.click()
    pick = dialog.locator("[data-skill]").filter(has_text=SKILL)
    form = dialog.locator(".hh-skill-form")
    name, prompt = form.locator('[name="name"]'), form.locator('[name="prompt"]')
    enabled = form.get_by_role("checkbox", name="启用此 Skill")
    expect(dialog.locator("[data-skill]").first).to_be_visible()
    if writing:
        expect(pick).to_have_count(0)
        dialog.get_by_role("button", name="新增 Skill", exact=True).click()
        expect(prompt).to_have_value("")
        record(f"{width} before Skill={SKILL} count=0 prompt=empty")
        layout("skill-before", True)
        name.fill(SKILL)
        prompt.fill(PROMPT)
        enabled.uncheck()
        save(page.locator("#featureSave"), "/api/v1/cut/admin/edit-skills")
        expect(page.locator("#featureMessage")).to_contain_text("已保存 Skill 草稿")
        page.reload()
        ai("models")
        launch.click()
    expect(pick).to_have_count(1)
    pick.click()
    pick.locator("..").get_by_role("button", name="编辑", exact=True).click()
    expect(name).to_have_value(SKILL)
    expect(enabled).not_to_be_checked()
    expect(prompt).to_have_value(PROMPT)
    readback("Skill", f"{SKILL} count={pick.count()} enabled=false prompt={prompt.input_value()}")
    layout("skill", True)
    form.get_by_role("button", name="取消", exact=True).click()
    page.click("#featureClose")
    ai("prompts")
    pref = page.locator("#aiPreferences")
    pref.locator('[data-el="feature"]').select_option("cut.copywrite")
    pref.locator('[data-el="skill"]').evaluate("(e, n) => { e.value = [...e.options].find(o => o.textContent.includes(n)).value; e.dispatchEvent(new Event('change', {bubbles: true})) }", SKILL)
    expect(pref.locator('[data-el="skill"] option:checked')).to_contain_text(SKILL)
    expect(pref.locator('[data-el="preview"]')).to_contain_text(PROMPT)
    layout("skills")


def channel():
    child = channels()
    if writing:
        expect(child.locator("article.provider").filter(has_text=CHANNEL)).to_have_count(0)
        child.click("#new")
        expect(child.locator("#name")).to_have_value("")
        record(f"{width} before channel={CHANNEL} count=0 name=empty")
        layout("channel-before", True, child)
        child.locator("#directories").get_by_text("其他网站").click()
        child.click("#save")
        expect(child.locator("#feedback")).to_contain_text("请填写渠道名称")
        expect(child.locator("#edit")).to_be_visible()
        child.fill("#name", CHANNEL)
        child.fill("#customURL", ADDRESS)
        save(child.locator("#save"), "/api/v1/cut/admin/channels")
        expect(child.locator("#notice")).to_contain_text("已保存")
        page.reload()
        child = channels()
    row = child.locator("article.provider").filter(has_text=CHANNEL)
    expect(row).to_have_count(1)
    row.locator(".providerActions").get_by_role("button", name=re.compile("编辑")).click()
    expect(child.locator("#name")).to_have_value(CHANNEL)
    expect(child.locator("#directory")).to_have_value("manual")
    expect(child.locator("#customURL")).to_have_value(ADDRESS)
    expect(child.locator("#channelKey")).to_have_value("")
    readback("channel", f"{child.input_value('#name')} count=1 {child.input_value('#directory')} "
             f"{child.input_value('#customURL')} credential-field=empty")
    layout("channel", True, child)
    child.locator("#edit [data-close]").first.click()
    layout("api", True, child)


def cross():
    child = channels()
    expect(child.locator("article.provider").filter(has_text=CHANNEL)).to_have_count(1)
    # The former channel dropdown now shares its source with prompt preferences.
    with page.expect_response(lambda r: urlsplit(r.url).path == "/api/v1/cut/admin/edit-skills"
                              and not urlsplit(r.url).query and r.request.method == "GET") as req:
        ai("prompts")
    catalog = req.value.json()
    assert list(catalog["channels"].values()).count(CHANNEL) == 1
    plans = [s for s in catalog["skills"] if s["name"] == SKILL]
    assert len(plans) == 1 and plans[0]["featureId"] == "cut.copywrite"
    assert not plans[0]["enabled"] and plans[0]["prompt"] == PROMPT
    pref = page.locator("#aiPreferences")
    pref.locator('[data-el="feature"]').select_option("cut.copywrite")
    pref.locator('[data-el="skill"]').select_option(plans[0]["id"])
    editor = pref.locator('[data-el="editor"]')
    expect(editor).to_have_value(PROMPT)
    expect(pref.locator('[data-el="preview"]')).to_contain_text(PROMPT)
    readback("API Skill", editor.input_value())
    layout("cross", True)


with sync_playwright() as pw:
    browser = pw.chromium.launch(headless=True, args=["--disable-background-networking",
        "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1"])
    for width in ([1440, 925, 390] if phase == "write" else [1440]):
        writing = phase == "write" and width == 1440
        ctx = browser.new_context(viewport={"width": width, "height": 920},
                                  service_workers="block", timezone_id="Asia/Shanghai")
        ctx.route("**/*", guard)
        ctx.route_web_socket("**/*", lambda ws: ws.connect_to_server() if ws.url.startswith(base.replace("http:", "ws:") + "/") else ws.close())
        page = ctx.new_page()
        page.set_default_timeout(4500)
        page.on("response", response)
        page.on("requestfailed", lambda req: record("network " + urlsplit(req.url).path.split("/")[-1][:48], True)
                if req.failure != "net::ERR_ABORTED" else None)
        page.on("pageerror", lambda exc: record("JS " + type(exc).__name__, True))
        page.on("console", console)
        try:
            print("LOGIN",width,phase,flush=True)
            page.goto(base + "/admin/?legacy=1")
            page.fill("#gateUsername", "hh39_root")
            page.fill("#gatePassword", "Test#2026!")
            page.click("#gateLoginBtn")
            page.wait_for_selector("#adminShell:visible")
            for check in (users, plans, feature, skill, channel, cross):
                try:
                    if check in (channel, cross) or not page.locator("#adminShell").is_visible():
                        page.goto(base + "/admin/?legacy=1")
                    print("RUN",width,check.__name__,flush=True)
                    prior = len(failed)
                    check()
                    if len(failed) == prior:
                        record(f"{width} {check.__name__}")
                except Exception as err:
                    # Keep only the test step and exception class. Playwright messages may contain form values.
                    tb = err.__traceback__
                    if tb.tb_next:
                        tb = tb.tb_next
                    record(f"{width} {check.__name__} line {tb.tb_lineno} {type(err).__name__}", True)
                    page.goto(base + "/admin/?legacy=1")
        except Exception as err:
            record(f"{width} session {type(err).__name__}", True)
        finally:
            ctx.close()
    browser.close()

(out / (phase + ".txt")).write_text("\n".join(checks + ["", "HTTP"] + trace) + "\n", encoding="utf8")
expected = ["/api/v1/webmaster/features", "/api/v1/cut/admin/edit-skills", "/api/v1/cut/admin/channels"]
assert [row.split()[1] for row in trace if row.startswith("PUT ")] == (expected if phase == "write" else [])
sys.exit(int(bool(failed)))
