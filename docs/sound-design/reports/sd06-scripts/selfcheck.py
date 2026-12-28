"""对账脚本自己可不可靠：把读到的账逐处改动 1 微积分，每一处都必须被发现。用法：python3 selfcheck.py <工作目录>"""
import contextlib, copy, io
from money import *
w = sys.argv[1]; rig, start = boot(w, ["alice", "bob"])
try:
    v = video(w, 4.0)
    for i, m in enumerate(("", "s=reject", "g=reject")):
        for u in rig.users: r = f"s{i}{u}"; rig.prompt[r] = f"[[id={r} d=30 {m}]]"; rig.wait(u, rig.submit(u, rig.quote(u, "design", KINDS, 4_000_000)["quoteId"], r, rig.prompt[r], v)["jobId"])
    real = rig.books; clean = real(); run = lambda: settle(rig, start, "x")
    with contextlib.redirect_stdout(io.StringIO()): base = run()
    fails.clear(); ok(not base, "没动过的账：不误报")
    oid = next(i for i, j in clean["jobs"].items() if j["Outcome"] == "ready"); res = next(k for k, r in clean["members"]["reservations"].items() if r["idempotencyKey"].endswith(oid)); uid = clean["jobs"][oid]["Order"]["UserID"]
    def bump(d, k): d[k] = d.get(k, 0) + 1
    def line(b): x = json.loads(b["quotes"][oid]["lines"]); x[2]["micros"] += 1; b["quotes"][oid]["lines"] = json.dumps(x)
    def led(b): bump(next(l for l in b["members"]["ledgers"] if l.get("referenceId") == res and l["type"] == "settle"), "deltaMicros")
    for what, f in {"报价明细": line, "冻结（账本）": lambda b: bump(b["ledger"][oid], "reserved"), "实扣（订单库）": lambda b: bump(b["jobs"][oid], "chargedMicros"), "实扣（会员）": lambda b: bump(b["members"]["reservations"][res], "settledMicros"),
                    "退回": lambda b: bump(b["members"]["reservations"][res], "refundedMicros"), "余额": lambda b: bump(b["members"]["users"][uid], "topupAvailableMicros"), "用户账本": led, "多一次生成": lambda b: b["vendor"].append(dict(next(x for x in b["vendor"] if x["kind"] == "generate")))}.items():
        b = copy.deepcopy(clean); f(b); rig.books = lambda b=b: b
        with contextlib.redirect_stdout(io.StringIO()): bad = run()
        fails[:] = [x for x in fails if not x.startswith("x：")]; ok(bool(bad), f"{what}差 1：发现得了")
finally: rig.stop()
print("全部通过" if not fails else f"{len(fails)} 项没过"); sys.exit(bool(fails))
