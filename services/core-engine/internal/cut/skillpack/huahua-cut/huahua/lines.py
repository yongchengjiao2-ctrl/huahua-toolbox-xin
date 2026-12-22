#!/usr/bin/env python3
"""lines.py: 中英文字幕断行规则（被 words_to_cues.py 与 align.py 共用）。

规则与剪映习惯一致：
  - 在句末 / 逗号等标点处断开；
  - 一行不超过 max_chars（中文按字，英文按词，英文约 2.5 字符折 1 个中文字宽）；
  - 字幕里默认去掉标点（保留 ？！ 可选）。
"""
import re
import unicodedata

PUNCT_BREAK = set("。！？!?；;…")
PUNCT_SOFT = set("，,、：:")
PUNCT_ALL = PUNCT_BREAK | PUNCT_SOFT | set("“”\"'‘’（）()《》<>【】[]—-·~～")


def is_cjk(ch):
    return "㐀" <= ch <= "鿿" or "぀" <= ch <= "ヿ" or "가" <= ch <= "힯"


def width(text):
    """显示宽度：中文 1，英文字母 0.4，空格 0.3。"""
    w = 0.0
    for ch in text:
        if is_cjk(ch) or unicodedata.east_asian_width(ch) in ("W", "F"):
            w += 1
        elif ch == " ":
            w += 0.3
        else:
            w += 0.4
    return w


def normalize(ch):
    """比对用：全角转半角、小写，标点与空白返回空串。"""
    ch = unicodedata.normalize("NFKC", ch).lower()
    if not ch.strip() or ch in PUNCT_ALL or unicodedata.category(ch).startswith("P"):
        return ""
    return ch


def strip_punct(text, keep_question=True):
    keep = set("？！?!") if keep_question else set()
    out = "".join(ch for ch in text if ch not in PUNCT_ALL or ch in keep)
    return re.sub(r"\s+", " ", out).strip()


def split_script(text, max_chars=16):
    """把文稿切成字幕行：先按标点成句，长句再按宽度折行（尽量在软标点 / 空格处折）。"""
    text = re.sub(r"\s*\n\s*", "\n", text.strip())
    sentences, buf = [], ""
    for ch in text:
        if ch == "\n":
            if buf.strip():
                sentences.append(buf.strip())
            buf = ""
            continue
        buf += ch
        if ch in PUNCT_BREAK:
            sentences.append(buf.strip())
            buf = ""
    if buf.strip():
        sentences.append(buf.strip())
    lines = []
    for s in sentences:
        while width(s) > max_chars:
            cut, w = 0, 0.0
            best = -1
            for i, ch in enumerate(s):
                w += width(ch)
                if w > max_chars:
                    break
                cut = i + 1
                if ch in PUNCT_SOFT or ch == " ":
                    best = i + 1
            if best > max(2, cut // 2):
                cut = best
            lines.append(s[:cut].strip())
            s = s[cut:].strip()
        if s:
            lines.append(s)
    return [l for l in lines if strip_punct(l)]
