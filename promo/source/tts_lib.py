import sherpa_onnx, soundfile as sf, numpy as np
D='/tmp/claude-0/s/143711368837/scratchpad/tts/'
K=D+'kokoro-int8-multi-lang-v1_1/'
_tts=None
def tts():
    global _tts
    if _tts is None:
        cfg=sherpa_onnx.OfflineTtsConfig(model=sherpa_onnx.OfflineTtsModelConfig(kokoro=sherpa_onnx.OfflineTtsKokoroModelConfig(
         model=K+'model.int8.onnx',voices=K+'voices.bin',tokens=K+'tokens.txt',data_dir=K+'espeak-ng-data',dict_dir=K+'dict',
         lexicon=K+'lexicon-us-en.txt,'+K+'lexicon-zh.txt'),num_threads=8),rule_fsts=K+'phone-zh.fst,'+K+'date-zh.fst,'+K+'number-zh.fst')
        _tts=sherpa_onnx.OfflineTts(cfg)
    return _tts
_asr=None
def asr(samples,sr):
    global _asr
    A=D+'sherpa-onnx-paraformer-zh-small-2024-03-09/'
    if _asr is None:
        _asr=sherpa_onnx.OfflineRecognizer.from_paraformer(paraformer=A+'model.int8.onnx',tokens=A+'tokens.txt',num_threads=8)
    s=_asr.create_stream(); s.accept_waveform(sr,samples); _asr.decode_stream(s); return s.result.text
def f0(x,sr):
    import numpy as np
    # crude median pitch via autocorrelation on voiced frames
    fr=int(0.04*sr); ps=[]
    for i in range(0,len(x)-fr,fr):
        w=x[i:i+fr]
        if np.sqrt((w**2).mean())<0.03: continue
        c=np.correlate(w,w,'full')[fr-1:]
        lo,hi=int(sr/400),int(sr/60)
        k=lo+np.argmax(c[lo:hi]); ps.append(sr/k)
    return float(np.median(ps)) if ps else 0
