import sys,json;sys.path.insert(0,'/tmp/claude-0/s/143711368837/scratchpad')
from tts_lib import *; from tts2 import mk
from pedalboard import Pedalboard,HighpassFilter,PeakFilter,HighShelfFilter,Compressor,Gain,Reverb,LowShelfFilter
V='/tmp/claude-0/s/143711368837/scratchpad/v2/'
sp=float(sys.argv[1]); e=mk('matcha'); out={}
fxc=Pedalboard([HighpassFilter(90),LowShelfFilter(180,1.5),PeakFilter(3200,2.5,1.0),HighShelfFilter(9000,2.0),Compressor(-20,3.5,5,80),Gain(4),Reverb(room_size=0.12,wet_level=0.06,dry_level=0.97,damping=0.6)])
for k,t in json.load(open(V+'script.json')):
    a=e.generate(t,sid=0,speed=sp);x=np.array(a.samples,dtype=np.float32);sr=a.sample_rate
    idx=np.where(np.abs(x)>0.01)[0];x=x[max(0,idx[0]-300):idx[-1]+1500]
    y=fxc(x[None,:],sr)[0]; y=y/np.max(np.abs(y))*0.89
    sf.write(V+f'vo/{k}.wav',y,sr); out[k]=len(y)/sr
    print(k,round(out[k],2),asr(x,sr),flush=True)
json.dump(out,open(V+'vo/dur.json','w')); print('TOTAL',sum(out.values()))
