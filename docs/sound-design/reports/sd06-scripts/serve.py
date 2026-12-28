"""给界面走查用：起一套正式服务端，并开一个本机控制口。用法：serve.py <工作目录> <端口> <控制端口> [--bare 不填后台配置] [--nobill 不开积分扣费]"""
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from money import *
w, port, ctl = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]); bare = "--bare" in sys.argv
rig = Rig(w, port=port, ctl=ctl, keep=f"{w}/run-{port}/frames", billing="--nobill" not in sys.argv).start(); rig.prompt, rig.prices, rig.bps = {}, {}, {}
if bare:
    rig.admin = rig.login("sd06root", "Root#Pass2026")
    for n in ("alice", "bob"):
        u = rig.call("POST", "/api/v1/admin/users/create", rig.admin, {"username": n, "password": "User#Pass2026", "displayName": n, "role": "user"}, headers=REASON)["user"]
        rig.users[n] = {"id": u["id"], "token": rig.login(n, "User#Pass2026")}
        rig.call("POST", "/api/v1/admin/membership/grant", rig.admin, {"userId": u["id"], "points": 1000, "note": "sd06"}, headers=REASON)
else: rig.setup(["alice", "bob"])
begin = {k: rig.cfg(k)["balanceMicros"] for k in rig.users}
def note():
    c = rig.call("GET", "/api/v1/cut/admin/sound/config", rig.admin)
    if c["baseMicros"] is not None: rig.prices[c["version"]] = {"base": c["baseMicros"], "split": c["splitMicros"] or 0, **{k: v["micros"] or 0 for k, v in c["kinds"].items()}}
    return c
note()
def do(op, a):
    global begin
    if op == "kill": rig.kill(); return {}
    if op == "start": rig.start(); return {}
    if op == "config": rig.config(**a); return note()
    if op == "admin": return note()
    if op == "base": return json.loads(rig.ctl_("/base", a))
    if op == "balance":
        d = a["micros"] - rig.cfg(a["user"])["balanceMicros"]; begin[a["user"]] += d
        if d: rig.call("POST", WALLET, rig.admin, {"requestId": "w" + uuid.uuid4().hex[:12], "userId": rig.users[a["user"]]["id"], "kind": "adjustment", "micros": d, "note": "sd06"}, headers=REASON)
        return {}
    if op == "settle":
        note(); bad = settle(rig, begin, "界面走查"); return {"bad": bad, "jobs": len(rig.books()["jobs"])}
    if op == "jobs": return [{k: j.get(k) for k in ("jobId", "requestId", "Phase", "Outcome", "kinds", "action", "durationUs", "reservedMicros", "chargedMicros", "Review")} for j in rig.books()["jobs"].values()]
    if op == "vendor": return rig.books()["vendor"]
    raise KeyError(op)
class H(BaseHTTPRequestHandler):
    def log_message(s, *a): pass
    def do_POST(s):
        a = json.loads(s.rfile.read(int(s.headers.get("Content-Length", 0))) or b"{}")
        try: code, v = 200, do(s.path[1:], a)
        except Exception as e: code, v = 500, {"error": repr(e)}
        b = json.dumps(v, ensure_ascii=False, default=str).encode(); s.send_response(code); s.send_header("Content-Length", str(len(b))); s.end_headers(); s.wfile.write(b)
srv = ThreadingHTTPServer(("127.0.0.1", 0), H)
print("SERVE " + json.dumps({"ctl": f"http://127.0.0.1:{srv.server_port}", "url": rig.url, "port": port, "admin": rig.admin, "users": rig.users, "dir": rig.dir, "fake": FAKE}), flush=True)
threading.Thread(target=lambda: (sys.stdin.read(), rig.stop(), os._exit(0)), daemon=True).start()
srv.serve_forever()
