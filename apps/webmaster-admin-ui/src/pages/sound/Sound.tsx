/* 声音设计：模式、接口、临时存放、每秒单价、价格预览、最近订单。订单列表在 Orders.tsx。
 * 密钥只在弹窗里填，保存后清空，页面只知道「有没有」。 */
import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import { AlertTriangle, ArrowRight, AudioLines, CircleCheck, CircleHelp, CircleX, Footprints, Lock, LockOpen, Mic, Music, Plus, RefreshCw, Save, Split, Wind, X, Zap } from "lucide-react";
import { Button, Card, Chip, EmptyState, Input, Seg, Switch, useToast } from "@hh/ui";
import { useCutLock } from "@/components/CutLock";
import { PageHeader } from "@/components/PageHeader";
import { NoAccess, useConfirm } from "@/components/kit";
import {
  applyDraft, changesOf, costOf, credits, creditsShort, draftOf, isConflict, isOpen, KINDS, LIMITS, lineMicros, MODE_LABEL, needsOf, noBilling, previewOf, rateOf, RATES, soundApi, storageReady,
  type Action, type Draft, type Kind, type Mode, type RateId, type SoundCheck, type SoundConfig, type SoundSecrets, type Tester,
} from "@/lib/sound";
import { useApp } from "@/store/app";
import { useAuth } from "@/store/auth";
import { KeyDialog, StorageDialog, TesterDialog } from "./Dialogs";
import { RecentOrders, SoundOrders } from "./Orders";
import "./sound.css";

const TITLE = "声音设计";
const ICON: Record<RateId, ReactNode> = { base: <AudioLines />, fx: <Zap />, foley: <Footprints />, music: <Music />, voice: <Mic />, ambience: <Wind />, split: <Split /> };

export function SoundPage() {
  const role = useAuth((s) => s.role);
  const { sub, args } = useApp();
  if (role !== "super")
    return (
      <div className="adm-page">
        <PageHeader title={TITLE} />
        <NoAccess page="sound" label={TITLE} />
      </div>
    );
  return sub === "orders" ? <SoundOrders filter={args?.[0]} /> : <Settings />;
}

/* 没保存的修改在切换页面后还在（不含密钥） */
let kept: { base: SoundConfig; draft: Draft } | null = null;

/* 检测结果后端不保存：放在本次登录里，配置换了版本就作废 */
type Target = "seed" | "storage";
type Checked = SoundCheck & { at: string };
const CHECK_KEY = "hh-admin-sound-checks";
type Checks = { version: string } & Partial<Record<Target, Checked>>;
function readChecks(version: string): Checks {
  try {
    const c = JSON.parse(sessionStorage.getItem(CHECK_KEY) || "{}") as Checks;
    return c.version === version ? c : { version };
  } catch {
    return { version };
  }
}
function keepChecks(c: Checks) {
  try {
    sessionStorage.setItem(CHECK_KEY, JSON.stringify(c));
  } catch {
    /* 隐私模式 */
  }
}

/** 滚到缺的那一项并聚焦 */
function jump(id: string) {
  const el = document.getElementById(id);
  if (!el) return;
  el.scrollIntoView({ block: "center", behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" });
  el.focus({ preventScroll: true });
}

function Settings() {
  const toast = useToast();
  const loadBadges = useApp((s) => s.loadBadges);
  const [base, setBase] = useState<SoundConfig | null>(null);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [error, setError] = useState("");
  const [stale, setStale] = useState(false);
  const [busy, setBusy] = useState(false);
  const [checks, setChecks] = useState<Checks>({ version: "" });
  const [checking, setChecking] = useState<Target | "">("");
  const [dialog, setDialog] = useState<"" | "key" | "storage" | "testers">("");
  const [confirmNode, ask] = useConfirm();

  const load = useCallback(async (discard = false) => {
    setError("");
    try {
      const c = await soundApi.config();
      if (discard) kept = null;
      setBase(c);
      setChecks(readChecks(c.version));
      setDraft(kept?.draft ?? draftOf(c));
      // 离开期间别人改过：保留自己的修改给用户看，但要先刷新才能保存
      setStale(!!kept && kept.base.version !== c.version);
    } catch (e) {
      setError((e as Error).message);
    }
  }, []);
  useEffect(() => {
    load();
  }, [load]);

  const changes = useMemo(() => (base && draft ? changesOf(base, draft) : []), [base, draft]);
  const dirty = changes.length > 0 || (!!base && !!draft && !applyDraft(base, draft));
  useEffect(() => {
    if (base && draft) kept = dirty ? { base: stale && kept ? kept.base : base, draft } : null;
  }, [base, draft, dirty, stale]);
  useEffect(() => {
    if (!dirty) return;
    const warn = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);

  if (!base || !draft)
    return (
      <div className="adm-page snd">
        <PageHeader title={TITLE} subtitle="接口、每秒单价和实际订单都在这一页" />
        <Card>
          {error ? (
            <EmptyState
              icon={<AlertTriangle />}
              tone="danger"
              title="声音设计的设置读取失败"
              reason={error}
              actions={
                <Button icon={<RefreshCw />} onClick={() => load()}>
                  重试
                </Button>
              }
            />
          ) : (
            <div className="adm-loading">正在读取…</div>
          )}
        </Card>
      </div>
    );

  const set = (p: Partial<Draft>) => setDraft({ ...draft, ...p });
  const needs = needsOf(base, draft);
  const free = noBilling(base);
  const next = applyDraft(base, draft);
  const blocked = stale ? "先刷新，再保存" : !next ? "有数字填得不对，改好再保存" : draft.mode !== "off" && needs.length ? "条件没齐，不能开放" : "";

  /** keepDraft：只存密钥等单项时，页面上别的修改留着不动 */
  const commit = async (c: SoundConfig, opts: { secrets?: SoundSecrets; live?: boolean; keepDraft?: boolean; checks?: Partial<Record<Target, Checked>> }) => {
    try {
      const saved = await soundApi.save(c, opts.secrets, opts.live);
      const kc: Checks = { ...(opts.checks ?? checks), version: saved.version };
      keepChecks(kc);
      setChecks(kc);
      setBase(saved);
      if (!opts.keepDraft) setDraft(draftOf(saved));
      loadBadges();
      return saved;
    } catch (e) {
      if (isConflict(e)) setStale(true);
      throw e;
    }
  };

  const save = async () => {
    if (!next || blocked) return;
    const switching = draft.mode !== base.mode;
    if (switching) {
      const yes = await ask(MODE_CONFIRM[draft.mode](next, checks));
      if (!yes) return;
    }
    setBusy(true);
    try {
      await commit(next, { live: next.mode === "live" });
      toast.show({ tone: "success", title: "已保存并生效", description: next.mode === "off" ? undefined : "之前的报价作废，新报价用新价格" });
    } catch (e) {
      if (!isConflict(e)) toast.show({ tone: "danger", title: "没有保存", description: (e as Error).message });
    } finally {
      setBusy(false);
    }
  };

  const runCheck = async (target: Target) => {
    setChecking(target);
    let r: Checked;
    try {
      r = { ...(await soundApi.check(target)), at: new Date().toISOString() };
    } catch (e) {
      r = { ok: false, checked: [], skipped: [], message: "没有检测成功：" + (e as Error).message, at: new Date().toISOString() };
    }
    setChecks((old) => {
      const c = { ...old, [target]: r };
      keepChecks(c);
      return c;
    });
    setChecking("");
  };

  return (
    <div className="adm-page snd">
      <PageHeader
        title={TITLE}
        subtitle="接口、每秒单价和实际订单都在这一页"
        actions={
          <>
            <Seg<Mode>
              className="snd-mode"
              aria-label="运行模式"
              value={draft.mode}
              onChange={(mode) => set({ mode })}
              options={(["off", "test", "live"] as Mode[]).map((value) => ({ value, label: MODE_LABEL[value], disabled: busy || (value === "live" && free && base.mode !== "live") }))}
            />
            <Button className="snd-save" variant="primary" loading={busy} disabled={!dirty || !!blocked} title={blocked || undefined} onClick={save}>
              保存并生效
            </Button>
          </>
        }
      />

      {stale && (
        <div className="snd-alert is-danger" role="alert">
          <AlertTriangle />
          <span>
            <b>别人刚改过这里的设置</b>
            您的修改没有保存，也没有覆盖对方。刷新后看到最新的，再重新改。
          </span>
          <Button size="sm" icon={<RefreshCw />} onClick={() => load(true)}>
            刷新
          </Button>
        </div>
      )}

      {free && (
        <div className="snd-alert is-danger" role="alert">
          <AlertTriangle />
          <span>
            <b>服务器还没开积分扣费</b>
            用户用了不会扣积分，接口费用由您承担，所以现在不能切到正式运营。要开启：在服务器环境变量里设 <code>HUAHUA_ENABLE_POINTS_BILLING=true</code>，然后重启。
          </span>
        </div>
      )}

      {/* 没开扣费已经在上面单独说明，不重复 */}
      {base.warnings.filter((w) => !free || !/不会扣积分|积分计费/.test(w)).map((w) => (
        <div key={w} className="snd-alert is-warning" role="status">
          <AlertTriangle />
          <span>{w}</span>
        </div>
      ))}

      {needs.length > 0 && (
        <div className={"snd-alert" + (draft.mode === "off" ? "" : " is-warning")} role="status">
          <CircleHelp />
          <span>
            <b>{draft.mode === "off" ? "开放前还要做这几件事" : `还差 ${needs.length} 项，不能切到${MODE_LABEL[draft.mode]}`}</b>
          </span>
          <span className="snd-needs">
            {needs.map((n) => !n.target ? (
              <em key={n.key}>{n.label}</em>
            ) : (
              <button key={n.key} type="button" onClick={() => jump(n.target)}>
                {n.label}
                <ArrowRight />
              </button>
            ))}
          </span>
        </div>
      )}

      {draft.mode === "test" && <Testers free={free} list={draft.testers} onChange={(testers) => set({ testers })} onAdd={() => setDialog("testers")} />}

      <div className="snd-top">
        <Card title="Seed Audio 1.5">
          <Row label="接口">
            <CheckState r={checks.seed} ready={base.hasKey} busy={checking === "seed"} good="检测通过" />
          </Row>
          <Row label="API 密钥">{base.hasKey ? "已保存，不显示原文" : <em>还没填</em>}</Row>
          <Row label="模型编号">{base.model ? <span className="snd-clip" title={base.model}>{base.model}</span> : <em>还没填</em>}</Row>
          <div className="snd-btns">
            <Button icon={<RefreshCw />} loading={checking === "seed"} disabled={!base.hasKey} onClick={() => runCheck("seed")}>
              {checks.seed ? "重新检测" : "检测"}
            </Button>
            <Button id="snd-key" onClick={() => setDialog("key")}>
              {base.hasKey ? "更换密钥" : "填写密钥"}
            </Button>
          </div>
          <CheckNote r={checks.seed} fallback="在火山方舟控制台开通这个模型，再到「API Key 管理」创建密钥。" />
        </Card>
        <Card title="视频临时存放">
          <Row label="私有存储桶">
            <CheckState r={checks.storage} ready={storageReady(base)} busy={checking === "storage"} good="可用" />
          </Row>
          <Row label="桶名">{base.storage.bucket ? <span className="snd-clip" title={base.storage.bucket}>{base.storage.bucket}</span> : base.storage.external ? "用服务器自带的暂存" : <em>还没填</em>}</Row>
          <Row label="保留时间">15 分钟后删除</Row>
          <div className="snd-btns">
            <Button icon={<RefreshCw />} loading={checking === "storage"} disabled={!base.storage.bucket || !base.storage.hasKey} onClick={() => runCheck("storage")}>
              {checks.storage ? "重新检测" : "检测"}
            </Button>
            <Button id="snd-storage" onClick={() => setDialog("storage")}>
              {base.storage.hasKey ? "修改配置" : "填写配置"}
            </Button>
          </div>
          <CheckNote r={checks.storage} fallback="在火山引擎对象存储建一个桶：地域选北京，权限选私有。" />
        </Card>
        <OtherAI />
      </div>

      <div className="snd-main">
        <Rates draft={draft} set={set} />
        <div className="snd-side">
          <PreviewCard draft={draft} dirty={dirty} />
          <RecentOrders />
        </div>
      </div>

      {dirty && !stale && (
        <div className="snd-bar" role="status">
          <span>
            <b>有未保存的修改</b>
            <small>{blocked || changes.join("、")}</small>
          </span>
          <Button variant="ghost" disabled={busy} onClick={() => setDraft(draftOf(base))}>
            放弃修改
          </Button>
          <Button icon={<Save />} loading={busy} disabled={!!blocked} onClick={save}>
            保存并生效
          </Button>
        </div>
      )}

      <KeyDialog
        open={dialog === "key"}
        config={base}
        onClose={() => setDialog("")}
        onSave={async (model, apiKey) => {
          await commit({ ...base, model }, { secrets: { apiKey }, keepDraft: true, live: base.mode === "live", checks: { storage: checks.storage } });
          toast.show({ tone: "success", title: "已保存", description: "点「检测」确认能不能用" });
        }}
      />
      <StorageDialog
        open={dialog === "storage"}
        config={base}
        onClose={() => setDialog("")}
        onSave={async (bucket, accessKey, secretKey) => {
          await commit({ ...base, storage: { ...base.storage, bucket } }, { secrets: { accessKey, secretKey }, keepDraft: true, live: base.mode === "live", checks: { seed: checks.seed } });
          toast.show({ tone: "success", title: "已保存", description: "点「检测」确认能不能用" });
        }}
      />
      <TesterDialog open={dialog === "testers"} selected={draft.testers} onClose={() => setDialog("")} onSave={(testers) => (set({ testers }), setDialog(""))} />
      {confirmNode}
    </div>
  );
}

const MODE_CONFIRM: Record<Mode, (c: SoundConfig, k: Checks) => Parameters<ReturnType<typeof useConfirm>[1]>[0]> = {
  off: () => ({
    title: "关闭声音设计？",
    body: <p>不再接新任务。已经开始的会继续做完，正常扣费或退回。</p>,
    confirm: "关闭",
  }),
  test: (c) => ({
    title: "切到管理员测试？",
    body: (
      <>
        <p>只有选中的 {c.testers.length} 个账号能用，其他人看到的是未开放。</p>
        <p>会真实调用接口并产生费用。{noBilling(c) ? "现在不会扣积分，费用由您承担。" : "测试账号照常扣积分。"}</p>
      </>
    ),
    confirm: "开始测试",
  }),
  live: (c, k) => {
    const free = RATES.filter(({ id }) => (id === "base" ? c.baseMicros : id === "split" ? c.splitOpen && c.splitMicros : c.kinds[id].open && c.kinds[id].micros) === 0);
    const unchecked = [!k.seed?.ok && "Seed Audio 接口", !k.storage?.ok && "视频临时存放"].filter(Boolean);
    return {
      title: "切到正式运营？",
      body: (
        <>
          <p>所有登录用户都能用，按现在的单价扣积分。每次生成都会产生接口费用。</p>
          <p>开放：{[...KINDS.filter(({ id }) => c.kinds[id].open).map((x) => x.name), c.splitOpen && "拆分声音"].filter(Boolean).join("、")}。</p>
          {free.length > 0 && <p className="snd-warn">免费：{free.map((x) => x.name).join("、")}。</p>}
          {unchecked.length > 0 && <p className="snd-warn">还没有检测通过：{unchecked.join("、")}。建议先检测。</p>}
          <p>其他云端 AI 不受影响。</p>
        </>
      ),
      confirm: "正式开放",
      consent: "我确认对所有用户开放并扣积分",
    };
  },
};

/* ---------------- 上排卡片 ---------------- */
const Row = ({ label, children }: { label: string; children: ReactNode }) => (
  <div className="snd-row">
    <span>{label}</span>
    <b>{children}</b>
  </div>
);

function CheckState({ r, ready, busy, good }: { r?: Checked; ready: boolean; busy: boolean; good: string }) {
  if (busy) return <span className="hh-muted">检测中…</span>;
  if (!ready) return <em>还没配置</em>;
  if (!r) return <span className="hh-muted">还没检测</span>;
  if (!r.ok)
    return (
      <span className="hh-text--danger">
        <CircleX /> 没通过
      </span>
    );
  // 有没检查到的地方就不说「通过」
  return r.skipped.length ? (
    <span className="hh-text--info">
      <CircleCheck /> 部分检查通过
    </span>
  ) : (
    <span className="hh-text--success">
      <CircleCheck /> {good}
    </span>
  );
}

function CheckNote({ r, fallback }: { r?: Checked; fallback: string }) {
  if (!r) return <p className="snd-note">{fallback}</p>;
  const at = new Date(r.at).toLocaleTimeString("zh-CN", { timeZone: "Asia/Shanghai", hour: "2-digit", minute: "2-digit" });
  return (
    <div className="snd-note" role="status">
      {(!r.ok || (!r.checked.length && !r.skipped.length)) && r.message && <p className={r.ok ? "" : "hh-text--danger"}>{r.message}</p>}
      {r.checked.length > 0 && <p>查了：{r.checked.join("、")}</p>}
      {r.skipped.length > 0 && <p>没查：{r.skipped.map((x) => x.replace(/^没有?/, "")).join("、")}</p>}
      <p>{at} 检测</p>
    </div>
  );
}

function OtherAI() {
  const locked = !!useCutLock();
  return (
    <Card title="其他云端 AI">
      <Row label="状态">
        {locked ? (
          <>
            <Lock /> 保持关闭
          </>
        ) : (
          <>
            <LockOpen /> 单独设置
          </>
        )}
      </Row>
      <p className="snd-note">这里只开放声音设计和拆分声音，不影响对话改片等功能。</p>
    </Card>
  );
}

function Testers({ free, list, onChange, onAdd }: { free: boolean; list: Tester[]; onChange: (v: Tester[]) => void; onAdd: () => void }) {
  return (
    <Card padding="sm" className="snd-testers">
      <b>测试账号</b>
      <span className="snd-people">
        {list.map((t) => (
          <Chip key={t.id} title={t.id}>
            {t.username || t.id}
            <button type="button" aria-label={`移除 ${t.username || t.id}`} onClick={() => onChange(list.filter((x) => x.id !== t.id))}>
              <X />
            </button>
          </Chip>
        ))}
        <Button id="snd-testers" size="sm" icon={<Plus />} onClick={onAdd}>
          {list.length ? "添加" : "选账号"}
        </Button>
      </span>
      <small className={free ? "snd-warn" : ""}>只有这些账号能用，{free ? "现在不会扣积分" : "照常扣积分"}</small>
    </Card>
  );
}

/* ---------------- 每秒单价 ---------------- */
function Rates({ draft, set }: { draft: Draft; set: (p: Partial<Draft>) => void }) {
  const gen = costOf(draft.cost.generate);
  const sep = costOf(draft.cost.split);
  const costInput = (k: "generate" | "split", label: string) => (
    <label>
      {label}
      <Input
        size="sm"
        inputMode="decimal"
        aria-label={`${label}成本，元/分钟`}
        value={draft.cost[k]}
        invalid={costOf(draft.cost[k]) === undefined}
        onChange={(e) => set({ cost: { ...draft.cost, [k]: e.target.value } })}
      />
      元/分钟
    </label>
  );
  return (
    <Card title="每秒单价" className="snd-ratecard">
      <table className="snd-rates">
        <thead>
          <tr>
            <th>项目</th>
            <th>接口成本（约）</th>
            <th>单价（积分/秒）</th>
            <th>10 秒收</th>
            <th>开放</th>
          </tr>
        </thead>
        <tbody>
          {RATES.map(({ id, name, desc }) => {
            const rate = rateOf(draft.price[id]);
            const cost = id === "base" ? gen : sep;
            const hint =
              rate === undefined
                ? ["is-bad", "填 0–10000，最多 6 位小数"]
                : rate === null
                  ? ["is-warn", id === "base" ? "没填价格，不能开放" : "没填价格，不开放"]
                  : rate === 0
                    ? ["is-warn", "填 0 就是免费"]
                    : ["", desc];
            return (
              <tr key={id} style={{ "--c": `var(--snd-${id})` } as React.CSSProperties}>
                <td>
                  <span className="snd-item">
                    {ICON[id]}
                    <b>{name}</b>
                    <small id={`snd-hint-${id}`} className={hint[0]}>
                      {hint[1]}
                    </small>
                  </span>
                </td>
                <td data-label="接口成本（约）">{cost === undefined ? "填得不对" : `${(cost / 60).toFixed(3)} 元/秒`}</td>
                <td data-label="单价（积分/秒）">
                  <Input
                    id={`snd-rate-${id}`}
                    className="snd-price"
                    inputMode="decimal"
                    autoComplete="off"
                    placeholder="没填"
                    aria-label={`${name}单价，积分每秒`}
                    aria-describedby={`snd-hint-${id}`}
                    invalid={rate === undefined}
                    value={draft.price[id]}
                    onChange={(e) => set({ price: { ...draft.price, [id]: e.target.value } })}
                  />
                </td>
                <td data-label="10 秒收">{rate == null ? <span className="hh-muted">—</span> : rate === 0 ? "免费" : credits(lineMicros(rate, 10_000_000))}</td>
                <td data-label="开放">
                  {id !== "base" && (
                    <Switch id={`snd-open-${id}`} aria-label={`开放${name}`} checked={isOpen(draft, id)} disabled={rate == null} onChange={(v) => set({ open: { ...draft.open, [id]: v } })} />
                  )}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
      <div className="snd-costs">
        <span>成本单价</span>
        {costInput("generate", "生成")}
        {costInput("split", "拆分每条")}
        <small>只用来估算，用户看不到</small>
      </div>
    </Card>
  );
}

/* ---------------- 用户看到的价格 ---------------- */
function PreviewCard({ draft, dirty }: { draft: Draft; dirty: boolean }) {
  const [action, setAction] = useState<Action>("design");
  const [sec, setSec] = useState("9.96");
  /** null = 跟着已开放的全选 */
  const [picked, setPicked] = useState<Kind[] | null>(null);
  // 拆分不看各类的开关和单价，只看拆分声音那一行
  const can = (id: Kind) => (action === "split" ? isOpen(draft, "split") : isOpen(draft, id));
  const kinds = KINDS.map((k) => k.id).filter((id) => can(id) && (!picked || picked.includes(id)));
  const all = kinds.length > 0 && kinds.length === KINDS.filter((k) => can(k.id)).length;
  const { min, max } = LIMITS[action];
  const n = /^\d{1,3}(\.\d{1,3})?$/.test(sec.trim()) ? Number(sec) : NaN;
  const inRange = n >= min && n <= max;
  const p = inRange ? previewOf(draft, action, kinds, Math.round(n * 1e6)) : null;
  const why = !inRange
    ? `时长要在 ${min}–${max} 秒之间`
    : action === "split" && !isOpen(draft, "split")
      ? "拆分声音还没开放"
      : action === "design" && rateOf(draft.price.base) == null
        ? "先填基础价"
        : !KINDS.some((k) => can(k.id))
          ? "还没有开放的类别"
          : !kinds.length
            ? "至少选一类"
            : "成本单价填得不对";
  return (
    <Card
      title="用户看到的价格"
      className="snd-preview"
      actions={
        <Seg<Action>
          size="sm"
          aria-label="价格预览类型"
          value={action}
          onChange={setAction}
          options={[
            { value: "design", label: "生成" },
            { value: "split", label: "拆分" },
          ]}
        />
      }
    >
      <p className="snd-preview__sec">
        <Input size="sm" inputMode="decimal" aria-label="秒数" value={sec} invalid={!inRange} onChange={(e) => setSec(e.target.value)} /> 秒，{all ? "已开放的类别全选" : `选了 ${kinds.length} 类`}
      </p>
      <div className="snd-kinds" role="group" aria-label="选择类别">
        {KINDS.map(({ id, name }) => (
          <button
            key={id}
            type="button"
            aria-pressed={kinds.includes(id)}
            disabled={!can(id)}
            title={can(id) ? undefined : "没开放"}
            style={{ "--c": `var(--snd-${id})` } as React.CSSProperties}
            onClick={() => setPicked(kinds.includes(id) ? kinds.filter((k) => k !== id) : [...kinds, id])}
          >
            {ICON[id]}
            {name}
          </button>
        ))}
      </div>
      {p ? (
        <>
          <div className="snd-total">{p.totalMicros ? `${creditsShort(p.totalMicros)} 积分` : "免费"}</div>
          <p className="snd-note" title={p.lines.map((l) => `${l.name} ${credits(l.micros)}`).join(" + ")}>
            这一单接口成本约 {p.costYuan.toFixed(2)} 元{action === "design" && kinds.length === 1 && "，只选一类不用拆分"}
          </p>
          <p className="snd-note">没算会员折扣{dirty && "，按还没保存的单价算"}</p>
        </>
      ) : (
        <>
          <div className="snd-total is-none">暂时算不出</div>
          <p className="snd-note">{why}</p>
        </>
      )}
    </Card>
  );
}
