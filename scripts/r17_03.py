"""Offline functional UI tests, run from the repository root with Python Playwright and a warm npm cache."""
import shutil
from tempfile import TemporaryDirectory
from pathlib import Path
from playwright.sync_api import sync_playwright, expect
base=Path("apps/webmaster-admin")
with sync_playwright() as pw:
 b=pw.chromium.launch(headless=True)
 p=b.new_page(viewport={"width":360,"height":780})
 p.set_default_timeout(2200)
 errors=[]
 p.on('pageerror',lambda e:errors.append(str(e)))
 def serve(r):
  f=base/r.request.url.split('?')[0].split('/')[-1]
  if f.name=='index.html':
   page=f.read_text('utf8').split('<script src="console.js')[0]
   return r.fulfill(content_type='text/html',body=page)
  if f.name in ['feature-editor.js','feature-editor.css','pricing.js','styles.css','navigation.css','console.css']:
   return r.fulfill(path=str(f))
  r.abort()
 p.route('**/*',serve)
 p.goto('http://127.0.0.1:9999/admin/index.html')
 p.evaluate("""()=>{
 const info=id=>({featureId:id,name:id==='cut.title'?'标题生成':'测试功能',appId:'cut',revision:1,hidden:false,sort:1,entries:[{entryId:'right.chat'}],category:'ai'});
 const skill=(id,featureId)=>({id,name:id,prompt:'prompt',category:'自由',enabled:true,featureId});
 const skills={rev:2,skills:[skill('old'),{...skill('copy2','cut.copywrite'),selected:false},skill('narr','cut.tts'),skill('sfx','cut.sfx.text'),skill('chat1','cut.agent'),{...skill('chat2','cut.agent'),category:'短剧'},skill('vis','cut.vision')],rules:[skill('common')]};
 const route=i=>({id:'api'+i,name:'接口'+i,accountId:'acc'+i,kind:'chat',featureId:'cut.agent',model:'model'+i,baseUrl:'https://example.invalid',unit:'次',hasKey:i!==8,enabled:i!==7});
 const routes=Array.from({length:10},(_,i)=>route(i));
 routes[9].channelId='A6';routes[6].kind='speech';
 routes.push({...route(41),featureId:'cut.translate'},{...route(33),kind:'sfx',mode:'video',featureId:'cut.sfx.video'},{...route(34),kind:'sfx',mode:'text',featureId:'cut.sfx.video'},{...route(31),kind:'speech',featureId:'cut.tts'},{...route(32),kind:'sfx',mode:'text',featureId:'cut.sfx.text'},{...route(25),featureId:'cut.title'},{...route(21),featureId:'cut.asr',kind:'transcription',model:'Recognition'}, {...route(22),featureId:'cut.vision'}, {...route(23),featureId:'cut.copywrite'});
 const data={workflows:{items:[],issues:{}},channels:{items:[{id:'A6',name:'渠道A',baseUrl:'https://example.invalid',models:[]}]},routes:{routes},
 'edit-skills':skills,'skill-usage':{items:[{featureId:'cut.copywrite',skillId:'old',users:22,calls:27},{featureId:'cut.copywrite',skillId:'copy2',users:10,calls:90},{featureId:'cut.agent',skillId:'chat2',users:17,calls:22}]},
 'route-health':{items:[{id:'api4',model:'model4',featureId:'cut.agent',auth:'拒绝',protocol:'未检测'}]},
 resources:{items:[]},features:{items:[info('cut.agent')]},'feature-prices':{free:true,rule:{},scale:1000000,plans:[]}};
 window.calls=[];
 data['sync-devices']={items:[{online:true,revision:1}]};
 const center=data['config-release']={History:[],Live:{Revision:1},Seq:0,Current:[]};
 data.features.items.push(info('cut.copywrite'));
 window.fixture=data;
 const api=async(url,o={})=>{
 let k=url.split('?')[0].split('/').pop();
 if(o.method){calls.push([k,o.json]);
 if(k==='edit-skills'){if(o.json.rev!==skills.rev||!url.includes('draft=1'))throw Error('bad rev');skills.rev++;if(o.json.skills){skills.categories=o.json.categories;skills.skills=o.json.skills;return structuredClone(skills)}skills.skills=skills.skills.filter(s=>s.id!==o.json.skill.id).concat(o.json.skill)}
 if(k==='workflows'){const r={...o.json,revision:1};data.workflows.items=data.workflows.items.filter(x=>x.planId!==r.planId).concat(r);return r}
 if(k==='config-release'){
 const j=o.json;
 center.Seq++;
 const e={Action:j.Action,Tester:'mock',FeatureID:'cut.copywrite',CanRestore:j.Action==='full',Revision:1};
 center.History.unshift(e);
 if(j.Action!=='preview')center.Live=e;
 center.Preview=['full','rollback'].includes(j.Action)?null:{plans:[{featureId:e.FeatureID,planId:'old',planName:'短视频',description:'口播介绍',pricing:{unit:'call',points:17},inputs:{script:'required'}}]};
 center.Impact=['新增','变更','下线'].map((Status,i)=>({Status,FeatureID:e.FeatureID,PlanID:'old',Changes:i===1?[{field:'方案定价',before:'{"unit":"call","points":10}',after:'{"unit":"call","points":17}'}]:[]}));
 return {ok:true};
 }
 if(k==='compile')return {client:{hash:'compiled'},fields:{},changes:[]}
 }
 if(!data[k])throw Error(k);return structuredClone(data[k])
 };
 window.s={tab:'features',role:'super',allowed:['configRelease','features','apiLibrary']};
 const open=createFeatureEditor({api,esc:String,state:s,saved:()=>{},switchTab:async tab=>s.tab=tab});
 window.openFeature=id=>open(info(id));
 openFeature('cut.copywrite')
 }""")
 box=p.locator('#featureDialog')
 btn=lambda name:box.get_by_role('button',name=name,exact=True)

 p.on("dialog",lambda d: d.accept("采访" if "新增" in d.message else "现场") if d.type=='prompt' else d.accept())
 p.wait_for_timeout(180)
 def contains(s):expect(box).to_contain_text(s)
 def width():
  dims=box.locator('.modal-body').evaluate('e=>[e.clientWidth,e.scrollWidth]')
  assert dims[1]<=dims[0]+1,dims
 def row(id):return box.locator('.r17-row').filter(has=box.page.locator('[data-skill="'+id+'"]'))
 def summary(title):box.locator('summary').filter(has_text=title).first.click()
 assert not errors,errors
 expect(box.locator('#featureTabs button')).to_have_count(0)
 expect(box.locator('[data-skill]')).to_have_count(2)
 expect(box.locator('[data-skill]').first).to_contain_text('22 人 / 27 次')
 box.locator('.r17-order').select_option('calls')
 expect(box.locator('[data-skill]').first).to_have_attribute('data-skill','copy2')
 summary('管理分类')
 btn('新增分类').click()
 assert p.evaluate("fixture['edit-skills'].categories['cut.copywrite'].at(-1)")== '采访'
 for key in ['编辑','上移','删除分类']:
  summary('管理分类')
  g=box.locator('details .hh-heading').filter(has_text='采访' if key=='编辑' else '现场')
  g.get_by_role('button',name=key).click()
 assert not p.evaluate("fixture['edit-skills'].categories['cut.copywrite'].includes('现场')")
 btn('新增 Skill').click()
 form=box.locator('.hh-skill-form')
 form.locator('[name=name]').fill('新方案')
 form.locator('[name=prompt]').fill('剪辑')
 form.locator('[name=unit]').select_option('free')
 btn('保存 Skill 草稿').click()
 assert p.evaluate('calls.at(-1)[1].skill.pricing.points')==0
 row('old').get_by_role('button',name='编辑').click()
 form.locator('[name=name]').fill('短视频')
 form.locator('[name=summary]').fill('口播介绍')
 form.locator('[name=sort]').fill('12')
 form.locator('[name=unit]').select_option('call')
 form.locator('[name=points]').fill('17')
 form.locator('[name=ttsExtraPoints]').fill('2')
 form.locator('[name=sfxExtraPoints]').fill('3')
 form.locator('[name=voice]').select_option('hidden')
 form.locator('[name=suggestion]').select_option('required')
 width()
 btn('保存 Skill 草稿').click()
 assert p.evaluate('calls.at(-1)[1].skill.pricing.ttsExtraPoints===2 && calls.at(-1)[1].skill.pricing.sfxExtraPoints===3')
 assert p.evaluate('calls.at(-1)[1].skill.inputs.voice')=='hidden'
 row('old').locator('[data-skill]').click()
 box.locator('[data-route=api23]').first.click()
 btn('保存接口绑定').click()
 contains('步骤已保存')
 row('old').get_by_role('button',name='复制').click()
 form.locator('[name=unit]').select_option('minute')
 form.locator('[name=points]').fill('9')
 form.locator('[name=basis]').select_option('output')
 btn('保存 Skill 草稿').click()
 contains('9 积分/分钟')
 copy=p.evaluate('calls.at(-1)[1].planId')
 assert copy!='old'
 row(copy).get_by_role('button',name='恢复').click()
 row(copy).get_by_role('checkbox').check()
 assert p.evaluate("fixture['edit-skills'].skills.find(s=>s.name.includes('副本')).selected")
 row(copy).get_by_role('button',name='归档').click()

 row('old').locator('[data-skill]').click()
 summary('高级步骤')
 btn('画面识别').click()
 fields=box.locator('.hh-config fieldset')
 fields.first.get_by_label('执行 Skill').select_option('vis')
 box.locator('[data-route=api22]').click()
 fields.first.get_by_label('步骤提示词').fill('先识别')
 fields.nth(1).get_by_label('依赖').check()
 fields.first.get_by_label('启用步骤').uncheck()
 expect(btn('保存接口绑定')).to_be_disabled()
 fields.first.get_by_label('启用步骤').check()
 fields.nth(1).get_by_role('button',name='复用已配置模型').click()
 fields.nth(1).get_by_label('来源方案').select_option('0')
 for label,skill,r in [('剧本配音','narr','api31'),('镜头音效','sfx','api32')]:
  btn(label).click()
  fields.last.get_by_label('执行 Skill').select_option(skill)
  box.locator('[data-route='+r+']').click()
 width()
 btn('保存接口绑定').click()
 assert p.evaluate("calls.at(-1)[1].steps.map(s=>s.featureId)")==['cut.vision','cut.copywrite','cut.tts','cut.sfx.text']
 assert p.evaluate("calls.at(-1)[1].steps[0].prompt")=='先识别'
 assert p.evaluate("calls.at(-1)[1].steps[1].inheritFrom.planId")==copy
 row(copy).get_by_role('button',name='删除方案').click()
 expect(box.locator('[data-skill="'+copy+'"]')).to_have_count(0)
 btn('发布更新').click()
 box.locator('[aria-label="测试账号用户 ID"]').fill('mock')
 btn('检查并预览本功能').click()
 contains('10 积分/次 → 17 积分/次')
 contains('新增 · 短视频');contains('变更 · 短视频');contains('下线 · 短视频')
 assert p.evaluate("calls.at(-1)[1].Plans")==[{'FeatureID':'cut.copywrite','PlanID':'old'}]
 contains('已同步 1 台')
 width()
 for k in ['发布至测试账号','确认测试通过','仅发布本功能','恢复上一版本']:btn(k).click()
 assert p.evaluate("calls.slice(-5).map(x=>x[1].Action)")==['preview','pilot','pass','full','rollback']
 box.locator('#featureClose').click()
 p.evaluate("""()=>{Object.assign(document.querySelector('#featureDialog').dataset,{routeId:'api9',skillId:'chat2'});openFeature('cut.agent')}""")
 expect(box.locator('.hh-skills')).to_have_count(0)
 expect(box.locator('#featureMessage')).to_contain_text('请确认选择')
 assert 'Skill' not in box.inner_text()
 btn('确认选择').click()
 assert 'Skill' not in box.inner_text()
 btn('保存接口绑定').click()
 contains('步骤已保存')
 box.locator('#featureClose').click()
 for feature,n in [('cut.translate',41),('cut.vision',22),('cut.asr',21),('cut.title',25),('cut.tts',31),('cut.sfx.text',32)]:
  p.evaluate("()=>{document.querySelector('#featureDialog').dataset.routeId='api"+str(n)+"';openFeature('"+feature+"')}")
  btn('确认选择').click()
  assert 'Skill' not in box.inner_text(),feature
  if btn('取消').count():btn('取消').click()
  box.locator('#featureClose').click()
 p.evaluate("openFeature('cut.sfx.video')")
 expect(box.locator('[data-route=api34]').first).to_be_disabled()
 box.locator('[data-route=api33]').first.click()
 btn('保存模型配置').click()
 assert p.evaluate("calls.at(-1)[1].steps[0].primary.routeId")=='api33'
 assert p.evaluate("calls.at(-1)[1].featureId")=='cut.sfx.video'
 assert 'Skill' not in box.inner_text()
 assert not errors,errors
 print('R17-03 admin PASS',p.evaluate('calls.length'))
 b.close()

from pathlib import Path
from playwright.sync_api import sync_playwright, expect
import subprocess
temp=TemporaryDirectory(prefix='r17-03-')
d=Path(temp.name)
src=Path("apps/huahua-cut-ui")
for name in ["package.json","package-lock.json","tsconfig.json"]:
 shutil.copy2(src/name,d/name)
shutil.copytree(src/"src",d/"src")
subprocess.run([shutil.which('npm'),'ci','--offline','--ignore-scripts','--no-audit','--no-fund'],cwd=d,check=True)
subprocess.run(['node','node_modules/typescript/bin/tsc','--noEmit','-p','.'],cwd=d,check=True)
(d/'index.html').write_text('<!doctype html><meta charset="utf-8"><style>.agent{height:100vh}#root{max-width:360px}</style><div id="root"></div><script type="module" src="/test.tsx"></script>',encoding='utf8')
(d/'vite.config.mjs').write_text("""import react from '@vitejs/plugin-react';import path from 'node:path';export default {plugins:[react()],base:'./',resolve:{alias:{'@':path.resolve('src')}},build:{minify:false}}""")
(d/'test.tsx').write_text("""
import './src/styles.css';import './src/adaptive.css';import {createRoot} from 'react-dom/client';
import {AgentPanel} from './src/editor/AgentPanel';
import {useCut as store} from './src/lib/store';
import {api} from './src/lib/api';
const p={id:'proj',rev:1,script:'原稿',media:[{id:'v',kind:'video',name:'demo v',durationUs:30000000}],tracks:[{id:'t',kind:'video',main:true,clips:[{id:'c',startUs:0,durationUs:3000000}]}]};
const plan={featureId:'cut.copywrite',name:'智能粗剪',planId:'a',planName:'快剪',description:'保留对白',category:'访谈',selected:true,inputs:{script:'required',suggestion:'required',duration:'optional',sound:'optional',subtitle:'optional',voice:'optional'},rates:['cut.vision','cut.asr','cut.copywrite','cut.tts','cut.sfx.text'].map(featureId=>({featureId,micros:1e6,unit:'次'}))};
function catalog(price){return {configOwner:'u',groups:[],capabilities:[],version:'v'+price,release:{revision:price,version:'v'+price,plans:[
 {...plan,hash:'h'+price,pricing:{unit:'call',points:price}},
 {...plan,hash:'b',category:'混剪',planName:'混剪短片',planId:'b',inputs:{...plan.inputs,voice:'hidden'},pricing:{unit:'minute',points:3,basis:'output',rounding:'exact'}},
 {...plan,hash:'optional',category:'独立套餐',planId:'optional',planName:'组合套餐',pricing:{unit:'call',points:5,ttsExtraPoints:2,sfxExtraPoints:3}},
 {...plan,hash:'free',category:'体验',planId:'free',planName:'免费测试',pricing:{unit:'free',points:0}},
 {...plan,hash:'hidden',planName:'不可见',selected:false},
 {...plan,hash:'chat'+price,featureId:'cut.agent',name:'对话改片',planId:'chat',planName:'编辑',pricing:{unit:'call',points:price}}]}}}
window.calls=[];let price=10;
window.update=async value=>{price=value;await store.getState().refreshCatalog(true)};
window.store=store;window.balance=balance=>store.setState({cloud:{...store.getState().cloud,balance,balanceStatus:balance==null?"unknown":"ready"}});
Object.assign(api,{
 cloud:async()=>({...store.getState().cloud}),
 catalog:async()=>catalog(price),
 scriptExtract:async(name,data)=>({text:new TextDecoder().decode(Uint8Array.from(atob(data),c=>c.charCodeAt(0)))}),
 ops:async(id,ops)=>({project:{...p,rev:2,script:ops[0].args.script},history:{}}),
 taskProgress:async()=>({events:[],cursor:0}),
 taskQuote:async(id,hash,t,extras)=>{
 if(hash==='optional'){
 window.lastOptions=extras;
 const lines=[{kind:'plan',unit:'call',units:1,finalMicros:5e6},...extras.map(featureId=>({featureId,kind:'extra',unit:'call',units:1,finalMicros:featureId==='cut.tts'?2e6:3e6}))];
 return {lines,requestDigest:'test',quoteId:'optional',finalMicros:lines.reduce((sum,x)=>sum+x.finalMicros,0),expiresAt:'2099-01-01'}
 }
 calls.push(['quote',t]);return {requestDigest:'test',quoteId:'q',finalMicros:(window.next??price)*1e6,lines:[{unit:'次',units:1,finalMicros:(window.next??price)*1e6}],expiresAt:window.expired?'2000-01-01':'2099-01-01'}},
 taskConfirm:async(q,k,t)=>{calls.push(['confirm',t]);if(window.changeDuringConfirm)store.setState({cloud:{loggedIn:true,user:{id:'other'}}});return {taskId:'id'+calls.length,confirmedMicros:q.finalMicros}},
 runPublished:async(id,task,t)=>{calls.push(['run',t]);return {digest:'d',edit:t.selected?{actions:['trim','split','delete','move','subtitle','caption','volume','music','sfx','transition'].map(kind=>({kind,clipId:'c'}))}:{cuts:[{mediaId:'v',inUs:0,durationUs:1e6}],frameRanges:[{mediaId:'v',startUs:0,endUs:2e6,count:2}]},audioTracks:t.selected?[]:[{featureId:'cut.tts',startUs:0,durationUs:1e6,audio:'UklGRg=='},{featureId:'cut.sfx.text',startUs:1e6,durationUs:1e6,audio:'UklGRg=='}]}},
 applyPublished:async(id,task,d,t)=>{calls.push(['apply',t]);return {revision:3}}
});
store.setState({catalog:catalog(10),cloud:{loggedIn:true,user:{id:'u'},balance:30},project:p,selection:['c'],clients:{codex:Date.now()},agentTab:'rough',agentOpen:true});
createRoot(document.querySelector('#root')).render(<AgentPanel/>)
""",encoding="utf8")
subprocess.run(['node','node_modules/vite/bin/vite.js','build','--logLevel','error'],cwd=d,check=True)
with sync_playwright() as pw:
 b=pw.chromium.launch(headless=True)
 page=b.new_page(viewport={'width':360,'height':920})
 page.set_default_timeout(2300)
 errors=[]
 page.on("pageerror",lambda e:errors.append(str(e)))
 def route(r):
  file=d/'dist'/(r.request.url.split('localhost:9898/')[-1] or 'index.html')
  if file.is_file() and r.request.url.startswith('http://localhost:9898/'):return r.fulfill(path=str(file))
  r.abort()
 page.route('**/*',route)
 page.goto('http://localhost:9898/')
 page.wait_for_timeout(300)
 print(errors)
 btn=lambda s:page.get_by_role('button',name=s,exact=True)
 body=page.locator('body')
 def contains(s):expect(body).to_contain_text(s)
 contains('Codex');contains('1 个 MCP');contains('10 积分/次');contains('3 积分/分钟');contains('保留对白')
 assert '不可见' not in body.inner_text()
 contains('免费测试');contains('组合套餐');contains('5 积分/次')
 page.locator('[data-plan-id=optional]').click()
 page.locator('textarea').last.fill('分镜')
 checks=page.locator('fieldset input[type=checkbox]')
 expect(checks).to_have_count(2)
 for i in range(2):expect(checks.nth(i)).not_to_be_checked()
 for flags,amount in [((False,False),5),((True,False),7),((False,True),8),((True,True),10)]:
  for i,flag in enumerate(flags):checks.nth(i).set_checked(flag)
  expect(btn('开始粗剪 · '+str(amount)+' 积分')).to_be_enabled()
  assert ('剧本文本（配音服务）' in body.inner_text())==flags[0]
  assert ('镜头描述（音效服务）' in body.inner_text())==flags[1]
  assert page.evaluate('calls.length===0 && !window.lastOptions')
  btn('开始粗剪 · '+str(amount)+' 积分').click()
  contains('已确认任务 · '+str(amount)+' 积分')
  assert page.evaluate('lastOptions')==[v for i,v in enumerate(['cut.tts','cut.sfx.text']) if flags[i]]
  page.reload()
  page.locator('[data-plan-id=optional]').click()
  page.locator('textarea').last.fill('分镜')
 btn('返回').click()
 btn('混剪').click()
 page.locator('[data-plan-id=b]').click()
 expect(page.locator('fieldset select')).to_have_count(3)
 btn('返回').click();btn('访谈').click()
 page.locator('[data-plan-id=a]').click()
 page.locator('textarea').last.fill('')
 btn('开始粗剪 · 10 积分').click();contains('请填写剪辑建议')
 script=page.locator('textarea').first
 script.fill('新剧本')
 page.locator('input[type=file]').set_input_files({'name':'sample.txt','mimeType':'text/plain','buffer':'合成文字'.encode()})
 expect(script).to_have_value('合成文字')
 page.locator('textarea').last.fill('保留对白')
 for i in range(4):page.locator('fieldset select').nth(i).select_option(index=1)
 btn('开始粗剪 · 10 积分').click()
 contains('此方案固定包含配音')
 assert page.evaluate("calls.length")==0
 page.locator('fieldset select').nth(1).select_option(index=2)
 btn('返回').click();page.locator('[data-plan-id=a]').click()
 expect(script).to_have_value('合成文字')
 contains('剧本文本（配音服务）');contains('镜头描述（音效服务）')
 assert page.evaluate("store.getState().project.script")=='原稿'
 page.evaluate('update(17)')
 contains('17 积分/次')
 expect(btn('开始粗剪 · 10 积分')).to_have_count(0)
 page.locator('[data-plan-id=a]').click();page.locator('textarea').last.fill('复核')
 page.locator('textarea').first.fill('合成文字')
 page.locator('fieldset select').nth(1).select_option(index=2)
 page.evaluate('balance(1)')
 contains('余额不足');expect(btn('开始粗剪 · 17 积分')).to_be_disabled()
 page.evaluate('balance(30);window.expired=true')
 btn('开始粗剪 · 17 积分').click()
 contains('价格已失效')
 assert page.evaluate("calls.every(x=>x[0]==='quote')")
 page.evaluate('window.expired=false')
 btn('开始粗剪 · 17 积分').click()
 contains('建议补帧复核');expect(page.locator('.r17-wizard audio')).to_have_count(2)
 a=page.evaluate('calls')
 assert a[-1][1]==a[-2][1]==a[-3][1] and a[-1][1]['revision']==2
 btn('补帧复核').click();btn('开始补帧 · 17 积分').click()
 assert page.evaluate('calls.at(-1)[1].frameRanges[0].count')==2
 btn('对话').click();contains('17 积分/次')
 page.locator('[aria-label="本轮改片指令"]').fill('将选中片段移到第1秒')
 page.evaluate('window.next=19')
 before=page.evaluate("calls.filter(x=>x[0]==='confirm').length")
 btn('发送 · 17 积分').click()
 contains('价格已变化')
 assert page.evaluate("calls.filter(x=>x[0]==='confirm').length")==before
 btn('发送 · 19 积分').click()
 page.evaluate('window.next=undefined')
 expect(page.locator('[aria-label="改片动作预览"] li')).to_have_count(10)
 btn('确认应用到时间线').click()
 assert page.evaluate('calls.at(-1)[1].selected[0]')=='c'
 expect(page.locator('.agent-tabs button')).to_have_count(2)
 assert not any(s in body.inner_text() for s in ['AI 声音设计','确认报价','获取当前项目报价'])
 assert not errors,errors
 page.evaluate("store.setState({clients:{}})")
 contains('未连接')
 page.set_viewport_size({'width':280,'height':700})
 btn('智能粗剪').click()
 page.locator('[data-plan-id=a]').click()
 page.locator('textarea').last.fill('变更前')
 before=page.evaluate("calls.filter(x=>x[0]==='run').length")
 page.evaluate("apiChange=>{window.changeDuringConfirm=true}")
 btn('开始粗剪 · 17 积分').click()
 page.wait_for_timeout(100)
 assert page.evaluate("calls.filter(x=>x[0]==='run').length")==before
 assert not errors,errors
 print('R17-03 client PASS',page.evaluate('calls.map(x=>x[0])'))
 b.close()
temp.cleanup()
