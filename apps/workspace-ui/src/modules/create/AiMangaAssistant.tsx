import { useCallback, useEffect, useState } from "react";
import { Check, Copy, Download, Palette, Plus, RefreshCw, Sparkles, Users } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import {
  Badge,
  Button,
  Checkbox,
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
  Textarea,
  toast,
} from "@/ui";
import {
  Advanced,
  CopyIconButton,
  CreditHint,
  GenerationPanel,
  RunBar,
  Workbench,
  chargeNote,
  copyWithToast,
  downloadText,
  refreshCredits,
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
  chargedPoints?: number;
  billingMode?: string;
  engineNotice?: string;
}

const DEFAULT_SHOTS = `林风站在风雪庙门前按刀凝视远方
沈青衣从飞檐飘然而下落在林风身侧，递过天机卷轴
林风与沈青衣背靠背迎战黑衣追兵`;

const EMPTY_FORM = {
  name: "",
  materialTag: "",
  hair: "",
  eyes: "",
  outfit: "",
  weaponOrProp: "",
};

export default function AiMangaAssistant({ tool }: ToolPageProps) {
  const [chars, setChars] = useState<MangaCharacterCard[]>([]);
  const [charsLoading, setCharsLoading] = useState(true);
  const [charsError, setCharsError] = useState<unknown>(null);
  const [selectedIds, setSelectedIds] = useState<string[]>([]);

  const [shotsDraft, setShotsDraft] = useSessionState<string>("manga:shots", DEFAULT_SHOTS);
  const [ratio, setRatio] = useSessionState<string>("manga:ratio", "9:16");
  const [globalArtStyle, setGlobalArtStyle] = useSessionState<string>("manga:artStyle", "");
  const [byok, setByok] = useSessionState<boolean>("manga:byok", false);

  const [modalOpen, setModalOpen] = useState(false);
  const [form, setForm] = useState(EMPTY_FORM);
  const [savingChar, setSavingChar] = useState(false);

  const gen = useGeneration<MangaGenerateResult>("manga");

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
    loadChars();
  }, [loadChars]);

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
        byok,
      })
    );
    if (res) {
      refreshCredits();
      const note = chargeNote(res);
      toast.success(`已完成 ${res.shots?.length || 0} 条角色一致性分镜注入${note ? ` · ${note}` : ""}`);
    }
  };

  const r = gen.result;
  const allPromptsText = (r?.shots || []).map((sh) => `镜头 #${sh.shotIndex}\n${sh.consistentPrompt}`).join("\n\n");

  return (
    <Page className={s.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="统一维护角色固定外貌锚点卡，批量向分镜提示词自动注入发色、瞳色、服饰与道具特征"
        actions={
          <>
            <Button icon={<RefreshCw />} onClick={loadChars}>
              刷新角色库
            </Button>
            <Button variant="primary" icon={<Plus />} onClick={() => setModalOpen(true)}>
              新建角色卡
            </Button>
          </>
        }
      />

      <div className="hh-col hh-gap-4">
        <Panel
          title="角色固定外貌锚点卡"
          icon={<Users />}
          subtitle={`共 ${chars.length} 位 · 已勾选参与注入 ${selectedIds.length} 位（点击卡片切换启用）`}
          actions={
            chars.length > 0 ? (
              <Button
                size="sm"
                variant="ghost"
                onClick={() =>
                  setSelectedIds(selectedIds.length === chars.length ? [] : chars.map((c) => c.id))
                }
              >
                {selectedIds.length === chars.length ? "取消全选" : "全选角色"}
              </Button>
            ) : undefined
          }
        >
          {charsLoading && chars.length === 0 ? (
            <LoadingBlock rows={3} />
          ) : charsError ? (
            <ErrorState error={charsError} onRetry={loadChars} />
          ) : chars.length === 0 ? (
            <EmptyState
              compact
              title="还没有角色锚点卡"
              description="点击右上角「新建角色卡」录入主角外貌设定"
              action={
                <Button size="sm" variant="primary" icon={<Plus />} onClick={() => setModalOpen(true)}>
                  新建角色卡
                </Button>
              }
            />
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
                        <Badge tone="accent" icon={<Check />}>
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
              title="批量分镜输入"
              icon={<Palette />}
              footer={
                <RunBar hint={<CreditHint scene={tool.creditScene || "manga_gen"} />}>
                  <Button variant="primary" icon={<Sparkles />} loading={gen.running} onClick={handleGenerate}>
                    一键注入角色锚点
                  </Button>
                </RunBar>
              }
            >
              <div className={s.formCol}>
                <Field label="原始分镜列表" required hint="每行一条分镜，系统将按角色名自动匹配对应外貌锚点">
                  <Textarea
                    rows={7}
                    value={shotsDraft}
                    onChange={(e) => setShotsDraft(e.target.value)}
                    placeholder="每行输入一条分镜画面描述…"
                  />
                </Field>

                <Field label="目标画幅比例">
                  <Select
                    value={ratio}
                    onChange={(e) => setRatio(e.target.value)}
                    options={[
                      { value: "9:16", label: "9:16 竖屏漫剧" },
                      { value: "16:9", label: "16:9 横屏电影" },
                      { value: "4:5", label: "4:5 社媒条漫" },
                      { value: "1:1", label: "1:1 方形图" },
                    ]}
                  />
                </Field>

                <Advanced>
                  <Field label="全局画风补充（可选）">
                    <Input
                      value={globalArtStyle}
                      onChange={(e) => setGlobalArtStyle(e.target.value)}
                      placeholder="例如：国风厚涂赛璐璐，电影级冷暖光影"
                    />
                  </Field>
                  <Checkbox label="本机自备凭据（BYOK 零扣分）" checked={byok} onChange={setByok} />
                </Advanced>
              </div>
            </Panel>
          }
          output={
            <GenerationPanel
              title="角色一致性分镜提示词"
              icon={<Sparkles />}
              subtitle={
                r
                  ? `共 ${r.shots?.length || 0} 条${chargeNote(r) ? ` · ${chargeNote(r)}` : ""}`
                  : undefined
              }
              status={gen.status}
              hasResult={Boolean(r?.shots?.length)}
              error={gen.error}
              startedAt={gen.startedAt}
              runningLabel="正在识别镜头角色并注入固定外貌描述…"
              emptyTitle="注入后的分镜词会显示在这里"
              emptyDescription="在左侧按行输入镜头，点击「一键注入角色锚点」"
              onRegenerate={handleGenerate}
              actions={
                r && (
                  <>
                    <Button size="sm" icon={<Copy />} onClick={() => copyWithToast(allPromptsText, "已复制全部分镜词")}>
                      复制全部
                    </Button>
                    <Button
                      size="sm"
                      icon={<Download />}
                      onClick={() => downloadText(allPromptsText, "漫剧一致性分镜词.txt")}
                    >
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
        description="录入角色的固定发色、瞳色、服饰与随身道具，确保全剧画面形象高度一致"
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
            <Input
              value={form.name}
              onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))}
              placeholder="如：陆小棠"
            />
          </Field>
          <Field label="资产引用标签">
            <Input
              value={form.materialTag}
              onChange={(e) => setForm((f) => ({ ...f, materialTag: e.target.value }))}
              placeholder="如：@material[char_xt]"
            />
          </Field>
          <Field label="发型与发色">
            <Input
              value={form.hair}
              onChange={(e) => setForm((f) => ({ ...f, hair: e.target.value }))}
              placeholder="如：双丸子头乌发"
            />
          </Field>
          <Field label="瞳色与神态">
            <Input
              value={form.eyes}
              onChange={(e) => setForm((f) => ({ ...f, eyes: e.target.value }))}
              placeholder="如：灵动杏眼"
            />
          </Field>
          <Field label="固定服饰" className="hh-span-2">
            <Input
              value={form.outfit}
              onChange={(e) => setForm((f) => ({ ...f, outfit: e.target.value }))}
              placeholder="如：鹅黄劲装短裙配玄色护腕"
            />
          </Field>
          <Field label="随身武器 / 道具" className="hh-span-2">
            <Input
              value={form.weaponOrProp}
              onChange={(e) => setForm((f) => ({ ...f, weaponOrProp: e.target.value }))}
              placeholder="如：赤金短匕 / 青玉折扇"
            />
          </Field>
        </FormGrid>
      </Dialog>
    </Page>
  );
}
