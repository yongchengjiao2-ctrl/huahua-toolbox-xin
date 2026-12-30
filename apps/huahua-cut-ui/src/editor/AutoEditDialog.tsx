import { Button, Dialog } from "@hh/ui";
import { ArrowLeft, ArrowRight, Check, Clapperboard, AudioLines, Captions, Film, Music2, Palette, Scissors, Gauge } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import "./auto-edit.css";

// Only broad requests open this dialog. Explicit editing instructions, quoted
// text, negative requests and questions still go through the normal parser.
export function needsAutoEdit(request: string) {
  const text = request.replace(/[\s。！!]+/g, "");
  return /^(?:你好|可以|请你?|麻烦|我要|我想要?|我需要|帮我|给我|为我|直接|先|把|将|对|选中|所选|的|这些|这个|一键|当前|整条|整段|主轨|视频|时间线|片段|素材|进行)*(?:自动剪辑|智能剪辑|一键剪辑|自动精剪|智能精剪|自动剪片|自动改片|剪辑|剪片|粗剪|精剪|剪一下|剪好)(?:一下|好|这个|该|这段|这条|整个|全部|所有|文件夹|文件|里|里面|的|视频|影片|片子|素材|内容|片段|短剧|时间线|成片|主轨|一遍|下|吧)*(?:[，,、]?(?:不|暂不|先不|不要)导出(?:成片|视频)?)?$/.test(text);
}

const questions = [
  { title: "这是什么类型的片子？", icon: Film, name: "片型", choices: [
    ["短剧", "对白和情节优先，按镜头变化切分", "片型短剧"],
    ["剧情片", "适当留白，给人物反应留时间", "片型剧情片"],
    ["口播访谈", "保留已有镜头，收紧静音停顿", "片型口播访谈"],
    ["旅行记录", "保留景物的停留时间", "片型旅行记录"],
    ["产品展示", "突出细节，节奏紧凑", "片型产品展示"],
    ["其他", "从自然节奏开始", "片型其他"],
  ] },
  { title: "需要重新分镜吗？", icon: Clapperboard, name: "分镜", choices: [
    ["自动识别镜头", "检测画面切换，在真实切点分割，已分离的原声跟随画面", "识别镜头分镜"],
    ["保留原分镜", "不在现有片段内部新增切点", "保留原分镜"],
  ] },
  { title: "想要什么剪辑节奏？", icon: Gauge, name: "节奏", choices: [
    ["舒缓", "保留更多停顿，每段最多精简 0.35 秒", "节奏舒缓"],
    ["自然", "清理明显空白，每段最多精简 0.7 秒", "节奏自然"],
    ["紧凑", "压缩无声停顿，每段最多精简 1.1 秒", "节奏紧凑"],
    ["保留原节奏", "不修剪、不去重、不变速，保留原时长", "保留原节奏"],
  ] },
  { title: "原声怎么处理？", icon: AudioLines, name: "原声", choices: [
    ["保持音画同步", "跟随画面剪切，保留现有音量和音轨", ""],
    ["分离原声", "单独放入原声轨，已经分离的声音不重复添加", "分离原声"],
  ] },
  { title: "需要什么字幕？", icon: Captions, name: "字幕", choices: [
    ["保持现状", "沿用当前字幕，不新增", ""],
    ["原声字幕", "本机识别对白，跳过已有字幕的时段", "听写原文字幕"],
    ["中英双语", "有字幕就沿用时间码补译，缺少字幕时先在本机听写", "生成中英双语字幕"],
    ["已有字幕去标点", "仅清理所选画面时段内的字幕，保留原来的语言", "字幕去标点"],
  ] },
  { title: "画面要怎样调整？", icon: Palette, name: "画面", choices: [
    ["保留原画面", "不调整色彩和肤质", ""],
    ["自动调色", "逐段分析明暗和颜色", "自动调色"],
    ["自动调色与轻度美颜", "调整画面并轻微柔肤", "自动调色，轻度美颜"],
  ] },
  { title: "要添加音乐和音效吗？", icon: Music2, name: "配乐", choices: [
    ["不添加", "保留工程里已有的声音", ""],
    ["添加背景音乐", "从已接入的本机库匹配音乐", "从本地库添加背景音乐"],
    ["添加音乐和音效", "从本机库选曲并在合适的切点放置音效", "从本地库添加背景音乐和音效"],
    ["只加音效", "按镜头切点安排本机音效", "从本地库添加音效"],
  ] },
] as const;

// First two defaults are shot detection and pace. Editing choices always
// override genre defaults, including when going back to change a genre.
const defaults = [[0, 1], [0, 0], [1, 2], [0, 0], [0, 2], [0, 1]];
export interface AutoDraft { id: string; rev: number; refs: string; scope: string; hasCaptions: boolean; film?: "comic" | "commerce"; durationUs: number; fromInput: boolean; imported?: number; original?: string }
export function AutoEditDialog({draft, cancel, submit}: {draft: AutoDraft; cancel: () => void; submit: (command: string) => void}) {
  const [step, setStep] = useState(0);
  const [answers, setAnswers] = useState([0, 0, 1, 0, 0, 0, 0]);
  const [aiMusic, setAiMusic] = useState(false);
  const [clean, setClean] = useState(false);
  const [overrides] = useState(() => new Set<number>());
  const heading = useRef<HTMLHeadingElement>(null);
  const current = questions[step];
  const last = step === questions.length;
  const Icon = current?.icon ?? Scissors;
  const selected = questions.map((q, i) => q.choices[answers[i]]);
  const useAI = aiMusic && !!answers[6];
  const command = ["自动剪辑视频", ...selected.map(([, , a], i) => i === 6 && useAI ? "让AI" + a : a),
    clean && (answers[4] === 1 || answers[4] === 2) ? "字幕去标点" : ""].filter(Boolean).join("，");
  const pick = (value: number) => {
    const next = answers.slice();
    next[step] = value;
    if (!step) {
      if (!overrides.has(1)) next[1] = defaults[value][0];
      if (!overrides.has(2)) next[2] = defaults[value][1];
    } else overrides.add(step);
    setAnswers(next);
  };
  useEffect(() => { heading.current?.focus({preventScroll: true}); }, [step]);
  return <Dialog open onClose={cancel} title="自动剪辑" description={draft.scope} width={548}
    footer={<>
      <Button variant="ghost" onClick={cancel}>取消</Button>
      {step > 0 && <Button variant="ghost" icon={<ArrowLeft />} onClick={() => setStep(step - 1)}>上一步</Button>}
      <Button variant="primary" icon={last ? <Scissors /> : <ArrowRight />} onClick={() => last ? submit(command) : setStep(step + 1)}>
        {last ? "生成剪辑预览" : step === questions.length - 1 ? "核对方案" : "下一步"}
      </Button>
    </>}>
    <div className="auto-edit">
      <div className="auto-progress" aria-hidden>{Array.from({length: questions.length+1}, (_, i) => <i key={i} className={i <= step ? "active" : ""}/>)}</div>
      <div className="auto-heading"><Icon size={19} /><h3 tabIndex={-1} ref={heading}>{current?.title ?? "核对剪辑方案"}</h3>
        <small>{step + 1} / {questions.length + 1}</small></div>
      {current ? <>
        <div className={"auto-options" + (step === 0 ? " genres" : "")} role="group" aria-label={current.title}>
          {current.choices.map(([title, hint], j) => <button key={title} type="button"
            aria-pressed={answers[step] === j} disabled={step === 4 && j === 3 && !draft.hasCaptions} onClick={() => pick(j)}>
            <span>{title}{answers[step] === j && <Check size={15} />}</span>
            <small>{step === 4 && j === 3 && !draft.hasCaptions ? "当前工程还没有字幕" : hint}</small>
          </button>)}
        </div>
        {step === 4 && (answers[4] === 1 || answers[4] === 2) && <label><input type="checkbox" checked={clean} onChange={e => setClean(e.target.checked)} />同时去掉字幕标点</label>}
        {step === 6 && !!answers[6] && <label><input type="checkbox" checked={aiMusic} onChange={e => setAiMusic(e.target.checked)} />让 AI 从匿名候选中挑选，文件留在本机</label>}
        {step === 0 && <p>片型只推荐分镜和节奏，后面可以逐项调整。</p>}
        {step === 2 && answers[2] !== 3 && <p>检查重复镜头和纯黑空镜，保护原声和字幕。不会改变播放速度。</p>}
      </> : <>
        <div className="auto-review">{questions.map((q, i) => <button key={q.name} onClick={() => setStep(i)} type="button">
          <small>{q.name}</small><span>{selected[i][0]}{i===4 && [1,2].includes(answers[4]) && clean && " · 去标点"}{i===6 && useAI && " · AI 选配"}</span><span>修改</span>
        </button>)}</div>
        <p>生成预览后可决定是否写入时间线。不会自动导出。{answers[4]===2 && "补译前会单独确认是否发送对白文字。"}</p>
      </>}
    </div>
  </Dialog>;
}
