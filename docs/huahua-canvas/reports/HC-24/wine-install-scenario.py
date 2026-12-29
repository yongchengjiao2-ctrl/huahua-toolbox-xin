# HC-24 安装流程实跑脚本（留档）：路径写死在当时的临时目录，需要 Wine、旧版 payload 和 .NET 8 编译的安装/卸载程序
import subprocess as sp, os, json, time, hashlib, shutil, sys, urllib.request, uuid, zipfile, signal
S='/tmp/claude-0/s/730064427084/scratchpad'; WP=S+'/wine2'
INST=WP+'/drive_c/花花 测试/HuahuaToolbox'; LOC=WP+'/drive_c/users/root/AppData/Local/HuahuaToolboxV6'
os.environ['DISPLAY']=':77'; bad=0
def ck(ok,t):
    global bad; print(('✅ ' if ok else '❌ ')+t,flush=True); bad+=not ok; return ok
def wine(*a,cwd=None,bg=False):
    e=dict(os.environ,WP=WP); f=sp.Popen if bg else sp.run
    kw=dict(cwd=cwd,env=e,stdout=sp.DEVNULL if bg else sp.PIPE,stderr=sp.STDOUT)
    return f([S+'/w.sh',*a],**kw)
def setup(zipf,*x):
    r=wine(S+'/n8/Setup/out/Setup.exe','--silent','--with-shortcuts','--payload-zip','Z:'+zipf,*x); return r.returncode,r.stdout.decode('utf8','replace').strip()
B='http://127.0.0.1:18793'
def http(m,p,b=None,tok=None,raw=None,ct='application/json'):
    h={}
    if tok: h['Cookie']='huahua_canvas_token='+tok; h['Authorization']='Bearer '+tok
    d=raw if raw is not None else (json.dumps(b).encode() if b is not None else None)
    if d is not None: h['Content-Type']=ct
    try: r=urllib.request.build_opener(urllib.request.ProxyHandler({})).open(urllib.request.Request(B+p,d,h,method=m),timeout=40); c=r.status
    except urllib.error.HTTPError as e: r=e; c=e.code
    t=r.read()
    try: return c,json.loads(t)
    except Exception: return c,t
def start():
    p=wine('core-engine.exe','--mode','local','--addr','127.0.0.1:18793','--data-dir',r'C:\users\root\AppData\Local\HuahuaToolboxV6\data','--web-dir','ui','--admin-dir','admin',cwd=INST,bg=True)
    for _ in range(80):
        try:
            if http('GET','/yingce-canvas/api/health')[0]==200: return p
        except Exception: pass
        time.sleep(.5)
    raise SystemExit('引擎没起来')
def procs():
    n=0
    for d in os.listdir('/proc'):
        if d.isdigit():
            try:
                c=open(f'/proc/{d}/cmdline').read()
                if ('core-engine.exe' in c or 'yingce-engine.exe' in c) and WP in open(f'/proc/{d}/environ').read(): n+=1
            except Exception: pass
    return n
def killall():
    for d in os.listdir('/proc'):
        if d.isdigit():
            try:
                c=open(f'/proc/{d}/cmdline').read()
                if ('core-engine.exe' in c or 'yingce-engine.exe' in c) and WP in open(f'/proc/{d}/environ').read(): os.kill(int(d),15)
            except Exception: pass
    time.sleep(2)
def tree(root):
    o={}
    for r,_,fs in os.walk(root):
        for f in fs: p=os.path.join(r,f); o[os.path.relpath(p,root)]=hashlib.sha256(open(p,'rb').read()).hexdigest()
    return o
def look(tok,rid,want,label):
    c,j=http('GET','/yingce-canvas/api/canvas-projects/hc24',tok=tok); nodes={n['id']:n for n in j['data']['project']['nodes']}
    ck(c==200 and nodes.get('t1',{}).get('metadata',{}).get('content')=='升级前写的文字' and 'i1' in nodes,f'{label}：画布的文字、图片节点都在（{len(nodes)} 个节点）')
    c,d=http('GET',f'/yingce-canvas/api/resources/{rid}/file',tok=tok); ck(c==200 and isinstance(d,bytes) and hashlib.sha256(d).hexdigest()==want,f'{label}：图片文件内容一致')
killall(); shutil.rmtree(WP,ignore_errors=True); os.makedirs(WP)
wine('wineboot','-i')
print('== 1 全新安装已发布的 6.9.18',flush=True); print(setup(S+'/rel/payload-6918.zip','--install-dir',r'C:\花花 测试\HuahuaToolbox'))
ck(os.path.isdir(INST+'/tools/yingce-host'),'旧版带有 tools/yingce-host')
start()
c,j=http('POST','/api/v1/auth/register',{'username':'hc24','password':'Hc24-pass-2026','displayName':'老用户'}); tok=j['accessToken']
img=open('/home/user/huahua-toolbox-xin/apps/workspace-ui/public/brand/huahua-about-512.png','rb').read(); want=hashlib.sha256(img).hexdigest(); bd=uuid.uuid4().hex
raw=(f'--{bd}\r\nContent-Disposition: form-data; name="kind"\r\n\r\nimage\r\n--{bd}\r\nContent-Disposition: form-data; name="file"; filename="a.png"\r\nContent-Type: image/png\r\n\r\n').encode()+img+f'\r\n--{bd}--\r\n'.encode()
c,j=http('POST','/yingce-canvas/api/resources',raw=raw,ct='multipart/form-data; boundary='+bd,tok=tok); rid=j['data']['resource']['id']; key='resource:'+rid
now='2026-12-27T00:00:00.000Z'
c,j=http('PUT','/yingce-canvas/api/assets/as1',{'asset':{'id':'as1','kind':'image','title':'小猫','coverUrl':'','tags':[],'category':'other','source':'upload','createdAt':now,'updatedAt':now,'data':{'dataUrl':'','storageKey':key,'width':512,'height':512,'bytes':len(img),'mimeType':'image/png'}}},tok); ck(c==200,f'旧版存入素材 {c} {str(j)[:150]}')
c,j=http('PATCH','/yingce-canvas/api/canvas-projects/hc24/operations',{'mutationId':'m1','operations':[{'type':'create_canvas','id':'hc24','patch':{'title':'旧版画布'}},{'type':'create_node','node':{'id':'t1','type':'text','title':'文本','position':{'x':0,'y':0},'width':300,'height':200,'metadata':{'content':'升级前写的文字'}}},{'type':'create_node','node':{'id':'i1','type':'image','title':'图片','position':{'x':400,'y':0},'width':300,'height':300,'metadata':{'content':'','storageKey':key,'assetId':'as1'}}}]},tok); ck(c==200,f'旧版建画布 {c} {str(j)[:150]}')
look(tok,rid,want,'旧版')
os.makedirs(INST+'/用户画布导出'); open(INST+'/用户画布导出/我的画布.json','w').write('a'); open(INST+'/tools/yingce-host/我的笔记.txt','w').write('b')
for p in ('webview-profile/EBWebView/Default/IndexedDB/x/1.ldb','webview-profile/EBWebView/Default/Local Storage/1.log','webview-profile/EBWebView/Default/Code Cache/js/1','yingce-personal-data/yingce.db'):
    os.makedirs(os.path.dirname(LOC+'/'+p),exist_ok=True); open(LOC+'/'+p,'w').write(p)
print('== 2 程序运行中直接升级',flush=True); ck(procs()>0,'升级前旧程序正在运行')
r=setup(S+'/wt/build/stage/payload.zip'); print(r); ck(r[0]==0 and 'upgrade=True' in r[1],'升级成功'); ck(procs()==0,'旧的 core-engine、yingce-engine 已停掉')
left=sorted(tree(INST+'/tools/yingce-host')); ck(left==['我的笔记.txt'],f'tools/yingce-host 只剩用户自己放的文件：{left}')
ck(os.path.exists(INST+'/用户画布导出/我的画布.json'),'安装目录里用户自己的文件保留')
ck(all(os.path.exists(LOC+'/webview-profile/EBWebView/Default/'+p) for p in('IndexedDB/x/1.ldb','Local Storage/1.log')) and not os.path.exists(LOC+'/webview-profile/EBWebView/Default/Code Cache'),'浏览器资料保留，只清脚本缓存'); ck(os.path.exists(LOC+'/yingce-personal-data/yingce.db'),'旧版影策数据保留')
def verify(l):
    m=[x.split('  ',1) for x in open(INST+'/managed-files.sha256',encoding='utf8').read().split('\n') if x.strip()]
    ck(all(hashlib.sha256(open(INST+'/'+n.strip(),'rb').read()).hexdigest()==h for h,n in m),f'{l}：清单 {len(m)} 个文件逐个校验一致')
verify('升级后'); start(); look(tok,rid,want,'升级后')
for _ in range(20):
    h=http('GET','/api/v1/yingce/canvas-health')[1]
    if h.get('ok'): break
    time.sleep(1)
ck(h.get('ok') and h.get('agent'),f'升级后画布引擎健康、官方模型已同步：{h}')
n=len(http('GET','/yingce-canvas/api/model-catalog',tok=tok)[1]['data'].get('models',[]) or []) ; c,j=http('GET','/yingce-canvas/api/model-catalog',tok=tok); ck('gpt-image-1' in json.dumps(j),'升级后画布里有官方模型')
rev=http('GET','/yingce-canvas/api/canvas-projects/hc24',tok=tok)[1]['data']['project']['revision']
c,j=http('PATCH','/yingce-canvas/api/canvas-projects/hc24/operations',{'mutationId':'m2','baseRevision':rev,'operations':[{'type':'create_node','node':{'id':'t2','type':'text','title':'新','position':{'x':0,'y':500},'width':300,'height':200,'metadata':{'content':'升级后新写的'}}}]},tok); ck(c==200,f'升级后能继续编辑老画布 {c} {str(j)[:120]}')
killall()
print('== 3 损坏的安装包',flush=True); d0,i0=tree(LOC),tree(INST)
zi=zipfile.ZipFile(S+'/wt/build/stage/payload.zip'); zo=zipfile.ZipFile(S+'/bad.zip','w',zipfile.ZIP_STORED)
for x in ('managed-files.sha256','ui/app.css'): zo.writestr(x,zi.read(x)+(b' ' if x=='ui/app.css' else b''))
zo.close(); r=setup(S+'/bad.zip'); ck(r[0]!=0,'拒绝安装，返回码 '+str(r[0])); ck(tree(LOC)==d0 and tree(INST)==i0,'程序和用户数据一个字节没变')
r=setup(S+'/wt/build/stage/payload.zip','--install-dir','C:\\'+'长'*90); ck(r[0]!=0 and not os.path.exists(WP+'/drive_c/'+'长'*90),'安装目录过长：动手之前就拒绝')
print('== 4 同版本修复安装',flush=True); os.remove(INST+'/ui/app.js'); r=setup(S+'/wt/build/stage/payload.zip'); print(r); ck(r[0]==0 and os.path.exists(INST+'/ui/app.js') and tree(LOC)==d0,'缺的文件补回，用户数据没变')
print('== 5 卸载',flush=True); r=wine(S+'/n8/Uninstall/out/Uninstall.exe','--silent','--target-dir',r'C:\花花 测试\HuahuaToolbox'); print(r.returncode,r.stdout.decode('utf8','replace').strip())
left=sorted(tree(INST)); ck(left==['tools/yingce-host/我的笔记.txt','用户画布导出/我的画布.json'],f'程序文件全部删除，只留用户自己的文件：{left}'); ck(tree(LOC)==d0,f'用户数据目录 {len(d0)} 个文件一个字节没变')
ln=[f for r_,_,fs in os.walk(WP+'/drive_c/users') for f in fs if f.endswith('.lnk')]; ck(not ln,f'快捷方式已删 {ln}'); time.sleep(3)
print('== 6 重新安装',flush=True); r=setup(S+'/wt/build/stage/payload.zip','--install-dir',r'C:\花花 测试\HuahuaToolbox'); ck(r[0]==0,'重装成功'); start(); look(tok,rid,want,'卸载重装后')
j=http('GET','/yingce-canvas/api/canvas-projects/hc24',tok=tok)[1]; ck('升级后新写的' in json.dumps(j,ensure_ascii=False),'卸载前最后的修改也在'); killall()
print('失败',bad)
