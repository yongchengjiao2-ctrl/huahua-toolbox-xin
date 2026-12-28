
import json,glob,re,sys
S='/tmp/claude-0/s/167953626408/scratchpad/out';th=sys.argv[1]
def load(s):
    d={}
    for f in glob.glob(f'{S}/{s}/{th}/routes/_*.json'):
        for r in json.load(open(f)):d[r['k']]=r
    return d
nb=lambda t:re.sub(r'影策画布|影策|花花画布','B',t)
u,h=load('up'),load('hh')
for k in u:
    if k not in h or 'pos' not in u[k] or 'pos' not in h[k]:continue
    a={nb(t):v for t,v in u[k]['pos'].items()};b={nb(t):v for t,v in h[k]['pos'].items()}
    same=mv=0;ex=[]
    for t in a:
        if t not in b or len(a[t])!=len(b[t]) or re.search(r'分钟|刚刚',t):continue
        for p,q in zip(a[t],b[t]):
            if max(abs(p[i]-q[i]) for i in range(4))>6 or p[4:]!=q[4:]:mv+=1;ex.append((t[:18],p,q))
            else:same+=1
    print(f"{k:16} 一致 {same:4} 偏移 {mv:3}",ex[:3] if mv else '')
