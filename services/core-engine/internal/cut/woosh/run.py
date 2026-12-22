"""One offline Woosh-DFlow request per CPU process."""
import argparse
import os
from pathlib import Path
import sys
import tempfile
import wave

RATE = 48000


def load_model(torch):
    from unittest.mock import patch
    from woosh.components.base import BaseComponent, LoadConfig
    from woosh.model.flowmap_from_pretrained import FlowMapFromPretrained

    # Keep computed buffers on CPU. Large random parameters are unnecessary
    # because the three local safetensors files supply their storage.
    register = torch.nn.Module.register_parameter

    def register_empty(module, name, param):
        if param is not None and param.device.type == "cpu" and param.numel() >= 65536:
            param = torch.nn.Parameter(param.to("meta"), param.requires_grad)
        register(module, name, param)

    def assign(component, state):
        with patch.object(torch.nn.Module, "register_parameter", register):
            result = component.load_state_dict(state, strict=False, assign=True)
        if result.unexpected_keys:
            print("Unused keys:", result.unexpected_keys[:3], file=sys.stderr)

    with patch.object(torch.nn.Module, "register_parameter", register_empty), \
         patch.object(BaseComponent, "_load_state_dict", assign):
        model = FlowMapFromPretrained(LoadConfig(path="checkpoints/Woosh-DFlow"))
    for name, param in model.named_parameters():
        if param.is_meta:
            raise RuntimeError(f"Missing weight: {name}")
    return model.eval()


def generate(root, prompt):
    os.environ.update(HF_HUB_OFFLINE="1", TRANSFORMERS_OFFLINE="1",
                      HF_HUB_DISABLE_TELEMETRY="1", CUDA_VISIBLE_DEVICES="",
                      TOKENIZERS_PARALLELISM="false")
    sys.dont_write_bytecode = True
    os.chdir(root)
    sys.path.insert(0, str(root))
    import torch
    torch.set_num_threads(min(4, os.cpu_count() or 1))
    from woosh.inference.flowmap_sampler import sample_euler

    model = load_model(torch)
    with torch.inference_mode():
        cond = model.get_cond({"audio": None, "description": [prompt]},
                              no_dropout=True, device="cpu")
        latent = sample_euler(model=model, noise=torch.randn(1, 128, 501),
                              cond=cond, num_steps=4, renoise=[0, .5, .5, .3], cfg=4.5)
        return model.autoencoder.inverse(latent)[0].reshape(-1).numpy()


def write_wav(path, audio, frames):
    import numpy as np
    if not np.isfinite(audio).all() or audio.size < frames:
        raise ValueError("Invalid model output")
    # Keep the strongest event with a short lead-in, even for brief cues.
    start = min(max(0, int(np.abs(audio).argmax()) - frames // 4), audio.size - frames)
    clip = audio[start:start + frames].copy()
    fade = np.linspace(0, 1, min(240, frames // 4))
    clip[:len(fade)] *= fade
    clip[-len(fade):] *= fade[::-1]
    peak = np.abs(clip).max()
    if peak < 1e-6:
        raise ValueError("Silent model output")
    pcm = np.rint(clip / peak * 30000).astype("<i2")
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as tmp:
        temp = Path(tmp.name)
    try:
        with wave.open(str(temp), "wb") as wav:
            wav.setparams((1, 2, RATE, frames, "NONE", "not compressed"))
            wav.writeframes(pcm.tobytes())
        os.replace(temp, path)
    finally:
        temp.unlink(missing_ok=True)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--root", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--duration", type=float, required=True)
    args = parser.parse_args()
    if not .001 <= args.duration <= 5:
        parser.error("duration must be 0.001 to 5 seconds")
    if not args.out.is_absolute() or args.out.suffix.lower() != ".wav":
        parser.error("expected an absolute .wav path")
    prompt = sys.stdin.buffer.read(8193)
    if len(prompt) > 8192 or not (prompt := prompt.decode("utf-8-sig").strip()):
        parser.error("expected a UTF-8 prompt of 1 to 8192 bytes")
    root = args.root.resolve(strict=True)
    for name in ("Woosh-DFlow", "TextConditionerA", "Woosh-AE"):
        if not (root / "checkpoints" / name / "weights.safetensors").is_file():
            parser.error(f"missing {name} weights")
    args.out.parent.mkdir(parents=True, exist_ok=True)
    write_wav(args.out, generate(root, prompt), round(args.duration * RATE))


if __name__ == "__main__":
    main()
