"""逐单对账。用法：python3 money.py <工作目录> matrix|chaos [秒数]
matrix：各种类别、时长、结局、折扣逐单走一遍。chaos：多账号并发下单，同时随机强杀服务端、改价、开关，最后一起对账。
对账直接读 billing.db、sound.sqlite（自己解密）、会员账本文件和接口，一差就报。"""
import random, threading
from common import *

def settle(rig, start, label):
    """六处一起对。start：每个账号开始时的余额。"""
    b = rig.books(); m = b["members"]; res = {r["idempotencyKey"]: r for r in m["reservations"].values() if r.get("idempotencyKey")}
    admin = {o["jobId"]: o for o in rig.orders()}
    n = 0; bad = []
    def eq(oid, what, *v):
        if len(set(v)) != 1: bad.append((oid, what, v))
    report, rows = rig.report()
    led = {}
    for l in m["ledgers"]: led.setdefault(l.get("referenceId") or l.get("refId") or l.get("reservationId") or "", []).append(l)
    names = {u["id"]: k for k, u in rig.users.items()}; total = dict.fromkeys(rig.users, 0); held = 0
    receipts = {k: {json.loads(x)["receiptId"] if isinstance(x, str) else x["receiptId"]: x for x in items(rig, k)} for k in rig.users}
    states = {k: rig.call("GET", "/api/v1/membership/state?history=1&userId=" + u["id"], u["token"]) for k, u in rig.users.items()}
    for oid, j in b["jobs"].items():
        n += 1
        o, q, l, a = j["Order"], b["quotes"].get(oid), b["ledger"].get(oid), admin.get(oid)
        who = names[o["UserID"]]; api = rig.job(who, oid)
        if not a or not q: bad.append((oid, "后台订单或报价缺失", (bool(a), bool(q)))); continue
        ql = json.loads(q["lines"]); prices = rig.prices[q["version"]]
        want = [{"id": i, "micros": x} for i, x in lines_of(prices, o["Action"], o["Kinds"], o["DurationUs"])]
        for what, v in (("报价库", ql), ("订单库", o["Lines"]), ("用户接口", api["lines"]), ("后台订单", a["lines"])):
            if v != want: bad.append((oid, "明细不对：" + what, (v, want)))
        tot = sum(x["micros"] for x in want); eq(oid, "总价", tot, q["total"], o["TotalMicros"])
        if j["Phase"] != "done": bad.append((oid, "没有做完", j["Phase"])); continue
        st = j["Outcome"]; eq(oid, "状态", st, api["status"], a["status"])
        r = res.get("cutgw_sfx_" + oid)
        if not r and tot:                     # 没冻结成：必须失败、三处都是 0
            eq(oid, "没冻结", 0, j["reservedMicros"], j["chargedMicros"], a["reservedMicros"], a["chargedMicros"]); eq(oid, "没冻结的状态", "failed", st); continue
        if not r: r = {"reservedMicros": 0, "settledMicros": 0, "refundedMicros": 0, "status": "settled" if st != "failed" else "refunded", "id": "free_" + oid, "allocations": []}
        bps = rig.bps.get(who, 10000)
        requoted = l and l["state"] == "refunded" and j["reservedMicros"] != tot * bps // 10000
        if not requoted: eq(oid, "冻结", tot * bps // 10000, q["payable"], j["reservedMicros"], l["reserved"], r["reservedMicros"], api["reservedMicros"], a["reservedMicros"])
        empty = j.get("empty") or []
        got = 0 if st == "failed" else sum(x["micros"] for x in want if x["id"] == "base" or st == "ready" and x["id"] not in empty)
        due = ceil_div(r["reservedMicros"] * got, tot) if tot else 0
        eq(oid, "实扣", due, j["chargedMicros"], l["charged"], r.get("settledMicros", 0), api["chargedMicros"], a["chargedMicros"])
        eq(oid, "退回", r["reservedMicros"] - due, r.get("refundedMicros", 0))
        eq(oid, "计费状态", "refunded" if st == "failed" else "settled", l["state"], r["status"])
        ent = led.get(r["id"], []); mine = [x for x in states[who]["ledgers"] if x["id"] in {e["id"] for e in ent}]
        if tot and r["reservedMicros"]:
            eq(oid, "用户账本条数", 2, len(ent), len(mine)); eq(oid, "用户账本合计", -due, *[sum(delta(x) for x in v) for v in (ent, mine)])
            rr = [x for x in rows if x.get("Reservation") == r["id"]]
            eq(oid, "后台账本实扣", due, sum(x.get("Charged", 0) for x in rr)); eq(oid, "后台账本退回", r["reservedMicros"] - due, sum(x.get("ReleasedMicros", 0) for x in rr))
            for x in rr: eq(oid, "后台账本功能", "cut.sound." + o["Action"], x["Feature"])
        rc = receipts[who].get("sound:" + oid)
        if not rc: bad.append((oid, "剪辑积分明细里没有", ()))
        else: eq(oid, "积分明细实扣", due, rc["micros"]); eq(oid, "积分明细冻结", r["reservedMicros"], rc["reservedMicros"])
        total[who] += due
        # 没有重复提交：生成最多一次；拆分最多两次，且只有第一次被明确拒绝时才有第二次
        mark = re.search(r"\bid=(\S+?)[\s\]]", rig.prompt.get(j["requestId"], "")); vid = mark and mark[1]
        if vid:
            v = [x for x in b["vendor"] if x.get("id") == vid]; g = [x for x in v if x["kind"] == "generate"]; sp = [x for x in v if x["kind"] == "split"]
            if len(g) > (o["Action"] == "design") or len(sp) > 2 or len(sp) == 2 and sp[0]["how"] not in ("reject", "echo"): bad.append((oid, "重复提交供应商", (len(g), [x["how"] for x in sp])))
            if st != "failed" and o["Action"] == "design" and len(g) != 1: bad.append((oid, "成功却没有调用供应商", len(g)))
            unsure = any(x["how"] in ("uncertain", "cut", "silent") for x in g + sp) or any(x["kind"].endswith("-gone") for x in v)
            if unsure and not a["needsReview"]: bad.append((oid, "不确定却没标待核对", [x["how"] for x in v if "how" in x]))
    if len(admin) != len(b["jobs"]): bad.append(("", "后台订单数", (len(admin), len(b["jobs"]))))
    for k, u in rig.users.items():
        file = m["users"][u["id"]]; avail = file.get("subAvailableMicros", 0) + file.get("topupAvailableMicros", 0)
        eq(k, "余额", start[k] - total[k], rig.cfg(k)["balanceMicros"], avail); eq(k, "还冻结着", 0, file.get("reservedMicros", 0))
    us = rig.call("GET", "/api/v1/cut/admin/sound/usage?days=7", rig.admin)
    eq("", "用量实扣", sum(total.values()), us["chargedMicros"]); eq("", "用量单数", n, us["orders"])
    ok(not bad, f"{label}：{n} 单，明细、冻结、实扣、退回、余额、用户账本、后台订单全部一致；实扣合计 {sum(total.values())} 微积分", "" if not bad else f"{len(bad)} 处不符")
    for x in bad[:25]: print("     ", x)
    c = {}
    for j in b["jobs"].values(): k = f'{j["Outcome"]}{"/待核对" if j["Review"] else ""}'; c[k] = c.get(k, 0) + 1
    print("      结局：", c)
    return bad
def items(rig, k):
    return rig.call("GET", "/api/v1/cut/v1/receipts", rig.users[k]["token"])["items"]
def delta(x): return sum(x.get(k, 0) for k in ("microsDelta", "deltaMicros", "amountMicros", "changeMicros"))

def member(rig, name, tier="pro_monthly"):
    """把一个账号改成会员：停服后改测试数据文件。"""
    rig.kill(signal.SIGTERM); p = next(os.path.join(r, "membership_ledger_v6.json") for r, _, f in os.walk(rig.dir + "/data") if "membership_ledger_v6.json" in f)
    d = json.load(open(p)); u = d["users"][rig.users[name]["id"]]; end = (datetime.now(timezone.utc) + timedelta(days=30)).isoformat().replace("+00:00", "Z")
    u.update(currentTier=tier, paidTier=tier, tierExpiresAt=end, paidTierExpiresAt=end); json.dump(d, open(p, "w")); rig.start()

def boot(work, names):
    rig = Rig(work, port=int(os.environ.get("PORT", 18661)), ctl=int(os.environ.get("CTL", 18670))).start(); rig.setup(names); rig.prompt = {}; rig.bps = {}
    member(rig, names[1])
    if len(names) > 2: member(rig, names[2], "studio_flagship")
    for n in names: rig.bps[n] = rig.cfg(n)["discountPpm"] // 100
    ok(rig.bps[names[1]] == 9000, f"会员折扣生效 {rig.bps}"); rig.prices = {rig.cfg(names[0])["version"]: PRICES}
    return rig, {k: rig.cfg(k)["balanceMicros"] for k in rig.users}

def matrix(work):
    rig, start = boot(work, ["alice", "bob", "carol"]); rnd = random.Random(6); todo = []
    cases = [("design", ks, us, g, s, q) for (ks, us, g, s, q) in [
        (KINDS, 9_960_000, "ok", "ok", ""), (KINDS, 4_000_000, "ok", "once", ""), (["music"], 5_240_000, "ok", "ok", ""), (["foley"], 4_000_000, "ok", "ok", ""), (["voice"], 5_240_000, "silent", "ok", ""),
        (["fx", "voice"], 9_960_000, "ok", "ok", "voice"), (KINDS, 9_960_000, "ok", "ok", "foley,voice,ambience"), (["fx", "foley"], 4_000_000, "ok", "ok", "all"), (["fx", "music"], 5_240_000, "ok", "reject", ""),
        (KINDS, 9_960_000, "ok", "uncertain", ""), (["music", "ambience"], 4_000_000, "ok", "cut", ""), (["fx", "ambience"], 4_000_000, "ok", "echo", ""), (KINDS, 5_240_000, "reject", "ok", ""), (KINDS, 5_240_000, "uncertain", "ok", ""), (["fx"], 4_000_000, "cut", "ok", ""), (["fx", "music"], 4_000_000, "echo", "ok", ""), (KINDS, 60_000_000, "ok", "ok", "")]]
    cases += [("split", ks, us, "", s, q) for (ks, us, s, q) in [(KINDS, 2_000_000, "ok", ""), (["music"], 3_330_000, "ok", ""), (["fx", "music", "voice"], 9_960_000, "ok", "voice"), (["voice", "ambience"], 2_000_000, "ok", "all"), (["music", "voice"], 3_330_000, "reject", ""), (["music", "voice"], 2_000_000, "once", ""), (["foley"], 2_000_000, "uncertain", ""), (["fx", "foley"], 3_330_000, "cut", "")]]
    got = {}
    def one(i, u, c):
        a, ks, us, g, s, q = c; rid = f"m{i}-{u}"; p = f"雨夜脚步 [[id={rid} g={g or 'ok'} s={s} q={q} d=60]]"
        if a == "design": media = video(work, us / 1e6)
        else: media = wave(work, us / 1e6, 1000 + i * 3 + list(rig.users).index(u)); rig.ctl_("/fault", {"sha": hashlib.sha256(media).hexdigest(), "id": rid, "s": s, "q": q, "d": 60})
        rig.prompt[rid] = p; before = None
        qt = rig.quote(u, a, ks, us); j = rig.submit(u, qt["quoteId"], rid, p if a == "design" else "", media)
        assert rig.submit(u, qt["quoteId"], rid, p if a == "design" else "", media)["jobId"] == j["jobId"], "同一请求重发成了另一单"
        got[rid] = (c, rig.wait(u, j["jobId"], 90))
    def lane(u):
        for i, c in enumerate(cases):
            try: one(i, u, c)
            except Exception as e: ok(False, f"{u} 第 {i} 种 {c}", repr(e))
    for us in {c[2] for c in cases if c[0] == "design"}: video(work, us / 1e6)
    t = [threading.Thread(target=lane, args=(u,)) for u in rig.users]; [x.start() for x in t]; [x.join() for x in t]
    wrong = []
    for rid, ((a, ks, us, g, s, q), j) in got.items():
        want = "ready"
        quiet = set(ks) if q == "all" else set(filter(None, q.split(",")))
        if g and g != "ok": want = "failed"
        elif a == "design" and len(ks) == 1: pass
        elif s not in ("ok", "once") or quiet >= set(ks): want = "partial" if a == "design" else "failed"
        if j["status"] != want or want == "ready" and set(j.get("empty") or []) != quiet & set(ks): wrong.append((rid, want, j["status"], j.get("empty")))
    ok(not wrong and len(got) == 3 * len(cases), f"{len(got)} 单的结局都和安排的一样", str(wrong) if wrong else "")
    settle(rig, start, "各种结局")
    # 临时画面用完即删
    time.sleep(1); ok(rig.call("GET", "/objects", base=f"http://127.0.0.1:{rig.ctl}") == b"0", "存储桶里没有留下画面")
    return rig, start

def edges(rig, start):
    """余额刚好、差一；报价过期、用两次、改价、关闭；别人的任务；免费。"""
    u = "alice"; us = 4_000_000; v = video(rig.w, 4.0)
    def set_balance(x):
        d = x - rig.cfg(u)["balanceMicros"]
        if d: rig.call("POST", WALLET, rig.admin, {"requestId": "w" + uuid.uuid4().hex[:12], "userId": rig.users[u]["id"], "kind": "adjustment", "micros": d, "note": "sd06"}, headers=REASON); start[u] += d
    def refuse(code, f, what):
        try: r = f(); return ok(False, what, "没有被拒绝 " + str(r)[:200])
        except Refused as e: return ok(e.code == code, what, e.code)
    n = [0]
    def rid(): n[0] += 1; r = f"e{n[0]}"; rig.prompt[r] = f"[[id={r} d=30]]"; return r
    keep = rig.cfg(u)["balanceMicros"]
    q = rig.quote(u, "design", ["fx", "music"], us); pay = q["payableMicros"]
    set_balance(pay - 1); r = rid(); refuse("insufficient", lambda: rig.submit(u, q["quoteId"], r, rig.prompt[r], v), "余额差 1 微积分：拒绝，不冻结"); ok(rig.cfg(u)["balanceMicros"] == pay - 1, "余额没动")
    set_balance(pay); j = rig.wait(u, rig.submit(u, q["quoteId"], r, rig.prompt[r], v)["jobId"]); ok(j["chargedMicros"] == pay and rig.cfg(u)["balanceMicros"] == 0, "刚好够：同一报价接着用，扣完正好是 0")
    set_balance(keep)
    r2 = rid(); refuse("quote_used", lambda: rig.submit(u, q["quoteId"], r2, rig.prompt[r2], v), "报价用第二次：拒绝")
    q = rig.quote(u, "design", ["fx"], us); up = {**PRICES, "fx": 333_334}; rig.config(prices=up); rig.prices[rig.cfg(u)["version"]] = up
    refuse("price_changed", lambda: rig.submit(u, q["quoteId"], r2, rig.prompt[r2], v), "报价后改价（只差 1）：拒绝"); refuse("price_changed", lambda: rig.quote(u, "design", ["fx"], us, q["configVersion"]), "拿旧版本号报价：拒绝")
    q = rig.quote(u, "design", ["fx", "voice"], us); r3 = rid(); rig.prompt[r3] = f"[[id={r3} d=1500]]"; j = rig.submit(u, q["quoteId"], r3, rig.prompt[r3], v); rig.config(mode="off")
    c = rig.cfg(u); ok(c["open"] is False and all(k["micros"] is None for k in c["kinds"]) and c["baseMicros"] is None, "关闭后用户侧不开放、不给单价"); refuse("closed", lambda: rig.quote(u, "design", ["fx"], us, c["version"]), "关闭后不能报价")
    ok(rig.wait(u, j["jobId"])["status"] == "ready", "关闭前接下的单照常做完")
    rig.config(mode="test", testers=[rig.users["bob"]["id"]]); ok(rig.cfg("bob")["open"] and not rig.cfg("alice")["open"], "管理员测试：只有选中的账号能用")
    rig.config(mode="live"); rig.prices[rig.cfg(u)["version"]] = up
    refuse("not_found", lambda: rig.job("bob", j["jobId"]), "看别人的任务：404"); refuse("not_found", lambda: rig.call("GET", f"/api/v1/cut/sound/jobs/{j['jobId']}/tracks/fx", rig.users["bob"]["token"]), "下载别人的声音：404")
    refuse("not_found", lambda: rig.call("GET", f"/api/v1/cut/sound/requests/{r3}", rig.users["bob"]["token"]), "按请求号查别人的：404")
    refuse("forbidden", lambda: rig.call("GET", "/api/v1/cut/admin/sound/config", rig.users["bob"]["token"]), "普通账号进后台接口：403")
    free = {**PRICES, "base": 0, "fx": 0}; rig.config(prices=free); rig.prices[rig.cfg(u)["version"]] = free
    r4 = rid(); q = rig.quote(u, "design", ["fx"], us); b0 = rig.cfg(u)["balanceMicros"]; j = rig.wait(u, rig.submit(u, q["quoteId"], r4, rig.prompt[r4], v)["jobId"]); ok(j["status"] == "ready" and rig.cfg(u)["balanceMicros"] == b0 and q["payableMicros"] == 0, "单价都是 0：能用，不扣积分")
    # 同一请求并发 20 次
    rig.config(prices=PRICES); rig.prices[rig.cfg(u)["version"]] = PRICES; q = rig.quote(u, "design", KINDS, us); r5 = rid(); ids = []
    t = [threading.Thread(target=lambda: ids.append(rig.submit(u, q["quoteId"], r5, rig.prompt[r5], v)["jobId"])) for _ in range(20)]; [x.start() for x in t]; [x.join() for x in t]
    ok(len(ids) == 20 and len(set(ids)) == 1, "同一请求同时发 20 次：只有一单"); rig.wait(u, ids[0])
    settle(rig, start, "加上边界情况")
WALLET = "/api/v1/webmaster/wallet/changes"

def chaos(work, secs):
    rig, start = boot(work, ["alice", "bob", "carol", "dave"]); rnd = random.Random(int(os.environ.get("SEED", 7))); stop = time.time() + secs; lock = threading.Lock(); stats = {"杀": 0, "改价": 0, "放弃": 0, "单": 0}
    meds = {us: video(work, us / 1e6) for us in (4_000_000, 5_240_000, 9_960_000)}
    def client(u, seed):
        r = random.Random(seed); i = 0
        while time.time() < stop:
            i += 1; rid = f"c{seed}-{i}"; a = "design" if r.random() < .75 else "split"; ks = r.sample(KINDS, r.randint(1, 5)); us = r.choice(list(meds)) if a == "design" else r.choice([2_000_000, 3_330_000])
            g = r.choices(["ok", "reject", "uncertain", "cut"], [16, 1, 1, 1])[0]; s = r.choices(["ok", "once", "reject", "uncertain", "cut"], [14, 2, 1, 1, 1])[0]; q = ",".join(r.sample(KINDS, r.choice([0, 0, 1, 2])))
            p = f"[[id={rid} g={g} s={s} q={q} d={r.randint(20, 500)}]]"
            try:
                if a == "design": media = meds[us]
                else: media = wave(work, us / 1e6, seed * 10000 + i); rig.ctl_("/fault", {"sha": hashlib.sha256(media).hexdigest(), "id": rid, "s": s, "q": q, "d": 100})
            except Exception: continue
            rig.prompt[rid] = p; qt = jid = None
            for _ in range(200):          # 和剪辑引擎一样：没回应就先按请求号查，查不到再用同一请求号发
                try:
                    if not qt: qt = rig.quote(u, a, ks, us)
                    try: jid = rig.call("GET", "/api/v1/cut/sound/requests/" + rid, rig.users[u]["token"])["jobId"]; break
                    except Refused as e:
                        if e.status != 404: raise
                    jid = rig.submit(u, qt["quoteId"], rid, p if a == "design" else "", media)["jobId"]; break
                except Refused as e:
                    if e.code in ("price_changed", "quote_expired"): break
                    time.sleep(.1)
                except Exception: time.sleep(.1)
            with lock: stats["单" if jid else "放弃"] += 1
            for _ in range(300 if jid else 0):
                try:
                    if rig.job(u, jid)["status"] in ("ready", "partial", "failed") or time.time() > stop: break
                except Exception: pass
                time.sleep(.1)
            time.sleep(r.random() * .2)
    t = [threading.Thread(target=client, args=(u, 10 * k + n)) for k, u in enumerate(rig.users, 1) for n in range(2)]; [x.start() for x in t]
    while time.time() < stop:
        time.sleep(rnd.uniform(.3, 2.2))
        if rnd.random() < .7: rig.kill(); stats["杀"] += 1; rig.start()
        else:
            p = {k: v + rnd.randint(0, 3) for k, v in PRICES.items()}
            with lock:
                v = rig.config(prices=p)["version"]; rig.prices[v] = p; stats["改价"] += 1
    [x.join() for x in t]; end = time.time() + 40
    while time.time() < end and any(j["Phase"] != "done" for j in rig.books()["jobs"].values()): time.sleep(.3)
    print("     ", stats); settle(rig, start, f"随机强杀 {stats['杀']} 次、改价 {stats['改价']} 次")
    return rig

if __name__ == "__main__":
    w, what = sys.argv[1], sys.argv[2]
    rig = None
    try:
        if what == "matrix": rig, start = matrix(w); edges(rig, start)
        else: rig = chaos(w, float(sys.argv[3]) if len(sys.argv) > 3 else 45)
        user = b"".join(b for p, t, b in rig.seen if t != getattr(rig, "admin", None) and not p.startswith(("/fault", "/base")))
        ok(not leaks(user, ("6137000", "costYuan", "needsReview")), f"用户侧 {len(user) >> 10} KB 返回里没有密钥、模型、存储、成本", str(leaks(user, ("costYuan", "needsReview"))) if leaks(user, ("costYuan", "needsReview")) else "")
        ok(not leaks(open(rig.log, "rb").read(), ("雨夜脚步", "[[id=")), "服务端日志里没有密钥、地址、提示词", str(leaks(open(rig.log, "rb").read(), ("雨夜脚步", "[[id="))))
    finally:
        if rig: rig.stop()
        subprocess.run(["pkill", "-f", w + "/bin/vendor"])
    print("全部通过" if not fails else f"{len(fails)} 项没过"); sys.exit(bool(fails))
