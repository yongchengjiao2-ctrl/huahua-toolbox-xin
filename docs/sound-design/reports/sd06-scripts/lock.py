"""声音设计正式运营、积分扣费打开时，把其他云端 AI 的入口逐个敲一遍：服务端全拒、不联网、不扣费；剪辑引擎除 /cut/sound/ 外一个请求都不往外发。
路由名单从源码里现找，新加的入口也会测到。用法：python3 lock.py <工作目录>"""
import glob, http.server, threading
from common import *
w = sys.argv[1]; rig = Rig(w).start(); eng = None
try:
    rig.setup(["alice"]); u, t = rig.users["alice"], rig.users["alice"]["token"]; b0 = rig.cfg("alice")["balanceMicros"]; assert rig.cfg("alice")["open"]
    src = "".join(open(f).read() for f in glob.glob(ROOT + "/services/core-engine/internal/cutgw/*.go") if not f.endswith("_test.go"))
    paths = sorted(set(re.findall(r'"(/(?:v1|admin|ai|agent|sfx|chat|tts|asr|image|video)/[A-Za-z0-9/_.-]*)"', src)))
    gen = re.compile(r"chat|messages|responses|generat|speech|transcri|asr|tts|image|video|vision|sfx|sound|music|agent|jobs|quote|voice|embed|rerank|run", re.I)
    opened, tally = [], {}
    for p in paths:
        for tok, who in ((t, "用户"), (rig.admin, "站长")):
            for m in ("POST", "GET"):
                try: r = rig.call(m, "/api/v1/cut" + p, tok, {"model": "x", "messages": [{"role": "user", "content": "hi"}], "input": "hi", "prompt": "hi", "requestId": "lock1"} if m == "POST" else None, headers=REASON); code = 200
                except Refused as e: code = e.status; r = e.body
                tally[code] = tally.get(code, 0) + 1
                if code == 200 and m == "POST" and gen.search(p): opened.append((who, m, p, str(r)[:120]))
    print("      服务端", len(paths), "个路径 × 用户和站长 × POST/GET，回应：", tally)
    ok(not opened, "服务端：声音设计开着时，其他生成类入口没有一个放行", str(opened) if opened else "")
    try: rig.call("POST", "/api/v1/cut/admin/runtime-mode", rig.admin, {"mode": "live"}, headers=REASON); ok(False, "站长把旧的运行模式改成 live：应该拒绝")
    except Refused as e: ok(e.status == 403, "站长把旧的运行模式改成 live：拒绝", e.body[:90])
    ok(not [x for x in map(json.loads, open(rig.vlog)) if x["kind"] in ("generate", "split")] and rig.cfg("alice")["balanceMicros"] == b0, "供应商没收到任何生成请求，余额没动")

    # 剪辑引擎：前面放一个只记录、照样转发的代理
    sent = []
    class P(http.server.BaseHTTPRequestHandler):
        def log_message(s, *a): pass
        def go(s):
            body = s.rfile.read(int(s.headers.get("Content-Length") or 0)); sent.append(s.command + " " + s.path)
            q = urllib.request.Request(rig.url + s.path, data=body or None, method=s.command, headers={k: v for k, v in s.headers.items() if k.lower() not in ("host", "content-length")})
            try: r = urllib.request.urlopen(q, timeout=10); c, b = r.status, r.read()
            except urllib.error.HTTPError as e: c, b = e.code, e.read()
            s.send_response(c); s.send_header("Content-Length", str(len(b))); s.end_headers(); s.wfile.write(b)
        do_GET = do_POST = do_PUT = do_DELETE = go
    pr = http.server.ThreadingHTTPServer(("127.0.0.1", 0), P); threading.Thread(target=pr.serve_forever, daemon=True).start()
    d = w + "/lock-cut"; subprocess.run(["rm", "-rf", d]); os.makedirs(d)
    f = os.open(d + "/toolbox-session.json", os.O_CREAT | os.O_WRONLY, 0o600); os.write(f, json.dumps({"mode": "remote", "url": f"http://127.0.0.1:{pr.server_port}", "token": t, "user": {"id": u["id"], "username": "alice"}}).encode()); os.close(f)
    env = {**os.environ, "HUAHUA_CUT_CLOUD": "1", "HUAHUA_CLOUD_AI": "live", "HUAHUA_CUT_MODE": "live"}
    eng = subprocess.Popen([w + "/bin/cut-engine", "--data", d, "--addr", "127.0.0.1:0"], stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, env=env, text=True)
    for l in eng.stdout:
        if m := re.search(r"READY (\S+)", l): E = m[1]; break
    threading.Thread(target=lambda: [0 for _ in eng.stdout], daemon=True).start()
    H = {"X-Cut-Token": json.load(open(d + "/engine.json"))["token"]}
    src = "".join(open(f).read() for f in glob.glob(ROOT + "/services/core-engine/internal/cut/*.go") if not f.endswith("_test.go"))
    routes = sorted(set(re.findall(r'api\("(GET|POST|PUT|DELETE) (/api/cut/[^"]*)"', src))); codes = {}
    pid = rig.call("POST", "/api/cut/projects", body={"name": "锁", "ratio": "16:9"}, base=E, headers=H); pid = (pid.get("project") or pid)["id"]
    skip = re.compile(r"/events|/shutdown|/quit|/speech/|/install|/reveal|/pick|/browse|DELETE")
    n = 0
    for m, p in routes:
        if skip.search(m + p) or "/sound/" in p: continue
        n += 1; q = re.sub(r"\{[a-zA-Z.]+\}", lambda x: pid if "projects/{id}" in p else "x", p)
        try: rig.call(m, q, base=E, headers=H, body={"projectId": pid, "text": "配个雷声", "message": "配个雷声", "prompt": "雷声", "requestId": "lock2", "kinds": ["fx"], "durationUs": 5000000} if m != "GET" else None, timeout=6); c = 200
        except Refused as e: c = "mcp_only" if "mcp_only" in e.body else e.status
        except Exception as e: c = type(e).__name__
        codes[c] = codes.get(c, 0) + 1
    time.sleep(2); other = [x for x in sent if "/api/v1/cut/sound/" not in x]
    ok(n > 60 and not other and codes.get("mcp_only", 0) >= 20, f"引擎：{n} 个本机接口都敲过，除声音设计外没有任何请求发往云端", f"{codes} 发出 {len(sent)} 个" + str(other[:5] or ""))
    c = rig.call("GET", "/api/cut/sound/config", base=E, headers=H); ok(c["open"] is True, "同一个引擎里声音设计是开着的")
    ok(rig.cfg("alice")["balanceMicros"] == b0, "敲完余额一分没动")
finally:
    if eng: eng.kill()
    rig.stop()
print("全部通过" if not fails else f"{len(fails)} 项没过"); sys.exit(bool(fails))
