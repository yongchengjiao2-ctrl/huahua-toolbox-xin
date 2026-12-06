import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import {
  CheckCircle2,
  ExternalLink,
  FolderOpen,
  Loader2,
  Mic,
  MicOff,
  PhoneCall,
  PhoneOff,
  Plus,
  Send,
  Settings2,
  Square,
  Volume2,
  WandSparkles,
  X,
  AlertCircle,
} from "lucide-react";
import { isInDesktopShell, openInExplorer, pickFolder, postDesktopShellMessage } from "@/core/desktop";
import { clsx } from "@/core/format";
import { Badge, Button, IconButton, Tooltip } from "@/ui";
import { PetAvatar } from "./PetAvatar";
import { PET_DEFAULT_CHARACTER, PET_DEFAULT_NAME, usePetStore } from "./store";
import { usePetAgentStore } from "./agentStore";
import type { PetToolExecutionOutput } from "./agentTypes";
import s from "./PetAgentHud.module.css";

const QUICK_EXAMPLES = [
  { label: "选中目录一键粗剪导出草稿", prompt: "帮我把选中的素材目录粗剪成 9:16 竖屏并导出剪映草稿", needFolder: true },
  { label: "视频黑边质检扫描", prompt: "帮我检测这个目录里所有视频的黑边问题", needFolder: true },
  { label: "按 90 秒防切嘴智能分集", prompt: "按每集 90 秒智能防切嘴分集导出", needFolder: true },
  { label: "剧集视频顺序重命名", prompt: "把这个文件夹里的视频按集数顺序重命名", needFolder: true },
  { label: "今日秒薪收益查询", prompt: "查一下我今天赚了多少秒薪", needFolder: false },
  { label: "生成 15s 武打分镜提示词", prompt: "帮我生成一段风雪古庙双刀对决 15 秒打戏提示词", needFolder: false },
  { label: "合成霸总台词配音", prompt: "配音：三年之期已到，恭迎龙王归位！", needFolder: false },
  { label: "切换柯基桌面巡逻", prompt: "把桌宠换成元气柯基并开启桌面巡逻走路", needFolder: false },
];

export interface PetAgentHudProps {
  mode?: "floating" | "standalone" | "embedded";
  onOpenSettingsTab?: () => void;
}

export function PetAgentHud({ mode = "floating", onOpenSettingsTab }: PetAgentHudProps) {
  const petCfg = usePetStore((st) => st.config);
  const {
    hudOpen,
    setHudOpen,
    config,
    messages,
    attachedPath,
    setAttachedPath,
    sending,
    streamingText,
    statusHint,
    liveTools,
    pttRecording,
    pttInterim,
    realtimeState,
    micLevel,
    realtimeInterim,
    loadInitial,
    createNewSession,
    sendInstruction,
    cancelSending,
    startPushToTalk,
    finishPushToTalkAndSend,
    startRealtimeCall,
    stopRealtimeCall,
    interruptRealtimeSpeech,
    executeClientCommand,
  } = usePetAgentStore();

  const [draft, setDraft] = useState("");
  const scrollRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (mode !== "floating" && !config) {
      loadInitial();
    }
  }, [mode, config, loadInitial]);

  useEffect(() => {
    const el = scrollRef.current;
    if (el) {
      el.scrollTop = el.scrollHeight;
    }
  }, [messages.length, streamingText, liveTools.length, realtimeInterim, pttInterim]);

  if (mode === "floating" && !hudOpen) {
    return null;
  }

  const inRealtime = realtimeState !== "idle";
  const personaName = config?.personaName || petCfg?.characterName || PET_DEFAULT_NAME;
  const charId = petCfg?.characterId || PET_DEFAULT_CHARACTER;

  const handlePickFolder = async () => {
    if (isInDesktopShell()) {
      const res = await pickFolder({ title: "选择需要桌宠智能体处理的视频/剧本/资产文件夹" });
      if (!res.cancelled && res.path) {
        setAttachedPath(res.path);
      }
      return;
    }
    const manual = window.prompt("请输入需要处理的本机或工作区文件夹/视频路径：", attachedPath || "");
    if (manual !== null && manual.trim()) {
      setAttachedPath(manual.trim());
    }
  };

  const handleQuickChip = async (item: (typeof QUICK_EXAMPLES)[number]) => {
    if (item.needFolder && !attachedPath) {
      if (isInDesktopShell()) {
        const res = await pickFolder({ title: "请选择要处理的文件夹位置" });
        if (res.cancelled || !res.path) return;
        setAttachedPath(res.path);
        await sendInstruction(item.prompt);
        return;
      }
      setDraft(item.prompt + " ");
      return;
    }
    await sendInstruction(item.prompt);
  };

  const handleSubmit = async () => {
    const text = draft.trim();
    if (!text && !attachedPath) return;
    setDraft("");
    await sendInstruction(text);
  };

  const handleCloseWindow = () => {
    if (mode === "standalone" && isInDesktopShell()) {
      postDesktopShellMessage({ type: "hide_pet_agent_popup" });
      return;
    }
    setHudOpen(false);
  };

  const handleJumpSettings = () => {
    if (onOpenSettingsTab) {
      onOpenSettingsTab();
      return;
    }
    executeClientCommand({ type: "open_tool", toolId: "desktop-pet", params: { tab: "voice" } });
    if (mode === "floating") setHudOpen(false);
  };

  const renderToolResultCard = (res: PetToolExecutionOutput, key: string) => (
    <div key={key} className={s.toolCard}>
      <div className={s.toolCardHead}>
        <span className={s.toolName}>
          {res.ok ? <CheckCircle2 size={13} color="var(--success)" /> : <AlertCircle size={13} color="var(--danger)" />}
          <span>{res.toolName}</span>
        </span>
        <Badge tone={res.ok ? "success" : "danger"}>{res.durationMs}ms</Badge>
      </div>
      <div className={s.toolSummary}>{res.summary}</div>
      {(res.catalogToolId || (res.outputPaths && res.outputPaths.length > 0)) && (
        <div className={s.toolActions}>
          {res.catalogToolId && (
            <button
              type="button"
              className={s.toolLinkBtn}
              onClick={() => executeClientCommand({ type: "open_tool", toolId: res.catalogToolId })}
            >
              <ExternalLink size={11} />
              <span>打开模块查看</span>
            </button>
          )}
          {res.outputPaths?.slice(0, 2).map((p) => (
            <button
              key={p}
              type="button"
              className={s.toolLinkBtn}
              title={p}
              onClick={() => openInExplorer(p, false)}
            >
              <FolderOpen size={11} />
              <span>定位产物目录</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );

  const panelNode = (
    <section
      className={clsx(
        s.hud,
        mode === "standalone" && s.hudStandalone,
        mode === "embedded" && s.hudEmbedded
      )}
      aria-label="花花桌宠 AI 智能体助手"
    >
      <header className={s.header}>
        <div className={s.headerIdentity}>
          <div className={clsx(s.avatarWrap, (inRealtime || sending) && s.avatarWrapLive)}>
            <PetAvatar
              characterId={charId}
              action={sending || realtimeState === "thinking" ? "focus" : inRealtime ? "wave" : "idle"}
              size={34}
              animated
            />
          </div>
          <div className={s.titleGroup}>
            <div className={s.titleRow}>
              <span>{personaName} · 智能体</span>
              <Badge tone={inRealtime ? "success" : "accent"}>
                {inRealtime ? "实时语音中" : config?.brainMode === "builtin_agent" ? "离线秒连" : "全工具直连"}
              </Badge>
            </div>
            <div className={s.subtitle} title={config?.activeBrainSummary}>
              {config?.activeBrainSummary || "一句话指令 · 全量 45 项工具直接代办"}
            </div>
          </div>
        </div>

        <div className={s.headerActions}>
          <Tooltip content={inRealtime ? "挂断全双工实时语音" : "开启全双工实时语音（免按键随时对话与打断）"} side="bottom">
            <Button
              size="sm"
              variant={inRealtime ? "danger" : "soft"}
              icon={inRealtime ? <PhoneOff size={13} /> : <PhoneCall size={13} />}
              onClick={() => (inRealtime ? stopRealtimeCall() : startRealtimeCall())}
            >
              {inRealtime ? "结束通话" : "实时语音"}
            </Button>
          </Tooltip>
          <Tooltip content="新建对话上下文" side="bottom">
            <IconButton label="新建会话" onClick={() => createNewSession()}>
              <Plus size={15} />
            </IconButton>
          </Tooltip>
          <Tooltip content="配置语音服务、实时引擎与大模型" side="bottom">
            <IconButton label="智能体与语音配置" onClick={handleJumpSettings}>
              <Settings2 size={15} />
            </IconButton>
          </Tooltip>
          {mode !== "embedded" && (
            <Tooltip content="收起面板 (Ctrl+Shift+A)" side="bottom">
              <IconButton label="关闭智能体面板" onClick={handleCloseWindow}>
                <X size={15} />
              </IconButton>
            </Tooltip>
          )}
        </div>
      </header>

      {inRealtime && (
        <div className={s.rtBanner}>
          <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
            <div className={s.rtWave} aria-hidden>
              {[0.45, 0.85, 1.0, 0.7, 0.5].map((mult, idx) => {
                const h = Math.max(4, Math.round((realtimeState === "speaking" ? 0.65 : Math.max(0.18, micLevel)) * 16 * mult));
                return <span key={idx} className={s.rtBar} style={{ height: `${h}px` }} />;
              })}
            </div>
            <span className="hh-ellipsis">
              {realtimeInterim
                ? `正在听：「${realtimeInterim}」`
                : realtimeState === "connecting"
                  ? "正在建立实时语音通道…"
                  : realtimeState === "thinking"
                    ? "正在执行工具箱任务…"
                    : realtimeState === "speaking"
                      ? "语音播报中（开口说话即可随时打断）"
                      : "全双工聆听中 · 请直接说出需求"}
            </span>
          </div>
          {realtimeState === "speaking" && (
            <Button size="sm" variant="ghost" icon={<Volume2 size={13} />} onClick={interruptRealtimeSpeech}>
              打断播报
            </Button>
          )}
        </div>
      )}

      <div ref={scrollRef} className={s.body}>
        {messages.length === 0 && !sending && (
          <div className={s.welcomeBox}>
            <div className="hh-row hh-gap-1">
              <WandSparkles size={15} color="var(--accent)" />
              <span className={s.welcomeTitle}>直接说一句话或给个文件夹，我替你干活</span>
            </div>
            <div className={s.welcomeDesc}>
              支持全部 45 项工具箱能力：自动粗剪导出剪映草稿、防切嘴分集、混剪、黑边检测、顺序重命名、TTS 配音、文案提取、打戏提示词、831 助手、成本扫描与备忘日报。
            </div>
            <div className={s.quickChips}>
              {QUICK_EXAMPLES.map((item) => (
                <button key={item.label} type="button" className={s.chip} onClick={() => handleQuickChip(item)}>
                  <span>{item.label}</span>
                </button>
              ))}
            </div>
          </div>
        )}

        {messages.map((m) => (
          <div
            key={m.id}
            className={clsx(s.msgRow, m.role === "user" ? s.msgRowUser : s.msgRowAssistant)}
          >
            {m.toolResults && m.toolResults.length > 0 && (
              <div className={s.toolList}>
                {m.toolResults.map((tr, idx) => renderToolResultCard(tr, `${m.id}_tr_${idx}`))}
              </div>
            )}
            <div className={clsx(s.bubble, m.role === "user" ? s.bubbleUser : s.bubbleAssistant)}>
              {m.content}
            </div>
          </div>
        ))}

        {(sending || liveTools.length > 0 || streamingText) && (
          <div className={clsx(s.msgRow, s.msgRowAssistant)}>
            {liveTools.length > 0 && (
              <div className={s.toolList}>
                {liveTools.map((lt) =>
                  lt.result ? (
                    renderToolResultCard(lt.result, lt.call.id)
                  ) : (
                    <div key={lt.call.id} className={s.toolCard}>
                      <div className={s.toolCardHead}>
                        <span className={s.toolName}>
                          <Loader2 size={13} className={s.spin} color="var(--accent)" />
                          <span>{lt.call.name}</span>
                        </span>
                        <Badge tone="accent">执行中</Badge>
                      </div>
                    </div>
                  )
                )}
              </div>
            )}
            <div className={clsx(s.bubble, s.bubbleAssistant)}>
              {streamingText || statusHint || "正在调用工具处理…"}
            </div>
          </div>
        )}
      </div>

      <footer className={s.footer}>
        {attachedPath && (
          <div className={s.attachBar}>
            <FolderOpen size={13} color="var(--accent)" />
            <span className={s.attachPath} title={attachedPath}>
              目标位置：{attachedPath}
            </span>
            <button
              type="button"
              className={s.toolLinkBtn}
              onClick={() => setAttachedPath("")}
              aria-label="移除附带路径"
            >
              清除
            </button>
          </div>
        )}

        {pttRecording && (
          <div className={s.attachBar}>
            <Mic size={13} color="var(--danger)" />
            <span className={s.attachPath}>{pttInterim || "正在录音识别，点击麦克风按钮结束并立即执行…"}</span>
          </div>
        )}

        <div className={s.composerRow}>
          <Tooltip content="选择要处理的文件夹位置（剪辑/黑边/重命名/核算）" side="top">
            <IconButton label="选择目标文件夹" onClick={handlePickFolder}>
              <FolderOpen size={16} />
            </IconButton>
          </Tooltip>

          <Tooltip content={pttRecording ? "点击完成说话并立即发送" : "点击语音输入指令"} side="top">
            <IconButton
              label={pttRecording ? "结束语音输入" : "语音输入指令"}
              className={clsx(pttRecording && s.micBtnActive)}
              onClick={() => (pttRecording ? finishPushToTalkAndSend() : startPushToTalk())}
            >
              {pttRecording ? <MicOff size={16} /> : <Mic size={16} />}
            </IconButton>
          </Tooltip>

          <textarea
            className={s.textarea}
            rows={1}
            value={draft}
            placeholder="告诉花花一句话或路径，例如：把 D:\素材\第1集 粗剪成9:16导出剪映草稿…"
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.shiftKey) {
                e.preventDefault();
                if (!sending) handleSubmit();
              }
            }}
          />

          {sending ? (
            <Button variant="danger" size="sm" icon={<Square size={13} />} onClick={cancelSending}>
              停止
            </Button>
          ) : (
            <Button
              variant="primary"
              size="sm"
              icon={<Send size={14} />}
              disabled={!draft.trim() && !attachedPath}
              onClick={handleSubmit}
            >
              执行
            </Button>
          )}
        </div>
      </footer>
    </section>
  );

  if (mode === "floating") {
    return createPortal(panelNode, document.body);
  }
  return panelNode;
}
