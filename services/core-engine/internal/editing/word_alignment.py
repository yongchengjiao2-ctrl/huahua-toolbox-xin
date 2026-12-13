"""Local-only transcription. Input and output are UTF-8 JSON over stdio."""
import difflib
import json
import re
import sys
import unicodedata


def tokens(text):
    text = unicodedata.normalize("NFKC", text).casefold().replace("’", "'")
    return re.findall(r"[a-z0-9]+(?:'[a-z]+)?|[\u3400-\u9fff]", text)


def align(lines, words, language):
    script, ranges, audio = [], [], []
    for line in lines:
        text = line.get("textEn" if language == "en" else "textZh", "")
        start = len(script)
        script.extend(tokens(text))
        ranges.append((start, len(script)))
    for start, end, text in words:
        if end > start:
            audio.extend((token, start, end) for token in tokens(text))
    matcher = difflib.SequenceMatcher(None, script, [w[0] for w in audio], autojunk=False)
    matches = {a+i:b+i for a,b,n in matcher.get_matching_blocks() for i in range(n)}
    result = []
    for line, (first, last) in zip(lines, ranges):
        hit = [matches[i] for i in range(first, last) if i in matches]
        if not hit:
            continue
        score = len(hit) / max(last-first, hit[-1]-hit[0]+1)
        if score < 0.55 or (last-first < 4 and len(hit) != last-first):
            continue
        begin, end = audio[hit[0]][1], audio[hit[-1]][2]
        if end-begin > max(6500, 1400*(last-first)):
            continue
        result.append(dict(index=line["index"], startMs=begin, endMs=end, confidence=score,
                           wordStarts=[audio[matches[i]][1] if i in matches else 0 for i in range(first,last)]))
    return result


def main(job):
    from faster_whisper import WhisperModel
    model = WhisperModel(job["model"], device="cpu", compute_type="int8",
                         cpu_threads=6, local_files_only=True)
    words = []
    for clip in job["clips"]:
        segments, _ = model.transcribe(clip["path"], language=job["language"],
            word_timestamps=True, vad_filter=True, beam_size=job["beam"], condition_on_previous_text=False)
        for segment in segments:
            for word in segment.words or []:
                start = max(0, round(word.start*1000))
                end = min(clip["duration"], round(word.end*1000))
                words.append((clip["offset"]+start, clip["offset"]+end, word.word))
    return align(job["lines"], words, job["language"])


if __name__ == "__main__":
    print(json.dumps(main(json.load(sys.stdin))))
