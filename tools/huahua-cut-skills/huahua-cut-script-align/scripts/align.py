#!/usr/bin/env python3
"""align.py: 文稿匹配。用识别结果的时间，配上文稿的原文（错字、口误都以文稿为准）。

输入：
  --script  文稿（txt，UTF-8）
  --words   识别结果 words.json（{"words":[{"word","start","end"}]}，逐词或逐字时间）
输出 cues.json：{"cues":[{"startUs","durationUs","text"}], "coverage": 0.93, "unmatched": [...]}

做法：文稿切成字幕行 → 两边都归一化成「字」序列（去标点、全角转半角、小写）→
SequenceMatcher 求最长公共匹配 → 文稿每个字拿到识别里对应字的时间（未匹配的字按前后插值）→
每行取首字开始、末字结束。coverage 低于 0.6 说明文稿和人声对不上（念的不是这份稿，或识别语言错了）。
"""
import argparse
import difflib
import json
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "..", "huahua-cut-captions", "scripts"))
sys.path.insert(0, HERE)
from lines import normalize, split_script, strip_punct  # noqa: E402


def asr_chars(words):
    """识别结果 → [(字, 开始, 结束)]，一个词里的字平均分配时间。"""
    out = []
    for w in words:
        chars = [normalize(c) for c in str(w.get("word", ""))]
        chars = [c for c in chars if c]
        if not chars:
            continue
        s, e = float(w["start"]), float(w["end"])
        step = max(0.0, e - s) / len(chars)
        for i, c in enumerate(chars):
            out.append((c, s + i * step, s + (i + 1) * step))
    return out


def main():
    p = argparse.ArgumentParser(description="文稿 + 识别时间 → 字幕 cues")
    p.add_argument("--script", required=True)
    p.add_argument("--words", required=True)
    p.add_argument("--out", required=True)
    p.add_argument("--offset-us", type=int, default=0, help="extract_audio 返回的 startUs")
    p.add_argument("--max-chars", type=float, default=16)
    p.add_argument("--min-dur", type=float, default=0.6)
    p.add_argument("--keep-punct", action="store_true")
    a = p.parse_args()

    script = open(a.script, encoding="utf-8").read()
    words = json.load(open(a.words, encoding="utf-8")).get("words", [])
    lines = split_script(script, a.max_chars)
    asr = asr_chars(words)
    if not lines or not asr:
        print(json.dumps({"ok": False, "error": "文稿或识别结果为空"}, ensure_ascii=False))
        sys.exit(1)

    # 文稿字序列，并记住每个字属于哪一行
    sc, owner = [], []
    for li, ln in enumerate(lines):
        for ch in ln:
            n = normalize(ch)
            if n:
                sc.append(n)
                owner.append(li)
    sm = difflib.SequenceMatcher(None, sc, [c for c, _, _ in asr], autojunk=False)
    t_start = [None] * len(sc)
    t_end = [None] * len(sc)
    matched = 0
    for blk in sm.get_matching_blocks():
        for k in range(blk.size):
            _, s, e = asr[blk.b + k]
            t_start[blk.a + k], t_end[blk.a + k] = s, e
            matched += 1
    coverage = matched / len(sc)

    # 未匹配的字：在前后已知时间之间线性插值
    known = [i for i in range(len(sc)) if t_start[i] is not None]
    if not known:
        print(json.dumps({"ok": False, "error": "文稿与人声完全对不上", "coverage": 0}, ensure_ascii=False))
        sys.exit(2)
    for i in range(len(sc)):
        if t_start[i] is not None:
            continue
        prev = max((k for k in known if k < i), default=None)
        nxt = min((k for k in known if k > i), default=None)
        if prev is None:
            t_start[i] = t_end[i] = t_start[nxt]
        elif nxt is None:
            t_start[i] = t_end[i] = t_end[prev]
        else:
            f = (i - prev) / (nxt - prev)
            t_start[i] = t_end[prev] + (t_start[nxt] - t_end[prev]) * f
            t_end[i] = t_start[i]

    known_set = set(known)
    cues, unmatched = [], []
    for li, ln in enumerate(lines):
        idx = [i for i, o in enumerate(owner) if o == li]
        if not idx:
            continue
        s, e = t_start[idx[0]], max(t_end[idx[-1]], t_start[idx[0]] + a.min_dur)
        hit = sum(1 for i in idx if i in known_set)
        if hit / len(idx) < 0.5:
            unmatched.append(ln)
        text = ln if a.keep_punct else strip_punct(ln)
        cues.append([s, e, text])
    for i in range(len(cues) - 1):
        if cues[i][1] > cues[i + 1][0]:
            cues[i][1] = max(cues[i][0] + 0.2, cues[i + 1][0])
        elif cues[i + 1][0] - cues[i][1] < 0.3:
            cues[i][1] = cues[i + 1][0]
    out = [{"startUs": int(round(s * 1e6)) + a.offset_us, "durationUs": int(round((e - s) * 1e6)), "text": t}
           for s, e, t in cues if e > s and t]
    with open(a.out, "w", encoding="utf-8") as f:
        json.dump({"cues": out, "count": len(out), "coverage": round(coverage, 3), "unmatched": unmatched}, f, ensure_ascii=False, indent=1)
    print(json.dumps({"ok": True, "out": os.path.abspath(a.out), "count": len(out), "coverage": round(coverage, 3),
                      "unmatchedLines": len(unmatched)}, ensure_ascii=False))


if __name__ == "__main__":
    main()
