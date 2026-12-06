import { useCallback, useEffect, useRef, useState } from "react";
import {
  Check,
  Copy,
  Download,
  ExternalLink,
  KeyRound,
  Layers,
  Palette,
  Plus,
  RefreshCw,
  Send,
  Sparkles,
  Users,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import {
  hideEmbeddedOverlays,
  isInDesktopShell,
  measureElementBounds,
  onNativeOverlayState,
  postDesktopShellMessage,
} from "@/core/desktop";
import {
  Badge,
  Button,
  Card,
  Dialog,
  EmptyState,
  ErrorState,
  Field,
  FormGrid,
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  Select,
  Tag,
  Textarea,
  toast,
} from "@/ui";
import {
  CopyIconButton,
  GenerationPanel,
  RunBar,
  Workbench,
  copyWithToast,
  downloadText,
  useGeneration,
  useSessionState,
} from "./shared";
import s from "./create.module.css";

interface MangaCharacterCard {
  id: string;
  name: string;
  materialTag: string;
  roleType?: string;
  hair: string;
  eyes: string;
  outfit: string;
  weaponOrProp?: string;
  artStyle?: string;
  negativeTokens?: string;
}

interface MangaInjectedShot {
  shotIndex: number;
  originalLine: string;
  matchedRoles: string[];
  consistentPrompt: string;
}

interface MangaGenerateResult {
  shots: MangaInjectedShot[];
  engineNotice?: string;
}

interface MangaExtensionStatus {
  available: boolean;
  rootDir: string;
  fileCount: number;
  totalBytes: number;
  name: string;
  version: string;
  description: string;
  hasDoubaoDownloader: boolean;
  hasCanvasAutoPaste: boolean;
  platforms: string[];
}

const DEFAULT_SHOTS = `林风站在风雪庙门前按刀凝视远方
沈青衣从飞檐飘然而下落在林风身侧，递过天机卷轴
林风与沈青衣背靠背迎战黑衣追兵`;

const PROMPT_TEMPLATES: Array<{ label: string; style: string; shots: string }> = [
  {
    label: "国风武侠漫剧",
    style: "国风高精度赛璐璐漫剧厚涂，电影级冷暖边缘光，线条锐利，8K 细节",
    shots: `林风站在风雪庙门前按刀凝视远方，衣袂翻飞
沈青衣从飞檐飘然而下落在林风身侧，递过寒玉卷轴
林风与沈青衣背靠背迎战黑衣追兵，火花四溅`,
  },
  {
    label: "现代都市爽剧",
    style: "现代韩漫质感厚涂，高对比霓虹夜景光影，精致面部特写",
    shots: `男主推开宴会厅大门，全场宾客震惊回头
反派冷笑举杯挑衅，特写傲慢神态
男主亮出黑卡，逆光大远景霸气定格`,
  },
  {
    label: "玄幻修仙大场面",
    style: "东方玄幻三维动漫渲染感，体积云海与灵气粒子光效，史诗构图",
    shots: `主角御剑凌空立于云海之巅，雷劫金光在头顶汇聚
宿敌长老祭出九幽魔鼎，黑气遮天蔽日
主角一剑斩开天雷，金色剑芒贯穿云层`,
  },
];

const PLATFORMS = ["豆包", "即梦", "可灵", "DeepSeek", "Kimi", "通义千问", "Gemini", "ChatGPT", "LiblibAI"];

const EMPTY_FORM = {
  name: "",
  materialTag: "",
  hair: "",
  eyes: "",
  outfit: "",
  weaponOrProp: "",
};

export default function AiMangaAssistant({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();
  const [extStatus, setExtStatus] = useState<MangaExtensionStatus | null>(null);
  const [targetSite, setTargetSite] = useSessionState<string>("manga:site", "豆包");
  const [mangaDocked, setMangaDocked] = useState(false);

  const [chars, setChars] = useState<MangaCharacterCard[]>([]);
  const [charsLoading, setCharsLoading] = useState(true);
  const [charsError, setCharsError] = useState<unknown>(null);
  const [selectedIds, setSelectedIds] = useState<string[]>([]);

  const [shotsDraft, setShotsDraft] = useSessionState<string>("manga:shots", DEFAULT_SHOTS);
  const [ratio, setRatio] = useSessionState<string>("manga:ratio", "9:16");
  const [globalArtStyle, setGlobalArtStyle] = useSessionState<string>("manga:artStyle", "");

  const [modalOpen, setModalOpen] = useState(false);
  const [form, setForm] = useState(EMPTY_FORM);
  const [savingChar, setSavingChar] = useState(false);

  const dockStageRef = useRef<HTMLDivElement | null>(null);
  const gen = useGeneration<MangaGenerateResult>("manga");

  const loadExtensionStatus = useCallback(async () => {
    try {
      const res = await api.get<MangaExtensionStatus>("/api/v1/creation/manga/extension-status", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      });
      setExtStatus(res);
    } catch {
      setExtStatus(null);
    }
  }, []);

  const loadChars = useCallback(async () => {
    setCharsLoading(true);
    setCharsError(null);
    try {
      const res = await api.get<{ characters: MangaCharacterCard[] }>("/api/v1/creation/manga/characters");
      const list = res.characters || [];
      setChars(list);
      setSelectedIds((prev) => {
        if (prev.length === 0) return list.map((c) => c.id);
        const existing = new Set(list.map((c) => c.id));
        const kept = prev.filter((id) => existing.has(id));
        return kept.length ? kept : list.map((c) => c.id);
      });
    } catch (e) {
      setCharsError(e);
    } finally {
      setCharsLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadExtensionStatus();
    void loadChars();
  }, [loadExtensionStatus, loadChars]);

  useEffect(() => {
    if (!inShell) return;
    const unsub = onNativeOverlayState((st) => {
      if (st.target === "manga") {
        setMangaDocked(Boolean(st.visible && st.mode === "dock"));
      }
    });
    return () => {
      unsub();
      postDesktopShellMessage({ type: "hide_embedded_overlays", action: "hide_embedded_overlays", target: "manga" });
    };
  }, [inShell]);

  useEffect(() => {
    if (!inShell || !mangaDocked || !dockStageRef.current) return;
    const el = dockStageRef.current;
    const sync = () => {
      const bounds = measureElementBounds(el);
      if (bounds.width > 40 && bounds.height > 40) {
        postDesktopShellMessage({
          type: "update_overlay_bounds",
          action: "update_overlay_bounds",
          target: "manga",
          bounds,
        });
      }
    };
    const ro = new ResizeObserver(sync);
    ro.observe(el);
    window.addEventListener("scroll", sync, true);
    return () => {
      ro.disconnect();
      window.removeEventListener("scroll", sync, true);
    };
  }, [inShell, mangaDocked]);

  const openNativeMangaHost = (mode: "dock" | "window", promptToInject = "") => {
    if (!inShell) {
      toast.info("双栏 AI 漫剧宿主（含 MV3 扩展、豆包无水印下载与 DPAPI 加密账号）需在花花桌面客户端中使用。");
      if (promptToInject) {
        void copyWithToast(promptToInject, "已复制提示词，可直接粘贴到目标平台");
      }
      return;
    }
    const bounds = mode === "dock" && dockStageRef.current ? measureElementBounds(dockStageRef.current) : null;
    postDesktopShellMessage({
      type: "open_manga_assistant",
      action: "open_manga_assistant",
      mode,
      site: targetSite,
      prompt: promptToInject,
      bounds,
    });
    if (mode === "dock") setMangaDocked(true);
    toast.success(
      promptToInject
        ? `正在打开「${targetSite}」双栏宿主并自动注入提示词…`
        : mode === "dock"
          ? `正在停靠打开「${targetSite}」双栏 AI 漫剧宿主…`
          : `正在独立大窗打开「${targetSite}」双栏 AI 漫剧宿主…`
    );
  };

  const openCredentialDialog = () => {
    if (!inShell) {
      toast.info("本机 DPAPI 加密账号管理器需在花花桌面客户端中打开。");
      return;
    }
    postDesktopShellMessage({
      type: "open_manga_credentials",
      action: "open_manga_credentials",
      site: targetSite,
    });
  };

  const toggleChar = (id: string) => {
    setSelectedIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const handleSaveChar = async () => {
    if (!form.name.trim()) {
      toast.warning("请填写角色名称");
      return;
    }
    setSavingChar(true);
    try {
      const res = await api.post<{ character: MangaCharacterCard }>("/api/v1/creation/manga/characters", {
        name: form.name.trim(),
        materialTag: form.materialTag.trim(),
        hair: form.hair.trim(),
        eyes: form.eyes.trim(),
        outfit: form.outfit.trim(),
        weaponOrProp: form.weaponOrProp.trim(),
      });
      toast.success(`角色锚点卡「${res.character?.name || form.name.trim()}」已保存`);
      setForm(EMPTY_FORM);
      setModalOpen(false);
      await loadChars();
      if (res.character?.id) {
        setSelectedIds((prev) => (prev.includes(res.character.id) ? prev : [...prev, res.character.id]));
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingChar(false);
    }
  };

  const handleGenerate = async () => {
    const rawShots = shotsDraft
      .split(/\r?\n/)
      .map((line) => line.trim())
      .filter(Boolean);
    if (!rawShots.length) {
      toast.warning("请先输入至少一行分镜描述");
      return;
    }
    const charIds = selectedIds.length ? selectedIds : chars.map((c) => c.id);
    const res = await gen.run(() =>
      api.post<MangaGenerateResult>("/api/v1/creation/manga/generate", {
        characterIds: charIds,
        rawShots,
        ratio,
        globalArtStyle: globalArtStyle.trim() || undefined,
      })
    );
    if (res) {
      toast.success(`已完成 ${res.shots?.length || 0} 条角色一致性分镜提示词组装（0 积分）`);
    }
  };

  const r = gen.result;
  const allPromptsText = (r?.shots || []).map((sh) => `镜头 #${sh.shotIndex}\n${sh.consistentPrompt}`).join("\n\n");

  return (
    <Page className={s.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="原版双栏 WebView2 AI 漫剧宿主 + 23 文件 Chrome MV3 扩展（含豆包/即梦/可灵无水印下载器与本机 DPAPI 加密账号），支持批量角色一致性发图提示词一键精准注入"
        badge={
          <Badge tone={extStatus?.available ? "success" : "warning"}>
            {extStatus?.available
              ? `MV3 扩展 v${extStatus.version || "2.0.3"} · ${extStatus.fileCount} 文件就绪`
              : "AI 漫剧创作工作台"}
          </Badge>
        }
        actions={
          <>
            <Button variant="primary" icon={<ExternalLink size={14} />} onClick={() => openNativeMangaHost("window")}>
              独立大窗打开双栏漫剧宿主
            </Button>
            {inShell && (
              <Button icon={<Layers size={14} />} onClick={() => openNativeMangaHost("dock")}>
                停靠嵌入双栏工作区
              </Button>
            )}
            <Button icon={<KeyRound size={14} />} onClick={openCredentialDialog}>
              本机加密账号
            </Button>
            <Button icon={<Plus size={14} />} onClick={() => setModalOpen(true)}>
              新建角色卡
            </Button>
          </>
        }
      />

      <div className="hh-col hh-gap-4">
        {/* 双栏 AI 漫剧宿主与 MV3 扩展状态卡片 */}
        <Card variant="accent" padding="default">
          <div className="hh-col hh-gap-3">
            <div className="hh-between hh-row-wrap hh-gap-3">
              <div className="hh-col hh-gap-1" style={{ flex: "1 1 360px", minWidth: 0 }}>
                <div className="hh-row-wrap hh-gap-2">
                  <strong style={{ fontSize: "var(--fs-14)" }}>
                    双栏 WebView2 漫剧宿主 · {extStatus?.name || "AI漫剧助手"}
                  </strong>
                  {extStatus?.hasDoubaoDownloader && <Badge tone="success">豆包无水印原图下载器已内置</Badge>}
                  {extStatus?.hasCanvasAutoPaste && <Badge tone="info">LiblibAI / 画布自动粘贴已内置</Badge>}
                  <Badge tone="accent">DPAPI 本机加密凭据</Badge>
                </div>
                <div className="hh-small hh-muted">
                  左栏直连豆包 / 即梦 / 可灵 / DeepSeek / Kimi / 通义千问 / Gemini / ChatGPT / LiblibAI，右栏常驻原版 Chrome MV3 侧栏扩展，支持提示词精准注入且不覆盖已有草稿。
                </div>
                {extStatus?.rootDir && (
                  <div className="hh-xs hh-subtle hh-mono hh-ellipsis" title={extStatus.rootDir}>
                    扩展目录：{extStatus.rootDir}
                  </div>
                )}
              </div>

              <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
                <Select
                  size="sm"
                  value={targetSite}
                  onChange={(e) => setTargetSite(e.target.value)}
                  options={PLATFORMS.map((p) => ({ value: p, label: `目标平台：${p}` }))}
                  style={{ width: 160 }}
                />
                <Button variant="primary" size="sm" icon={<ExternalLink size={14} />} onClick={() => openNativeMangaHost("window")}>
                  独立打开 {targetSite}
                </Button>
                {inShell && (
                  <Button size="sm" icon={<Layers size={14} />} onClick={() => openNativeMangaHost("dock")}>
                    停靠打开
                  </Button>
                )}
                {inShell && mangaDocked && (
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => {
                      hideEmbeddedOverlays("all");
                      setMangaDocked(false);
                    }}
                  >
                    收起停靠
                  </Button>
                )}
              </div>
            </div>
          </div>
        </Card>

        {inShell && mangaDocked && (
          <div ref={dockStageRef} className={s.nativeDockStage}>
            <strong>双栏 AI 漫剧 WebView2 原生停靠区</strong>
            <span className="hh-xs hh-muted">左侧「{targetSite}」+ 右侧 MV3 扩展侧栏已停靠覆盖此区域。</span>
          </div>
        )}

        {/* 角色固定外貌锚点卡 */}
        <Panel
          title="角色固定外貌锚点卡"
          icon={<Users />}
          subtitle={`共 ${chars.length} 位 · 已勾选 ${selectedIds.length} 位参与注入`}
          actions={
            <div className="hh-row hh-gap-2">
              <Button size="sm" variant="ghost" icon={<RefreshCw size={13} />} onClick={() => void loadChars()}>
                刷新
              </Button>
              {chars.length > 0 && (
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => setSelectedIds(selectedIds.length === chars.length ? [] : chars.map((c) => c.id))}
                >
                  {selectedIds.length === chars.length ? "取消全选" : "全选"}
                </Button>
              )}
            </div>
          }
        >
          {charsLoading && chars.length === 0 ? (
            <LoadingBlock rows={3} />
          ) : charsError ? (
            <ErrorState error={charsError} onRetry={loadChars} />
          ) : chars.length === 0 ? (
            <EmptyState compact title="还没有角色锚点卡" description="点击右上角「新建角色卡」录入固定外貌特征" />
          ) : (
            <div className={s.charGrid}>
              {chars.map((c) => {
                const selected = selectedIds.includes(c.id);
                return (
                  <div
                    key={c.id}
                    className={`${s.charCard} ${selected ? s.charCardSelected : ""}`}
                    onClick={() => toggleChar(c.id)}
                    role="button"
                    tabIndex={0}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" || e.key === " ") {
                        e.preventDefault();
                        toggleChar(c.id);
                      }
                    }}
                  >
                    <div className={s.resultHead}>
                      <span className={s.resultTitle}>{c.name}</span>
                      {selected && (
                        <Badge tone="accent" icon={<Check size={12} />}>
                          参与注入
                        </Badge>
                      )}
                    </div>
                    {c.materialTag && <span className={s.code}>{c.materialTag}</span>}
                    <div className={s.resultMeta}>
                      发型：{c.hair || "—"} · 瞳色：{c.eyes || "—"}
                    </div>
                    <div className={s.resultMeta}>
                      服饰：{c.outfit || "—"}
                      {c.weaponOrProp ? ` · 道具：${c.weaponOrProp}` : ""}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </Panel>

        <Workbench
          input={
            <Panel
              title="原版提示词模板 & 批量发图工作台"
              icon={<Palette />}
              footer={
                <RunBar hint={<Badge tone="success">本地模板组装 · 0 积分</Badge>}>
                  <Button variant="primary" icon={<Sparkles size={14} />} loading={gen.running} onClick={handleGenerate}>
                    生成一致性分镜词
                  </Button>
                </RunBar>
              }
            >
              <div className={s.formCol}>
                <div className={s.chips}>
                  <span className="hh-xs hh-subtle" style={{ alignSelf: "center" }}>
                    原版快捷模板：
                  </span>
                  {PROMPT_TEMPLATES.map((tpl) => (
                    <Tag
                      key={tpl.label}
                      onClick={() => {
                        setGlobalArtStyle(tpl.style);
                        setShotsDraft(tpl.shots);
                        toast.info(`已套用「${tpl.label}」提示词模板`);
                      }}
                    >
                      {tpl.label}
                    </Tag>
                  ))}
                </div>

                <Field label="批量分镜列表（每行一条镜头）" required>
                  <Textarea
                    rows={7}
                    value={shotsDraft}
                    onChange={(e) => setShotsDraft(e.target.value)}
                    placeholder="每行输入一条分镜画面描述…"
                  />
                </Field>

                <div className={s.formRow}>
                  <Field label="画幅比例">
                    <Select
                      value={ratio}
                      onChange={(e) => setRatio(e.target.value)}
                      options={[
                        { value: "9:16", label: "9:16 竖屏漫剧" },
                        { value: "16:9", label: "16:9 横屏电影" },
                        { value: "4:5", label: "4:5 条漫封面" },
                        { value: "1:1", label: "1:1 方形图" },
                      ]}
                    />
                  </Field>
                  <Field label="注入目标 AI 平台">
                    <Select
                      value={targetSite}
                      onChange={(e) => setTargetSite(e.target.value)}
                      options={PLATFORMS.map((p) => ({ value: p, label: p }))}
                    />
                  </Field>
                </div>

                <Field label="全局画风锁定（可选）">
                  <Input
                    value={globalArtStyle}
                    onChange={(e) => setGlobalArtStyle(e.target.value)}
                    placeholder="例如：国风高精度赛璐璐漫剧厚涂，电影级冷暖边缘光"
                  />
                </Field>
              </div>
            </Panel>
          }
          output={
            <GenerationPanel
              title="角色一致性发图提示词"
              icon={<Sparkles />}
              subtitle={r ? `共 ${r.shots?.length || 0} 条 · 支持一键注入「${targetSite}」输入框` : undefined}
              status={gen.status}
              hasResult={Boolean(r?.shots?.length)}
              error={gen.error}
              startedAt={gen.startedAt}
              runningLabel="正在识别角色并组装一致性分镜提示词…"
              emptyTitle="注入后的分镜发图词会显示在这里"
              emptyDescription="点击左侧「生成一致性分镜词」后可一键精准放入豆包/即梦/可灵输入框"
              onRegenerate={handleGenerate}
              actions={
                r && (
                  <>
                    <Button size="sm" variant="primary" icon={<Send size={13} />} onClick={() => openNativeMangaHost("window", allPromptsText)}>
                      一键放入 {targetSite}
                    </Button>
                    <Button size="sm" icon={<Copy size={13} />} onClick={() => void copyWithToast(allPromptsText, "已复制全部提示词")}>
                      复制全部
                    </Button>
                    <Button size="sm" icon={<Download size={13} />} onClick={() => downloadText(allPromptsText, "漫剧一致性分镜词.txt")}>
                      导出 .txt
                    </Button>
                  </>
                )
              }
            >
              {r && (
                <div className={s.resultList}>
                  {r.shots.map((sh) => (
                    <div key={sh.shotIndex} className={s.resultCard}>
                      <div className={s.resultHead}>
                        <span className={s.resultTitle}>镜头 #{sh.shotIndex}</span>
                        {(sh.matchedRoles || []).map((role) => (
                          <Badge key={role} tone="accent">
                            {role}
                          </Badge>
                        ))}
                        <div className={s.resultActions}>
                          <Button
                            size="sm"
                            variant="soft"
                            icon={<Send size={12} />}
                            onClick={() => openNativeMangaHost("window", sh.consistentPrompt)}
                          >
                            放入 {targetSite}
                          </Button>
                          <CopyIconButton text={sh.consistentPrompt} label="复制此镜提示词" />
                        </div>
                      </div>
                      {sh.originalLine && <div className={s.resultMeta}>原句：{sh.originalLine}</div>}
                      <pre className={s.prompt}>{sh.consistentPrompt}</pre>
                    </div>
                  ))}
                </div>
              )}
            </GenerationPanel>
          }
        />
      </div>

      <Dialog
        open={modalOpen}
        onClose={() => setModalOpen(false)}
        title="新建角色外貌锚点卡"
        description="录入角色固定外貌设定，确保全剧生图一致性"
        size="md"
        footer={
          <>
            <Button onClick={() => setModalOpen(false)}>取消</Button>
            <Button variant="primary" loading={savingChar} onClick={handleSaveChar}>
              保存角色卡
            </Button>
          </>
        }
      >
        <FormGrid cols={2}>
          <Field label="角色名" required>
            <Input value={form.name} onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))} placeholder="如：陆小棠" />
          </Field>
          <Field label="资产引用标签">
            <Input value={form.materialTag} onChange={(e) => setForm((f) => ({ ...f, materialTag: e.target.value }))} placeholder="如：@material[char_xt]" />
          </Field>
          <Field label="发型与发色">
            <Input value={form.hair} onChange={(e) => setForm((f) => ({ ...f, hair: e.target.value }))} placeholder="如：双丸子头乌发" />
          </Field>
          <Field label="瞳色与神态">
            <Input value={form.eyes} onChange={(e) => setForm((f) => ({ ...f, eyes: e.target.value }))} placeholder="如：灵动杏眼" />
          </Field>
          <Field label="固定服饰" className="hh-span-2">
            <Input value={form.outfit} onChange={(e) => setForm((f) => ({ ...f, outfit: e.target.value }))} placeholder="如：鹅黄劲装短裙配玄色护腕" />
          </Field>
          <Field label="随身武器 / 道具" className="hh-span-2">
            <Input value={form.weaponOrProp} onChange={(e) => setForm((f) => ({ ...f, weaponOrProp: e.target.value }))} placeholder="如：赤金短匕 / 青玉折扇" />
          </Field>
        </FormGrid>
      </Dialog>
    </Page>
  );
}
