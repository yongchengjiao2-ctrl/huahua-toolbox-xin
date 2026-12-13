import sys;sys.path.insert(0,'/tmp/claude-0/s/143711368837/scratchpad')
from tts_lib import *
def mk(kind):
    if kind=='melo':
        M=D+'vits-melo-tts-zh_en/'
        m=sherpa_onnx.OfflineTtsModelConfig(vits=sherpa_onnx.OfflineTtsVitsModelConfig(model=M+'model.onnx',lexicon=M+'lexicon.txt',tokens=M+'tokens.txt',dict_dir=M+'dict'),num_threads=4)
        fst=M+'date.fst,'+M+'phone.fst,'+M+'number.fst,'+M+'new_heteronym.fst'
    else:
        M=D+'matcha-icefall-zh-baker/'
        m=sherpa_onnx.OfflineTtsModelConfig(matcha=sherpa_onnx.OfflineTtsMatchaModelConfig(acoustic_model=M+'model-steps-3.onnx',vocoder=D+'vocos-22khz-univ.onnx',lexicon=M+'lexicon.txt',tokens=M+'tokens.txt',dict_dir=M+'dict'),num_threads=4)
        fst=M+'date.fst,'+M+'phone.fst,'+M+'number.fst'
    return sherpa_onnx.OfflineTts(sherpa_onnx.OfflineTtsConfig(model=m,rule_fsts=fst))
if __name__=='__main__':
    t='做短剧，还在十几个软件之间来回切？今天，花花工具箱，正式发布上线！剧查查热榜，一眼锁定爆款。'
    for k in ['melo','matcha']:
        e=mk(k); a=e.generate(t,sid=0,speed=1.1); x=np.array(a.samples,dtype=np.float32)
        sf.write(D+f'test_{k}.wav',x,a.sample_rate); print(k,a.sample_rate,round(len(x)/a.sample_rate,2),round(f0(x,a.sample_rate)),asr(x,a.sample_rate),flush=True)
