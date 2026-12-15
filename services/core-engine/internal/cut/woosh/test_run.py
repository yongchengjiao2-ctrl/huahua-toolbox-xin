import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
import wave

import numpy as np
import run


class WooshTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory(dir=Path.cwd())
        self.addCleanup(tmp.cleanup)
        self.out = Path(tmp.name) / "音效.wav"

    def invoke(self, root, seconds, prompt, output=None):
        return subprocess.run(
            [sys.executable, "-B", str(Path(run.__file__)), "--root", str(root),
             "--duration", seconds, "--out", str(output or self.out)],
            input=prompt, capture_output=True, timeout=240,
        )

    def test_errors(self):
        for seconds, prompt, out in [
            ("nan", b"door", None), ("0", b"door", None), ("6", b"door", None),
            ("1", b"  ", None), ("1", b"\xff", None), ("1", b"x" * 8193, None),
            ("1", b"door", "relative.wav"), ("1", b"door", None),
        ]:
            with self.subTest(seconds=seconds, size=len(prompt), out=out):
                result = self.invoke(self.out.parent, seconds, prompt, out)
                self.assertNotEqual(result.returncode, 0)
                self.assertFalse(self.out.exists())

    def check_pcm(self):
        with wave.open(str(self.out)) as wav:
            self.assertEqual(wav.getparams()[:5], (1, 2, 48000, 57600, "NONE"))
            pcm = np.frombuffer(wav.readframes(57600), "<i2")
            self.assertEqual(len(pcm), 57600)
            self.assertEqual(np.abs(pcm).max(), 30000)
            self.assertEqual((pcm[0], pcm[-1]), (0, 0))

    def test_crop_and_failure(self):
        audio = np.zeros(240000, dtype=np.float32)
        audio[220000] = .4
        run.write_wav(self.out, audio, 57600)
        self.check_pcm()
        for fill in (0, np.nan, np.inf):
            audio.fill(fill)
            with self.assertRaises(ValueError):
                run.write_wav(self.out, audio, 57600)
            self.check_pcm()

    @unittest.skipUnless(os.getenv("WOOSH_TEST_ROOT"), "set WOOSH_TEST_ROOT for CPU inference")
    def test_real(self):
        result = self.invoke(os.environ["WOOSH_TEST_ROOT"], "1.2",
                             b"A heavy wooden door slams shut with a sharp thud")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.check_pcm()


if __name__ == "__main__":
    unittest.main()
