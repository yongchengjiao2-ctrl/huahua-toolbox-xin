def lama_model(config):
    import csv, os, shutil, tempfile
    from pathlib import Path
    folder = Path(config.LAMA_MODEL_PATH)
    target = folder / "big-lama.pt"
    manifest = folder / "fs_manifest.csv"
    if manifest.is_file():
        with manifest.open(encoding="utf-8-sig", newline="") as src:
            rows = list(csv.DictReader(src))
        parts = [(folder / ("big-lama_%d.pt" % i), int(row["filesize"]))
                 for i, row in enumerate(rows, 1)]
        expected = sum(size for _, size in parts)
        if expected and (not target.is_file() or target.stat().st_size != expected):
            if any(not p.is_file() or p.stat().st_size != size for p, size in parts):
                raise RuntimeError("LaMa 模型分卷缺失或损坏，请重新安装去字幕组件")
            tmp = tempfile.NamedTemporaryFile(dir=folder, delete=False)
            try:
                with tmp:
                    for p, _ in parts:
                        with p.open("rb") as src:
                            shutil.copyfileobj(src, tmp)
                os.replace(tmp.name, target)
            finally:
                if os.path.exists(tmp.name):
                    os.unlink(tmp.name)
    if not target.is_file() or target.stat().st_size < 1024:
        raise RuntimeError("未找到完整的 big-lama.pt，请重新安装去字幕组件")
    return target


def load_lama(base, config, cpu=False):
    import torch
    options = {"device": torch.device("cpu")} if cpu else {}
    with lama_model(config).open("rb") as weights:
        return base(model_path=weights, **options)


class ProgressWriter:
    def __init__(self, writer, frames, report):
        self.writer = writer
        self.frames = max(1, frames)
        self.report = report
        self.count = 0

    def write(self, frame):
        self.writer.write(frame)
        self.count += 1
        self.report(min(99, 50 + 50 * self.count / self.frames), False)

    def release(self):
        self.writer.release()


def prepare_detector(config):
    import os, uuid
    import paddle
    import onnxruntime as ort
    from paddleocr.tools.infer import utility
    from paddleocr.tools.infer.predict_det import TextDetector

    paddle.disable_signal_handler()
    args = utility.parse_args()
    args.det_algorithm = "DB"
    args.use_onnx = True
    args.use_gpu = False

    def cpu_detector():
        args.onnx_providers = ["CPUExecutionProvider"]
        opts = ort.SessionOptions()
        opts.intra_op_num_threads = min(4, os.cpu_count() or 1)
        opts.inter_op_num_threads = 1
        opts.add_session_config_entry("session.set_denormal_as_zero", "1")
        args.onnx_sess_options = opts
        detector = TextDetector(args)
        detector.hh_cpu = True
        return detector

    def load(path):
        args.det_model_dir = os.path.abspath(path)
        if not config.ONNX_PROVIDERS:
            return cpu_detector()
        args.onnx_providers = config.ONNX_PROVIDERS
        args.onnx_sess_options = None
        try:
            return TextDetector(args)
        except Exception:
            return cpu_detector()

    previous = os.getcwd()
    os.chdir(config.DET_MODEL_PATH)
    tmp = "hh-" + uuid.uuid4().hex + ".onnx"
    try:
        target = "model.onnx"
        if os.path.isfile(target) and os.path.getsize(target) > 1024:
            try:
                return load(target)
            except Exception:
                pass
        import paddle2onnx
        # The Windows converter cannot reliably open absolute Unicode paths.
        paddle2onnx.export(model_filename="inference.pdmodel", params_filename="inference.pdiparams",
                           save_file=tmp, opset_version=11, enable_onnx_checker=True)
        if not os.path.isfile(tmp) or os.path.getsize(tmp) < 1024:
            raise RuntimeError("字幕识别模型转换失败，请检查组件目录写入权限和磁盘空间")
        ort.InferenceSession(tmp, providers=["CPUExecutionProvider"])
        detector = load(tmp)
        os.replace(tmp, target)
        return detector
    finally:
        try:
            if os.path.isfile(tmp):
                os.remove(tmp)
        finally:
            os.chdir(previous)


def detect_region(detect, frame, area):
    import cv2
    top, bottom, left, right = area
    x, y = max(0, left-32), max(0, top-32)
    patch = frame[y:bottom+32, x:right+32]
    h, w = patch.shape[:2]
    scale = min(1, 544/max(w, h))
    small = cv2.resize(patch, (max(1, round(w*scale)), max(1, round(h*scale))), interpolation=cv2.INTER_AREA)
    boxes, elapsed = detect(small)
    if boxes.size:
        boxes = boxes.astype("float32")
        boxes[..., 0] = boxes[..., 0] * w / small.shape[1] + x
        boxes[..., 1] = boxes[..., 1] * h / small.shape[0] + y
    return boxes, elapsed


def bounded_ranges(split):
    def ranges(intervals, points):
        for start, end in split(intervals, points):
            while end-start >= 16:
                length = 15 if end-start == 16 else 16
                yield start, start+length-1
                start += length
            yield start, end
    return lambda intervals, points: list(ranges(intervals, points))


def bounded_painter(base, single=False):
    import cv2
    import numpy as np

    class RegionPainter(base):
        def __call__(self, frame, mask):
            return self.inpaint([frame],mask)[0]

        def inpaint(self, frames, mask):
            x, y, w, h = cv2.boundingRect(mask)
            if not w or not h:
                return frames
            region = np.s_[max(0, y-64):y+h+64, max(0, x-64):x+w+64]
            patch = mask[region]
            height, width = patch.shape[:2]
            scale = min(1, 768/max(height,width), (245760/(width*height))**0.5)
            size = tuple(max(128, round(d*scale/8)*8) for d in (width,height))
            small = [cv2.resize(frame[region],size,interpolation=cv2.INTER_AREA) for frame in frames]
            small_mask = cv2.resize(patch,size,interpolation=cv2.INTER_NEAREST)
            if single:
                filled = [super().__call__(small[0], small_mask)]
            else:
                filled = super().inpaint(small, small_mask)
            for frame, result in zip(frames,filled):
                cv2.copyTo(cv2.resize(result,(width,height)),patch,frame[region])
            return frames
    return RegionPainter
