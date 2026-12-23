"""合成有准确起止时间的测试语音，再配上画面做成重拍素材。
用法：python speech-media.py <kokoro-multi-lang-v1_1 目录> <输出目录>
需要 pip install sherpa-onnx numpy scipy，和 ffmpeg。语音模型只用来出测试声音，产品里没有。"""
import json, os, subprocess, sys
import numpy as np, scipy.io.wavfile as wav, scipy.signal as sig, sherpa_onnx as so

M, OUT = sys.argv[1], sys.argv[2]
os.makedirs(OUT, exist_ok=True)
HERE = os.path.dirname(os.path.abspath(__file__))
PICS = os.path.join(HERE, "../../../../apps/workspace-web/yingce-canvas/short-drama-styles")
K = so.OfflineTtsKokoroModelConfig(model=M + "/model.onnx", voices=M + "/voices.bin", tokens=M + "/tokens.txt", data_dir=M + "/espeak-ng-data", lexicon=f"{M}/lexicon-us-en.txt,{M}/lexicon-zh.txt")
tts = so.OfflineTts(so.OfflineTtsConfig(model=so.OfflineTtsModelConfig(kokoro=K, num_threads=4)))

def say(text, sid):
    a = tts.generate(text, sid=sid)
    x = sig.resample_poly(np.array(a.samples), 16000, a.sample_rate)
    loud = np.where(np.convolve(np.abs(x), np.ones(160) / 160, "same") > 0.008)[0]
    x = x[loud[0]:loud[-1] + 1]
    return x / np.abs(x).max() * 0.6

SCRIPT = "# 第 1 集 归来\n\n## 第 1 场 车站\n\nMAYA: Three years. I'm finally free again.\n（她放下行李）\n\n## 第 2 场 门口\n\nLEO: Give me one good reason to stay here.\n\n## 第 3 场 雨夜\n\nMAYA：你要是现在走，就再也别回来。\n"
TAKES = [("第1场-第1条", "Three years. I'm finally, sorry again.", 1, "film-noir"), ("第1场-第2条", "Three years. I'm finally free again.", 1, "film-noir"),
         ("第2场-第1条", "Give me one reason to stay here.", 30, "cg-realistic"), ("第2场-第2条", "Give me one good reason to stay here.", 30, "cg-realistic"),
         ("第3场-第1条", "你要是现在走，就再也别回头。", 50, "neo-chinese"), ("第3场-第2条", "你要是现在走，就再也别回来。", 50, "neo-chinese")]
truth = {}
for i, (name, text, sid, pic) in enumerate(TAKES):
    x, lead = say(text, sid), 0.8 + 0.3 * (i % 2)
    y = np.concatenate([np.zeros(int(lead * 16000)), x, np.zeros(16000)])
    f = f"{OUT}/{name}.wav"
    wav.write(f, 16000, (y * 32767).astype(np.int16))
    subprocess.run(["ffmpeg", "-nostdin", "-loglevel", "error", "-y", "-loop", "1", "-framerate", "25", "-i", f"{PICS}/{pic}.jpg", "-i", f, "-shortest", "-vf", "scale=720:1280:force_original_aspect_ratio=increase,crop=720:1280,format=yuv420p", "-c:v", "libx264", "-preset", "veryfast", "-c:a", "aac", "-b:a", "128k", f"{OUT}/{name}.mp4"], check=True)
    os.remove(f)
    truth[name] = {"start": round(lead, 3), "end": round(lead + len(x) / 16000, 3), "text": text}
json.dump(truth, open(f"{OUT}/truth.json", "w"), ensure_ascii=False, indent=1)
open(f"{OUT}/第1集剧本.md", "w").write(SCRIPT)
print(json.dumps(truth, ensure_ascii=False))
