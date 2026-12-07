import { useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import {
  AlertCircle,
  Check,
  CheckCircle2,
  ExternalLink,
  FolderOpen,
  Loader2,
  Mic,
  MicOff,
  Plus,
  Puzzle,
  Send,
  Square,
  WandSparkles,
  X,
  Zap,
} from "lucide-react";
import { errMsg } from "@/core/api";
import { isInDesktopShell, openInExplorer, pickFolder, postDesktopShellMessage } from "@/core/desktop";
import { clsx } from "@/core/format";
import { useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import { Badge, Button, HuahuaLogo, IconButton, Tooltip, toast } from "@/ui";
import { usePetAgentStore } from "./agentStore";
import type { PetBrowseDirsResult, PetToolExecutionOutput } from "./agentTypes";
import s from "./PetAgentHud.module.css";

type ChannelDeckKey = "combo" | "editing" | "script_831" | "creation_audio" | "workspace_studio" | "all_tools";

interface QuickTaskChip {
  label: string;
  prompt: string;
  needFolder: boolean;
}

const CHANNEL_DECKS: Record<Exclude<ChannelDeckKey, "all_tools">, { label: string; items: QuickTaskChip[] }> = {
  combo: {
    label: "常用快捷",
    items: [
      {
        label: "9:16 粗剪导草稿",
        prompt: "帮我把选中的素材目录粗剪成 9:16 竖屏并导出剪映草稿",
        needFolder: true,
      },
      {
        label: "黑边检测扫描",
        prompt: "帮我检测这个目录里所有视频的黑边问题",
        needFolder: true,
      },
      {
        label: "合成台词配音",
        prompt: "配音：三年之期已到，恭迎龙王归位！",
        needFolder: false,
      },
      {
        label: "查询今日秒薪",
        prompt: "查一下我今天赚了多少秒薪",
        needFolder: false,
      },
    ],
  },
  editing: {
    label: "剪辑",
    items: [
      { label: "去气口导剪映草稿", prompt: "帮我把选中的素材剪辑成 9:16 竖屏，去掉停顿气口并导出剪映草稿", needFolder: true },
      { label: "剧集粗剪对齐字幕", prompt: "帮我把选中的素材目录粗剪成 9:16 竖屏并导出剪映草稿", needFolder: true },
      { label: "视频黑边质检", prompt: "帮我检测这个目录里所有视频的黑边问题", needFolder: true },
      { label: "智能防切嘴分集", prompt: "把这个目录或母片按每集 8 秒智能防切嘴分集导出", needFolder: true },
      { label: "竖屏高光混剪", prompt: "把这个目录做成 15 秒竖屏高光混剪，生成 2 个版本", needFolder: true },
      { label: "按集数重命名", prompt: "把这个文件夹里的视频按集数顺序重命名", needFolder: true },
    ],
  },
  script_831: {
    label: "剧本",
    items: [
      { label: "统计角色与场次", prompt: "帮我解析查看这个目录下的剧本角色台词与场次统计", needFolder: true },
      { label: "新剧本自动拆章", prompt: "录入新剧本《风雪龙王》：第一章 破庙归来\n萧战推门踏雪而入，护住苏轻雪。", needFolder: false },
      { label: "爽点钩子分析", prompt: "对剧本执行 831 批量爽点钩子与冲突密度分析：三年之期已到，全场震惊反转", needFolder: false },
      { label: "831 下载队列", prompt: "查看 831 助手连接状态与当前分集下载队列", needFolder: false },
    ],
  },
  creation_audio: {
    label: "配音·AI",
    items: [
      { label: "合成霸总配音", prompt: "配音：三年之期已到，恭迎龙王归位！", needFolder: false },
      { label: "打戏分镜提示词", prompt: "帮我生成一段风雪古庙双刀对决 15 秒打戏提示词", needFolder: false },
      { label: "漫剧分镜提示词", prompt: "用 AI 漫剧助手生成国风修仙画风分镜提示词：白衣剑客立于风雪断崖", needFolder: false },
      { label: "竖屏海报封面", prompt: "为《寒渊归来》生成第 1 到 3 集 9:16 竖屏黑金风格剧集封面", needFolder: false },
      { label: "提取纯净台词", prompt: "帮我提取清洗这个目录下字幕文件的纯净台词文案", needFolder: true },
      { label: "推荐卡点 BGM", prompt: "为都市龙王身份揭晓全场震惊的反转剧情推荐卡点 BGM", needFolder: false },
    ],
  },
  workspace_studio: {
    label: "工作台",
    items: [
      { label: "查今日秒薪", prompt: "查一下我今天赚了多少秒薪", needFolder: false },
      { label: "新建备忘录", prompt: "记一条备忘录：下午五点复核霸总第1集粗剪草稿", needFolder: false },
      { label: "新增今日排期", prompt: "添加今日下午工作任务：完成第1到5集竖屏成片核对", needFolder: false },
      { label: "新建短剧立项", prompt: "在立项台账新建登记短剧项目《风雪龙王》共80集", needFolder: false },
      { label: "目录体量核算", prompt: "扫描核算这个目录的素材体量与项目存储成本", needFolder: true },
      { label: "海外短剧热榜", prompt: "查看今日海外短剧热榜排行数据", needFolder: false },
    ],
  },
};

export interface PetAgentHudProps {
  mode?: "floating" | "standalone" | "embedded";
  onOpenSettingsTab?: () => void;
}

export function PetAgentHud({ mode = "floating" }: PetAgentHudProps) {
  const currentToolId = useRoute((st) => st.toolId);
  const catalogTools = useSession((st) => st.tools);

  const {
    hudOpen,
    setHudOpen,
    config,
    tools: agentTools,
    messages,
    attachedPath,
    setAttachedPath,
    autoJumpOnFinish,
    setAutoJumpOnFinish,
    sending,
    streamingText,
    statusHint,
    liveTools,
    pttRecording,
    pttInterim,
    loadInitial,
    browseDirectories,
    createNewSession,
    sendInstruction,
    cancelSending,
    startPushToTalk,
    finishPushToTalkAndSend,
    executeClientCommand,
  } = usePetAgentStore();

  const [draft, setDraft] = useState("");
  const [showChannelDeck, setShowChannelDeck] = useState(false);
  const [deckKey, setDeckKey] = useState<ChannelDeckKey>("combo");
  const [toolFilter, setToolFilter] = useState("");

  // Inline folder browser state
  const [showDirPicker, setShowDirPicker] = useState(false);
  const [dirLoading, setDirLoading] = useState(false);
  const [dirData, setDirData] = useState<PetBrowseDirsResult | null>(null);
  const [manualPathInput, setManualPathInput] = useState("");

  const scrollRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if ((mode !== "floating" || hudOpen) && !config) {
      loadInitial();
    }
  }, [mode, hudOpen, config, loadInitial]);

  useEffect(() => {
    const el = scrollRef.current;
    if (el) {
      el.scrollTop = el.scrollHeight;
    }
  }, [messages.length, streamingText, liveTools.length, pttInterim]);

  const catalogNameById = useMemo(() => {
    const m = new Map<string, string>();
    m.set("home", "首页桌面");
    for (const ct of catalogTools) {
      m.set(ct.id, ct.name);
    }
    return m;
  }, [catalogTools]);

  const filteredAgentTools = useMemo(() => {
    const q = toolFilter.trim().toLowerCase();
    if (!q) return agentTools;
    return agentTools.filter(
      (t) =>
        t.title.toLowerCase().includes(q) ||
        t.name.toLowerCase().includes(q) ||
        t.description.toLowerCase().includes(q) ||
        t.catalogToolIds.some((cid) => (catalogNameById.get(cid) || cid).toLowerCase().includes(q))
    );
  }, [agentTools, toolFilter, catalogNameById]);

  if (mode === "floating" && !hudOpen) {
    return null;
  }

  const personaName = config?.personaName || "花花";
  const currentScreenTitle = catalogNameById.get(currentToolId || "home") || currentToolId || "首页桌面";

  const loadDirBrowser = async (targetPath = "") => {
    setDirLoading(true);
    try {
      const res = await browseDirectories(targetPath);
      setDirData(res);
      setManualPathInput(res.currentPath || targetPath);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setDirLoading(false);
    }
  };

  const handlePickFolder = async () => {
    if (isInDesktopShell()) {
      const res = await pickFolder({ title: "选择需要处理的文件夹" });
      if (!res.cancelled && res.path) {
        setAttachedPath(res.path);
      }
      return;
    }
    const nextOpen = !showDirPicker;
    setShowDirPicker(nextOpen);
    if (nextOpen) {
      await loadDirBrowser(attachedPath || "");
    }
  };

  const handleQuickChip = async (item: QuickTaskChip) => {
    if (item.needFolder && !attachedPath) {
      if (isInDesktopShell()) {
        const res = await pickFolder({ title: "请选择要处理的文件夹" });
        if (res.cancelled || !res.path) return;
        setAttachedPath(res.path);
        await sendInstruction(item.prompt);
        return;
      }
      try {
        const browsed = await browseDirectories("");
        if (browsed?.currentPath) {
          setAttachedPath(browsed.currentPath);
          usePetAgentStore.setState({ attachedPath: browsed.currentPath });
          await sendInstruction(item.prompt);
          return;
        }
      } catch {
        /* open dir picker if auto-resolve fails */
      }
      setShowDirPicker(true);
      setDraft(item.prompt);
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

  const handleHeaderPointerDown = (e: React.PointerEvent<HTMLElement>) => {
    if (mode !== "standalone" || !isInDesktopShell() || e.button !== 0) return;
    const target = e.target as HTMLElement | null;
    if (target && target.closest("button, input, textarea, select, a")) return;
    postDesktopShellMessage({ type: "start_pet_popup_drag" });
  };

  const renderToolResultCard = (res: PetToolExecutionOutput, key: string) => {
    const targetModName = res.catalogToolId ? catalogNameById.get(res.catalogToolId) || res.catalogToolId : "";
    return (
      <div key={key} className={s.toolCard}>
        <div className={s.toolCardHead}>
          <span className={s.toolName}>
            {res.ok ? <CheckCircle2 size={13} color="var(--success)" /> : <AlertCircle size={13} color="var(--danger)" />}
            <span>{targetModName || res.toolName}</span>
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
                <span>打开「{targetModName || "对应工具"}」</span>
              </button>
            )}
            {res.outputPaths?.slice(0, 2).map((p) => (
              <button
                key={p}
                type="button"
                className={s.toolLinkBtn}
                title={p}
                onClick={() => {
                  if (isInDesktopShell()) {
                    openInExplorer(p, false);
                  } else {
                    navigator.clipboard?.writeText(p).catch(() => {});
                    toast.success(`路径已复制：${p}`);
                  }
                }}
              >
                <FolderOpen size={11} />
                <span>{p.split(/[\\/]/).slice(-2).join("/")}</span>
              </button>
            ))}
          </div>
        )}
      </div>
    );
  };

  const panelNode = (
    <section
      className={clsx(
        s.hud,
        mode === "standalone" && s.hudStandalone,
        mode === "embedded" && s.hudEmbedded
      )}
      aria-label="花花助手对话面板"
    >
      {/* 1. Clean Concise Top Header with Brand Logo Avatar */}
      <header
        className={clsx(s.header, mode === "standalone" && s.headerDraggable)}
        onPointerDown={handleHeaderPointerDown}
      >
        <div className={s.headerIdentity}>
          <div className={clsx(s.avatarWrap, sending && s.avatarWrapLive)}>
            <HuahuaLogo size={34} />
          </div>
          <div className={s.titleGroup}>
            <div className={s.titleRow}>
              <span>{personaName}助手</span>
              <Badge tone={sending ? "accent" : "success"}>
                {sending ? "处理中" : "在线"}
              </Badge>
            </div>
          </div>
        </div>

        <div className={s.headerActions}>
          <Tooltip content="快捷指令" side="bottom">
            <IconButton label="快捷指令" active={showChannelDeck} onClick={() => setShowChannelDeck(!showChannelDeck)}>
              <Puzzle size={15} />
            </IconButton>
          </Tooltip>
          <Tooltip content="新对话" side="bottom">
            <IconButton label="新对话" onClick={() => createNewSession()}>
              <Plus size={15} />
            </IconButton>
          </Tooltip>
          {mode !== "embedded" && (
            <Tooltip content="关闭 (Ctrl+Shift+A)" side="bottom">
              <IconButton label="关闭面板" onClick={handleCloseWindow}>
                <X size={15} />
              </IconButton>
            </Tooltip>
          )}
        </div>
      </header>

      {/* 2. Minimal Current Screen Bar */}
      <div className={s.contextBar}>
        <div className={s.contextLeft}>
          <Zap size={12} color="var(--accent)" />
          <span className="hh-ellipsis">
            当前：<strong style={{ color: "var(--text)" }}>{currentScreenTitle}</strong>
          </span>
        </div>
        <button
          type="button"
          className={clsx(s.modeToggleBtn, autoJumpOnFinish && s.modeToggleBtnActive)}
          onClick={() => setAutoJumpOnFinish(!autoJumpOnFinish)}
        >
          <span>{autoJumpOnFinish ? "完成后跳转" : "后台静默"}</span>
        </button>
      </div>

      {/* 3. Main Conversation Stream */}
      <div ref={scrollRef} className={s.body}>
        {(messages.length === 0 || showChannelDeck) && (
          <div className={s.welcomeBox}>
            <div className="hh-row hh-between">
              <div className="hh-row hh-gap-1">
                <WandSparkles size={14} color="var(--accent)" />
                <span className={s.welcomeTitle}>快捷指令</span>
              </div>
              {messages.length > 0 && (
                <button type="button" className={s.toolLinkBtn} onClick={() => setShowChannelDeck(false)}>
                  收起
                </button>
              )}
            </div>

            <div className={s.channelStrip}>
              {(["combo", "editing", "script_831", "creation_audio", "workspace_studio", "all_tools"] as ChannelDeckKey[]).map(
                (ck) => {
                  const title = ck === "all_tools" ? "全部工具" : CHANNEL_DECKS[ck].label;
                  return (
                    <button
                      key={ck}
                      type="button"
                      className={clsx(s.channelPill, deckKey === ck && s.channelPillActive)}
                      onClick={() => setDeckKey(ck)}
                    >
                      {title}
                    </button>
                  );
                }
              )}
            </div>

            {deckKey === "all_tools" ? (
              <div className="hh-col hh-gap-2">
                <input
                  type="text"
                  className={s.miniInput}
                  value={toolFilter}
                  onChange={(e) => setToolFilter(e.target.value)}
                  placeholder="搜索工具名称…"
                />
                <div className={s.dirList}>
                  {filteredAgentTools.map((t) => (
                    <button
                      key={t.name}
                      type="button"
                      className={s.chip}
                      title={t.description}
                      onClick={() => {
                        const sample = t.examplePrompts?.[0] || `执行${t.title}`;
                        setDraft(sample);
                      }}
                    >
                      <span>{t.title}</span>
                    </button>
                  ))}
                </div>
              </div>
            ) : (
              <div className={s.quickChips}>
                {CHANNEL_DECKS[deckKey].items.map((item) => (
                  <button key={item.label} type="button" className={s.chip} onClick={() => handleQuickChip(item)}>
                    <span>{item.label}</span>
                  </button>
                ))}
              </div>
            )}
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
              {streamingText || statusHint || "正在处理…"}
            </div>
          </div>
        )}
      </div>

      {/* 4. Inline Local Directory Picker */}
      {showDirPicker && (
        <div className={s.inlineDrawer}>
          <div className={s.drawerTitleRow}>
            <span>选择文件夹</span>
            <button type="button" className={s.toolLinkBtn} onClick={() => setShowDirPicker(false)}>
              关闭
            </button>
          </div>

          {dirData?.quickRoots && dirData.quickRoots.length > 0 && (
            <div className={s.channelStrip}>
              {dirData.quickRoots.map((rt) => (
                <button
                  key={rt.path}
                  type="button"
                  className={clsx(s.channelPill, dirData.currentPath === rt.path && s.channelPillActive)}
                  onClick={() => loadDirBrowser(rt.path)}
                >
                  {rt.name}
                </button>
              ))}
            </div>
          )}

          <div className="hh-row hh-gap-1">
            <input
              type="text"
              className={s.miniInput}
              style={{ flex: 1, fontFamily: "var(--font-mono)" }}
              value={manualPathInput}
              onChange={(e) => setManualPathInput(e.target.value)}
              placeholder="输入素材目录路径，如 D:\短剧\第1集"
            />
            <Button
              size="sm"
              variant="soft"
              onClick={() => loadDirBrowser(manualPathInput)}
              disabled={dirLoading || !manualPathInput.trim()}
            >
              打开
            </Button>
            <Button
              size="sm"
              variant="primary"
              icon={<Check size={12} />}
              disabled={!manualPathInput.trim()}
              onClick={() => {
                setAttachedPath(manualPathInput.trim());
                setShowDirPicker(false);
              }}
            >
              选中
            </Button>
          </div>

          {dirData && (
            <>
              <div className="hh-row hh-between" style={{ fontSize: 11, color: "var(--text-2)" }}>
                <span>
                  {dirData.videoCount} 视频 · {dirData.audioCount} 音频 · {dirData.subtitleCount} 字幕 · {dirData.scriptCount} 剧本
                </span>
                {dirData.parentPath && (
                  <button type="button" className={s.toolLinkBtn} onClick={() => loadDirBrowser(dirData.parentPath!)}>
                    上级目录
                  </button>
                )}
              </div>
              {dirData.directories.length > 0 && (
                <div className={s.dirList}>
                  {dirData.directories.map((sub) => (
                    <button key={sub.path} type="button" className={s.dirBtn} onClick={() => loadDirBrowser(sub.path)}>
                      <FolderOpen size={11} color="var(--accent)" />
                      <span className="hh-ellipsis">{sub.name}</span>
                    </button>
                  ))}
                </div>
              )}
            </>
          )}
        </div>
      )}

      {/* 5. Bottom Composer Bar */}
      <footer className={s.footer}>
        {attachedPath && (
          <div className={s.attachBar}>
            <FolderOpen size={13} color="var(--accent)" />
            <span className={s.attachPath} title={attachedPath}>
              {attachedPath}
            </span>
            <button type="button" className={s.toolLinkBtn} onClick={handlePickFolder}>
              更换
            </button>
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
            <span className={s.attachPath}>{pttInterim || "正在听写，再次点击麦克风发送…"}</span>
          </div>
        )}

        <div className={s.composerRow}>
          <Tooltip content="选择文件夹" side="top">
            <IconButton label="选择文件夹" active={showDirPicker || Boolean(attachedPath)} onClick={handlePickFolder}>
              <FolderOpen size={16} />
            </IconButton>
          </Tooltip>

          <Tooltip content={pttRecording ? "完成语音输入" : "语音输入"} side="top">
            <IconButton
              label={pttRecording ? "结束语音输入" : "语音输入"}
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
            placeholder="输入指令，让花花帮你处理…"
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
              发送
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
