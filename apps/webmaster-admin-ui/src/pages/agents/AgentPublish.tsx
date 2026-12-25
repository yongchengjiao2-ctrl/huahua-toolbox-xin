/* 发布更新：预览 → 灰度 → 同步 → 验收 → 全量，一条向导。沿用配置发布中心的接口和顺序，不跳过任何一步 */
import { useCallback, useEffect, useRef, useState } from "react";
import { RefreshCw, Rocket, Undo2 } from "lucide-react";
import { Button, Card, Chip, Input, Steps, useToast } from "@hh/ui";
import { request } from "@/api/client";
import { useCutLock } from "@/components/CutLock";
import { useConfirm } from "@/components/kit";
import { fmtTime } from "@/lib/format";
import { useApp } from "@/store/app";
import { useAuth } from "@/store/auth";
import { FEATURE, STATUS, modelText, priceText, type AgentSkill, type Pricing } from "./data";

const PATH = "/api/v1/webmaster/config-release";
interface Impact {
  FeatureID: string;
  PlanID: string;
  Status: string;
  Changes?: { field: string; before?: string; after?: string }[] | null;
}
interface Event {
  Seq: number;
  Revision: number;
  Action: string;
  Actor: string;
  Tester?: string;
  FeatureID?: string;
  At: string;
}
interface Center {
  Live: { Revision: number; Action: string; FeatureID?: string; Tester?: string; CanRestore?: boolean };
  History: Event[];
  Seq: number;
  Current: { FeatureID: string; PlanID: string }[];
  Impact: Impact[] | null;
  DraftImpact: Impact[] | null;
  Preview?: { restricted?: boolean; plans: { featureId: string }[] } | null;
  PilotChecked: boolean;
  PilotReceipt: boolean;
  PilotDevices: { device: string; client: string; online: boolean; matched: boolean; failure?: string; seen: string }[] | null;
  DraftChanged: boolean;
  PreviewStale: boolean;
  DraftError: string;
}
interface Person {
  id: string;
  username: string;
  displayName: string;
}
type Stage = "blocked" | "error" | "empty" | "preview" | "pilot" | "stale" | "sync" | "pass" | "full" | "done";
const STEP: Record<Stage, number> = { blocked: 0, error: 0, empty: 0, preview: 0, stale: 1, pilot: 1, sync: 2, pass: 3, full: 4, done: 5 };

/** 与功能编辑器里的发布面板同一套判断，另把「灰度后又改了草稿」单独说明 */
const visible = (p: Impact) => p.FeatureID === FEATURE && p.Status !== "保留" && !(p.Status === "变更" && (p.Changes || []).every((c) => c.field.endsWith("渠道版本")));

function stageOf(d: Center): Stage {
  const last = d.History?.[0];
  const pilot = ["pilot", "pass"].includes(d.Live.Action);
  const mine = last?.FeatureID === FEATURE && last.Revision === d.Live.Revision && !!d.Preview && ["preview", "pilot", "pass"].includes(last.Action);
  if (pilot && !mine) return "blocked";
  if (pilot) return d.PreviewStale ? "stale" : last.Action === "pass" ? "full" : d.PilotChecked && d.PilotReceipt ? "pass" : "sync";
  if (d.DraftError) return "error";
  // 只填了成本价等渠道资料时，剪辑端看到的内容没有变，不用再发
  const same = !d.DraftChanged || !(d.DraftImpact || []).some(visible);
  if (same && !(mine && !d.PreviewStale)) return d.Current.some((p) => p.FeatureID === FEATURE) ? "done" : "empty";
  return mine && !d.PreviewStale ? "pilot" : "preview";
}

export function AgentPublish({ items, reload, edit }: { items: AgentSkill[]; reload: () => Promise<void>; edit: (id: string) => void }) {
  const toast = useToast();
  const role = useAuth((s) => s.role);
  const user = useAuth((s) => s.user);
  const goSub = useApp((s) => s.goSub);
  const [confirmNode, ask] = useConfirm();
  const [data, setData] = useState<Center | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState("");
  const [tester, setTester] = useState<Person | null>(null);
  const seq = useRef(0);
  const lock = useCutLock();

  const load = useCallback(async () => {
    const n = ++seq.current;
    try {
      const d = await request<Center>(PATH, { query: { featureId: FEATURE } });
      if (n !== seq.current) return;
      setData(d);
      setError("");
    } catch (e) {
      if (n === seq.current) setError((e as Error).message);
    }
  }, []);
  useEffect(() => {
    load();
  }, [load]);
  const stage = data ? stageOf(data) : "empty";
  // 等同步时每 5 秒看一次回执
  useEffect(() => {
    if (stage !== "sync" || lock) return;
    const t = setInterval(() => !document.hidden && load(), 5000);
    return () => clearInterval(t);
  }, [stage, load, lock]);

  if (!data) return <Card padding="md">{error ? <p className="adm-error">读取发布状态失败：{error}</p> : <p className="hh-muted">正在读取发布状态…</p>}</Card>;

  const { Live: live, History: history } = data;
  const last = history[0];
  const pilot = ["pilot", "pass"].includes(live.Action);
  const selected = items.filter((v) => v.selected && v.enabled);
  const person: Person | null = tester || (user ? { id: user.id, username: user.username, displayName: user.displayName || user.username } : null);
  const testerName = (id?: string) => (id && id === user?.id ? user.displayName || user.username : id) || "测试账号";
  const name = (id: string) => items.find((v) => v.id === id)?.name || id;
  const impact = ((stage === "preview" || stage === "error" ? data.DraftImpact : data.Impact) || []).filter(visible);
  const broken = selected.filter((v) => v.issue);

  const act = async (Action: "preview" | "pilot" | "pass" | "full" | "rollback") => {
    const label = { preview: "预览", pilot: "开始灰度", pass: "验收通过", full: "发布给所有用户", rollback: pilot ? "撤回灰度" : "恢复上一版" }[Action];
    const body: Record<string, unknown> = { Action, FeatureID: FEATURE, Revision: live.Revision, Seq: data.Seq, Tester: last?.Tester || "" };
    if (Action === "preview") {
      if (!person?.id) return toast.show({ tone: "warning", title: "请先选测试账号" });
      if (!selected.length && !(await ask({ title: "把全部 Agent Skill 下线？", body: "现在没有任何 Skill 设为在剪辑端提供。全量发布后，剪辑端的对话将没有 Skill 可选。", confirm: "继续预览", tone: "danger" }))) return;
      Object.assign(body, { Tester: person.id, RequireReceipt: true, Plans: selected.map((v) => ({ FeatureID: FEATURE, PlanID: v.id })) });
    } else {
      const say = {
        pilot: { title: "开始灰度？", body: `只有测试账号「${testerName(last?.Tester)}」会看到这次更新，其他用户不受影响。` },
        pass: { title: "确认验收通过？", body: "请先在剪辑端实际试过，再确认。", consent: `我已用「${testerName(last?.Tester)}」在剪辑端核对过 Skill、价格和效果` },
        full: { title: "发布给所有用户？", body: `将把 ${selected.length} 个 Agent Skill 发布给所有有剪辑权限的用户。其他功能不变，已确认的任务仍按原来的版本执行。` },
        rollback: pilot ? { title: "撤回这次灰度？", body: "测试账号回到正式版，正式版不变。草稿保留，可以改完再发。" } : { title: "恢复上一版？", body: "整份剪辑配置都会回到上一版，其他功能也可能受影响。" },
      }[Action];
      if (!(await ask({ ...say, confirm: label, tone: Action === "rollback" ? "danger" : "primary" }))) return;
    }
    setBusy(Action);
    try {
      await request(PATH, { json: body });
      toast.show({ tone: "success", title: { preview: "预览通过", pilot: "灰度已开始", pass: "已验收", full: "已发布给所有用户", rollback: pilot ? "灰度已撤回" : "已恢复上一版" }[Action] });
    } catch (e) {
      toast.show({ tone: "danger", title: label + "失败", description: (e as Error).message });
    } finally {
      setBusy("");
      await Promise.all([load(), reload()]);
    }
  };

  const device = data.PilotDevices || [];
  const failed = device.find((d) => d.failure);
  const now: Record<Stage, [string, string, string]> = {
    blocked: ["另一个功能正在灰度，同一时间只能灰度一个", "发布的人", "到「系统与审计 → 配置发布中心」完成或撤回那次灰度"],
    error: [broken.length ? `${broken.map((v) => `「${v.name}」${v.issue}`).join("；")}` : data.DraftError, "你", "补全后再预览；暂时不想发布的，关掉「在剪辑端提供」"],
    empty: ["还没有可以发布的 Skill", "你", "打开一个 Skill，选模型、填价格并保存"],
    preview: ["草稿有修改，还没预览", "你", "选一个测试账号，点「预览」。预览只检查配置，不影响任何用户"],
    pilot: ["预览通过，还没有任何人看到更新", "你", "核对下面的变化，点「开始灰度」"],
    stale: ["灰度以后草稿又改过，测试的不是最新内容", "你", "撤回灰度，再重新预览"],
    sync: [failed ? `测试账号的剪辑端同步失败：${{ network: "连接中断", server: "配置服务不可用", auth: "登录失效", cache: "缓存写入失败", invalid: "配置校验失败" }[failed.failure!] || "原因未知"}` : "等测试账号的剪辑端收到更新", `测试账号「${testerName(last?.Tester)}」`, "登录花花剪辑并保持打开，会自动同步。这里每 5 秒检查一次"],
    pass: ["剪辑端已收到更新，还没验收", `测试账号「${testerName(last?.Tester)}」先试用，再由你确认`, "在剪辑端选用新 Skill 走一遍，没问题就点「验收通过」"],
    full: ["验收已通过，其他用户还看不到", "你", "点「发布给所有用户」"],
    done: ["已经发布完，剪辑端用的就是最新版", "不用再做什么", "以后改了 Skill，再回到这里发布一次"],
  };
  const [stuck, who, what] = lock ? ["云端 AI 已关闭，发布已停用", "不用做什么", "下面保留关闭前的发布状态，供查看"] : now[stage];

  return (
    <>
      <Card
        padding="md"
        title="发布更新"
        icon={<Rocket />}
        subtitle={lock ? "云端 AI 关闭期间不能发布" : "保存只改草稿。走完这 5 步，剪辑端才会换成新版。"}
        actions={
          <Button size="sm" variant="ghost" icon={<RefreshCw />} onClick={() => Promise.all([load(), reload()])}>
            刷新
          </Button>
        }
      >
        <Steps
          current={STEP[stage]}
          items={[
            { key: "preview", title: "预览", description: "检查能不能发", error: stage === "error" || stage === "blocked" },
            { key: "pilot", title: "灰度", description: "只给测试账号", error: stage === "stale" },
            { key: "sync", title: "同步", description: "剪辑端收到更新", error: stage === "sync" && !!failed },
            { key: "pass", title: "验收", description: "测试账号试用" },
            { key: "full", title: "全量", description: "发布给所有用户" },
          ]}
        />
        <div className="ag-now" role="status">
          <div>
            <small>{stage === "done" || lock ? "现在" : "现在卡在"}</small>
            <p>
              <b>{stuck}</b>
            </p>
          </div>
          <div>
            <small>下一步谁来做</small>
            <p>{who}</p>
          </div>
          <div>
            <small>做什么</small>
            <p>{what}</p>
          </div>
        </div>
        {stage === "preview" && !lock && <TesterPicker person={person} pick={setTester} canSearch={role === "super"} />}
        {stage === "sync" && device.length > 0 && (
          <p className="hh-muted">{device.map((d) => `${d.online ? "在线" : "离线"} · 客户端 ${d.client} · ${d.matched ? "已同步" : d.failure ? "同步失败" : "还是旧版"} · ${fmtTime(d.seen)}`).join("；")}</p>
        )}
        <div className="u6-row u6-mt">
          {stage === "preview" && (
            <Button variant="primary" loading={busy === "preview"} disabled={!!lock} title={lock || undefined} onClick={() => act("preview")}>
              预览
            </Button>
          )}
          {stage === "pilot" && (
            <Button variant="primary" loading={busy === "pilot"} disabled={!!lock} title={lock || undefined} onClick={() => act("pilot")}>
              开始灰度
            </Button>
          )}
          {stage === "sync" && (
            <Button variant="primary" disabled>
              等待同步…
            </Button>
          )}
          {stage === "pass" && (
            <Button variant="primary" loading={busy === "pass"} disabled={!!lock} title={lock || undefined} onClick={() => act("pass")}>
              验收通过
            </Button>
          )}
          {stage === "full" && (
            <Button variant="primary" loading={busy === "full"} disabled={!!lock} title={lock || undefined} onClick={() => act("full")}>
              发布给所有用户
            </Button>
          )}
          {!lock && (stage === "error" || stage === "empty") && (
            <Button variant="primary" onClick={() => edit(broken[0]?.id || items[0]?.id || "new")}>
              {broken[0] ? `去补全「${broken[0].name}」` : "去设置 Skill"}
            </Button>
          )}
          {!lock && stage === "blocked" && (
            <Button variant="primary" onClick={() => goSub("system", "release")}>
              去配置发布中心
            </Button>
          )}
          {pilot && stage !== "blocked" && (
            <Button variant={stage === "stale" ? "primary" : "danger"} icon={<Undo2 />} loading={busy === "rollback"} disabled={!!lock} title={lock || undefined} onClick={() => act("rollback")}>
              撤回灰度
            </Button>
          )}
          {!pilot && live.CanRestore && (
            <Button variant="danger" icon={<Undo2 />} loading={busy === "rollback"} disabled={!!lock} title={lock || undefined} onClick={() => act("rollback")}>
              恢复上一版
            </Button>
          )}
        </div>
      </Card>
      {stage !== "blocked" && impact.length > 0 && (
        <Card padding="md" title={lock ? `${impact.length} 个 Skill 有没发布的修改` : `这次会变的 ${impact.length} 个 Skill`} subtitle="和最近一次发布的版本相比">
          <div className="ag-diff">
            {impact.map((p) => {
              const v = items.find((x) => x.id === p.PlanID);
              return (
                <details key={p.PlanID}>
                  <summary>
                    <Chip size="sm" tone={p.Status === "下线" ? "danger" : p.Status === "新增" ? "success" : "warning"}>
                      {p.Status}
                    </Chip>{" "}
                    <b>{name(p.PlanID)}</b>
                    {v && p.Status !== "下线" && ` · ${priceText(v)} · ${modelText(v)}`}
                  </summary>
                  {describe(p).map((line, i) => (
                    <p key={i}>{line}</p>
                  ))}
                </details>
              );
            })}
          </div>
        </Card>
      )}
      <Card padding="md" title={lock ? "关闭前发布过的 Skill" : "剪辑端现在能选的 Skill"}>
        <div className="u6-row">
          {items.filter((v) => v.publishedVersion).map((v) => (
            <Chip key={v.id} tone={STATUS[v.status].tone} dot>
              {v.name} · 第 {v.publishedVersion} 版
            </Chip>
          ))}
          {!items.some((v) => v.publishedVersion) && <span className="hh-muted">{lock ? "没有发布过。" : "还没有。完成第一次全量发布后，用户才能选用。"}</span>}
        </div>
        {history.length > 0 && (
          <details className="u6-fold u6-mt">
            <summary>最近的发布记录</summary>
            {history
              .filter((e) => e.FeatureID === FEATURE || !e.FeatureID)
              .slice(0, 10)
              .map((e) => (
                <p key={e.Seq} className="hh-muted">
                  {fmtTime(e.At)} · {{ preview: "预览", pilot: "开始灰度", pass: "验收通过", full: "全量发布", rollback: "撤回或恢复" }[e.Action] || "其他操作"}
                </p>
              ))}
          </details>
        )}
      </Card>
      {confirmNode}
    </>
  );
}

/** 只说站长看得懂的变化；正文、步骤等内部字段合成一句 */
function describe(p: Impact): string[] {
  if (p.Status === "新增") return ["剪辑端会多出这个 Skill。"];
  if (p.Status === "下线") return ["剪辑端不再显示这个 Skill。"];
  const parse = (v?: string) => {
    try {
      return v ? JSON.parse(v) : undefined;
    } catch {
      return v;
    }
  };
  const lines: string[] = [];
  let other = false;
  for (const c of p.Changes || []) {
    const [a, b] = [parse(c.before), parse(c.after)];
    if (c.field === "方案定价") lines.push(`价格：${priceText({ pricing: a as Pricing, bound: !!a })} → ${priceText({ pricing: b as Pricing, bound: !!b })}`);
    else if (c.field.endsWith("可用工具")) lines.push(`可用工具：${a || "无"} → ${b || "无"}`);
    else if (c.field.endsWith("主服务 · 模型")) lines.push(`模型：${a || "无"} → ${b || "无"}`);
    else if (c.field === "说明") lines.push(`说明：${a || "无"} → ${b || "无"}`);
    else if (c.field === "方案" && a?.name !== b?.name) lines.push(`名称：${a?.name || "无"} → ${b?.name || "无"}`);
    else if (c.field.endsWith("正文摘要")) lines.push("正文有修改");
    else other = true;
  }
  if (other || !lines.length) lines.push("渠道、排序或版本号等设置有更新");
  return lines;
}

function TesterPicker({ person, pick, canSearch }: { person: Person | null; pick: (p: Person | null) => void; canSearch: boolean }) {
  const [q, setQ] = useState("");
  const [rows, setRows] = useState<Person[] | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    const text = q.trim();
    if (!text || !canSearch) return setRows(null);
    let off = false;
    const t = setTimeout(() => {
      request<{ items: Person[] }>("/api/v1/cut/admin/runtime-users", { query: { q: text } }).then(
        (r) => {
          if (!off) {
            setRows(r.items || []);
            setError("");
          }
        },
        (e) => !off && setError((e as Error).message),
      );
    }, 250);
    return () => {
      off = true;
      clearTimeout(t);
    };
  }, [q, canSearch]);
  return (
    <div className="ag-two">
      <label className="ag-tester">
        <span>测试账号</span>
        <Input
          value={q}
          placeholder={canSearch ? "搜索用户名或昵称，换一个测试账号" : "粘贴测试账号的用户 ID"}
          onChange={(e) => {
            setQ(e.target.value);
            if (!canSearch) pick(e.target.value.trim() ? { id: e.target.value.trim(), username: e.target.value.trim(), displayName: e.target.value.trim() } : null);
          }}
        />
        {error && <small className="adm-error">搜索失败：{error}</small>}
        {rows && (
          <div className="ag-people">
            {rows.map((r) => (
              <Button
                key={r.id}
                size="sm"
                variant="ghost"
                onClick={() => {
                  pick(r);
                  setQ("");
                }}
              >
                {[r.displayName, r.username].filter(Boolean).join(" · ")}
              </Button>
            ))}
            {!rows.length && <small>没有找到这个账号</small>}
          </div>
        )}
      </label>
      <p className="ag-tester">
        <span>已选</span>
        <b>{person ? person.displayName || person.username : "还没选"}</b>
        <small>这个账号要能登录花花剪辑</small>
      </p>
    </div>
  );
}
