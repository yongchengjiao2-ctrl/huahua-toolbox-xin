"""Run against a disposable UI copy with dependencies. No requests outside loopback."""
import functools
import io
import wave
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
 project.media=[{id:"m",kind:"video",name:"合成片段"}];
 project.tracks=[{main:true,clips:[{...clip,id:"v",kind:"video"}]},{clips:[{...clip,id:"a",kind:"audio"}]}];
 window.bumpRevision=()=>store.setState({project:{...project,rev:project.rev+1}});
 window.selectOnly=id=>store.setState({selection:id?[id]:[]});
 window.events=[];
 window.calls=[];
 let count=0;
 window.plan=(name,id)=>{
   const x={id,projectId:"fixture",title:name,summary:id.startsWith("audio")?"本机库":name==="添加字幕"?"花花工具箱":"仅切开片段，保留原声、气口与总时长。",status:"pending",manual:true,steps:[{label:name,status:"pending",cursor:0,op:name==="添加字幕"?{type:"add_text",args:{startUs:0,durationUs:3000000}}:{type:"split_clip"}}],createdAt:new Date().toISOString()};
   store.setState(s=>({plans:[x,...s.plans]}));
 };
 const setPlan=(id,fields)=>store.setState(s=>({plans:s.plans.map(x=>x.id===id?{...x,...fields}:x),history:{undoPlanId:id}}));
 store.setState({reloadProject:async()=>{}});
 Object.assign(api,{
   taskProgress:async()=>({events,cursor:events.length}),
   taskConfirm:async q=>({taskId:"chat"+(++count),confirmedMicros:q.finalMicros}),
   runPublished:async(pid,id,t,partial)=>{
     calls.push(id);
     if(window.gatewayFailure)throw Error(window.gatewayFailure);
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
export default {plugins:[react()],base:'./',resolve:{alias:{'@':path.resolve('src'),'@hh/ui':path.resolve('../../packages/huahua-ui/src')},dedupe:['react','react-dom','lucide-react']}};""")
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
        state("none","还没有发布 Skill")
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
            last.get_by_role("button",name="撤销整组").click()
            expect(last).to_contain_text("已撤销")
        assert p.evaluate("calls")==[]
        field.fill("将原声调整到30%")
        send.click()
        expect(last).to_contain_text("修改失败")
        last.get_by_text("查看原因").click()
        assert "PRIVATE_FIXTURE" not in p.inner_text("body")
        shot("failure")
        last.get_by_role("button",name="重试").click()
        expect(field).to_have_value("将原声调整到30%")
        field.fill("将原声调整到35%")
        send.click()
        expect(last).to_contain_text("正在生成")
        expect(last).not_to_contain_text("成功")
        shot("stream")
        p.evaluate("finish()")
        expect(last).to_contain_text("请确认预览")
        p.evaluate("""events.push({seq:9,taskId:'chat1',projectId:'fixture',state:'failed',at:Date.now(),
          error:'模型的回复中途断了，草稿没有改动',phase:'released',bill:{ledgerId:'PRIVATE_FIXTURE',chargedMicros:0,releasedMicros:2000000,at:Date.now()}})""")
        expect(rows.nth(3)).to_contain_text("模型的回复中途断了")
        expect(last.locator(".chat-request")).to_have_text("将原声调整到35%")
        expect(last.locator("button")).to_be_in_viewport()
        shot("preview")
        last.get_by_role("button",name="应用",exact=True).click()
        expect(last).to_contain_text("已成功应用")
        expect(rows.locator("time")).to_have_count(5)
        assert "PRIVATE_FIXTURE" not in p.inner_text("body")
        shot("success")
        last.get_by_role("button",name="撤销整组").click()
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
        # The only media is a video, even the detached original sound refers to it.
        p.reload()
        p.evaluate("prepareChat();switchMode('locked')")
        p.set_viewport_size({"width":288,"height":680})
        p.unroute("**/projects/fixture/local-edit",edit)
        requests=[]
        streams=[]
        audio=io.BytesIO()
        with wave.open(audio, "wb") as wav:
            wav.setparams((1,2,8000,0,"NONE",""))
            wav.writeframes(bytes(48000))
        def stream(route):
            streams.append(True)
            route.fulfill(body=audio.getvalue(), content_type="audio/wav")
        p.route("**/music/*/stream*",stream)
        def audio_edit(route):
            body=route.request.post_data_json
            requests.append(body)
            if len(requests)==6:
                route.fulfill(status=400,json={"code":"audio_unavailable","error":"本地音效库中符合条件的可用音效只有 0 条，需要 5 条。","available":0})
                return
            if len(requests)==3:
                route.fulfill(status=400,json={"code":"audio_unavailable","error":"本地音效库中符合条件的可用音效只有 2 条，需要 5 条。PRIVATE_FIXTURE","available":2})
                return
            key="audio"+str(len(requests))
            title="本机音效" if body["kind"]=="sfx" else "本机配乐"
            items=[{"name":"合成样本"+str(i+1),"libraryId":"local_"+str(i),
                    "atUs":i*700000,"durationUs":500000} for i in range(body["count"])]
            if len(requests)==5:
                for item in items:
                    item.pop("libraryId")
                    item["name"]="内置 · "+item["name"]
            p.evaluate("([name,id])=>plan(name,id)",[title,key])
            route.fulfill(json={"message":"确认后手动应用","planId":key,"items":items})
        p.route("**/projects/fixture/local-edit",audio_edit)
        music="为我增加一个背景音乐"
        sfx="为我增加 5 条音效 从本地音效库中"
        p.get_by_role("button",name="本机指令示例").click()
        shot("examples")
        p.get_by_role("button",name=music,exact=True).click()
        expect(field).to_have_value(music)
        assert not requests
        for i,text in enumerate([music,sfx]):
            field.fill(text)
            expect(send).to_have_text("本机免费 · 发送")
            shot(["music-price","sfx-price"][i])
            send.click()
            candidates=last.locator(".audio-candidates li")
            count=[1,5][i]
            expect(candidates).to_have_count(count)
            assert requests[i]["kind"]==["music","sfx"][i] and requests[i]["count"]==count
            assert bool(requests[i].get("libraryOnly"))==bool(i)
            assert requests[i]["revision"]==1 and not requests[i].get("clipIds")
            assert len(streams)==i
            expect(candidates.last).to_contain_text("合成样本"+str(count))
            expect(candidates.last).to_contain_text(["0 – 0.5 秒","2.8 – 3.3 秒"][i])
            expect(last).not_to_contain_text("已成功应用")
            assert p.evaluate("document.documentElement.scrollWidth<=innerWidth && document.querySelector('.chat-body').scrollWidth<=document.querySelector('.chat-body').clientWidth")
            candidates.first.get_by_role("button",name="试听 合成样本1").click()
            stop=last.get_by_role("button",name="停止试听 合成样本1")
            expect(stop).to_be_visible()
            p.wait_for_timeout(150)
            assert len(streams)==i+1
            shot(["music","sfx"][i])
            stop.click()
            last.get_by_role("button",name="应用",exact=True).click()
            expect(last).to_contain_text("已成功应用")
            last.get_by_role("button",name="撤销整组").click()
            expect(last).to_contain_text("已撤销")
        field.fill(sfx)
        send.click()
        expect(last).to_contain_text("修改失败")
        assert "PRIVATE_FIXTURE" not in p.inner_text("body")
        last.get_by_role("button",name="重试").click()
        expect(field).to_have_value(sfx)
        assert len(requests)==3
        expect(last.locator("[role=status]")).to_contain_text("2 条")
        last.get_by_text("查看原因").click()
        expect(last.locator("details p")).to_contain_text("音频 → 本机库")
        expect(p.locator(".chat-foot")).to_contain_text("仅用已绑定")
        shot("audio-failure")
        send.click()
        expect(last.locator(".audio-candidates li")).to_have_count(5)
        last.get_by_role("button",name="应用",exact=True).click()
        expect(last).to_contain_text("已成功应用")
        field.fill("为我增加 5 条音效")
        send.click()
        expect(last.locator(".audio-candidates li")).to_have_count(5)
        assert not requests[-1].get("libraryOnly")
        expect(last.locator(".audio-candidates button")).to_have_count(0)
        expect(last.locator(".audio-candidates")).to_contain_text("内置")
        p.mouse.move(1,1)
        shot("audio-builtin")
        p.evaluate("bumpRevision()")
        expect(last).to_contain_text("草稿已变化")
        expect(last.get_by_role("button",name="应用",exact=True)).to_have_count(0)
        shot("audio-stale")
        field.fill(sfx)
        send.click()
        expect(last.locator("[role=status]")).to_contain_text("0 条")
        expect(last.locator(".audio-candidates")).to_have_count(0)
        expect(last.get_by_role("button",name="应用",exact=True)).to_have_count(0)
        assert requests[-1]["libraryOnly"] and requests[-1]["revision"]==2
        shot("audio-empty")
        assert p.evaluate("calls")==[] and len(requests)==6
        p.reload()
        p.evaluate("prepareChat()")
        gateway_cases=[
            ("agent_audio_required","当前工程没有独立音频素材","请先导入音频文件"),
            ("agent_local_audio","本地音效库只能在本机使用","音频 → 本机库"),
            ("agent_target_required","无法确定要修改的片段或素材","选中目标片段"),
            ("agent_time_range","操作时间超出片段或素材范围","分割点须落在片段内部"),
            ("agent_unsupported","当前不支持该操作","裁短、分割"),
            ("agent_instruction_conflict","返回的动作与本轮指令冲突","拆分指令"),
            ("agent_action_limit","一次最多处理 64 个动作","分批提交"),
        ]
        for code,reason,hint in gateway_cases:
            for value in (code,reason+"。"):
                # Both forms must outrank generic action, response and network matches.
                p.evaluate("v=>window.gatewayFailure=v",value+" 未生成可执行动作，响应超时 PRIVATE_FIXTURE")
                field.fill("将原声调整到30%")
                send.click()
                expect(last.locator("[role=status]")).to_have_text("修改失败 · "+reason)
                last.get_by_text("查看原因").click()
                expect(last.locator("details p")).to_contain_text(hint)
                assert "PRIVATE_FIXTURE" not in p.inner_text("body")
                if value==code:
                    p.mouse.move(1,1)
                    shot(code)
                last.get_by_role("button",name="重试").click()
                expect(field).to_have_value("将原声调整到30%")
        assert p.evaluate("calls.length")==4*len(gateway_cases)
        assert not errors,errors
        b.close()
    srv.shutdown()
    srv.server_close()
    print("PASS mode18-chat")
