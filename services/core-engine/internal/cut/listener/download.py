"""Convert Google's official YAMNet v1 weights to ONNX locally.
Architecture: https://github.com/tensorflow/models/tree/master/research/audioset/yamnet
"""
import argparse
import hashlib
import os
from pathlib import Path
import tempfile
from urllib.request import urlopen

import h5py
import numpy as np
import onnx
from onnx import helper as h, numpy_helper

URL = "https://storage.googleapis.com/audioset/yamnet.h5"
SHA256 = "13c3308955bbfaef262f175ac9c40e47b134573a93984f009220dd7cc12a1744"


def convert(weights):
    nodes, params = [], []
    current = "patches"

    def op(kind, *arrays, **kwargs):
        nonlocal current
        inputs = [current]
        for arr in arrays:
            name = f"p{len(params)}"
            params.append(numpy_helper.from_array(np.ascontiguousarray(arr), name))
            inputs.append(name)
        current = f"x{len(nodes)}"
        nodes.append(h.make_node(kind, inputs, [current], **kwargs))

    for i in range(1, 15):
        for part in (["conv"] if i == 1 else ["depthwise_conv", "pointwise_conv"]):
            prefix = f"layer{i}/{part}"
            depthwise = part == "depthwise_conv"
            key = "depthwise_kernel" if depthwise else "kernel"
            w = weights[f"{prefix}/{prefix}/{key}:0"][:]
            w = w.transpose(2, 3, 0, 1) if depthwise else w.transpose(3, 2, 0, 1)
            bn = weights[f"{prefix}/bn/{prefix}/bn"]
            # Fold inference batch normalization (gamma = 1) into convolution.
            scale = 1 / np.sqrt(bn["moving_variance:0"][:] + 1e-4)
            bias = bn["beta:0"][:] - bn["moving_mean:0"][:] * scale
            stride = 2 if i in (1, 3, 5, 7, 13) and part != "pointwise_conv" else 1
            op("Conv", w * scale[:, None, None, None], bias,
               strides=[stride, stride], auto_pad="SAME_UPPER",
               group=len(w) if depthwise else 1)
            op("Relu")
    op("GlobalAveragePool")
    op("Flatten")
    op("Gemm", weights["logits/logits/kernel:0"][:], weights["logits/logits/bias:0"][:])
    op("Sigmoid")
    graph = h.make_graph(nodes, "YAMNet",
                         [h.make_tensor_value_info("patches", 1, [None, 1, 96, 64])],
                         [h.make_tensor_value_info(current, 1, [None, 521])], params)
    model = h.make_model(graph, opset_imports=[h.make_opsetid("", 13)], ir_version=8)
    h.set_model_props(model, {"source": URL, "sha256": SHA256})
    onnx.checker.check_model(model)
    return model


def install(directory):
    directory.mkdir(parents=True, exist_ok=True)
    source = directory / "yamnet.h5"
    with tempfile.TemporaryDirectory(dir=directory) as tmp:
        if not source.exists():
            with urlopen(URL, timeout=90) as response:
                content = response.read(16_000_000)
            source = Path(tmp) / source.name
            source.write_bytes(content)
        if hashlib.sha256(source.read_bytes()).hexdigest() != SHA256:
            raise ValueError("yamnet.h5 SHA256 mismatch")
        with h5py.File(source) as weights:
            model = convert(weights)
        target = Path(tmp) / "yamnet.onnx"
        onnx.save(model, target)
        os.replace(target, directory / target.name)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--model", type=Path, required=True)
    install(parser.parse_args().model)
