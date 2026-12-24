"""核对走查导出的文件：选定区域和整条导出逐帧、逐采样比较，剪映草稿检查结构。用法 python3 verify.py <工作目录> <窗口宽>"""
import json, math, subprocess, sys
from array import array
W, VW = sys.argv[1], sys.argv[2]
jobs = {j["name"][: -len(VW)]: j for j in json.load(open(f"{W}/exports-{VW}.json"))}
bad = 0
def ok(name, v, note=""):
    global bad
    bad += not v
    print("  ✓" if v else "  ✗", name, note)
def run(*a): return subprocess.run(a, check=True, capture_output=True).stdout
def frames(f, w=90, h=160):
    b = run("ffmpeg", "-v", "error", "-i", f, "-vf", f"scale={w}:{h}:flags=area", "-fps_mode", "passthrough", "-f", "rawvideo", "-pix_fmt", "gray", "-")
    return [b[i:i + w * h] for i in range(0, len(b), w * h)]
def pcm(f): return array("h", run("ffmpeg", "-v", "error", "-i", f, "-ac", "1", "-ar", "48000", "-f", "s16le", "-"))
def diff(a, b): return sum(abs(x - y) for x, y in zip(a, b)) / len(a)
def tone(x, at, n=2400):  # 过零次数估频率
    s = x[at:at + n]; return sum((a < 0) != (b < 0) for a, b in zip(s, s[1:])) * 48000 / 2 / n
whole = frames(jobs["MP4整条"]["output"]); src = pcm(jobs["WAV整条"]["output"]) if "WAV整条" in jobs else pcm(jobs["MP4整条"]["output"])
for k, j in jobs.items():
    if not k.endswith("区域") or j["format"] == "jianying": continue
    a, b = round(j["start"] * 30 / 1e6), round(j["end"] * 30 / 1e6)
    if j["format"] in ("mp4", "mov"):
        f = frames(j["output"]); d = [diff(x, whole[a + i]) for i, x in enumerate(f)]
        shifted = [i for i, x in enumerate(f) if d[i] > 1.5 and min(diff(x, whole[a + i - 1]), diff(x, whole[a + i + 1])) < d[i]]
        ok(f"{k} 画面", len(f) == b - a and max(d) < 4 and not shifted, f"{len(f)} 帧，和整条第 {a}–{b - 1} 帧比，平均差 {sum(d) / len(d):.2f}，最大 {max(d):.2f}（满分 255），错位 {len(shifted)} 帧")
        codec = run("ffprobe", "-v", "error", "-select_streams", "v", "-show_entries", "stream=codec_name", "-of", "csv=p=0", j["output"]).decode().strip(); ok(f"{k} 编码", codec == ("hevc" if "265" in k else "h264"), codec)
    x = pcm(j["output"]); s = round(j["start"] * 0.048); n = (b - a) * 1600
    # MP3、AAC 编码前面有几十毫秒以内的补白，先对齐
    seg = range(24000, 24000 + 4800); best = min(range(-2600, 2601), key=lambda o: sum(abs(x[i + o] - src[s + i]) for i in seg[::16]) if 24000 + o >= 0 else 1e18)
    m = min(len(x) - max(0, best), n); err = math.sqrt(sum((x[i + best] - src[s + i]) ** 2 for i in range(3000, m - 3000)) / (m - 6000)); ref = math.sqrt(sum(v * v for v in src[s:s + n]) / n)
    f1 = [(round(tone(x, p + best)), round(tone(src, s + p))) for p in (9600, 60000, 120000)]
    ok(f"{k} 声音", abs(len(x) - n) < 5000 and err < ref * 0.12 and abs(best) < 2600, f"长 {len(x) / 48000:.3f} 秒，补白 {best} 个采样，误差是音量的 {err / ref * 100:.1f}%，三处频率（区域, 整条）{f1}")
w, r = (json.load(open(jobs[k]["output"] + "/draft_content.json")) for k in ("剪映草稿整条", "剪映草稿区域")); j = jobs["剪映草稿区域"]; A = j["start"]
ok("剪映区域时长", r["duration"] == j["end"] - A, r["duration"] / 1e6)
ok("剪映标记", [(m["title"], m["color"], m["time_range"]["start"]) for m in w["time_marks"]["mark_items"]] == [("转折", "#ffd27a", 3000000), ("标记 02", "#ffd27a", 5000000)] and [m["time_range"]["start"] for m in r["time_marks"]["mark_items"]] == [3000000 - A, 5000000 - A], [(m["title"], m["color"], m["time_range"]["start"] / 1e6) for m in r["time_marks"]["mark_items"]])
def at(d, t):  # 时间线 t 处，主轨播的是哪个素材的哪一刻，缩放、音量是多少
    for s in d["tracks"][0]["segments"]:
        g, q = s["target_timerange"], s["source_timerange"]
        if g["start"] <= t < g["start"] + g["duration"]:
            p = q["start"] + (t - g["start"]) * q["duration"] / g["duration"]; v = {"KFTypeScaleX": s["clip"]["scale"]["x"], "KFTypeVolume": s["volume"]}
            for k in s["common_keyframes"]:
                l = [(x["time_offset"], x["values"][0]) for x in k["keyframe_list"]]; y = l[0][1] if p <= l[0][0] else l[-1][1]
                for (a, va), (b, vb) in zip(l, l[1:]):
                    if a <= p <= b: y = va + (vb - va) * (p - a) / (b - a)
                v[k["property_type"]] = y
            fade = next((f for f in d["materials"]["audio_fades"] if f["id"] in s["extra_material_refs"]), None)
            if fade and fade["fade_in_duration"]: v["KFTypeVolume"] *= min(1, (t - g["start"]) / fade["fade_in_duration"])
            return p, v["KFTypeScaleX"], v["KFTypeVolume"]
worst = [0, 0, 0]
for t in range(int(A), int(j["end"]) - 1, 40000):
    x, y = at(w, t), at(r, t - A); worst = [max(m, abs(p - q)) for m, p, q in zip(worst, x, y)]
ok("剪映区域和整条同一时刻一致", worst[0] <= 5 and worst[1] < 1e-3 and worst[2] < 0.01, f"素材时刻最多差 {worst[0]:.0f} 微秒，缩放 {worst[1]:.4f}，音量 {worst[2]:.4f}")
for m in w["materials"]["texts"][:1]:
    c = json.loads(m["content"]); s = next(s for t in w["tracks"] for s in t["segments"] if s["material_id"] == m["id"]); z = c["styles"][0]["size"] * s["clip"]["scale"]["x"]
    ok("剪映字号", abs(z * 1080 / 145 / (0.03 * 1920) - 1) < 0.005, f"字号 {c['styles'][0]['size']} × 缩放 {s['clip']['scale']['x']}，按短边换算 {z * 1080 / 145:.1f} 像素，花花里是 {0.03 * 1920:.1f}")
print("全部通过" if not bad else f"{bad} 项没过"); sys.exit(bool(bad))
