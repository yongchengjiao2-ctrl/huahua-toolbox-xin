import os, subprocess as sp,json,pathlib,tempfile
from playwright.sync_api import sync_playwright
import sys
# python docs/huahua-cut/sfx/smoke.py path/to/cut-engine.exe
engine=pathlib.Path(sys.argv[1]).resolve(strict=True)
root=pathlib.Path(__file__).resolve().parents[3]
td=tempfile.TemporaryDirectory()
d=pathlib.Path(td.name)
wav=d/'木门重关.wav'
sp.run(['ffmpeg','-loglevel','error','-f','lavfi','-i','sine=frequency=600:duration=2',str(wav)],check=True)
idx=d/'index.json'
idx.write_text(json.dumps(dict(RootPath=str(d),Items=[dict(Name=wav.name,FullPath=str(wav),SourceRoot=str(d),RelativePath=wav.name,Extension='.wav',Kind='音效',DurationSeconds=2)])),encoding='utf8')
env=dict(os.environ,HUAHUA_AUDIO_INDEX_PATH=str(idx),HUAHUA_CUT_CLOUD_URL='http://127.0.0.1:9',LOCALAPPDATA=str(d),APPDATA=str(d))
proc=sp.Popen([str(engine),'--data',str(d),'--addr','127.0.0.1:0','--ui',str(root/'apps/huahua-cut-ui/dist'),'--watch-stdin'],stdin=sp.PIPE,stdout=sp.PIPE,env=env,creationflags=sp.CREATE_NO_WINDOW)
try:
 url=proc.stdout.readline().decode().strip().split()[-1]
 with sync_playwright() as pw:
  b=pw.chromium.launch();p=b.new_page(viewport=dict(width=1500,height=960));p.set_default_timeout(15000)
  p.on('pageerror',lambda e:print(str(e)[:80]))
  token=(d/'mcp-token').read_text().strip()
  r=p.request.post(url+'/api/cut/projects',headers={'X-Cut-Token':token},data={'name':'验收样片','ratio':'16:9'})
  assert r.ok,r.status
  p.goto(url+'/?splash=0&token='+token)
  try:
   click=lambda x:p.get_by_text(x,exact=True).first.click()
   click('验收样片');click('音乐音效');click('音效')
   p.get_by_label('搜索音效').fill('木门 重关 /金属')
   p.get_by_text('木门重关',exact=False).first.click()
   click('试听选段')
   p.locator('.sfx-picker').get_by_text('停止',exact=True).first.click()
   pid=r.json()['id']
   def get():
    return p.request.get(url+'/api/cut/projects/'+pid,headers={'X-Cut-Token':token}).json()['project']
   assert not get()['media']
   click('对齐播放头 ↵')
   p.wait_for_timeout(800)
   assert any(t.get('audioRole')=='sfx' and len(t['clips'])==1 for t in get()['tracks'])
   with p.expect_response(lambda x:x.url.endswith('/undo')) as res:
    p.locator('button[title^=撤销]').first.click()
   assert res.value.ok and not any(t.get('audioRole')=='sfx' for t in get()['tracks'])
   with p.expect_response(lambda x:x.url.endswith('/redo')) as res:
    p.keyboard.press('Control+Shift+z')
   assert res.value.ok and any(t.get('audioRole')=='sfx' for t in get()['tracks'])
   print('PASS search, preview, no import, place, undo, redo')
  finally:


   b.close()
finally:
 proc.stdin.close()
 try:proc.wait(timeout=3)
 except:proc.terminate();proc.wait()
 td.cleanup()
