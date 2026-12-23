import { useLayoutEffect, useRef, type ReactNode } from "react";
import { Film } from "lucide-react";
import "./agent.css";

export type FeedItem = { at:number; key:string; node:ReactNode };

// Task events can contain the gateway code or the desktop's fixed Chinese message.
const guidance = [
  ["agent_audio_required", "当前工程没有独立音频素材", "请先导入音频文件，或输入「为我增加一个背景音乐」，确认显示「本机免费」后发送。"],
  ["agent_local_audio", "本地音效库只能在本机使用", "在「音频 → 本机库」绑定素材，输入「为我增加 1 条音效 从本地音效库中」，确认显示「本机免费」后发送。"],
  ["agent_target_required", "无法确定要修改的片段或素材", "请选中目标片段，或在指令中写明轨道和片段位置。"],
  ["agent_time_range", "操作时间超出片段或素材范围", "请检查起止时间和时长。分割点须落在片段内部，不能选在首尾。"],
  ["agent_unsupported", "当前不支持该操作", "可尝试裁短、分割、移动、删除、字幕、音量或转场。配乐和音效可用本机预览。"],
  ["agent_tool_denied", "所选 Skill 没有开放这项操作", "请在输入框旁换一个 Skill 再发，或联系站长开放。"],
  ["agent_instruction_conflict", "返回的动作与本轮指令冲突", "请拆分指令，每次只描述一个目标和操作，逐项预览后再应用。"],
  ["agent_action_limit", "一次最多处理 64 个动作", "请减少操作数量或分批提交，每批确认后再处理下一批。"],
] as const;

function guidanceFor(raw: string) {
  return guidance.find(([code, reason]) => raw.includes(code) || raw.includes(reason));
}

// Only show known explanations. Errors may contain provider payloads, paths or credentials.
export function chatReason(raw = "") {
  const guide = guidanceFor(raw);
  if (guide) return guide[1];
  const reasons: [RegExp,string][] = [
    [/还没有素材/, "项目里还没有素材，先导入视频、图片或声音再发送"],
    [/已有任务在进行|正在执行/, "这个项目已有任务在进行"],
    [/磁盘空间/, "任务记录保存失败，请检查磁盘空间"],
    [/agent_invalid_stream|中途断了/, "模型的回复中途断了"],
    [/agent_empty_body|没有给出内容/, "模型没有给出内容"],
    [/agent_invalid_tool|没有的工具/, "模型用了这个 Skill 没有的工具"],
    [/agent_invalid_response|步骤不完整/, "模型给的步骤不完整"],
    [/本轮指令不符/, "改片动作与当前时间线或本轮指令不符"],
    [/主轨放入视频|没有视频|未找到视频/, "请先在主轨放入视频，或选中要分割的视频片段"],
    [/解锁|轨道锁定/, "请先解锁要编辑的轨道"],
    [/未发现|没有切点|未检测到/, "未发现新的镜头切点"],
    [/正在分析|正在生成预览/, "当前草稿正在分析，请稍候"],
    [/账号、选区|草稿已|工程已|版本|项目已|选区已/, "草稿或选区已变化，请核对后重新预览"],
    [/无法核实余额|余额不足|价格已|模式已|上次确认结果未知|冻结金额/, "请核对账号、余额和任务记录后再发送"],
    [/鉴权|授权|登录|权限|401|403/, "登录已失效或没有权限，请重新登录"],
    [/超时|timeout/i, "模型太久没有回应"],
    [/网络|离线|中断|fetch|连接/i, "网络断了一下，请先看看任务进度"],
    [/agent_shots_required|本机分析视频|镜头切点|镜头检测/, "需要先在本机检测镜头切点"],
    [/agent_no_action|没有.*动作|未.*动作/, "没有识别出可执行的剪辑动作"],
    [/agent_invalid_action|越界|无效动作|动作.*无效/, "剪辑动作与当前片段或时间范围不匹配"],
    [/agent_single_step|单步/, "这个 Skill 的步骤设置不对，请联系站长"],
    [/响应|供应商|模型服务|agent_invalid_response/, "模型服务没有正常返回结果"],
    [/过期/, "预览已过期，请重新生成"],
  ];
  return reasons.find(([pattern])=>pattern.test(raw))?.[1] || "未能完成这次修改，请核对草稿和指令";
}

export type RoundCost = { label: string; tone?: "success" | "accent" | "info" | "neutral" };

/** 一轮对话：上面是用户指令（引用的片段显示成 @ Token），左侧是一张「改片方案卡」；出错时是「报错卡」，可「重试」 */
export function ChatRound({at,text,status,success,error,onEdit,children,local,refs,cost,previewing,skill,title:named}:{
  local?:boolean;at:number;text:string;status:string;success?:boolean;error?:string;onEdit?:()=>void;children?:ReactNode;
  refs?:string[];cost?:RoundCost;previewing?:boolean;
  /** 这一轮用的 Skill 名 */ skill?:string; /** 卡片标题，不给就按状态写 */ title?:string;
}) {
  const ref=useRef<HTMLElement>(null);
  const time=new Date(at);
  useLayoutEffect(()=>{
    const row=ref.current,body=row?.closest(".chat-body");
    if(!row || !body || row!==Array.from(body.querySelectorAll(".chat-round")).at(-1))return;
    const bottom=row.getBoundingClientRect().bottom-body.getBoundingClientRect().bottom;
    if(bottom>0)body.scrollTop+=bottom;
  },[status,error,at]);
  const explanation=local?error:chatReason(error);
  const suggestion=local?undefined:guidanceFor(error||"")?.[2];
  const help=suggestion ? suggestion : local&&/本地音乐库|本地音效库|本机素材库/.test(explanation||"")
    ?"打开「音频 → 本机库」，绑定目录或补充素材后重新扫描。也可调整数量或关键词。"
    :/模型/.test(explanation||"")
    ?"草稿没有改动，积分会退回。可以重试；一直不行请换一个 Skill 或联系站长。"
    :explanation?.includes("镜头")?"可选中视频后再按镜头分割。":"请检查目标片段、时间范围和操作内容，再编辑指令。不会自动重发。";
  const title=named||(error?"这轮没有改成":success?"剪辑已完成":/撤销/.test(status)?"已撤销整组":/取消/.test(status)?"已取消":previewing?"等待确认":/变化/.test(status)?"需要重新生成":/正在应用|应用确认/.test(status)?"正在执行":"正在规划");
  const working=title==="正在规划";
  return <article className="chat-round" ref={ref}>
    <div className="chat-user">
      {!!refs?.length&&<div className="chat-refs">{refs.map((r,i)=><span key={i} className="chat-token"><Film/>{r}</span>)}</div>}
      <div className="chat-request">{text}</div>
      <time dateTime={time.toISOString()} title={time.toLocaleString()}>{local&&"本机免费 · "}{time.toLocaleTimeString("zh-CN",{hour12:false})}</time>
    </div>
    <div className={"chat-card pc"+(error?" is-error":success?" is-done":"")}>
      <div className="pc__h"><b>{title}</b><span>{skill}</span></div>
      <div role="status" className="chat-status"><span>{status}{error&&" · "+explanation}</span></div>
      {working&&<div className="pc__bar is-busy"><i/></div>}
      {children}
      {error&&<div className="chat-repair">
        <details onToggle={e=>{if(e.currentTarget.open)e.currentTarget.scrollIntoView({block:"nearest"})}}><summary>查看原因</summary><p>{help}</p></details>
        {onEdit&&<button type="button" className="btn" title="把这条指令放回输入框，核对价格后再发送" onClick={onEdit}>重试</button>}
      </div>}
      {cost&&<div className="chat-cost">{cost.label}</div>}
    </div>
  </article>;
}
