/* 配置发布中心：照搬旧版 loadConfigRelease。GET/POST webmaster/config-release；
 * 预览 {Action:'preview', Revision, Seq, Tester, FeatureID, Plans}，其他动作 {Action, Revision, Seq} 并二次确认 */
import { useCallback, useEffect, useRef, useState } from "react";
import { History, RefreshCw, Rocket, Undo2 } from "lucide-react";
import { Button, Card, Chip, EmptyState, Input, Select, Steps, Textarea, useToast } from "@hh/ui";
import { request } from "@/api/client";
import { CutLockBanner, useCutLock } from "@/components/CutLock";
import { LegacySkillNotice } from "@/components/LegacySkillNotice";
import { useConfirm } from "@/components/kit";
import { fmtTime } from "@/lib/format";
import { DeviceSync } from "@/pages/channels/DeviceSync";

interface Plan {
  FeatureID: string;
  PlanID: string;
  Status?: string;
  Changes?: { field: string; before?: string; after?: string }[];
}
interface ReleaseData {
  Live: { Revision: number; Action: string; Legacy?: boolean; CanRestore?: boolean };
  History: { Seq: number; Action: string; At: string; Actor: string; Tester?: string; FeatureID?: string; Revision?: number }[];
  Preview?: { restricted?: boolean; plans: { name: string; planName: string; rates: { micros: number; unit: string }[] }[] } | null;
  Seq: number;
  Client: { version: string; schema: number; features: string[] };
  Current: Plan[];
  Impact: Plan[] | null;
}
const LABELS: Record<string, string> = { preview: "兼容检查与预览", pilot: "发布到测试账号", pass: "确认测试通过", full: "全量发布", rollback: "撤回灰度或恢复上一版" };
const keyOf = (p: Plan) => p.FeatureID + " " + p.PlanID;

export function ConfigRelease() {
  const toast = useToast();
  const [confirmNode, ask] = useConfirm();
  const lock = useCutLock();
  const [data, setData] = useState<ReleaseData | null>(null);
  const [err, setErr] = useState("");
  const [tester, setTester] = useState("");
  const [scope, setScope] = useState("");
  const [plans, setPlans] = useState("");
  const [edited, setEdited] = useState(false);
  const [busy, setBusy] = useState("");
  const drafts = useRef(new Map<string, string>());
  const draftAll = useRef("");

  const load = useCallback(async () => {
    setErr("");
    try {
      const d = await request<ReleaseData>("/api/v1/webmaster/config-release");
      d.Impact = d.Impact || [];
      setData(d);
      const last = d.History[0];
      const current = d.Current.map(keyOf).join("\n");
      const draft = d.Preview ? d.Impact.filter((p) => p.Status !== "下线").map(keyOf).join("\n") : current;
      draftAll.current = draft;
      drafts.current = new Map();
      const active = d.Preview ? last?.FeatureID || "" : "";
      setScope(active);
      setPlans(draft.split("\n").filter((l) => !active || l.startsWith(active + " ")).join("\n"));
      setTester(last?.Tester || "");
      setEdited(false);
    } catch (e) {
      setErr((e as Error).message);
    }
  }, []);
  useEffect(() => {
    load();
  }, [load]);

  if (!data)
    return (
      <Card padding="md">
        {err ? (
          <EmptyState
            icon={<Rocket />}
            tone="warning"
            title="发布记录没有读到"
            reason={err}
            actions={
              <Button variant="secondary" icon={<RefreshCw />} onClick={load}>
                重新读取
              </Button>
            }
          />
        ) : (
          <p className="hh-muted">正在读取剪辑配置…</p>
        )}
      </Card>
    );
  const { Live: live, History: history, Preview: preview } = data;
  const last = history[0];
  const pilot = ["pilot", "pass"].includes(live.Action);
  const next = preview ? ({ preview: "pilot", pilot: "pass", pass: "full" } as Record<string, string>)[last?.Action] : undefined;
  const current = data.Current.map(keyOf).join("\n");

  const switchScope = (v: string) => {
    drafts.current.set(scope, plans);
    setScope(v);
    setPlans(drafts.current.get(v) ?? draftAll.current.split("\n").filter((l) => !v || l.startsWith(v + " ")).join("\n"));
  };
  const run = async (Action: string) => {
    const json: Record<string, unknown> = { Action, Revision: live.Revision, Seq: data.Seq };
    if (Action === "preview") {
      json.Tester = tester.trim();
      json.FeatureID = scope;
      json.Plans = !plans.trim()
        ? []
        : plans
            .trim()
            .split(/\n+/)
            .map((line) => {
              const [FeatureID, PlanID, extra] = line.trim().split(/\s+/);
              return { FeatureID, PlanID: extra ? "" : PlanID };
            });
    } else if (!(await ask({ title: `确认${LABELS[Action]}？`, body: `当前修订 ${live.Revision}`, confirm: LABELS[Action], tone: Action === "rollback" ? "danger" : "primary" }))) return;
    setBusy(Action);
    try {
      await request("/api/v1/webmaster/config-release", { json });
      await load();
      toast.show({ tone: "success", title: "已完成：" + LABELS[Action] });
    } catch (e) {
      toast.show({ tone: "danger", title: LABELS[Action] + "失败", description: (e as Error).message });
    } finally {
      setBusy("");
    }
  };
  const stepIndex = !preview ? 0 : ({ preview: 1, pilot: 2, pass: 3 } as Record<string, number>)[last?.Action] ?? 0;

  return (
    <>
      <CutLockBanner />
      <LegacySkillNotice />
      <Card
        padding="md"
        title={`剪辑配置 · 修订 ${live.Revision}`}
        icon={<Rocket />}
        subtitle={`正式范围 · ${live.Legacy ? "沿用旧目录" : current || "全部下线"} ｜ 客户端 ${data.Client.version} · 协议 ${data.Client.schema}`}
        actions={
          <Button size="sm" variant="secondary" icon={<RefreshCw />} onClick={load}>
            刷新
          </Button>
        }
      >
        <p className="hh-muted">仅影响有权限的剪辑用户。已确认任务保留原快照，发布后未确认报价需要重新获取。</p>
        <Steps
          current={stepIndex}
          items={[
            { key: "preview", title: "兼容检查与预览" },
            { key: "pilot", title: "发布到测试账号" },
            { key: "pass", title: "确认测试通过" },
            { key: "full", title: "全量发布" },
          ]}
        />
        {!pilot && (
          <div className="u6-form2 u6-mt">
            <label className="u6-field">
              <span>测试账号用户 ID</span>
              <Input
                disabled={!!lock}
                value={tester}
                onChange={(e) => {
                  setTester(e.target.value);
                  setEdited(true);
                }}
              />
            </label>
            <label className="u6-field">
              <span>发布范围</span>
              <Select value={scope} disabled={!!lock} onChange={switchScope} options={[{ value: "", label: "完整清单" }, ...data.Client.features.map((id) => ({ value: id, label: id }))]} />
            </label>
            <label className="u6-field is-wide">
              <span>方案清单</span>
              <Textarea
                rows={5}
                readOnly={!!lock}
                value={plans}
                placeholder="cut.title talk-clear"
                onChange={(e) => {
                  setPlans(e.target.value);
                  setEdited(true);
                }}
              />
              <small className="hh-muted">{scope ? `仅更新 ${scope}，其他功能保持正式快照。清空将下线该功能。` : "每行填写功能 ID 和方案 ID，空格分隔。省略的线上方案将下线。"}</small>
            </label>
          </div>
        )}
        {preview && (
          <div className="u6-preview">
            <h3>兼容检查通过 · 测试账号 {last?.Tester}</h3>
            <p>{preview.restricted ? "账号无权限" : "可见方案 " + preview.plans.length} · 灰度仅对该账号生效，请在剪辑端同步并核对后验收。</p>
            {preview.plans.map((p, i) => (
              <p key={i}>
                {p.name} / {p.planName} · {p.rates.map((r) => r.micros / 1e6 + " 积分/" + r.unit).join("、")}
              </p>
            ))}
            <h3>相对正式版的影响与差异</h3>
            {(data.Impact || []).map((p) => (
              <details key={keyOf(p)}>
                <summary>
                  {p.Status} · {keyOf(p)}（{p.Changes?.length || 0}）
                </summary>
                {(p.Changes || []).map((c, i) => (
                  <p key={i} className="u6-wrap">
                    {c.field}　{c.before || "无"} → {c.after || "无"}
                  </p>
                ))}
              </details>
            ))}
          </div>
        )}
        <div className="u6-row u6-mt">
          {!pilot && (
            <Button variant={next ? "secondary" : "primary"} loading={busy === "preview"} disabled={!!lock} title={lock || undefined} onClick={() => run("preview")}>
              {LABELS.preview}
            </Button>
          )}
          {next && (
            <Button variant="primary" loading={busy === next} disabled={!!lock || (next === "pilot" && edited)} onClick={() => run(next)} title={lock || (next === "pilot" && edited ? "输入已修改，请重新预览" : undefined)}>
              {LABELS[next]}
            </Button>
          )}
          {(pilot || live.CanRestore) && (
            <Button variant="danger" icon={<Undo2 />} loading={busy === "rollback"} disabled={!!lock} title={lock || undefined} onClick={() => run("rollback")}>
              {LABELS.rollback}
            </Button>
          )}
        </div>
      </Card>
      <Card padding="md" title="最近 50 次发布操作" icon={<History />}>
        {history.length === 0 ? (
          <p className="hh-muted">还没有发布记录：完成一次「兼容检查与预览」后会出现在这里。</p>
        ) : (
          history.map((e) => (
            <details key={e.Seq} className="u6-hist">
              <summary>
                <Chip size="sm" tone={e.Action === "rollback" ? "danger" : e.Action === "full" ? "success" : "info"}>
                  #{e.Seq} · {LABELS[e.Action] || e.Action}
                </Chip>
                {fmtTime(e.At)} · 操作人 {e.Actor}
              </summary>
              <pre className="u6-pre">{JSON.stringify(e, null, 2)}</pre>
            </details>
          ))
        )}
      </Card>
      <DeviceSync />
      {confirmNode}
    </>
  );
}
