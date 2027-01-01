/* Agent Skill（AE-02）：列表与编辑 · 发布更新 · 任务与成本 */
import "./agents.css";
import { useCallback, useEffect, useState } from "react";
import { ClipboardCheck, Eye, Pencil, Plus, RefreshCw, Rocket, Sparkles, TriangleAlert } from "lucide-react";
import { Button, Card, Chip, EmptyState, Table, useToast, type Column } from "@hh/ui";
import { useCutLock } from "@/components/CutLock";
import { LegacySkillNotice } from "@/components/LegacySkillNotice";
import { DialogCatalog } from "@/components/DialogCatalog";
import { PageHeader } from "@/components/PageHeader";
import { NoAccess, SubTabs, useSubTab } from "@/components/kit";
import { AgentSetup } from "./AgentSetup";
import { canSee } from "@/access";
import { useApp } from "@/store/app";
import { useAuth } from "@/store/auth";
import { AgentEditor } from "./AgentEditor";
import { AgentPublish } from "./AgentPublish";
import { AgentTasks } from "./AgentTasks";
import { CheckDialog } from "./Checks";
import { STATUS, costText, addPresets, loadAgents, modelText, money, priceText, type AgentPage, type AgentSkill, type Tool } from "./data";

const TABS = [
  { value: "skills", label: "Skill" },
  { value: "publish", label: "发布更新" },
  { value: "tasks", label: "任务与成本" },
];

export function AgentsPage() {
  const dialog = !!useCutLock();
  const t = useSubTab("agents", dialog ? TABS.filter(v => v.value !== "publish") : TABS);
  const catalog = dialog && t.current === "skills";
  const role = useAuth((s) => s.role);
  const [data, setData] = useState<AgentPage | null>(null);
  const [error, setError] = useState("");
  const load = useCallback(async () => {
    try {
      setData(await loadAgents());
      setError("");
    } catch (e) {
      setError((e as Error).message);
    }
  }, []);
  useEffect(() => {
    if (t.allowed && !catalog) void load();
  }, [load, t.allowed, catalog]);

  const label = TABS.find((x) => x.value === t.current)!.label;
  return (
    <div className="adm-page">
      <PageHeader title="Agent Skill" subtitle={dialog ? "花花剪辑 · 对话改片内置技能" : "花花剪辑 Agent 的 Skill、可用工具、价格与发布"} actions={<SubTabs label="Agent Skill 分栏" tabs={t.visible} value={t.current} onChange={(v) => t.set(v)} />} />
      {!t.allowed ? (
        <NoAccess page="agents" sub={t.current} label={label} />
      ) : catalog ? (
        <DialogCatalog skills />
      ) : !data ? (
        <Card padding="md">
          {error ? (
            <EmptyState
              icon={<TriangleAlert />}
              tone="danger"
              title="读取失败"
              reason={error}
              actions={
                <Button variant="secondary" onClick={load}>
                  重新读取
                </Button>
              }
            />
          ) : (
            <p className="hh-muted">正在读取 Agent Skill…</p>
          )}
        </Card>
      ) : t.current === "publish" ? (
        <>
          <LegacySkillNotice />
          <AgentPublish items={data.items} reload={load} edit={(id) => t.set("skills", [id])} />
        </>
      ) : t.current === "tasks" ? (
        <AgentTasks data={data} reload={load} canStop={!dialog && (role === "super" || role === "ai")} />
      ) : (
        <>
          <LegacySkillNotice />
          <SkillList data={data} reload={load} openId={t.args[0]} open={(id) => t.replaceArgs(id ? [id] : [])} publish={() => t.set("publish")} />
        </>
      )}
    </div>
  );
}

function SkillList({ data, reload, openId, open, publish }: { data: AgentPage; reload: () => Promise<void>; openId?: string; open: (id: string) => void; publish: () => void }) {
  const role = useAuth((s) => s.role);
  const go = useApp((s) => s.goSub);
  const lock = useCutLock();
  const canEdit = role === "super" || role === "ai";
  const canPublish = canSee(role, "agents", "publish");
  const [checking, setChecking] = useState<AgentSkill | null>(null);
  const [setup, setSetup] = useState(false);
  const toast = useToast();
  const [adding, setAdding] = useState(false);
  const add = async () => {
    setAdding(true);
    try {
      await addPresets();
      await reload();
    } catch (e) {
      toast.show({ tone: "danger", title: "没有补上", description: (e as Error).message });
    } finally {
      setAdding(false);
    }
  };
  const bare = data.items.filter((v) => !v.bound && v.preset && v.enabled);
  const pending = data.items.filter((v) => v.status === "changed" || (v.status === "draft" && v.bound && v.selected));
  const pilots = data.items.filter((v) => v.status === "pilot");

  const columns: Column<AgentSkill>[] = [
    {
      key: "name",
      title: "Skill",
      render: (v) => (
        <div className="ag-name">
          <b>{v.name}</b>
          <small>{v.summary || "没有说明"}</small>
        </div>
      ),
    },
    {
      key: "status",
      title: "状态",
      render: (v) => (
        <div className="ag-cell">
          <span>
            <Chip size="sm" dot tone={STATUS[v.status].tone}>
              {STATUS[v.status].label}
            </Chip>
          </span>
          {!v.enabled || (!v.selected && v.bound) ? <small className="is-warn">已停用，发布后剪辑端不再显示</small> : v.issue ? <small className="is-warn">{v.issue}</small> : null}
        </div>
      ),
    },
    { key: "tools", title: "用到的功能", render: (v) => <Tools names={v.tools} all={data.tools} legacy={v.legacyTools} /> },
    {
      key: "apis",
      title: "调用的 API",
      render: (v) => (
        <div className="ag-cell">
          {v.apis.map((a) => (
            <span key={a.path}>
              <code>{a.path}</code>
              <small className="u6-sub">{a.label}</small>
            </span>
          ))}
        </div>
      ),
    },
    {
      key: "model",
      title: "模型",
      render: (v) =>
        v.bound ? (
          <div className="ag-cell">
            <span className="u6-wrap" title={v.model}>
              {modelText(v)}
            </span>
            <small>{v.channel}</small>
          </div>
        ) : (
          <span className="hh-muted">还没有选</span>
        ),
    },
    { key: "price", title: "价格", render: (v) => <PriceCell v={v} /> },
    { key: "cost", title: "平均成本", render: (v) => <AverageCost v={v} /> },
    {
      key: "act",
      title: "",
      align: "right",
      render: (v) => (
        <div className="ag-acts">
          <Button size="sm" variant="ghost" icon={<ClipboardCheck />} onClick={() => setChecking(v)} disabled={!canEdit} title={canEdit ? "只检查配置，不调用模型" : "需要 AI 岗位"}>
            检查
          </Button>
          <Button size="sm" variant="secondary" icon={lock ? <Eye /> : <Pencil />} onClick={() => open(v.id)} disabled={!canEdit} title={canEdit ? undefined : "需要 AI 岗位"}>
            {lock ? "查看" : "编辑"}
          </Button>
        </div>
      ),
    },
  ];

  return (
    <>
      {canEdit && !lock && !!data.newPresets?.length && (
        <div className="ag-banner is-plain" role="status">
          <span>
            <b>新版自带了「{data.newPresets.join("」「")}」。</b>补上以后再选模型和价格，现有的 Skill 不会变。
          </span>
          <Button size="sm" variant="primary" loading={adding} onClick={add}>
            一键补上
          </Button>
        </div>
      )}
      {canEdit && !lock && bare.length > 0 && (
        <div className="ag-banner is-plain" role="status">
          <span>
            <b>{bare.length > 1 ? `${bare.length} 个 Skill` : `「${bare[0].name}」`} 还没有选模型。</b>可以一次选好模型、{bare.length > 1 ? "各自" : ""}定价，之后再{bare.length > 1 ? "分别" : ""}改。
          </span>
          <Button size="sm" variant="primary" onClick={() => setSetup(true)}>
            一次设好
          </Button>
        </div>
      )}
      {setup && <AgentSetup items={bare} close={() => setSetup(false)} saved={reload} goChannels={() => go("channels", "channels")} />}
      {!lock && (pending.length > 0 || pilots.length > 0) && (
        <div className="ag-banner" role="status">
          <span>
            {pilots.length > 0 ? `${pilots.map((v) => v.name).join("、")} 正在灰度，只有测试账号能看到。` : `${pending.map((v) => v.name).join("、")} ${pending.some((v) => v.publishedVersion) ? "改过还没发布，剪辑端仍是旧版。" : "还没发布，剪辑端看不到。"}`}
            {!canPublish && "请发布岗位的同事完成发布。"}
          </span>
          {canPublish && (
            <Button size="sm" variant="primary" icon={<Rocket />} onClick={publish}>
              {pilots.length ? "继续发布" : "发布更新"}
            </Button>
          )}
        </div>
      )}
      <Card
        padding="none"
        title="Skill 列表"
        icon={<Sparkles />}
        subtitle="发布了几个，剪辑端对话框就能选几个。平均成本含失败和取消的任务。"
        actions={
          <>
            <Button size="sm" variant="ghost" icon={<RefreshCw />} onClick={reload}>
              刷新
            </Button>
            {canEdit && (
              <Button size="sm" variant="secondary" icon={<Plus />} disabled={!!lock} title={lock || undefined} onClick={() => open("new")}>
                新建 Skill
              </Button>
            )}
          </>
        }
      >
        <Table
          columns={columns}
          rows={data.items}
          rowKey={(v) => v.id}
          minWidth={1120}
          aria-label="Agent Skill"
          empty={
            <EmptyState
              icon={<Sparkles />}
              title="没有 Agent Skill"
              reason="预置的 Skill 都删掉了。可以新建一个，写清工作流程并勾选可用工具。"
              actions={
                <Button variant="secondary" onClick={() => open("new")} disabled={!canEdit || !!lock} title={lock || undefined}>
                  新建 Skill
                </Button>
              }
            />
          }
        />
      </Card>
      {openId && canEdit && !(lock && openId === "new") && (
        <AgentEditor
          key={openId}
          id={openId}
          data={data}
          close={() => open("")}
          saved={reload}
          publish={canPublish ? publish : undefined}
          goChannels={() => go("channels", "channels")}
        />
      )}
      {checking && <CheckDialog id={checking.id} name={checking.name} close={() => setChecking(null)} />}
    </>
  );
}

function Tools({ names, all, legacy }: { names: string[]; all: Tool[]; legacy: boolean }) {
  const crafts = [...new Set(all.map((t) => t.craft))].map((craft) => [craft, all.filter((t) => t.craft === craft && names.includes(t.name) && t.name !== "submit_plan")] as const).filter(([, list]) => list.length);
  return (
    <div className="ag-tools">
      {crafts.map(([craft, list]) => (
        <span key={craft}>
          <b>{craft}</b>
          {list.map((t) => t.label).join("、")}
        </span>
      ))}
      {legacy && <small className="hh-muted">没有设置，按旧版 10 种动作</small>}
    </div>
  );
}

function PriceCell({ v }: { v: AgentSkill }) {
  const [price, note] = priceText(v).replace("）", "").split("（");
  return (
    <div className="ag-cell">
      <span className="ag-nowrap">{price}</span>
      {note && <small className="ag-nowrap">{note}</small>}
    </div>
  );
}

function AverageCost({ v }: { v: AgentSkill }) {
  const u = v.usage;
  if (!u.tasks)
    return (
      <div className="ag-cell">
        <span className="hh-muted">还没有任务</span>
        {v.bound && !v.costKnown && <small className="is-warn">未填成本价</small>}
      </div>
    );
  const per = (n: number) => (n / u.tasks).toLocaleString("zh-CN", { maximumFractionDigits: 1 });
  return (
    <div className="ag-cell">
      <span>{u.unpricedCalls >= u.calls ? "未填成本价" : costText(u.costMicros / u.tasks, u.calls, u.unpricedCalls) + "/次"}</span>
      <small>
        调用 {per(u.calls)} 次 · 看图 {per(u.images)} 张
      </small>
      <small>
        {u.tasks} 个任务，完成 {u.applied} 个
      </small>
      {u.unpaidTasks > 0 && u.unpaidCostMicros > 0 && <small className="is-warn">没完成的 {u.unpaidTasks} 个花了 {money(u.unpaidCostMicros)}</small>}
    </div>
  );
}
