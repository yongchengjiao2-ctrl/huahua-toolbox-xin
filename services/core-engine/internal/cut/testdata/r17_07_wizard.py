from pathlib import Path
import re
import sys
import time
from playwright.sync_api import sync_playwright, expect

url, pid, dest = sys.argv[1:]
assert re.fullmatch(r"http://127\.0\.0\.1:\d+", url)
with sync_playwright() as pw:
    browser = pw.chromium.launch()
    page = browser.new_page(viewport={"width": 1580, "height": 1040}, service_workers="block")
    errors, executions = [], []
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.on("request", lambda r: executions.append(r.url.split("?")[0].split("/")[-1])
            if r.method=="POST" and re.search(r"/(task-confirmations|task-run|sfx/jobs|chat)$",r.url) else None)
    page.route("**/*", lambda r: r.continue_() if r.request.url.startswith(url+"/") else r.abort())
    page.route(url+"/api/cut/music**", lambda r: r.fulfill(json={"path":"","count":0,"items":[],"total":0}))
    page.add_init_script("localStorage.setItem('cut-splash-off','1')")
    page.set_default_timeout(10000)
    page.goto(url+"/?token=fixture07")
    wizard = page.locator('[data-cut-entry="right.script"]')
    def shot(name):
        page.screenshot(path=Path(dest)/(name+".png"))
    def button(name):
        return wizard.get_by_role("button", name=name, exact=True)
    def clips():
        p = page.request.get(url+"/api/cut/projects/"+pid, headers={"X-Cut-Token":"fixture07"}, max_redirects=0).json()["project"]
        return [c for tr in p["tracks"] for c in tr["clips"] or []]
    def entry(name):
        return page.locator('[data-cut-entry="'+name+'"]')
    def fixture(state):
        r = page.request.post(url+"/fixture07/"+state,headers={"X-Cut-Token":"fixture07"},max_redirects=0)
        assert r.ok and r.json()==dict(confirmed=False,runs=0)
        assert not executions, executions
    def no_quote():
        expect(page.get_by_role("button", name=re.compile("获取.*报价|确认报价|重新报价|查看报价"))).to_have_count(0)
    def fits(element):
        # No horizontal overflow the user can see: measured on the nearest scroll container (the element itself
        # when it scrolls). UI-03's sticky CostBar deliberately bleeds into the panel padding, which inflates the
        # scrollWidth of a non-scrolling wrapper such as .music-tab without making anything scroll or clip.
        assert element.evaluate("""e=>{
            if(!(e.clientWidth>0))return false;
            let s=e;
            while(s&&s!==document.body&&getComputedStyle(s).overflowX==="visible")s=s.parentElement;
            const r=s.getBoundingClientRect();
            if(s.scrollWidth>s.clientWidth+1)return false;
            return [e,...e.querySelectorAll("*")].every(x=>{const b=x.getBoundingClientRect();
                return !b.width||(b.left>=r.left-1&&b.right<=r.right+1)});
        }"""),element.inner_text()
    # 新用户默认超过 5 积分先提醒：每次弹出都核对金额，再点「继续」
    reminded = []
    def remind(box):
        text = box.inner_text()
        cost = re.search(r"这次预计 ([\d.]+) 积分，继续吗", text)
        assert cost and float(cost[1]) > 5 and "超过了你设置的 5 积分提醒线" in text, text
        reminded.append(float(cost[1]))
        box.get_by_role("button", name="继续", exact=True).click()
    page.add_locator_handler(page.locator(".confirm-box", has_text="积分提醒线"), remind)
    def funds(value):
        # 积分已从 AI 面板顶部和头像移到顶栏积分胶囊；余额未知（"—"）时胶囊不显示数字
        if value=="—":
            expect(page.locator(".cut-points-num",has_text=re.compile(r"\d"))).to_have_count(0)
        else:
            expect(page.locator(".cut-points-num")).to_have_text(value)
    def generate(box, amount):
        if box.get_attribute("data-published-agent") is not None:
            # Since 6.9.21 the dialog shows the price on the send button itself (the .chat-ctx line is gone).
            send = box.locator(".r17-generate [data-chat-send]")
            expect(send).to_have_text(amount+"积分 · 发送")
            expect(box.locator(".r17-generate")).to_have_attribute("data-quote-ready","true")
            return send
        return box.get_by_role("button",name=re.compile(r"开始粗剪.*"+amount+r"\s*积分$"))
    def sound_price():
        quotes = []
        def quote(route):
            req = route.request.post_data_json
            quotes.append(req["serviceId"])
            assert req["serviceId"]=="soundB" and req["durationUs"]==2000000 and req["count"]==2
            lines=[]
            for q in ["q1","q2"]:
                lines.append(dict(label="独立音效",
                    input=dict(quoteId=q,serviceId="soundB",mode="text",startUs=req["startUs"],durationUs=2000000,
                               projectId=req["projectId"],rev=req["rev"],designVersion=req["version"],tracks=1),
                    quote=dict(quoteId=q,maxMicros=2000000,expiresAt=int(time.time())+120)))
            route.fulfill(json=dict(lines=lines,maxMicros=4000000,estimatedMicros=4000000))
        page.route(url+"/api/cut/sfx/design/quote",quote)
        box = page.locator(".sound-design")
        box.get_by_role("button",name="独立音效",exact=True).click()
        box.get_by_label("声音要求").fill("街角脚步")
        box.get_by_label("秒数").fill("2")
        box.get_by_label("数量").fill("2")
        pay = box.locator(".sd-generate")
        for plan,rate,total in [("soundA","0.25","1"),("soundB","0.75","3")]:
            box.get_by_label("声音服务").select_option(plan)
            expect(box.locator(".sd-plan")).to_contain_text(rate+" 积分/秒")
            expect(box.locator(".sd-checkout")).to_contain_text("余额 100")
            expect(pay).to_contain_text(total+" 积分")
            expect(box.locator(".sd-checkout")).to_contain_text("发送声音描述")
            expect(pay).to_be_enabled()
            pay.scroll_into_view_if_needed()
            no_quote()
            fits(box)
            shot("07-"+plan)
        assert not quotes
        pay.click()
        expect(box).to_contain_text("价格已变动")
        expect(pay).to_contain_text("4 积分")
        assert quotes==["soundB"]
        fixture("ready")
        shot("07-sound-reprice")
        page.set_viewport_size({"width":1366,"height":768})
        pay.scroll_into_view_if_needed()
        fits(box)
        expect(pay).to_be_in_viewport()
        shot("07-sound-compact")
        page.set_viewport_size({"width":1580,"height":1040})
    try:
        # UI-02: the dock opens on 「属性」 by default; the rough-cut wizard lives in the 「剪辑方案」 tab.
        entry("right.rough").click()
        expect(wizard).to_be_visible()
        funds("100")
        expect(entry("right.sound")).to_have_count(0)
        expect(page.locator(".r17-agent")).not_to_contain_text(re.compile("花花快剪|声音精修|成片体检|确认报价|AI 声音设计"))
        expect(wizard.locator("ol li")).to_have_count(2)
        no_quote()
        shot("01-rough")
        entry("right.chat").click()
        chat = page.locator("[data-published-agent]")
        expect(chat.locator("textarea")).to_be_editable()
        chat.locator("textarea").fill("优化对白")
        expect(generate(chat,"7")).to_be_enabled()
        expect(chat).to_contain_text("发送")
        no_quote()
        fits(chat)
        shot("02-chat")
        page.set_viewport_size({"width":1366,"height":768})
        fits(chat)
        expect(generate(chat,"7")).to_be_in_viewport()
        shot("02-chat-compact")
        page.set_viewport_size({"width":1580,"height":1040})
        fixture("zero")
        page.reload()
        funds("0")
        entry("right.chat").click()
        chat.locator("textarea").fill("优化对白")
        expect(generate(chat,"7")).to_be_disabled()
        shot("03-zero")
        fixture("unknown")
        page.reload()
        funds("—")
        entry("right.chat").click()
        chat.locator("textarea").fill("优化对白")
        send = generate(chat,"7")
        expect(send).to_be_visible()
        if send.is_enabled():
            send.click()
            # 6.9.21 maps 「暂时无法核实余额」 to this guidance text in the chat alert; nothing is sent (fixture() checks no execution).
            expect(chat.locator(".r17-generate [role=alert]")).to_have_text("请核对账号、余额和任务记录后再发送")
        shot("04-unknown")
        fixture("clear")
        page.reload()
        funds("100")
        assert not clips()
        entry("left.tab.music").click()
        music = page.locator(".music-tab")
        expect(music.locator('[data-cut-entry^="left.music."]')).to_have_count(3)
        shot("05-collapsed")
        broken = []
        print("PASS balance 100, 0, unknown / chat 7 / no automatic submit")
        for mode in ["cloud","lx","local"]:
            tab = entry("left.music."+mode)
            tab.click()
            # UI-03：来源改为 Seg（单选，不再折叠），选中项由外层 radio 的 aria-checked 表示
            expect(music.locator('[role=radio][aria-checked=true]:has([data-cut-entry="left.music.'+mode+'"])')).to_have_count(1)
            expect(music.locator('[role=radio][aria-checked=true] [data-cut-entry]')).to_have_count(1)
            fits(music)
            shot("05-"+mode)
            if mode=="cloud":
                sound_price()
            for item in ["local","lx","cloud"]:
                if not entry("left.music."+item).is_visible():
                    broken.append((mode,item))
                    shot("05-layout-error")
        fixture("ready")
        entry("left.tab.media").click()
        entry("right.rough").click()
        wizard.locator('[data-plan-id="rough07"]').click()
        wizard.locator("input[type=file]").set_input_files(dict(name="script.txt",mimeType="text/plain",buffer="双色剧本".encode()))
        expect(wizard.locator("textarea").first).to_have_value("双色剧本")
        wizard.get_by_label("剪辑建议").fill("先蓝后红")
        wizard.locator(".r17-generate button").click()
        confirm = generate(wizard,"4")
        expect(confirm).to_be_enabled()
        no_quote()
        expect(wizard).to_contain_text("发送")
        fits(wizard)
        confirm.scroll_into_view_if_needed()
        shot("320-quote")
        fixture("change")
        confirm.click()
        confirm = generate(wizard,"3")
        expect(confirm).to_be_enabled()
        fixture("ready")
        expect(wizard).to_contain_text("价格已变化")
        shot("320-reprice")
        confirm.click()
        apply = button("确认应用到时间线")
        expect(apply).to_be_visible(timeout=18000)
        assert not clips()
        shot("320-preview")
        with page.expect_response(lambda r: "/task-apply" in r.url and r.status == 200):
            apply.click()
        assert len(clips()) >= 4
        page.wait_for_timeout(650)
        shot("320-applied")
        entry("left.tab.ai").click()
        # UI-03: cloud plans sit in a 「云端方案 · N 个 · 按次计费」 disclosure below the local tools; open it first.
        cloud = page.locator("details.ai-cloud")
        cloud.locator("> summary").click()
        expect(cloud).to_have_attribute("open","")
        for plan,price in [("voiceA","0.125"),("voiceB","0.375"),("soundA","0.25"),("soundB","0.75")]:
            card=page.locator('[aria-label="已发布方案"] [data-plan-id="'+plan+'"] summary')
            expect(card).to_be_visible()
            expect(card).to_contain_text(price+" 积分/秒")
        shot("06-voices")
        for plan,rate,cap in [("voiceA","0.125","0.5"),("voiceB","0.375","1.5")]:
            voice = page.locator('[aria-label="已发布方案"] [data-plan-id="'+plan+'"]')
            with page.expect_response(lambda r: r.url.endswith("/task-quotes") and r.request.post_data_json.get("hash")==plan) as response:
                voice.locator("summary").click()
            assert response.value.ok, response.value.status
            expect(voice.locator("summary")).to_contain_text(rate+" 积分/秒")
            expect(voice).to_contain_text("发送已保存剧本")
            expect(voice).to_contain_text("按生成时长计费")
            pay = voice.get_by_role("button", name="生成 · 最多 "+cap+" 积分", exact=True)
            expect(pay).to_be_enabled()
            expect(voice.get_by_role("button",name=re.compile("报价|冻结"))).to_have_count(0)
            no_quote()
            pay.scroll_into_view_if_needed()
            expect(pay).to_be_in_viewport()
            shot("06-"+plan+"-detail")
            print("PASS TTS",plan,rate,"per second, cap",cap,"no manual quote")
            voice.locator("summary").click()

        assert not errors, errors
        assert reminded and reminded[0] == 7, reminded
        assert executions == ["task-confirmations","task-run"], executions
        print("PASS four per-second rates, sound 1 / 3 -> 4, rough 4 -> 3", executions)
        assert not broken, broken
        print("PASS 07 chat / balances / music / reprice / preview / apply",executions)
    except Exception:
        print(page.locator("body").inner_text()[:1100])
        shot("320-failure")
        raise
