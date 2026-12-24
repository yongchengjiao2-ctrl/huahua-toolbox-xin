import { planPrice,testPlan } from "./releasePrice";
import { ConfirmedTasks, ProjectGenerate } from "./PublishedPlans";
import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { create } from "zustand";
import { FileText, FolderOpen, Radio, ScanLine, X } from "lucide-react";
import { api } from "@/lib/api";
import { native } from "@/lib/native";
import { ask } from "@/fx/confirm";
import { timelineEnd, useCut } from "@/lib/store";
import type { MusicItem, Project } from "@/lib/types";
import "./script-flow.css";

type Skill = {
  id: string;
  name: string;
  category: string;
  summary: string;
  prompt: string;
  channelName: string;
  channelId?: string;
  ready?: boolean;
  reason?: string;
  soundMode?: string;
  enabled?: boolean;
  pointsPerMinute: number | null;
  editPoints: number | null;
};
type Catalog = { billingLocked?: boolean; source: string; skills: Skill[] };
type Job = {
  cloud?: boolean;
  pid: string;
  name: string;
  stage: number;
  notes?: string[];
  status: string;
  running: boolean;
  edit: number | null;
};
type Cue = {
  libraryId?: string;
  mediaId?: string;
  music?: boolean;
  score?: unknown;
  name?: string;
};
export const useFlow = create<{ wizard: boolean; job?: Job }>(() => ({
  wizard: false,
}));
const cats: Record<string, string> = {
  talk: "口播",
  sell: "带货",
  vlog: "Vlog",
  mix: "混剪",
  drama: "短剧",
  free: "自由",
};
const price = (n: number | null, unit: string) =>
  n == null ? "未定价" : n + " 积分/" + unit;
const wait = () => new Promise((r) => setTimeout(r, 350));
const copyNeeded = (p: Project) => p.tracks.some((t) => t.clips.length);
const amount = (n: unknown): n is number => typeof n === "number" && Number.isFinite(n) && n >= 0;
function unavailable(data?: Catalog, skill?: Skill) {
  if (!data || !skill) return "未获取到当前方案";
  if (data.source !== "cloud") return "当前仅有预览或内置配置，无法提交至正式渠道";
  if (data.billingLocked !== false) return "站长还没有开放收费功能";
  if (skill.enabled === false || skill.ready !== true) return skill.reason || "所选渠道尚未配置完成";
  if (!skill.channelId || !amount(skill.pointsPerMinute)) return "未指定渠道或缺少成片报价";
  return "";
}
async function verify(skill: Skill) {
  const catalog = await api.editSkills<Catalog>();
  const current = catalog.skills.find(x => x.id === skill.id);
  const reason = unavailable(catalog, current);
  if (reason) throw Error(reason);
  if (!current || current.channelId !== skill.channelId || current.pointsPerMinute !== skill.pointsPerMinute ||
      current.prompt !== skill.prompt || current.soundMode !== skill.soundMode)
    throw Error("渠道、价格或规则已更新，请重新预检");
}
type Quote = { quoteId: string; frames: number; model: string; estimatedPoints: number; preview?: boolean };
async function trial(
  p: Project,
  script: string,
  template: string,
  skill: Skill,
  lx?: MusicItem,
  cloud = false,
) {
  if (useFlow.getState().job?.running) return;
  let pid = p.id;
  let stage = 0;
  const update = (status: string, running = true, notes?: string[]) =>
    useFlow.setState({
      wizard: false,
      job: {
        pid,
        cloud,
        stage,
        notes,
        name: skill.name,
        status,
        running,
        edit: skill.editPoints,
      },
    });
  const check = () => {
    if (useCut.getState().project?.id !== pid)
      throw Error("已切换项目，后续步骤已停止");
  };
  const confirm = async (title: string, body: string) => {
    check();
    update("等待确认 · " + title);
    if (!(await ask({title, body, ok:"同意上传与计费"}))) throw Error("已取消后续步骤，已完成的调用请查看账单");
    await verify(skill);
    check();
  };
  update("准备素材");
  const st = useCut.getState();
  st.setAgentTab("chat");
  try {
    if (cloud) { await verify(skill); check(); }
    if (copyNeeded(p) || st.storyboard?.rows?.length) {
      const next = await api.createProject({
        name: p.name + " · " + skill.name,
        ratio: p.ratio,
        fps: p.fps,
        script,
        template,
      });
      check();
      await st.openProject(next.id);
      pid = next.id;
      check();
      update("正在引用原素材");
      await st.importPaths(p.media.map((m) => m.path), "", pid);
      check();
      if (useCut.getState().project?.media.length !== p.media.length)
        throw Error("部分素材未成功引用，请检查路径后重试");
      if (!useCut.getState().project?.media.some((m) => m.kind !== "audio"))
        throw Error("未能引用画面，请检查素材路径");
    }
    stage = 1;
    update("正在检测镜头与停顿");
    // 先完成本地切镜，以实际镜头数估算需要上传的内容。
    let a = await api.analyze(pid, false);
    while (a.running && !a.paused) {
      await wait();
      check();
      a = await api.analysis(pid);
    }
    if (a.paused) throw Error("分析已暂停，请恢复分析后重试");
    check();
    if (cloud) {
      await verify(skill);
      check();
      const estimate = await api.analysisEstimate(pid);
      const {vision, asr, speechMinutes, shots, cost} = estimate;
      if (!estimate.loggedIn) throw Error("请先登录再继续");
      if (!amount(cost) || !amount(speechMinutes) || !amount(shots) ||
          (shots > 0 && (!vision?.available || !amount(vision.price))) ||
          (speechMinutes > 0 && (!asr?.available || !amount(asr.price))))
        throw Error(speechMinutes > 0 && !asr?.available ? "听不到素材里的话：请先在「设置 → 剪辑与素材」下载本机语音识别，免费" : "缺少画面理解报价，未上传");
      if (shots || speechMinutes) {
        await confirm("素材分析 · 预计 " + cost + " 积分",
          "将上传所需音频和抽样画面。" +
          (speechMinutes ? "语音识别 " + asr!.name + "，" + speechMinutes.toFixed(1) + " 分钟，单价 " + asr!.price + " 积分。" : "") +
          (shots ? "画面理解 " + vision!.name + "，" + shots + " 个镜头，单价 " + vision!.price + " 积分。" : "") +
          "后续分镜和声音设计另行确认。");
        const fresh = await api.analysisEstimate(pid);
        check();
        if (!fresh.loggedIn || fresh.cost !== cost || fresh.shots !== shots || fresh.speechMinutes !== speechMinutes ||
          fresh.vision?.id !== vision?.id || fresh.asr?.id !== asr?.id ||
          fresh.vision?.price !== vision?.price || fresh.asr?.price !== asr?.price)
          throw Error("素材或报价已变化，请重新预检");
        update("识别对白与画面");
        a = await api.analyze(pid, true);
        while (a.running && !a.paused) {
          await wait();
          check();
          a = await api.analysis(pid);
        }
        check();
        // The engine clears its cloud flag when the queue drains.
        if (a.paused || !a.media?.length || a.media.some(m => m.status === "failed" || m.skipped?.vision || m.skipped?.speech))
          throw Error("素材分析未完整执行，已停止后续调用");
      }
      const minutes = Math.max(1,Math.ceil(script.replace(/\s/g,"").length/240));
      await confirm("AI 分镜与选镜 · 预计 " + (minutes*skill.pointsPerMinute!).toFixed(2) + " 积分",
        "将发送剧本、剪辑规则、镜头描述和识别结果。渠道 " + skill.channelName +
        "。按每分钟约 240 字估算 " + minutes + " 分钟，" + price(skill.pointsPerMinute,"分钟") + "。实际消耗以账单为准。");
    }
    stage = 2;
    update("剧本分句、去重、匹配画面");
    const sb = await api.buildStoryboard(pid, {
      script,
      template,
      editSkillId: skill.id,
      editPrompt: skill.prompt,
      soundMode: cloud ? "cloud" : lx ? "lx" : "local",
      useAI: cloud,
    });
    check();
    if (!sb.rows?.some((r) => r.pick))
      throw Error("没有匹配的镜头，请补充素材后重试");
    await api.saveStoryboard(pid, {
      ...sb,
      captions: true,
      voice: false,
      music: "",
    });
    check();
    if (copyNeeded((await api.project(pid)).project))
      throw Error("时间线已有新内容，请重新试剪");
    check();
    const { plan } = await api.generateRoughCut(pid, 3);
    stage = 3;
    let active = plan;
    while (["running", "queued", "paused"].includes(active.status)) {
      update(
        (active.status === "paused" ? "已暂停" : "正在编排画面与字幕") +
          " · " +
          active.steps.filter((x) => x.status === "done").length +
          "/" +
          active.steps.length,
      );
      await wait();
      check();
      const next = (await api.plans(pid)).plans.find((x) => x.id === plan.id);
      if (!next) throw Error("请在对话中核对剪辑计划");
      active = next;
    }
    if (
      active.status !== "done" ||
      active.steps.some((x) => x.status === "failed")
    )
      throw Error(active.error || "计划未完整执行，已跳过配乐");
    check();
    const current = (await api.project(pid)).project;
    check();
    stage = 4;
    update("正在分段配乐、匹配音效");
    const request = { projectId: pid, rev: current.rev };
    const cues: Cue[] = [];
    const end = timelineEnd(current);
    const chunk = 60_000_000;
    for (let startUs = 0; startUs < end; startUs += chunk) {
      const range = { ...request, startUs, endUs: cloud ? Math.min(startUs + chunk,end) : end };
      let quote: Quote | undefined;
      if (cloud) {
        await verify(skill);
        check();
        quote = await api.sound<Quote>("/api/cut/sfx/vision-quote",range);
        if (!quote.quoteId || quote.preview || !amount(quote.estimatedPoints) || !quote.frames)
          throw Error("视觉报价无效，未提交声音设计");
        await confirm("画面声音分析 · 预计 " + quote.estimatedPoints + " 积分",
          "上传 " + (startUs/1e6).toFixed(1) + " 至 " + (range.endUs/1e6).toFixed(1) +
          " 秒的 " + quote.frames + " 帧画面。根据事件匹配音效并分段配乐，不生成新的人声。");
        update("正在分析画面事件并匹配音效");
      }
      const result = await api.sound<{events?:Cue[]}>("/api/cut/sfx/auto-plan",{
        ...range, mode: cloud ? "vision" : "local", includeMusic:true, quoteId:quote?.quoteId,
      });
      check();
      cues.push(...(result.events || []));
      if (!cloud) break;
    }
    const events = cues
      .map((v) =>
        v.music && lx
          ? {
              ...v,
              score: undefined,
              mediaId: undefined,
              libraryId: lx.id,
              name: lx.name,
            }
          : v,
      )
      .filter((v) => v.score || v.libraryId || v.mediaId);
    check();
    if (events.length > 128) throw Error("声音事件超过 128 个，请在声音设计中按选区应用");
    if (events.length)
      await api.sound("/api/cut/sfx/auto-apply", { ...request, events });
    check();
    await st.reloadProject();
    const n = events.filter((x) => x.music).length;
    stage = 5;
    update(
      "草稿已生成 · 配乐 " + n + " 段 · 音效 " + (events.length - n) + " 处",
      false,
      sb.notes,
    );
  } catch (e: any) {
    update("试剪中断 · " + e.message, false);
    st.toast(e.message, "err");
  }
}

export function TrialCard({ job }: { job: Job }) {
  const [result, setResult] = useState("");
  const [input, type] = useState("");
  async function adjust(command: string) {
    const { project, apply, selection } = useCut.getState();
    if (project?.id !== job.pid) return;
    const match =
      /^(?:请|帮我)?(放大字幕|缩小字幕|字幕放大|字幕缩小|字幕大一点|字幕小一点|配乐轻一点|音乐轻一点|配乐响一点|音乐响一点|调低配乐|调高配乐)[。！!]?$/.exec(
        command.trim(),
      );
    if (!match)
      return setResult(
        "本机仅支持放大字幕、缩小字幕、配乐轻一点、配乐响一点。未执行，未扣费。",
      );
    const label = match[1],
      music = label.includes("乐"),
      up = /大|响|高/.test(label);
    const clips = project.tracks
      .filter(
        (t) =>
          !t.locked &&
          (!music || t.audioRole === "music" || t.name.includes("配乐")),
      )
      .flatMap((t) => t.clips)
      .filter(
        (c) =>
          (music ? c.kind === "audio" : c.text && c.style) &&
          (!selection.length || selection.includes(c.id)),
      );
    if (!clips.length)
      return setResult(
        "未找到可调整的" +
          (music ? "配乐" : "字幕") +
          "，请检查选择范围与轨道锁定状态",
      );
    const ok = await apply(
      clips.map((c) => ({
        type: "set_clip",
        args: {
          clipId: c.id,
          patch: music
            ? { volume: Math.min(2, (c.volume ?? 1) * (up ? 1.25 : 0.8)) }
            : {
                style: {
                  ...c.style,
                  size: Math.max(
                    8,
                    Math.min(256, c.style!.size + (up ? 4 : -4)),
                  ),
                },
              },
        },
      })),
      label,
    );
    if (ok) type("");
    setResult(ok ? label + " · " + clips.length + " 段，未扣费" : "调整未应用");
  }
  return (
    <div className="sf-job">
      <b>{job.name} · {job.cloud ? "云端剪辑" : "本机试剪"}</b>
      <div className="sf-tags" aria-live="polite">
        {["素材", "切镜", "对白匹配", "上轨", "配乐音效", "精修"].map(
          (title, i) => (
            <span
              className={
                i < job.stage ? "done" : i === job.stage ? "active" : ""
              }
              key={title}
            >
              {i < job.stage ? "✓ " : ""}
              {title}
            </span>
          ),
        )}
      </div>
      <div>{job.status}</div>
      {!!job.notes?.length && (
        <details>
          <summary>查看剪辑记录</summary>
          {job.notes.join(" ")}
        </details>
      )}
      <small>{job.cloud ? "已提交的费用请查看账单" : "本次 0 积分"} · 云端改片{price(job.edit, "次")}（未开放）</small>
      {!job.running && (
        <>
          <div>
            {[true, false].map((up) => (
              <button
                className="btn"
                key={String(up)}
                onClick={() => adjust(up ? "放大字幕" : "缩小字幕")}
              >
                {up ? "放大" : "缩小"}字幕 · 免费
              </button>
            ))}
          </div>
          <form
            className="sf-line"
            onSubmit={(e) => {
              e.preventDefault();
              adjust(input);
            }}
          >
            <input
              className="txt"
              value={input}
              onKeyDown={(e) => e.stopPropagation()}
              onChange={(e) => type(e.target.value)}
              placeholder="放大字幕 / 配乐轻一点"
            />
            <button className="btn" disabled={!input.trim()}>
              本机调整
            </button>
          </form>
          {result}
        </>
      )}
    </div>
  );
}

export function ScriptFlow() {
  const p = useCut((s) => s.project)!;
  const sb = useCut((s) => s.storyboard);
  const running = useFlow((s) => s.job?.running);
  const [step, next] = useState(0),
    [script, setScript] = useState(sb?.script || p.script || ""),
    [tpl, category] = useState(sb?.template || p.template || "talk");
  const [mode, sound] = useState("local"),
    [folder, bind] = useState(""),
    [tracks, list] = useState<MusicItem[]>([]),
    [song, pick] = useState<MusicItem>();
  const [data, catalog] = useState<Catalog>(),
    [chosen, choose] = useState(""),
    [error, msg] = useState(""),
    [pending, lock] = useState(false);
  const close = () => useFlow.setState({ wizard: false });
  async function run(f: () => Promise<void>) {
    lock(true);
    msg("");
    try {
      await f();
    } catch (e: any) {
      msg(e.message);
    } finally {
      lock(false);
    }
  }
  const refresh = () =>
    run(async () => {
      catalog(await api.editSkills<Catalog>());
    });
  const scan = () =>
    run(async () => {
      list((await api.music("", "lx")).items || []);
      pick(undefined);
    });
  useEffect(() => {
    refresh();
    api
      .soundFolder()
      .then((x) => bind(x.path))
      .catch(() => {});
  }, []);
  const owner = useCut(s => s.cloud.loggedIn ? s.cloud.user?.id : undefined);
  const activeCatalog = useCut(s => s.catalog);
  const release = activeCatalog?.release;
  // An empty, unavailable or not-yet-loaded manifest must not fall back
  // to editor drafts from the public legacy skill endpoint.
  const published = mode === "cloud" && (release?.plans || []).filter(p => p.featureId === "cut.copywrite" && !("selected" in p&&p.selected===false));
  const blocked = !owner || !!release?.restricted || !!activeCatalog?.billingLocked || !!activeCatalog?.configOffline;
  useEffect(() => {
    if (mode === "cloud") choose("");
  }, [mode, owner, release?.version, blocked]);
  const options = published ? [] :
    data?.skills.filter(
      (s) =>
        s.enabled !== false &&
        s.category === cats[tpl] &&
        (!s.soundMode || s.soundMode === mode),
    ) || [];
  const selected = options.find((s) => s.id === chosen) || options[0];
  const copy = copyNeeded(p) || !!sb?.rows?.length;
  const valid =
    step === 0
      ? script.trim() && p.media.some((m) => m.kind !== "audio")
      : step === 1
        ? mode !== "lx" || song
        : selected && !running;
  return createPortal(
    <div
      className="sf-overlay"
      onKeyDown={(e) => {
        e.stopPropagation();
        if (e.key === "Escape") close();
      }}
    >
      <section
        role="dialog"
        aria-modal="true"
        aria-label="引用剧本剪辑"
        className="sf-modal"
      >
        <header>
          <b>引用剧本剪辑</b>
          <button className="btn ghost" onClick={close} aria-label="关闭">
            <X size={17} />
          </button>
        </header>
        <nav>
          {["导入剧本", "音乐与音效", "选择 Skill"].map((x, i) => (
            <button
              disabled={i > step || pending}
              aria-current={step === i ? "step" : undefined}
              className={step === i ? "picked" : step > i ? "passed" : ""}
              key={x}
              onClick={() => next(i)}
            >
              <i>{i < step ? "✓" : i + 1}</i>
              {x}
            </button>
          ))}
        </nav>
        <main>
          {step === 0 ? (
            <>
              <textarea
                autoFocus
                placeholder={
                  "今天带你看一看新款相机【相机全景】\n先试试它的对焦速度【镜头特写】"
                }
                value={script}
                onChange={(e) => setScript(e.target.value)}
              />
              <div className="sf-line">
                <label className="btn">
                  <FileText size={14} /> 导入 TXT / DOCX / SRT
                  <input
                    type="file"
                    hidden
                    accept=".txt,.docx,.srt"
                    onChange={(e) => {
                      const file = e.target.files?.[0];
                      if (file)
                        run(async () => {
                          if (file.size > 10 * 1024 * 1024)
                            throw Error("剧本需小于 10 MB");
                          let bin = "";
                          for (const b of new Uint8Array(
                            await file.arrayBuffer(),
                          ))
                            bin += String.fromCharCode(b);
                          setScript(
                            (await api.scriptExtract(file.name, btoa(bin)))
                              .text,
                          );
                        });
                    }}
                  />
                </label>
                <span>
                  {script.trim().length} 字 · {p.media.length} 项素材
                </span>
              </div>
              {!p.media.some((m) => m.kind !== "audio") && (
                <p>请先在「素材」中导入视频或图片。</p>
              )}
            </>
          ) : step === 1 ? (
            <>
              <div className="sf-grid">
                {(
                  [
                    ["local", "本机音效库", "免费 · 支持共享盘", FolderOpen],
                    ["lx", "洛雪音乐", "免费 · 使用已下载歌曲", Radio],
                    ["cloud", "画面分析", "按用量计费", ScanLine],
                  ] as const
                ).map(([id, name, hint, Icon]) => (
                  <button
                    key={id}
                    className={mode === id ? "picked" : ""}
                    onClick={() => {
                      sound(id);
                      choose("");
                      if (id === "lx") scan();
                    }}
                  >
                    <Icon />
                    <b>{name}</b>
                    <small>{hint}</small>
                  </button>
                ))}
              </div>
              {mode === "local" ? (
                <div className="sf-info">
                  {folder || "未绑定 · 使用合成配乐"}{" "}
                  <button
                    className="btn"
                    disabled={pending}
                    onClick={() =>
                      run(async () => {
                        const path = await native.pickFolder(
                          folder || "",
                          "选择音乐音效库",
                        );
                        if (path) {
                          bind((await api.soundFolder(path)).path);
                          window.dispatchEvent(
                            new Event("cut-library-changed"),
                          );
                        }
                      })
                    }
                  >
                    {folder ? "更换目录" : "绑定目录"}
                  </button>
                </div>
              ) : mode === "lx" ? (
                <>
                  <p>
                    <button
                      className="btn"
                      onClick={() =>
                        run(async () => {
                          await api.openLX("");
                        })
                      }
                    >
                      打开洛雪
                    </button>{" "}
                    <button className="btn" onClick={scan}>
                      刷新下载
                    </button>
                    　选择已下载的音乐用于分段配乐
                  </p>
                  {tracks.map((t) => (
                    <button
                      key={t.id}
                      className={"btn " + (song?.id === t.id ? "picked" : "")}
                      onClick={() => pick(t)}
                    >
                      {t.name}
                    </button>
                  ))}
                </>
              ) : (
                <p>选择 Skill 后先预检。预检不上传、不扣费。语音与画面分析、剧本选镜、声音分析分步确认。</p>
              )}
            </>
          ) : published ? (
            <>
              <ConfirmedTasks owner={owner} api={api} projectId={p.id} catalog={activeCatalog} project={p} />
              <p aria-live="polite">已发布方案 · {activeCatalog?.configOffline ? "离线缓存" : "使用已保存的项目"}
                <button type="button" className="btn ghost" onClick={() => useCut.getState().refreshCatalog(true)}>刷新方案</button>
              </p>
              <div className="sf-grid">
                {published.map(plan => (
                  <button key={plan.hash} className={chosen === plan.hash ? "picked" : ""}
                    aria-pressed={chosen === plan.hash} onClick={() => choose(plan.hash)}>
                    <b>{plan.name} · {plan.planName}</b>
                    <span>{plan.summary}</span>
                    <small>{planPrice(plan,testPlan(activeCatalog,owner))}</small>
                  </button>
                ))}
              </div>
              {published.some(plan => plan.hash === chosen) && (script !== (p.script || "")
                ? <p>请先将剧本保存到项目。</p>
                : <ProjectGenerate owner={owner} api={api} project={p} plan={published.find(plan=>plan.hash===chosen)!}
                    disabled={blocked} />)}
              {!published.length && <p>{!owner ? "请从花花工具箱登录后同步" : release?.restricted ? "当前账号或应用暂不可用" : activeCatalog?.configOffline ? "暂时无法同步，重连后自动更新" : !release?.version ? "正在同步发布清单…" : "暂无兼容的剧本剪辑方案"}</p>}
            </>
          ) : (
            <>
              <div className="sf-cats">
                {Object.entries(cats).map(([id, name]) => (
                  <button
                    className={tpl === id ? "picked" : ""}
                    key={id}
                    onClick={() => {
                      category(id);
                      choose("");
                    }}
                  >
                    {name}
                  </button>
                ))}
              </div>
              <div className="sf-grid">
                {options.map((s) => (
                  <button
                    aria-pressed={selected === s}
                    className={selected === s ? "picked" : ""}
                    key={s.id}
                    onClick={() => choose(s.id)}
                  >
                    <b>{s.name}</b>
                    {s.channelName && <small>{s.channelName}</small>}
                    {s.summary && <span>{s.summary}</span>}
                    {s.pointsPerMinute == null && s.editPoints == null ? (
                      <small>云端未定价</small>
                    ) : (
                      <>
                        <strong>成片 {price(s.pointsPerMinute, "分钟")}</strong>
                        <small>改片 {price(s.editPoints, "次")}</small>
                      </>
                    )}
                  </button>
                ))}
              </div>
              {selected ? (
                <>
                  {mode === "cloud" && <div className="sf-info">
                    {unavailable(data,selected) || "渠道就绪，开始前请核对费用"}
                    {selected.reason && selected.reason!==unavailable(data,selected) && " · "+selected.reason}
                  </div>}
                  <div className="sf-line sf-rule">
                    <b>剪辑步骤</b>
                    <button
                      className="btn ghost"
                      disabled={pending}
                      onClick={refresh}
                    >
                      {data?.source === "preview"
                        ? "本机后台"
                        : data?.source === "cloud"
                          ? "云端后台"
                          : "内置"}{" "}
                      ↻
                    </button>
                  </div>
                  <div className="sf-tags">
                    {(mode === "cloud"
                      ? [
                          "剧本分析",
                          "提取字幕",
                          "画面匹配",
                          "视觉选镜",
                          "对白去重",
                          "配乐",
                          "音效",
                          "精修",
                        ]
                      : [
                          "剧本分句",
                          "生成字幕",
                          "匹配镜头",
                          "对白去重",
                          "配乐",
                          "音效",
                          "精修",
                        ]
                    ).map((x, i) => (
                      <span key={x}>
                        <em>{i + 1}</em>
                        {x}
                      </span>
                    ))}
                  </div>
                  <details key={selected.id} className="sf-more">
                    <summary>查看规则</summary>
                    <div>{selected.prompt}</div>
                  </details>
                </>
              ) : (
                <p>
                  暂无可用方案{" "}
                  <button className="btn" onClick={refresh}>
                    刷新
                  </button>
                </p>
              )}
            </>
          )}
        </main>
        {error && <div role="alert">{error}</div>}
        <footer>
          <span>
            {copy ? "另建草稿" : "当前草稿"} ·{" "}
            {published ? "试算仅发送摘要和用量，点击生成才冻结积分" : mode === "cloud" ? "预检不上传、不扣费" : "本机规则 · 不调用 AI"}
          </span>
          {step > 0 && (
            <button
              disabled={pending}
              className="btn"
              onClick={() => {
                msg("");
                next(step - 1);
              }}
            >
              上一步
            </button>
          )}
          <button
            className="btn primary"
            disabled={!valid || pending}
            onClick={() => {
              msg("");
              if (step < 2) next(step + 1);
              else if (selected && mode === "cloud" && unavailable(data,selected)) {
                run(async () => {
                  const latest = await api.editSkills<Catalog>();
                  catalog(latest);
                  const reason = unavailable(latest,latest.skills.find(s=>s.id===selected.id));
                  msg((reason || "预检通过，请核对最新价格后继续") + " · 未上传，未扣费");
                });
              } else if (selected)
                trial(
                  p,
                  script.trim(),
                  tpl,
                  selected,
                  mode === "lx" ? song : undefined,
                  mode === "cloud",
                );
            }}
          >
            {pending
              ? "处理中…"
              : step < 2
                ? "下一步"
                : published ? "请在方案中确认"
                : mode === "cloud"
                  ? unavailable(data,selected) ? "重新预检" : "开始并查看费用"
                  : running
                    ? "试剪进行中"
                    : "本机试剪 · 0 积分"}
          </button>
        </footer>
      </section>
    </div>,
    document.body,
  );
}
