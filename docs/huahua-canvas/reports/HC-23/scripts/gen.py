import json,glob,re,collections
S='/tmp/claude-0/s/167953626408/scratchpad'
inv=json.load(open(S+'/par/inv.json'))
def texts(s):
    t=set()
    for f in glob.glob(f'{S}/out/{s}/**/_*.json',recursive=True):
        for r in json.load(open(f)):
            for x in r.get('text',[])+r.get('add',[]):t.add(re.sub(r'影策画布|影策|花花画布','B',re.sub(r'^\[[\w-]+\] ','',x)))
    return t
U,H=texts('up'),texts('hh')
def hit(l,T):
    l=re.sub(r'影策画布|影策|花花画布','B',l)
    if l in T:return True
    if '${' in l or '{{' in l:
        p=re.compile('^'+'.*'.join(re.escape(x) for x in re.split(r'\$\{[^}]*\}|\{\{[^}]*\}\}',l))+'$')
        return any(p.match(x) for x in T)
    return False
o=[];c=collections.Counter()
for kind in ['弹窗','确认框','右键菜单','下拉菜单']:
    for adm in (False,True):
        rs=[r for r in inv if r['kind']==kind and r['file'].startswith('pages/admin')==adm]
        if not rs:continue
        o.append(f"\n### {kind}（{'运维页' if adm else '用户端'}，{len(rs)} 项）\n\n| 名称 | 源文件 | 源码 | 两边实际打开 |\n| --- | --- | --- | --- |")
        for r in sorted(rs,key=lambda r:r['file']):
            v='变量' in r['label'] or '无标题' in r['label']
            a,b=(None,None) if v else (hit(r['label'],U),hit(r['label'],H))
            st='—（标题是变量，按文件看）' if v else '✅' if a and b else '仅上游' if a else '仅花花' if b else '未触发'
            c[(('运维' if adm else '用户')+kind,'同源' if r['same'] else '花花改过',st)]+=1
            o.append(f"| {r['label'].replace('|','/')[:60]} | `{r['file']}` | {'与上游相同' if r['same'] else '花花改过'} | {st} |")
open(S+'/par/dialogs.md','w').write('\n'.join(o))
for k,v in sorted(c.items()):print(k,v)
print('仅一边:');
for r in inv:
    if '变量' in r['label'] or '无标题' in r['label']:continue
    a,b=hit(r['label'],U),hit(r['label'],H)
    if a!=b:print('  ','上' if a else '花',r['kind'],r['label'],r['file'],r['same'])
