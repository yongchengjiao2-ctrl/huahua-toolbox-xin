import json,glob,re,sys,collections
S='/tmp/claude-0/s/167953626408/scratchpad/out'
theme,mode=sys.argv[1],sys.argv[2];filt=sys.argv[3] if len(sys.argv)>3 else '.'
def n(t):
    t=re.sub(r'影策画布|影策|Yingce|YINGCE|花花画布|HUAHUA|Huahua','<B>',t)
    t=re.sub(r'\d+[:/.-]\d+[\d:/.-]*|\d+','#',t); t=re.sub(r'[0-9a-f#]{12,}','ID',t); return t.strip()
def load(s):
    d=collections.OrderedDict()
    for f in sorted(glob.glob(f'{S}/{s}/{theme}/{mode}/_*.json')):
        for r in json.load(open(f)):
            k=r['k']+('~'+n(r['b']) if 'b' in r else ('~~buttons' if 'buttons' in r else ''))
            d[k]=r
    return d
u,h=load('up'),load('hh')
for k in list(u)+[x for x in h if x not in u]:
    if not re.search(filt,k):continue
    a,b=u.get(k),h.get(k)
    if a is None or b is None:
        if (a or b).get('miss') or (a or b).get('err'):continue
        print(f'## {k}: 只有{"上游" if a else "花花"}',(a or b).get('url') or '', str([x for x in (a or b).get('add',[])][:6])[:200]);continue
    f='buttons' if 'buttons' in a else 'add' if ('b' in a) else 'text'
    ta,tb=[n(x) for x in a.get(f,[])],[n(x) for x in b.get(f,[])]
    x=[t for t in dict.fromkeys(ta) if t not in tb];y=[t for t in dict.fromkeys(tb) if t not in ta]
    e=[t for t in b.get('errs',[]) ];e0=[t for t in a.get('errs',[])]
    ne=[t for t in e if n(t) not in map(n,e0)]
    ur=n(a.get('url')or'')!=n(b.get('url')or'')
    if x or y or ne or ur or a.get('err') or b.get('err'):
        print('##',k,f"url {a.get('url')} | {b.get('url')}" if ur else '',a.get('err',''),b.get('err',''))
        if x:print('  上游独有:',' ¦ '.join(t[:70] for t in x)[:900])
        if y:print('  花花独有:',' ¦ '.join(t[:70] for t in y)[:900])
        if ne:print('  花花报错:',ne[:5])
