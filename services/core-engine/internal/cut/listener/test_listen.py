import json
import os
from pathlib import Path
import subprocess
import sys
import unittest

import numpy as np
from listen import prepare, LABELS


class TestListener(unittest.TestCase):
    def test_mapping(self):
        self.assertEqual(len(LABELS), 521)
        self.assertEqual([LABELS[i] for i in (48, 132, 453, 494)],
                         ["脚步声", "音乐", "嗖声", "静音"])

    def test_invalid(self):
        for raw in (b"", b"x", bytes(32000), b"\x01\x02" * 16000):
            with self.assertRaises(ValueError):
                prepare(raw)

    def test_attack(self):
        _, sync = prepare(bytes(16000) + b"\xff\x7f" + bytes(800))
        self.assertEqual(sync, 500000)

    def invoke(self, data):
        script = os.getenv("LISTENER_SCRIPT", str(Path(__file__).with_name("listen.py")))
        return subprocess.run([sys.executable, script, "--model", os.environ["LISTENER_MODEL"]],
                              input=data, capture_output=True, timeout=30)

    @unittest.skipUnless(os.getenv("LISTENER_MODEL"), "set LISTENER_MODEL for inference")
    def test_cli(self):
        silence = self.invoke(bytes(32000))
        self.assertNotEqual(silence.returncode, 0)
        self.assertFalse(silence.stdout)
        tone = np.sin(np.arange(48000) * 2 * np.pi * 440 / 16000)
        data = bytes(16000) + (tone * 16000).astype("<i2").tobytes()
        result = self.invoke(data)
        self.assertEqual(result.returncode, 0, result.stderr)
        obj = json.loads(result.stdout.decode("utf8"))
        self.assertEqual(set(obj), {"tags", "description", "confidence", "syncUs", "model"})
        self.assertIn("拨号音", obj["tags"])
        self.assertEqual(obj["syncUs"], 500000)
        self.assertTrue(0 < obj["confidence"] <= 1)

    @unittest.skipUnless(os.getenv("LISTENER_SAMPLE"), "set LISTENER_SAMPLE to speech_whistling2.wav")
    def test_recording(self):
        data = subprocess.check_output(["ffmpeg", "-v", "error", "-i", os.environ["LISTENER_SAMPLE"],
                                        "-ac", "1", "-ar", "16000", "-f", "s16le", "-"])
        obj = json.loads(self.invoke(data).stdout)
        self.assertTrue({"说话", "口哨"}.issubset(obj["tags"]))


if __name__ == "__main__":
    unittest.main()
