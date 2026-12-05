import { useCallback, useEffect, useState } from "react";
import {
  Check,
  Eye,
  EyeOff,
  Focus,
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
import { isInDesktopShell } from "@/core/desktop";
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
  author: string;
  license: string;
  frames: number;
  avatar?: string;
  bundled?: boolean;
}

interface PetsCatalogRes {
  characters?: PetCharacter[];
  totalCount?: number;
  state?: PetConfig;
}

const ACTION_ICONS: Record<PetAction, React.ReactNode> = {
  idle: <Wind size={14} />,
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
  const debouncedQuery = useDebounced(query, 280);
  const [busyKey, setBusyKey] = useState<string>("");
  const [draftSize, setDraftSize] = useState<number | null>(null);

  const { data, error, loading, reload } = useAsync<PetsCatalogRes>(
    () => api<PetsCatalogRes>(`/api/v1/ecosystem/pets${qs({ q: debouncedQuery.trim(), limit: 60 })}`),
    [debouncedQuery]
  );

  // 首次或接口返回状态时同步到全局桌宠 store（避免覆盖原生同步）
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
  const totalCount = data?.totalCount ?? characters.length;
  const currentSize = draftSize ?? Math.max(PET_SIZE_MIN, Math.min(PET_SIZE_MAX, Number(cfg.sizePx || PET_SIZE_DEFAULT)));
  const previewPx = Math.round(112 + ((currentSize - PET_SIZE_MIN) / (PET_SIZE_MAX - PET_SIZE_MIN)) * 60);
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

  const handlePreviewInteract = () => {
    const nextAction: PetAction = cfg.action === "jump" ? "wave" : "jump";
    applyPatch({ action: nextAction }, `act-${nextAction}`, nextAction === "jump" ? "花花开心地跳了一下" : "花花向你元气招手");
  };

  return (
    <Page>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="选择金渐层花花、鲸鱼娘等开源桌面伴侣，自由调节尺寸、动作与置顶方式"
        badge={
          <Badge tone={cfg.enabled ? "success" : "neutral"} dot>
            {cfg.enabled ? "陪伴中" : "已隐藏"}
          </Badge>
        }
        actions={
          <>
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
        title="伴侣控制台"
        subtitle={`当前角色：${cfg.characterName || PET_DEFAULT_NAME} · ${petActionLabel(cfg.action)}`}
        icon={<Sparkles size={15} />}
        actions={
          <Badge tone={inShell ? "accent" : "info"} icon={<Monitor size={12} />}>
            {inShell ? "桌面透明置顶窗口" : "网页悬浮伴侣"}
          </Badge>
        }
      >
        <div className={s.heroGrid}>
          {/* 左侧实时预览舞台 */}
          <div
            className={s.stage}
            role="button"
            tabIndex={0}
            title="点击与当前桌宠互动"
            onClick={handlePreviewInteract}
            onKeyDown={(e) => {
              if (e.key === "Enter" || e.key === " ") {
                e.preventDefault();
                handlePreviewInteract();
              }
            }}
          >
            <PetAvatar characterId={cfg.characterId} action={cfg.action} size={previewPx} />
            <div className={s.stageMeta}>
              <div className={s.stageName}>{cfg.characterName || PET_DEFAULT_NAME}</div>
              <div className="hh-row hh-gap-1">
                <Badge tone="accent">{petActionLabel(cfg.action)}</Badge>
                <Badge>{currentSize} px</Badge>
              </div>
              <div className={s.stageHint}>点击形象即可触发挥手或跳跃互动</div>
            </div>
          </div>

          {/* 右侧控制项 */}
          <div className={s.controls}>
            <Field label="互动动作" hint="修改后会立即同步至桌面透明窗口与网页悬浮桌宠">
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
                    <span>窗口始终置顶（TopMost）</span>
                  </span>
                }
                onChange={(v) => applyPatch({ topMost: v }, "topMost", v ? "已开启桌面置顶" : "已取消桌面置顶")}
              />
              <span className="hh-small hh-subtle">
                {inShell
                  ? "桌面壳下支持原生透明抗锯齿拖拽与右键快捷菜单"
                  : "网页模式下支持按住拖拽、双击跳跃与右键快捷菜单"}
              </span>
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
                onClick={() => applyPatch({ enabled: true }, "toggle", "已召唤桌面宠物")}
              >
                立即召唤
              </Button>
            }
          >
            点击「立即召唤」或在下方选择任意角色，即可在屏幕角落呼出陪伴桌宠。
          </Alert>
        )}
      </Panel>

      <Panel
        title="桌宠角色库"
        subtitle={`共收录 ${totalCount} 项开源桌宠角色 · 展示来源、作者与开源许可证`}
        actions={
          <SearchInput
            value={query}
            onChange={setQuery}
            placeholder="搜索花花小猫 / 鲸鱼娘 / 柯基 / DSH…"
            size="sm"
            style={{ width: 240 }}
          />
        }
      >
        {loading && !data ? (
          <LoadingBlock rows={5} label="加载桌宠角色库" />
        ) : error ? (
          <ErrorState error={error} onRetry={() => reload()} />
        ) : characters.length === 0 ? (
          <EmptyState
            cat
            title="没有找到匹配的桌宠角色"
            description="试试清空关键词，或搜索「花花」「鲸鱼娘」「柯基」"
            action={
              query ? (
                <Button size="sm" onClick={() => setQuery("")}>
                  查看全部角色
                </Button>
              ) : undefined
            }
          />
        ) : (
          <div className={s.catalogGrid}>
            {characters.map((p) => {
              const isCurrent = p.id === cfg.characterId;
              const switching = busyKey === `char-${p.id}`;
              return (
                <div key={p.id} className={clsx(s.charCard, isCurrent && s.charCardActive)}>
                  <div className={s.charTop}>
                    <div className={s.charThumb}>
                      <PetAvatar characterId={p.id} action={isCurrent ? cfg.action : "idle"} size={48} animated={isCurrent} />
                    </div>
                    <div className={s.charInfo}>
                      <div className={s.charName} title={p.name}>
                        {p.name}
                      </div>
                      <div className={s.charBadges}>
                        <Badge tone="neutral">{p.license || "MIT"}</Badge>
                        {p.bundled && <Badge tone="accent">内置</Badge>}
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
                      {isCurrent && cfg.enabled ? "当前陪伴中" : isCurrent ? "召唤此桌宠" : "切换为此桌宠"}
                    </Button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </Panel>
    </Page>
  );
}
