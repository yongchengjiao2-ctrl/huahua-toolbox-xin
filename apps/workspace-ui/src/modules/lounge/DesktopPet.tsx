import { useCallback, useEffect, useMemo, useState } from "react";
import {
  ArrowUpRight,
  Bot,
  Check,
  CloudDownload,
  Eye,
  EyeOff,
  Flame,
  Focus,
  FolderOpen,
  Footprints,
  Hand,
  Layers,
  Monitor,
  Pin,
  Play,
  Plus,
  Puzzle,
  RefreshCw,
  RotateCcw,
  Sparkles,
  Trash2,
  Wind,
  Zap,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg, qs } from "@/core/api";
import { isInDesktopShell, openInExplorer, pickFolder } from "@/core/desktop";
import { clsx } from "@/core/format";
import { useAsync, useDebounced } from "@/core/hooks";
import { navigate, useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import {
  PET_ACTIONS,
  PET_DEFAULT_CHARACTER,
  PET_DEFAULT_NAME,
  PET_SIZE_DEFAULT,
  PET_SIZE_MAX,
  PET_SIZE_MIN,
  PetAgentHud,
  PetAvatar,
  petActionLabel,
  usePetAgentStore,
  usePetStore,
  type PetAction,
  type PetConfig,
  type PetPatch,
  type PetAgentToolSpec,
} from "@/features/pet";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  ErrorState,
  Field,
  HuahuaLogo,
  IconButton,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  SearchInput,
  Switch,
  Tabs,
  toast,
} from "@/ui";
import s from "./DesktopPet.module.css";

interface PetCharacter {
  id: string;
  name: string;
  source: string;
  category?: string;
  author: string;
  license: string;
  frames: number;
  columns?: number;
  kind?: string;
  avatar?: string;
  bundled?: boolean;
  bundledFile?: string;
  localReady?: boolean;
  spriteUrl?: string;
  previewUrl?: string;
}

interface PetLibraryCategory {
  name: string;
  totalCount: number;
  readyCount: number;
}

interface PetsLibraryRes {
  detected?: boolean;
  petLibraryDir?: string;
  catalogCount?: number;
  bundledCount?: number;
  localReadyCount?: number;
  totalCount?: number;
  matchedCount?: number;
  categories?: PetLibraryCategory[];
  characters?: PetCharacter[];
  state?: PetConfig;
}

interface EnsurePetsRes {
  ok?: boolean;
  readyCount?: number;
  results?: Record<string, { ready?: boolean; source?: string; error?: string }>;
}

type PetCenterTab = "sprites" | "agent" | "skills";

type WorkflowStageKey = "all" | "stage_script" | "stage_cut" | "stage_jianying" | "stage_ai_voice" | "stage_review_ops";

const ACTION_ICONS: Record<PetAction, React.ReactNode> = {
  idle: <Wind size={14} />,
  walk: <Footprints size={14} />,
  wave: <Hand size={14} />,
  jump: <Zap size={14} />,
  focus: <Focus size={14} />,
};

const SIZE_PRESETS = [
  { label: "小巧 150px", value: 150 },
  { label: "默认 205px", value: PET_SIZE_DEFAULT },
  { label: "大号 280px", value: 280 },
];

const ENSURE_BATCH_SIZE = 24;

interface FeaturedWorkflowItem {
  id: string;
  title: string;
  stage: string;
  summary: string;
  toolId: string;
  prompt: string;
}

const FEATURED_CORE_WORKFLOWS: FeaturedWorkflowItem[] = [
  {
    id: "fw-roughcut",
    title: "短剧粗剪直出剪映草稿",
    stage: "主力粗剪",
    summary: "自动对齐剧本台词、剔除停顿气口并生成 9:16 竖屏剪映工程草稿。",
    toolId: "drama-roughcut",
    prompt: "帮我把选中的素材目录粗剪成 9:16 竖屏并导出剪映草稿",
  },
  {
    id: "fw-series",
    title: "智能防切嘴分集",
    stage: "批量分集",
    summary: "基于人声静音间隙智能切集，杜绝台词切半句，支持留悬念钩子。",
    toolId: "series-workflow",
    prompt: "把这个目录或母片按智能防切嘴分集导出",
  },
  {
    id: "fw-jianying",
    title: "剪映草稿 0 空间批量迁移",
    stage: "草稿管理",
    summary: "极速扫描剪映草稿，一键软链迁移释放 C 盘空间且剪映仍可直接打开。",
    toolId: "jianying-draft-library",
    prompt: "扫描本机剪映草稿库并查看草稿占用情况",
  },
  {
    id: "fw-tts",
    title: "双引擎 AI 情感配音",
    stage: "配音合成",
    summary: "Index-TTS2 与 VoxCPM2 登录即预热，零配置合成角色情感对白。",
    toolId: "tts-studio",
    prompt: "配音：三年之期已到，恭迎龙王归位！",
  },
  {
    id: "fw-sub-remove",
    title: "原生内置无痕去字幕",
    stage: "画面修复",
    summary: "内置框选硬字幕区域一键无痕擦除重绘，无需打开外部独立窗口。",
    toolId: "subtitle-removal",
    prompt: "打开去字幕工具处理视频底部硬字幕",
  },
  {
    id: "fw-review",
    title: "分屏审片打点导时间轴",
    stage: "审片协同",
    summary: "左审片播放器打点标注、右剧本与修改文档对照，节点一键导入时间轴。",
    toolId: "review-workspace",
    prompt: "打开分屏审片工作台核对成片问题节点",
  },
];

const WORKFLOW_STAGES: Array<{
  key: Exclude<WorkflowStageKey, "all">;
  title: string;
  subtitle: string;
}> = [
  {
    key: "stage_script",
    title: "① 831 网页工具箱",
    subtitle: "内嵌 831 网页与配套辅助小工具（选集下载、定时续点、时长分组、资产上传）",
  },
  {
    key: "stage_cut",
    title: "② 核心粗剪·混剪与智能分集",
    subtitle: "自动去气口粗剪、防切嘴智能分集、高光去重混剪与多轨精剪",
  },
  {
    key: "stage_jianying",
    title: "③ 剪映草稿库与批量质检",
    subtitle: "剪映草稿识别迁移、视频黑边检测、按集数重命名、首帧封面合成",
  },
  {
    key: "stage_ai_voice",
    title: "④ AI 配音·漫剧·去字幕与配乐",
    subtitle: "双模型情感配音、无痕去字幕、提取纯净台词、漫剧分镜与卡点 BGM",
  },
  {
    key: "stage_review_ops",
    title: "⑤ 审片协同·秒薪台账与日常管理",
    subtitle: "分屏审片导时间轴、影策协同画布、秒薪核算、项目排期与备忘录",
  },
];

function classifyToolStage(spec: PetAgentToolSpec): Exclude<WorkflowStageKey, "all"> {
  const hay = `${spec.name} ${spec.title} ${(spec.catalogToolIds || []).join(" ")}`.toLowerCase();
  if (spec.category === "script_831" || /script|831|剧本/.test(hay)) {
    return "stage_script";
  }
  if (spec.category === "creation_audio" || /tts|voice|配音|字幕|漫剧|海报|封面|bgm|音乐|subtitle/.test(hay)) {
    if (/rename|black|border|黑边|jianying|剪映|草稿/.test(hay)) {
      return "stage_jianying";
    }
    return "stage_ai_voice";
  }
  if (spec.category === "editing") {
    if (/jianying|draft|剪映|草稿|black|黑边|rename|重命名|cover|首帧|batch|批量/.test(hay)) {
      return "stage_jianying";
    }
    return "stage_cut";
  }
  return "stage_review_ops";
}

export default function DesktopPet({ tool }: ToolPageProps) {
  const subTab = useRoute((st) => st.sub?.tab);
  const catalogTools = useSession((st) => st.tools);
  const [tab, setTab] = useState<PetCenterTab>("sprites");

  useEffect(() => {
    if (subTab === "sprites" || subTab === "skills" || subTab === "agent") {
      setTab(subTab);
    }
  }, [subTab]);

  const storeConfig = usePetStore((st) => st.config);
  const applyStore = usePetStore((st) => st.apply);
  const updateStore = usePetStore((st) => st.update);

  const {
    config: agentCfg,
    tools: agentTools,
    sessions,
    activeSessionId,
    loadInitial: loadAgentInit,
    selectSession,
    createNewSession,
    deleteSession,
    sendInstruction,
  } = usePetAgentStore();

  useEffect(() => {
    loadAgentInit();
  }, [loadAgentInit]);

  // Sprite gallery state
  const [query, setQuery] = useState("");
  const debouncedQuery = useDebounced(query, 240);
  const [category, setCategory] = useState("");
  const [localOnly, setLocalOnly] = useState(false);
  const [pageLimit, setPageLimit] = useState(60);
  const [busyKey, setBusyKey] = useState<string>("");
  const [syncProgress, setSyncProgress] = useState<{ done: number; total: number } | null>(null);
  const [draftSize, setDraftSize] = useState<number | null>(null);
  const [globalSpriteVer, setGlobalSpriteVer] = useState<number>(0);
  const [petSpriteVers, setPetSpriteVers] = useState<Record<string, number>>({});

  // Consolidated workflow skill catalog filter
  const [skillQuery, setSkillQuery] = useState("");
  const [stageFilter, setStageFilter] = useState<WorkflowStageKey>("all");

  const { data, error, loading, reload } = useAsync<PetsLibraryRes>(async () => {
    try {
      return await api<PetsLibraryRes>(
        `/api/v1/ecosystem/pets/library${qs({
          q: debouncedQuery.trim(),
          category,
          localOnly: localOnly ? "1" : "",
          limit: pageLimit,
        })}`
      );
    } catch {
      return await api<PetsLibraryRes>(
        `/api/v1/ecosystem/pets${qs({ q: debouncedQuery.trim(), limit: pageLimit })}`
      );
    }
  }, [debouncedQuery, category, localOnly, pageLimit]);

  useEffect(() => {
    if (data?.state) {
      applyStore(data.state);
    }
  }, [data?.state, applyStore]);

  const cfg: PetConfig = storeConfig ||
    data?.state || {
      enabled: true,
      characterId: PET_DEFAULT_CHARACTER,
      characterName: PET_DEFAULT_NAME,
      action: "idle",
      sizePx: PET_SIZE_DEFAULT,
      topMost: true,
    };

  const characters = data?.characters || [];
  const categories = data?.categories || [];
  const catalogCount = data?.totalCount || data?.catalogCount || characters.length || 478;
  const matchedCount = data?.matchedCount ?? characters.length;
  const currentCharMeta = characters.find((c) => c.id === cfg.characterId);
  const currentSize = draftSize ?? Math.max(PET_SIZE_MIN, Math.min(PET_SIZE_MAX, Number(cfg.sizePx || PET_SIZE_DEFAULT)));
  const previewPx = Math.round(124 + ((currentSize - PET_SIZE_MIN) / (PET_SIZE_MAX - PET_SIZE_MIN)) * 64);
  const inShell = isInDesktopShell();

  const toolNameMap = useMemo(() => {
    const m = new Map<string, string>();
    for (const ct of catalogTools) {
      m.set(ct.id, ct.name);
    }
    return m;
  }, [catalogTools]);

  const groupedSkills = useMemo(() => {
    const q = skillQuery.trim().toLowerCase();
    const buckets: Record<Exclude<WorkflowStageKey, "all">, PetAgentToolSpec[]> = {
      stage_script: [],
      stage_cut: [],
      stage_jianying: [],
      stage_ai_voice: [],
      stage_review_ops: [],
    };
    for (const spec of agentTools) {
      const stg = classifyToolStage(spec);
      if (stageFilter !== "all" && stg !== stageFilter) continue;
      if (q) {
        const modLabels = (spec.catalogToolIds || []).map((id) => toolNameMap.get(id) || id).join(" ");
        const match =
          spec.title.toLowerCase().includes(q) ||
          spec.description.toLowerCase().includes(q) ||
          modLabels.toLowerCase().includes(q);
        if (!match) continue;
      }
      buckets[stg].push(spec);
    }
    return buckets;
  }, [agentTools, skillQuery, stageFilter, toolNameMap]);

  const applyPatch = useCallback(
    async (patch: PetPatch, key = "patch", successMsg?: string) => {
      setBusyKey(key);
      try {
        await updateStore(patch);
        if (successMsg) toast.success(successMsg);
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setBusyKey("");
      }
    },
    [updateStore]
  );

  const handleSummonCharacter = useCallback(
    async (pet: PetCharacter) => {
      const key = `char-${pet.id}`;
      setBusyKey(key);
      try {
        await api<EnsurePetsRes>("/api/v1/ecosystem/pets/ensure", {
          method: "POST",
          body: { id: pet.id },
        }).catch(() => null);

        await updateStore({ enabled: true, characterId: pet.id });

        const nextVer = Date.now();
        setPetSpriteVers((prev) => ({ ...prev, [pet.id]: nextVer }));
        reload({ silent: true });

        toast.success(`已切换桌宠为「${pet.name}」`);
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setBusyKey("");
      }
    },
    [updateStore, reload]
  );

  const handleSyncVisiblePets = useCallback(async () => {
    const visibleIds = characters.map((c) => c.id).filter(Boolean);
    if (visibleIds.length === 0) {
      toast.info("当前页暂无可同步角色");
      return;
    }
    setBusyKey("sync-page");
    setSyncProgress({ done: 0, total: visibleIds.length });
    let readyTotal = 0;
    try {
      for (let i = 0; i < visibleIds.length; i += ENSURE_BATCH_SIZE) {
        const chunk = visibleIds.slice(i, i + ENSURE_BATCH_SIZE);
        const res = await api<EnsurePetsRes>("/api/v1/ecosystem/pets/ensure", {
          method: "POST",
          body: { ids: chunk },
        });
        readyTotal += Number(res?.readyCount || 0);
        setSyncProgress({ done: Math.min(visibleIds.length, i + chunk.length), total: visibleIds.length });
      }
      setGlobalSpriteVer(Date.now());
      reload({ silent: true });
      toast.success(`当前页角色同步完成：${readyTotal} / ${visibleIds.length} 只图集已就绪`);
    } catch (e) {
      toast.error("同步当前页角色失败：" + errMsg(e));
    } finally {
      setBusyKey("");
      setSyncProgress(null);
    }
  }, [characters, reload]);

  const commitSize = useCallback(
    async (nextPx: number) => {
      const clamped = Math.max(PET_SIZE_MIN, Math.min(PET_SIZE_MAX, Math.round(nextPx)));
      setDraftSize(null);
      if (clamped === Number(cfg.sizePx)) return;
      await applyPatch({ sizePx: clamped }, "size");
    },
    [applyPatch, cfg.sizePx]
  );

  const handleMountPetLibrary = async () => {
    if (!inShell) {
      toast.info("请在桌面客户端中点击选择本机 tools\\pet-library 目录。");
      return;
    }
    setBusyKey("mount");
    try {
      const picked = await pickFolder({ title: "选择包含 catalog.json 的 pet-library 精灵目录" });
      if (picked.cancelled || !picked.path) return;
      const res = await api<{ ok?: boolean; catalogCount?: number; petLibraryDir?: string }>(
        "/api/v1/ecosystem/pets/mount",
        { method: "POST", body: { path: picked.path } }
      );
      setGlobalSpriteVer(Date.now());
      toast.success(`已挂载精灵图集库（共 ${res.catalogCount || 478} 只角色）`);
      reload();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyKey("");
    }
  };

  const handlePreviewInteract = () => {
    const nextAction: PetAction = cfg.action === "jump" ? "wave" : "jump";
    applyPatch({ action: nextAction }, `act-${nextAction}`);
  };

  const heroCacheKey = petSpriteVers[cfg.characterId] || globalSpriteVer || undefined;

  return (
    <Page width="full">
      <PageHeader
        icon={<HuahuaLogo size={28} />}
        title="花花桌宠"
        description="启动工具箱自动出现陪伴，单击桌宠即可弹出花花助手对话框跨模块派活"
        badge={
          <Badge tone={cfg.enabled ? "success" : "neutral"} dot>
            {cfg.enabled ? "桌面陪伴中" : "已隐藏"}
          </Badge>
        }
        actions={
          <>
            <Button
              variant="soft"
              icon={<Bot size={15} />}
              onClick={() => usePetAgentStore.getState().setHudOpen(true)}
            >
              打开花花对话
            </Button>
            <Button
              variant={cfg.enabled ? "secondary" : "primary"}
              icon={cfg.enabled ? <EyeOff size={15} /> : <Eye size={15} />}
              loading={busyKey === "toggle"}
              onClick={() =>
                applyPatch(
                  { enabled: !cfg.enabled },
                  "toggle",
                  cfg.enabled ? "已隐藏桌面宠物" : `已召唤「${cfg.characterName || PET_DEFAULT_NAME}」`
                )
              }
            >
              {cfg.enabled ? "隐藏桌宠" : "召唤桌宠"}
            </Button>
          </>
        }
      />

      <Tabs<PetCenterTab>
        value={tab}
        onChange={setTab}
        items={[
          { value: "sprites", label: "桌宠精灵形象库", icon: <Sparkles size={15} />, count: catalogCount },
          { value: "skills", label: "核心工作流与技能整合", icon: <Layers size={15} />, count: agentTools.length || 45 },
          { value: "agent", label: "花花助手对话记录", icon: <Puzzle size={15} /> },
        ]}
      />

      {tab === "agent" && (
        <div className={s.agentWorkspace}>
          <aside className={s.sessionRail}>
            <div
              className={s.stage}
              style={{ minHeight: 164 }}
              role="button"
              tabIndex={0}
              title="点击互动"
              onClick={handlePreviewInteract}
            >
              <HuahuaLogo size={68} />
              <div className={s.stageMeta}>
                <div className={s.stageName}>{agentCfg?.personaName || "花花"}助手</div>
                <div className="hh-row hh-gap-1">
                  <Badge tone="success">在线</Badge>
                  <Button size="sm" variant="ghost" onClick={(e) => { e.stopPropagation(); setTab("sprites"); }}>
                    更换桌宠外观
                  </Button>
                </div>
              </div>
            </div>

            <div className="hh-row hh-between">
              <strong className="hh-sm">历史对话</strong>
              <Button size="sm" variant="soft" icon={<Plus size={13} />} onClick={() => createNewSession()}>
                新对话
              </Button>
            </div>

            <div className={s.sessionList}>
              {sessions.length === 0 ? (
                <div className="hh-xs hh-subtle" style={{ padding: "8px 4px" }}>
                  点击桌宠或在此输入指令即可开始对话
                </div>
              ) : (
                sessions.map((sess) => (
                  <div
                    key={sess.id}
                    className={clsx(s.sessionItem, sess.id === activeSessionId && s.sessionItemActive)}
                    onClick={() => selectSession(sess.id)}
                  >
                    <span className="hh-ellipsis" style={{ flex: 1 }}>
                      {sess.title}
                    </span>
                    <IconButton
                      size="sm"
                      label="删除会话"
                      onClick={(e) => {
                        e.stopPropagation();
                        deleteSession(sess.id);
                      }}
                    >
                      <Trash2 size={12} />
                    </IconButton>
                  </div>
                ))
              )}
            </div>
          </aside>

          <div>
            <PetAgentHud mode="embedded" />
          </div>
        </div>
      )}

      {tab === "sprites" && (
        <div className="hh-col hh-gap-4">
          <Panel
            title="桌宠外观与尺寸设置"
            subtitle={`当前形象：${cfg.characterName || PET_DEFAULT_NAME} · ${petActionLabel(cfg.action)}`}
            icon={<Sparkles size={15} />}
            actions={
              <div className="hh-row-wrap hh-gap-2">
                {inShell && (
                  <Button size="sm" icon={<FolderOpen size={13} />} loading={busyKey === "mount"} onClick={handleMountPetLibrary}>
                    挂载精灵目录
                  </Button>
                )}
                {data?.petLibraryDir && inShell && (
                  <Button size="sm" variant="ghost" icon={<FolderOpen size={13} />} onClick={() => openInExplorer(data.petLibraryDir!, false)}>
                    打开精灵文件夹
                  </Button>
                )}
                <Button size="sm" icon={<RefreshCw size={13} />} onClick={() => reload()} disabled={loading}>
                  刷新
                </Button>
                <Badge tone={inShell ? "accent" : "info"} icon={<Monitor size={12} />}>
                  {inShell ? "桌面透明悬浮" : "窗口内悬浮"}
                </Badge>
              </div>
            }
          >
            <div className={s.heroGrid}>
              <div
                className={s.stage}
                role="button"
                tabIndex={0}
                title="点击与当前精灵桌宠互动"
                onClick={handlePreviewInteract}
                onKeyDown={(e) => {
                  if (e.key === "Enter" || e.key === " ") {
                    e.preventDefault();
                    handlePreviewInteract();
                  }
                }}
              >
                <PetAvatar
                  characterId={cfg.characterId}
                  action={cfg.action}
                  size={previewPx}
                  animated
                  spriteUrl={currentCharMeta?.spriteUrl}
                  previewUrl={currentCharMeta?.previewUrl}
                  frames={currentCharMeta?.frames}
                  columns={currentCharMeta?.columns}
                  kind={currentCharMeta?.kind}
                  localReady={currentCharMeta?.localReady}
                  cacheKey={heroCacheKey}
                />
                <div className={s.stageMeta}>
                  <div className={s.stageName}>{cfg.characterName || PET_DEFAULT_NAME}</div>
                  <div className="hh-row hh-gap-1">
                    <Badge tone="accent">{petActionLabel(cfg.action)}</Badge>
                    <Badge>{currentSize} px</Badge>
                  </div>
                </div>
              </div>

              <div className={s.controls}>
                <Field label="桌宠动作">
                  <div className={s.actionGrid}>
                    {PET_ACTIONS.map((a) => {
                      const active = cfg.action === a.value;
                      return (
                        <Button
                          key={a.value}
                          size="sm"
                          variant={active ? "soft" : "secondary"}
                          icon={ACTION_ICONS[a.value]}
                          loading={busyKey === `act-${a.value}`}
                          onClick={() => applyPatch({ action: a.value }, `act-${a.value}`)}
                        >
                          {a.label}
                        </Button>
                      );
                    })}
                  </div>
                </Field>

                <Field label="缩放尺寸">
                  <div className="hh-col hh-gap-2">
                    <div className={s.sliderRow}>
                      <input
                        type="range"
                        className={s.slider}
                        min={PET_SIZE_MIN}
                        max={PET_SIZE_MAX}
                        step={1}
                        value={currentSize}
                        aria-label="桌宠缩放尺寸"
                        onChange={(e) => setDraftSize(Number(e.target.value))}
                        onPointerUp={(e) => commitSize(Number((e.target as HTMLInputElement).value))}
                        onKeyUp={(e) => commitSize(Number((e.target as HTMLInputElement).value))}
                        onBlur={(e) => {
                          if (draftSize !== null) commitSize(Number((e.target as HTMLInputElement).value));
                        }}
                      />
                      <span className={s.sizeValue}>{currentSize} px</span>
                      <Button size="sm" icon={<RotateCcw />} loading={busyKey === "size"} onClick={() => commitSize(PET_SIZE_DEFAULT)}>
                        重置
                      </Button>
                    </div>
                    <div className={s.presets}>
                      {SIZE_PRESETS.map((p) => (
                        <Button
                          key={p.value}
                          size="sm"
                          variant={currentSize === p.value ? "soft" : "ghost"}
                          onClick={() => commitSize(p.value)}
                        >
                          {p.label}
                        </Button>
                      ))}
                    </div>
                  </div>
                </Field>

                <div className="hh-row-wrap hh-between hh-gap-3">
                  <Switch
                    checked={cfg.topMost !== false}
                    disabled={busyKey === "topMost"}
                    label={
                      <span className="hh-row hh-gap-1">
                        <Pin size={14} />
                        <span>始终置顶显示</span>
                      </span>
                    }
                    onChange={(v) => applyPatch({ topMost: v }, "topMost", v ? "已开启桌面置顶" : "已取消桌面置顶")}
                  />
                </div>
              </div>
            </div>

            {!cfg.enabled && (
              <Alert
                tone="accent"
                style={{ marginTop: 14 }}
                title="当前桌宠已隐藏"
                actions={
                  <Button size="sm" variant="soft" onClick={() => applyPatch({ enabled: true }, "toggle", "已召唤桌宠")}>
                    立即召唤
                  </Button>
                }
              >
                点击「立即召唤」或在下方选择任意精灵形象即可恢复桌面陪伴。
              </Alert>
            )}
          </Panel>

          <Panel
            title="全部精灵形象库"
            subtitle={`共 ${catalogCount} 只精灵角色，点击即可切换形象`}
            actions={
              <div className="hh-row-wrap hh-gap-2">
                <Button
                  size="sm"
                  variant="primary"
                  icon={<CloudDownload size={14} />}
                  loading={busyKey === "sync-page"}
                  disabled={characters.length === 0 || Boolean(busyKey && busyKey !== "sync-page")}
                  onClick={handleSyncVisiblePets}
                >
                  {syncProgress
                    ? `同步中 ${syncProgress.done}/${syncProgress.total}…`
                    : `同步本页图集 (${characters.length})`}
                </Button>
                <Button size="sm" variant={localOnly ? "soft" : "ghost"} onClick={() => setLocalOnly((v) => !v)}>
                  {localOnly ? "仅看本地已缓存 ✓" : "仅看本地已缓存"}
                </Button>
                <SearchInput
                  value={query}
                  onChange={(val) => {
                    setQuery(val);
                    setPageLimit(60);
                  }}
                  placeholder="搜索角色名称…"
                  size="sm"
                  style={{ width: 220 }}
                />
              </div>
            }
          >
            {categories.length > 0 && (
              <div className="hh-row-wrap hh-gap-1" style={{ marginBottom: 12 }}>
                <Button
                  size="sm"
                  variant={category === "" ? "soft" : "ghost"}
                  onClick={() => {
                    setCategory("");
                    setPageLimit(60);
                  }}
                >
                  全部 ({data?.totalCount ?? catalogCount})
                </Button>
                {categories.map((c) => (
                  <Button
                    key={c.name}
                    size="sm"
                    variant={category === c.name ? "soft" : "ghost"}
                    onClick={() => {
                      setCategory(c.name);
                      setPageLimit(60);
                    }}
                  >
                    {c.name} ({c.totalCount})
                  </Button>
                ))}
              </div>
            )}

            {loading && !data ? (
              <LoadingBlock rows={5} label="加载桌宠形象库…" />
            ) : error ? (
              <ErrorState error={error} onRetry={() => reload()} />
            ) : characters.length === 0 ? (
              <EmptyState
                cat
                title="没有找到匹配的桌宠精灵"
                description="请清空筛选条件重试"
                action={
                  query || category || localOnly ? (
                    <Button
                      size="sm"
                      onClick={() => {
                        setQuery("");
                        setCategory("");
                        setLocalOnly(false);
                      }}
                    >
                      查看全部角色
                    </Button>
                  ) : undefined
                }
              />
            ) : (
              <>
                <div className={s.catalogGrid}>
                  {characters.map((p) => {
                    const isCurrent = p.id === cfg.characterId;
                    const switching = busyKey === `char-${p.id}`;
                    const cardCacheKey = petSpriteVers[p.id] || globalSpriteVer || undefined;
                    const framePreviewUrl =
                      p.previewUrl || `/api/v1/ecosystem/pets/preview?id=${encodeURIComponent(p.id)}&mode=frame`;
                    return (
                      <div key={p.id} className={clsx(s.charCard, isCurrent && s.charCardActive)}>
                        <div className={s.charTop}>
                          <div className={s.charThumb}>
                            <PetAvatar
                              characterId={p.id}
                              action={isCurrent ? cfg.action : "idle"}
                              size={52}
                              animated={isCurrent && Boolean(p.localReady)}
                              previewUrl={framePreviewUrl}
                              spriteUrl={p.spriteUrl}
                              frames={p.frames}
                              columns={p.columns}
                              kind={p.kind}
                              localReady={p.localReady}
                              cacheKey={cardCacheKey}
                            />
                          </div>
                          <div className={s.charInfo}>
                            <div className={s.charName} title={p.name}>
                              {p.name}
                            </div>
                            <div className={s.charBadges}>
                              {p.localReady ? (
                                <Badge tone="success">已缓存</Badge>
                              ) : p.bundled ? (
                                <Badge tone="accent">内置</Badge>
                              ) : (
                                <Badge tone="info">云端按需</Badge>
                              )}
                            </div>
                          </div>
                        </div>

                        <div className={s.charFoot}>
                          <Button
                            size="sm"
                            block
                            variant={isCurrent && cfg.enabled ? "soft" : "primary"}
                            icon={isCurrent && cfg.enabled ? <Check /> : <Sparkles />}
                            loading={switching}
                            onClick={() => void handleSummonCharacter(p)}
                          >
                            {isCurrent && cfg.enabled ? "当前使用中" : "切换此形象"}
                          </Button>
                        </div>
                      </div>
                    );
                  })}
                </div>

                {characters.length < matchedCount && (
                  <div style={{ display: "flex", justifyContent: "center", marginTop: 14 }}>
                    <Button size="sm" onClick={() => setPageLimit((n) => Math.min(500, n + 100))} disabled={loading}>
                      加载更多（{characters.length} / {matchedCount}）
                    </Button>
                  </div>
                )}
              </>
            )}
          </Panel>
        </div>
      )}

      {tab === "skills" && (
        <div className="hh-col hh-gap-4">
          {/* 1. 核心主线工作流精选（突出重点主体，一目了然） */}
          <Panel
            title="核心主力工作流（6 大高频重点工具）"
            subtitle="全部已实装可用 · 支持直接进入工具操作，或点击桌宠一句话代执行"
            icon={<Flame size={15} />}
          >
            <div className={s.skillGrid}>
              {FEATURED_CORE_WORKFLOWS.map((fw) => (
                <div
                  key={fw.id}
                  className={s.skillCard}
                  style={{ borderColor: "color-mix(in srgb, var(--accent) 42%, var(--border))" }}
                >
                  <div className="hh-row hh-between hh-gap-2">
                    <span className={s.skillTitle}>{fw.title}</span>
                    <Badge tone="accent">{fw.stage}</Badge>
                  </div>
                  <div className={s.skillDesc}>{fw.summary}</div>
                  <div className="hh-row-wrap hh-gap-2" style={{ marginTop: "auto", paddingTop: 6 }}>
                    <Button
                      size="sm"
                      variant="primary"
                      icon={<ArrowUpRight size={13} />}
                      onClick={() => navigate(fw.toolId)}
                    >
                      进入工具
                    </Button>
                    <Button
                      size="sm"
                      variant="secondary"
                      icon={<Play size={12} />}
                      onClick={() => {
                        usePetAgentStore.getState().setHudOpen(true);
                        void sendInstruction(fw.prompt);
                      }}
                    >
                      让花花执行
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          </Panel>

          {/* 2. 按五大短剧创作阶段分类整合的全量技能清单 */}
          <Panel
            title="全量技能按创作流程分类目录"
            subtitle="已将全部技能按「剧本前期 → 粗剪分集 → 剪映批处理 → 配音去字幕 → 审片协同」五大阶段归类整合"
            icon={<Layers size={15} />}
            actions={
              <SearchInput
                value={skillQuery}
                onChange={setSkillQuery}
                placeholder="搜索工具或用途（如 粗剪、分集、配音、草稿、审片）…"
                size="sm"
                style={{ width: 260 }}
              />
            }
          >
            <div className="hh-row-wrap hh-gap-1" style={{ marginBottom: 16 }}>
              <Button size="sm" variant={stageFilter === "all" ? "soft" : "ghost"} onClick={() => setStageFilter("all")}>
                全部阶段 ({agentTools.length})
              </Button>
              {WORKFLOW_STAGES.map((stg) => (
                <Button
                  key={stg.key}
                  size="sm"
                  variant={stageFilter === stg.key ? "soft" : "ghost"}
                  onClick={() => setStageFilter(stg.key)}
                >
                  {stg.title}
                </Button>
              ))}
            </div>

            <div className="hh-col hh-gap-4">
              {WORKFLOW_STAGES.map((stg) => {
                const list = groupedSkills[stg.key] || [];
                if (list.length === 0) return null;
                return (
                  <div key={stg.key} className="hh-col hh-gap-2">
                    <div
                      className="hh-row hh-between hh-row-wrap"
                      style={{
                        padding: "8px 12px",
                        borderRadius: "var(--r-md)",
                        background: "var(--surface-2)",
                        border: "1px solid var(--border)",
                      }}
                    >
                      <div className="hh-row hh-gap-2">
                        <strong style={{ fontSize: 13 }}>{stg.title}</strong>
                        <span className="hh-xs hh-subtle">{stg.subtitle}</span>
                      </div>
                      <Badge tone="neutral">{list.length} 项可用</Badge>
                    </div>

                    <div className={s.skillGrid}>
                      {list.map((spec) => {
                        const targetToolId = spec.catalogToolIds?.[0];
                        const targetToolName = targetToolId ? toolNameMap.get(targetToolId) || targetToolId : "全局指令";
                        return (
                          <div key={spec.name} className={s.skillCard}>
                            <div className="hh-row hh-between hh-gap-2">
                              <span className={s.skillTitle}>{spec.title}</span>
                              <Badge tone="neutral">{targetToolName}</Badge>
                            </div>
                            <div className={s.skillDesc}>{spec.description}</div>
                            <div className="hh-row-wrap hh-gap-2" style={{ marginTop: "auto", paddingTop: 4 }}>
                              {targetToolId && (
                                <Button
                                  size="sm"
                                  variant="soft"
                                  icon={<ArrowUpRight size={12} />}
                                  onClick={() => navigate(targetToolId)}
                                >
                                  打开工具
                                </Button>
                              )}
                              {spec.examplePrompts && spec.examplePrompts[0] && (
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  icon={<Play size={12} />}
                                  onClick={() => {
                                    usePetAgentStore.getState().setHudOpen(true);
                                    void sendInstruction(spec.examplePrompts[0]);
                                  }}
                                >
                                  试运行
                                </Button>
                              )}
                            </div>
                          </div>
                        );
                      })}
                    </div>
                  </div>
                );
              })}
            </div>
          </Panel>
        </div>
      )}
    </Page>
  );
}
