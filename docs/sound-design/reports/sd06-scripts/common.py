"""SD-06 公用：起正式 core-engine 和假供应商、建账号、下单，以及绕开产品代码直接读各处的账。只用标准库和 cryptography。"""
import base64, hashlib, json, math, os, re, signal, sqlite3, subprocess, sys, time, urllib.error, urllib.request, uuid
from datetime import datetime, timedelta, timezone
from cryptography.hazmat.primitives.ciphers.aead import AESGCM

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(HERE + "/../../../..")
KINDS = ["fx", "foley", "music", "voice", "ambience"]
MASTER = "sd06-master-key-" + "m" * 24
# 特征字符串：任何一个出现在用户侧就是泄露
FAKE = {"apiKey": "SD06FAKEARKKEY-7f3e91c2ab", "accessKey": "SD06FAKEACCESS-55d0", "secretKey": "SD06FAKESECRET-c81e77", "bucket": "sd06-bucket", "model": "sd06-model-zz9"}
PRICES = {"base": 123_457, "fx": 333_333, "foley": 1, "music": 700_001, "voice": 299_999, "ambience": 999_999, "split": 217_391}


class Refused(Exception):
    def __init__(s, status, body): super().__init__(f"{status} {body[:300]!r}"); s.status, s.body = status, body
    @property
    def code(s):
        try: return json.loads(s.body)["error"]["code"]
        except Exception: return ""


class Rig:
    def __init__(s, work, port=18661, billing=True, keep="", fresh=True, ctl=18670):
        s.w, s.port, s.billing, s.ctl = os.path.abspath(work), port, billing, ctl
        s.dir = f"{s.w}/run-{port}"
        if fresh: subprocess.run(["rm", "-rf", s.dir], check=True)
        os.makedirs(s.dir + "/data", exist_ok=True)
        s.url, s.vlog, s.log = f"http://127.0.0.1:{port}", s.dir + "/vendor.jsonl", s.dir + "/server.log"
        s.users, s.seen = {}, []
        s.vendor = s.srv = None
        a = ["-tls", open(s.w + "/ip").read().strip() + ":443", "-ctl", f"127.0.0.1:{ctl}", "-cert", s.w + "/cert.pem", "-key", s.w + "/key.pem", "-log", s.vlog]
        if keep: os.makedirs(keep, exist_ok=True); a += ["-keep", keep]
        s.vendor = subprocess.Popen([s.w + "/bin/vendor", *a])

    # ---- 进程 ----
    def start(s):
        env = {**os.environ, "HUAHUA_MASTER_KEY": MASTER, "HUAHUA_ADMIN_USER": "sd06root", "HUAHUA_ADMIN_PASSWORD": "Root#Pass2026", "HUAHUA_DISABLE_AUTO_SCHEDULER": "1",
               "HUAHUA_LAN_DISCOVERY_PORT": "0", "HUAHUA_ENABLE_POINTS_BILLING": "true" if s.billing else "false"}
        s.srv = subprocess.Popen(["bash", HERE + "/rig.sh", "run", s.w, s.w + "/bin/core-engine", "-mode", "server", "-addr", f"127.0.0.1:{s.port}", "-data-dir", s.dir + "/data"],
                                 cwd=ROOT + "/services/core-engine", env=env, stdout=open(s.log, "ab"), stderr=subprocess.STDOUT)
        for _ in range(400):
            try: urllib.request.urlopen(s.url + "/api/v1/health", timeout=2).read(); return s
            except Exception:
                if s.srv.poll() is not None: raise SystemExit("core-engine 没起来，看 " + s.log)
                time.sleep(.05)
        raise SystemExit("core-engine 超时")
    def kill(s, sig=signal.SIGKILL): s.srv.send_signal(sig); s.srv.wait()
    def stop(s):
        if s.srv and s.srv.poll() is None: s.kill(signal.SIGTERM)
        s.vendor.kill()

    # ---- 请求 ----
    def call(s, method, path, token="", body=None, raw=None, ctype="application/json", timeout=20, headers=None, base=None):
        data = raw if raw is not None else (json.dumps(body).encode() if body is not None else None)
        r = urllib.request.Request((base or s.url) + path, data=data, method=method, headers={"Content-Type": ctype, **({"Authorization": "Bearer " + token} if token else {}), **(headers or {})})
        try:
            with urllib.request.urlopen(r, timeout=timeout) as f: b, h = f.read(), f.headers
        except urllib.error.HTTPError as e:
            b = e.read(); s.seen.append((path, token, b + str(e.headers).encode())); raise Refused(e.code, b.decode("utf8", "replace")) from None
        s.seen.append((path, token, b + str(h).encode()))
        return json.loads(b) if "json" in h.get("Content-Type", "") else b
    def login(s, name, pw): return s.call("POST", "/api/v1/auth/login", body={"username": name, "password": pw})["token"]
    def setup(s, names, mode="live", points=1000, prices=PRICES):
        s.admin = s.login("sd06root", "Root#Pass2026")
        for n in names:
            u = s.call("POST", "/api/v1/admin/users/create", s.admin, {"username": n, "password": "User#Pass2026", "displayName": n, "role": "user"}, headers=REASON)["user"]
            s.users[n] = {"id": u["id"], "token": s.login(n, "User#Pass2026")}
            if points: s.call("POST", "/api/v1/admin/membership/grant", s.admin, {"userId": u["id"], "points": points, "note": "sd06"}, headers=REASON)
        s.config(mode=mode, prices=prices, secrets=True, testers=[u["id"] for u in s.users.values()])
    def config(s, mode=None, prices=None, secrets=False, testers=None, **more):
        now = s.call("GET", "/api/v1/cut/admin/sound/config", s.admin)
        b = {"version": now["version"], "confirmLive": True, **more}
        if mode: b["mode"] = mode
        if testers is not None: b["testerIds"] = testers
        if prices: b.update(baseMicros=prices["base"], splitMicros=prices["split"], splitOpen=True, kinds={k: {"open": True, "micros": prices[k]} for k in KINDS}, cost={"generateYuanPerMin": 6.137, "splitYuanPerMin": 0.3571})
        if secrets: b.update(model=FAKE["model"], apiKey=FAKE["apiKey"], storage={k: FAKE[k] for k in ("bucket", "accessKey", "secretKey")})
        return s.call("PUT", "/api/v1/cut/admin/sound/config", s.admin, b, headers=REASON)
    def ctl_(s, path, body=None): return s.call("POST", path, body=body or {}, base=f"http://127.0.0.1:{s.ctl}")
    def cfg(s, u): return s.call("GET", "/api/v1/cut/sound/config", s.users[u]["token"])
    def quote(s, u, action, kinds, us, version=None):
        return s.call("POST", "/api/v1/cut/sound/quotes", s.users[u]["token"], {"action": action, "kinds": kinds, "durationUs": us, "configVersion": version or s.cfg(u)["version"]})
    def submit(s, u, quote, request, prompt, media, timeout=30):
        b = uuid.uuid4().hex
        meta = json.dumps({"quoteId": quote, "requestId": request, "prompt": prompt, "sha256": hashlib.sha256(media).hexdigest()}, ensure_ascii=False).encode()
        raw = b"".join([f'--{b}\r\nContent-Disposition: form-data; name="meta"\r\n\r\n'.encode(), meta, f'\r\n--{b}\r\nContent-Disposition: form-data; name="media"; filename="m"\r\n\r\n'.encode(), media, f"\r\n--{b}--\r\n".encode()])
        return s.call("POST", "/api/v1/cut/sound/jobs", s.users[u]["token"], raw=raw, ctype="multipart/form-data; boundary=" + b, timeout=timeout)
    def job(s, u, jid): return s.call("GET", "/api/v1/cut/sound/jobs/" + jid, s.users[u]["token"])
    def wait(s, u, jid, secs=60):
        end = time.time() + secs
        while time.time() < end:
            j = s.job(u, jid)
            if j["status"] in ("ready", "partial", "failed"): return j
            time.sleep(.1)
        raise AssertionError("等不到结果 " + json.dumps(j, ensure_ascii=False))

    # ---- 直接读各处的账 ----
    def sql(s, db, q):
        c = sqlite3.connect(f"file:{s.dir}/data/sound-design/{db}?mode=ro", uri=True); c.row_factory = sqlite3.Row
        try: return [dict(r) for r in c.execute(q)]
        finally: c.close()
    def books(s):
        key = hashlib.sha256(b"jobs:" + hashlib.sha256(b"huahua-sound-design:" + MASTER.encode()).digest()).digest()
        jobs = {}
        for r in s.sql("sound.sqlite", "SELECT * FROM jobs"):
            p = r["payload"]; jobs[r["id"]] = {**json.loads(AESGCM(key).decrypt(p[:12], p[12:], r["id"].encode())), "_row": {k: r[k] for k in ("phase", "failed", "review", "audio", "seq")}}
        m = json.load(open(s.dir + "/data/membership_ledger_v6.json")) if os.path.exists(s.dir + "/data/membership_ledger_v6.json") else find_members(s.dir + "/data")
        return {"quotes": {q["order_id"]: q for q in s.sql("billing.db", "SELECT * FROM quotes WHERE order_id IS NOT NULL")},
                "ledger": {l["order_id"]: l for l in s.sql("billing.db", "SELECT * FROM ledger")}, "jobs": jobs, "members": m,
                "vendor": [json.loads(l) for l in open(s.vlog)]}
    def orders(s, state=""):
        out, before = [], ""
        while True:
            v = s.call("GET", f"/api/v1/cut/admin/sound/orders?limit=50&state={state}&before={before}", s.admin)["items"]
            out += v
            if len(v) < 50: return out
            before = v[-1]["jobId"]
    def report(s):
        d = datetime.now(timezone(timedelta(hours=8))); rows, page = [], 1
        while True:
            v = s.call("GET", f"/api/v1/webmaster/business-report?view=ledger&page={page}&from={(d - timedelta(days=1)):%Y-%m-%d}&to={(d + timedelta(days=1)):%Y-%m-%d}", s.admin)
            rows += v["Rows"] or []
            if len(rows) >= v["Total"] or not v["Rows"]: return v, rows
            page += 1


REASON = {"X-Admin-Reason": "configuration"}
def find_members(d):
    for root, _, files in os.walk(d):
        if "membership_ledger_v6.json" in files: return json.load(open(root + "/membership_ledger_v6.json"))
    raise SystemExit("找不到会员账本")
def ceil_div(a, b): return -(-a // b)
def lines_of(prices, action, kinds, us):
    """按约定第 4 条自己算一遍明细，不用产品代码。"""
    ids = ([("base", prices["base"])] + [(k, prices[k]) for k in KINDS if k in kinds]) if action == "design" else [(k, prices["split"]) for k in KINDS if k in kinds]
    return [(i, ceil_div(p * us, 1_000_000)) for i, p in ids]
def video(work, secs, size="640x360", fps=12):
    p = f"{work}/v-{secs}-{size}.mp4"
    if not os.path.exists(p): subprocess.run(["ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", f"testsrc=size={size}:rate={fps}:duration={secs}", "-an", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", p], check=True)
    return open(p, "rb").read()
def wave(work, secs, seed=1):
    p = f"{work}/a-{secs}-{seed}.wav"
    if not os.path.exists(p): subprocess.run(["ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", f"anoisesrc=c=pink:a=0.4:seed={seed}:d={secs}:r=44100", "-ac", "2", "-c:a", "pcm_s16le", "-bitexact", "-map_metadata", "-1", p], check=True)
    return open(p, "rb").read()
def leaks(blob, extra=()):
    if isinstance(blob, str): blob = blob.encode()
    words = [FAKE[k] for k in FAKE] + [base64.b64encode(FAKE["apiKey"].encode()).decode().rstrip("=")[:-2], MASTER, "volces.com", "X-Tos-Signature", "tos://", "seed-audio", *extra]
    return [w for w in words if w.encode() in blob]

fails = []
def ok(cond, what, detail=""):
    if not cond: fails.append(what)
    if not cond or detail != "quiet": print(("  ✓ " if cond else "  ✗ ") + what + (f"  {detail}" if detail not in ("", "quiet") else ""), flush=True)
    return cond
