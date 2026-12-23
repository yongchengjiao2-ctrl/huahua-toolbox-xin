"""往演示环境里放数据：4 个对话 Skill（走完 预览 → 灰度 → 验收 → 全量）、2 个草稿。只连本机。"""
import json, urllib.request, urllib.error, pathlib, time
CORE, CUT, MEDIA = "http://127.0.0.1:18661", "http://127.0.0.1:18688", pathlib.Path("/tmp/hh/media")
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
def call(base, method, path, body=None, **headers):
    req = urllib.request.Request(base + path, method=method, data=None if body is None else json.dumps(body).encode(), headers={"Content-Type": "application/json", **headers})
    try:
        with opener.open(req) as r: return json.loads(r.read() or b"{}")
    except urllib.error.HTTPError as e:
        raise SystemExit(f"{method} {path} {e.code} {e.read()[:400].decode()}")
login = call(CORE, "POST", "/api/v1/auth/login", {"username": "siteadmin", "password": "Admin@2026x"})
token, uid = login["token"], login["user"]["id"]
A = {"Authorization": "Bearer " + token, "X-Admin-Reason": "publishing"}
admin = "/api/v1/cut/admin/"
F = "cut.agent"
call(CORE, "PUT", admin + "channels", {"id": "demo", "name": "演示渠道", "directory": "manual", "baseUrl": "https://mock.invalid/v1", "credential": "fixture-key",
  "models": [{"source": "manual", "id": "chat-m", "kind": "text", "protocol": "chat", "capability": "agent", "basePrice": 1, "multiplier": 1, "parameters": {"max_tokens": 900}}]}, **A)
S = [("auto-cut", "自动切点", "按节拍和台词找切点，压缩停顿", 2), ("captions", "字幕制作", "听写对白、断句、铺字幕", 2), ("audio-polish", "音频整理", "压低音乐、统一音量、加淡变", 2), ("render-qc", "成片质检", "抽看画面，检查字幕与接缝", 3)]
skills = [dict(id=i, skillId=i, featureId=F, name=n, category="自由", description=d, summary=d, prompt="仅演示", enabled=True, selected=True, sort=n0,
               inputs={k: "hidden" for k in ("script", "suggestion", "duration", "voice", "sound", "subtitle")},
               pricing=dict(unit="call", points=p, basis="input", rounding="ceil")) for n0, (i, n, d, p) in enumerate(S)]
path = admin + "edit-skills"
call(CORE, "PUT", path + "?draft=1", dict(rev=call(CORE, "GET", path, **A)["rev"], rules=[], skills=skills), **A)
call(CORE, "PUT", admin + "routes", dict(id="demo.agent", channelId="demo", useChannelKey=True, name="演示", price=2, capability="agent", kind="chat", baseUrl="https://mock.invalid/v1", model="chat-m", unit="次", enabled=True), **A)
for i, *_ in S:
    primary = dict(routeId="demo.agent", accountId="channel:demo", model="chat-m", supplierId="https://mock.invalid/v1")
    call(CORE, "PUT", admin + "workflows", dict(featureId=F, planId=i, minClientVersion="6.9.17", steps=[dict(id="talk", featureId=F, skillId=i, primary=primary, parameters={}, onFailure="stop")]), **A)
T = {"X-Cut-Token": json.load(open("/tmp/hh/cut/engine.json"))["token"]}
rel = "/api/v1/webmaster/config-release"
def act(action):
    st = call(CORE, "GET", rel, **A)
    call(CORE, "POST", rel, dict(Action=action, Tester=uid, Plans=[dict(FeatureID=F, PlanID=i) for i, *_ in S], Seq=st["Seq"], Revision=st["Live"]["Revision"]), **A)
act("preview"); act("pilot")
# 验收前必须由测试账号在剪辑端同步过这次灰度：让剪辑引擎真的登录并同步
call(CUT, "POST", "/api/cut/cloud/login", {"url": CORE, "username": "siteadmin", "password": "Admin@2026x"}, **T)
for _ in range(20):
    c = call(CUT, "GET", "/api/cut/ai/catalog?refresh=1", **T)
    if len((c.get("release") or {}).get("plans") or []) == len(S): break
    time.sleep(0.5)
time.sleep(1)
act("pass"); act("full")
def ops(pid, label, *steps): return call(CUT, "POST", f"/api/cut/projects/{pid}/ops", {"label": label, "ops": [dict(type=t, args=a) for t, a in steps]}, **T)
def media(pid, names): return {m["name"].rsplit(".", 1)[0]: m["id"] for m in call(CUT, "POST", f"/api/cut/projects/{pid}/media", {"paths": [str(MEDIA / n) for n in names]}, **T)["project"]["media"]}
U = 1_000_000
covers = [("山里的球场", "长辈静坐", 200), ("茶馆旧事", "茶室对话", 54), ("雨夜来信", "雨窗特写", 128), ("霸总归来 第2集", "夜市相遇", 106)]
for name, m, _ in covers:
    p = call(CUT, "POST", "/api/cut/projects", {"name": name, "ratio": "9:16", "fps": 25}, **T)
    ids = media(p["id"], [m + ".mp4"])
    ops(p["id"], "x", *[("add_clip", {"mediaId": ids[m], "startUs": i * 12 * U, "durationUs": 12 * U}) for i in range(3)])
p = call(CUT, "POST", "/api/cut/projects", {"name": "霸总归来 第1集", "ratio": "9:16", "fps": 25}, **T); pid = p["id"]
names = ["归来·庭院回身.mp4", "花径长廊.mp4", "雨窗特写.mp4", "茶室对话.mp4", "夜市相遇.mp4", "河岸夜景.mp4", "路口俯拍.mp4", "长辈静坐.mp4", "紧张鼓点.mp3", "雨声环境.wav"]
ids = media(pid, names)
at = 0
for n, d in (("归来·庭院回身", 6.2), ("花径长廊", 4.9), ("雨窗特写", 4.25), ("茶室对话", 6.1)):
    r = ops(pid, "放入 " + n, ("add_clip", {"mediaId": ids[n], "startUs": int(at * U), "durationUs": int(d * U), "inUs": 2 * U}))
    at += d
proj = r["project"]
main = next(t for t in proj["tracks"] if t.get("main"))
for c in main["clips"]: r = ops(pid, "分离原声", ("detach_audio", {"clipId": c["id"]}))
empty = next(t for t in r["project"]["tracks"] if t["kind"] == "audio" and not t.get("clips"))
ops(pid, "删空轨", ("delete_track", {"trackId": empty["id"]}))
r = ops(pid, "配乐", ("add_track", {"kind": "audio", "name": "音乐"}))
music = r["project"]["tracks"][-1]["id"]
ops(pid, "配乐", ("add_clip", {"mediaId": ids["紧张鼓点"], "trackId": music, "startUs": 0, "durationUs": 36 * U}))
ops(pid, "画中画", ("add_track", {"kind": "video", "name": "画中画"}))
r = ops(pid, "字幕", ("add_text", {"text": "三年了，我回来了", "startUs": 2 * U, "durationUs": 4_500_000, "y": -0.62, "style": {"align": "center", "size": 0.036, "color": "#FFFFFF", "stroke": "#000000", "strokeWidth": 0.06, "bold": True}}))
json.dump({"pid": pid, "token": T["X-Cut-Token"]}, open("/tmp/hh/demo.json", "w"))
print("ok", pid, [(t["kind"], t["name"], len(t.get("clips") or [])) for t in r["project"]["tracks"]])
