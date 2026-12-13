import json,math
V='/tmp/claude-0/s/143711368837/scratchpad/v2/'
script=json.load(open(V+'script.json')); dur=json.load(open(V+'vo/dur.json'))
B=0.5
sc=[];t=0
for k,txt in script:
    if k=='hook': st=0; vo=0.25
    elif k=='end': st=t+0.3; vo=st+0.45
    elif k=='launch': st=t+0.5; T0=st; vo=st+0.3
    elif k=='cta': st=T0+math.ceil((t+0.5-T0)/B)*B; vo=st+2.9
    else: st=T0+round((t+0.28-T0)/B)*B; vo=st+0.22
    if k=='hook': vo=0.25
    sc.append(dict(id=k,text=txt,start=st,vo=vo,vodur=dur[k])); t=vo+dur[k]
for i,s in enumerate(sc): s['end']=sc[i+1]['start'] if i+1<len(sc) else s['start']+6.4
tl=dict(total=sc[-1]['end'],T0=T0,bpm=120,scenes=sc)
json.dump(tl,open(V+'timeline.json','w'),ensure_ascii=False,indent=1)
for s in sc: print(f"{s['id']:8s} {s['start']:6.2f} {s['end']:6.2f}  vo {s['vo']:6.2f}-{s['vo']+s['vodur']:6.2f}")
print('total',tl['total'],'T0',T0)
