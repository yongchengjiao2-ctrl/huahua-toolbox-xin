import { useEffect, useMemo, useState } from "react";
import {
  CheckCircle2,
  Cloud,
  Coins,
  Cpu,
  CreditCard,
  Download,
  Keyboard,
  Layers,
  Monitor,
  Palette,
  PlugZap,
  Plus,
  RefreshCw,
  RotateCcw,
  Save,
  Server,
  Sliders,
  Sparkles,
  Trash2,
  Upload,
  UserRound,
  Users,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { useConn } from "@/core/conn";
import { fmtPoints } from "@/core/format";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import {
  Alert,
  Badge,
  Button,
  Dialog,
  Divider,
  Field,
  FormGrid,
  Input,
  PasswordInput,
  Segmented,
  Select,
  Switch,
  toast,
  useFilePicker,
} from "@/ui";
import {
  createAndPayOrder,
  fen,
  FIVE_CHANNELS,
  isProviderReady,
  SANDBOX_CHANNEL,
  type MembershipState,
} from "@/features/account/commerce";
import {
  BILLING_MODE_META,
  useCanvasSettings,
  type BillingMode,
  type CanvasNodesMatrix,
  type CanvasStudioTheme,
  type CanvasSurfacePattern,
  type CanvasWireStyle,
  type ModelPricingRule,
  type NodeDisplayPolicy,
  type PricingConfig,
} from "./pricingEngine";
import { ASPECT_RATIOS, NODE_KIND_META, NODE_KINDS, type CanvasSettingsTab, type YingceMeta } from "./types";
import s from "./canvas.module.css";

interface CanvasSettingsModalProps {
  open: boolean;
  initialTab?: CanvasSettingsTab;
  onClose: () => void;
  pricingConfig: PricingConfig | null;
  nodesMatrix: CanvasNodesMatrix | null;
  yingceMeta: YingceMeta;
  isServerAdmin: boolean;
  mediaInfoVisible: boolean;
  onToggleMediaInfo: (v: boolean) => void;
  onExportJson: () => void;
  onImportJson: (file: File) => void;
  onOpenSnapshots: () => void;
  onOpenDeployDoc: () => void;
  onRefreshBootstrap: () => Promise<any>;
}

const TAB_ITEMS: Array<{ value: CanvasSettingsTab; label: string }> = [
  { value: "canvas", label: "画布与交互" },
  { value: "defaults", label: "默认模型与规格" },
  { value: "account", label: "一体化账户与充值" },
  { value: "pricing", label: "API节点与积分规则" },
  { value: "shortcuts", label: "工程与快捷键" },
];

export function CanvasSettingsModal({
  open,
  initialTab = "canvas",
  onClose,
  pricingConfig,
  nodesMatrix,
  yingceMeta,
  isServerAdmin,
  mediaInfoVisible,
  onToggleMediaInfo,
  onExportJson,
  onImportJson,
  onOpenSnapshots,
  onOpenDeployDoc,
  onRefreshBootstrap,
}: CanvasSettingsModalProps) {
  const [tab, setTab] = useState<CanvasSettingsTab>(initialTab);
  useEffect(() => {
    if (open && initialTab) setTab(initialTab);
  }, [open, initialTab]);

  const settings = useCanvasSettings();
  const conn = useConn();
  const membership = useSession((st) => st.membership) as MembershipState | null;

  const [pickImportFile, importInputEl] = useFilePicker(
    (files) => {
      if (files[0]) onImportJson(files[0]);
    },
    { accept: ".json,application/json" }
  );

  // ==================== Account & Billing Preference ====================
  const [switchingPref, setSwitchingPref] = useState(false);
  const [buyingProductId, setBuyingProductId] = useState("");
  const [redeemCode, setRedeemCode] = useState("");
  const [redeeming, setRedeeming] = useState(false);

  const scale = membership?.scale || 1000000;
  const userWallet = membership?.user;
  const personalPoints = fmtPoints(
    (userWallet?.subAvailableMicros || 0) + (userWallet?.topupAvailableMicros || 0),
    scale
  );
  const activeTeam = (membership as any)?.activeTeam || null;
  const billingPref = userWallet?.billingPreference || "team_first";

  const handleSwitchBillingPref = async (pref: string) => {
    setSwitchingPref(true);
    try {
      await api.post("/api/v1/teams/billing-preference", {
        activeTeamId: activeTeam?.id || "",
        billingPreference: pref,
      });
      await Promise.all([useSession.getState().refreshMembership(), onRefreshBootstrap()]);
      toast.success("已同步切换一体化扣费账户优先级");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSwitchingPref(false);
    }
  };

  const readyProvider = FIVE_CHANNELS.find(ch => isProviderReady(membership?.providers?.find(p => p.id === ch.id)));
  const chosenProvider = readyProvider?.id || (membership?.sandboxEnabled ? SANDBOX_CHANNEL.id : "");
  const handleQuickTopup = async (productId: string) => {
    if (!chosenProvider) return;
    setBuyingProductId(productId);
    try {
      await createAndPayOrder(productId, chosenProvider);
      await Promise.all([useSession.getState().refreshMembership(), onRefreshBootstrap()]);
    } catch (e) {
      toast.error("创建充值订单失败：" + errMsg(e));
    } finally {
      setBuyingProductId("");
    }
  };

  const handleRedeemCard = async () => {
    if (!redeemCode.trim()) {
      toast.warning("请输入积分或会员激活卡密");
      return;
    }
    setRedeeming(true);
    try {
      await api.post("/api/v1/membership/redeem", { code: redeemCode.trim() });
      setRedeemCode("");
      toast.success("卡密兑换到账！画布与工具箱统一积分余额已更新");
      await Promise.all([useSession.getState().refreshMembership(), onRefreshBootstrap()]);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setRedeeming(false);
    }
  };

  // ==================== Admin Pricing & API Channels Editor ====================
  const [draftBillingMode, setDraftBillingMode] = useState<BillingMode>(
    pricingConfig?.billingMode || "sandbox_free_prod_paid"
  );
  const [draftDisplayPolicy, setDraftDisplayPolicy] = useState<NodeDisplayPolicy>(
    pricingConfig?.nodeDisplayPolicy || "show_all_with_badge"
  );
  const [draftEnabledKinds, setDraftEnabledKinds] = useState<Record<string, boolean>>(
    pricingConfig?.enabledNodeKinds || {}
  );
  const [draftFlatRates, setDraftFlatRates] = useState(
    pricingConfig?.flatRates || { textPoints: 2, imagePoints: 6, videoPoints: 15, audioPoints: 5 }
  );
  const [draftRules, setDraftRules] = useState<ModelPricingRule[]>(pricingConfig?.modelRules || []);
  const [ruleCapFilter, setRuleCapFilter] = useState<string>("all");
  const [savingPricing, setSavingPricing] = useState(false);

  // Quick add API channel state (for admin)
  const [newChName, setNewChName] = useState("");
  const [newChProvider, setNewChProvider] = useState("");
  const [newChBaseUrl, setNewChBaseUrl] = useState("");
  const [newChApiKey, setNewChApiKey] = useState("");
  const [newChModels, setNewChModels] = useState("");
  const [newChRate, setNewChRate] = useState("1.0");
  const [savingCh, setSavingCh] = useState(false);
  const [probingChId, setProbingChId] = useState("");

  // New custom pricing rule form
  const [newRuleModelId, setNewRuleModelId] = useState("");
  const [newRuleLabel, setNewRuleLabel] = useState("");
  const [newRuleCap, setNewRuleCap] = useState<"video" | "image" | "text" | "audio">("video");
  const [newRuleBasePts, setNewRuleBasePts] = useState("15");

  useEffect(() => {
    if (!pricingConfig) return;
    setDraftBillingMode(pricingConfig.billingMode);
    setDraftDisplayPolicy(pricingConfig.nodeDisplayPolicy);
    setDraftEnabledKinds(pricingConfig.enabledNodeKinds || {});
    setDraftFlatRates(pricingConfig.flatRates || { textPoints: 2, imagePoints: 6, videoPoints: 15, audioPoints: 5 });
    setDraftRules(pricingConfig.modelRules || []);
  }, [pricingConfig]);

  useEffect(() => {
    if (!newChProvider && yingceMeta.providers.length > 0) {
      setNewChProvider(yingceMeta.providers[0]?.provider?.id || "openai-chat-completions");
    }
  }, [newChProvider, yingceMeta.providers]);

  const updateRuleField = (modelId: string, updater: (r: ModelPricingRule) => ModelPricingRule) => {
    setDraftRules((prev) => prev.map((r) => (r.modelId === modelId ? updater({ ...r }) : r)));
  };

  const handleAddCustomRule = () => {
    const mid = newRuleModelId.trim();
    if (!mid) {
      toast.warning("请填写模型标识（例如 sora-2 或 midjourney-v6.1）");
      return;
    }
    if (draftRules.some((r) => r.modelId.toLowerCase() === mid.toLowerCase())) {
      toast.warning("该模型已在计费规则列表中，请直接在下方表格修改");
      return;
    }
    const base = Math.max(0, Number(newRuleBasePts) || 6);
    const added: ModelPricingRule = {
      modelId: mid,
      label: newRuleLabel.trim() || mid,
      capability: newRuleCap,
      enabled: true,
      basePoints: base,
      baseDurationSec: newRuleCap === "video" ? 5 : undefined,
      unitLabel:
        newRuleCap === "video"
          ? "5秒 / 720P"
          : newRuleCap === "image"
            ? "张 / 1K"
            : newRuleCap === "audio"
              ? "120字基准"
              : "次",
      resMultipliers:
        newRuleCap === "video"
          ? { "720p": 1.0, "1080p": 1.6, "2k": 2.2 }
          : newRuleCap === "image"
            ? { "1k": 1.0, "2k": 1.5, "4k": 2.5 }
            : undefined,
      modeSurcharges:
        newRuleCap === "video"
          ? { t2v: 0, i2v_first: 2, flf_control: 4, multi_ref: 5 }
          : newRuleCap === "image"
            ? { txt2img: 0, ref2img: 2, character_sheet: 2 }
            : { standard: 0, storyboard_split: 2 },
      audioSyncPoints: newRuleCap === "video" ? 5 : 0,
      description: "自定义新增模型积分计费规则",
    };
    setDraftRules((prev) => [added, ...prev]);
    setNewRuleModelId("");
    setNewRuleLabel("");
    toast.success(`已添加「${added.label}」计费规则，点击底部「保存全部计费规则」即可生效`);
  };

  const handleSavePricingConfig = async (resetDefaults = false) => {
    setSavingPricing(true);
    try {
      await api("/api/v1/yingce/pricing", {
        method: "PUT",
        body: resetDefaults
          ? { resetDefaults: true }
          : {
              billingMode: draftBillingMode,
              nodeDisplayPolicy: draftDisplayPolicy,
              enabledNodeKinds: draftEnabledKinds,
              flatRates: draftFlatRates,
              modelRules: draftRules,
            },
      });
      await onRefreshBootstrap();
      toast.success(resetDefaults ? "已恢复默认画布积分计费规则" : "画布计费模式、节点显示策略与积分规则已保存生效！");
    } catch (e) {
      toast.error("保存计费配置失败：" + errMsg(e));
    } finally {
      setSavingPricing(false);
    }
  };

  const handleSaveNewChannel = async () => {
    if (!newChProvider || !newChBaseUrl.trim() || !newChApiKey.trim()) {
      toast.warning("请选择协议插件并填写上游 API 地址与 API Key");
      return;
    }
    setSavingCh(true);
    try {
      const modelsArr = newChModels
        .split(/[,;\n，]+/)
        .map((x) => x.trim())
        .filter(Boolean);
      await api.post("/api/v1/yingce/channels", {
        scope: "system",
        providerId: newChProvider,
        name: newChName.trim(),
        baseUrl: newChBaseUrl.trim(),
        defaultModel: modelsArr[0] || "",
        models: modelsArr,
        rateMultiplier: Math.max(0.1, Number(newChRate) || 1.0),
        executionMode: "upstream",
        enabled: true,
        credentials: { apiKey: newChApiKey.trim() },
      });
      setNewChName("");
      setNewChApiKey("");
      setNewChModels("");
      await onRefreshBootstrap();
      toast.success("已接入官方 API 渠道，对应画布节点已实时点亮在线！");
    } catch (e) {
      toast.error("保存 API 渠道失败：" + errMsg(e));
    } finally {
      setSavingCh(false);
    }
  };

  const handleToggleChannel = async (channelId: string, enabled: boolean) => {
    setProbingChId(channelId);
    try {
      await api.post("/api/v1/yingce/channels/toggle", { channelId, enabled });
      await onRefreshBootstrap();
      toast.success(enabled ? "API 节点已启用上线，画布节点状态已刷新" : "API 节点已切为离线，对应节点已回退连接前状态");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setProbingChId("");
    }
  };

  const handleProbeChannel = async (channelId: string) => {
    setProbingChId(channelId);
    try {
      const res: any = await api.post("/api/v1/yingce/channels/probe", { channelId });
      await onRefreshBootstrap();
      if (res?.connected) {
        const cnt = res?.discoveredModels?.length || 0;
        toast.success(`API 连通正常 (${res.latencyMs || 0}ms)${cnt > 0 ? `，自动同步 ${cnt} 个可用模型到画布节点` : ""}`);
      } else {
        toast.warning(res?.diagnostic?.actionableHint || "API 探测未通过");
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setProbingChId("");
    }
  };

  const handleDeleteChannel = async (channelId: string) => {
    setProbingChId(channelId);
    try {
      await api.post("/api/v1/yingce/channels/delete", { channelId });
      await onRefreshBootstrap();
      toast.success("已移除该 API 渠道");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setProbingChId("");
    }
  };

  const modelOptionsByCap = useMemo(() => {
    const all = nodesMatrix?.models || [];
    const byCap = (cap: string) => {
      const list = all.filter((m) => m.capability === cap);
      return list.length > 0
        ? list.map((m) => ({
            value: m.modelId,
            label: `${m.apiConnected ? "🟢 " : "⚪ "}${m.label} (${m.basePoints}分/${m.unitLabel || "次"})`,
          }))
        : [{ value: settings.preferredModels[cap as keyof typeof settings.preferredModels], label: "默认推荐模型" }];
    };
    return {
      text: byCap("text"),
      image: byCap("image"),
      video: byCap("video"),
      audio: byCap("audio"),
    };
  }, [nodesMatrix?.models, settings.preferredModels]);

  const filteredRules = useMemo(
    () => draftRules.filter((r) => ruleCapFilter === "all" || r.capability === ruleCapFilter),
    [draftRules, ruleCapFilter]
  );

  const products = useMemo(
    () => ((membership?.products || []) as any[]).filter((p) => p.enabled !== false).slice(0, 6),
    [membership?.products]
  );

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="⚙ 花花画布 · 内置设置与算力计费中心"
      description="独立画布软件专属全局偏好、默认创作规格、工具箱一体化钱包及后台 API 节点/积分计费规则"
      size="xl"
      footer={
        <div className="hh-row hh-between" style={{ width: "100%" }}>
          <span className="hh-xs hh-subtle">
            所有设置自动保存在花花画布中；账号、积分与团队共享算力池与花花工具箱实时一体互通
          </span>
          <Button variant="primary" onClick={onClose}>
            完成并返回画布
          </Button>
        </div>
      }
    >
      {importInputEl}
      <div className={s.settingsShell}>
        <Segmented<CanvasSettingsTab> value={tab} onChange={setTab} items={TAB_ITEMS} />

        {/* ==================== TAB 1: 画布与交互 ==================== */}
        {tab === "canvas" && (
          <div className={s.settingsSection}>
            <div className={s.settingsGroupCard}>
              <div className={s.settingsGroupTitle}>
                <Palette size={15} />
                <span>画布视觉主题与底纹质感</span>
              </div>
              <FormGrid cols={3}>
                <Field label="制片室外观主题">
                  <Select
                    value={settings.canvasTheme}
                    onChange={(e) => settings.patchSettings({ canvasTheme: e.target.value as CanvasStudioTheme })}
                    options={[
                      { value: "dark-studio", label: "深炭暗夜制片室 (默认推荐)" },
                      { value: "slate-focus", label: "青灰低对比护眼" },
                      { value: "warm-paper", label: "暖砂羊皮纸浅色" },
                    ]}
                  />
                </Field>
                <Field label="无限舞台表面底纹">
                  <Select
                    value={settings.surfacePattern}
                    onChange={(e) => settings.patchSettings({ surfacePattern: e.target.value as CanvasSurfacePattern })}
                    options={[
                      { value: "dots", label: "精密微光点阵" },
                      { value: "cross", label: "胶片定位十字" },
                      { value: "clean", label: "纯净无底纹" },
                    ]}
                  />
                </Field>
                <Field label="节点连线几何样式">
                  <Select
                    value={settings.wireStyle}
                    onChange={(e) => settings.patchSettings({ wireStyle: e.target.value as CanvasWireStyle })}
                    options={[
                      { value: "bezier", label: "电影三次贝塞尔曲线" },
                      { value: "smoothstep", label: "工程圆角折线流" },
                    ]}
                  />
                </Field>
              </FormGrid>
            </div>

            <div className={s.settingsGroupCard}>
              <div className={s.settingsGroupTitle}>
                <Sliders size={15} />
                <span>画布操控与节点辅助信息</span>
              </div>
              <div className={s.settingsToggleGrid}>
                <div className={s.settingsToggleRow}>
                  <div>
                    <strong>16px 磁吸网格对齐</strong>
                    <p className="hh-xs hh-muted">拖拽、新建与自动排版节点时自动吸附整数坐标，保持分镜图整齐美观</p>
                  </div>
                  <Switch
                    checked={settings.snapToGrid}
                    onChange={(v) => settings.patchSettings({ snapToGrid: v })}
                  />
                </div>
                <div className={s.settingsToggleRow}>
                  <div>
                    <strong>节点上实时显示预计消耗积分</strong>
                    <p className="hh-xs hh-muted">模仿影策画布，在每个节点卡片与生成按钮实时计算并展示当前参数所需积分</p>
                  </div>
                  <Switch
                    checked={settings.showCostOnNode}
                    onChange={(v) => settings.patchSettings({ showCostOnNode: v })}
                  />
                </div>
                <div className={s.settingsToggleRow}>
                  <div>
                    <strong>节点产出模型与媒体规格铭牌</strong>
                    <p className="hh-xs hh-muted">在已生成图片/视频/音频节点上展示产出模型、分辨率像素与体积大小</p>
                  </div>
                  <Switch checked={mediaInfoVisible} onChange={onToggleMediaInfo} />
                </div>
                <div className={s.settingsToggleRow}>
                  <div>
                    <strong>底部悬浮自适应生成台 (Adaptive Composer)</strong>
                    <p className="hh-xs hh-muted">选中任意节点时在画布底部浮现快捷提示词、模式、画幅、清晰度与积分明细控制栏</p>
                  </div>
                  <Switch
                    checked={settings.showComposer}
                    onChange={(v) => settings.patchSettings({ showComposer: v })}
                  />
                </div>
                <div className={s.settingsToggleRow}>
                  <div>
                    <strong>右下角全景小地图导航</strong>
                    <p className="hh-xs hh-muted">大型百镜工程快速鸟瞰与点击瞬移定位</p>
                  </div>
                  <Switch
                    checked={settings.showMinimap}
                    onChange={(v) => settings.patchSettings({ showMinimap: v })}
                  />
                </div>
                <div className={s.settingsToggleRow}>
                  <div>
                    <strong>鼠标滚轮交互习惯</strong>
                    <p className="hh-xs hh-muted">切换「滚轮直接围绕光标缩放」或「滚轮平移 + Ctrl/Cmd 滚轮缩放」</p>
                  </div>
                  <Select
                    size="sm"
                    style={{ width: 190 }}
                    value={settings.wheelBehavior}
                    onChange={(e) => settings.patchSettings({ wheelBehavior: e.target.value as "zoom" | "pan" })}
                    options={[
                      { value: "zoom", label: "滚轮直接缩放视口" },
                      { value: "pan", label: "滚轮平移 (Ctrl缩放)" },
                    ]}
                  />
                </div>
              </div>
              <div className="hh-row hh-end" style={{ marginTop: 8 }}>
                <Button size="sm" variant="ghost" icon={<RotateCcw size={13} />} onClick={settings.resetLocalSettings}>
                  恢复默认画布视图偏好
                </Button>
              </div>
            </div>
          </div>
        )}

        {/* ==================== TAB 2: 默认模型与规格 ==================== */}
        {tab === "defaults" && (
          <div className={s.settingsSection}>
            <div className={s.settingsGroupCard}>
              <div className={s.settingsGroupTitle}>
                <Layers size={15} />
                <span>新建节点默认画面规格</span>
              </div>
              <FormGrid cols={2}>
                <Field label="默认画幅比例">
                  <Select
                    value={settings.defaultAspectRatio}
                    onChange={(e) => settings.patchSettings({ defaultAspectRatio: e.target.value })}
                    options={ASPECT_RATIOS.map((r) => ({
                      value: r,
                      label: r === "9:16" ? "9:16 (竖屏短剧/漫剧)" : r === "16:9" ? "16:9 (横屏影视)" : r,
                    }))}
                  />
                </Field>
                <Field label="默认分镜/视频时长">
                  <Select
                    value={String(settings.defaultVideoDuration)}
                    onChange={(e) => settings.patchSettings({ defaultVideoDuration: Number(e.target.value) || 5 })}
                    options={[
                      { value: "5", label: "5 秒 (标准镜头)" },
                      { value: "10", label: "10 秒 (长镜头)" },
                      { value: "15", label: "15 秒 (打戏连招)" },
                    ]}
                  />
                </Field>
                <Field label="默认生图清晰度">
                  <Select
                    value={settings.defaultImageRes}
                    onChange={(e) => settings.patchSettings({ defaultImageRes: e.target.value })}
                    options={[
                      { value: "1k", label: "1K 标准 (1.0x 基准分)" },
                      { value: "2k", label: "2K 高清 (约 1.5x 积分)" },
                      { value: "4k", label: "4K 超清 (约 2.5x 积分)" },
                    ]}
                  />
                </Field>
                <Field label="默认生视频清晰度">
                  <Select
                    value={settings.defaultVideoRes}
                    onChange={(e) => settings.patchSettings({ defaultVideoRes: e.target.value })}
                    options={[
                      { value: "720p", label: "720P 预演 (1.0x 基准分)" },
                      { value: "1080p", label: "1080P 成片 (约 1.6x 积分)" },
                      { value: "2k", label: "2K 影院级 (约 2.2x 积分)" },
                    ]}
                  />
                </Field>
              </FormGrid>
            </div>

            <div className={s.settingsGroupCard}>
              <div className={s.settingsGroupTitle}>
                <Sparkles size={15} />
                <span>四大模态首选默认模型（自动优先使用 🟢 已连接官方 API 的模型）</span>
              </div>
              <FormGrid cols={2}>
                <Field label="剧本 / 拆场默认文本模型">
                  <Select
                    value={settings.preferredModels.text}
                    onChange={(e) => settings.setPreferredModel("text", e.target.value)}
                    options={modelOptionsByCap.text}
                  />
                </Field>
                <Field label="角色 / 场景 / 关键帧默认图像模型">
                  <Select
                    value={settings.preferredModels.image}
                    onChange={(e) => settings.setPreferredModel("image", e.target.value)}
                    options={modelOptionsByCap.image}
                  />
                </Field>
                <Field label="分镜 / 成片默认视频模型">
                  <Select
                    value={settings.preferredModels.video}
                    onChange={(e) => settings.setPreferredModel("video", e.target.value)}
                    options={modelOptionsByCap.video}
                  />
                </Field>
                <Field label="台词配音 / 音效默认语音模型">
                  <Select
                    value={settings.preferredModels.audio}
                    onChange={(e) => settings.setPreferredModel("audio", e.target.value)}
                    options={modelOptionsByCap.audio}
                  />
                </Field>
              </FormGrid>
            </div>
          </div>
        )}

        {/* ==================== TAB 3: 一体化账户与充值 ==================== */}
        {tab === "account" && (
          <div className={s.settingsSection}>
            <div className={s.settingsAccountHero}>
              <div className="hh-col hh-gap-1">
                <div className="hh-row-wrap hh-gap-2">
                  <Badge tone={conn.mode === "remote" ? "accent" : "success"} icon={conn.mode === "remote" ? <Cloud size={12} /> : <Monitor size={12} />}>
                    {conn.mode === "remote" ? `已直连云服务器 (${conn.remoteUrl || "官方云"})` : "本机"}
                  </Badge>
                  <Badge tone="info">工具箱 × 花花画布统一账本</Badge>
                  {membership?.plan?.name && <Badge tone="accent">{membership.plan.name}</Badge>}
                </div>
                <strong style={{ fontSize: 16 }}>
                  {conn.user ? `${conn.user.displayName || conn.user.username} (@${conn.user.username})` : "当前未登录云端账号（使用本机默认工作区）"}
                </strong>
                <span className="hh-xs hh-muted">
                  您在花花工具箱、官网或本独立画布软件中的任意一处登录与充值，积分、会员折扣和团队算力池均实时一体同步。
                </span>
              </div>
              <div className="hh-row hh-gap-2">
                <Button
                  variant="secondary"
                  icon={<UserRound size={14} />}
                  onClick={() => useUi.getState().openLogin()}
                >
                  {conn.user ? "切换账号 / 服务器连接" : "登录账号 / 连接云服务器"}
                </Button>
              </div>
            </div>

            <div className={s.settingsWalletGrid}>
              <div className={s.settingsWalletCard}>
                <span className="hh-xs hh-subtle">个人可用总积分（订阅桶 + 永久充值桶）</span>
                <strong className={s.settingsWalletBig}>{personalPoints} 积分</strong>
                <span className="hh-xs hh-muted">
                  当前会员算力折扣：{membership?.plan?.discountBps ? `${(membership.plan.discountBps / 1000).toFixed(1)} 折` : "10 折 (原价)"}
                </span>
              </div>

              <div className={s.settingsWalletCard}>
                <span className="hh-xs hh-subtle">所属团队 / 小组共享算力池</span>
                {activeTeam ? (
                  <>
                    <strong className={s.settingsWalletBig} style={{ color: "var(--accent-text)" }}>
                      {fmtPoints(activeTeam.poolAvailableMicros, scale)} 积分
                    </strong>
                    <span className="hh-xs hh-muted">
                      小组：{activeTeam.name} ({activeTeam.myRole === "leader" ? "负责人" : "成员"})
                    </span>
                  </>
                ) : (
                  <>
                    <strong className={s.settingsWalletBig} style={{ fontSize: 16 }}>暂未加入团队小组</strong>
                    <span className="hh-xs hh-muted">加入小组后可直接使用负责人充值的团队共享算力池</span>
                  </>
                )}
              </div>
            </div>

            {activeTeam && (
              <div className={s.settingsGroupCard}>
                <div className={s.settingsGroupTitle}>
                  <Users size={15} />
                  <span>画布生成扣费账户优先级</span>
                </div>
                <div className="hh-row-wrap hh-gap-2">
                  {[
                    { id: "team_first", label: "优先扣团队/小组共享池（不足自动切个人）" },
                    { id: "team_only", label: "仅扣团队/小组共享池" },
                    { id: "personal_only", label: "仅扣个人积分钱包" },
                  ].map((opt) => (
                    <Button
                      key={opt.id}
                      size="sm"
                      variant={billingPref === opt.id ? "primary" : "soft"}
                      loading={switchingPref}
                      onClick={() => void handleSwitchBillingPref(opt.id)}
                    >
                      {opt.label}
                    </Button>
                  ))}
                </div>
              </div>
            )}

            <div className={s.settingsGroupCard}>
              <div className={s.settingsGroupTitle}>
                <CreditCard size={15} />
                <span>画布内快捷购买积分包 / 升级会员折扣（双渠道扫码秒到账）</span>
              </div>
              {products.length > 0 ? (
                <div className={s.quickPackGrid}>
                  {products.map((p: any) => (
                    <div key={p.id} className={s.quickPackItem}>
                      <div className="hh-row hh-between">
                        <strong>{p.name}</strong>
                        <Badge tone={p.kind === "membership" ? "accent" : "info"}>
                          {p.kind === "membership" ? "会员权益" : "积分加油包"}
                        </Badge>
                      </div>
                      <div className="hh-xs hh-muted">
                        到账 {(Number(p.points || 0) + Number(p.bonusPoints || 0)).toLocaleString()} 积分
                        {p.bonusPoints > 0 ? `（含赠 ${p.bonusPoints} 分）` : ""}
                      </div>
                      <div className="hh-row hh-between" style={{ marginTop: 4 }}>
                        <strong style={{ fontSize: 15, color: "var(--accent-text)" }}>{fen(p.amountFen)}</strong>
                        <Button
                          size="sm"
                          variant="primary"
                          disabled={!chosenProvider}
                          loading={buyingProductId === p.id}
                          onClick={() => void handleQuickTopup(p.id)}
                        >
                          {readyProvider ? "立即充值" : chosenProvider ? "沙盒演练" : "暂不可支付"}
                        </Button>
                      </div>
                    </div>
                  ))}
                </div>
              ) : (
                <p className="hh-xs hh-muted">连接服务后即可加载在线充值套餐。</p>
              )}

              <Divider />
              <div className="hh-row-wrap hh-gap-2">
                <Input
                  style={{ maxWidth: 280 }}
                  placeholder="输入积分充值卡密 / 会员激活码…"
                  value={redeemCode}
                  onChange={(e) => setRedeemCode(e.target.value)}
                />
                <Button variant="secondary" loading={redeeming} onClick={() => void handleRedeemCard()}>
                  兑换卡密到账
                </Button>
              </div>
            </div>
          </div>
        )}

        {/* ==================== TAB 4: API节点与积分计费规则 ==================== */}
        {tab === "pricing" && (
          <div className={s.settingsSection}>
            {/* 1. 后台连接 API 前 vs 连接 API 后 实时节点矩阵 */}
            <div className={s.settingsGroupCard}>
              <div className="hh-row hh-between hh-gap-2" style={{ flexWrap: "wrap" }}>
                <div className={s.settingsGroupTitle} style={{ marginBottom: 0 }}>
                  <Server size={15} />
                  <span>后台 API 连接前后 · 画布节点实时就绪矩阵</span>
                </div>
                <div className="hh-row hh-gap-2">
                  <Badge
                    tone={
                      nodesMatrix?.connectionStage === "full_api"
                        ? "success"
                        : nodesMatrix?.connectionStage === "partial_api"
                          ? "accent"
                          : "neutral"
                    }
                    dot
                  >
                    {nodesMatrix?.connectionStage === "before_api"
                      ? "连接 API 前 · 本地沙盒预演"
                      : `已连接 ${nodesMatrix?.upstreamChannelCount || 0} 个官方 API 渠道`}
                  </Badge>
                  <Button size="sm" variant="ghost" icon={<RefreshCw size={12} />} onClick={() => void onRefreshBootstrap()}>
                    刷新节点状态
                  </Button>
                </div>
              </div>

              <p className="hh-xs hh-muted" style={{ margin: "6px 0 10px" }}>
                {nodesMatrix?.stageSummary || "正在检测后台官方算力网关连接状态…"}
              </p>

              <div className={s.nodeStatusMatrixGrid}>
                {(nodesMatrix?.nodes || []).map((nd) => {
                  const meta = NODE_KIND_META[nd.kind as keyof typeof NODE_KIND_META] || NODE_KIND_META.storyboard;
                  const Icon = meta.Icon;
                  return (
                    <div
                      key={nd.kind}
                      className={`${s.nodeStatusCard} ${nd.apiConnected ? s.nodeStatusConnected : s.nodeStatusSandbox}`}
                    >
                      <div className="hh-row hh-between hh-gap-1">
                        <span className="hh-row hh-gap-1" style={{ fontWeight: 700, fontSize: 12.5 }}>
                          <Icon size={14} />
                          {nd.label}
                        </span>
                        <Badge tone={nd.apiConnected ? "success" : "neutral"}>
                          {nd.apiConnected ? "🟢 API在线" : "⚪ 待接API"}
                        </Badge>
                      </div>
                      <div className="hh-xs hh-muted">
                        可用模型 {nd.availableModelCount} 个 · 默认 <code>{nd.recommendedModel}</code>
                      </div>
                      <div className="hh-xs hh-subtle">
                        {nd.apiConnected
                          ? `接入渠道：${(nd.channelNames || []).join("、")}`
                          : "后台未接 API 前走沙盒预演"}
                      </div>
                      {isServerAdmin && (
                        <div className="hh-row hh-between" style={{ marginTop: 4 }}>
                          <span className="hh-xs hh-subtle">画布启用该节点</span>
                          <Switch
                            checked={draftEnabledKinds[nd.kind] !== false}
                            onChange={(v) => setDraftEnabledKinds((prev) => ({ ...prev, [nd.kind]: v }))}
                          />
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </div>

            {/* 2. 站长专属：API 渠道接入 + 计费模式切换（普通创作者展示只读当前计费模式说明） */}
            {isServerAdmin ? (
              <>
                <div className={s.settingsGroupCard}>
                  <div className="hh-row hh-between" style={{ flexWrap: "wrap", gap: 8 }}>
                    <div className={s.settingsGroupTitle} style={{ marginBottom: 0 }}>
                      <PlugZap size={15} />
                      <span>站长管理 · 后台接入官方 API 渠道（接入后自动点亮对应画布节点与模型）</span>
                    </div>
                    <Button size="sm" variant="soft" onClick={onOpenDeployDoc}>
                      AI 读接口文档一键热部署插件
                    </Button>
                  </div>

                  <div style={{ marginTop: 8 }}>
                    <FormGrid cols={3}>
                      <Field label="关联协议插件">
                        <Select
                          value={newChProvider}
                          onChange={(e) => setNewChProvider(e.target.value)}
                          options={yingceMeta.providers.map((d: any) => ({
                            value: d.provider.id,
                            label: `${d.provider.label} (${(d.provider.capabilities || []).join("/")})`,
                          }))}
                        />
                      </Field>
                      <Field label="API 渠道显示名称">
                        <Input
                          placeholder="如：Seedance 视频主力专线"
                          value={newChName}
                          onChange={(e) => setNewChName(e.target.value)}
                        />
                      </Field>
                      <Field label="上游 API BaseURL">
                        <Input
                          placeholder="https://api.example.com"
                          value={newChBaseUrl}
                          onChange={(e) => setNewChBaseUrl(e.target.value)}
                        />
                      </Field>
                      <Field label="API Key 密钥 (AES-256-GCM 加密存储)">
                        <PasswordInput
                          placeholder="sk-..."
                          value={newChApiKey}
                          onChange={(e) => setNewChApiKey(e.target.value)}
                        />
                      </Field>
                      <Field label="该渠道开放模型（逗号分隔，自动上架至节点）">
                        <Input
                          placeholder="如：doubao-seedance-2.0, kling-v2-master"
                          value={newChModels}
                          onChange={(e) => setNewChModels(e.target.value)}
                        />
                      </Field>
                      <Field label="线路计费倍率 (1.0=标准, 0.8=特惠, 1.2=高速)">
                        <div className="hh-row hh-gap-2">
                          <Input
                            type="number"
                            step="0.1"
                            min="0.1"
                            value={newChRate}
                            onChange={(e) => setNewChRate(e.target.value)}
                          />
                          <Button variant="primary" loading={savingCh} icon={<Plus size={14} />} onClick={() => void handleSaveNewChannel()}>
                            接入点亮
                          </Button>
                        </div>
                      </Field>
                    </FormGrid>
                  </div>

                  {yingceMeta.channels.length > 0 && (
                    <div className={s.adminChanList}>
                      {yingceMeta.channels.map((ch: any) => {
                        const isBuiltin = ch.id === "sys-yingce-studio";
                        return (
                          <div key={ch.id} className={s.adminChanRow}>
                            <div className="hh-col" style={{ minWidth: 0, flex: 1 }}>
                              <div className="hh-row-wrap hh-gap-2">
                                <strong>{ch.name}</strong>
                                <Badge tone={ch.executionMode === "local_synth" ? "neutral" : ch.enabled ? "success" : "warning"}>
                                  {ch.executionMode === "local_synth" ? "内置沙盒兜底" : ch.enabled ? "🟢 在线接管" : "已停用"}
                                </Badge>
                                <span className="hh-xs hh-mono hh-subtle">{ch.providerId}</span>
                                {ch.rateMultiplier && ch.rateMultiplier !== 1 && (
                                  <Badge tone="accent">×{ch.rateMultiplier} 倍率</Badge>
                                )}
                              </div>
                              <div className="hh-xs hh-muted hh-ellipsis">
                                地址：{ch.baseUrl}
                                {Array.isArray(ch.models) && ch.models.length > 0 ? ` · 绑定模型：${ch.models.join(", ")}` : ""}
                              </div>
                            </div>
                            <div className="hh-row hh-gap-1">
                              {!isBuiltin && (
                                <>
                                  <Button
                                    size="sm"
                                    variant="ghost"
                                    loading={probingChId === ch.id}
                                    onClick={() => void handleProbeChannel(ch.id)}
                                  >
                                    测活发现模型
                                  </Button>
                                  <Button
                                    size="sm"
                                    variant="soft"
                                    loading={probingChId === ch.id}
                                    onClick={() => void handleToggleChannel(ch.id, !ch.enabled)}
                                  >
                                    {ch.enabled ? "停用" : "启用"}
                                  </Button>
                                  <Button
                                    size="sm"
                                    variant="ghost"
                                    icon={<Trash2 size={13} />}
                                    loading={probingChId === ch.id}
                                    onClick={() => void handleDeleteChannel(ch.id)}
                                  />
                                </>
                              )}
                            </div>
                          </div>
                        );
                      })}
                    </div>
                  )}
                </div>

                <div className={s.settingsGroupCard}>
                  <div className={s.settingsGroupTitle}>
                    <Coins size={15} />
                    <span>站长管理 · 计费运营模式与未接 API 节点展示策略</span>
                  </div>
                  <FormGrid cols={2}>
                    <Field label="全局计费运营模式（模仿影策画布 + 支持双轨/免扣/一口价切换）">
                      <Select
                        value={draftBillingMode}
                        onChange={(e) => setDraftBillingMode(e.target.value as BillingMode)}
                        options={(Object.keys(BILLING_MODE_META) as BillingMode[]).map((k) => ({
                          value: k,
                          label: BILLING_MODE_META[k].label,
                        }))}
                      />
                    </Field>
                    <Field label="后台连接 API 前后的节点/模型展示策略">
                      <Select
                        value={draftDisplayPolicy}
                        onChange={(e) => setDraftDisplayPolicy(e.target.value as NodeDisplayPolicy)}
                        options={[
                          { value: "show_all_with_badge", label: "展示全部节点与模型（明确区分 🟢API在线 与 ⚪沙盒预演）" },
                          { value: "connected_only", label: "仅展示后台已连接真实 API 的节点与模型（未接API自动隐藏）" },
                        ]}
                      />
                    </Field>
                  </FormGrid>

                  {draftBillingMode === "flat_per_node" && (
                    <div style={{ marginTop: 10 }}>
                      <FormGrid cols={2}>
                        <Field label="文本/剧本节点一口价 (分)">
                          <Input
                            type="number"
                            min={0}
                            value={String(draftFlatRates.textPoints)}
                            onChange={(e) => setDraftFlatRates((p) => ({ ...p, textPoints: Number(e.target.value) || 0 }))}
                          />
                        </Field>
                        <Field label="角色/场景/图片一口价 (分)">
                          <Input
                            type="number"
                            min={0}
                            value={String(draftFlatRates.imagePoints)}
                            onChange={(e) => setDraftFlatRates((p) => ({ ...p, imagePoints: Number(e.target.value) || 0 }))}
                          />
                        </Field>
                        <Field label="分镜/视频节点一口价 (分)">
                          <Input
                            type="number"
                            min={0}
                            value={String(draftFlatRates.videoPoints)}
                            onChange={(e) => setDraftFlatRates((p) => ({ ...p, videoPoints: Number(e.target.value) || 0 }))}
                          />
                        </Field>
                        <Field label="配音/音频节点一口价 (分)">
                          <Input
                            type="number"
                            min={0}
                            value={String(draftFlatRates.audioPoints)}
                            onChange={(e) => setDraftFlatRates((p) => ({ ...p, audioPoints: Number(e.target.value) || 0 }))}
                          />
                        </Field>
                      </FormGrid>
                    </div>
                  )}
                </div>
              </>
            ) : (
              <Alert tone="info" title={`当前计费模式：${BILLING_MODE_META[draftBillingMode]?.label || "智能双轨模式"}`}>
                {BILLING_MODE_META[draftBillingMode]?.desc}（生成失败或取消任务时，预冻结积分 100% 自动原路退回）
              </Alert>
            )}

            {/* 3. 多维积分计费规则明细表（创作者可透明查阅；站长可直接改数字调价） */}
            <div className={s.settingsGroupCard}>
              <div className="hh-row hh-between hh-gap-2" style={{ flexWrap: "wrap" }}>
                <div className={s.settingsGroupTitle} style={{ marginBottom: 0 }}>
                  <Cpu size={15} />
                  <span>
                    多模型 × 多参数积分计费规则表
                    {isServerAdmin ? "（可直接修改任意数值并一键保存调价）" : "（透明公示 · 叠享会员算力折扣）"}
                  </span>
                </div>
                <Segmented
                  value={ruleCapFilter}
                  onChange={setRuleCapFilter}
                  items={[
                    { value: "all", label: "全部" },
                    { value: "video", label: "视频/分镜" },
                    { value: "image", label: "图片/角色" },
                    { value: "text", label: "剧本/文本" },
                    { value: "audio", label: "配音/音频" },
                  ]}
                />
              </div>

              {isServerAdmin && (
                <div className={s.addRuleBar}>
                  <Input
                    placeholder="新增模型 ID (如 sora-2)"
                    value={newRuleModelId}
                    onChange={(e) => setNewRuleModelId(e.target.value)}
                    style={{ maxWidth: 180 }}
                  />
                  <Input
                    placeholder="显示名称 (如 OpenAI Sora 2)"
                    value={newRuleLabel}
                    onChange={(e) => setNewRuleLabel(e.target.value)}
                    style={{ maxWidth: 200 }}
                  />
                  <Select
                    value={newRuleCap}
                    onChange={(e) => setNewRuleCap(e.target.value as any)}
                    style={{ width: 120 }}
                    options={[
                      { value: "video", label: "视频模态" },
                      { value: "image", label: "图像模态" },
                      { value: "text", label: "文本模态" },
                      { value: "audio", label: "音频模态" },
                    ]}
                  />
                  <Input
                    type="number"
                    min={0}
                    placeholder="基准积分"
                    value={newRuleBasePts}
                    onChange={(e) => setNewRuleBasePts(e.target.value)}
                    style={{ width: 96 }}
                  />
                  <Button size="sm" variant="soft" icon={<Plus size={13} />} onClick={handleAddCustomRule}>
                    添加模型规则
                  </Button>
                </div>
              )}

              <div className={s.pricingRuleTableWrap}>
                <table className={s.pricingRuleTable}>
                  <thead>
                    <tr>
                      <th>模型名称 / ID</th>
                      <th>模态</th>
                      <th>基准积分</th>
                      <th>清晰度倍率规则</th>
                      <th>模式加成 / 音画 / 字数规则</th>
                    </tr>
                  </thead>
                  <tbody>
                    {filteredRules.map((r) => {
                      const highResKey = r.capability === "video" ? "1080p" : "2k";
                      const highResVal = r.resMultipliers?.[highResKey] ?? (r.capability === "video" ? 1.6 : 1.5);
                      const specialModeKey =
                        r.capability === "video"
                          ? "flf_control"
                          : r.capability === "image"
                            ? "character_sheet"
                            : r.capability === "audio"
                              ? "voice_clone"
                              : "storyboard_split";
                      const specialModeLabel =
                        r.capability === "video"
                          ? "首尾帧+"
                          : r.capability === "image"
                            ? "三视图+"
                            : r.capability === "audio"
                              ? "克隆+"
                              : "拆场+";
                      const specialModeVal = r.modeSurcharges?.[specialModeKey] ?? 0;

                      return (
                        <tr key={r.modelId}>
                          <td>
                            <div className="hh-col">
                              <strong>{r.label}</strong>
                              <code className="hh-xs hh-subtle">{r.modelId}</code>
                            </div>
                          </td>
                          <td>
                            <Badge tone="neutral">{r.capability}</Badge>
                          </td>
                          <td>
                            {isServerAdmin ? (
                              <div className="hh-row hh-gap-1">
                                <Input
                                  size="sm"
                                  type="number"
                                  min={0}
                                  step="0.5"
                                  style={{ width: 74 }}
                                  value={String(r.basePoints)}
                                  onChange={(e) =>
                                    updateRuleField(r.modelId, (cur) => ({
                                      ...cur,
                                      basePoints: Math.max(0, Number(e.target.value) || 0),
                                    }))
                                  }
                                />
                                <span className="hh-xs hh-subtle">/{r.unitLabel || "次"}</span>
                              </div>
                            ) : (
                              <strong>
                                {r.basePoints} 分 <span className="hh-xs hh-subtle">/ {r.unitLabel || "次"}</span>
                              </strong>
                            )}
                          </td>
                          <td>
                            {r.capability === "video" || r.capability === "image" ? (
                              isServerAdmin ? (
                                <div className="hh-row hh-gap-1">
                                  <span className="hh-xs hh-muted">{highResKey.toUpperCase()} ×</span>
                                  <Input
                                    size="sm"
                                    type="number"
                                    step="0.1"
                                    min="1"
                                    style={{ width: 68 }}
                                    value={String(highResVal)}
                                    onChange={(e) =>
                                      updateRuleField(r.modelId, (cur) => ({
                                        ...cur,
                                        resMultipliers: {
                                          ...(cur.resMultipliers || {}),
                                          [highResKey]: Math.max(0.5, Number(e.target.value) || 1),
                                        },
                                      }))
                                    }
                                  />
                                </div>
                              ) : (
                                <span className="hh-xs">
                                  {Object.entries(r.resMultipliers || {})
                                    .map(([k, v]) => `${k.toUpperCase()}×${v}`)
                                    .join(" · ") || "标准 1.0x"}
                                </span>
                              )
                            ) : (
                              <span className="hh-xs hh-subtle">按字数阶梯</span>
                            )}
                          </td>
                          <td>
                            {isServerAdmin ? (
                              <div className="hh-row-wrap hh-gap-1">
                                <span className="hh-xs hh-muted">{specialModeLabel}</span>
                                <Input
                                  size="sm"
                                  type="number"
                                  min={0}
                                  style={{ width: 60 }}
                                  value={String(specialModeVal)}
                                  onChange={(e) =>
                                    updateRuleField(r.modelId, (cur) => ({
                                      ...cur,
                                      modeSurcharges: {
                                        ...(cur.modeSurcharges || {}),
                                        [specialModeKey]: Math.max(0, Number(e.target.value) || 0),
                                      },
                                    }))
                                  }
                                />
                                {r.capability === "video" && (
                                  <>
                                    <span className="hh-xs hh-muted">音画+</span>
                                    <Input
                                      size="sm"
                                      type="number"
                                      min={0}
                                      style={{ width: 58 }}
                                      value={String(r.audioSyncPoints ?? 0)}
                                      onChange={(e) =>
                                        updateRuleField(r.modelId, (cur) => ({
                                          ...cur,
                                          audioSyncPoints: Math.max(0, Number(e.target.value) || 0),
                                        }))
                                      }
                                    />
                                  </>
                                )}
                              </div>
                            ) : (
                              <span className="hh-xs hh-muted">{r.description || "按标准参数阶梯计费"}</span>
                            )}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>

              {isServerAdmin && (
                <div className="hh-row hh-between" style={{ marginTop: 12 }}>
                  <Button
                    size="sm"
                    variant="ghost"
                    icon={<RotateCcw size={13} />}
                    loading={savingPricing}
                    onClick={() => void handleSavePricingConfig(true)}
                  >
                    恢复预设积分计费表
                  </Button>
                  <Button
                    variant="primary"
                    icon={<Save size={14} />}
                    loading={savingPricing}
                    onClick={() => void handleSavePricingConfig(false)}
                  >
                    保存计费模式与全部积分规则（实时同步全端）
                  </Button>
                </div>
              )}
            </div>
          </div>
        )}

        {/* ==================== TAB 5: 工程与快捷键 ==================== */}
        {tab === "shortcuts" && (
          <div className={s.settingsSection}>
            <div className={s.settingsGroupCard}>
              <div className={s.settingsGroupTitle}>
                <Download size={15} />
                <span>画布工程备份导入导出与历史快照</span>
              </div>
              <div className="hh-row-wrap hh-gap-2">
                <Button icon={<Download size={14} />} onClick={onExportJson}>
                  导出当前画布工程 (.json)
                </Button>
                <Button icon={<Upload size={14} />} onClick={pickImportFile}>
                  从本地 JSON 导入恢复工程
                </Button>
                <Button
                  variant="soft"
                  icon={<CheckCircle2 size={14} />}
                  onClick={() => {
                    onClose();
                    onOpenSnapshots();
                  }}
                >
                  管理云端/本机历史快照回滚
                </Button>
              </div>
            </div>

            <div className={s.settingsGroupCard}>
              <div className={s.settingsGroupTitle}>
                <Keyboard size={15} />
                <span>花花画布专业创作快捷键速查</span>
              </div>
              <div className={s.shortcutGrid}>
                {[
                  ["空格 Space + 左键拖拽 / 中键拖拽", "平滑漫游平移无限画布"],
                  ["鼠标滚轮 (或 Ctrl + 滚轮)", "围绕当前光标无级缩放画布"],
                  ["Ctrl / Cmd + Enter", "立即执行当前选中节点的 AI 生成"],
                  ["Ctrl / Cmd + D", "一键复制当前选中的单个或多个节点"],
                  ["Ctrl / Cmd + Z / Ctrl + Y", "多步撤销与重做（自动同步协作房间）"],
                  ["节点右侧圆点拖向另一节点左侧圆点", "建立剧本 / 角色 / 首尾帧上游参考连线"],
                  ["双击空白画布 / 右键菜单", "在光标位置快速新建多模态创作节点"],
                ].map(([k, desc]) => (
                  <div key={k} className={s.shortcutRow}>
                    <code className={s.shortcutKey}>{k}</code>
                    <span className="hh-xs hh-muted">{desc}</span>
                  </div>
                ))}
              </div>
            </div>
          </div>
        )}
      </div>
    </Dialog>
  );
}
