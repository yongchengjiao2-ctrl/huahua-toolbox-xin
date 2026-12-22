"""Offline acceptance against the built UI and a real, disposable Cut engine."""
import argparse
from contextlib import contextmanager
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
from urllib.parse import urlsplit

from playwright.sync_api import sync_playwright, expect

ROOT = Path(__file__).resolve().parents[3]
API = "/api/cut/"
SFX = API + "sfx/"


@contextmanager
def engine(args, empty):
    with tempfile.TemporaryDirectory(prefix="cut-auto-") as tmp:
        d = Path(tmp)
        items = []
        if not empty:
            for name, hz in [("木门重关", 130), ("脚步", 410)]:
                wav = d / (name + ".wav")
                subprocess.run(["ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i",
                                f"sine=frequency={hz}:duration=0.35:sample_rate=48000",
                                "-af", "afade=t=out:d=0.35,adelay=300,apad=whole_dur=2",
                                str(wav)], check=True)
                items.append(dict(Name=wav.name, FullPath=str(wav), SourceRoot=tmp,
                                  RelativePath=wav.name, Extension=".wav", Kind="音效",
                                  DurationSeconds=2))
        idx = d / "index.json"
        original = json.dumps(dict(RootPath=tmp, Items=items))
        idx.write_text(original, encoding="utf8")
        env = {k: v for k, v in os.environ.items() if not k.upper().startswith("HUAHUA")}
        env.update(HUAHUA_AUDIO_INDEX_PATH=str(idx), HUAHUA_CUT_CLOUD_URL="http://127.0.0.1:9",
                   APPDATA=tmp, LOCALAPPDATA=tmp, USERPROFILE=tmp, HOME=tmp, TEMP=tmp, TMP=tmp)
        for key in ("HUAHUA_CUT_SOUND_TOOLS", "HUAHUA_CUT_PYTHON"):
            if key in os.environ:
                env[key] = os.environ[key]
        env["PYTHONDONTWRITEBYTECODE"] = "1"
        proc = subprocess.Popen([str(args.engine.resolve(strict=True)), "--data", tmp,
                                 "--addr", "127.0.0.1:0", "--ui", str(args.ui.resolve(strict=True)),
                                 "--watch-stdin"], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                cwd=tmp, env=env, creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0))
        try:
            url = proc.stdout.readline().decode().strip().split()[-1]
            assert re.fullmatch(r"http://127\.0\.0\.1:\d+", url)
            token = (d / "mcp-token").read_text().strip()
            assert token
            yield url, token
        finally:
            proc.stdin.close()
            try:
                proc.wait(timeout=5)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()
            assert idx.read_text(encoding="utf8") == original, "toolbox index changed"


def scenario(page, url, token, empty, baseline):
    headers = {"X-Cut-Token": token}
    errors = []
    page.set_default_timeout(15000)
    page.on("pageerror", lambda e: errors.append(str(e)[:100]))

    def guard(route):
        req = route.request
        path = urlsplit(req.url).path
        if (not req.url.startswith(url + "/") or
                path.startswith((SFX + "jobs", SFX + "quote", SFX + "vision-quote", API + "ai/tasks")) and req.method == "POST" or
                path == SFX + "auto-plan" and req.post_data_json.get("mode") != "local"):
            errors.append("blocked " + path)
            route.abort()
        else:
            route.continue_()

    page.route("**/*", guard)

    def call(path, body=None, status=200, auth=headers):
        r = page.request.fetch(url + API + path, method="GET" if body is None else "POST",
                               data=body, headers=auth, max_redirects=0)
        assert r.status == status, (path, r.status, r.text()[:180])
        if status == 200:
            return r.json()

    def create(name):
        return call("projects", dict(name=name, ratio="16:9"))["id"]

    a, b = create("验收甲"), create("验收乙")
    pa, pb = "projects/" + a, "projects/" + b
    ops = [dict(type="add_text", args=dict(text=text, startUs=t, durationUs=3000000))
           for t, text in [(1000000, "关门"), (5000000, "脚步")]]
    call(pa + "/ops", dict(ops=ops, label="字幕"))
    before = call(pa)["project"]
    other = call(pb)["project"]
    paths = [("music?kind=音效", None), ("sfx/plan?projectId=" + a, None)]
    if not baseline:
        paths.extend([("sfx/listener", None), ("sfx/annotations?projectId=" + a, None)])
        paths.extend(("sfx/" + key, {}) for key in
                     ["listen", "listen/save", "auto-plan", "auto-apply", "vision-quote"])
    for path, body in paths:
        for auth in [{}, {"X-Cut-Token": "wrong"}]:
            call(path, body, 401, auth)
        for origin in ("https://example.invalid", "http://localhost.invalid",
                       "http://127.0.0.1.invalid", "https://cut.huahua.local.invalid"):
            if not baseline or origin == "https://example.invalid":
                call(path, body, 403, dict(headers, Origin=origin))
    print("PASS session checks", len(paths), flush=True)

    def click(name):
        page.get_by_text(name, exact=True).first.click()

    def open_picker(name):
        click(name)
        click("音乐音效")
        click("音效")

    page.goto(url + "/?splash=0&token=" + token)
    open_picker("验收甲")
    if empty:
        expect(page.get_by_text("音效库为空", exact=False).first).to_be_visible()
    else:
        page.get_by_label("搜索音效").fill("木门 重关 /金属")
        row = page.locator(".music-row").filter(has_text="木门重关")
        expect(row).to_have_count(1)
        row.locator(".nm").click()
        click("试听选段")
        page.locator(".sfx-picker").get_by_text("停止", exact=True).first.click()
        assert not call(pa)["project"]["media"]
    print("PASS", "empty library" if empty else "search and preview", flush=True)
    if not baseline:
        automatic(page, call, click, open_picker, before, empty, b)
    assert call(pb)["project"]["tracks"] == other["tracks"]
    assert not call(pb)["project"]["media"]
    assert not errors, errors


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("engine", type=Path)
    parser.add_argument("--ui", type=Path, default=ROOT / "apps/huahua-cut-ui/dist")
    parser.add_argument("--baseline", action="store_true", help="only check legacy search/session")
    args = parser.parse_args()
    if not __debug__:
        parser.error("run without -O")
    with sync_playwright() as pw:
        browser = pw.chromium.launch()
        try:
            for empty in (False, True):
                with engine(args, empty) as (url, token):
                    page = browser.new_page(viewport=dict(width=1500, height=960), service_workers="block")
                    try:
                        scenario(page, url, token, empty, args.baseline)
                    finally:
                        page.close()
        finally:
            browser.close()


def action(page, path, trigger):
    with page.expect_response(lambda r: urlsplit(r.url).path == API + path, timeout=60000) as res:
        trigger()
    assert res.value.ok, (path, res.value.status, res.value.text()[:180])
    return res.value.json()


def automatic(page, call, click, open_picker, before, empty, b):
    pid = before["id"]
    pa = "projects/" + pid
    req = dict(projectId=pid, rev=before["rev"], mode="local", startUs=0, endUs=8000000)
    call("sfx/vision-quote", req, 401)
    call("sfx/auto-plan", dict(req, mode="vision"), 400)
    call("sfx/auto-plan", dict(req, mode="vision", quoteId="invalid"), 400)
    call("sfx/auto-plan", dict(req, rev=req["rev"] + 1), 409)
    click("全自动声音设计")
    button = page.get_by_role("button", name="本地一键铺轨")
    applied = []
    page.on("request", lambda r: applied.append(r.post_data_json)
            if urlsplit(r.url).path == SFX + "auto-apply" else None)
    plan = action(page, "sfx/auto-plan", button.click if empty else lambda: click("先预览方案"))
    events = plan["events"]
    assert [e["targetUs"] for e in events] == [1000000, 5000000], events
    assert call(pa)["project"]["tracks"] == before["tracks"]
    assert not applied
    if empty:
        expect(page.get_by_text("已匹配 0 / 2 处")).to_be_visible()
        assert plan["warnings"] and not any(e.get("libraryId") or e.get("mediaId") for e in events)
        assert not call(pa)["project"]["media"] and not applied
        print("PASS empty plan, no fallback job")
        return

    # Simulate ONLY the quote. Any actual vision plan is blocked by guard.
    page.route("**/sfx/vision-quote", lambda route: route.fulfill(
        json=dict(model="offline", frames=3, estimatedPoints=12, quoteId="stub")), times=1)
    click("云端视觉增强 · 查看报价")
    confirm = page.get_by_role("button", name="确认付费分析并预览")
    expect(confirm).to_be_disabled()
    page.get_by_label("同意本次上传并扣费").check()
    expect(confirm).to_be_enabled()
    page.locator(".sound-auto").get_by_text("取消", exact=True).click()
    expect(confirm).to_have_count(0)
    assert len({e["libraryId"] for e in events}) == 2
    expect(page.get_by_text("已匹配 2 / 2 处")).to_be_visible()
    # Force failure after staging one valid item.
    invalid = [events[0], dict(events[1], libraryId="missing")]
    call("sfx/auto-apply", dict(req, events=invalid), 400)
    unchanged = call(pa)["project"]
    assert not unchanged["media"] and unchanged["rev"] == before["rev"]
    action(page, "sfx/auto-apply", button.click)
    assert len(applied) == 1 and applied[0]["projectId"] == pid
    placed = call(pa)["project"]
    clips = [c for t in placed["tracks"] if t.get("audioRole") == "sfx" for c in t["clips"]]
    assert len(clips) == 2
    assert {c["sfxMeta"]["eventId"] for c in clips} == {e["eventId"] for e in events}
    assert sorted(c["startUs"] + c["sfxMeta"].get("syncUs", 0) - c.get("inUs", 0)
                  for c in clips) == [1000000, 5000000]
    call("sfx/auto-apply", applied[0], 409)
    call(pa + "/undo?rev=" + str(before["rev"]), {}, 409)
    assert call(pa)["project"]["rev"] == placed["rev"]
    assert not call("sfx/auto-plan", dict(req, rev=placed["rev"]))["events"]
    media_id = placed["media"][0]["id"]
    note = dict(projectId=b, mediaId=media_id, tags=["禁止串写"], syncUs=0)
    call("sfx/listen/save", note, 400)
    assert not call("sfx/annotations?projectId=" + b)["items"]
    assert not call("sfx/annotations?projectId=" + pid)["items"]
    action(page, pa + "/undo", lambda: click("撤销本次铺轨"))
    undone = call(pa)["project"]
    assert undone["tracks"] == before["tracks"] and not undone["media"]
    print("PASS preview, placement, stale revision, deduplication, group undo", flush=True)
    listen(page, call, click, pid)

    # Hold a genuine response until the user has entered project B.
    click("全自动声音设计")
    held = []

    def delay(route):
        assert route.request.post_data_json["mode"] == "local"
        held.append((route, route.fetch()))

    page.route("**/sfx/auto-plan", delay, times=1)
    button.click()
    for _ in range(100):
        if held:
            break
        page.wait_for_timeout(50)
    route, response = held.pop()
    assert response.ok and len(response.json()["events"]) == 2
    page.get_by_title("首页", exact=True).click()
    open_picker("验收乙")
    with page.expect_response(lambda r: urlsplit(r.url).path == SFX + "auto-plan"):
        route.fulfill(response=response)
    click("全自动声音设计")
    expect(button).to_be_disabled()
    expect(page.locator(".sound-auto").get_by_text("已匹配 2 / 2 处")).to_have_count(0)
    assert len(applied) == 1 and call(pa)["project"]["tracks"] == before["tracks"]
    print("PASS project switch with delayed plan")


def listen(page, call, click, pid):
    model = call("sfx/listener")
    assert model["available"], model
    click("AI 听音打标")
    page.get_by_label("检索音效库").fill("木门")
    click("检索音效")
    result = action(page, "sfx/listen", lambda: click("听音"))
    assert result["model"] and result["tags"] and result["description"], result
    assert 0 <= result["confidence"] <= 1 and 0 <= result["syncUs"] < 2000000
    assert not result["cached"] and abs(result["syncUs"] - 300000) <= 30000, result
    library = call("music?kind=音效&q=木门")["items"][0]["id"]
    address = dict(projectId=pid, libraryId=library)
    call("sfx/listen/save", dict(address, mediaId="unknown", tags=["invalid"]), 400)
    call("sfx/listen/save", dict(address, syncUs=2000000, tags=["invalid"]), 400)
    tag = "验收脉冲"
    search = "music?kind=音效&q=" + tag
    assert not call(search)["total"]
    page.get_by_label("标签", exact=True).fill(tag)
    page.get_by_label("声音描述", exact=True).fill("短促低音")
    page.get_by_label("同步点（秒）", exact=True).fill("0.3")
    action(page, "sfx/listen/save", lambda: click("审核并保存"))
    saved = call(search)["items"]
    assert len(saved) == 1 and saved[0]["id"] == library and saved[0]["syncUs"] == 300000
    stale = dict(tags=result["previousTags"], description=result["previousDescription"], syncUs=result["previousSyncUs"])
    call("sfx/listen/save", dict(address, expected=stale, tags=["过期写入"]), 400)
    cached = call("sfx/listen", address)
    assert cached["cached"] and cached["previousDescription"] == "短促低音"
    action(page, "sfx/listen/save", lambda: click("撤销保存"))
    assert not call(search)["total"]
    restored = call("sfx/listen", address)
    for key in ["previousTags", "previousSyncUs", "previousDescription"]:
        assert (result.get(key) or None) == (restored.get(key) or None), key
    print("PASS listen, save, cached read, search, restore", result["model"], flush=True)


if __name__ == "__main__":
    main()
