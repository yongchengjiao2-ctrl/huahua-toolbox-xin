/* 功能管理列表：逐条照搬旧版 app.js loadFeatures / renderFeatures / loadUsage / inspectFeature / checkFeatures，
 * 以及 runtime-mode.js 的「旧配置」。编辑器本体是迁入的 feature-editor.js（见 engines/host.tsx）。 */
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Archive, ArrowRight, BadgeCheck, CheckCheck, ChevronRight, Layers, Link2, ListOrdered, RefreshCw, Trash2 } from "lucide-react";
import { Button, Card, Chip, EmptyState, SearchInput, Seg, Select, Table, useToast, type Column } from "@hh/ui";
import { ApiError, request } from "@/api/client";
import { useCutLock } from "@/components/CutLock";
import { useConfirm } from "@/components/kit";
import { type FeatureItem, type ModelChoice } from "@/engines/host";
import { canSee } from "@/access";
import { isSoundFeature, soundApi, soundFeatureState, type SoundConfig } from "@/lib/sound";
import { useAuth } from "@/store/auth";
import { useApp } from "@/store/app";

const AREAS: Record<string, string> = { left: "左栏", right: "右栏", timeline: "时间线", top: "顶部工具栏" };
const KINDS: Record<string, string> = { local: "本地", resource: "在线资源", member: "会员", ai: "AI" };
const MODEL_FEATURES = new Set(["cut.copywrite", "cut.agent", "cut.title", "cut.translate", "cut.vision", "cut.tts", "cut.asr", "cut.sfx.text", "cut.sfx.video"]);
const QUICK: [string, string][] = [
  ["cut.agent", "对话改片"],
  ["cut.copywrite", "剧本粗剪"],
  ["cut.vision", "视频分析"],
  ["cut.sfx.text", "文字音效"],
  ["cut.music.plan", "音乐生成"],
];

interface Skill {
  id: string;
  name: string;
  featureId?: string;
  channelId?: string;
  enabled?: boolean;
  selected?: boolean;
  pricing?: { unit?: string; points?: number; secondMicros?: number; ttsExtraPoints?: number; sfxExtraPoints?: number } | null;
}
interface Route {
  id: string;
  name?: string;
  featureId: string;
  model: string;
  enabled?: boolean;
  hasKey?: boolean;
  credentialBlocked?: boolean;
  useChannelKey?: boolean;
  managedBinding?: boolean;
}
interface Usage {
  featureId: string;
  skillId: string;
  name?: string;
  users: number;
  calls: number;
}
interface Release {
  Live?: { Legacy?: boolean; Action?: string };
  Current?: { FeatureID: string }[];
  History?: { FeatureID?: string }[];
}
interface Ready {
  reason?: string;
  compiled?: boolean;
  bindings?: string[];
  internals?: string[];
  planIds?: string[];
}
interface Info {
  options: Map<string, { id: string; model: string; disabled: boolean; label: string }[]>;
  unavailable: Map<string, Set<string>>;
  problems: Map<string, string>;
  saved: Map<string, Route>;
  skills: Skill[];
  plansLoaded: boolean;
  release: Release | null;
  terms: Map<string, string[]>;
  usage: Map<string, Usage[]>;
  ranking: Usage[];
  usageMessage: string;
  modelStatus: string;
  routes: Route[] | null;
}
const EMPTY: Info = {
  options: new Map(),
  unavailable: new Map(),
  problems: new Map(),
  saved: new Map(),
  skills: [],
  plansLoaded: false,
  release: null,
  terms: new Map(),
  usage: new Map(),
  ranking: [],
  usageMessage: "读取中…",
  modelStatus: "读取中…",
  routes: null,
};
const rankUsage = (a: Usage, b: Usage) => b.users - a.users || b.calls - a.calls || a.featureId.localeCompare(b.featureId) || a.skillId.localeCompare(b.skillId);
/** 声音设计、拆分声音：开关、单价、模型都在自己的页面 */
const SOUND_MANAGED = <span className="hh-muted">在声音设计页管理</span>;
const usageLabel = (s: Usage) => `${s.name || s.skillId} · ${s.users} 人 / ${s.calls} 次`;

export interface FeatureListProps {
  /** 所在分栏：features（AI 设置视角）或 applications（应用页视角），与旧版 state.tab 相同 */
  view: "features" | "applications";
  items: FeatureItem[] | null;
  error: string;
  reload: () => Promise<FeatureItem[] | null>;
  open: (item: FeatureItem, detail?: { routeId?: string; channelId?: string; modelId?: string; skillId?: string }) => void;
  /** 编辑器关闭时递增，触发重新读取（旧版 featureDialog close → loadFeatures） */
  closedTick: number;
}

export function FeatureList({ view, items, error, reload, open, closedTick }: FeatureListProps) {
  const role = useAuth((s) => s.role);
  const goSub = useApp((s) => s.goSub);
  const go = useApp((s) => s.go);
  const seeSound = canSee(role, "sound");
  const [sound, setSound] = useState<SoundConfig | null>(null);
  const toast = useToast();
  const [confirmNode, ask] = useConfirm();
  const lock = useCutLock();
  const canConfigure = role === "super" || role === "ai";
  const modelView = view === "features" && canConfigure;
  const [q, setQ] = useState("");
  const [area, setArea] = useState("");
  const [kind, setKind] = useState(modelView ? "models" : "");
  const [canvas, setCanvas] = useState(false);
  const [info, setInfo] = useState<Info>(EMPTY);
  const [ready, setReady] = useState<Map<string, Ready>>(new Map());
  const [checking, setChecking] = useState(false);
  const [batch, setBatch] = useState("");
  const [legacyMsg, setLegacyMsg] = useState("");
  const gen = useRef(0);
  const allowedRelease = role === "super" || role === "release";

  /* 旧版 loadUsage：edit-skills、skill-usage、routes、route-health、channels，以及有发布权限时的 config-release */
  const loadUsage = useCallback(
    async (features: FeatureItem[], g: number): Promise<Info | null> => {
      const admin = "/api/v1/cut/admin/";
      const [skills, usage, routes, health, channels, release] = await Promise.allSettled([
        ...["edit-skills", "skill-usage", "routes", "route-health", "channels"].map((k) => request<Record<string, unknown>>(admin + k)),
        allowedRelease ? request<Release>("/api/v1/webmaster/config-release") : Promise.resolve(null),
      ]);
      if (g !== gen.current) return null;
      const v = <T,>(r: PromiseSettledResult<unknown>) => (r.status === "fulfilled" ? (r.value as T) : undefined);
      const next: Info = { ...EMPTY, options: new Map(), unavailable: new Map(), problems: new Map(), saved: new Map(), terms: new Map(), usage: new Map(), modelStatus: "模型信息暂不可用" };
      const rList = v<{ routes?: Route[] }>(routes)?.routes;
      const chData = v<{ items?: unknown[]; probes?: Record<string, unknown> }>(channels);
      const chItems = chData?.items && window.hhProbed(chData);
      next.routes = rList || null;
      if (rList && chItems) {
        for (const r of rList) {
          next.saved.set(r.id, r);
          if (!r.enabled) next.problems.set(r.id, "已停用，需重新选择模型");
          else if (r.credentialBlocked || !r.hasKey) next.problems.set(r.id, "缺少可用凭据");
        }
        // 旧版 listCandidates：候选来自 feature-editor.js 的 hhModelChoices（同一份逻辑）
        const h = v<{ items?: { id: string; model: string; auth?: string; permission?: string; protocol?: string }[] }>(health)?.items;
        for (const id of MODEL_FEATURES) {
          const choices: { id: string; model: string; disabled: boolean; label: string }[] = [];
          const seen = new Set<string>();
          for (const r of window.hhModelChoices(id, chItems, rList) as ModelChoice[]) {
            if (!r.catalog || !r.channelId) continue;
            const key = JSON.stringify([r.channelId, r.model]);
            if (seen.has(key)) continue;
            seen.add(key);
            if (r.reason) {
              next.problems.set(r.id, r.reason);
              if (!next.unavailable.has(id)) next.unavailable.set(id, new Set());
              next.unavailable.get(id)!.add(r.reason);
              continue;
            }
            const hh = h?.find((x) => x.id === r.id && x.model === r.model);
            const warning = r.binding?.routeId
              ? "已停用，可重选后启用"
              : ["拒绝", "缺少可用凭据"].includes(hh?.auth || "")
                ? "最近鉴权失败"
                : hh?.permission === "模型不匹配" || ["配置不匹配", "模型不匹配", "响应不匹配"].includes(hh?.protocol || "")
                  ? "请核对模型权限与协议"
                  : "";
            if (warning) next.problems.set(r.id, warning);
            choices.push({ id: r.id, model: r.model, disabled: !!warning, label: r.source + " · " + r.model + (r.voice ? " · " + r.voice : "") + (warning ? " · " + warning : "") });
          }
          if (choices.length) next.options.set(id, choices);
        }
        next.modelStatus = "暂无可选模型";
      }
      const plans = (v<{ skills?: Skill[] }>(skills)?.skills || []) as Skill[];
      next.skills = plans;
      next.plansLoaded = Array.isArray(v<{ skills?: Skill[] }>(skills)?.skills);
      next.release = (v<Release>(release) as Release) || null;
      for (const s of plans) {
        const id = s.featureId || "cut.copywrite";
        if (!next.terms.has(id)) next.terms.set(id, []);
        next.terms.get(id)!.push(s.name, s.id, s.channelId || "");
      }
      const names = new Map(plans.map((s) => [(s.featureId || "cut.copywrite") + "\n" + s.id, s.name]));
      const records = ((v<{ items?: Usage[] }>(usage)?.items || []) as Usage[])
        .map((s) => ({ ...s, featureId: s.featureId || "cut.copywrite", name: names.get((s.featureId || "cut.copywrite") + "\n" + s.skillId) }))
        .sort(rankUsage);
      for (const r of records) {
        if (!next.usage.has(r.featureId)) next.usage.set(r.featureId, []);
        next.usage.get(r.featureId)!.push(r);
      }
      next.ranking = records;
      next.usageMessage = usage.status === "rejected" ? "统计暂不可用" : "暂无成功调用";
      void features;
      return next;
    },
    [allowedRelease],
  );

  const selectedPlans = (inf: Info, id: string) => inf.skills.filter((s) => (s.featureId || "cut.copywrite") === id && s.enabled !== false && s.selected !== false);

  /* 旧版 inspectFeature：核对已保存方案（不是只比模型名），client 为空时不编译 */
  const inspect = async (inf: Info, f: FeatureItem, client: unknown): Promise<Ready> => {
    if (!MODEL_FEATURES.has(f.featureId)) return { reason: "当前客户端不支持云端执行" };
    if (!inf.plansLoaded) return { reason: "配置待核验" };
    const rough = f.featureId === "cut.copywrite";
    let selected = selectedPlans(inf, f.featureId);
    if (!selected.length) return { reason: rough ? "尚未选用 Skill" : inf.skills.some((s) => s.featureId === f.featureId) ? "模型配置未启用" : "模型未设置" };
    const flows = await request<{ items: { planId: string; steps?: { id: string; featureId: string; enabled?: boolean; primary?: { routeId: string; model: string }; backup?: { routeId: string; model: string } }[] }[]; issues?: Record<string, string> }>(
      "/api/v1/cut/admin/workflows?featureId=" + encodeURIComponent(f.featureId),
    );
    selected = selected.filter((s) => s.selected === true || flows.items.some((x) => x.planId === s.id));
    if (!selected.length) return { reason: rough ? "尚未配置粗剪方案" : "模型未设置", planIds: [] };
    const issues: string[] = [];
    const bindings: string[] = [];
    const internals = new Set<string>();
    for (const skill of selected) {
      const flow = flows.items.find((x) => x.planId === skill.id);
      const prefix = rough ? skill.name + " · " : "";
      if (!flow?.steps?.length) {
        issues.push(rough ? prefix + "未配置步骤" : "模型未配置");
        continue;
      }
      const steps = flow.steps.filter((s) => s.enabled !== false);
      for (const step of steps) {
        if (step.featureId !== f.featureId) internals.add(step.featureId);
        for (const pin of [step.primary, step.backup].filter(Boolean) as { routeId: string; model: string }[]) {
          const r = inf.saved.get(pin.routeId);
          if (!r || r.featureId !== step.featureId || r.model !== pin.model || inf.problems.has(pin.routeId)) issues.push(prefix + step.id + " · " + (inf.problems.get(pin.routeId) || "模型已变更或不可用"));
        }
      }
      if (flows.issues?.[skill.id]) {
        issues.push(prefix + flows.issues[skill.id]);
        continue;
      }
      const pin = steps.find((s) => s.featureId === f.featureId)?.primary;
      if (pin) {
        const r = inf.saved.get(pin.routeId);
        bindings.push(r && !r.useChannelKey ? (r.name || r.model) + "（旧配置）" : pin.model);
      } else issues.push(prefix + "未选择主模型");
      if (client) {
        try {
          await request("/api/v1/webmaster/config-drafts/compile", { json: { appId: f.appId, featureId: f.featureId, planId: skill.id, client } });
        } catch (err) {
          issues.push(prefix + (err as Error).message);
        }
      }
    }
    return { planIds: selected.map((s) => s.id), reason: issues.join("；"), compiled: !!client && !issues.length, bindings: [...new Set(bindings)], internals: [...internals] };
  };
  const inspectList = async (inf: Info, g: number, list: FeatureItem[], client: unknown, into: Map<string, Ready>) => {
    for (const f of list) {
      if (g !== gen.current) return false;
      let result: Ready;
      try {
        result = await inspect(inf, f, client);
      } catch (err) {
        result = { reason: "检查失败 · " + (err as Error).message };
      }
      if (g !== gen.current) return false;
      into.set(f.featureId, result);
    }
    return true;
  };

  /* 读取：功能目录 → 使用量与模型 → 自动核验全部 AI 功能（不编译） */
  const refresh = useCallback(async () => {
    const g = ++gen.current;
    setReady(new Map());
    setBatch("");
    setChecking(false);
    setInfo(EMPTY);
    setSound(null);
    const list = await reload();
    if (!list || g !== gen.current) return;
    // 接口只给站长；其他岗位不请求，免得审计里留越权记录
    if (seeSound && list.some(isSoundFeature)) soundApi.config().then((c) => g === gen.current && setSound(c), () => undefined);
    if (!canConfigure) return;
    const inf = await loadUsage(list, g);
    if (!inf || g !== gen.current) return;
    setInfo(inf);
    if (view === "features") {
      const map = new Map<string, Ready>();
      if (await inspectList(inf, g, list.filter((f) => f.category === "ai"), null, map)) setReady(new Map(map));
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [reload, loadUsage, canConfigure, view, seeSound]);
  useEffect(() => {
    refresh();
  }, [refresh, closedTick]);

  /* 筛选：照搬 renderFeatures */
  const priority = new Map(QUICK.map(([id], i) => [id, i]));
  const all = items || [];
  const rows = useMemo(() => {
    const query = q.trim().toLowerCase();
    const ordered = kind === "models" ? all.slice().sort((a, b) => (priority.get(a.featureId) ?? 99) - (priority.get(b.featureId) ?? 99)) : all;
    return ordered.filter((f) => {
      if (kind === "models" ? f.category !== "ai" && f.featureId !== "cut.music.plan" : kind && f.category !== kind) return false;
      const entries = f.entries.filter((e) => !area || area === e.area);
      if (!entries.length) return false;
      const alias = QUICK.find(([id]) => id === f.featureId)?.[1];
      const route = [f.capability, f.mode].filter(Boolean).join(" / ");
      const stats = info.usage.get(f.featureId) || [];
      const choices = info.options.get(f.featureId) || [];
      const terms = [f.name, f.featureId, alias, route, ...choices.map((r) => r.label), ...(info.terms.get(f.featureId) || []), ...stats.flatMap((s) => [s.name, s.skillId]), ...entries.flatMap((e) => [e.entryId, e.label, e.source])];
      return terms.join(" ").toLowerCase().includes(query);
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [all, q, area, kind, info]);

  const draftPrice = (f: FeatureItem) => {
    if (f.billing === "free") return "免费";
    if (f.billing === "account") return "查询不扣费";
    if (!info.plansLoaded || f.category !== "ai") return "待核验";
    const ids = ready.get(f.featureId)?.planIds;
    const labels = selectedPlans(info, f.featureId)
      .filter((s) => !ids || ids.includes(s.id))
      .map(({ pricing: p, name }) => {
        if (!p) return "原价待核验";
        const unit = ({ call: "次", minute: "分钟" } as Record<string, string>)[p.unit || ""];
        const base =
          p.unit === "second" && (p.secondMicros || 0) > 0 ? (p.secondMicros || 0) / 1e6 + " 积分/秒" : p.unit === "free" ? "免费" : unit && Number.isInteger(p.points) && (p.points || 0) > 0 ? p.points + " 积分/" + unit : "待核验";
        return [p.unit === "second" ? name : "", base, p.ttsExtraPoints ? "配音 +" + p.ttsExtraPoints : "", p.sfxExtraPoints ? "音效 +" + p.sfxExtraPoints : ""].filter(Boolean).join(" · ");
      });
    return [...new Set(labels)].join("、") || "未设置";
  };
  const publication = (f: FeatureItem) => {
    if (f.category !== "ai" || !MODEL_FEATURES.has(f.featureId)) return "不适用";
    const rv = info.release;
    if (!rv?.Live || !Array.isArray(rv.Current)) return "待核验";
    const live = rv.Current.some((p) => p.FeatureID === f.featureId);
    const stable = rv.Live.Legacy ? "旧版待核验" : live ? "已发布" : "未发布";
    const testing = ["pilot", "pass"].includes(rv.Live.Action || "") && rv.History?.[0]?.FeatureID === f.featureId;
    return stable + (testing ? " · 灰度中" : "");
  };

  const rowIds = new Set(rows.map((f) => f.featureId));
  const targets = all.filter((f) => f.hidden && ready.get(f.featureId)?.compiled && rowIds.has(f.featureId));

  /* 旧版 checkFeatures(enable) */
  const check = async (enable: boolean) => {
    if (checking || !modelView) return;
    const list = enable ? targets : all.filter((f) => f.category === "ai" && rowIds.has(f.featureId));
    if (!list.length) return toast.show({ tone: "warning", title: "当前筛选没有可检查的 AI 功能" });
    if (enable && !(await ask({ title: "启用已就绪项？", body: "仅启用以下功能草稿，正式配置不变。\n" + list.map((f) => f.name).join("、"), confirm: "启用" }))) return;
    const g = ++gen.current;
    setChecking(true);
    setBatch("正在核对已保存方案…");
    let saved = 0;
    try {
      const { client } = await request<{ client?: { features?: string[] } }>("/api/v1/webmaster/sync-devices?profile=1");
      if (!client?.features?.length) throw new Error("未读取到客户端能力");
      if (g !== gen.current) return;
      const inf = await loadUsage(all, g);
      if (!inf || g !== gen.current) return;
      setInfo(inf);
      const map = new Map<string, Ready>();
      if (!(await inspectList(inf, g, list, client, map))) return;
      const done = list.filter((f) => map.get(f.featureId)?.compiled);
      if (enable) {
        for (const f of done) {
          if (g !== gen.current) return;
          const { appId, featureId, name, sort, revision } = f;
          try {
            const updated = await request<{ revision: number }>("/api/v1/webmaster/features", { method: "PUT", json: { appId, featureId, name, sort, revision, hidden: false } });
            f.hidden = false;
            f.revision = updated.revision;
            saved++;
          } catch (err) {
            map.set(featureId, { reason: (err as Error).message });
          }
        }
      }
      setReady(map);
      setBatch(enable ? `已启用草稿 ${saved} / ${list.length}` : `配置就绪 ${done.length} / ${list.length}`);
    } catch (err) {
      if (g === gen.current) setBatch((err as Error).message);
    } finally {
      if (g === gen.current) setChecking(false);
    }
  };

  /* 旧配置（runtime-mode.js showLegacy / removeLegacy） */
  const legacy = (info.routes || []).filter((r) => !r.useChannelKey && !r.managedBinding && r.id);
  const removeLegacy = async (r: Route) => {
    if (role !== "super") return;
    const ok = await ask({ title: "删除旧配置？", body: [r.name, r.model, r.id].filter(Boolean).join(" · ") + "。仅删除这条旧配置，保留渠道及其他绑定。", confirm: "确认删除", tone: "danger" });
    if (!ok) return;
    setLegacyMsg("正在删除…");
    try {
      const result = await request<{ ok?: boolean; routeId?: string }>("/api/v1/cut/admin/legacy-routes/delete", { method: "POST", json: { routeId: r.id } });
      if (!result.ok || result.routeId !== r.id) throw new Error("删除结果待核验，请刷新");
      await refresh();
      setLegacyMsg("已删除旧配置。");
    } catch (e) {
      const err = e as ApiError;
      setLegacyMsg(err.status === 409 ? err.message + " 请在「查看与换绑」中替换模型或解除引用，发布更新后重试。" : err.message);
    }
  };

  const action = lock ? "查看" : role === "finance" ? "定价" : "编辑";
  const guide = lock ? "点击功能名称查看以前的配置。" : role === "finance" ? "按功能设置价格。" : allowedRelease ? "点击功能名称 → 保存配置 → 发布更新 → 仅发布本功能。" : "保存后由发布岗审核发布。";

  const columns: Column<FeatureItem>[] = [
    {
      key: "name",
      title: "功能",
      render: (f) => {
        const alias = QUICK.find(([id]) => id === f.featureId)?.[1];
        const title = alias && !f.name.includes(alias) && ["cut.vision", "cut.music.plan", "cut.sfx.text"].includes(f.featureId) ? alias + " · " + f.name : f.name;
        const entries = f.entries.filter((e) => !area || area === e.area);
        const chk = ready.get(f.featureId);
        return (
          <div className="u6-feat">
            {!isSoundFeature(f) ? (
              <button type="button" className="adm-linkbtn u6-feat__name" title={`${action} · ${title}`} onClick={() => open(f)}>
                {title}
              </button>
            ) : seeSound ? (
              <button type="button" className="adm-linkbtn u6-feat__name" title="去声音设计页" onClick={() => go("sound")}>
                {title}
              </button>
            ) : (
              <span>{title}</span>
            )}
            {f.hidden && (
              <Chip size="sm" tone="warning">
                草稿已停用
              </Chip>
            )}
            {f.publishIssue && !isSoundFeature(f) && (
              <Chip size="sm" tone="warning" title={f.publishIssue}>
                暂不支持发布
              </Chip>
            )}
            <details>
              <summary>位置 · {entries.length}</summary>
              <small>
                {isSoundFeature(f) ? (
                  <>
                    {KINDS[f.category]} · <code>{f.featureId}</code> · 在声音设计页管理
                  </>
                ) : (
                  <>
                    {KINDS[f.category]} · <code>{f.featureId}</code> · 排序 {f.sort} · {f.revision ? "草稿 v" + f.revision : "初始配置"} · {[f.capability, f.mode].filter(Boolean).join(" / ")}
                  </>
                )}
              </small>
              {entries.map((e) => (
                <small key={e.entryId} title={e.source}>
                  {AREAS[e.area]} · {e.label} · <code>{e.entryId}</code> · {e.source.split("/").pop()}
                </small>
              ))}
              {!!chk?.internals?.length && <small>内部处理 · {chk.internals.join("、")}</small>}
            </details>
          </div>
        );
      },
    },
    ...(canConfigure
      ? [
          {
            key: "models",
            title: "可选模型",
            render: (f: FeatureItem) => {
              if (isSoundFeature(f)) return SOUND_MANAGED;
              const chk = ready.get(f.featureId);
              const choices = info.options.get(f.featureId) || [];
              const body =
                f.featureId === "cut.music.plan" ? (
                  "本机作曲"
                ) : f.category !== "ai" ? (
                  "不适用"
                ) : !MODEL_FEATURES.has(f.featureId) ? (
                  "暂未适配"
                ) : !choices.length ? (
                  <span className="hh-muted">{[...(info.unavailable.get(f.featureId) || [])].join("、") || info.modelStatus}</span>
                ) : (
                  <Select
                    size="sm"
                    aria-label={"选择模型 · " + f.name}
                    placeholder={lock ? `可选 ${choices.length} 个` : `选择渠道模型（${choices.length}）`}
                    value=""
                    disabled={!!lock}
                    onChange={(routeId) => choices.some((r) => r.id === routeId) && open(f, { routeId })}
                    options={choices.map((r) => ({ value: r.id, label: r.label, disabled: r.disabled }))}
                  />
                );
              return (
                <>
                  {body}
                  {!!chk?.bindings?.length && <small className="u6-sub">草稿主模型 · {chk.bindings.join("、")}</small>}
                </>
              );
            },
          } as Column<FeatureItem>,
        ]
      : []),
    {
      key: "ready",
      title: "配置状态",
      render: (f) => {
        if (isSoundFeature(f)) {
          const st = soundFeatureState(sound, f.featureId);
          return st ? (
            <Chip size="sm" tone={st.tone} dot={st.tone !== "neutral"}>
              {st.text}
            </Chip>
          ) : (
            SOUND_MANAGED
          );
        }
        const chk = ready.get(f.featureId);
        const text = chk?.reason || (chk?.compiled ? "配置就绪" : chk?.bindings?.length ? "已选模型" : f.category === "ai" ? "待核验" : f.featureId === "cut.music.plan" ? "仅本机" : "无需配置");
        const stats = info.usage.get(f.featureId) || [];
        const usage = stats.length && canConfigure ? (f.featureId === "cut.copywrite" ? usageLabel(stats[0]) : stats.reduce((s, r) => s + r.calls, 0) + " 次调用") : "";
        const tone = chk?.reason ? "danger" : chk?.compiled ? "success" : chk?.bindings?.length ? "info" : "neutral";
        return (
          <>
            {text.length > 60 ? (
              <details>
                <summary className="adm-error">查看配置问题</summary>
                <small>{text}</small>
              </details>
            ) : (
              <Chip size="sm" tone={tone} dot={tone !== "neutral"}>
                {text}
              </Chip>
            )}
            {usage && <small className="u6-sub">{usage}</small>}
          </>
        );
      },
    },
    {
      key: "price",
      title: "收费（草稿）",
      render: (f) =>
        !isSoundFeature(f) ? (
          draftPrice(f)
        ) : seeSound ? (
          <button type="button" className="adm-linkbtn" onClick={() => go("sound")}>
            在声音设计页定价 <ArrowRight />
          </button>
        ) : (
          "在声音设计页定价"
        ),
    },
    {
      key: "pub",
      title: "发布状态",
      render: (f) => {
        if (isSoundFeature(f)) return SOUND_MANAGED;
        const t = publication(f);
        return (
          <Chip size="sm" tone={t.startsWith("已发布") ? "success" : t === "未发布" ? "warning" : "neutral"}>
            {t}
          </Chip>
        );
      },
    },
    {
      key: "op",
      title: "操作",
      render: (f) =>
        !isSoundFeature(f) ? (
          <Button size="sm" variant="secondary" aria-label={`${action} · ${f.name}`} onClick={() => open(f)}>
            {action}
          </Button>
        ) : (
          seeSound && (
            <Button size="sm" variant="secondary" aria-label={`设置 · ${f.name}`} onClick={() => go("sound")}>
              设置
            </Button>
          )
        ),
    },
  ];

  return (
    <>
      {view === "features" && (
        <div className="adm-scrollx">
          <Seg
            aria-label="选择应用"
            value={canvas ? "canvas" : "cut"}
            onChange={(v) => setCanvas(v === "canvas")}
            options={[
              { value: "cut", label: "花花剪辑" },
              { value: "canvas", label: "花花画布 · 预留" },
            ]}
          />
        </div>
      )}
      {canvas ? (
        <Card padding="md">
          <EmptyState
            icon={<Layers />}
            title="AI 画布：客户端尚未适配"
            reason="画布客户端还没有接入云端执行协议，暂不开放接口绑定或发布。能力要求和价格草稿可在应用登记里的「花花画布 · 预留」表中试算。"
            actions={
              role === "super" || role === "release" ? (
                <Button variant="secondary" iconRight={<ChevronRight />} onClick={() => goSub("features", "apps")}>
                  查看应用登记与能力要求
                </Button>
              ) : (
                <span className="hh-muted">应用登记需要站长或发布岗位</span>
              )
            }
          />
        </Card>
      ) : (
        <>
          {modelView && (
            <Card padding="md" className="u6-batch">
              <div className="u6-batch__row">
                <Button variant="secondary" icon={<BadgeCheck />} onClick={() => check(false)} disabled={!!lock || checking} title={lock || undefined}>
                  检查配置
                </Button>
                <Button variant="secondary" icon={<CheckCheck />} onClick={() => check(true)} disabled={!!lock || checking || !targets.length} title={lock || undefined}>
                  {targets.length ? `启用已就绪项（${targets.length}）` : "启用已就绪项"}
                </Button>
                <span className="hh-muted" role="status">
                  {lock ? "云端 AI 关闭期间不能检查或启用。" : batch || "检查会读取客户端能力并逐项编译已保存的方案，不发布、不调用模型、不扣费。"}
                </span>
              </div>
            </Card>
          )}
          {canConfigure && (
            <div className="u6-two">
              <details className="u6-fold">
                <summary>
                  <ListOrdered /> Skill 使用排行
                </summary>
                {info.ranking.length ? (
                  <>
                    <p className="hh-muted">按各功能内 Skill 的累计去重用户数排列，仅统计成功调用，排除模拟数据。</p>
                    {info.ranking.map((r) => {
                      const f = all.find((x) => x.featureId === r.featureId);
                      const label = `${f?.name || r.featureId} · ${usageLabel(r)}`;
                      return f ? (
                        <button key={r.featureId + r.skillId} type="button" className="adm-linkbtn u6-rank" onClick={() => goSub("features", "prompts", [f.featureId, "", r.skillId])}>
                          {label}
                        </button>
                      ) : (
                        <span key={r.featureId + r.skillId}>{label}</span>
                      );
                    })}
                  </>
                ) : (
                  <p className="hh-muted">{info.usageMessage === "暂无成功调用" ? "还没有成功的 AI 调用，用户使用后这里按人数排行。" : info.usageMessage}</p>
                )}
              </details>
              <details className="u6-fold">
                <summary>
                  <Archive /> 旧配置 {info.routes ? `（${legacy.length}）` : ""}
                </summary>
                <p className="hh-muted">{lock ? "不再列入模型选择，只能查看。" : "不再列入模型选择。正在使用的配置需先换绑或解除，再发布更新。"}</p>
                {!info.routes ? (
                  <p className="hh-muted">{info.modelStatus === "读取中…" ? "读取中…" : "配置读取失败，请刷新功能"}</p>
                ) : legacy.length === 0 ? (
                  <p className="hh-muted">没有旧配置：所有模型都已通过渠道托管。</p>
                ) : (
                  legacy.map((r) => {
                    const f = all.find((x) => x.featureId === r.featureId);
                    return (
                      <div key={r.id} className="u6-legacy">
                        <div>
                          <b>{r.name || r.id}</b>
                          <small>{[f?.name || r.featureId, r.model, r.enabled ? "已启用" : "已停用"].filter(Boolean).join(" · ")}</small>
                        </div>
                        {f && (
                          <Button size="sm" variant="secondary" icon={<Link2 />} onClick={() => open(f, { routeId: r.id })}>
                            {lock ? "查看" : "查看与换绑"}
                          </Button>
                        )}
                        {role === "super" && (
                          <Button size="sm" variant="ghost" icon={<Trash2 />} aria-label={"删除旧配置 " + (r.name || r.id)} disabled={!!lock} title={lock || undefined} onClick={() => removeLegacy(r)}>
                            删除
                          </Button>
                        )}
                      </div>
                    );
                  })
                )}
                {legacyMsg && <p role="status">{legacyMsg}</p>}
              </details>
            </div>
          )}
          <Card padding="none">
            <div className="adm-toolbar">
              <SearchInput className="adm-toolbar__search" value={q} onChange={setQ} placeholder="搜索功能、模型、提示词或 ID" aria-label="反查剪辑功能" />
              <Select
                aria-label="前端位置"
                value={area}
                onChange={setArea}
                options={[{ value: "", label: "全部位置" }, ...Object.entries(AREAS).map(([value, label]) => ({ value, label }))]}
              />
              <Select
                aria-label="功能类别"
                value={kind}
                onChange={setKind}
                options={[
                  { value: "models", label: "AI 与本机作曲" },
                  { value: "", label: "全部类别" },
                  ...Object.entries(KINDS).map(([value, label]) => ({ value, label })),
                ]}
              />
              <Button variant="secondary" icon={<RefreshCw />} onClick={refresh}>
                刷新功能
              </Button>
              <span className="adm-toolbar__count" aria-live="polite">
                {items ? `${rows.length} / ${all.length} 项` : error ? "读取失败，请刷新功能" : "读取中…"} · {guide}
              </span>
            </div>
            <Table
              columns={columns}
              rows={rows}
              rowKey={(f) => f.featureId}
              minWidth={canConfigure ? 1040 : 760}
              aria-label="功能管理"
              loading={!items && !error}
              empty={
                <EmptyState
                  size="sm"
                  icon={<Layers />}
                  title={error ? "功能目录读取失败" : items ? "没有匹配的功能" : "正在读取功能目录"}
                  reason={error || "换一个位置或类别，或清空搜索再看。"}
                  actions={
                    <Button
                      size="sm"
                      variant="secondary"
                      onClick={() => {
                        setQ("");
                        setArea("");
                        setKind("");
                        if (error) refresh();
                      }}
                    >
                      {error ? "重新读取" : "清空筛选"}
                    </Button>
                  }
                />
              }
            />
          </Card>
        </>
      )}
      {confirmNode}
    </>
  );
}
