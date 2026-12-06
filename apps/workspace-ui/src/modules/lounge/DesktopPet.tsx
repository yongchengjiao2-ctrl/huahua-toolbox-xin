import { useCallback, useEffect, useState } from "react";
import {
  Check,
  Eye,
  EyeOff,
  Focus,
  FolderOpen,
  Footprints,
  Hand,
  Monitor,
  Pin,
  RefreshCw,
  RotateCcw,
  Sparkles,
  Wind,
  Zap,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg, qs } from "@/core/api";
import { isInDesktopShell, openInExplorer, pickFolder } from "@/core/desktop";
import { clsx } from "@/core/format";
import { useAsync, useDebounced } from "@/core/hooks";
import {
  PET_ACTIONS,
  PET_DEFAULT_CHARACTER,
  PET_DEFAULT_NAME,
  PET_SIZE_DEFAULT,
  PET_SIZE_MAX,
  PET_SIZE_MIN,
  PetAvatar,
  petActionLabel,
  usePetStore,
  type PetAction,
  type PetConfig,
  type PetPatch,
} from "@/features/pet";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  ErrorState,
  Field,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  SearchInput,
  Switch,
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

export default function DesktopPet({ tool }: ToolPageProps) {
  const storeConfig = usePetStore((st) => st.config);
  const applyStore = usePetStore((st) => st.apply);
  const updateStore = usePetStore((st) => st.update);

  const [query, setQuery] = useState("");
  const debouncedQuery = useDebounced(query, 240);
  const [category, setCategory] = useState("");
  const [localOnly, setLocalOnly] = useState(false);
  const [pageLimit, setPageLimit] = useState(60);
  const [busyKey, setBusyKey] = useState<string>("");
  const [draftSize, setDraftSize] = useState<number | null>(null);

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
      // 兼容尚未挂接 Wave2 路由时的老接口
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
      enabled: false,
      characterId: PET_DEFAULT_CHARACTER,
      characterName: PET_DEFAULT_NAME,
      action: "idle",
      sizePx: PET_SIZE_DEFAULT,
      topMost: true,
    };

  const characters = data?.characters || [];
  const categories = data?.categories || [];
  const catalogCount = data?.catalogCount || data?.totalCount || characters.length;
  const matchedCount = data?.matchedCount ?? characters.length;
  const currentCharMeta = characters.find((c) => c.id === cfg.characterId);
  const currentSize = draftSize ?? Math.max(PET_SIZE_MIN, Math.min(PET_SIZE_MAX, Number(cfg.sizePx || PET_SIZE_DEFAULT)));
  const previewPx = Math.round(124 + ((currentSize - PET_SIZE_MIN) / (PET_SIZE_MAX - PET_SIZE_MIN)) * 64);
  const inShell = isInDesktopShell();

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
      toast.success(`已挂载真精灵图集库（共 ${res.catalogCount || 469} 只角色）`);
      reload();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyKey("");
    }
  };

  const handlePreviewInteract = () => {
    const nextAction: PetAction = cfg.action === "jump" ? "wave" : "jump";
    applyPatch({ action: nextAction }, `act-${nextAction}`, nextAction === "jump" ? "桌宠开心地跳了一下" : "桌宠向你元气招手");
  };

  return (
    <Page>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="真实 RGBA 透明精灵图集引擎（469 只开源桌宠 + Win32 UpdateLayeredWindow 无抢焦透明置顶 + 内置金渐层花花回退）"
        badge={
          <div className="hh-row hh-gap-1">
            <Badge tone={cfg.enabled ? "success" : "neutral"} dot>
              {cfg.enabled ? "陪伴中" : "已隐藏"}
            </Badge>
            <Badge tone={data?.detected ? "accent" : "info"}>
              {data?.detected ? `真图集已就绪 · ${catalogCount} 只` : `收录 ${catalogCount} 只`}
            </Badge>
          </div>
        }
        actions={
          <>
            {inShell && (
              <Button icon={<FolderOpen />} loading={busyKey === "mount"} onClick={handleMountPetLibrary}>
                挂载精灵目录
              </Button>
            )}
            <Button icon={<RefreshCw />} onClick={() => reload()} disabled={loading}>
              刷新角色库
            </Button>
            <Button
              variant={cfg.enabled ? "danger" : "primary"}
              icon={cfg.enabled ? <EyeOff /> : <Eye />}
              loading={busyKey === "toggle"}
              onClick={() =>
                applyPatch(
                  { enabled: !cfg.enabled },
                  "toggle",
                  cfg.enabled ? "已隐藏桌面宠物" : `已召唤「${cfg.characterName || PET_DEFAULT_NAME}」`
                )
              }
            >
              {cfg.enabled ? "隐藏桌面宠物" : "召唤桌面宠物"}
            </Button>
          </>
        }
      />

      <Panel
        title="真实 RGBA 精灵伴侣控制台"
        subtitle={`当前角色：${cfg.characterName || PET_DEFAULT_NAME} · ${petActionLabel(cfg.action)}`}
        icon={<Sparkles size={15} />}
        actions={
          <div className="hh-row-wrap hh-gap-2">
            {data?.petLibraryDir && inShell && (
              <Button size="sm" variant="ghost" icon={<FolderOpen size={13} />} onClick={() => openInExplorer(data.petLibraryDir!, false)}>
                定位 pet-library
              </Button>
            )}
            <Badge tone={inShell ? "accent" : "info"} icon={<Monitor size={12} />}>
              {inShell ? "UpdateLayeredWindow 透明置顶（不抢焦点）" : "网页透明精灵伴侣"}
            </Badge>
          </div>
        }
      >
        <div className={s.heroGrid}>
          {/* 左侧实时 RGBA 精灵预览舞台 */}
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
            />
            <div className={s.stageMeta}>
              <div className={s.stageName}>{cfg.characterName || PET_DEFAULT_NAME}</div>
              <div className="hh-row hh-gap-1">
                <Badge tone="accent">{petActionLabel(cfg.action)}</Badge>
                <Badge>{currentSize} px</Badge>
              </div>
              <div className={s.stageHint}>点击形象即可触发精灵互动动画</div>
            </div>
          </div>

          {/* 右侧控制项 */}
          <div className={s.controls}>
            <Field label="精灵互动动作" hint="修改后立即同步至桌面原生透明精灵层（支持走路巡逻、挥手、跳跃、专注）">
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

            <Field
              label="自由缩放尺寸"
              hint={`可调范围 ${PET_SIZE_MIN}px ~ ${PET_SIZE_MAX}px，默认 ${PET_SIZE_DEFAULT}px`}
            >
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
                  <Button
                    size="sm"
                    icon={<RotateCcw />}
                    loading={busyKey === "size"}
                    onClick={() => commitSize(PET_SIZE_DEFAULT)}
                  >
                    重置 205px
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
                    <span>窗口始终置顶（TopMost · ShowWithoutActivation）</span>
                  </span>
                }
                onChange={(v) => applyPatch({ topMost: v }, "topMost", v ? "已开启桌面置顶" : "已取消桌面置顶")}
              />
              {data?.petLibraryDir && (
                <span className="hh-xs hh-subtle hh-mono hh-ellipsis" title={data.petLibraryDir}>
                  精灵库路径：{data.petLibraryDir}
                </span>
              )}
            </div>
          </div>
        </div>

        {!cfg.enabled && (
          <Alert
            tone="accent"
            style={{ marginTop: 14 }}
            title="当前桌宠处于隐藏状态"
            actions={
              <Button
                size="sm"
                variant="soft"
                onClick={() => applyPatch({ enabled: true }, "toggle", "已召唤真实精灵桌宠")}
              >
                立即召唤
              </Button>
            }
          >
            点击「立即召唤」或在下方 469 只精灵图集中选择任意角色，即可在屏幕角落呼出透明无抢焦桌宠。
          </Alert>
        )}
      </Panel>

      <Panel
        title="469 只真实桌宠精灵图集库"
        subtitle={`共收录 ${catalogCount} 只角色（本地图集已就绪 ${data?.localReadyCount || 0} 只）· 支持按来源分类、搜索与一键切换`}
        actions={
          <div className="hh-row-wrap hh-gap-2">
            <Button
              size="sm"
              variant={localOnly ? "soft" : "ghost"}
              onClick={() => setLocalOnly((v) => !v)}
            >
              {localOnly ? "仅看本地已就绪 ✓" : "仅看本地已就绪"}
            </Button>
            <SearchInput
              value={query}
              onChange={(val) => {
                setQuery(val);
                setPageLimit(60);
              }}
              placeholder="搜索花花 / Corgi / Otter / DSH / 作者…"
              size="sm"
              style={{ width: 240 }}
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
          <LoadingBlock rows={5} label="扫描本机 469 只精灵图集索引…" />
        ) : error ? (
          <ErrorState error={error} onRetry={() => reload()} />
        ) : characters.length === 0 ? (
          <EmptyState
            cat
            title="没有找到匹配的桌宠精灵"
            description="试试清空筛选条件，或搜索「花花」「Corgi」「Otter」「DSH」"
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
                return (
                  <div key={p.id} className={clsx(s.charCard, isCurrent && s.charCardActive)}>
                    <div className={s.charTop}>
                      <div className={s.charThumb}>
                        <PetAvatar
                          characterId={p.id}
                          action={isCurrent ? cfg.action : "idle"}
                          size={48}
                          animated={isCurrent && Boolean(p.localReady)}
                          previewUrl={p.previewUrl}
                          spriteUrl={p.spriteUrl}
                          frames={p.frames}
                          columns={p.columns}
                          kind={p.kind}
                          localReady={p.localReady}
                        />
                      </div>
                      <div className={s.charInfo}>
                        <div className={s.charName} title={p.name}>
                          {p.name}
                        </div>
                        <div className={s.charBadges}>
                          <Badge tone="neutral">{p.license || "MIT"}</Badge>
                          {p.localReady ? (
                            <Badge tone="success">本地图集</Badge>
                          ) : p.bundled ? (
                            <Badge tone="accent">内置</Badge>
                          ) : (
                            <Badge tone="neutral">云端扩展</Badge>
                          )}
                          <Badge tone="info">{p.frames || 48} 帧</Badge>
                        </div>
                      </div>
                    </div>

                    <div className={s.charMeta}>
                      来源：{p.source || "Huahua Studio"} · 作者：{p.author || "开源社区"}
                    </div>

                    <div className={s.charFoot}>
                      <Button
                        size="sm"
                        block
                        variant={isCurrent ? "soft" : "secondary"}
                        icon={isCurrent ? <Check /> : <Sparkles />}
                        loading={switching}
                        onClick={() =>
                          applyPatch(
                            { enabled: true, characterId: p.id },
                            `char-${p.id}`,
                            isCurrent && cfg.enabled ? `正在由「${p.name}」陪伴` : `已切换为「${p.name}」`
                          )
                        }
                      >
                        {isCurrent && cfg.enabled ? "当前陪伴中" : isCurrent ? "召唤此精灵" : "一键切换"}
                      </Button>
                    </div>
                  </div>
                );
              })}
            </div>

            {characters.length < matchedCount && (
              <div style={{ display: "flex", justifyContent: "center", marginTop: 14 }}>
                <Button
                  size="sm"
                  onClick={() => setPageLimit((n) => Math.min(500, n + 100))}
                  disabled={loading}
                >
                  加载更多精灵（已显示 {characters.length} / {matchedCount}）
                </Button>
              </div>
            )}
          </>
        )}
      </Panel>
    </Page>
  );
}
