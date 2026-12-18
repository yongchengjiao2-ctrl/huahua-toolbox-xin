import { useState, useEffect } from "react";
import { planPrice } from "./releasePrice";
import { create } from "zustand";
import type { EditAction, AgentTurn, PlanQuote, ExecutionPreview, CutProgress } from "@/lib/api";
import type { AICatalog, Project } from "@/lib/types";

type QuoteAPI = Pick<typeof import("@/lib/api").api, "taskQuote" | "taskConfirm" | "runPublished" | "applyPublished" | "taskProgress" | "cancelPublished" | "previewPublished">;

export function PublishedPlans({ catalog, project, api, owner, refresh }: { refresh?: () => Promise<void>; owner?: string; catalog: AICatalog; project?: Project; api: QuoteAPI }) {
  const { release } = catalog;
  if (!release) return project && owner ? <ConfirmedTasks api={api} projectId={project.id} owner={owner} /> : null;
  return (
    <section aria-label="已发布方案">
      {project && <ConfirmedTasks owner={owner} api={api} projectId={project.id} catalog={catalog} project={project} />}
      <div className="subhead" aria-live="polite">
        剪辑方案 · {catalog.configOffline ? "离线缓存" : release.revision ? "当前版本" : "发布清单"} {release.revision || ""}
        {refresh && <button type="button" className="btn ghost" onClick={refresh}>刷新方案</button>}
      </div>
      {!release.plans.length && <div className="cap-note">{release.restricted ? "当前账号或应用暂不可用" : catalog.configOffline ? "暂时无法同步，重连后自动更新" : !release.version ? "正在同步发布清单…" : "当前版本暂无兼容方案"}</div>}
      {release.plans.filter(p=>!("selected" in p&&p.selected===false)).map(plan => (
        <details className="cap" key={[owner, release.version, plan.hash, !!catalog.configOffline, !!catalog.billingLocked].join(":")} data-feature-id={plan.featureId} data-plan-id={plan.planId}>
          <summary style={{cursor: "pointer"}}>{plan.name} · {plan.planName}
            <small> · 参考 {planPrice(plan)}</small>
          </summary>
          <div className="cap-note">{plan.summary}</div>
          <div className="cap-note">方案参考价 · 最终以确认报价为准</div>
          {!("pricing" in plan && plan.pricing) && plan.rates.map((rate, i) => <div key={i} className="cap-note">步骤 {i+1} · {rate.micros / 1e6} 积分/{rate.unit}</div>)}
          {project && plan.featureId === "cut.agent" && <p className="cap-note">请在右侧对话中输入本轮改片指令并报价。</p>}
          {project && ["cut.sfx.video","cut.sfx.text"].includes(plan.featureId) && <p className="cap-note">请在右侧 AI 声音设计中选择片段和声音要求后报价。</p>}
          {project && plan.featureId === "cut.copywrite" && <p className="cap-note">请在右侧智能粗剪填写要求并报价。</p>}
          {project && !["cut.agent","cut.copywrite","cut.sfx.video","cut.sfx.text"].includes(plan.featureId) && <PlanConfirmation owner={owner} api={api} key={owner + ":" + project.id + ":" + project.rev} projectId={project.id} hash={plan.hash}
            disabled={!!catalog.billingLocked || !!catalog.configOffline || !!release.restricted || (!!catalog.configOwner && catalog.configOwner !== owner)} />}
        </details>
      ))}
    </section>
  );
}

export function PlanConfirmation({ api, projectId, hash, disabled, owner, turn, onConfirmed, fromAgent, rough, balance, canRun, selectedExtras }: {
  selectedExtras?:string[];
  canRun?:()=>boolean;
  rough?:boolean; balance?:number;
  turn?: AgentTurn; fromAgent?: boolean; onConfirmed?: () => void; owner?: string; api: QuoteAPI; projectId: string; hash: string; disabled: boolean }) {
  const [savedOffer, setOffer] = useState<{ q: PlanQuote; key: string; binding: string }>();
  const binding = JSON.stringify([owner, projectId, hash, turn,selectedExtras]);
  const offer = savedOffer?.binding === binding ? savedOffer : undefined;
  const [busy, setBusy] = useState(false);
  const [receipt, setReceipt] = useState("");
  const [error, setError] = useState("");
  const total=offer?offer.q.finalMicros/1e6:0;
  const insufficient=rough&&total>0&&(balance==null||!Number.isFinite(balance)||Math.round(balance*1e6)<offer!.q.finalMicros);
  async function submit(confirm: boolean) {
    if (busy || disabled || receipt) return;
    if(canRun&&!canRun())return setError("项目、账号或配置已变化，请重新报价");
    if(confirm&&offer&&!(Date.parse(offer.q.expiresAt)>Date.now())){
      setOffer(undefined);return setError("报价已过期，请重新报价");
    }
    setBusy(true);
    setError("");
    try {
      if (!confirm) {
        const q = await api.taskQuote(projectId, hash, turn,selectedExtras);
        if(rough&&selectedExtras?.length&&!selectedExtras.every(id=>q.lines.some(l=>l.kind==="extra"&&l.featureId===id)))throw Error("报价缺少所选加价项，请重新报价");
        if(!Number.isSafeInteger(q.finalMicros)||q.finalMicros<0||q.lines.reduce((sum,x)=>sum+x.finalMicros,0)!==q.finalMicros)
          throw Error("报价合计与分项不一致，请重新报价");
        setOffer({ q, key: crypto.randomUUID(), binding });
      } else if (offer && !insufficient) {
        const result = await api.taskConfirm(offer.q, offer.key, turn);
        useConfirmed.setState({ [result.taskId]: { owner, projectId, taskId: result.taskId, micros: result.confirmedMicros, turn, fromAgent, selectedExtras } });
        if(rough){
          const task=useConfirmed.getState()[result.taskId];
          useConfirmed.setState({[result.taskId]:{...task,pending:true}});
          try{
            if(canRun&&!canRun())throw Error("账号或项目已变化，已停止上传，请核对原任务");
            if(result.confirmedMicros!==offer.q.finalMicros)throw Error("确认金额已变，请先取消任务");
            const preview=await api.runPublished(projectId,result.taskId,turn);
            const current=useConfirmed.getState()[result.taskId];
            if(!current.applied&&!["cancelled","expired","failed","interrupted","timed_out"].includes(current.event?.state||""))
              useConfirmed.setState({[result.taskId]:{...current,preview,pending:false}});
          }catch(e){
            useConfirmed.setState({[result.taskId]:{...useConfirmed.getState()[result.taskId],pending:false,error:e instanceof Error?e.message:"任务执行失败"}});
          }
        }
        onConfirmed?.();
        setReceipt("已冻结，请在已确认任务中执行");
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "请求异常");
    } finally {
      setBusy(false);
    }
  }
  if (receipt) return <p role="status">{receipt}</p>;
  if (disabled) return <p className="cap-note">离线或计费锁定，暂不能冻结</p>;
  return <div className="cap-note">
    {offer && <>
      {offer.q.lines.map((line,i)=><div key={i}>
        {line.kind==="plan"?"方案":line.kind==="included"?"已包含":line.kind==="extra"?"额外收费":"步骤 "+(i+1)}
        {line.featureId==="cut.tts"?" · 配音":line.featureId==="cut.sfx.text"?" · 音效":""}
        {line.durationUs?" · "+line.durationUs/1e6+" 秒":" · "+line.units+({minute:"分钟",call:"次",free:"次"}[line.unit]||line.unit)}
        {" · "}{line.finalMicros/1e6} 积分
      </div>)}
      {rough&&<div>
        <p>合计 {total} 积分 · 报价外不额外扣费</p>
        <p>余额 {balance??"未读取"} · 预计剩余 {balance==null?"—":(Math.round(balance*1e6)-offer.q.finalMicros)/1e6} 积分</p>
        {insufficient&&<p role="alert">{balance==null?"请同步余额":"余额不足"} · <a href="huahua-toolbox://">打开花花工具箱</a> → 账户充值</p>}
      </div>}
      <p>个人钱包 · 有效至 {new Date(offer.q.expiresAt).toLocaleTimeString()}。{rough?"确认后冻结报价并上传执行，预览后再应用。":"确认后将占用可用积分，任务尚不执行。"}</p>
      <button type="button" className="btn primary" disabled={busy||insufficient} onClick={() => submit(true)}>
        {rough?"确认上传并执行":"确认冻结"} {offer.q.finalMicros / 1e6} 积分
      </button>
    </>}
    <button type="button" className="btn" disabled={busy} onClick={() => submit(false)}>
      {offer ? "重新报价" : "获取当前项目报价"}
    </button>
    {error && <p role="alert">{error}</p>}
  </div>;
}

type Confirmed = {
  partial?:EditAction[];
  turn?: AgentTurn; fromAgent?: boolean; selectedExtras?:string[];
  owner?: string;
  projectId: string; taskId: string; micros: number; pending?: boolean;
  event?: CutProgress; preview?: ExecutionPreview; applied?: number; error?: string;
};
const useConfirmed = create<Record<string, Confirmed>>(() => ({}));

export function ConfirmedTasks({ api, projectId, owner, agentView, catalog, project, undo, onSupplement }: {
  onSupplement?:(turn:AgentTurn,extras?:string[])=>void;
  agentView?: boolean; catalog?: AICatalog; project?: Project; undo?: (rev: number) => Promise<void>; owner?: string; api: QuoteAPI; projectId: string }) {
  const tasks = useConfirmed();
  const [offline, setOffline] = useState(false);
  useEffect(() => {
    if (!owner) return;
    let cursor = 0, stopped = false, timer: ReturnType<typeof setTimeout>;
    async function sync() {
      let delay = 1000;
      try {
        const page = await api.taskProgress(projectId, cursor);
        if (stopped) return;
        const next: Record<string, Confirmed> = {};
        for (const e of page.events) {
          const prev = next[e.taskId] || useConfirmed.getState()[e.taskId];
          if (prev && prev.owner !== owner) continue;
          if (e.projectId !== projectId || (prev?.event?.seq || 0) >= e.seq) continue;
          const finished = ["applied","cancelled","failed","expired","timed_out","interrupted"].includes(e.state);
          next[e.taskId] = { ...prev, owner, taskId: e.taskId, projectId, micros: e.micros, event: e,
            applied: e.appliedRevision || prev?.applied, pending: finished ? false : prev?.pending,
            preview: finished ? undefined : prev?.preview, error: undefined };
        }
        if (Object.keys(next).length) useConfirmed.setState(next);
        cursor = page.cursor;
        if (page.more) delay = 0;
        setOffline(false);
      } catch {
        if (!stopped) setOffline(true);
        delay = 2500;
      }
      if (!stopped) timer = setTimeout(sync, delay);
    }
    sync();
    return () => { stopped = true; clearTimeout(timer); };
  }, [api, projectId, owner]);

  async function act(task: Confirmed, cancel = false) {
    const { taskId, preview, event } = task;
    if (!cancel && useConfirmed.getState()[taskId]?.pending) return;
    const update = (patch: Partial<Confirmed>) => {
      const latest = useConfirmed.getState()[taskId];
      if (latest?.applied || ["cancelled", "failed", "expired","timed_out","interrupted"].includes(latest?.event?.state || "")) return;
      useConfirmed.setState({ [taskId]: { ...latest, pending: false, partial:undefined, error: "", ...patch } });
    };
    update({ pending: true });
    try {
      if (cancel) {
        await api.cancelPublished(taskId);
        update({});
      } else if (preview) {
        const ack = await api.applyPublished(projectId, taskId, preview.digest, task.turn);
        update({ applied: ack.revision, preview: undefined });
      } else if (event?.state === "ready" && event.digest) {
        update({ preview: await api.previewPublished(projectId, taskId, event.digest, task.turn) });
      } else {
        const onAction = task.fromAgent ? (partial:EditAction[]) => {
          const current=useConfirmed.getState()[taskId];
          if(current?.owner===owner&&current.pending&&!current.preview)update({pending:true,partial});
        } : undefined;
        update({ preview: await api.runPublished(projectId, taskId, task.turn,onAction) });
      }
    } catch (e) {
      update({ error: e instanceof Error ? e.message : "任务请求异常" });
    }
  }
  return <>{offline && <p role="status">进度连接中断，正在重连…</p>}
  {Object.values(tasks).filter(t => t.owner === owner && t.projectId === projectId && (!agentView || t.fromAgent))
    .sort((a,b) => (b.event?.seq ?? Infinity) - (a.event?.seq ?? Infinity)).map(task => {
    const v = task.preview, e = task.event;
    const state = e?.state || "confirmed";
    const blocked = task.turn && !v && state === "confirmed" && (
      catalog?.billingLocked || catalog?.configOffline || catalog?.release?.restricted ||
      !catalog?.release?.plans.some(p => p.hash === task.turn?.hash) || task.turn.revision !== project?.rev
    );
    const executing = ["queued","running"].includes(state);
    const terminal = ["cancelled","failed","expired","timed_out","interrupted"].includes(state);
    return <section className="cap" key={task.taskId}>
      <b>已确认任务 · {task.micros / 1e6} 积分</b>
      <div className="cap-note">{task.taskId}</div>
      {task.turn && <p style={{overflowWrap:"anywhere"}}>本轮指令 · {task.turn.instruction}</p>}
      {e && <ProgressLine event={e} />}
      {!terminal&&!v&&task.pending&&task.partial?.length ? <div role="status" data-streamed-actions={task.partial.length}>
        正在生成 · 已收到 {task.partial.length} 步，尚未应用
        <ActionPreview edit={{actions:task.partial}} />
      </div> : null}
      {task.applied && task.applied === project?.rev && undo &&
        <button type="button" className="btn" onClick={() => undo(task.applied!)}>撤销本次改片</button>}
      {task.applied ? <p role="status">已应用到工程版本 {task.applied}，回执已确认</p> : !terminal && <>
        {!v && !executing && state !== "ready" && <p>执行会向方案供应商发送{task.turn && "本轮指令、"}
          {catalog?.release?.plans.find(p => p.hash === task.turn?.hash)?.featureId !== "cut.sfx.text" && "已保存剧本、"}
          素材与片段信息及方案所需的抽帧或音频。应用前不会修改工程。</p>}
        {v?.edit && <ActionPreview edit={v.edit}/>}
        {v?.edit?.frameRanges?.length && task.turn && project && onSupplement ?
          <FrameReview turn={task.turn} ranges={v.edit.frameRanges} project={project} request={turn=>onSupplement(turn,task.selectedExtras)}/>:null}
        {v?.text && !v.edit?.clipId && !("actions" in (v.edit||{})) && <p>将添加文字片段 · {v.text}</p>}
        {v?.edit?.cuts?.map((cut, i) => <div key={i}>追加 {cut.mediaId} · 从 {cut.inUs / 1e6} 秒起，时长 {cut.durationUs / 1e6} 秒</div>)}
        {v?.edit?.clipId && <p>将 {v.edit.clipId} 右边界裁至 {(v.edit.toUs || 0) / 1e6} 秒</p>}
        {v?.audioTracks?.map((track,i)=><div key={i}>
          <p>{track.featureId==="cut.tts"?"配音":"音效"} · 粗剪起点后 {track.startUs/1e6} 秒 · 时长 {track.durationUs/1e6} 秒</p>
          <audio controls preload="none" style={{width:"100%"}} aria-label={"试听轨道 "+(i+1)} src={"data:audio/wav;base64,"+track.audio}/>
        </div>)}
        {!!v?.audioUs && <p>将在时间线起点添加 {(v.audioUs / 1e6).toFixed(2)} 秒音频</p>}
        {blocked && <p>计费锁定、离线或输入已变化。可取消任务后重新报价。</p>}
        {!executing && !blocked && <button type="button" className="btn primary" disabled={task.pending} onClick={() => act(task)}>
          {task.pending ? "处理中…" : v ? "确认应用到时间线" : state === "ready" ? "查看已完成结果" : "上传并执行方案"}
        </button>}
        {!v && (executing || state === "confirmed") && <button type="button" className="btn" onClick={() => act(task,true)}>取消任务</button>}
        {task.error && <p role="alert">{task.error}</p>}
      </>}
    </section>;
  })}</>;
}

function FrameReview({turn,ranges,project,request}:{turn:AgentTurn;ranges:NonNullable<AgentTurn["frameRanges"]>;project:Project;request:(turn:AgentTurn)=>void}){
  const count=ranges.reduce((n,x)=>n+x.count,project.media.filter(m=>m.kind!=="audio").length);
  const valid=project.rev===turn.revision&&count<=32&&ranges.every(x=>
    [x.startUs,x.endUs,x.count].every(Number.isSafeInteger)&&x.count>=1&&x.count<=8&&x.startUs>=0&&x.endUs>x.startUs&&
    project.media.some(m=>m.id===x.mediaId&&m.kind==="video"&&m.durationUs>=x.endUs));
  return <div>
    <b>建议补帧复核</b>
    {ranges.map((r,i)=><p key={i}>{project.media.find(m=>m.id===r.mediaId)?.name} · {r.startUs/1e6}–{r.endUs/1e6} 秒 · {r.count} 帧</p>)}
    {valid?<button className="btn" onClick={()=>request({...turn,frameRanges:ranges})}>查看补帧报价</button>:<p>素材已变或超出单段 8 帧、合计 32 帧上限</p>}
  </div>;
}

function ActionPreview({edit}:{edit:NonNullable<ExecutionPreview["edit"]>}) {
  const names={trim:"裁剪",split:"分割",delete:"删除",move:"移动",subtitle:"字幕",caption:"文字",volume:"音量",music:"音乐",sfx:"音效",transition:"转场"};
  if(!edit.actions?.length)return null;
  return <ol aria-label="改片动作预览">{edit.actions.map((a,i)=><li key={i}>
    <b>{names[a.kind]||a.kind}</b> {[a.clipId,a.mediaId,a.text,a.transition,
      a.atUs!=null?"位置 "+a.atUs/1e6+" 秒":"",a.durationUs!=null?"时长 "+a.durationUs/1e6+" 秒":"",
      a.volume!=null?"音量 "+a.volume:""].filter(Boolean).join(" · ")}
  </li>)}</ol>;
}

const phases: Record<string,string> = {confirmed:"等待执行", queued:"排队中", running:"执行中", step_started:"步骤执行中",
  step_done:"步骤完成", attempt_failed:"调用失败", retry:"正在重试", failed:"执行失败", cancelled:"已取消",
  ready:"等待应用", applied:"已应用", expired:"结果已过期", timed_out:"任务超时", interrupted:"服务中断", released:"已解冻", settled:"已结算"};
export function ProgressLine({ event: e }: { event: CutProgress }) {
  return <div className="cap-note" role="status">
    <b>{phases[e.phase] || e.phase}</b> · {e.step || e.featureId}
    {e.total ? <> · 已完成 {e.done}/{e.total} 步</> : null}
    <div>累计 {(e.elapsedMs / 1000).toFixed(1)} 秒 · 重试 {e.retries} 次{e.stepMs ? ` · 本步 ${e.stepMs} 毫秒` : ""}</div>
    {!e.bill && ["applied","cancelled","failed","expired","timed_out","interrupted"].includes(e.state) && <div>等待钱包结算</div>}
    {e.bill && <div>{phases[e.state]} · 实扣 {e.bill.chargedMicros / 1e6} 积分 · 解冻 {e.bill.releasedMicros / 1e6} 积分
      <br />{new Date(e.bill.at).toLocaleString()} · 流水 {e.bill.ledgerId}</div>}
    {e.error && <div>{e.error}</div>}
  </div>;
}
