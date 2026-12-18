export type LocalEdit = {
  kind: "scenes" | "caption";
  label: string;
  text?: string;
  reason?: string;
  atUs?: number;
  durationUs?: number;
  scope?: "selected" | "one" | "default";
};

const captionLabel = "添加字幕";
const quotes: Record<string, string> = { "“": "”", "「": "」", "『": "』", "‘": "’", '"': '"', "'": "'" };
const seconds = String.raw`(?:\d{1,5}(?:\.\d{1,6})?|[一二三四五六七八九十两零]{1,3})`;
const start = new RegExp("^(?:从|在|到)?(?:视频|影片)?(?:第?(" + seconds + ")秒|([0-9]{1,3}):([0-5][0-9](?:\\.\\d{1,6})?)|开头|片头|起点|最开始|(?:当前)?(?:播放头|光标))(?:开始|位置|处)?[，,\\s]*");
const until = new RegExp("^(?:到|至|[-~～])第?(" + seconds + ")秒[，,\\s]*");
const duration = new RegExp("[，,\\s]*(?:持续|显示|停留|保留|时长|维持)(?:为)?\\s*(" + seconds + ")秒(?:钟)?$");
function microseconds(value: string) {
  const digits = value.replace(/两/g, "二").replace(/[一二三四五六七八九零]/g, c => String("零一二三四五六七八九".indexOf(c)));
  if (/[^\d.]/.test(digits) || /[一二三四五六七八九零两]/.test(value)) {
    if (!/^(?:\d|[1-9]?十[1-9]?)$/.test(digits)) return NaN;
    const [tens, ones] = digits.split("十");
    if (ones !== undefined) return (Number(tens || 1) * 10 + Number(ones)) * 1e6;
  }
  return Math.round(Number(digits) * 1e6);
}

function caption(command: string): LocalEdit | null {
  const result: LocalEdit = { kind: "caption", label: captionLabel };
  const position = command.match(start);
  if (position) {
    command = command.slice(position[0].length);
    if (position[1]) {
      result.atUs = microseconds(position[1]);
      const limit = command.match(until);
      if (limit) {
        result.durationUs = microseconds(limit[1]) - result.atUs;
        command = command.slice(limit[0].length);
      }
    }
    else if (position[2]) result.atUs = Number(position[2]) * 60e6 + microseconds(position[3]);
    else if (!/播放头|光标/.test(position[0])) result.atUs = 0;
  }
  const span = command.match(duration);
  if (span) {
    if (result.durationUs != null) return null;
    command = command.slice(0, -span[0].length);
    result.durationUs = microseconds(span[1]);
  }
  const add = command.match(/^(?:添加|增加|加上|加|插入|新增|新建|放上)(?:一下)?\s*(?:一[个条段句行]|个|条|句|行(?=字幕)|段(?=字幕))?\s*(.+)$/s);
  if (!add) return null;
  const body = add[1].trim();
  const match = body.match(/^(?:字幕|文字|文本)(?:内容)?(?:是|为(?!什)|写着|写上)?\s*[:：]?\s*(.*)$/s)
    || body.match(/^(.+?)\s*(?:的)?(?:字幕|文字|文本)$/s);
  if (!match) return null;
  let text = match[1].trim();
  const end = quotes[text[0]];
  if (end) {
    if (text.length < 2 || !text.endsWith(end) || text.slice(1, -1).includes(end)) {
      return { ...result, reason: "请用一对引号标明单条字幕正文" };
    }
    text = text.slice(1, -1).trim();
  } else {
    // Do not turn style instructions, multiple actions or unsupported positioning into literal text.
    const unspecified = /^(自动|智能|双语|英文|中文|中英|对白|语音|视频|滚动|动态|特效|空白|原有|所有|全部|新的?|一个|一条|一段|一句)$/;
    const combined = /然后|并且|接着|还要|以及|同时|之后|并将|再把|再将|顺便|[，,。；;\n]\s*(再|还|又|也|接|并|把|将|不|别|请|帮|给|为|改|删|加|切|分|调|移|换|去|配|保留)/;
    const otherEdit = /(并|再|和|别|不|不要|取消)(给我|帮我)?(加|增加|添加|改|分|切|删|移|配|插|显示|调|换|去|做|设|播放|保留)|静音|裁剪|导出|转场|分割|切镜头|字幕|配音|音效|识别|转写|翻译|删除|替换/;
    const formatting = /样式|描边|特效|背景|动画|位置|字号|字体|颜色|持续|时长|上方|下方|顶部|底部|居中|左上|左下|右上|右下|片尾|开头|结尾|播放头|[\d一二三四五六七八九十两]\s*(秒|分钟)|\d+:\d+/;
    if (/[「」『』“”"]/.test(text) || unspecified.test(text) || combined.test(text) ||
        otherEdit.test(text) || formatting.test(text)) return null;
  }
  if (!text) return { ...result, reason: "请输入字幕正文，例如：添加字幕「你好」" };
  if (!Number.isSafeInteger(result.atUs ?? 0) || !Number.isSafeInteger(result.durationUs ?? 1) || (result.durationUs ?? 1) <= 0)
    return { ...result, reason: "请检查字幕起点和持续时长" };
  return { ...result, text };
}

// Only whole instructions can create an edit. A quoted caption may itself describe a command.
export function parseLocalEdit(input: string): LocalEdit | null {
  const command = input.trim().replace(/^(?:麻烦(?:你)?|请(?:你)?|劳驾)?\s*(?:帮我|给我|为我|替我|帮忙)?\s*/, "")
    .replace(/[。！!]+$/u, "").trim();
  if (!command || /[?？]$/.test(command)) return null;
  const captionIntent = caption(command);
  if (captionIntent) return captionIntent;
  const compact = command.replace(/[\s，,]/g, "");
  const target = /^(?:把|将|对)?(?:选中(?:的)?|所选(?:的)?|当前(?:的)?|这(?:一)?(?:个|段)|不同(?:的)?)?(?:视频片段|视频|素材|片段|画面)?(?:进行)?/;
  const boundary = /(?:按照|根据|按|依据)(?:每个)?(?:切镜头|镜头|场景|画面|转场)(?:变化|切换|切点|边界|变换|转换)?(?:来|进行)?/;
  const scene = compact.replace(target, "");
  const cue = scene.match(boundary);
  if (cue && cue.index !== 0 && !scene.endsWith(cue[0])) return null;
  const action = scene.replace(boundary, "").replace(target, "");
  if (!cue && !/镜头|场景|智能/.test(action)) return null;
  if (!/^(?:自动|智能)?(?:(?:分割|分开|切分|拆分|切开|分切|切割|分拆|划分)(?:一下)?(?:视频|素材|片段|画面|镜头|场景)?|(?:镜头|场景)(?:自动|智能)?(?:分割|分开|切分|拆分|切开|切割)|切镜头|分镜)(?:一下)?$/.test(action)) return null;
  return { kind: "scenes", label: "智能分割镜头", scope: /选中|所选/.test(compact) ? "selected" : /这(?:一)?(?:个|段)|当前/.test(compact) ? "one" : "default" };
}
