"""Extract offline shot cues from existing keyframes, without inferring plot."""
import base64
import json
from pathlib import Path
import sys

import cv2
import numpy as np


def summarize_shots(prepared):
    model = np.frombuffer(Path(__file__).with_name('face_detection_yunet_2023mar.onnx').read_bytes(), np.uint8)
    detector = cv2.FaceDetectorYN.create('onnx', model, np.empty(0, np.uint8), (320, 320), score_threshold=.78)
    rows = []
    group = 0
    previous = None
    for shot in prepared['shots']:
        raw = base64.b64decode(shot['image'].split(',', 1)[1], validate=True)
        image = cv2.imdecode(np.frombuffer(raw, np.uint8), cv2.IMREAD_COLOR)
        if image is None:
            raise ValueError('could not decode a shot keyframe')
        height, width = image.shape[:2]
        detector.setInputSize((width, height))
        _, faces = detector.detect(image)
        faces = [] if faces is None else [face for face in faces if face[2] >= 16 and face[3] >= 16]
        hsv = cv2.cvtColor(image, cv2.COLOR_BGR2HSV)
        hue, saturation, light = cv2.split(hsv)
        sample = np.concatenate([hsv[:, :max(1, width//5)], hsv[:, -max(1, width//5):]], axis=1)
        histogram = cv2.calcHist([sample], [0, 1, 2], None, [12, 3, 4], [0, 180, 0, 256, 0, 256])
        cv2.normalize(histogram, histogram, alpha=1, norm_type=cv2.NORM_L1)
        if previous is None or cv2.compareHist(previous, histogram, cv2.HISTCMP_BHATTACHARYYA) > .69:
            group += 1
        previous = histogram
        brightness = float(np.median(light))
        lighting = '整体偏暗' if brightness < 67 else '整体明亮' if brightness > 167 else '整体亮度适中'
        colors = hue[(saturation > 65) & (light > 48)]
        palette = ''
        if colors.size >= light.size * .13:
            color_counts = np.bincount((colors.astype(np.int32) + 7) % 180 // 15, minlength=12)
            color_names = ['红', '橙', '黄', '黄绿', '绿', '青绿', '青', '青蓝', '蓝', '蓝紫', '紫', '品红']
            index = int(np.argmax(color_counts))
            if color_counts[index] >= colors.size * .23:
                palette = '，有明显' + color_names[index] + '色区域'
        size = '待核对（未检出清晰人脸）'
        detail = '关键帧未检出清晰人脸'
        if faces:
            x, y, w, h = max(faces, key=lambda face: face[2] * face[3])[:4]
            ratio = h / height
            label = ('特写' if ratio >= .48 else '近景' if ratio >= .26 else '中近景' if ratio >= .14 else '中远景')
            size = label + '（按人脸占比估计）'
            center = (x + w / 2) / width
            position = '左侧' if center < .35 else '右侧' if center > .65 else '中部'
            detail = f'检测到 {len(faces)} 张人脸，最大人脸位于画面{position}，约占画面高度 {ratio:.0%}'
        rows.append(dict(start_ms=shot['start_ms'], end_ms=shot['end_ms'], size=size,
                         scene=f'画面组 {group:02d}（按相邻画面色彩分组，地点待核对）',
                         visual=f'关键帧{lighting}{palette}；{detail}。'))
    return rows


if __name__ == '__main__':
    prepared = json.loads(Path(sys.argv[1]).read_text(encoding='utf-8'))
    print(json.dumps({'shots': summarize_shots(prepared)}, ensure_ascii=True))

