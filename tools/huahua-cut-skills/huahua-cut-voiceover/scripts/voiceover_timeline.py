#!/usr/bin/env python3
"""voiceover_timeline.py: 逐句配音文件 → 时间线排布（配音片段位置 + 对应字幕）。

输入 lines.json：[{"text": "第一句", "file": "D:/vo/001.wav"}, ...]  （按顺序，每句一个音频文件）
输出 timeline.json：
  {"items": [{"text","file","startUs","durationUs"}], "cues": [...], "totalUs": N}
  cues 可以直接给 set_captions；items 用于 import_media + add_clip(asAudio, startUs)。

时长用 ffprobe 量（找不到 ffprobe 时用 --ffprobe 指定）。句间留 --gap 秒。
"""
import argparse
import json
import os
import shutil
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "..", "huahua-cut-captions", "scripts"))
from lines import strip_punct, width  # noqa: E402


def duration(ffprobe, path):
    r = subprocess.run([ffprobe, "-v", "error", "-show_entries", "format=duration", "-of", "default=nw=1:nk=1", path],
                       capture_output=True, text=True)
    if r.returncode != 0:
        raise SystemExit(json.dumps({"ok": False, "error": f"无法读取 {path}: {r.stderr.strip()[:200]}"}, ensure_ascii=False))
    return float(r.stdout.strip())


def split_long(text, dur, max_chars):
    """一句配音太长时，字幕按宽度拆成几行，时间按字数比例分。"""
    parts, buf = [], ""
    for ch in text:
        buf += ch
        if width(buf) >= max_chars or ch in "，,、；;":
            parts.append(buf)
            buf = ""
    if buf:
        parts.append(buf)
    parts = [p for p in (strip_punct(x) for x in parts) if p]
    total = sum(len(p) for p in parts) or 1
    out, t = [], 0.0
    for p in parts:
        d = dur * len(p) / total
        out.append((t, d, p))
        t += d
    return out


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--lines", required=True)
    p.add_argument("--out", required=True)
    p.add_argument("--start-us", type=int, default=0)
    p.add_argument("--gap", type=float, default=0.15)
    p.add_argument("--max-chars", type=float, default=16)
    p.add_argument("--ffprobe", default=shutil.which("ffprobe") or "ffprobe")
    a = p.parse_args()

    lines = json.load(open(a.lines, encoding="utf-8"))
    t = a.start_us
    items, cues = [], []
    for ln in lines:
        d = duration(a.ffprobe, ln["file"])
        dus = int(round(d * 1e6))
        items.append({"text": ln["text"], "file": os.path.abspath(ln["file"]), "startUs": t, "durationUs": dus})
        for off, sd, txt in split_long(ln["text"], d, a.max_chars):
            cues.append({"startUs": t + int(round(off * 1e6)), "durationUs": int(round(sd * 1e6)), "text": txt})
        t += dus + int(round(a.gap * 1e6))
    with open(a.out, "w", encoding="utf-8") as f:
        json.dump({"items": items, "cues": cues, "totalUs": t}, f, ensure_ascii=False, indent=1)
    print(json.dumps({"ok": True, "out": os.path.abspath(a.out), "items": len(items), "cues": len(cues), "totalUs": t}, ensure_ascii=False))


if __name__ == "__main__":
    main()
