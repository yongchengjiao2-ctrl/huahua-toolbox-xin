"""Read mono 16 kHz s16le on stdin. Emit one UTF-8 JSON object on success."""
import argparse
import json
from pathlib import Path
import sys

import numpy as np
from numpy.lib.stride_tricks import sliding_window_view

from labels import LABELS

PATCH = 15600
HOP = 7680


def prepare(raw):
    if not raw or len(raw) % 2:
        raise ValueError("expected nonempty s16le PCM")
    x = np.frombuffer(raw, dtype="<i2").astype(np.float32) / 32768
    x -= x.mean()
    # Locate the first substantial attack in 5 ms blocks.
    energy = np.mean(np.pad(x, (0, -len(x) % 80)).reshape(-1, 80) ** 2, axis=1)
    if energy.max() < 1e-8:
        raise ValueError("silent PCM")
    first = int(np.argmax(energy >= energy.max() * 0.01))
    last = len(energy) - int(np.argmax(energy[::-1] >= energy.max() * 0.0001))
    clip = x[max(0, first - 10) * 80:last * 80]
    if len(clip) < PATCH:
        left = (PATCH - len(clip)) // 2
        clip = np.pad(clip, (left, PATCH - len(clip) - left))
    else:
        clip = np.pad(clip, (0, (PATCH - len(clip)) % HOP))
    return clip, first * 5000


def mel_matrix():
    def mel(hz):
        return 1127 * np.log1p(hz / 700)
    edges = np.linspace(mel(125), mel(7500), 66)
    bins = mel(np.linspace(0, 8000, 257))[:, None]
    return np.maximum(0, 1 - abs(bins - edges[1:-1]) / (edges[1] - edges[0])).astype("f")


def classify(x, directory):
    import onnxruntime as ort
    options = ort.SessionOptions()
    options.intra_op_num_threads = 2
    session = ort.InferenceSession(str(directory / "yamnet.onnx"), options,
                                   providers=["CPUExecutionProvider"])
    window = np.hanning(401)[:-1].astype("f")
    filters = mel_matrix()
    scores = np.zeros(len(LABELS), dtype="f")
    for start in range(0, len(x) - PATCH + 1, 32 * HOP):
        chunk = x[start:start + 31 * HOP + PATCH]
        frames = sliding_window_view(chunk, 400)[::160]
        spectrum = abs(np.fft.rfft(frames * window, n=512)).astype("f")
        logmel = np.log(spectrum @ filters + 0.001)
        patches = sliding_window_view(logmel, (96, 64))[::48]
        predictions = session.run(None, {"patches": np.ascontiguousarray(patches)})[0]
        scores = np.maximum(scores, predictions.max(axis=0))
    scores[494] = 0  # padded short effects can also activate Silence
    best = float(scores.max())
    if not np.isfinite(best) or best <= 0:
        raise ValueError("invalid prediction")
    tags = [LABELS[i] for i in np.argsort(-scores)[:3]
            if scores[i] >= min(best, max(0.10, best * 0.30))]
    return tags, best


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--model", type=Path, required=True)
    args = parser.parse_args()
    clip, sync = prepare(sys.stdin.buffer.read())
    tags, confidence = classify(clip, args.model)
    result = dict(tags=tags, description="、".join(tags), confidence=confidence,
                  syncUs=sync, model="YAMNet-ONNX")
    sys.stdout.buffer.write(json.dumps(result, ensure_ascii=False).encode("utf-8"))


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        print(str(exc), file=sys.stderr)
        sys.exit(1)
