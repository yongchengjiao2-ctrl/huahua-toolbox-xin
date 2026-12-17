"""Headless acceptance. The Go test owns both the server and all synthetic accounts."""
from pathlib import Path
import re
import sys
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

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


def layout(label, shot=False):
    sizes = page.evaluate("""() => {
      const nodes = [document.documentElement,document.body,
        ...document.querySelectorAll('#mainScroll,.tab-pane.active,dialog[open],main')];
      return nodes.filter(n=>n.clientWidth).map(n=>[n.id||n.tagName,n.scrollWidth-n.clientWidth]);
    }""")
    problems = [(n, dx) for n, dx in sizes if dx > 0]
    if problems:
        edges = page.evaluate("""() => {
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
                        mask=[page.locator('input[type=password]:visible')])


def click_menu(key):
    page.wait_for_selector("#adminShell:visible")
    button = page.locator("#cutServices" if key == "api" else f'[data-tab="{key}"]')
    menu = page.locator("#mobileMenuBtn")
    if menu.is_visible() and not page.locator("#sidebar.open").count():
        menu.click()
    button.click()
    if key == "api":
        page.wait_for_url("**/cut/admin-ui/**")
        expect(page.locator("#lock")).to_contain_text("锁定")
        expect(page.locator("#list").get_by_role("button", name=re.compile("全部 Skill"))).to_be_visible()
    else:
        expect(page.locator(f'[data-pane="{key}"].active')).to_be_visible()


def save(selector, path):
    with page.expect_response(lambda r: urlsplit(r.url).path == path and r.request.method == "PUT") as req:
        page.click(selector)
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
    click_menu("features")
    edit = page.locator('[data-edit-feature="cut.tts"]')
    edit.click()
    if writing:
        original = page.input_value("#draftName")
        assert original.strip() and original != RENAME
        record(f"{width} before cut.tts={original}")
        layout("feature-before", True)
        page.fill("#draftName", RENAME)
        save("#featureSave", "/api/v1/webmaster/features")
        expect(page.locator("#featureMessage")).to_contain_text("已保存")
        page.click("#featureJump")
        expect(page.locator('[data-pane="applications"].active')).to_be_visible()
        expect(page.locator("#draftName")).to_have_value(RENAME)
        page.click("#featureClose")
        page.reload()
        click_menu("features")
        edit.click()
    expect(page.locator("#draftName")).to_have_value(RENAME)
    readback("cut.tts", page.input_value("#draftName"))
    layout("feature", True)
    page.click("#featureClose")
    layout("features")


def skill():
    click_menu("skills")
    expect(page.locator("#esRows article").first).to_be_visible()
    if writing:
        expect(page.locator("#esRows article").filter(has_text=SKILL)).to_have_count(0)
        page.click("#esAdd")
        expect(page.locator("#esPrompt")).to_have_value("")
        record(f"{width} before Skill={SKILL} count=0 prompt=empty")
        layout("skill-before", True)
        page.fill("#esName", SKILL)
        page.fill("#esPrompt", PROMPT)
        page.uncheck("#esEnabled")
        save("#esSave", "/api/v1/cut/admin/edit-skills")
        expect(page.locator("#esStatus")).to_contain_text("已保存")
        page.reload()
    row = page.locator("#esRows article").filter(has_text=SKILL)
    expect(row).to_have_count(1)
    row.get_by_role("button", name="编辑", exact=True).click()
    expect(page.locator("#esName")).to_have_value(SKILL)
    expect(page.locator("#esEnabled")).not_to_be_checked()
    expect(page.locator("#esPrompt")).to_have_value(PROMPT)
    page.click("#esPreview")
    expect(page.locator("#esSteps")).to_contain_text(PROMPT)
    readback("Skill", f"{SKILL} count={row.count()} enabled=false prompt={page.input_value('#esPrompt')}")
    layout("skill", True)
    page.click("#esClose")
    layout("skills")


def channel():
    click_menu("api")
    if writing:
        expect(page.locator("#list .bar select").first.locator("option", has_text=CHANNEL)).to_have_count(0)
        page.click("#new")
        expect(page.locator("#name")).to_have_value("")
        record(f"{width} before channel={CHANNEL} count=0 name=empty")
        layout("channel-before", True)
        page.select_option("#directory", "manual")
        page.click("#save")
        expect(page.locator("#feedback")).to_contain_text("请填写渠道名称")
        expect(page.locator("#edit")).to_be_visible()
        page.fill("#name", CHANNEL)
        page.fill("#customURL", ADDRESS)
        save("#save", "/api/v1/cut/admin/channels")
        expect(page.locator("#notice")).to_contain_text("已保存")
        page.reload()
    select = page.locator("#list .bar select").first
    expect(select.locator("option", has_text=CHANNEL)).to_have_count(1)
    select.select_option(label=CHANNEL)
    expect(page.locator("#name")).to_have_value(CHANNEL)
    expect(page.locator("#directory")).to_have_value("manual")
    expect(page.locator("#customURL")).to_have_value(ADDRESS)
    expect(page.locator("#channelKey")).to_have_value("")
    readback("channel", f"{page.input_value('#name')} count=1 {page.input_value('#directory')} "
             f"{page.input_value('#customURL')} credential-field=empty")
    layout("channel", True)
    page.locator("#edit [data-close]").first.click()
    layout("api", True)


def cross():
    click_menu("api")
    page.get_by_role("button", name=re.compile("全部 Skill")).click()
    page.fill("#findSkill", SKILL)
    card = page.locator("#skillList details").filter(has_text=SKILL)
    card.locator("summary").click()
    expect(card.get_by_label("执行要求")).to_have_value(PROMPT)
    readback("API Skill", card.get_by_label("执行要求").input_value())
    layout("cross", True)
    page.locator("#skillDesk [data-close]").click()
    page.locator('header a.btn[href="/admin/"]').click()
    click_menu("skills")
    expect(page.locator("#esChannel option", has_text=CHANNEL)).to_have_count(1)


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
            page.goto(base + "/admin/")
            page.fill("#gateUsername", "hh39_root")
            page.fill("#gatePassword", "Test#2026!")
            page.click("#gateLoginBtn")
            page.wait_for_selector("#adminShell:visible")
            for check in (users, plans, feature, skill, channel, cross):
                try:
                    if check in (channel, cross) or not page.locator("#adminShell").is_visible():
                        page.goto(base + "/admin/")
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
                    page.goto(base + "/admin/")
        except Exception as err:
            record(f"{width} session {type(err).__name__}", True)
        finally:
            ctx.close()
    browser.close()

(out / (phase + ".txt")).write_text("\n".join(checks + ["", "HTTP"] + trace) + "\n", encoding="utf8")
expected = ["/api/v1/webmaster/features", "/api/v1/cut/admin/edit-skills", "/api/v1/cut/admin/channels"]
assert [row.split()[1] for row in trace if row.startswith("PUT ")] == (expected if phase == "write" else [])
sys.exit(int(bool(failed)))
