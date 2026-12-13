import json,subprocess,numpy as np,soundfile as sf,mido,sys
sys.path.insert(0,'/tmp/claude-0/s/143711368837/scratchpad/v2')
from events import EV
from pedalboard import Pedalboard,Reverb,Compressor,Limiter,HighpassFilter,LowpassFilter,Gain,Chorus,Delay,HighShelfFilter,PeakFilter
V='/tmp/claude-0/s/143711368837/scratchpad/v2/'
SR=44100; TL=json.load(open(V+'timeline.json')); TL['ev']=EV; json.dump(TL,open(V+'timeline.json','w'),ensure_ascii=False,indent=1)
SC={s['id']:s for s in TL['scenes']}; T0=TL['T0']; TOT=TL['total']; B=0.5; N=int((TOT+3)*SR)
rng=np.random.default_rng(3)
def z(): return np.zeros(N)
def add(buf,x,at,g=1.0):
    i=int(round(at*SR)); 
    if i<0: x=x[-i:]; i=0
    n=min(len(x),N-i)
    if n>0: buf[i:i+n]+=x[:n]*g
def mf(m): return 440*2**((m-69)/12)
tt=lambda d: np.arange(int(d*SR))/SR
# ---------------- drums ----------------
def kick():
    t=tt(0.5); f=48+140*np.exp(-t*35); x=np.sin(2*np.pi*np.cumsum(f)/SR)*np.exp(-t*7)
    cl=rng.normal(0,1,len(t))*np.exp(-t*300)*0.5; return np.tanh((x+cl)*2.2)*0.9
def snare():
    t=tt(0.4); n=rng.normal(0,1,len(t)); n=n-np.convolve(n,np.ones(6)/6,'same')
    body=np.sin(2*np.pi*190*t)*np.exp(-t*25)*0.6; return (n*np.exp(-t*14)*0.5+body)
def clap():
    t=tt(0.35); n=rng.normal(0,1,len(t)); n=n-np.convolve(n,np.ones(3)/3,'same'); e=np.exp(-t*16)
    for o in (0,0.009,0.019): i=int(o*SR); e[i:i+250]+=0.8
    return n*e*0.45
def hat(o=False):
    t=tt(0.25 if o else 0.06); n=rng.normal(0,1,len(t)); n=np.diff(n,prepend=0); n=np.diff(n,prepend=0)
    return n*np.exp(-t*(14 if o else 70))*0.12
def crash():
    t=tt(2.5); n=rng.normal(0,1,len(t)); n=np.diff(n,prepend=0); return n*np.exp(-t*1.6)*0.25
def impact():
    t=tt(2.5); f=34+80*np.exp(-t*6); x=np.sin(2*np.pi*np.cumsum(f)/SR)*np.exp(-t*1.5)
    n=rng.normal(0,1,len(t)); n=np.convolve(n,np.ones(30)/30,'same')*np.exp(-t*5)*1.5
    return np.tanh((x+n)*1.8)
def tom(f0):
    t=tt(0.4); f=f0*(1+0.5*np.exp(-t*20)); return np.sin(2*np.pi*np.cumsum(f)/SR)*np.exp(-t*8)*0.7
# ---------------- synths ----------------
def saw(f,t,det=0):
    return 2*((f*(1+det)*t)%1)-1
def supersaw(midis,d,vol=1.0):
    t=tt(d); x=np.zeros(len(t))
    for m in midis:
        for dd in (-0.012,-0.006,0,0.006,0.012): x+=saw(mf(m),t+rng.random(),dd)
    e=np.minimum(1,t/0.01)*np.minimum(1,(d-t)/0.05).clip(0); return x*e*vol/ (5*len(midis))
def subbass(m,d):
    t=tt(d); x=np.sin(2*np.pi*mf(m)*t)+0.25*np.tanh(3*np.sin(2*np.pi*mf(m)*t))
    return x*np.minimum(1,t/0.005)*np.minimum(1,(d-t)/0.03).clip(0)*0.55
def pluck(m,d=0.35,vol=1):
    t=tt(d); f=mf(m); x=sum(np.sin(2*np.pi*f*h*t)*np.exp(-t*(6+h*3))/h for h in (1,2,3,4,5)); return x*vol
def bell(m,d=2.0,vol=1):
    t=tt(d); f=mf(m); return (np.sin(2*np.pi*f*t)+.5*np.sin(2*np.pi*f*2.76*t)*np.exp(-t*5)+.3*np.sin(2*np.pi*f*5.4*t)*np.exp(-t*9))*np.exp(-t*2)*vol
def noise_sweep(d,f0,f1,vol=1):
    n=int(d*SR); x=rng.normal(0,1,n); fc=np.geomspace(f0,f1,n); a=np.exp(-2*np.pi*fc/SR); y=np.zeros(n); p=0.0
    for i in range(n): p=(1-a[i])*x[i]+a[i]*p; y[i]=p
    return y*np.sin(np.pi*np.arange(n)/n)**2*vol*3
def riser(d,vol=1):
    t=tt(d); f=180*2**(t/d*3.5); x=supersaw([0],d)*0  # placeholder
    s=np.sin(2*np.pi*np.cumsum(f)/SR)*0.3+noise_sweep(d,400,9000,0.5)
    return s*(t/d)**2.2*vol
# ---------------- sfx ----------------
def pop(p=900):
    t=tt(0.12); f=p*(1+2*np.exp(-t*60)); return np.sin(2*np.pi*np.cumsum(f)/SR)*np.exp(-t*40)*0.5
def tick(hi=True):
    t=tt(0.05); return np.sin(2*np.pi*(2800 if hi else 2100)*t)*np.exp(-t*150)*0.35+rng.normal(0,1,len(t))*np.exp(-t*300)*0.1
def ding(m=88):
    return bell(m,1.5,0.35)+bell(m+7,1.5,0.2)
def scratch():
    t=tt(0.45); f=np.interp(t,[0,.12,.25,.45],[900,250,1200,150]); ph=np.cumsum(f)/SR
    n=rng.normal(0,1,len(t)); s=np.sin(2*np.pi*ph*3)*0.4
    lp=np.convolve(n,np.ones(4)/4,'same')*np.abs(np.sin(2*np.pi*ph))*0.8
    return (s+lp)*np.exp(-t*2)*0.8
def zap():
    t=tt(0.22); f=3000*np.exp(-t*18)+200; return np.sign(np.sin(2*np.pi*np.cumsum(f)/SR))*np.exp(-t*14)*0.18
def snip():
    t=tt(0.08); return rng.normal(0,1,len(t))*np.exp(-t*90)*0.5+np.sin(2*np.pi*4200*t)*np.exp(-t*120)*0.3
def thud():
    t=tt(0.6); f=70+90*np.exp(-t*25); return np.tanh(np.sin(2*np.pi*np.cumsum(f)/SR)*np.exp(-t*7)*2)*0.9+rng.normal(0,1,len(t))*np.exp(-t*40)*0.2
def keyclick():
    t=tt(0.03); return rng.normal(0,1,len(t))*np.exp(-t*250)*0.25
def mouse():
    t=tt(0.04); return (rng.normal(0,1,len(t))*0.3+np.sin(2*np.pi*3500*t))*np.exp(-t*200)*0.4
def kaching():
    x=np.zeros(int(1.4*SR)); x[:int(.08*SR)]+=rng.normal(0,1,int(.08*SR))*np.exp(-np.arange(int(.08*SR))/SR*60)*0.5
    b=bell(96,1.3,0.3)+bell(100,1.3,0.25)+bell(103,1.3,0.2); x[int(.05*SR):int(.05*SR)+len(b)]+=b[:len(x)-int(.05*SR)]; return x
def meow(d=0.6,base=1.0):
    t=tt(d); f=np.interp(t,[0,.1,.3,d],[560,1150,950,620])*base*(1+0.025*np.sin(2*np.pi*7*t))
    ph=2*np.pi*np.cumsum(f)/SR; x=np.sin(ph)+.5*np.sin(2*ph)+.25*np.sin(3*ph)+.1*np.sin(4*ph)
    return x*np.sin(np.pi*t/d)**1.3*0.25
def whoosh(d=0.5,vol=0.6): return noise_sweep(d,500,7000,vol)
def clock_tick(): return tick(True)
# ================= MIDI (SF2) =================
def midi_render(name,program,notes,chan=0):
    mid=mido.MidiFile(ticks_per_beat=480); tr=mido.MidiTrack(); mid.tracks.append(tr)
    tr.append(mido.MetaMessage('set_tempo',tempo=500000)); tr.append(mido.Message('program_change',program=program,channel=chan))
    ev=[]
    for (t,m,d,v) in notes: ev+= [(t,1,m,v),(t+d,0,m,0)]
    ev.sort(key=lambda e:(e[0],e[1])); last=0
    for t,on,m,v in ev:
        tk=int(round(t*960)); tr.append(mido.Message('note_on' if on else 'note_off',note=m,velocity=v,channel=chan,time=max(0,tk-last))); last=max(last,tk)
    p=V+f'mid_{name}.mid'; mid.save(p)
    subprocess.run(['fluidsynth','-ni','-q','-g','0.8','-r',str(SR),'-F',V+f'st_{name}.wav','/usr/share/sounds/sf2/FluidR3_GM.sf2',p],check=True,capture_output=True)
    x,sr=sf.read(V+f'st_{name}.wav'); x=x.mean(1) if x.ndim>1 else x; out=z(); out[:min(N,len(x))]=x[:N]; return out
# ---------------- arrangement ----------------
CH=[(53,[57,60,64,65]),(55,[55,59,62,67]),(52,[55,59,64,67]),(57,[57,60,64,69])]   # Fmaj7 G Em7 Am  (bass root, chord tones)
drums=z(); bass=z(); saws=z(); sfx=z(); keys=[]; strings=[]; brass=[]; bellsN=[]; pizz=[]
hook=SC['hook']; end=SC['end']; only=SC['only']; how=SC['how']; eff=SC['effect']; cta=SC['cta']
beat=lambda b: T0+b*B
bOnly=round((only['start']-T0)/B); bEff=round((eff['start']-T0)/B); bCta=round((cta['start']-T0)/B)
# INTRO (hook): clock + minor pizz ostinato + low drone
for i in range(int(end['start']/B)):
    add(sfx,tick(i%2==0),i*B,0.8)
amin=[57,60,64,60, 57,60,65,60, 55,59,62,59, 56,59,64,59]
for i in range(int(end['start']/0.25)):
    pizz.append((i*0.25,amin[i%16]+12,0.2,60+int(40*i/(end['start']/0.25))))
for i,p in enumerate(EV['hook']['pops']): add(sfx,pop(700+i*60),hook['start']+p,0.7)
drone=np.sin(2*np.pi*55*tt(end['start']+0.2))*0.18*np.linspace(0.3,1,int((end['start']+0.2)*SR)); add(bass,drone,0)
# END: scratch, silence, swell
add(sfx,scratch(),end['start'],1.0); add(sfx,whoosh(0.8,0.5),end['start']+0.1)
for m in [45,52,57,60]: strings.append((end['start']+0.4,m,T0-end['start']-0.4,55))
add(sfx,riser(T0-end['start']-0.3,0.9),end['start']+0.3)
# DROP at T0
add(sfx,impact(),T0,1.0); add(drums,crash(),T0,1.0); 
for m in [53,57,60,65]: brass.append((T0,m,0.6,110))
def groove(b0,b1,level=1.0,arps=True,brassStabs=False):
    for b in range(b0,b1):
        t=beat(b); bar=b//4; ch=CH[bar%4]; pos=b%4
        add(drums,kick(),t,0.95)
        add(drums,hat(True),t+B/2,0.55*level)
        add(drums,hat(),t+B/4,0.35*level); add(drums,hat(),t+3*B/4,0.3*level)
        if pos in (1,3): add(drums,clap(),t,0.8); add(drums,snare(),t,0.35)
        # bass: offbeat pumping 8ths
        add(bass,subbass(ch[0]-24,B*0.45),t,0.8); add(bass,subbass(ch[0]-12,B*0.4),t+B/2,0.6)
        if pos==0:
            add(saws,supersaw(ch[1],B*4*0.98,1.0),t,0.55*level)
            for m in ch[1]: keys.append((t,m,B*0.9,92)); keys.append((t+B*1.5,m,B*0.4,70))
            if brassStabs: [brass.append((t,m-12,0.35,100)) for m in ch[1][:3]]
        if arps:
            for s in range(2):
                m=ch[1][(b*2+s)%4]+12; add(saws,pluck(m,0.3,0.25),t+s*B/2)
        if b%16==15:  # fill
            for k in range(4): add(drums,tom(180-k*25),t+k*B/4,0.6)
groove(0,bOnly-4,0.85,True,False)
# build into ONLY drop
for k in range(16): add(drums,snare(),beat(bOnly-4)+k*B/4,0.25+0.5*k/16)
add(sfx,riser(4*B,0.8),beat(bOnly-4))
add(sfx,impact(),only['start'],0.9); add(drums,crash(),only['start'],1.0)
groove(bOnly,bEff,1.0,True,True)
# BREAKDOWN (effect): piano + strings, no drums
for i,b in enumerate(range(bEff,bCta,4)):
    ch=CH[i%4]; t=beat(b)
    for j,m in enumerate([ch[0]-12]+ch[1]): keys.append((t+j*0.25,m,1.8,80))
    for m in ch[1][:3]: strings.append((t,m,B*4,70))
    strings.append((t,ch[0]-12,B*4,75))
add(sfx,riser(bCta*B-bEff*B,0.5),beat(bEff))
# CTA: boot animation — shimmer bells + final hit at wordmark
bt=lambda ms: cta['start']+(ms-EV['cta']['boot0'])/EV['cta']['bootrate']
add(sfx,impact(),cta['start'],0.7)
for k in range(28): bellsN.append((cta['start']+0.1+k*0.11,[81,84,88,91,93,96][k%6],0.5,50+k))
for m in [53,57,60,64,65]: strings.append((cta['start'],m,bt(5200)-cta['start'],60))
add(sfx,impact(),bt(5200),0.8); add(drums,crash(),bt(5200),0.9)
for m in [41,53,57,60,64,65,72]: strings.append((bt(5200),m,3.2,85)); brass.append((bt(5200),m,1.2,90)) if m<70 else None
for m in [53,60,65,69,72]: keys.append((bt(5200),m,3,95))
for i,(m,dt) in enumerate([(88,0),(91,.14),(96,.28)]): add(sfx,bell(m,2.2,0.35),bt(6500)+dt)
add(sfx,meow(0.65),TOT-0.9,0.9)
# ---------------- scene sfx ----------------
def L(id,off): return SC[id]['start']+off
E=EV
add(sfx,whoosh(0.7,0.5),L('nums',0.1)); add(sfx,ding(91),L('nums',E['nums']['ding']),1.0)
add(sfx,whoosh(0.8,0.35),L('dl',E['dl']['scan'][0]))
for i,f in enumerate(E['dl']['files']): add(sfx,pop(800+i*90),L('dl',f),0.8)
add(sfx,whoosh(0.6,0.4),L('rank',0.3)); add(sfx,thud(),L('rank',E['rank']['fire']),0.5)
for s in E['rank']['swap']: add(sfx,whoosh(0.3,0.35),L('rank',s))
for c in E['series']['cuts']: add(sfx,zap(),L('series',c),0.9)
add(sfx,whoosh(0.6,0.35),L('series',2.5))
for c in E['rough']['cuts']: add(sfx,snip(),L('rough',c),1.0)
add(sfx,ding(93),L('rough',E['rough']['ding']))
add(sfx,whoosh(1.4,0.35),L('tts',E['tts']['wipe'][0]))
for k in range(14): add(sfx,tick(k%2==0),L('deliver',0.2+k*0.1),0.6)
add(sfx,ding(91),L('deliver',E['deliver']['ding'])); 
for c in E['deliver']['checks']: add(sfx,pop(1300),L('deliver',c),0.8)
add(sfx,thud(),L('skill',E['skill']['stamp']),0.9)
add(sfx,thud(),L('only',E['only']['stamp']),0.9)
for c in E['only']['covers']: add(sfx,pop(600),L('only',c),0.6)
add(sfx,ding(96),L('only',E['only']['toast']),0.8)
for i,c in enumerate(E['only']['pets']): add(sfx,pop(900+i*70),L('only',c),0.6)
add(sfx,meow(0.5,1.15),L('only',4.3),0.8)
a,b=E['how']['type']; k=0
while a+k*0.07<b: add(sfx,keyclick(),L('how',a+k*0.07),0.8); k+=1
add(sfx,mouse(),L('how',E['how']['click'])); add(sfx,ding(91),L('how',E['how']['ding']),0.8); add(sfx,kaching(),L('how',E['how']['kaching']),0.9)
add(sfx,whoosh(0.6,0.3),L('effect',E['effect']['merge'])); add(sfx,meow(0.55,1.1),L('effect',E['effect']['hearts']),0.7)
add(sfx,meow(0.5,1.2),L('hook',3.7),0.7)
# scene transition swishes
for s in TL['scenes'][3:]:
    if s['id'] not in ('only','cta','effect'): add(sfx,whoosh(0.35,0.25),s['start']-0.2)
# ---------------- render SF2 stems ----------------
pk=midi_render('keys',0,keys); st=midi_render('strings',48,strings); br=midi_render('brass',61,brass)
be=midi_render('bells',8,bellsN); pz=midi_render('pizz',45,pizz)
def P(x,board): return board(x[None,:].astype(np.float32),SR)[0]
pk=P(pk,Pedalboard([HighpassFilter(120),Compressor(-18,3),Reverb(room_size=.5,wet_level=.22,dry_level=.85)]))
st=P(st,Pedalboard([HighpassFilter(100),Reverb(room_size=.8,wet_level=.35,dry_level=.8)]))
br=P(br,Pedalboard([Compressor(-16,3),Reverb(room_size=.6,wet_level=.25,dry_level=.85)]))
be=P(be,Pedalboard([Reverb(room_size=.85,wet_level=.45,dry_level=.7),Delay(0.375,0.35,0.25)]))
pz=P(pz,Pedalboard([Reverb(room_size=.4,wet_level=.2,dry_level=.9)]))
saws=P(saws,Pedalboard([HighpassFilter(200),LowpassFilter(6500),Chorus(0.6,0.3,mix=0.4),Reverb(room_size=.6,wet_level=.3,dry_level=.8)]))
drums=P(drums,Pedalboard([Compressor(-12,4,2,60),Reverb(room_size=.2,wet_level=.08,dry_level=1)]))
# sidechain pump from kick positions
pump=np.ones(N)
for b in range(0,bEff):
    i=int(beat(b)*SR); n=int(0.3*SR); 
    if i+n<N: pump[i:i+n]=np.minimum(pump[i:i+n],0.35+0.65*(np.arange(n)/n)**0.6)
def nz(x): return x/ (np.max(np.abs(x))+1e-9)
music=(nz(drums)*0.75 + nz(bass)*0.55*pump + nz(saws)*0.35*pump + nz(pk)*0.42 + nz(st)*0.4*np.where(np.arange(N)/SR<eff['start'],pump,1) + nz(br)*0.38 + nz(be)*0.3 + nz(pz)*0.35)
music=P(music,Pedalboard([HighShelfFilter(10000,1.5),Compressor(-14,2.5,10,120)]))
music=nz(music)*0.9
sf.write(V+'music.wav',music,SR); sf.write(V+'sfx.wav',nz(sfx)*0.9,SR)
# ---------------- voice + mix ----------------
voice=z()
for s in TL['scenes']:
    x,sr=sf.read(V+f"vo/{s['id']}.wav")
    if sr!=SR: x=np.interp(np.arange(0,len(x),sr/SR),np.arange(len(x)),x)
    add(voice,x,s['vo'])
act=np.convolve((np.abs(voice)>0.02).astype(float),np.ones(int(0.18*SR))/int(0.18*SR),'same').clip(0,1)
act=np.convolve(act,np.ones(int(0.12*SR))/int(0.12*SR),'same')
duck_m=1-0.72*act; duck_s=1-0.45*act   # music ~ -11dB under voice
mix=music*0.6*duck_m + nz(sfx)*0.5*duck_s + voice*1.0
mix=P(mix,Pedalboard([Compressor(-10,2,5,100),Limiter(-1.0)]))
sf.write(V+'mix.wav',np.stack([mix,mix],1)[:int(TOT*SR)],SR)
print('done',TOT)
