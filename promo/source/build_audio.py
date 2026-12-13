import json, numpy as np, soundfile as sf
S='/tmp/claude-0/s/143711368837/scratchpad/'
SR=44100
script=json.load(open(S+'script.json')); dur=json.load(open(S+'vo/dur.json'))
BPM=128; B=60/BPM
# ---- timeline: snap scene starts to half-beats for musical cuts
gap={'launch':0.55,'nums':0.25,'only':0.45,'how':0.35,'effect':0.4,'cta':0.45}
t=0.1; scenes=[]
def snap(x): return round(x/(B/2))*(B/2)
for k,txt in script:
    st=snap(t)
    if k=='launch': st=snap(t+0.4)
    vo=st+(0.15 if k!='hook' else 0.1)
    scenes.append(dict(id=k,text=txt,start=st,vo=vo,vodur=dur[k]))
    t=vo+dur[k]+gap.get(k,0.12)
for i,s in enumerate(scenes):
    s['end']=scenes[i+1]['start'] if i+1<len(scenes) else s['vo']+s['vodur']+3.2
TOTAL=scenes[-1]['end']
json.dump(dict(total=TOTAL,bpm=BPM,scenes=scenes),open(S+'video/timeline.json','w'),ensure_ascii=False,indent=1)
print('total',TOTAL); [print(s['id'],round(s['start'],2),round(s['end'],2)) for s in scenes]
N=int(TOTAL*SR)+SR
mus=np.zeros(N); fx=np.zeros(N); rng=np.random.default_rng(7)
def add(buf,x,at,g=1.0):
    i=int(at*SR); 
    if i<0: x=x[-i:]; i=0
    n=min(len(x),N-i); buf[i:i+n]+=x[:n]*g
def env(n,a,d):
    e=np.ones(n); ai=int(a*SR); 
    if ai>0: e[:ai]=np.linspace(0,1,ai)
    tt=np.arange(n)/SR; return e*np.exp(-tt/d)
def kick():
    n=int(0.45*SR); tt=np.arange(n)/SR; f=45+110*np.exp(-tt*28)
    ph=2*np.pi*np.cumsum(f)/SR; x=np.sin(ph)*np.exp(-tt*6.5); x[:200]+=rng.normal(0,0.3,200)*np.linspace(1,0,200); return np.tanh(x*1.6)
def hat(open_=False):
    n=int((0.18 if open_ else 0.05)*SR); x=rng.normal(0,1,n); x=np.diff(np.diff(x,prepend=0),prepend=0)
    return x*np.exp(-np.arange(n)/SR/(0.06 if open_ else 0.012))*0.25
def clap():
    n=int(0.25*SR); x=rng.normal(0,1,n); x=np.convolve(x,np.ones(4)/4,'same'); e=np.exp(-np.arange(n)/SR/0.07)
    for o in (0.0,0.011,0.022): e[int(o*SR):int(o*SR)+300]+=0.6
    return x*e*0.35
def note(f,length,kind='pluck',vol=1.0):
    n=int(length*SR); tt=np.arange(n)/SR
    if kind=='pluck':
        x=sum(np.sin(2*np.pi*f*h*tt+h)/h for h in (1,2,3,4))*np.exp(-tt*9)
    elif kind=='bass':
        x=np.tanh(2.2*(np.sin(2*np.pi*f*tt)+0.4*np.sin(4*np.pi*f*tt)))*np.minimum(1,tt*80)*np.exp(-tt*1.2)
    elif kind=='pad':
        x=sum(np.sin(2*np.pi*f*(1+d)*tt) for d in (-0.004,0,0.005))/3*np.minimum(1,tt/0.4)*np.minimum(1,(length-tt)/0.5).clip(0)
    elif kind=='bell':
        x=(np.sin(2*np.pi*f*tt)+0.5*np.sin(2*np.pi*f*2.76*tt)*np.exp(-tt*6)+0.25*np.sin(2*np.pi*f*5.4*tt)*np.exp(-tt*10))*np.exp(-tt*2.2)
    return x*vol
def mf(m): return 440*2**((m-69)/12)
chords=[(57,[57,60,64]),(53,[53,57,60]),(48,[48,52,55,60]),(55,[55,59,62])]  # Am F C G
def whoosh(len_=0.7,up=True):
    n=int(len_*SR); x=rng.normal(0,1,n); tt=np.arange(n)/SR
    # moving band via one-pole lowpass sweep
    fc=np.linspace(300,6000,n) if up else np.linspace(6000,300,n)
    a=np.exp(-2*np.pi*fc/SR); y=np.zeros(n); p=0
    for i in range(n): p=(1-a[i])*x[i]+a[i]*p; y[i]=p
    e=np.sin(np.pi*tt/len_)**2
    return y*e*1.4
def impact():
    n=int(1.6*SR); tt=np.arange(n)/SR; f=38+60*np.exp(-tt*8)
    x=np.sin(2*np.pi*np.cumsum(f)/SR)*np.exp(-tt*2.2); nz=rng.normal(0,1,n)*np.exp(-tt*12)*0.4
    return np.tanh((x+nz)*1.5)*0.9
def riser(length):
    n=int(length*SR); tt=np.arange(n)/SR; f=200*2**(tt/length*3)
    x=np.sin(2*np.pi*np.cumsum(f)/SR)*0.25+rng.normal(0,1,n)*0.15*(tt/length)
    return x*(tt/length)**2
def sonic_logo(at,vol=1.0):
    # 花花 signature: three bright bells + playful upward glide "喵"
    for i,(m,dt) in enumerate([(88,0),(91,0.13),(96,0.26)]):
        add(fx,note(mf(m),1.8,'bell',0.35),at+dt,vol)
    n=int(0.55*SR); tt=np.arange(n)/SR
    f=np.interp(tt,[0,0.12,0.3,0.55],[620,1180,980,700])*(1+0.02*np.sin(2*np.pi*7*tt))
    ph=2*np.pi*np.cumsum(f)/SR; x=(np.sin(ph)+0.35*np.sin(2*ph)+0.15*np.sin(3*ph))*np.sin(np.pi*tt/0.55)**1.5*0.22
    add(fx,x,at+0.45,vol)
sc={s['id']:s for s in scenes}
drop=sc['launch']['start']; bd=sc['effect']['start']; cta=sc['cta']['start']
# intro tension (hook): ticking + sub pulse + riser
nb=int(drop/B)+1
for i in range(nb):
    bt=i*B
    if bt<drop-0.05:
        add(mus,hat(),bt,1.0); add(mus,hat(),bt+B/2,0.6)
        add(mus,note(mf(33),B*0.9,'bass',0.35),bt)
add(fx,riser(drop),0,0.9)
add(fx,impact(),drop,1.0); sonic_logo(drop+0.1,1.0)
# main groove from drop to breakdown, and again for cta
def groove(a,b,full=True):
    i=0; bt=a
    while bt<b-0.01:
        bar=int(i//4); ch=chords[bar%4]; beat=i%4
        add(mus,kick(),bt,0.9)
        add(mus,hat(True),bt+B/2,0.7)
        if beat in (1,3): add(mus,clap(),bt,0.8)
        add(mus,note(mf(ch[0]-12),B*0.95,'bass',0.32),bt)
        if full:
            for s16 in range(4):
                m=ch[1][(i*4+s16)%len(ch[1])]+12
                add(mus,note(mf(m),0.25,'pluck',0.08),bt+s16*B/4)
        if beat==0: add(mus,note(mf(ch[1][0]),B*4,'pad',0.06),bt); add(mus,note(mf(ch[1][-1]),B*4,'pad',0.05),bt)
        i+=1; bt+=B
groove(drop,bd,True)
# breakdown pads (effect)
bt=bd; i=0
while bt<cta-0.01:
    ch=chords[(i)%4]
    for m in ch[1]: add(mus,note(mf(m),B*4+0.6,'pad',0.07),bt)
    add(mus,note(mf(ch[0]-12),B*4,'pad',0.12),bt); i+=1; bt+=B*4
add(fx,riser(cta-bd),bd,0.6)
add(fx,impact(),cta,1.0); sonic_logo(cta+3.05,1.2)
groove(cta,TOTAL-1.2,True)
for m in [57,60,64,69]: add(mus,note(mf(m),2.6,'pad',0.08),TOTAL-1.6)
# transition whooshes
for s in scenes[1:]:
    if s['id'] in ('launch','cta'): continue
    add(fx,whoosh(0.5),s['start']-0.3,0.35)
# sidechain-ish duck on kick for pads is implicit; music ducking under VO
voice=np.zeros(N)
for s in scenes:
    x,sr=sf.read(S+f"vo/{s['id']}.wav")
    if sr!=SR:
        idx=np.arange(0,len(x),sr/SR); x=np.interp(idx,np.arange(len(x)),x)
    add(voice,x,s['vo'])
venv=np.convolve((np.abs(voice)>0.01).astype(float),np.ones(int(0.25*SR))/int(0.25*SR),'same').clip(0,1)
duck=1-0.68*venv
mix=mus*0.55*duck+fx*0.6*(1-0.65*venv)+voice*1.15
mix=mix/np.max(np.abs(mix))*0.95
sf.write(S+'video/mix.wav',np.stack([mix,mix],1)[:int(TOTAL*SR)],SR)
print('ok')
