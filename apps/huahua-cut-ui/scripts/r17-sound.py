import os,sys
from playwright.sync_api import sync_playwright,expect
with sync_playwright() as pw:
 b=pw.chromium.launch()
 p=b.new_page()
 p.set_default_timeout(7000)
 url=sys.argv[1]
 managed=sys.argv[2]=="published"
 p.route("**/*",lambda r:r.continue_() if r.request.url.startswith(url+"/") else r.abort())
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
 def generate():
  p.get_by_role("checkbox").check()
  click("确认生成")
 try:
  if os.getenv("R17_SOUND_SCREEN") and managed:
   p.locator("main").screenshot(path=os.environ["R17_SOUND_SCREEN"])
  click("片段");click("画面预览")
  p.wait_for_function("""blue=>{
    const c=document.querySelector("canvas")
    if(!c||!c.width)return false
    const px=c.getContext("2d").getImageData(c.width/2,c.height/2,1,1).data
    return px[blue?2:0]>145 && px[blue?0:2]<96
  }""",arg=managed)
  click("画面预览")
  click("选区")
  p.get_by_label("开始（秒）").fill("1")
  p.get_by_label("结束（秒）").fill("5")
  click("全片");click("选区")
  p.get_by_label("声音要求").fill("街角脚步")
  p.get_by_label("当前工程预算").fill("20" if managed else "8")
  for name in ["特殊音效","人声","背景音乐"]:click(name)
  click("获取报价")
  expect(p.get_by_text("预计 5 · 最多 5 积分" if managed else "预计 2 · 最多 2 积分")).to_be_visible()
  expect(btn("确认生成")).to_be_disabled()
  p.get_by_label("声音要求").fill("脚步")
  expect(btn("确认生成")).to_have_count(0)
  click("获取报价");generate()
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
  expect(p.get_by_text("预计 1 · 最多 1 积分" if managed else "预计 0.4 · 最多 0.4 积分")).to_be_visible()
  generate()
  expect(p.get_by_text("剩余 14 积分" if managed else "剩余 5.6 积分",exact=False)).to_be_visible()
  expect(p.get_by_text("排队或生成中",exact=False)).to_have_count(0,timeout=16000)
  expect(btn("获取报价")).to_be_enabled(timeout=18000)
  btn("删除").first.click()
  expect(btn("试听")).to_have_count(4)
  for mode in ["独立音乐","独立音效"]:
   click(mode);p.get_by_label("声音要求").fill("合成鼓点")
   p.get_by_label("秒数").fill("2");p.get_by_label("数量").fill("2")
   click("获取报价");generate()
   expect(btn("试听")).to_have_count(2,timeout=24000)
  click("落轨或替换")
  expect(p.locator(".sd-track").filter(has_text="已落轨")).to_have_count(2)
  btn("替换").first.click()
  expect(btn("撤销本次操作")).to_be_visible()
  p.reload()
  expect(btn("试听")).to_have_count(2)
  btn("试听").first.click()
  assert not any("music" in u or "library" in u for u in calls)
  assert sum(u.endswith("/sfx/jobs") for u in calls)==10
 finally:
  print(p.inner_text("body")[:600]);b.close()
