import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { create } from "zustand";
import { FileText, FolderOpen, Radio, ScanLine, X } from "lucide-react";
import { api } from "@/lib/api";
import { native } from "@/lib/native";
import { useCut } from "@/lib/store";
import type { MusicItem, Project } from "@/lib/types";
import "./script-flow.css";

type Skill = {
  id: string;
  name: string;
  category: string;
  summary: string;
  prompt: string;
  channelName: string;
  soundMode?: string;
  enabled?: boolean;
  pointsPerMinute: number | null;
  editPoints: number | null;
};
type Catalog = { source: string; skills: Skill[] };
type Job = {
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
async function trial(
  p: Project,
  script: string,
  template: string,
  skill: Skill,
  lx?: MusicItem,
) {
  if (useFlow.getState().job?.running) return;
  let pid = p.id;
  let stage = 0;
  const update = (status: string, running = true, notes?: string[]) =>
    useFlow.setState({
      wizard: false,
      job: {
        pid,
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
  update("准备素材");
  const st = useCut.getState();
  st.setAgentTab("chat");
  try {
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
      await st.importPaths(p.media.map((m) => m.path));
      check();
      if (useCut.getState().project?.media.length !== p.media.length)
        throw Error("部分素材未成功引用，请检查路径后重试");
      if (!useCut.getState().project?.media.some((m) => m.kind !== "audio"))
        throw Error("未能引用画面，请检查素材路径");
    }
    stage = 1;
    update("正在检测镜头与停顿");
    let a = await api.analyze(pid, false);
    while (a.running && !a.paused) {
      await wait();
      check();
      a = await api.analysis(pid);
    }
    if (a.paused) throw Error("分析已暂停，请恢复分析后重试");
    check();
    stage = 2;
    update("剧本分句、去重、匹配画面");
    const sb = await api.buildStoryboard(pid, {
      script,
      template,
      editSkillId: skill.id,
      editPrompt: skill.prompt,
      soundMode: lx ? "lx" : "local",
      useAI: false,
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
    const result = await api.sound<{ events?: Cue[] }>(
      "/api/cut/sfx/auto-plan",
      { ...request, mode: "local", includeMusic: true, startUs: 0, endUs: 0 },
    );
    const events = (result.events || [])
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
      <b>{job.name} · 本机试剪</b>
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
      <small>本次 0 积分 · 云端改片{price(job.edit, "次")}（未开放）</small>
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
  const options =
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
        : selected && mode !== "cloud" && !running;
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
                    ["cloud", "画面分析", "收费 · 暂未开放", ScanLine],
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
                <p>仅预览 · 不上传画面</p>
              )}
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
            {mode === "cloud" ? "云端已锁定" : "本机规则 · 不调用 AI"}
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
              else if (selected)
                trial(
                  p,
                  script.trim(),
                  tpl,
                  selected,
                  mode === "lx" ? song : undefined,
                );
            }}
          >
            {pending
              ? "处理中…"
              : step < 2
                ? "下一步"
                : mode === "cloud"
                  ? "云端未开放"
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
