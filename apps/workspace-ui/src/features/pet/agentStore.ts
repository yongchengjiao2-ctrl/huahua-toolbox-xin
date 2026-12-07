import { create } from "zustand";
import { api, errMsg } from "@/core/api";
import { isInDesktopShell, openInExplorer, postDesktopShellMessage } from "@/core/desktop";
import { usePrefs, type Accent, type Appearance } from "@/core/prefs";
import { navigate, useRoute } from "@/core/router";
import { toast } from "@/ui";
import { usePetStore } from "./store";
import type {
  PetAgentConfigView,
  PetAgentToolSpec,
  PetBrowseDirsResult,
  PetChatMessage,
  PetChatResponse,
  PetChatSession,
  PetClientCommand,
  PetLLMTestResult,
  PetToolCall,
  PetToolExecutionOutput,
  PetVoiceCapabilities,
  RealtimeCallState,
} from "./agentTypes";
import {
  PetRealtimeClient,
  petSpeechPlayer,
  startPushToTalkRecording,
  streamPetAgentChat,
  type PushToTalkHandle,
} from "./voiceEngine";

export interface LiveToolStep {
  call: PetToolCall;
  status: "running" | "done" | "error";
  result?: PetToolExecutionOutput;
}

interface PetAgentStore {
  hudOpen: boolean;
  loadingInit: boolean;
  config: PetAgentConfigView | null;
  voiceCaps: PetVoiceCapabilities | null;
  tools: PetAgentToolSpec[];
  sessions: PetChatSession[];
  activeSessionId: string;
  messages: PetChatMessage[];
  attachedPath: string;
  autoJumpOnFinish: boolean;

  // Streaming turn state
  sending: boolean;
  streamingText: string;
  statusHint: string;
  liveTools: LiveToolStep[];

  // Pet speech bubble (shown over BrowserPet and synced to native PetSpriteOverlay)
  bubbleText: string;
  bubbleTone: "info" | "working" | "done" | "voice";

  // Push-to-Talk & Full-Duplex Realtime Voice state
  pttRecording: boolean;
  pttInterim: string;
  realtimeState: RealtimeCallState;
  micLevel: number;
  realtimeInterim: string;

  setHudOpen: (open: boolean) => void;
  toggleHud: () => void;
  setAttachedPath: (p: string) => void;
  setAutoJumpOnFinish: (v: boolean) => void;
  showBubble: (text: string, tone?: "info" | "working" | "done" | "voice", durationMs?: number) => void;

  loadInitial: () => Promise<void>;
  saveConfig: (patch: Record<string, any>) => Promise<PetAgentConfigView | null>;
  testLLMConnection: (input?: Record<string, any>) => Promise<PetLLMTestResult>;
  browseDirectories: (path?: string) => Promise<PetBrowseDirsResult>;
  selectSession: (sessionId: string) => void;
  createNewSession: (title?: string) => Promise<void>;
  deleteSession: (sessionId: string) => Promise<void>;

  sendInstruction: (text: string, opts?: { source?: string; speakReply?: boolean; autoOpenOverride?: boolean }) => Promise<PetChatResponse | null>;
  cancelSending: () => void;

  startPushToTalk: () => Promise<void>;
  finishPushToTalkAndSend: () => Promise<string>;
  cancelPushToTalk: () => void;

  startRealtimeCall: (engineOverride?: string) => Promise<void>;
  stopRealtimeCall: () => void;
  interruptRealtimeSpeech: () => void;
  testVoiceSynthesis: (sampleText?: string) => Promise<void>;

  executeClientCommand: (cmd: PetClientCommand) => Promise<void>;
}

let activeAbort: AbortController | null = null;
let activePtt: PushToTalkHandle | null = null;
let activeRealtime: PetRealtimeClient | null = null;
let bubbleTimer: number | null = null;

function isPetAgentPopupWindow(): boolean {
  if (typeof window === "undefined") return false;
  return new URLSearchParams(window.location.search).get("petAgentPopup") === "1";
}

export const usePetAgentStore = create<PetAgentStore>((set, get) => ({
  hudOpen: false,
  loadingInit: false,
  config: null,
  voiceCaps: null,
  tools: [],
  sessions: [],
  activeSessionId: "",
  messages: [],
  attachedPath: "",
  autoJumpOnFinish: false,

  sending: false,
  streamingText: "",
  statusHint: "",
  liveTools: [],

  bubbleText: "",
  bubbleTone: "info",

  pttRecording: false,
  pttInterim: "",
  realtimeState: "idle",
  micLevel: 0,
  realtimeInterim: "",

  setHudOpen: (open) => {
    set({ hudOpen: open });
    if (open && !get().config && !get().loadingInit) {
      get().loadInitial();
    }
  },

  toggleHud: () => {
    const next = !get().hudOpen;
    get().setHudOpen(next);
  },

  setAttachedPath: (p) => {
    const cleaned = String(p || "").trim();
    set({ attachedPath: cleaned });
    if (activeRealtime) {
      activeRealtime.updateContext(cleaned, useRoute.getState().toolId);
    }
  },

  setAutoJumpOnFinish: (v) => {
    set({ autoJumpOnFinish: Boolean(v) });
  },

  showBubble: (text, tone = "info", durationMs = 5200) => {
    const clean = String(text || "").trim();
    if (bubbleTimer !== null) {
      clearTimeout(bubbleTimer);
      bubbleTimer = null;
    }
    set({ bubbleText: clean, bubbleTone: tone });
    if (isInDesktopShell()) {
      postDesktopShellMessage({
        type: "desktop_pet_bubble",
        text: clean,
        tone,
        durationMs,
      });
    }
    if (clean && durationMs > 0) {
      bubbleTimer = window.setTimeout(() => {
        set({ bubbleText: "" });
      }, durationMs);
    }
  },

  loadInitial: async () => {
    set({ loadingInit: true });
    try {
      const [cfgRes, toolsRes, sessRes] = await Promise.all([
        api<{ config?: PetAgentConfigView; voiceCapabilities?: PetVoiceCapabilities }>("/api/v1/pet-agent/config"),
        api<{ tools?: PetAgentToolSpec[] }>("/api/v1/pet-agent/tools"),
        api<{ sessions?: PetChatSession[] }>("/api/v1/pet-agent/sessions"),
      ]);
      const sessions = sessRes?.sessions || [];
      const curId = get().activeSessionId;
      const picked = sessions.find((s) => s.id === curId) || sessions[0] || null;

      set({
        config: cfgRes?.config || null,
        voiceCaps: cfgRes?.voiceCapabilities || null,
        tools: toolsRes?.tools || [],
        sessions,
        activeSessionId: picked ? picked.id : "",
        messages: picked ? picked.messages || [] : [],
      });
    } catch {
      /* silent background init */
    } finally {
      set({ loadingInit: false });
    }
  },

  saveConfig: async (patch) => {
    const res = await api<{ config?: PetAgentConfigView; voiceCapabilities?: PetVoiceCapabilities }>(
      "/api/v1/pet-agent/config",
      { method: "POST", body: patch }
    );
    if (res?.config) {
      set({
        config: res.config,
        voiceCaps: res.voiceCapabilities || get().voiceCaps,
      });
    }
    return res?.config || null;
  },

  testLLMConnection: async (input = {}) => {
    return api<PetLLMTestResult>("/api/v1/pet-agent/test-llm", {
      method: "POST",
      body: input,
    });
  },

  browseDirectories: async (path = "") => {
    const q = path ? `?path=${encodeURIComponent(path)}` : "";
    return api<PetBrowseDirsResult>(`/api/v1/pet-agent/browse-dirs${q}`);
  },

  selectSession: (sessionId) => {
    const found = get().sessions.find((s) => s.id === sessionId);
    if (!found) return;
    set({
      activeSessionId: found.id,
      messages: found.messages || [],
      streamingText: "",
      liveTools: [],
    });
  },

  createNewSession: async (title) => {
    try {
      const res = await api<{ session?: PetChatSession }>("/api/v1/pet-agent/sessions", {
        method: "POST",
        body: { title: title || "" },
      });
      if (res?.session) {
        set((s) => ({
          sessions: [res.session!, ...s.sessions.filter((x) => x.id !== res.session!.id)],
          activeSessionId: res.session!.id,
          messages: [],
          streamingText: "",
          liveTools: [],
        }));
      }
    } catch (err) {
      toast.error(errMsg(err));
    }
  },

  deleteSession: async (sessionId) => {
    try {
      await api(`/api/v1/pet-agent/sessions?sessionId=${encodeURIComponent(sessionId)}`, {
        method: "DELETE",
      });
      set((s) => {
        const next = s.sessions.filter((x) => x.id !== sessionId);
        const nextActive =
          s.activeSessionId === sessionId ? next[0] || null : s.sessions.find((x) => x.id === s.activeSessionId) || null;
        return {
          sessions: next,
          activeSessionId: nextActive ? nextActive.id : "",
          messages: nextActive ? nextActive.messages || [] : [],
        };
      });
    } catch (err) {
      toast.error(errMsg(err));
    }
  },

  cancelSending: () => {
    if (activeAbort) {
      activeAbort.abort();
      activeAbort = null;
    }
    petSpeechPlayer.stopAll();
    set({ sending: false, statusHint: "", streamingText: "", liveTools: [] });
  },

  sendInstruction: async (text, opts = {}) => {
    const trimmed = String(text || "").trim();
    const attached = get().attachedPath;
    if (!trimmed && !attached) return null;

    // If full-duplex Realtime Voice session is active, route straight over live WebSocket!
    if (activeRealtime && get().realtimeState !== "idle") {
      activeRealtime.sendTextInCall(trimmed || `处理路径 ${attached}`, attached, useRoute.getState().toolId);
      return null;
    }

    if (activeAbort) {
      activeAbort.abort();
    }
    const abortCtrl = new AbortController();
    activeAbort = abortCtrl;

    petSpeechPlayer.stopAll();

    const cfg = get().config;
    const wantTTS = opts.speakReply ?? Boolean(cfg?.voice?.autoSpeak);
    const shouldAutoOpen = opts.autoOpenOverride ?? get().autoJumpOnFinish;
    const displayText = trimmed || `帮我剪辑处理路径 ${attached}`;

    const optimisticUserMsg: PetChatMessage = {
      id: `local_u_${Date.now()}`,
      role: "user",
      content: displayText,
      source: opts.source || "text",
      createdAt: new Date().toISOString(),
    };

    set((s) => ({
      sending: true,
      streamingText: "",
      statusHint: "正在解析指令并调度对应频道…",
      liveTools: [],
      messages: [...s.messages, optimisticUserMsg],
    }));
    get().showBubble("收到指令，正在跨频道为您干活…", "working", 15000);

    let finalResp: PetChatResponse | null = null;

    try {
      await streamPetAgentChat(
        {
          sessionId: get().activeSessionId,
          message: displayText,
          source: opts.source || "text",
          contextPath: attached,
          currentToolId: useRoute.getState().toolId,
          synthesizeTts: wantTTS,
          autoOpenTool: shouldAutoOpen,
        },
        (ev) => {
          switch (ev.type) {
            case "status":
              set({ statusHint: ev.text || "正在调度引擎…" });
              if (ev.petAction) {
                usePetStore.getState().update({ action: ev.petAction }).catch(() => {});
              }
              break;

            case "tool_start":
              if (ev.toolCall) {
                set((s) => ({
                  statusHint: `正在执行：${ev.toolCall.name}`,
                  liveTools: [...s.liveTools, { call: ev.toolCall, status: "running" }],
                }));
                get().showBubble(`正在执行：${ev.toolCall.name}`, "working", 15000);
              }
              break;

            case "tool_done":
              if (ev.toolCall) {
                set((s) => ({
                  liveTools: s.liveTools.map((lt) =>
                    lt.call.id === ev.toolCall.id
                      ? { ...lt, status: ev.toolResult?.ok ? "done" : "error", result: ev.toolResult }
                      : lt
                  ),
                }));
              }
              break;

            case "client_command":
              if (ev.clientCommand) {
                get().executeClientCommand(ev.clientCommand);
              }
              break;

            case "delta":
              if (ev.text) {
                set((s) => ({ streamingText: s.streamingText ? s.streamingText + ev.text : ev.text }));
              }
              break;

            case "tts_chunk":
              if (ev.audio) {
                petSpeechPlayer.enqueueSpeechResult(ev.audio);
              }
              break;

            case "done":
              if (ev.response) {
                finalResp = ev.response;
                const r = ev.response as PetChatResponse;
                if (r.fallbackReason) {
                  toast.info(r.fallbackReason);
                }
                set((s) => {
                  const updatedMessages = [...s.messages, r.message];
                  const existingIdx = s.sessions.findIndex((x) => x.id === r.sessionId);
                  let nextSessions: PetChatSession[];
                  if (existingIdx >= 0) {
                    nextSessions = s.sessions.map((x) =>
                      x.id === r.sessionId ? { ...x, messages: updatedMessages, updatedAt: new Date().toISOString() } : x
                    );
                  } else {
                    nextSessions = [
                      {
                        id: r.sessionId,
                        userId: cfg?.userId || "local-admin",
                        title: displayText.slice(0, 24),
                        messages: updatedMessages,
                        createdAt: new Date().toISOString(),
                        updatedAt: new Date().toISOString(),
                      },
                      ...s.sessions,
                    ];
                  }
                  return {
                    activeSessionId: r.sessionId,
                    messages: updatedMessages,
                    sessions: nextSessions,
                    streamingText: "",
                    statusHint: "",
                    liveTools: [],
                  };
                });
                const summaryBubble =
                  r.toolResults?.[0]?.summary || r.reply.replace(/\n+/g, " ").slice(0, 56);
                get().showBubble(summaryBubble, "done", 6500);
              }
              break;

            case "error":
              if (ev.error) {
                toast.error(ev.error);
                get().showBubble(ev.error, "info", 5000);
              }
              break;
          }
        },
        abortCtrl.signal
      );
      return finalResp;
    } catch (err: any) {
      if (err?.name !== "AbortError") {
        toast.error(errMsg(err));
      }
      return null;
    } finally {
      if (activeAbort === abortCtrl) {
        activeAbort = null;
      }
      set({ sending: false, statusHint: "", streamingText: "", liveTools: [] });
    }
  },

  startPushToTalk: async () => {
    if (get().pttRecording) return;
    petSpeechPlayer.stopAll();
    try {
      set({ pttRecording: true, pttInterim: "" });
      get().showBubble("正在聆听您的指令…", "voice", 20000);
      activePtt = await startPushToTalkRecording((interim) => {
        set({ pttInterim: interim });
      });
    } catch (e) {
      set({ pttRecording: false, pttInterim: "" });
      toast.error(errMsg(e));
    }
  },

  finishPushToTalkAndSend: async () => {
    const handle = activePtt;
    activePtt = null;
    if (!handle) {
      set({ pttRecording: false, pttInterim: "" });
      return "";
    }
    try {
      const text = await handle.stop();
      set({ pttRecording: false, pttInterim: "" });
      if (text) {
        await get().sendInstruction(text, { source: "voice", speakReply: true });
      } else {
        get().showBubble("未听清语音内容，请再说一次", "info", 3200);
      }
      return text;
    } catch (e) {
      set({ pttRecording: false, pttInterim: "" });
      toast.error(errMsg(e));
      return "";
    }
  },

  cancelPushToTalk: () => {
    if (activePtt) {
      activePtt.cancel();
      activePtt = null;
    }
    set({ pttRecording: false, pttInterim: "" });
    get().showBubble("", "info", 0);
  },

  startRealtimeCall: async (engineOverride) => {
    if (activeRealtime) {
      activeRealtime.stop();
      activeRealtime = null;
    }
    if (!get().config) {
      await get().loadInitial();
    }
    const cfg = get().config;
    const engine = engineOverride || cfg?.realtime?.engine || "cascaded_realtime";

    const client = new PetRealtimeClient({
      onStateChange: (st) => {
        set({ realtimeState: st });
        if (st === "listening") {
          get().showBubble("实时语音陪伴中 · 直接说话即可干活", "voice", 8000);
        } else if (st === "thinking") {
          usePetStore.getState().update({ action: "focus" }).catch(() => {});
        } else if (st === "speaking") {
          usePetStore.getState().update({ action: "wave" }).catch(() => {});
        }
      },
      onMicLevel: (lv) => set({ micLevel: lv }),
      onInterimTranscript: (txt) => set({ realtimeInterim: txt }),
      onUserTranscript: (txt) => {
        const uMsg: PetChatMessage = {
          id: `rt_u_${Date.now()}`,
          role: "user",
          content: txt,
          source: "realtime",
          createdAt: new Date().toISOString(),
        };
        set((s) => ({
          messages: [...s.messages, uMsg],
          streamingText: "",
          liveTools: [],
        }));
        get().showBubble(`听到：「${txt.slice(0, 32)}」`, "working", 6000);
      },
      onAssistantDelta: (delta) => {
        set((s) => ({ streamingText: s.streamingText + delta }));
      },
      onToolStart: (tc) => {
        set((s) => ({
          liveTools: [...s.liveTools, { call: tc, status: "running" }],
        }));
        get().showBubble(`正在执行：${tc.name}`, "working", 10000);
      },
      onToolDone: (tc, res) => {
        set((s) => ({
          liveTools: s.liveTools.map((lt) =>
            lt.call.id === tc.id ? { ...lt, status: res.ok ? "done" : "error", result: res } : lt
          ),
        }));
      },
      onClientCommand: (cmd) => {
        get().executeClientCommand(cmd);
      },
      onResponseDone: (fullReply) => {
        const text = fullReply || get().streamingText;
        if (text.trim()) {
          const aMsg: PetChatMessage = {
            id: `rt_a_${Date.now()}`,
            role: "assistant",
            content: text,
            source: "realtime",
            toolResults: get()
              .liveTools.map((x) => x.result!)
              .filter(Boolean),
            createdAt: new Date().toISOString(),
          };
          set((s) => ({
            messages: [...s.messages, aMsg],
            streamingText: "",
            liveTools: [],
          }));
          get().showBubble(text.replace(/\n+/g, " ").slice(0, 48), "done", 6000);
        } else {
          set({ liveTools: [] });
        }
      },
      onNotice: (msg) => {
        toast.info(msg);
      },
      onError: (err) => {
        toast.error(err);
      },
    });

    activeRealtime = client;
    await client.start({
      sessionId: get().activeSessionId,
      contextPath: get().attachedPath,
      currentToolId: useRoute.getState().toolId,
      engine,
      wakeWordEnabled: cfg?.realtime?.wakeWordEnabled,
    });
  },

  stopRealtimeCall: () => {
    if (activeRealtime) {
      activeRealtime.stop();
      activeRealtime = null;
    }
    set({ realtimeState: "idle", micLevel: 0, realtimeInterim: "", liveTools: [] });
    get().showBubble("已结束实时语音通话", "info", 2800);
  },

  interruptRealtimeSpeech: () => {
    if (activeRealtime) {
      activeRealtime.interrupt();
    } else {
      petSpeechPlayer.stopAll();
    }
  },

  testVoiceSynthesis: async (sampleText) => {
    const persona = get().config?.personaName || "花花";
    const text = sampleText || `你好呀！我是${persona}，告诉我文件夹位置和指令，我马上帮你在工具箱里剪辑干活！`;
    const res = await api<any>("/api/v1/pet-agent/voice/synthesize", {
      method: "POST",
      body: { text },
    });
    petSpeechPlayer.enqueueSpeechResult(res);
    get().showBubble(text, "voice", 5500);
  },

  executeClientCommand: async (cmd) => {
    if (!cmd || !cmd.type) return;

    switch (cmd.type) {
      case "open_tool": {
        if (!cmd.toolId) return;
        if (isPetAgentPopupWindow() && isInDesktopShell()) {
          postDesktopShellMessage({
            type: "restore_and_open_tool",
            toolId: cmd.toolId,
            params: cmd.params || {},
          });
          return;
        }
        navigate(cmd.toolId, cmd.params ? { sub: cmd.params as Record<string, string> } : undefined);
        break;
      }

      case "store_sync": {
        const target = cmd.target || "";
        if (target === "pet.state" && cmd.payload) {
          usePetStore.getState().apply(cmd.payload);
          return;
        }
        if (target.startsWith("editing.") && cmd.payload) {
          try {
            const { useEditStore } = await import("@/modules/editing/editStore");
            const es = useEditStore.getState();
            switch (target) {
              case "editing.activeProject":
                if (cmd.payload.project) es.setActiveProject(cmd.payload.project);
                if (cmd.payload.exportDraft) es.patch({ lastExportDraft: cmd.payload.exportDraft });
                break;
              case "editing.roughCut":
                es.patch({ roughCut: { ...es.roughCut, session: cmd.payload } });
                break;
              case "editing.workflowCheckpoint":
                es.patch({ workflowCheckpoint: cmd.payload });
                break;
              case "editing.flexibleSplit":
                es.patch({
                  flexibleSplitPlan: cmd.payload.plan || null,
                  flexibleSplitResult: cmd.payload.result || null,
                });
                break;
              case "editing.smartMixResult":
                es.patch({ smartMixResult: cmd.payload });
                break;
              case "editing.batchDrafts":
                es.patch({ batchDrafts: cmd.payload });
                break;
              case "editing.batchLastResult":
                es.patch({ batchLastResult: cmd.payload });
                break;
              case "editing.splitInspect":
                es.patch({ splitInspect: cmd.payload });
                break;
              case "editing.splitExecResult":
                es.patch({ splitExecResult: cmd.payload });
                break;
              case "editing.libraryOverview":
                es.patch({ libraryOverview: cmd.payload });
                break;
              case "editing.firstFramePairs":
                es.patch({ firstFramePairs: cmd.payload });
                break;
              case "editing.firstFrameResult":
                es.patch({ firstFrameResult: cmd.payload });
                break;
              case "editing.borderResults":
                es.patch({ borderResults: Array.isArray(cmd.payload) ? cmd.payload : [] });
                break;
              case "editing.renamePlan":
                es.patch({ renamePlan: cmd.payload });
                break;
            }
          } catch {
            /* ignore lazy sync errors */
          }
        }
        break;
      }

      case "pet_action": {
        if (cmd.action) {
          usePetStore
            .getState()
            .update({ action: cmd.action })
            .catch(() => {});
        }
        if (cmd.text) {
          get().showBubble(cmd.text, "done", 6000);
        }
        break;
      }

      case "set_theme": {
        const p = cmd.params || {};
        const prefs = usePrefs.getState();
        if (p.appearance === "dark" || p.appearance === "light") {
          prefs.setAppearance(p.appearance as Appearance);
        }
        if (p.accent) {
          prefs.setAccent(p.accent as Accent);
        }
        break;
      }

      case "native_bridge": {
        const target = cmd.target || "";
        const params = cmd.params || {};
        if (target === "open_in_explorer" && params.path) {
          openInExplorer(String(params.path), Boolean(params.selectFile));
          return;
        }
        if (isInDesktopShell() && target) {
          postDesktopShellMessage({
            type: target,
            ...params,
          });
        }
        break;
      }
    }
  },
}));
