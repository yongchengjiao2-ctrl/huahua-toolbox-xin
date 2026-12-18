"""Run against a disposable UI copy with dependencies. No requests outside loopback."""
import functools
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
from playwright.sync_api import sync_playwright, expect

ui = Path(sys.argv[1]).resolve()
proof = Path(sys.argv[2]).resolve()
with tempfile.TemporaryDirectory(dir=ui) as tmp:
    fixture = Path(tmp)
    (fixture / "index.html").write_text("""<!doctype html><meta charset=utf-8>
<style>.agent{height:100vh}</style><div id="root"></div><script type=module src="./test.tsx"></script>""")
    (fixture / "test.tsx").write_text("""
import '../src/styles.css';
import '../src/adaptive.css';
import {createRoot} from 'react-dom/client';
import {AgentPanel} from '../src/editor/AgentPanel';
import {useCut as store} from '../src/lib/store';
import {api} from '../src/lib/api';
const project={id:'fixture',rev:1,script:'合成',media:[],tracks:[]};
const plan={featureId:'cut.agent',planId:'chat',planName:'对话改片',hash:'h',rates:[],pricing:{unit:'call',points:20}};
window.calls=[];
window.switchMode=(mode,rev=1)=>{
 const logged=mode!=='guest',test=mode==='tester';
 const catalog={version:'v',capabilities:[],groups:[],configOwner:logged?'u':undefined,configOffline:mode==='offline',
   runtimeMode:test||mode==='ordinary'?'test':mode==='locked'?'off':'live',runtimeRev:rev,testAccess:test,
   billingLocked:!['tester','live','none'].includes(mode),release:{version:'same',plans:logged&&mode!=="none"?[plan]:[],restricted:!logged}};
 store.setState({project,catalog,cloud:{loggedIn:logged,user:logged?{id:'u'}:undefined,balance:test?0:100,balanceStatus:'ready'},agentTab:'chat',agentOpen:true});
};
Object.assign(api,{
 cloud:async()=>({...store.getState().cloud}),
 taskProgress:async()=>({events:[],cursor:0}),
 taskQuote:async()=>{
  calls.push('quote');
  const c=store.getState().catalog;
  const amount=c.testAccess?0:23e6;
  return {testAccess:c.testAccess,runtimeRev:c.runtimeRev+(window.stale?1:0),finalMicros:amount,lines:[{finalMicros:amount}],quoteId:'mock',requestDigest:'mock',expiresAt:'2099-01-01'};
 },
 taskConfirm:async q=>{calls.push(q.finalMicros);return {taskId:'mock',confirmedMicros:q.finalMicros}},
 runPublished:async()=>{calls.push('run');throw Error('fixture end')}
});
window.prepareChat=()=>{
 switchMode('tester',4);
 const clip={startUs:0,durationUs:4000000,mediaId:"m"};
 project.media=[{id:"m",name:"合成片段"}];
 project.tracks=[{main:true,clips:[{...clip,id:"v",kind:"video"}]},{clips:[{...clip,id:"a",kind:"audio"}]}];
 window.selectOnly=id=>store.setState({selection:id?[id]:[]});
 window.events=[];
 window.calls=[];
 let count=0;
 window.plan=(name,id)=>{
   const x={id,projectId:"fixture",title:name,summary:name==="添加字幕"?"花花工具箱":"仅切开片段，保留原声、气口与总时长。",status:"pending",manual:true,steps:[{label:name,status:"pending",cursor:0,op:name==="添加字幕"?{type:"add_text",args:{startUs:0,durationUs:3000000}}:{type:"split_clip"}}],createdAt:new Date().toISOString()};
   store.setState(s=>({plans:[x,...s.plans]}));
 };
 const setPlan=(id,fields)=>store.setState(s=>({plans:s.plans.map(x=>x.id===id?{...x,...fields}:x),history:{undoPlanId:id}}));
 store.setState({reloadProject:async()=>{}});
 Object.assign(api,{
   taskProgress:async()=>({events,cursor:events.length}),
   taskConfirm:async q=>({taskId:"chat"+(++count),confirmedMicros:q.finalMicros}),
   runPublished:async(pid,id,t,partial)=>{
     calls.push(id);
     if(id==="chat1")throw Error("供应商响应无效 PRIVATE_FIXTURE");
     const actions=[{kind:"volume",clipId:"v",volume:0.35}];
     partial(actions);
     return new Promise(resolve=>{window.finish=()=>resolve({edit:{actions},digest:id})});
   },
   applyPublished:async(pid,id,digest,t)=>{
     calls.push([id,digest,t.instruction]);
     store.setState({project:{...project,rev:2}});
     return {revision:2};
   },
   undo:async(pid,rev)=>calls.push(["undo",rev]),
   approve:async id=>setPlan(id,{status:"done"}),
   planUndo:async id=>setPlan(id,{undone:true}),
 });
};
switchMode('locked');
createRoot(document.querySelector('#root')).render(<AgentPanel/>);
""", encoding="utf8")
    config = fixture / "vite.config.mjs"
    config.write_text("""import react from '@vitejs/plugin-react';import path from 'node:path';
export default {plugins:[react()],base:'./',resolve:{alias:{'@':path.resolve('src')}}};""")
    subprocess.run(["node","node_modules/vite/bin/vite.js","build",tmp,"--config",str(config)],cwd=ui,check=True)
    srv=ThreadingHTTPServer(("127.0.0.1",0),functools.partial(SimpleHTTPRequestHandler,directory=str(fixture/"dist")))
    threading.Thread(target=srv.serve_forever,daemon=True).start()
    origin="http://127.0.0.1:"+str(srv.server_port)
    with sync_playwright() as pw:
        b=pw.chromium.launch(headless=True)
        p=b.new_page(viewport={"width":340,"height":590})
        p.set_default_timeout(3000)
        errors=[]
        p.on("pageerror",lambda e:errors.append(str(e)))
        p.route("**/*",lambda r:r.continue_() if r.request.url.startswith(origin+"/") else r.abort())
        p.goto(origin)
        send=p.locator("[data-chat-send]")
        slot=p.locator(".chat-send-slot")
        tip=slot.locator("[role=tooltip]")
        def shot(name):
            p.screenshot(path=proof/("05-"+name+".png"))
        def state(mode,why):
            p.evaluate("v=>switchMode(v)",mode)
            expect(send).to_be_disabled()
            expect(send).to_contain_text("发送")
            expect(send).to_be_in_viewport(ratio=1)
            assert "登录、网络或计费受限" not in p.inner_text("body")
            assert "发送指令、片段" not in p.inner_text("body")
            slot.hover()
            expect(tip).to_be_visible()
            expect(tip).to_contain_text(why)
            p.keyboard.press("Escape")
            expect(tip).to_be_hidden()
            assert slot.evaluate("e=>e.matches(':hover')")
            p.mouse.move(1,1)
            slot.hover()
            expect(tip).to_be_visible()
            p.mouse.move(1,1)
            expect(tip).to_be_hidden()
            info.focus()
            expect(scope).to_be_visible()
            p.keyboard.press("Tab")
            expect(scope).to_be_hidden()
            expect(slot).to_be_focused()
            expect(tip).to_be_visible()
            p.keyboard.press("Enter")
            shot(mode)
            p.keyboard.press("Escape")
            expect(tip).to_be_hidden()
            expect(slot).to_be_focused()
            if mode=="locked": shot("dismissed")
            slot.blur()
        expect(send).to_be_visible()
        expect(send).to_have_text("20积分 · 发送")
        expect(p.locator(".chat-ctx")).to_have_count(0)
        info=p.locator(".chat-info")
        scope=p.locator(".chat-info + .chat-tip")
        shot("normal")
        info.hover()
        expect(scope).to_be_visible()
        p.keyboard.press("Escape")
        expect(scope).to_be_hidden()
        info.click()
        expect(scope).to_be_visible()
        p.mouse.move(1,1)
        p.keyboard.press("Escape")
        p.locator("textarea").last.focus()
        expect(scope).to_be_hidden()
        info.blur()
        state("locked","关闭")
        p.set_viewport_size({"width":260,"height":365})
        state("guest","登录")
        state("offline","离线")
        state("ordinary","指定账号")
        state("none","没有已发布")
        state("live","请输入")
        p.get_by_role("button",name="查看发送内容").click()
        expect(p.locator(".chat-info + .chat-tip")).to_contain_text("剧本")
        shot("scope")
        p.keyboard.press("Escape")
        expect(scope).to_be_hidden()
        expect(info).to_be_focused()
        expect(info).to_have_attribute("aria-expanded","false")
        p.mouse.move(1,1)
        p.evaluate("switchMode('tester',2)")
        p.locator("textarea").last.fill("缩短开头")
        expect(send).to_be_enabled()
        expect(send).to_have_text("测试0积分 · 发送")
        expect(p.locator(".chat-ctx")).to_have_count(0)
        shot("tester")
        assert p.evaluate("calls")==[]
        p.evaluate("window.stale=true")
        send.click()
        expect(p.locator(".r17-generate [role=alert]")).to_contain_text("运行模式")
        assert p.evaluate("calls")==["quote"]
        p.evaluate("window.stale=false")
        send.click()
        p.wait_for_function("calls.includes('run')")
        assert p.evaluate("calls")==["quote","quote",0,"run"]
        p.evaluate("switchMode('live',3)")
        expect(send).to_have_text("20积分 · 发送")
        expect(p.locator(".chat-ctx")).to_have_count(0)
        p.locator("textarea").last.fill("重新调整")
        send.click()
        expect(send).to_have_text("23积分 · 发送")
        expect(p.locator(".r17-generate [role=alert]")).to_contain_text("价格已变化")
        assert p.evaluate("calls")==["quote","quote",0,"run","quote"]
        shot("changed")
        p.reload()
        p.evaluate("prepareChat()")
        p.set_viewport_size({"width":340,"height":580})
        field=p.locator("textarea").last
        rows=p.locator(".chat-round")
        last=rows.last
        local=[]
        def edit(route):
            body=route.request.post_data_json
            local.append(body)
            key="plan"+str(len(local))
            title="添加字幕" if body["kind"]=="caption" else "智能分割镜头"
            p.evaluate("([name,id])=>plan(name,id)",[title,key])
            route.fulfill(json={"message":"已生成预览，请确认后应用","planId":key})
        p.route("**/projects/fixture/local-edit",edit)
        for i,instruction in enumerate(["为我智能分割镜头","为我智能分割镜头 按照切镜头","为我增加一个花花工具箱字幕"]):
            p.evaluate("selectOnly('a')" if i==0 else "selectOnly('')")
            field.fill(instruction)
            expect(send).to_have_text("本机免费 · 发送")
            if not i: shot("local-price")
            send.click()
            expect(rows).to_have_count(i+1)
            expect(last.locator(".chat-request")).to_have_text(instruction)
            expect(last.locator(".plan.pending")).to_have_count(1)
            expect(last).not_to_contain_text("成功")
            if i<2: assert local[i]["clipIds"]==["v"]
            else: assert local[i]["text"]=="花花工具箱"
            p.mouse.move(1,1)
            shot("pending"+str(i))
            last.get_by_role("button",name="应用",exact=True).click()
            expect(last).to_contain_text("已成功应用")
            last.get_by_role("button",name="撤销这一轮").click()
            expect(last).to_contain_text("已撤销")
        assert p.evaluate("calls")==[]
        field.fill("将原声调整到30%")
        send.click()
        expect(last).to_contain_text("修改失败")
        last.get_by_text("查看原因").click()
        assert "PRIVATE_FIXTURE" not in p.inner_text("body")
        shot("failure")
        last.get_by_text("返回编辑").click()
        expect(field).to_have_value("将原声调整到30%")
        field.fill("将原声调整到35%")
        send.click()
        expect(last).to_contain_text("正在生成")
        expect(last).not_to_contain_text("成功")
        shot("stream")
        p.evaluate("finish()")
        expect(last).to_contain_text("请确认预览")
        p.evaluate("""events.push({seq:9,taskId:'chat1',projectId:'fixture',state:'failed',at:Date.now(),
          error:'对话响应流不完整或格式无效，未应用修改',phase:'released',bill:{ledgerId:'PRIVATE_FIXTURE'}})""")
        expect(rows.nth(3)).to_contain_text("响应流不完整")
        expect(last.locator(".chat-request")).to_have_text("将原声调整到35%")
        expect(last.locator("button")).to_be_in_viewport()
        shot("preview")
        last.get_by_text("确认应用到时间线").click()
        expect(last).to_contain_text("已成功应用")
        expect(rows.locator("time")).to_have_count(5)
        assert "PRIVATE_FIXTURE" not in p.inner_text("body")
        shot("success")
        last.get_by_text("撤销本次改片").click()
        expect(last).to_contain_text("已撤销")
        assert p.evaluate("calls")==["quote","chat1","quote","chat2",["chat2","chat2","将原声调整到35%"],["undo",2]]
        p.evaluate("switchMode('guest')")
        expect(rows).to_have_count(0)
        field.fill("为我智能分割镜头")
        expect(send).to_be_enabled()
        send.click()
        expect(last).to_contain_text("请确认后应用")
        assert len(local)==4
        p.evaluate("selectOnly('unmatched')")
        field.fill("为我智能分割镜头")
        send.click()
        expect(last).to_contain_text("请直接选中视频片段")
        assert len(local)==4
        assert p.evaluate("calls.length")==6
        p.mouse.move(1,1)
        shot("unmatched")
        assert not errors,errors
        b.close()
    srv.shutdown()
    srv.server_close()
    print("PASS mode18-chat")
