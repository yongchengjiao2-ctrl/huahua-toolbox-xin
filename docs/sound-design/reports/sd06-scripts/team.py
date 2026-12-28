"""小组积分、没开积分扣费、同时下单抢余额。用法：python3 team.py <工作目录>"""
import threading
from common import *
from money import WALLET
def refuse(code, f, what):
    try: r = f(); return ok(False, what, "没有被拒绝 " + str(r)[:200])
    except Refused as e: return ok(e.code in code.split("|"), what, e.code)
w = sys.argv[1]; V = video(w, 4.0); US = 4_000_000; n = 0
def order(rig, u, ks, mark="", q=None):
    global n; n += 1; q = q or rig.quote(u, "design", ks, US); return q, rig.wait(u, rig.submit(u, q["quoteId"], f"t{n}", f"[[id=t{n} d=60 {mark}]]", V)["jobId"])
rig = Rig(w).start()
try:
    rig.setup(["lead", "bob"]); post = lambda p, b, tok: rig.call("POST", p, tok, b, headers=REASON); L, B = rig.users["lead"], rig.users["bob"]
    team = post("/api/v1/admin/teams/create", {"name": "一组", "leaderUserId": L["id"], "adminGrantPoints": 500, "discountBps": 8000}, rig.admin)["team"]; tid = team.get("id") or team["teamId"]
    post("/api/v1/teams/members/add", {"teamId": tid, "memberUserId": B["id"], "memberUsername": "bob"}, L["token"])
    pref = lambda p: post("/api/v1/teams/billing-preference", {"teamId": tid, "activeTeamId": tid, "preference": p, "billingPreference": p}, B["token"])
    def st():
        m = rig.books()["members"]; t = m["teams"][tid]; x = t["members"][B["id"]] if B["id"] in t["members"] else {}; u = m["users"][B["id"]]
        return {"pool": sum(l["remainingMicros"] for l in t["lots"]), "hold": t.get("poolReservedMicros", 0), "used": x.get("totalUsedMicros", 0), "mhold": x.get("totalReservedMicros", 0), "own": u.get("subAvailableMicros", 0) + u.get("topupAvailableMicros", 0), "ownhold": u.get("reservedMicros", 0)}
    pref("team_first"); a = st(); total = sum(x for _, x in lines_of(PRICES, "design", KINDS, US)); base = lines_of(PRICES, "design", KINDS, US)[0][1]
    for mark, ks, st_, full in (("", KINDS, "ready", None), ("s=reject", KINDS, "partial", base), ("g=cut", KINDS, "failed", 0), ("q=voice", ["fx", "voice"], "ready", "novoice")):
        L0 = lines_of(PRICES, "design", ks, US); tot = sum(x for _, x in L0); held = tot * 8000 // 10000; got = tot if full is None else full if isinstance(full, int) else sum(x for i, x in L0 if i != "voice"); due = ceil_div(held * got, tot)
        q, j = order(rig, "bob", ks, mark); b = st()
        ok(j["status"] == st_ and q["payableMicros"] == j["reservedMicros"] == held and j["chargedMicros"] == due and a["pool"] - b["pool"] == due and b["used"] - a["used"] == due and b["own"] == a["own"] and b["hold"] == b["mhold"] == b["ownhold"] == 0, f"小组付 · {st_}{' 一类静音' if 'q=' in mark else ''}：小组池、个人用量都只动实扣 {due}，个人积分不动", "" if a["pool"] - b["pool"] == due else str((q, j, a, b))); a = b
    o = [x for x in rig.orders() if x["username"] == "bob"]; ok(len(o) == 4 and sum(x["chargedMicros"] for x in o) == 500_000_000 - a["pool"], "后台订单合计等于小组池少掉的数")
    q = rig.quote("bob", "design", ["fx"], US); pref("personal_only"); refuse("price_changed", lambda: rig.submit("bob", q["quoteId"], "tx1", "", V), "报价后换成个人付：拒绝，要重新确认")
    q, j = order(rig, "bob", ["fx"]); b = st(); ok(q["payableMicros"] == q["totalMicros"] and a["own"] - b["own"] == j["chargedMicros"] == q["payableMicros"] and b["pool"] == a["pool"], "只用个人：按原价扣个人，小组池不动"); a = b
    pref("team_first"); post("/api/v1/teams/members/quota", {"teamId": tid, "userId": B["id"], "memberUserId": B["id"], "totalLimitPoints": 1, "dailyLimitPoints": 1, "monthlyLimitPoints": 1}, L["token"]); q, j = order(rig, "bob", KINDS); b = st()
    ok(q["payableMicros"] == total and a["own"] - b["own"] == total and b["pool"] == a["pool"], "小组限额不够、小组优先：报价就写明按个人原价，扣个人", str((q["payableMicros"], total, a, b)) if q["payableMicros"] != total else ""); a = b
    pref("team_only"); q = rig.quote("bob", "design", KINDS, US); refuse("insufficient", lambda: rig.submit("bob", q["quoteId"], "tx2", "", V), "只用小组、限额不够：拒绝，不改扣个人"); ok(st() == a, "两边都没动")
    # 生成途中被移出小组
    post("/api/v1/teams/members/quota", {"teamId": tid, "userId": B["id"], "memberUserId": B["id"], "totalLimitPoints": 0, "dailyLimitPoints": 0, "monthlyLimitPoints": 0}, L["token"]); q = rig.quote("bob", "design", KINDS, US); j = rig.submit("bob", q["quoteId"], "tx3", "[[id=tx3 d=1500 s=reject]]", V); post("/api/v1/teams/members/remove", {"teamId": tid, "userId": B["id"], "memberUserId": B["id"], "targetUserId": B["id"]}, L["token"])
    j = rig.wait("bob", j["jobId"]); b = st(); ok(j["status"] == "partial" and a["pool"] - b["pool"] == j["chargedMicros"] and b["own"] == a["own"] and b["hold"] == 0, "生成途中被移出小组：仍由小组付，只收基础价，多冻的退回小组")
    # 抢余额：只够一单，同时下 6 单
    u = "lead"; post("/api/v1/teams/billing-preference", {"teamId": tid, "activeTeamId": tid, "preference": "personal_only", "billingPreference": "personal_only"}, L["token"]); qs = [rig.quote(u, "design", ["fx"], US) for _ in range(6)]; d = qs[0]["payableMicros"] - rig.cfg(u)["balanceMicros"]; post(WALLET, {"requestId": "w" + uuid.uuid4().hex[:12], "userId": L["id"], "kind": "adjustment", "micros": d, "note": "x"}, rig.admin); got = []
    def one(i):
        try: got.append(rig.wait(u, rig.submit(u, qs[i]["quoteId"], f"race{i}", f"[[id=race{i} d=200]]", V)["jobId"])["status"])
        except Refused as e: got.append(e.code)
    t = [threading.Thread(target=one, args=(i,)) for i in range(6)]; [x.start() for x in t]; [x.join() for x in t]
    ok(sorted(got) == ["insufficient"] * 5 + ["ready"] and rig.cfg(u)["balanceMicros"] == 0, "余额只够一单时同时下 6 单：成一单，其余写积分不足，余额正好是 0", str(got))
finally: rig.stop()
rig = Rig(w, billing=False).start()
try:
    rig.setup(["alice"], mode="test"); b0 = rig.cfg("alice")["balanceMicros"]; n = 100; c = rig.call("GET", "/api/v1/cut/admin/sound/config", rig.admin)
    ok(any("不会扣积分" in x for x in c["warnings"]) and any(m["code"] == "billing" for m in c["missing"]), "没开积分扣费：后台写明现在不会扣积分，成本照出")
    try: r = rig.config(mode="live"); ok(False, "没开积分扣费切正式运营：应该拒绝", r["mode"])
    except Refused as e: ok(e.status in (400, 409), "没开积分扣费不能切正式运营", e.body[:120])
    q, j = order(rig, "alice", KINDS); ok(j["status"] == "ready" and q["payableMicros"] == j["chargedMicros"] == 0 and rig.cfg("alice")["balanceMicros"] == b0, "管理员测试能用，扣 0，余额不动")
    a = rig.orders()[0]; ok(a["costYuanE6"] > 0 and a["chargedMicros"] == 0, "后台订单照样记接口成本")
finally: rig.stop()
print("全部通过" if not fails else f"{len(fails)} 项没过"); sys.exit(bool(fails))
