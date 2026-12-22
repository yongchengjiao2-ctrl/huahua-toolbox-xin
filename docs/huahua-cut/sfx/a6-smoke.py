"""Offline integration: python a6-smoke.py CUT_CONTROL [CUT_ENGINE --ui DIST].
Uses disposable loopback services. Only local preview billing. No upstream inference or model checks.
"""
import argparse
from contextlib import contextmanager
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time
from urllib.parse import quote, urlsplit

from playwright.sync_api import expect, sync_playwright

ROOT = Path(__file__).resolve().parents[3]
API = "/api/cut/"
GW = "/api/v1/cut/"
ADMIN = GW + "admin/connectors"
FAKE = "offline-only-marker-0000000000000000"
LOCAL = re.compile(r"http://127\.0\.0\.1:\d+")


@contextmanager
def service(exe, directory, *args, **extra):
    directory.mkdir()
    env = {k: v for k, v in os.environ.items() if k.upper() in
           {"PATH", "SYSTEMROOT", "WINDIR", "COMSPEC", "PATHEXT", "SYSTEMDRIVE"}}
    env.update({k: str(directory) for k in ("APPDATA", "LOCALAPPDATA", "USERPROFILE", "HOME", "TEMP", "TMP")})
    env.update(NO_PROXY="127.0.0.1", HTTPS_PROXY="http://127.0.0.1:1", HTTP_PROXY="http://127.0.0.1:1",
               HUAHUA_AUDIO_INDEX_PATH=str(directory / "empty.json"), **extra)
    proc = subprocess.Popen([str(exe.resolve(strict=True)), "--data", str(directory), "--watch-stdin", *args],
                            cwd=directory, env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                            creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0))
    try:
        line = proc.stdout.readline().decode().strip()
        assert line, f"{exe.name} failed to start"
        yield line
    finally:
        proc.stdin.close()
        try:
            proc.wait(timeout=5)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.wait()
        proc.stdout.close()


def client(http, url, token, engine=False):
    assert LOCAL.fullmatch(url)
    headers = {"X-Cut-Token": token} if engine else {"Authorization": "Bearer " + token} if token else {}

    def call(path, body=None, method=None, expected=(200, 201, 204)):
        method = method or ("GET" if body is None else "POST")
        r = http.fetch(url + path, headers=headers, method=method, data=body, max_redirects=0)
        assert r.status in expected, (method, path, r.status)
        assert FAKE not in r.text(), "secret returned"
        if r.ok and r.body():
            return r.json()
    return call


def find(items, name):
    matches = [x for x in items if x["id"] == name]
    assert len(matches) == 1, name
    return matches[0]


def catalog(data):
    cap = find(data["capabilities"], "vision")
    item = find(cap["services"], "a6.vision")
    assert item["unit"] == "张" and item["price"] == 3 and item["default"]
    assert all(k not in item for k in ("apiKey", "baseUrl", "model", "multiplier", "basePrice"))
    assert "a6api.vip" not in json.dumps(data)


def backend(http, info, directory):
    base = info["url"]
    admin = client(http, base, info["admin"])
    user = client(http, base, info["user"])
    anonymous = client(http, base, "")
    for other in (anonymous, user):
        for suffix, method, payload in [("", "GET", None), ("/usage", "GET", None), ("", "PUT", {}),
                                        ("/check", "POST", {}), ("/a6.vision", "DELETE", None)]:
            other(ADMIN + suffix, payload, method, (401, 403))
    initial = admin(ADMIN)
    assert initial["site"] == "https://a6api.vip/v1"
    assert not find(initial["items"], "a6.vision").get("hasKey")
    assert find(initial["items"], "a6.copywrite")["unit"] == "次"
    balance = user(GW + "v1/balance")["points"]
    vision = {"id": "a6.vision", "name": "联调视觉", "capability": "vision", "model": "gpt-4o-mini",
              "basePrice": 1.5, "multiplier": 2, "unit": "张", "enabled": True, "default": True}
    for wrong in (dict(multiplier=0), dict(basePrice=-1), dict(capability="unknown")):
        admin(ADMIN, dict(vision, **wrong), "PUT", (400,))
    admin(ADMIN, dict(vision, price=999), "PUT")
    v = find(admin(ADMIN)["items"], vision["id"])
    assert v["price"] == 3 and not v.get("hasKey") and v["enabled"]
    catalog(anonymous(GW + "ai/catalog"))
    trial = dict(vision, id="a6.title", name="联调标题", capability="title", unit="次", enabled=False)
    admin(ADMIN, dict(trial, apiKey=FAKE), "PUT")
    admin(ADMIN, dict(trial, multiplier=3), "PUT")
    item = find(admin(ADMIN)["items"], trial["id"])
    assert item["price"] == 4.5 and item["hasKey"] and not item.get("apiKey")
    for file in directory.rglob("*"):
        if file.is_file():
            assert FAKE.encode() not in file.read_bytes(), "plaintext key on disk"
    admin(ADMIN + "/" + trial["id"], method="DELETE")
    assert all(x["id"] != trial["id"] for x in admin(ADMIN)["items"])
    assert admin(ADMIN + "/usage")["items"] == []
    assert balance == user(GW + "v1/balance")["points"]
    print("PASS admin-only CRUD, encrypted key storage, multiplier, public catalog and balance", flush=True)
    return balance


def require_preview(http, info):
    admin = client(http, info["url"], info["admin"])
    user = client(http, info["url"], info["user"])
    config = admin(ADMIN)
    vision = find(config["items"], "a6.vision")
    if config.get("preview") is not True or vision.get("hasKey") or vision.get("provider") != "a6":
        raise RuntimeError("refusing to submit outside a keyless preview connector")
    return vision


def preview(http, info, balance):
    admin = client(http, info["url"], info["admin"])
    user = client(http, info["url"], info["user"])
    count = len(admin(ADMIN + "/usage")["items"])
    vision = require_preview(http, info)
    path = GW + "v1/chat/completions"
    message = {"role": "user", "content": "missing image"}
    user(path, dict(model=vision["id"], messages=[message]), expected=(400,))
    assert user(GW + "v1/balance")["points"] == balance
    pixel = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
    image = {"type": "image_url", "image_url": {"url": "data:image/png;base64," + pixel}}
    message["content"] = [{"type": "text", "text": "offline"}, image, image]
    result = user(path, dict(model=vision["id"], messages=[message]))
    assert result["choices"][0]["message"]["content"] == "[]"
    assert user(GW + "v1/balance")["points"] == balance - 6
    rows = admin(ADMIN + "/usage")["items"]
    assert len(rows) == count + 1
    row = rows[0]
    assert row["route"] == vision["id"] and row["simulated"] and row["time"]
    assert row["units"] == 2 and row["points"] == 6 and "模拟" in row["status"]
    print("PASS keyless preview: 3 per frame x 2 frames = 6 temporary points, one usage row")


def guarded_page(browser, url, admin=None):
    page = browser.new_page(viewport={"width": 1540, "height": 960}, service_workers="block")
    errors = []
    page.set_default_timeout(8000)
    page.on("pageerror", lambda e: errors.append(type(e).__name__))

    allowed_quotes = set()

    def guard(route):
        req = route.request
        path = urlsplit(req.url).path
        if req.url.startswith(url + "/"):
            if admin and path.startswith(ADMIN):
                if req.headers.get("authorization") != "Bearer " + admin:
                    errors.append("missing admin authorization")
                if path == ADMIN and req.method == "PUT" and req.post_data_json.get("id") == "a6.vision":
                    return route.continue_()
                if path == ADMIN + "/check":
                    return route.fulfill(json=dict(ok=True, authenticated=False, message="离线模型列表",
                                                   models=["gpt-4o-mini"]))
            if req.method == "GET" or (not admin and re.fullmatch(API + r"projects/[^/]+/open", path)):
                return route.continue_()
            if not admin and path == API + "sfx/auto-plan" and req.method == "POST":
                data = req.post_data_json
                if data.get("mode") == "vision" and data.get("quoteId") in allowed_quotes:
                    allowed_quotes.remove(data["quoteId"])
                    return route.continue_()
            if not admin and path == API + "sfx/vision-quote":
                return route.continue_()
        errors.append("blocked " + path)
        route.abort()

    page.context.route("**/*", guard)
    return page, errors, allowed_quotes


def console(browser, info):
    page, errors, _ = guarded_page(browser, info["url"], info["admin"])
    with page.expect_response(lambda r: r.url == info["url"] + ADMIN and r.status == 200):
        page.goto(info["url"] + "/admin-ui/#token=" + quote(info["admin"], safe=""))
    assert not urlsplit(page.url).fragment
    assert page.evaluate("token => Object.values(sessionStorage).includes(token)", info["admin"])
    row = page.locator("#rows tr").filter(has_text="联调视觉")
    row.get_by_text("编辑", exact=True).click()
    expect(page.locator("#secret")).to_have_value("")
    page.locator("#base").fill("1")
    page.locator("#factor").fill("3")
    page.locator("#save").click()
    expect(page.locator("#notice")).to_contain_text("已保存")
    page.locator("#public").click()
    expect(page.locator("#picker")).to_be_visible()
    page.keyboard.press("Escape")
    page.set_viewport_size({"width": 390, "height": 844})
    page.reload()
    expect(page.locator("body")).to_contain_text("联调视觉")
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    row.get_by_text("编辑", exact=True).click()
    expect(page.locator("#factor")).to_have_value("3")
    assert not errors, errors
    page.context.close()
    print("PASS admin UI session, fragment removal and mobile reload", flush=True)


def editor(browser, http, args, info, directory):
    with service(args.engine, directory, "--addr", "127.0.0.1:0", "--ui", str(args.ui.resolve(strict=True)),
                 HUAHUA_CUT_CLOUD_URL=info["url"], HUAHUA_CUT_CLOUD_TOKEN=info["user"]) as line:
        url = line.split()[-1]
        token = (directory / "mcp-token").read_text().strip()
        api = client(http, url, token, engine=True)
        state = api(API + "cloud")
        assert state["url"] == info["url"] and state["loggedIn"] and not state.get("error")
        data = api(API + "ai/catalog?refresh=1")
        deadline = time.monotonic() + 5
        while data.get("source") != "cloud" and time.monotonic() < deadline:
            time.sleep(0.05)
            data = api(API + "ai/catalog")
        catalog(data)
        pid = api(API + "projects", {"name": "后台联调", "ratio": "16:9"})["id"]
        clip = directory.parent / "synthetic.mp4"
        subprocess.run(["ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i",
                        "testsrc2=size=320x180:rate=24:duration=3", "-c:v", "libx264", str(clip)],
                       check=True, creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0))
        imported = api(API + "projects/" + pid + "/media", dict(paths=[str(clip)]))
        mid = imported["project"]["media"][0]["id"]
        api(API + "projects/" + pid + "/ops", dict(label="视频", ops=[
            dict(type="add_clip", args=dict(mediaId=mid))]))
        page, errors, allowed = guarded_page(browser, url)
        page.goto(url + "/?splash=0&token=" + token)
        for name in ("后台联调", "音乐音效", "音效", "全自动声音设计"):
            page.get_by_text(name, exact=True).first.click()
        expect(page.locator("body")).not_to_contain_text("A6 个人 API")
        with page.expect_response(lambda r: r.url.endswith("/sfx/vision-quote")) as response:
            page.get_by_text(re.compile("视觉增强.*报价")).click()
        q = response.value.json()
        assert q["frames"] == 2 and q["estimatedPoints"] == 6 and not q.get("external")
        section = page.locator(".sound-auto section").filter(has_text="联调视觉")
        expect(section).to_contain_text(re.compile(r"6\s*积分"))
        expect(section.get_by_text(re.compile("^确认付费"))).to_be_disabled()
        section.get_by_text("取消", exact=True).click()
        user = client(http, info["url"], info["user"])
        admin = client(http, info["url"], info["admin"])
        assert not admin(ADMIN + "/usage")["items"]
        before = user(GW + "v1/balance")["points"]
        with page.expect_response(lambda r: r.url.endswith("/sfx/vision-quote")) as again:
            page.get_by_text(re.compile("视觉增强.*报价")).click()
        latest = again.value.json()
        assert latest["estimatedPoints"] == 6 and latest["frames"] == 2
        require_preview(http, info)
        allowed.add(latest["quoteId"])
        section.get_by_role("checkbox").check()
        with page.expect_response(lambda r: r.url.endswith("/sfx/auto-plan"), timeout=45000) as plan:
            section.get_by_text(re.compile("^确认付费")).click()
        assert plan.value.ok, plan.value.text()[:250]
        assert plan.value.json()["events"][0]["query"] == "脚步"
        assert user(GW + "v1/balance")["points"] == before - 6
        rows = admin(ADMIN + "/usage")["items"]
        assert len(rows) == 1 and rows[0]["units"] == 2 and rows[0]["points"] == 6
        assert rows[0]["simulated"] and rows[0]["route"] == "a6.vision"
        assert not errors, errors
        page.context.close()
        print("PASS client login, cloud catalog and quote cancellation and confirmed two-frame simulation")


def main():
    if not __debug__:
        raise RuntimeError("run without -O to enable assertions")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("control", type=Path)
    parser.add_argument("engine", nargs="?", type=Path)
    parser.add_argument("--ui", type=Path, default=ROOT / "apps/huahua-cut-ui/dist")
    parser.add_argument("--api-only", action="store_true")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="cut-control-smoke-") as tmp, sync_playwright() as pw:
        root = Path(tmp)
        with service(args.control, root / "control") as line:
            info = json.loads(line)
            assert info["admin"] and info["user"] and info["admin"] != info["user"]
            http = pw.request.new_context()
            points = backend(http, info, root / "control")
            if not args.api_only:
                browser = pw.chromium.launch()
                try:
                    console(browser, info)
                    if args.engine:
                        editor(browser, http, args, info, root / "editor")
                        points -= 6
                finally:
                    browser.close()
            user = client(http, info["url"], info["user"])
            assert user(GW + "v1/balance")["points"] == points
            preview(http, info, points)
            http.dispose()


if __name__ == "__main__":
    main()
