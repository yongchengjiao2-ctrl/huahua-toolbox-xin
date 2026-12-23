import { create } from "zustand";
import { api, token } from "./api";

/** 本机语音识别的安装状态，见 internal/speech */
export interface SpeechStatus {
  state: "none" | "partial" | "downloading" | "installing" | "ready" | "broken" | "unsupported";
  engine: "standard" | "english";
  english: SpeechStatus["state"];
  dir: string;
  usedBytes: number;
  needBytes: number;
  needEnglishBytes: number;
  totalBytes?: number;
  doneBytes?: number;
  bytesPerSecond?: number;
  error?: string;
  running?: boolean;
  mirror?: boolean;
}
export interface SpeechRun { projectId?: string; mediaId: string; name: string; text: string; progress: number }

export const useSpeech = create<{ status: SpeechStatus | null; run: SpeechRun | null; importing: boolean; error: string }>(() => ({ status: null, run: null, importing: false, error: "" }));

const set = (status: SpeechStatus) => useSpeech.setState({ status, ...(status.running ? {} : { run: null }) });

export const loadSpeech = () => api.speech().then(set).catch(() => undefined);

export function onSpeechEvent(type: string, data: unknown, projectId?: string) {
  if (type === "speech") set(data as SpeechStatus);
  else useSpeech.setState({ run: { ...(data as SpeechRun), projectId } });
}

async function act(fn: () => Promise<SpeechStatus>) {
  useSpeech.setState({ error: "" });
  try { set(await fn()); return true; } catch (e) {
    useSpeech.setState({ error: e instanceof Error ? e.message : "没有成功，请再试一次" });
    void loadSpeech();
    return false;
  }
}
export const speech = {
  install: (english = false) => act(() => api.speechDo("install", { english })),
  cancel: () => act(() => api.speechDo("cancel", {})),
  use: (engine: string) => act(() => api.speechDo("use", { engine })),
  remove: (english = false) => act(() => api.speechDo("remove", { english })),
  move: (dir: string) => act(() => api.speechDo("move", { dir })),
  /** 离线包直接传给本机引擎，不经过网络 */
  async import(file: File) {
    useSpeech.setState({ importing: true });
    const ok = await act(async () => {
      const r = await fetch("/api/cut/speech/import", { method: "POST", headers: { "Content-Type": "application/octet-stream", "X-Cut-Token": token }, body: file });
      const data = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(data.error || "导入没有成功");
      return data as SpeechStatus;
    });
    useSpeech.setState({ importing: false });
    return ok;
  },
};

export const mb = (n = 0) => (n >= 1e9 ? `${(n / 1e9).toFixed(1)} GB` : `${Math.max(1, Math.round(n / 1e6))} MB`);
