import { apiBase, authMediaUrl, buildWsUrl, resolveClientMachineId, useConn } from "@/core/conn";
import type {
  PetClientCommand,
  PetSpeechSynthesizeResult,
  PetToolCall,
  PetToolExecutionOutput,
  RealtimeCallState,
} from "./agentTypes";

/**
 * 语音队列与 PCM24k 低延迟播放器（支持毫秒级打断 Barge-In）
 */
class PetSpeechPlayer {
  private audioCtx: AudioContext | null = null;
  private scheduledSources: Set<AudioBufferSourceNode> = new Set();
  private nextPcmTime = 0;
  private activeHtmlAudio: HTMLAudioElement | null = null;
  private queue: Array<() => Promise<void>> = [];
  private draining = false;
  private onSpeakingChange?: (speaking: boolean) => void;

  setListener(fn: (speaking: boolean) => void) {
    this.onSpeakingChange = fn;
  }

  private ensureAudioContext(): AudioContext {
    if (!this.audioCtx || this.audioCtx.state === "closed") {
      const AC = window.AudioContext || (window as any).webkitAudioContext;
      this.audioCtx = new AC();
      this.nextPcmTime = 0;
    }
    if (this.audioCtx.state === "suspended") {
      this.audioCtx.resume().catch(() => {});
    }
    return this.audioCtx;
  }

  /** 立即打断当前正在播报的所有语音（HTML5 Audio + WebAudio PCM + 系统 WebSpeech） */
  stopAll() {
    this.queue = [];
    if (this.activeHtmlAudio) {
      try {
        this.activeHtmlAudio.pause();
        this.activeHtmlAudio.src = "";
      } catch {
        /* ignore */
      }
      this.activeHtmlAudio = null;
    }
    this.scheduledSources.forEach((src) => {
      try {
        src.stop();
        src.disconnect();
      } catch {
        /* ignore */
      }
    });
    this.scheduledSources.clear();
    this.nextPcmTime = 0;
    if (typeof window !== "undefined" && "speechSynthesis" in window) {
      try {
        window.speechSynthesis.cancel();
      } catch {
        /* ignore */
      }
    }
    this.onSpeakingChange?.(false);
  }

  /** 播放 OpenAI/Qwen Realtime 返回的 24kHz Int16 PCM 增量流 */
  appendPcm16Base64(b64: string, sampleRate = 24000) {
    if (!b64) return;
    try {
      const ctx = this.ensureAudioContext();
      const bin = atob(b64);
      const sampleCount = Math.floor(bin.length / 2);
      if (sampleCount <= 0) return;

      const float32 = new Float32Array(sampleCount);
      for (let i = 0; i < sampleCount; i++) {
        const lo = bin.charCodeAt(i * 2);
        const hi = bin.charCodeAt(i * 2 + 1);
        let val = (hi << 8) | lo;
        if (val >= 0x8000) val -= 0x10000;
        float32[i] = val / 32768;
      }

      const audioBuf = ctx.createBuffer(1, sampleCount, sampleRate);
      audioBuf.getChannelData(0).set(float32);

      const src = ctx.createBufferSource();
      src.buffer = audioBuf;
      src.connect(ctx.destination);

      const startAt = Math.max(ctx.currentTime + 0.015, this.nextPcmTime);
      this.nextPcmTime = startAt + audioBuf.duration;
      this.scheduledSources.add(src);
      this.onSpeakingChange?.(true);

      src.onended = () => {
        this.scheduledSources.delete(src);
        if (this.scheduledSources.size === 0 && !this.activeHtmlAudio && this.queue.length === 0) {
          this.onSpeakingChange?.(false);
        }
      };
      src.start(startAt);
    } catch {
      /* ignore decode errors */
    }
  }

  /** 顺序入队播放整句 TTS 结果（本地 Index-TTS2/VoxCPM2 WAV、云端 MP3 或浏览器内置语音回退） */
  enqueueSpeechResult(res: PetSpeechSynthesizeResult | undefined | null) {
    if (!res || !res.ok) return;
    this.queue.push(() => this.playSingleResult(res));
    if (!this.draining) {
      this.drainQueue();
    }
  }

  private async drainQueue() {
    this.draining = true;
    try {
      while (this.queue.length > 0) {
        const task = this.queue.shift();
        if (task) {
          this.onSpeakingChange?.(true);
          await task();
        }
      }
    } finally {
      this.draining = false;
      if (this.scheduledSources.size === 0 && !this.activeHtmlAudio) {
        this.onSpeakingChange?.(false);
      }
    }
  }

  private playSingleResult(res: PetSpeechSynthesizeResult): Promise<void> {
    if (res.audioDataUri || res.audioUrl) {
      const src = res.audioDataUri || authMediaUrl(res.audioUrl);
      return new Promise<void>((resolve) => {
        const audio = new Audio(src);
        this.activeHtmlAudio = audio;
        const finish = () => {
          if (this.activeHtmlAudio === audio) this.activeHtmlAudio = null;
          resolve();
        };
        audio.onended = finish;
        audio.onerror = finish;
        audio.play().catch(() => {
          // If autoplay blocked or unsupported format, fallback to WebSpeech
          if (res.text) {
            this.speakViaBrowser(res.text).then(finish);
          } else {
            finish();
          }
        });
      });
    }
    if (res.fallbackWebSpeech && res.text) {
      return this.speakViaBrowser(res.text);
    }
    return Promise.resolve();
  }

  speakViaBrowser(text: string): Promise<void> {
    if (typeof window === "undefined" || !("speechSynthesis" in window) || !text.trim()) {
      return Promise.resolve();
    }
    return new Promise<void>((resolve) => {
      try {
        const utt = new SpeechSynthesisUtterance(text);
        utt.lang = "zh-CN";
        utt.rate = 1.06;
        const voices = window.speechSynthesis.getVoices();
        const zhVoice =
          voices.find((v) => /Xiaoxiao|Yunxi|Huihui|zh-CN/i.test(v.name + " " + v.lang)) ||
          voices.find((v) => v.lang.toLowerCase().startsWith("zh"));
        if (zhVoice) utt.voice = zhVoice;
        const done = () => resolve();
        utt.onend = done;
        utt.onerror = done;
        window.speechSynthesis.speak(utt);
      } catch {
        resolve();
      }
    });
  }
}

export const petSpeechPlayer = new PetSpeechPlayer();

/**
 * 按住说话（Push-to-Talk）录音器：同时运行浏览器流式 STT 与音频采集上传后端 Whisper/SenseVoice 兜底
 */
export interface PushToTalkHandle {
  stop: () => Promise<string>;
  cancel: () => void;
}

export async function startPushToTalkRecording(onInterim?: (text: string) => void): Promise<PushToTalkHandle> {
  let recogText = "";
  let recog: any = null;
  const SR = (window as any).SpeechRecognition || (window as any).webkitSpeechRecognition;

  if (SR) {
    try {
      recog = new SR();
      recog.lang = "zh-CN";
      recog.continuous = true;
      recog.interimResults = true;
      recog.onresult = (ev: any) => {
        let finalPart = "";
        let interimPart = "";
        for (let i = 0; i < ev.results.length; i++) {
          const item = ev.results[i];
          if (item.isFinal) finalPart += item[0].transcript;
          else interimPart += item[0].transcript;
        }
        recogText = (finalPart + interimPart).trim();
        if (recogText) onInterim?.(recogText);
      };
      recog.start();
    } catch {
      recog = null;
    }
  }

  let stream: MediaStream | null = null;
  let recorder: MediaRecorder | null = null;
  const chunks: BlobPart[] = [];

  if (navigator.mediaDevices && navigator.mediaDevices.getUserMedia) {
    try {
      stream = await navigator.mediaDevices.getUserMedia({
        audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true },
      });
      const mime = MediaRecorder.isTypeSupported("audio/webm;codecs=opus")
        ? "audio/webm;codecs=opus"
        : MediaRecorder.isTypeSupported("audio/webm")
          ? "audio/webm"
          : "";
      recorder = mime ? new MediaRecorder(stream, { mimeType: mime }) : new MediaRecorder(stream);
      recorder.ondataavailable = (ev) => {
        if (ev.data && ev.data.size > 0) chunks.push(ev.data);
      };
      recorder.start(150);
    } catch (err) {
      if (!recog) {
        throw new Error("无法访问麦克风，请检查系统麦克风设备连接");
      }
    }
  } else if (!recog) {
    throw new Error("当前环境不支持麦克风语音录入");
  }

  const cleanupMedia = () => {
    if (recog) {
      try {
        recog.stop();
      } catch {
        /* ignore */
      }
      recog = null;
    }
    if (stream) {
      stream.getTracks().forEach((t) => t.stop());
      stream = null;
    }
  };

  return {
    cancel: () => {
      if (recorder && recorder.state !== "inactive") {
        try {
          recorder.stop();
        } catch {
          /* ignore */
        }
      }
      cleanupMedia();
    },
    stop: async () => {
      let blob: Blob | null = null;
      if (recorder && recorder.state !== "inactive") {
        blob = await new Promise<Blob>((resolve) => {
          recorder!.onstop = () => {
            resolve(new Blob(chunks, { type: recorder?.mimeType || "audio/webm" }));
          };
          recorder!.stop();
        });
      }
      // Wait 180ms for final SpeechRecognition result if active
      if (recog) {
        await new Promise((r) => setTimeout(r, 180));
      }
      cleanupMedia();

      if (recogText.trim()) {
        return recogText.trim();
      }

      if (blob && blob.size > 200) {
        const fd = new FormData();
        fd.append("file", blob, "ptt.webm");
        const headers: Record<string, string> = {
          "X-Huahua-Machine-Id": resolveClientMachineId(),
        };
        const tok = useConn.getState().token;
        if (tok) headers["Authorization"] = `Bearer ${tok}`;

        const resp = await fetch(`${apiBase()}/api/v1/pet-agent/voice/transcribe`, {
          method: "POST",
          headers,
          body: fd,
        });
        const data = await resp.json().catch(() => ({}));
        if (!resp.ok) {
          throw new Error(data.error || "语音转文字失败");
        }
        return String(data.text || "").trim();
      }

      return "";
    },
  };
}

/**
 * 全双工实时语音通话客户端（WS /ws/pet-agent/realtime）
 * 同时支持：
 *  1) cascaded_realtime（本地/任意大模型 + 流式 STT/PCM16 VAD + 分句流式 TTS + 随时打断）
 *  2) openai_realtime（原生端到端 wss:// 24kHz PCM16 双向音频 + 工具实时调用）
 */
export interface RealtimeCallbacks {
  onStateChange: (state: RealtimeCallState) => void;
  onMicLevel: (level: number) => void;
  onInterimTranscript: (text: string) => void;
  onUserTranscript: (text: string) => void;
  onAssistantDelta: (delta: string) => void;
  onToolStart: (tc: PetToolCall) => void;
  onToolDone: (tc: PetToolCall, res: PetToolExecutionOutput) => void;
  onClientCommand: (cmd: PetClientCommand) => void;
  onResponseDone: (fullReply?: string) => void;
  onNotice: (msg: string) => void;
  onError: (err: string) => void;
}

export class PetRealtimeClient {
  private ws: WebSocket | null = null;
  private micStream: MediaStream | null = null;
  private captureCtx: AudioContext | null = null;
  private processor: ScriptProcessorNode | null = null;
  private recog: any = null;
  private activeEngine = "cascaded_realtime";
  private closed = false;
  private pingTimer: number | null = null;
  private cb: RealtimeCallbacks;

  constructor(cb: RealtimeCallbacks) {
    this.cb = cb;
  }

  async start(opts: {
    sessionId?: string;
    contextPath?: string;
    currentToolId?: string;
    engine?: string;
    wakeWordEnabled?: boolean;
  }) {
    this.closed = false;
    this.cb.onStateChange("connecting");

    const wsUrl = buildWsUrl(
      `/ws/pet-agent/realtime${opts.engine ? `?engine=${encodeURIComponent(opts.engine)}` : ""}`
    );

    const ws = new WebSocket(wsUrl);
    this.ws = ws;

    petSpeechPlayer.setListener((speaking) => {
      if (this.closed) return;
      this.cb.onStateChange(speaking ? "speaking" : "listening");
    });

    ws.onopen = async () => {
      if (this.closed) return;
      this.send({
        type: "session.configure",
        sessionId: opts.sessionId || "",
        contextPath: opts.contextPath || "",
        currentToolId: opts.currentToolId || "",
        sampleRate: 16000,
        wakeWordEnabled: opts.wakeWordEnabled,
      });

      this.pingTimer = window.setInterval(() => {
        this.send({ type: "ping" });
      }, 18000);

      await this.startMicAndRecognition();
      if (!this.closed) {
        this.cb.onStateChange("listening");
      }
    };

    ws.onmessage = (ev) => {
      if (this.closed) return;
      let msg: any;
      try {
        msg = JSON.parse(String(ev.data));
      } catch {
        return;
      }

      switch (msg.type) {
        case "session.ready":
          this.activeEngine = msg.engine || "cascaded_realtime";
          this.cb.onStateChange("listening");
          break;

        case "session.notice":
          if (msg.message) this.cb.onNotice(msg.message);
          break;

        case "session.interrupted":
          petSpeechPlayer.stopAll();
          this.cb.onStateChange("listening");
          break;

        case "transcript.interim":
          if (msg.text) this.cb.onInterimTranscript(msg.text);
          break;

        case "transcript.user":
          this.cb.onInterimTranscript("");
          if (msg.text) this.cb.onUserTranscript(msg.text);
          this.cb.onStateChange("thinking");
          break;

        case "status":
          this.cb.onStateChange("thinking");
          break;

        case "tool_start":
          this.cb.onStateChange("thinking");
          if (msg.toolCall) this.cb.onToolStart(msg.toolCall);
          break;

        case "tool_done":
          if (msg.toolCall && msg.toolResult) {
            this.cb.onToolDone(msg.toolCall, msg.toolResult);
          }
          break;

        case "client_command":
          if (msg.clientCommand) this.cb.onClientCommand(msg.clientCommand);
          break;

        case "delta":
          if (msg.text) this.cb.onAssistantDelta(msg.text);
          break;

        case "response.pcm24k.delta":
          if (msg.audio) {
            petSpeechPlayer.appendPcm16Base64(msg.audio, msg.sampleRate || 24000);
          }
          break;

        case "response.audio.sentence":
        case "tts_chunk":
          if (msg.audio) {
            petSpeechPlayer.enqueueSpeechResult(msg.audio);
          }
          break;

        case "response.done":
        case "done":
          this.cb.onResponseDone(msg.response?.reply);
          break;

        case "error":
          if (msg.error) this.cb.onError(msg.error);
          break;
      }
    };

    ws.onerror = () => {
      if (!this.closed) {
        this.cb.onError("实时语音连接异常，请检查微内核状态");
      }
    };

    ws.onclose = () => {
      if (!this.closed) {
        this.stop();
      }
    };
  }

  sendTextInCall(text: string, contextPath?: string, currentToolId?: string) {
    const trimmed = text.trim();
    if (!trimmed) return;
    petSpeechPlayer.stopAll();
    this.send({
      type: "text.input",
      text: trimmed,
      contextPath,
      currentToolId,
    });
  }

  interrupt() {
    petSpeechPlayer.stopAll();
    this.send({ type: "response.cancel" });
    this.cb.onStateChange("listening");
  }

  updateContext(contextPath: string, currentToolId: string) {
    this.send({
      type: "session.configure",
      contextPath,
      currentToolId,
    });
  }

  stop() {
    this.closed = true;
    petSpeechPlayer.stopAll();
    if (this.pingTimer !== null) {
      clearInterval(this.pingTimer);
      this.pingTimer = null;
    }
    if (this.recog) {
      try {
        this.recog.onend = null;
        this.recog.stop();
      } catch {
        /* ignore */
      }
      this.recog = null;
    }
    if (this.processor) {
      try {
        this.processor.disconnect();
      } catch {
        /* ignore */
      }
      this.processor = null;
    }
    if (this.captureCtx) {
      try {
        this.captureCtx.close();
      } catch {
        /* ignore */
      }
      this.captureCtx = null;
    }
    if (this.micStream) {
      this.micStream.getTracks().forEach((t) => t.stop());
      this.micStream = null;
    }
    if (this.ws) {
      try {
        this.ws.close();
      } catch {
        /* ignore */
      }
      this.ws = null;
    }
    this.cb.onMicLevel(0);
    this.cb.onInterimTranscript("");
    this.cb.onStateChange("idle");
  }

  private send(payload: Record<string, any>) {
    if (this.ws && this.ws.readyState === WebSocket.OPEN) {
      this.ws.send(JSON.stringify(payload));
    }
  }

  private async startMicAndRecognition() {
    // 1. Continuous Browser/WebView2 SpeechRecognition for zero-latency cascaded STT
    const SR = (window as any).SpeechRecognition || (window as any).webkitSpeechRecognition;
    let hasBrowserSR = false;
    if (SR && this.activeEngine === "cascaded_realtime") {
      try {
        const sr = new SR();
        sr.lang = "zh-CN";
        sr.continuous = true;
        sr.interimResults = true;
        sr.onresult = (ev: any) => {
          if (this.closed) return;
          for (let i = ev.resultIndex; i < ev.results.length; i++) {
            const res = ev.results[i];
            const transcript = String(res[0]?.transcript || "").trim();
            if (!transcript) continue;
            if (res.isFinal) {
              this.send({ type: "asr.commit", text: transcript });
            } else {
              this.cb.onInterimTranscript(transcript);
              this.send({ type: "asr.interim", text: transcript });
            }
          }
        };
        sr.onend = () => {
          if (!this.closed && this.recog === sr) {
            try {
              sr.start();
            } catch {
              /* ignore restart race */
            }
          }
        };
        sr.start();
        this.recog = sr;
        hasBrowserSR = true;
      } catch {
        hasBrowserSR = false;
      }
    }

    // 2. Microphone WebAudio PCM16 Stream (for RMS meter + barge-in + OpenAI Realtime 24kHz / Server Whisper VAD 16kHz)
    if (!navigator.mediaDevices?.getUserMedia) return;
    try {
      const stream = await navigator.mediaDevices.getUserMedia({
        audio: {
          channelCount: 1,
          echoCancellation: true,
          noiseSuppression: true,
          autoGainControl: true,
        },
      });
      if (this.closed) {
        stream.getTracks().forEach((t) => t.stop());
        return;
      }
      this.micStream = stream;
      const AC = window.AudioContext || (window as any).webkitAudioContext;
      const ctx: AudioContext = new AC();
      this.captureCtx = ctx;
      const src = ctx.createMediaStreamSource(stream);
      const proc = ctx.createScriptProcessor(4096, 1, 1);
      this.processor = proc;

      proc.onaudioprocess = (ev) => {
        if (this.closed) return;
        const input = ev.inputBuffer.getChannelData(0);
        let sumSq = 0;
        for (let i = 0; i < input.length; i++) {
          sumSq += input[i] * input[i];
        }
        const rms = Math.sqrt(sumSq / Math.max(1, input.length));
        this.cb.onMicLevel(Math.min(1, rms * 5.5));

        const targetRate = this.activeEngine === "openai_realtime" ? 24000 : 16000;
        // Stream raw PCM16 to backend when using native openai_realtime OR when browser SR isn't handling cascaded transcripts
        if (this.activeEngine === "openai_realtime" || !hasBrowserSR) {
          const b64 = downsampleFloat32ToPcm16Base64(input, ctx.sampleRate, targetRate);
          if (b64) {
            this.send({ type: "audio.append", audio: b64, sampleRate: targetRate });
          }
        } else if (rms > 0.045) {
          // Barge-in signal when user speaks loudly during pet TTS
          this.send({ type: "vad.speech_start" });
        }
      };

      src.connect(proc);
      proc.connect(ctx.destination);
    } catch {
      if (!hasBrowserSR) {
        this.cb.onNotice("未检测到物理麦克风，您仍可在实时会话中直接输入文字与语音播报互动");
      }
    }
  }
}

function downsampleFloat32ToPcm16Base64(buffer: Float32Array, inRate: number, outRate: number): string {
  if (!buffer.length) return "";
  const ratio = inRate / outRate;
  const outLength = Math.max(1, Math.round(buffer.length / ratio));
  const bytes = new Uint8Array(outLength * 2);

  for (let i = 0; i < outLength; i++) {
    const srcIdx = Math.min(buffer.length - 1, Math.floor(i * ratio));
    const clamped = Math.max(-1, Math.min(1, buffer[srcIdx]));
    const int16 = clamped < 0 ? Math.round(clamped * 0x8000) : Math.round(clamped * 0x7fff);
    bytes[i * 2] = int16 & 0xff;
    bytes[i * 2 + 1] = (int16 >> 8) & 0xff;
  }

  let binary = "";
  const step = 0x8000;
  for (let i = 0; i < bytes.length; i += step) {
    binary += String.fromCharCode(...bytes.subarray(i, i + step));
  }
  return btoa(binary);
}

/**
 * 流式调用 POST /api/v1/pet-agent/chat/stream (SSE)
 */
export async function streamPetAgentChat(
  body: Record<string, any>,
  onEvent: (ev: any) => void,
  signal?: AbortSignal
): Promise<void> {
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    "X-Huahua-Machine-Id": resolveClientMachineId(),
  };
  const tok = useConn.getState().token;
  if (tok) headers["Authorization"] = `Bearer ${tok}`;

  const res = await fetch(`${apiBase()}/api/v1/pet-agent/chat/stream`, {
    method: "POST",
    headers,
    body: JSON.stringify(body),
    signal,
  });

  if (!res.ok) {
    const errJson = await res.json().catch(() => ({}));
    throw new Error(errJson.error || `请求失败 (${res.status})`);
  }

  if (!res.body) {
    const json = await res.json();
    onEvent({ type: "done", response: json });
    return;
  }

  const reader = res.body.getReader();
  const decoder = new TextDecoder("utf-8");
  let buf = "";

  while (true) {
    const { value, done } = await reader.read();
    if (done) break;
    buf += decoder.decode(value, { stream: true });
    let sepIdx: number;
    while ((sepIdx = buf.indexOf("\n\n")) >= 0) {
      const block = buf.slice(0, sepIdx).trim();
      buf = buf.slice(sepIdx + 2);
      if (!block) continue;
      for (const line of block.split("\n")) {
        if (line.startsWith("data:")) {
          const rawData = line.slice(5).trim();
          if (!rawData) continue;
          try {
            onEvent(JSON.parse(rawData));
          } catch {
            /* ignore malformed chunk */
          }
        }
      }
    }
  }
}
