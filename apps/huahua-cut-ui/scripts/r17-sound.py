import os,sys,re
from playwright.sync_api import sync_playwright,expect
with sync_playwright() as pw:
 b=pw.chromium.launch()
 p=b.new_page()
 p.set_default_timeout(7000)
 url=sys.argv[1]
 managed=sys.argv[2]=="published"
 p.route("**/*",lambda r:r.continue_() if r.request.url.startswith(url+"/") else r.abort())
 # The old Go fixture omits the wallet field. Simulate the balance field only;
 # preserve the API's owner and exercise its unknown, zero and ready paths.
 wallet={}
 def profile(route):
  response=route.fetch()
  route.fulfill(response=response,json={**response.json(),**wallet})
 p.route(url+"/api/cut/cloud",profile)
 calls=[]
 p.on("request",lambda r:calls.append(r.url.split("?")[0]))
 p.on("pageerror",lambda x:print(x))
 p.add_init_script("sessionStorage.setItem('cut-token','fixture')")
 p.add_init_script("""
 window.audible=[]
 const connect=GainNode.prototype.connect
 GainNode.prototype.connect=function(target,...args){
   if(target===this.context.destination){
     const analyser=this.context.createAnalyser()
     connect.call(this,analyser)
     let n=0
     const samples=new Float32Array(analyser.fftSize)
     const timer=setInterval(()=>{
       analyser.getFloatTimeDomainData(samples)
       if(samples.some(v=>Math.abs(v)>.0001)){
         window.audible.push(this.gain.value)
         clearInterval(timer)
       }else if(++n>100)clearInterval(timer)
     },20)
   }
   return connect.call(this,target,...args)
 }
 """)
 p.goto(url)
 def btn(name):return p.get_by_role("button",name=name,exact=True)
 def click(name):btn(name).click()
 def src(name):p.get_by_role("radio",name=name,exact=True).click()
 def generate():
  p.locator(".sd-generate").click()
 try:
  # UI-03：来源改为 Seg（单选），默认 AI 设计；不再有「全部折叠」的初始状态
  expect(p.locator(".sound-source-bar [role=radio]")).to_have_count(3)
  expect(p.locator(".sound-source-bar [role=radio][aria-checked=true]")).to_have_text("AI 设计")
  src("AI 设计")
  expect(p.get_by_text("获取报价")).to_have_count(0)
  expect(p.get_by_label("当前工程预算")).to_have_count(0)
  click("选中片段");click("画面预览")
  p.wait_for_function("""blue=>{
    const c=document.querySelector("canvas")
    if(!c||!c.width)return false
    const px=c.getContext("2d").getImageData(c.width/2,c.height/2,1,1).data
    return px[blue?2:0]>145 && px[blue?0:2]<96
  }""",arg=managed)
  click("画面预览")
  click("入出点")
  p.get_by_label("入点（秒）").fill("1")
  p.get_by_label("出点（秒）").fill("5")
  click("全片");click("入出点")
  p.get_by_label("声音要求").fill("街角脚步")

  for name in ["特殊音效","人声","背景音乐"]:click(name)
  cost="5" if managed else "2"
  expect(p.locator(".hh-costbar__est")).to_have_text("预计消耗 "+cost+" 积分")
  expect(p.locator(".hh-costbar__bal")).to_have_text("余额 读取中")
  expect(p.locator(".sd-generate")).to_be_disabled()
  wallet["balance"]=0
  p.reload()
  src("AI 设计")
  expect(p.locator(".hh-costbar__bal")).to_have_text("余额 0")
  expect(p.locator(".sd-generate")).to_be_disabled()
  wallet["balance"]=20 if managed else 8
  p.reload()
  src("AI 设计")
  click("入出点")
  p.get_by_label("入点（秒）").fill("1")
  p.get_by_label("出点（秒）").fill("5")
  for name in ["特殊音效","人声","背景音乐"]:click(name)
  expect(p.locator(".sd-generate")).to_be_enabled()
  if os.getenv("R17_SOUND_SCREEN") and managed:
   p.locator("main").screenshot(path=os.environ["R17_SOUND_SCREEN"])
  p.get_by_label("声音要求").fill("脚步")
  assert not any(u.endswith(("/sfx/design/quote","/sfx/jobs")) for u in calls)
  generate()
  expect(btn("试听")).to_have_count(5,timeout=50000)
  btn("试听").first.click()
  p.wait_for_function("window.audible.length===1")
  btn("静音").first.click()
  p.get_by_label("音量").nth(1).fill("0.4")
  click("混合试听")
  expect(btn("停止")).to_be_visible()
  p.wait_for_function("window.audible.length===5&&window.audible.some(x=>Math.abs(x-.4)<.001)")
  click("停止")
  click("落轨或替换")
  expect(p.locator(".sd-track").filter(has_text="已落轨")).to_have_count(5)
  click("撤销本次操作")
  expect(p.locator(".sd-track").filter(has_text="已落轨")).to_have_count(0)
  btn("重新生成").first.click()
  expect(p.locator(".hh-costbar__est")).to_have_text("预计消耗 1 积分" if managed else "预计消耗 0.4 积分")
  generate()
  expect(p.locator(".hh-costbar__bal")).to_have_text(re.compile(r"余额 \d+"))
  expect(p.get_by_text("排队或生成中",exact=False)).to_have_count(0,timeout=16000)
  expect(p.locator(".sd-generate")).to_be_enabled(timeout=18000)
  btn("删除").first.click()
  expect(btn("试听")).to_have_count(4)
  for mode in ["独立音乐","独立音效"]:
   click(mode);p.get_by_label("声音要求").fill("合成鼓点")
   p.get_by_label("秒数").fill("2");p.get_by_label("数量").fill("2")
   generate()
   expect(btn("试听")).to_have_count(2,timeout=24000)
  expect(p.locator(".sd-track").filter(has_text="音效 ")).to_have_count(2,timeout=24000)
  expect(p.locator(".sd-track").filter(has_text="已导入")).to_have_count(2,timeout=24000) # 都导入完再落轨
  click("落轨或替换")
  expect(p.locator(".sd-track").filter(has_text="已落轨")).to_have_count(2)
  btn("替换").first.click()
  expect(btn("撤销本次操作")).to_be_visible()
  p.reload()
  src("AI 设计")
  expect(btn("试听")).to_have_count(2)
  btn("试听").first.click()
  assert not any("music" in u or "library" in u for u in calls)
  assert sum(u.endswith("/sfx/jobs") for u in calls)==10
  if managed:
   from pathlib import Path
   def snap(name,width=300):
    main=p.locator("main")
    main.evaluate("(e,width)=>{e.style.width=width+'px';e.style.height='auto';e.style.maxHeight='none';e.scrollTop=0}",width)
    p.wait_for_timeout(120)
    assert p.locator(".sound-source-bar [role=radio]").evaluate_all("els=>els.length===3&&els.every(e=>e.offsetWidth>40&&e.offsetHeight>20)"),name
    assert main.evaluate("e=>e.scrollWidth<=e.clientWidth"),name
    wide=p.locator(".sound-source-bar,.sd-plan,.sd-grid,.sd-checkout,.sd-generate,.sd-row,.hh-seg").evaluate_all("els=>els.filter(e=>e.scrollWidth>e.clientWidth+1).map(e=>e.className+' '+e.scrollWidth+'>'+e.clientWidth)")
    assert not wide,(name,wide)
    if os.getenv("R17_SOUND_SCREEN"):
     main.screenshot(path=str(Path(os.environ["R17_SOUND_SCREEN"]).with_name("06-"+name+".png")))
   # Test pricing, lock and stale quotes separately from the real 10-job path above.
   state={"locked":False}
   def plans(route):
    payload=route.fetch().json()
    c=payload["catalog"]
    c["billingLocked"]=state["locked"]
    proto=next(item for item in c["release"]["plans"] if item["featureId"]=="cut.sfx.video")
    c["release"]["plans"]=[item for item in c["release"]["plans"] if item["featureId"]!="cut.sfx.video"]
    c["release"]["plans"].append(dict(proto,hash="0"*64,category="",planName="旧通用",planId="generic"))
    labels=["拟音","环境声","特殊音效","人声","背景音乐"]
    for i,name in enumerate(["标准","自然","电影","清澈","深沉"],1):
     c["release"]["plans"].append(dict(proto,hash=str(i)*64,category=labels[i-1],planName=name,planId="sample"+str(i),
       pricing=dict(unit="second",secondMicros=i*100000,basis="output",points=0,rounding="exact")))
    route.fulfill(json=payload)
   p.route(url+"/fixture",plans)
   p.route(url+"/api/cut/music**",lambda r:r.fulfill(json={"items":[],"total":0,"count":0,"path":""}))
   p.reload()
   expect(p.locator(".sound-source-bar [role=radio]")).to_have_count(3)
   snap("sources")
   src("本机库")
   expect(p.locator(".sound-folder")).to_be_visible()
   snap("local",246)
   src("AI 设计")
   snap("closed",246)
   src("洛雪")
   expect(p.locator(".sound-folder")).to_have_count(0)
   snap("lx",246)
   assert p.locator(".music-search").evaluate("e=>e.querySelector('input').getBoundingClientRect().bottom<=e.getBoundingClientRect().bottom+1")
   src("AI 设计")
   click("入出点")
   p.get_by_label("入点（秒）").fill("1")
   p.get_by_label("出点（秒）").fill("5")
   for name in ["特殊音效","人声","背景音乐"]:click(name)
   for i,name in enumerate(["拟音","环境声","特殊音效","人声","背景音乐"],1):
    select=p.get_by_label(name+"方案")
    expect(select).to_have_value(str(i)*64)
    assert set(select.locator("option").evaluate_all("os=>os.map(o=>o.value)"))=={str(i)*64,"0"*64}
    select.select_option("0"*64)
    expect(select).to_have_value("0"*64)
    select.select_option(str(i)*64)
   expect(p.locator(".hh-costbar__est")).to_have_text("预计消耗 6 积分")
   snap("five",300)
   snap("narrow",232)
   checked=[]
   def reprice(route):
    d=route.request.post_data_json
    checked.append(d["serviceId"])
    n=int(d["serviceId"][0])
    assert len(d["categories"])==1
    # Identical total, two category prices exchanged: must still block.
    cost={1:2,2:1}.get(n,n)*400000
    quote=dict(quoteId="test-"+str(n),maxMicros=cost,expiresAt=4102444800)
    value=dict(projectId=d["projectId"],rev=d["rev"],designVersion=d["version"],tracks=1,startUs=d["startUs"],durationUs=d["durationUs"],serviceId=d["serviceId"],mode="video",quoteId=quote["quoteId"])
    route.fulfill(json=dict(maxMicros=cost,estimatedMicros=cost,lines=[dict(label=d["categories"][0],input=value,quote=quote)]))
   p.route(url+"/api/cut/sfx/design/quote",reprice)
   generate()
   expect(p.get_by_text("价格已变动",exact=False)).to_be_visible()
   assert set(checked)=={str(i)*64 for i in range(1,6)}
   assert sum(u.endswith("/sfx/jobs") for u in calls)==10
   snap("changed")
   expect(btn("视频配声")).to_have_attribute("data-cut-entry","left.sfx.video")
   click("独立音效")
   expect(btn("独立音效")).to_have_attribute("data-cut-entry","left.sfx.text")
   snap("effects")
   click("独立音乐")
   expect(btn("独立音乐")).to_have_attribute("data-cut-entry","left.sfx.music")
   snap("music")
   state["locked"]=True
   p.reload()
   src("AI 设计")
   expect(p.get_by_text("站长还没有开放收费功能",exact=False)).to_be_visible()
   expect(p.locator(".sd-generate")).to_be_disabled()
   snap("locked")
   assert len(checked)==5
 finally:
  print(p.inner_text("body")[:600]);b.close()
