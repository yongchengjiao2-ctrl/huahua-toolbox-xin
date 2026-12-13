import sys,json; sys.path.insert(0,'/tmp/claude-0/s/143711368837/scratchpad')
from tts_lib import *
S='/tmp/claude-0/s/143711368837/scratchpad/'
sid=int(sys.argv[1]); sp=float(sys.argv[2])
out={}
for k,t in json.load(open(S+'script.json')):
    a=tts().generate(t.replace('831','八三一'),sid=sid,speed=sp); x=np.array(a.samples,dtype=np.float32)
    # trim silence
    th=0.01; idx=np.where(np.abs(x)>th)[0]; x=x[max(0,idx[0]-200):idx[-1]+800]
    sf.write(S+f'vo/{k}.wav',x,a.sample_rate); out[k]=len(x)/a.sample_rate
    print(k,round(out[k],2),asr(x,a.sample_rate),flush=True)
json.dump(out,open(S+'vo/dur.json','w'))
print(sum(out.values()))
