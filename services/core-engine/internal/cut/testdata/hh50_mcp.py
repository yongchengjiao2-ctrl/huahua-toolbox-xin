import sys
from playwright.sync_api import sync_playwright
url,pid,mode=sys.argv[1:]
assert url.startswith("http://127.0.0.1:")
with sync_playwright() as pw:
    b=pw.chromium.launch(headless=True)
    p=b.new_page(viewport=dict(width=1600,height=960))
    p.set_default_timeout(4500)
    p.route("**/*",lambda r:r.continue_() if r.request.url.startswith(url+"/") else r.abort())
    def catalog(route):
        assert route.request.url.startswith(url+"/")
        response=route.fetch(max_redirects=0)
        data=response.json()
        data['release']={'plans':[] if mode=='hidden' else [{'featureId':'cut.agent','name':'对话','planId':'edit','hash':'demo','planName':'标准','rates':[{'featureId':'cut.agent','unit':'次','micros':1000000}]}]}
        route.fulfill(response=response,json=data)
    p.route('**/api/cut/ai/catalog*',catalog)
    errors=[]
    p.on('pageerror',lambda e:errors.append(str(e)))
    p.add_init_script("""localStorage.setItem("cut-splash-off","1");window.log50=[];let first=0;
    window.record50=(...args)=>{if(first)log50.push([Math.round(performance.now()-first),...args])}
    window.EventSource=class extends EventSource{constructor(...args){super(...args);this.addEventListener('message',m=>{let e=JSON.parse(m.data);if(['plan.step','plan.patch','plan','project.changed','mcp.step','mcp.cancel'].includes(e.type))record50(e.type,e.data?.status||e.label,e.data?.needsApproval,e.rev,e.actor?.cursor??e.data?.cursor)})}};
    let f=CanvasRenderingContext2D.prototype.fillText;
    CanvasRenderingContext2D.prototype.fillText=function(t,...a){let v=f.call(this,t,...a);if(this.canvas.title?.startsWith('拖动播放线')&&/^Z[0-9]/.test(t)&&!log50.some(r=>r[1]=='paint'&&r[2]==t))record50('paint',t,document.querySelector('[data-mcp-preview]')?.dataset.mcpPreview);return v};
    let prev='';function frame(){let c=[...document.querySelectorAll('.crew .crew-cursor')].map(x=>x.innerText+'@'+Math.round(x.getBoundingClientRect().x)).join();if(c!=prev){prev=c;record50('cursor',c)}requestAnimationFrame(frame)}frame();
    window.start50=()=>{first=performance.now();window.log50=[]}""")
    p.goto(url+'/?token=fixture50')
    p.wait_for_timeout(800)
    if not p.locator('.tl-scroll').count(): p.locator('.draft').first.evaluate('e=>e.click()')
    p.wait_for_selector('.tl-scroll',state='attached')
    p.wait_for_timeout(400)
    for k,kind in enumerate(['batch_edit','submit_edit_plan','single']):
        ops=[dict(type='add_text',args=dict(text='Z'+str(i),startUs=i*1000000,durationUs=900000)) for i in range(k*3,k*3+3)]
        p.evaluate('start50()')
        def rpc(name,args,invalid=False):
            r=p.evaluate("""async ([name,args])=>{let resp=await fetch('/mcp',{method:'POST',headers:{'Content-Type':'application/json','X-Cut-Token':'fixture50','X-Client-Name':'Codex'},body:JSON.stringify({jsonrpc:'2.0',id:1,method:'tools/call',params:{name,arguments:args}})});record50('return',name);return await resp.text()}""",[name,dict(projectId=pid,**args)])
            assert ('isError":true' in r)==invalid and 'result' in r, r[:300]
        if k==0:rpc(kind,dict(ops=ops,label='B'))
        elif k==1:rpc(kind,dict(title='P',steps=[dict(label='P'+str(i),op=o) for i,o in enumerate(ops)]))
        else:
            for o in ops:rpc('add_text',o['args'])
        if k==1:
            p.wait_for_timeout(800)
            assert not p.evaluate("log50.some(e=>e[1]=='plan.patch'||e[1]=='project.changed')")
            print('before approval',p.evaluate('log50'),p.locator('.dock-tabs [role=tablist]').inner_text(),p.get_by_role("button",name="执行",exact=True).count())
            # The pending external plan is focused in the Agent drawer's 「对话」 tab (label only; the tab also carries a pending-count badge).
            # Since 6.9.19 that tab also hosts the free local chat, so it exists in both modes; the old 「剪辑计划」 tab is gone.
            assert p.locator('.dock-tabs [role=tab][aria-selected=true] > span:not(.hh-tabs__count)').inner_text().strip()=='对话'
            assert p.get_by_role("button",name="执行",exact=True).first.is_visible()
            send=p.locator('.agent [data-chat-send]')
            if mode=='hidden':
                # Unpublished cloud dialog stays hidden: no plan is bound and nothing offers a paid send.
                assert p.locator('[data-published-agent]').get_attribute('data-published-agent')==''
                assert '积分' not in send.inner_text(),send.inner_text()
            else:
                # Published: the price is visible on the send button before anything is sent.
                assert p.locator('[data-published-agent]').get_attribute('data-published-agent')=='edit'
                assert send.inner_text().strip()=='1积分/次 · 发送',send.inner_text()
            p.evaluate("record50('approve-click')")
            p.get_by_role("button",name="执行",exact=True).first.click()
        p.wait_for_timeout(1650)
        log=p.evaluate('log50')
        paints=[r for r in log if r[1]=='paint' and int(r[2][1:])>=3*k]
        changes=[r[0] for r in log if r[1]=='project.changed']
        print(kind,paints,changes)
        assert [r[2] for r in paints]==['Z'+str(i) for i in range(3*k,3*k+3)],log
        assert paints[0][0]<paints[1][0]<paints[2][0],log
        assert any(r[1]=='cursor' and r[2] for r in log),log
        assert not p.locator('[data-mcp-preview]').count()
        if k==0:
            assert len(changes)==1 and paints[2][0]<changes[0],log
            assert [r[3] for r in paints]==['1','2','3'],log
        else:
            assert len(changes)==3 and paints[0][0]<changes[1] and paints[1][0]<changes[2],log
    # Failed second operation must withdraw a visible first step without committing.
    p.evaluate('start50()')
    rpc('batch_edit',dict(ops=[dict(type="add_text",args=dict(text="Z9",startUs=9000000)),dict(type="missing")]),invalid=True)
    p.wait_for_function("log50.some(e=>e[1]=='mcp.cancel')")
    p.wait_for_selector('[data-mcp-preview]',state='detached')
    assert p.evaluate("log50.some(e=>e[1]=='paint' && e[2]=='Z9' && e[3]=='1')"),p.evaluate('log50')
    assert not p.evaluate("log50.some(e=>e[1]=='project.changed')")
    # Keep the RPC pending while the user controls an atomic batch.
    p.evaluate('start50()')
    p.evaluate("""pid=>{
      const ops=Array.from({length:12},(_,i)=>({type:"add_text",args:{text:"temporary",startUs:i*1000000,durationUs:900000}}));
      window.pendingBatch=fetch('/mcp',{method:'POST',headers:{'Content-Type':'application/json','X-Cut-Token':'fixture50','X-Client-Name':'Codex'},body:JSON.stringify({jsonrpc:'2.0',id:108,method:'tools/call',params:{name:'batch_edit',arguments:{projectId:pid,ops}}})}).then(r=>r.json())
    }""",pid)
    overlay=p.locator('[data-mcp-preview]')
    overlay.get_by_role('button',name='暂停').click()
    overlay.get_by_role('button',name='继续').wait_for()
    held=overlay.get_attribute('data-mcp-preview')
    p.wait_for_timeout(350)
    assert overlay.get_attribute('data-mcp-preview')==held
    overlay.get_by_role('button',name='继续').click()
    p.wait_for_function("held=>document.querySelector('[data-mcp-preview]')?.dataset.mcpPreview!==held",arg=held)
    overlay.get_by_role('button',name='停止').click()
    assert p.evaluate('window.pendingBatch')['result']['isError']
    overlay.wait_for(state='detached')
    assert not p.evaluate("log50.some(e=>e[1]=='project.changed')")
    assert not errors,errors
    b.close()
