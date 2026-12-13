#!/usr/bin/env python3
"""words_to_cues.py: 逐词时间戳 → 花花剪辑字幕 cues（set_captions 的输入）。

输入 words.json：{"words": [{"word": "大家", "start": 0.12, "end": 0.48}, ...]}
（transcribe.py 的输出；任何能给出逐词 / 逐字时间的识别结果都可以转成这个格式）

输出 cues.json：{"cues": [{"startUs": 120000, "durationUs": 900000, "text": "大家好"}], "count": N}
  --offset-us：提取声音时的起点（extract_audio 返回的 startUs），加回到时间线上。

断行：标点、停顿（--pause 秒）、行宽（--max-chars，中文按字）。
"""
import argparse
import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from lines import PUNCT_BREAK, PUNCT_SOFT, is_cjk, strip_punct, width  # noqa: E402


def join(words):
    out = ""
    for w in words:
        t = w["word"].strip()
        if not t:
            continue
        if out and not is_cjk(out[-1]) and not is_cjk(t[0]) and t[0] not in PUNCT_BREAK | PUNCT_SOFT:
            out += " "
        out += t
    return out


def group(words, max_chars, pause):
    lines, cur = [], []
    for i, w in enumerate(words):
        if cur:
            gap = w["start"] - cur[-1]["end"]
            if gap >= pause or width(join(cur + [w])) > max_chars:
                lines.append(cur)
                cur = []
        cur.append(w)
        last = w["word"].strip()[-1:] if w["word"].strip() else ""
        if last in PUNCT_BREAK or (last in PUNCT_SOFT and width(join(cur)) >= max_chars * 0.5):
            lines.append(cur)
            cur = []
    if cur:
        lines.append(cur)
    return lines


def main():
    p = argparse.ArgumentParser(description="words.json → cues.json")
    p.add_argument("--words", required=True)
    p.add_argument("--out", required=True)
    p.add_argument("--offset-us", type=int, default=0)
    p.add_argument("--max-chars", type=float, default=16)
    p.add_argument("--pause", type=float, default=0.45, help="停顿超过多少秒另起一行")
    p.add_argument("--min-dur", type=float, default=0.6)
    p.add_argument("--keep-punct", action="store_true", help="保留标点（默认去掉，剪映风格）")
    a = p.parse_args()

    data = json.load(open(a.words, encoding="utf-8"))
    words = [w for w in data.get("words", []) if str(w.get("word", "")).strip()]
    if not words:
        print(json.dumps({"ok": False, "error": "words.json 里没有词"}, ensure_ascii=False))
        sys.exit(1)
    cues = []
    for ln in group(words, a.max_chars, a.pause):
        text = join(ln)
        if not a.keep_punct:
            text = strip_punct(text)
        if not text:
            continue
        s, e = ln[0]["start"], max(ln[-1]["end"], ln[0]["start"] + a.min_dur)
        cues.append([s, e, text])
    # 时间单调、不重叠；小于 0.3 秒的空隙并到上一行，字幕不闪
    for i in range(len(cues) - 1):
        if cues[i][1] > cues[i + 1][0]:
            cues[i][1] = cues[i + 1][0]
        elif cues[i + 1][0] - cues[i][1] < 0.3:
            cues[i][1] = cues[i + 1][0]
    out = [{"startUs": int(round(s * 1e6)) + a.offset_us, "durationUs": int(round((e - s) * 1e6)), "text": t}
           for s, e, t in cues if e > s]
    with open(a.out, "w", encoding="utf-8") as f:
        json.dump({"cues": out, "count": len(out)}, f, ensure_ascii=False, indent=1)
    print(json.dumps({"ok": True, "out": os.path.abspath(a.out), "count": len(out)}, ensure_ascii=False))


if __name__ == "__main__":
    main()
