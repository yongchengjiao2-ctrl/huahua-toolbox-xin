import html
import json
import os
import re
import sys
import shutil
import tempfile
import threading
import time
import uuid

import warnings
import faulthandler

faulthandler.enable(all_threads=True)


def huahua_local_network_environment(environ):
    for key in ("HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"):
        environ.pop(key, None)
    environ["NO_PROXY"] = "127.0.0.1,localhost,::1"
    environ["no_proxy"] = environ["NO_PROXY"]
    environ["GRADIO_ANALYTICS_ENABLED"] = "False"


huahua_local_network_environment(os.environ)

warnings.filterwarnings("ignore", category=FutureWarning)
warnings.filterwarnings("ignore", category=UserWarning)

import pandas as pd

current_dir = os.path.dirname(os.path.abspath(__file__))
os.chdir(current_dir)
sys.path.append(current_dir)
sys.path.append(os.path.join(current_dir, "indextts"))
print(f"[huahua] TTS script directory: {current_dir}", flush=True)

import argparse
parser = argparse.ArgumentParser(
    description="IndexTTS WebUI",
    formatter_class=argparse.ArgumentDefaultsHelpFormatter,
)
parser.add_argument("--verbose", action="store_true", default=False, help="Enable verbose mode")
parser.add_argument("--port", type=int, default=7860, help="Port to run the web UI on")
parser.add_argument("--host", type=str, default="127.0.0.1", help="Host to run the web UI on")
parser.add_argument("--model_dir", type=str, default="./checkpoints", help="Model checkpoints directory")
parser.add_argument("--fp16", action="store_true", default=False, help="Use FP16 for inference if available")
parser.add_argument("--deepspeed", action="store_true", default=False, help="Use DeepSpeed to accelerate if available")
parser.add_argument("--cuda_kernel", action="store_true", default=False, help="Use CUDA kernel for inference if available")
parser.add_argument("--gui_seg_tokens", type=int, default=120, help="GUI: Max tokens per generation segment")
cmd_args = parser.parse_args()
print(f"[huahua] TTS args: host={cmd_args.host}, port={cmd_args.port}, model_dir={cmd_args.model_dir}", flush=True)

if not os.path.exists(cmd_args.model_dir):
    print(f"Model directory {cmd_args.model_dir} does not exist. Please download the model first.")
    sys.exit(1)

for file in [
    "bpe.model",
    "gpt.pth",
    "config.yaml",
    "s2mel.pth",
    "wav2vec2bert_stats.pt"
]:
    file_path = os.path.join(cmd_args.model_dir, file)
    if not os.path.exists(file_path):
        print(f"Required file {file_path} does not exist. Please download it.")
        sys.exit(1)
print("[huahua] TTS model files checked.", flush=True)

print("[huahua] Importing Gradio and IndexTTS2...", flush=True)
import gradio as gr
from indextts.infer_v2 import IndexTTS2
from tools.i18n.i18n import I18nAuto
print("[huahua] Python modules imported. Loading TTS model...", flush=True)

i18n = I18nAuto(language="Auto")
MODE = 'local'
tts = IndexTTS2(model_dir=cmd_args.model_dir,
                cfg_path=os.path.join(cmd_args.model_dir, "config.yaml"),
                use_fp16=cmd_args.fp16,
                use_deepspeed=cmd_args.deepspeed,
                use_cuda_kernel=cmd_args.cuda_kernel,
                )
print("[huahua] TTS model loaded. Building WebUI...", flush=True)
# 支持的语言列表
LANGUAGES = {
    "中文": "zh_CN",
    "English": "en_US"
}
EMO_CHOICES_ALL = [i18n("与音色参考音频相同"),
                i18n("使用情感参考音频"),
                i18n("使用情感向量控制"),
                i18n("使用情感描述文本控制")]
EMO_CHOICES_OFFICIAL = EMO_CHOICES_ALL  # skip experimental features

os.makedirs("outputs/tasks",exist_ok=True)
os.makedirs("prompts",exist_ok=True)

MAX_LENGTH_TO_USE_SPEED = 70

def huahua_current_output_dir():
    # The toolbox replaces this small config file atomically. Do not restart the
    # model or its HTTP upload endpoint when a user changes the save directory.
    config = os.environ.get("HUAHUA_TTS_OUTPUT_CONFIG")
    if config:
        try:
            with open(config, "r", encoding="utf-8-sig") as stream:
                configured = stream.read().strip()
            if configured:
                return configured
        except OSError:
            pass
    return os.environ.get("HUAHUA_TTS_OUTPUT_DIR") or os.environ.get("TTS_OUTPUT_DIR") or "outputs"


def huahua_tts_output_path(text):
    output_dir = huahua_current_output_dir()
    os.makedirs(output_dir, exist_ok=True)
    name = (text or "").strip().replace("\r", " ").replace("\n", " ")
    name = re.sub(r'[<>:"/\\|?*\x00-\x1f]+', "_", name)
    name = re.sub(r"\s+", " ", name).strip(" .")
    if not name:
        name = f"配音_{int(time.time())}"
    if len(name) > 80:
        name = name[:80].strip(" .")
    path = os.path.join(output_dir, name + ".wav")
    if not os.path.exists(path):
        return path
    i = 2
    while True:
        candidate = os.path.join(output_dir, f"{name}_{i}.wav")
        if not os.path.exists(candidate):
            return candidate
        i += 1


def huahua_gradio_allowed_paths():
    paths = [
        current_dir,
        os.path.join(current_dir, "outputs"),
        tempfile.gettempdir(),
    ]
    output_dir = os.environ.get("HUAHUA_TTS_OUTPUT_DIR") or os.environ.get("TTS_OUTPUT_DIR")
    if output_dir:
        paths.append(output_dir)

    clean_paths = []
    seen = set()
    for path in paths:
        try:
            absolute = os.path.abspath(path)
        except Exception:
            absolute = path
        key = absolute.lower()
        if key not in seen:
            clean_paths.append(absolute)
            seen.add(key)
    return clean_paths

example_cases = []
with open("examples/cases.jsonl", "r", encoding="utf-8") as f:
    for line in f:
        line = line.strip()
        if not line:
            continue
        example = json.loads(line)
        if example.get("emo_audio",None):
            emo_audio_path = os.path.join("examples",example["emo_audio"])
        else:
            emo_audio_path = None

        example_cases.append([os.path.join("examples", example.get("prompt_audio", "sample_prompt.wav")),
                              EMO_CHOICES_ALL[example.get("emo_mode",0)],
                              example.get("text"),
                             emo_audio_path,
                             example.get("emo_weight",1.0),
                             example.get("emo_text",""),
                             example.get("emo_vec_1",0),
                             example.get("emo_vec_2",0),
                             example.get("emo_vec_3",0),
                             example.get("emo_vec_4",0),
                             example.get("emo_vec_5",0),
                             example.get("emo_vec_6",0),
                             example.get("emo_vec_7",0),
                             example.get("emo_vec_8",0),
                             ])

def get_example_cases(include_experimental = False):
    if include_experimental:
        return example_cases  # show every example

    # exclude emotion control mode 3 (emotion from text description)
    return [x for x in example_cases if x[1] != EMO_CHOICES_ALL[3]]

def gen_single(emo_control_method,prompt, text,
               emo_ref_path, emo_weight,
               vec1, vec2, vec3, vec4, vec5, vec6, vec7, vec8,
               emo_text,emo_random,
               max_text_tokens_per_segment=120,
                *args, progress=gr.Progress()):
    if not prompt or not os.path.exists(prompt):
        raise gr.Error("请先上传有效的音色参考音频。")
    if not (text or "").strip():
        raise gr.Error("请输入需要配音的文字。")

    # 推理始终写入本机纯英文临时路径。不能直接让模型写入中文个人目录，
    # 否则部分 Windows/Python 环境会在音频已经生成后卡在 Gradio 返回阶段。
    output_path = huahua_tts_output_path(text)
    preview_dir = os.path.join(tempfile.gettempdir(), "HuahuaToolbox", "tts-preview")
    os.makedirs(preview_dir, exist_ok=True)
    inference_path = os.path.join(preview_dir, "tts_" + uuid.uuid4().hex + ".wav")
    # set gradio progress
    tts.gr_progress = progress
    do_sample, top_p, top_k, temperature, \
        length_penalty, num_beams, repetition_penalty, max_mel_tokens = args
    kwargs = {
        "do_sample": bool(do_sample),
        "top_p": float(top_p),
        "top_k": int(top_k) if int(top_k) > 0 else None,
        "temperature": float(temperature),
        "length_penalty": float(length_penalty),
        "num_beams": num_beams,
        "repetition_penalty": float(repetition_penalty),
        "max_mel_tokens": int(max_mel_tokens),
        # "typical_sampling": bool(typical_sampling),
        # "typical_mass": float(typical_mass),
    }
    if type(emo_control_method) is not int:
        emo_control_method = emo_control_method.value
    if emo_control_method == 0:  # emotion from speaker
        emo_ref_path = None  # remove external reference audio
    if emo_control_method == 1:  # emotion from reference audio
        pass
    if emo_control_method == 2:  # emotion from custom vectors
        vec = [vec1, vec2, vec3, vec4, vec5, vec6, vec7, vec8]
        vec = tts.normalize_emo_vec(vec, apply_bias=True)
    else:
        # don't use the emotion vector inputs for the other modes
        vec = None

    if emo_text == "":
        # erase empty emotion descriptions; `infer()` will then automatically use the main prompt
        emo_text = None

    print(f"Emo control mode:{emo_control_method},weight:{emo_weight},vec:{vec}")
    try:
        output = tts.infer(spk_audio_prompt=prompt, text=text,
                           output_path=inference_path,
                           emo_audio_prompt=emo_ref_path, emo_alpha=emo_weight,
                           emo_vector=vec,
                           use_emo_text=(emo_control_method==3), emo_text=emo_text,use_random=emo_random,
                           verbose=cmd_args.verbose,
                           max_text_tokens_per_segment=int(max_text_tokens_per_segment),
                           **kwargs)

        if isinstance(output, (list, tuple)):
            source_output = next((x for x in output if isinstance(x, str) and os.path.exists(x)), None)
        elif isinstance(output, str):
            source_output = output
        else:
            source_output = None

        if not source_output and os.path.exists(inference_path):
            source_output = inference_path
        if not source_output or not os.path.exists(source_output):
            raise RuntimeError("模型运行结束，但没有生成可用的 WAV 文件")

        os.makedirs(os.path.dirname(output_path), exist_ok=True)
        shutil.copy2(source_output, output_path)
        if not os.path.exists(output_path) or os.path.getsize(output_path) <= 44:
            raise RuntimeError("音频未能完整保存到所选输出目录")

        print(f"[huahua] TTS output saved: {output_path}", flush=True)
        # 返回本机临时预览文件，避免 Gradio 再次复制中文目标路径时卡住。
        # 个人输出目录中的正式文件已经在上面保存完成。
        return source_output
    except gr.Error:
        raise
    except Exception as generation_error:
        print(f"[huahua] TTS generation failed: {generation_error}", flush=True)
        raise gr.Error("生成音频失败：" + str(generation_error))

def update_prompt_audio():
    update_button = gr.update(interactive=True)
    return update_button

def create_warning_message(warning_text):
    return gr.HTML(f"<div style=\"padding: 0.5em 0.8em; border-radius: 0.5em; background: #ffa87d; color: #000; font-weight: bold\">{html.escape(warning_text)}</div>")

def create_experimental_warning_message():
    return create_warning_message(i18n('提示：此功能为实验版，结果尚不稳定，我们正在持续优化中。'))

HUAHUA_GRADIO_SKIN_CSS = r"""
/* 花花工具箱 · TTS 配音原生界面暖白皮肤（Index-TTS2 / VoxCPM2 通用，Gradio 4/5/6）
   同一份样式由 tools/tts-patches/webui.py 内联加载，并由桌面壳 TtsHost 注入到 VoxCPM2 原生视口。 */
:root,
.dark,
.gradio-container,
.dark .gradio-container {
  --hh-bg: #fffcf7;
  --hh-surface: #ffffff;
  --hh-surface-2: #fffaf2;
  --hh-line: rgba(150, 100, 40, 0.13);
  --hh-line-strong: rgba(150, 100, 40, 0.24);
  --hh-text: #2b2117;
  --hh-text-2: #6a5a48;
  --hh-text-3: #a3927e;
  --hh-accent: #fa9a1f;
  --hh-accent-2: #ff7b3d;
  --hh-accent-soft: #fff3df;

  --body-background-fill: var(--hh-bg) !important;
  --background-fill-primary: var(--hh-surface) !important;
  --background-fill-secondary: var(--hh-surface-2) !important;
  --block-background-fill: var(--hh-surface) !important;
  --block-border-color: var(--hh-line) !important;
  --block-border-width: 1px !important;
  --block-radius: 14px !important;
  --block-shadow: 0 1px 2px rgba(140, 90, 30, 0.06) !important;
  --block-padding: 12px 14px !important;
  --block-label-background-fill: var(--hh-accent-soft) !important;
  --block-label-text-color: #c46a00 !important;
  --block-label-border-color: transparent !important;
  --block-label-radius: 8px !important;
  --block-title-text-color: var(--hh-text) !important;
  --block-info-text-color: var(--hh-text-3) !important;
  --body-text-color: var(--hh-text) !important;
  --body-text-color-subdued: var(--hh-text-2) !important;
  --border-color-primary: var(--hh-line) !important;
  --border-color-accent: var(--hh-accent) !important;
  --panel-background-fill: var(--hh-surface-2) !important;
  --panel-border-color: var(--hh-line) !important;
  --input-background-fill: #fffdf9 !important;
  --input-background-fill-focus: #ffffff !important;
  --input-border-color: var(--hh-line-strong) !important;
  --input-border-color-focus: var(--hh-accent) !important;
  --input-shadow-focus: 0 0 0 3px rgba(250, 154, 31, 0.18) !important;
  --input-radius: 10px !important;
  --color-accent: var(--hh-accent) !important;
  --color-accent-soft: var(--hh-accent-soft) !important;
  --slider-color: var(--hh-accent) !important;
  --checkbox-background-color-selected: var(--hh-accent) !important;
  --checkbox-border-color-selected: var(--hh-accent) !important;
  --checkbox-label-background-fill-selected: var(--hh-accent-soft) !important;
  --checkbox-label-border-color-selected: var(--hh-accent) !important;
  --checkbox-label-text-color-selected: #8a4a00 !important;
  --checkbox-label-background-fill: #fffdf9 !important;
  --checkbox-label-border-color: var(--hh-line) !important;
  --button-primary-background-fill: linear-gradient(120deg, #ffc84a 0%, #ffa12e 52%, #ff7b3d 100%) !important;
  --button-primary-background-fill-hover: linear-gradient(120deg, #ffbf33 0%, #ff9419 52%, #f56a2a 100%) !important;
  --button-primary-text-color: #ffffff !important;
  --button-primary-border-color: transparent !important;
  --button-secondary-background-fill: #ffffff !important;
  --button-secondary-background-fill-hover: var(--hh-surface-2) !important;
  --button-secondary-text-color: var(--hh-text) !important;
  --button-secondary-border-color: var(--hh-line-strong) !important;
  --button-large-radius: 12px !important;
  --button-small-radius: 9px !important;
  --link-text-color: #c46a00 !important;
  --table-even-background-fill: #ffffff !important;
  --table-odd-background-fill: var(--hh-surface-2) !important;
  --table-border-color: var(--hh-line) !important;
  --font: "Inter", "Microsoft YaHei UI", "PingFang SC", "Noto Sans SC", system-ui, sans-serif !important;
  color-scheme: light;
}

html,
body,
gradio-app {
  background: var(--hh-bg) !important;
  color: var(--hh-text) !important;
}

gradio-app,
.gradio-container,
.gradio-container > .main,
.gradio-container .contain {
  max-width: 100% !important;
  width: 100% !important;
  margin: 0 !important;
}

.gradio-container {
  padding: 10px 14px 18px !important;
  background:
    radial-gradient(900px 420px at 12% -8%, rgba(255, 214, 150, 0.32), transparent 70%),
    var(--hh-bg) !important;
}

footer,
.show-api,
.built-with {
  display: none !important;
}

/* 顶部品牌条 */
.hh-brandbar {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 14px;
  margin-bottom: 6px;
  border-radius: 14px;
  background: rgba(255, 255, 255, 0.78);
  border: 1px solid var(--hh-line);
  box-shadow: 0 10px 28px -18px rgba(170, 110, 30, 0.35);
}
.hh-brandbar .hh-dot {
  width: 30px;
  height: 30px;
  border-radius: 9px;
  display: grid;
  place-items: center;
  background: linear-gradient(120deg, #ffc84a, #ff7b3d);
  color: #fff;
  font-weight: 800;
  font-size: 15px;
}
.hh-brandbar b {
  font-size: 15px;
  color: var(--hh-text);
}
.hh-brandbar small {
  color: var(--hh-text-3);
  font-size: 12px;
}
.hh-brandbar .hh-chip {
  margin-left: auto;
  padding: 3px 10px;
  border-radius: 999px;
  background: var(--hh-accent-soft);
  color: #c46a00;
  font-size: 12px;
  font-weight: 600;
}

/* 分步卡片标题 */
.hh-step {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 2px 0 2px;
  font-size: 13px;
  font-weight: 700;
  color: var(--hh-text);
}
.hh-step i {
  font-style: normal;
  width: 20px;
  height: 20px;
  border-radius: 6px;
  display: inline-grid;
  place-items: center;
  font-size: 11px;
  color: #fff;
  background: linear-gradient(120deg, #ffc84a, #ff7b3d);
}
.hh-step span {
  font-weight: 400;
  color: var(--hh-text-3);
  font-size: 12px;
}

.hh-card {
  background: var(--hh-surface) !important;
  border: 1px solid var(--hh-line) !important;
  border-radius: 16px !important;
  padding: 12px !important;
  box-shadow: 0 12px 30px -22px rgba(170, 110, 30, 0.4) !important;
  gap: 10px !important;
}

/* Tab 栏 */
.tab-nav,
[role="tablist"] {
  border-bottom: 1px solid var(--hh-line) !important;
  gap: 4px !important;
}
.tab-nav button,
[role="tablist"] > button {
  border-radius: 10px 10px 0 0 !important;
  color: var(--hh-text-2) !important;
  font-weight: 600 !important;
}
.tab-nav button.selected,
[role="tablist"] > button.selected,
[role="tablist"] > button[aria-selected="true"] {
  color: #c46a00 !important;
  border-color: var(--hh-accent) !important;
  background: transparent !important;
}

/* 生成按钮 */
button.primary,
.primary.lg,
button.lg.primary {
  min-height: 46px !important;
  font-size: 15px !important;
  font-weight: 700 !important;
  letter-spacing: 0.04em;
  box-shadow: 0 10px 24px -12px rgba(255, 123, 61, 0.65) !important;
}

textarea {
  line-height: 1.7 !important;
  font-size: 14px !important;
}

h1,
h2 {
  color: var(--hh-text) !important;
}

::-webkit-scrollbar {
  width: 10px;
  height: 10px;
}
::-webkit-scrollbar-thumb {
  background: rgba(150, 100, 40, 0.22);
  border-radius: 999px;
  border: 2px solid transparent;
  background-clip: content-box;
}
"""


def huahua_blocks_kwargs():
    """暖白花花主题：按当前 Gradio 版本的签名注入 theme / css（Gradio 6 起改由 launch() 接收）。"""
    import inspect
    kwargs = {"title": "花花 TTS 配音 1 · Index-TTS2"}
    try:
        params = inspect.signature(gr.Blocks.__init__).parameters
    except Exception:
        params = {}
    if "css" in params:
        kwargs["css"] = HUAHUA_GRADIO_SKIN_CSS
    if "theme" in params:
        try:
            kwargs["theme"] = gr.themes.Soft(primary_hue="orange", secondary_hue="amber", neutral_hue="stone", radius_size="lg")
        except Exception:
            pass
    return kwargs


def huahua_launch_kwargs():
    import inspect
    extra = {}
    try:
        params = inspect.signature(demo.launch).parameters
    except Exception:
        params = {}
    if "css" in params and "css" not in huahua_blocks_kwargs():
        extra["css"] = HUAHUA_GRADIO_SKIN_CSS
    return extra


def huahua_step(index, title, hint=""):
    hint_html = f"<span>{html.escape(hint)}</span>" if hint else ""
    return gr.HTML(f'<div class="hh-step"><i>{index}</i>{html.escape(title)}{hint_html}</div>')


with gr.Blocks(**huahua_blocks_kwargs()) as demo:
    mutex = threading.Lock()
    gr.HTML(f'''
    <div class="hh-brandbar">
      <span class="hh-dot">花</span>
      <div><b>TTS 配音 1 · Index-TTS2</b><br/><small>本机离线推理 · 参考音色克隆 · 情感可控</small></div>
      <span class="hh-chip">模型 {html.escape(str(tts.model_version or '1.0'))}</span>
    </div>
    ''')

    with gr.Tab(i18n("音频生成")):
        os.makedirs("prompts",exist_ok=True)
        prompt_list = os.listdir("prompts")
        default = ''
        if prompt_list:
            default = prompt_list[0]
        with gr.Row(equal_height=False):
            # 左栏：音色参考 + 情感控制
            with gr.Column(scale=5, min_width=320, elem_classes=["hh-card"]):
                huahua_step(1, "音色参考", "上传或录制 3~10 秒干净人声")
                prompt_audio = gr.Audio(label=i18n("音色参考音频"),key="prompt_audio",
                                        sources=["upload","microphone"],type="filepath")
                huahua_step(2, "情感控制", "默认与音色参考一致")
                emo_control_method = gr.Radio(
                    choices=EMO_CHOICES_OFFICIAL,
                    type="index",
                    value=EMO_CHOICES_OFFICIAL[0],label=i18n("情感控制方式"))
                # we MUST have an extra, INVISIBLE list of *all* emotion control
                # methods so that gr.Dataset() can fetch ALL control mode labels!
                # otherwise, the gr.Dataset()'s experimental labels would be empty!
                emo_control_method_all = gr.Radio(
                    choices=EMO_CHOICES_ALL,
                    type="index",
                    value=EMO_CHOICES_ALL[0], label=i18n("情感控制方式"),
                    visible=False)  # do not render
                # 情感参考音频部分
                with gr.Group(visible=False) as emotion_reference_group:
                    emo_upload = gr.Audio(label=i18n("上传情感参考音频"), type="filepath")

                # 情感随机采样
                with gr.Row(visible=False) as emotion_randomize_group:
                    emo_random = gr.Checkbox(label=i18n("情感随机采样"), value=False)

                # 情感向量控制部分
                with gr.Group(visible=False) as emotion_vector_group:
                    with gr.Row():
                        with gr.Column(min_width=140):
                            vec1 = gr.Slider(label=i18n("喜"), minimum=0.0, maximum=1.0, value=0.0, step=0.05)
                            vec2 = gr.Slider(label=i18n("怒"), minimum=0.0, maximum=1.0, value=0.0, step=0.05)
                            vec3 = gr.Slider(label=i18n("哀"), minimum=0.0, maximum=1.0, value=0.0, step=0.05)
                            vec4 = gr.Slider(label=i18n("惧"), minimum=0.0, maximum=1.0, value=0.0, step=0.05)
                        with gr.Column(min_width=140):
                            vec5 = gr.Slider(label=i18n("厌恶"), minimum=0.0, maximum=1.0, value=0.0, step=0.05)
                            vec6 = gr.Slider(label=i18n("低落"), minimum=0.0, maximum=1.0, value=0.0, step=0.05)
                            vec7 = gr.Slider(label=i18n("惊喜"), minimum=0.0, maximum=1.0, value=0.0, step=0.05)
                            vec8 = gr.Slider(label=i18n("平静"), minimum=0.0, maximum=1.0, value=0.0, step=0.05)

                with gr.Group(visible=False) as emo_text_group:
                    create_experimental_warning_message()
                    emo_text = gr.Textbox(label=i18n("情感描述文本"),
                                          placeholder=i18n("请输入情绪描述（或留空以自动使用目标文本作为情绪描述）"),
                                          value="",
                                          info=i18n("例如：委屈巴巴、危险在悄悄逼近"))

                with gr.Row(visible=False) as emo_weight_group:
                    emo_weight = gr.Slider(label=i18n("情感权重"), minimum=0.0, maximum=1.0, value=0.65, step=0.01)

                experimental_checkbox = gr.Checkbox(label=i18n("显示实验功能"), value=False)

            # 右栏：台词文本 + 生成 + 结果
            with gr.Column(scale=7, min_width=380, elem_classes=["hh-card"]):
                huahua_step(3, "台词文本", "支持整段粘贴，自动按 Token 分句")
                input_text_single = gr.TextArea(label=i18n("文本"),key="input_text_single", lines=9, placeholder=i18n("请输入目标文本"), info=f"{i18n('当前模型版本')}{tts.model_version or '1.0'}")
                gen_button = gr.Button(i18n("生成语音"), key="gen_button", interactive=True, variant="primary", size="lg")
                huahua_step(4, "生成结果", "可直接试听、下载")
                output_audio = gr.Audio(label=i18n("生成结果"), visible=True,key="output_audio")

        with gr.Accordion(i18n("高级生成参数设置"), open=False, visible=True) as advanced_settings_group:
            with gr.Row():
                with gr.Column(scale=1):
                    gr.Markdown(f"**{i18n('GPT2 采样设置')}** _{i18n('参数会影响音频多样性和生成速度详见')} [Generation strategies](https://huggingface.co/docs/transformers/main/en/generation_strategies)._")
                    with gr.Row():
                        do_sample = gr.Checkbox(label="do_sample", value=True, info=i18n("是否进行采样"))
                        temperature = gr.Slider(label="temperature", minimum=0.1, maximum=2.0, value=0.8, step=0.1)
                    with gr.Row():
                        top_p = gr.Slider(label="top_p", minimum=0.0, maximum=1.0, value=0.8, step=0.01)
                        top_k = gr.Slider(label="top_k", minimum=0, maximum=100, value=30, step=1)
                        num_beams = gr.Slider(label="num_beams", value=3, minimum=1, maximum=10, step=1)
                    with gr.Row():
                        repetition_penalty = gr.Number(label="repetition_penalty", precision=None, value=10.0, minimum=0.1, maximum=20.0, step=0.1)
                        length_penalty = gr.Number(label="length_penalty", precision=None, value=0.0, minimum=-2.0, maximum=2.0, step=0.1)
                    max_mel_tokens = gr.Slider(label="max_mel_tokens", value=1500, minimum=50, maximum=tts.cfg.gpt.max_mel_tokens, step=10, info=i18n("生成Token最大数量，过小导致音频被截断"), key="max_mel_tokens")
                    # with gr.Row():
                    #     typical_sampling = gr.Checkbox(label="typical_sampling", value=False, info="不建议使用")
                    #     typical_mass = gr.Slider(label="typical_mass", value=0.9, minimum=0.0, maximum=1.0, step=0.1)
                with gr.Column(scale=2):
                    gr.Markdown(f'**{i18n("分句设置")}** _{i18n("参数会影响音频质量和生成速度")}_')
                    with gr.Row():
                        initial_value = max(20, min(tts.cfg.gpt.max_text_tokens, cmd_args.gui_seg_tokens))
                        max_text_tokens_per_segment = gr.Slider(
                            label=i18n("分句最大Token数"), value=initial_value, minimum=20, maximum=tts.cfg.gpt.max_text_tokens, step=2, key="max_text_tokens_per_segment",
                            info=i18n("建议80~200之间，值越大，分句越长；值越小，分句越碎；过小过大都可能导致音频质量不高"),
                        )
                    with gr.Accordion(i18n("预览分句结果"), open=True) as segments_settings:
                        segments_preview = gr.Dataframe(
                            headers=[i18n("序号"), i18n("分句内容"), i18n("Token数")],
                            key="segments_preview",
                            wrap=True,
                        )
            advanced_params = [
                do_sample, top_p, top_k, temperature,
                length_penalty, num_beams, repetition_penalty, max_mel_tokens,
                # typical_sampling, typical_mass,
            ]

        # we must use `gr.Dataset` to support dynamic UI rewrites, since `gr.Examples`
        # binds tightly to UI and always restores the initial state of all components,
        # such as the list of available choices in emo_control_method.
        example_table = gr.Dataset(label=i18n("示例（点击一键填入）"),
            samples_per_page=20,
            samples=get_example_cases(include_experimental=False),
            type="values",
            # these components are NOT "connected". it just reads the column labels/available
            # states from them, so we MUST link to the "all options" versions of all components,
            # such as `emo_control_method_all` (to be able to see EXPERIMENTAL text labels)!
            components=[prompt_audio,
                        emo_control_method_all,  # important: support all mode labels!
                        input_text_single,
                        emo_upload,
                        emo_weight,
                        emo_text,
                        vec1, vec2, vec3, vec4, vec5, vec6, vec7, vec8]
        )

    def on_example_click(example):
        print(f"Example clicked: ({len(example)} values) = {example!r}")
        return (
            gr.update(value=example[0]),
            gr.update(value=example[1]),
            gr.update(value=example[2]),
            gr.update(value=example[3]),
            gr.update(value=example[4]),
            gr.update(value=example[5]),
            gr.update(value=example[6]),
            gr.update(value=example[7]),
            gr.update(value=example[8]),
            gr.update(value=example[9]),
            gr.update(value=example[10]),
            gr.update(value=example[11]),
            gr.update(value=example[12]),
            gr.update(value=example[13]),
        )

    # click() event works on both desktop and mobile UI
    example_table.click(on_example_click,
                        inputs=[example_table],
                        outputs=[prompt_audio,
                                 emo_control_method,
                                 input_text_single,
                                 emo_upload,
                                 emo_weight,
                                 emo_text,
                                 vec1, vec2, vec3, vec4, vec5, vec6, vec7, vec8]
    )

    def on_input_text_change(text, max_text_tokens_per_segment):
        if text and len(text) > 0:
            text_tokens_list = tts.tokenizer.tokenize(text)

            segments = tts.tokenizer.split_segments(text_tokens_list, max_text_tokens_per_segment=int(max_text_tokens_per_segment))
            data = []
            for i, s in enumerate(segments):
                segment_str = ''.join(s)
                tokens_count = len(s)
                data.append([i, segment_str, tokens_count])
            return {
                segments_preview: gr.update(value=data, visible=True, type="array"),
            }
        else:
            df = pd.DataFrame([], columns=[i18n("序号"), i18n("分句内容"), i18n("Token数")])
            return {
                segments_preview: gr.update(value=df),
            }

    def on_method_change(emo_control_method):
        if emo_control_method == 1:  # emotion reference audio
            return (gr.update(visible=True),
                    gr.update(visible=False),
                    gr.update(visible=False),
                    gr.update(visible=False),
                    gr.update(visible=True)
                    )
        elif emo_control_method == 2:  # emotion vectors
            return (gr.update(visible=False),
                    gr.update(visible=True),
                    gr.update(visible=True),
                    gr.update(visible=False),
                    gr.update(visible=True)
                    )
        elif emo_control_method == 3:  # emotion text description
            return (gr.update(visible=False),
                    gr.update(visible=True),
                    gr.update(visible=False),
                    gr.update(visible=True),
                    gr.update(visible=True)
                    )
        else:  # 0: same as speaker voice
            return (gr.update(visible=False),
                    gr.update(visible=False),
                    gr.update(visible=False),
                    gr.update(visible=False),
                    gr.update(visible=False)
                    )

    emo_control_method.change(on_method_change,
        inputs=[emo_control_method],
        outputs=[emotion_reference_group,
                 emotion_randomize_group,
                 emotion_vector_group,
                 emo_text_group,
                 emo_weight_group]
    )

    def on_experimental_change(is_experimental, current_mode_index):
        # 切换情感控制选项
        new_choices = EMO_CHOICES_ALL if is_experimental else EMO_CHOICES_OFFICIAL
        # if their current mode selection doesn't exist in new choices, reset to 0.
        # we don't verify that OLD index means the same in NEW list, since we KNOW it does.
        new_index = current_mode_index if current_mode_index < len(new_choices) else 0

        return (
            gr.update(choices=new_choices, value=new_choices[new_index]),
            gr.update(samples=get_example_cases(include_experimental=is_experimental)),
        )

    experimental_checkbox.change(
        on_experimental_change,
        inputs=[experimental_checkbox, emo_control_method],
        outputs=[emo_control_method, example_table]
    )

    input_text_single.change(
        on_input_text_change,
        inputs=[input_text_single, max_text_tokens_per_segment],
        outputs=[segments_preview]
    )

    max_text_tokens_per_segment.change(
        on_input_text_change,
        inputs=[input_text_single, max_text_tokens_per_segment],
        outputs=[segments_preview]
    )

    prompt_audio.upload(update_prompt_audio,
                         inputs=[],
                         outputs=[gen_button])

    gen_button.click(gen_single,
                     inputs=[emo_control_method,prompt_audio, input_text_single, emo_upload, emo_weight,
                            vec1, vec2, vec3, vec4, vec5, vec6, vec7, vec8,
                             emo_text,emo_random,
                             max_text_tokens_per_segment,
                             *advanced_params,
                     ],
                     outputs=[output_audio],
                     concurrency_limit=1,
                     concurrency_id="huahua_tts_gpu")



if __name__ == "__main__":
    print("[huahua] Starting Gradio server...", flush=True)
    print(f"[huahua] Gradio allowed paths: {huahua_gradio_allowed_paths()}", flush=True)
    # 单个显卡模型必须串行生成。并行请求会抢占显存，容易表现为长时间 processing。
    demo.queue(default_concurrency_limit=1, max_size=20)
    demo.launch(server_name=cmd_args.host, server_port=cmd_args.port, allowed_paths=huahua_gradio_allowed_paths(), **huahua_launch_kwargs())
