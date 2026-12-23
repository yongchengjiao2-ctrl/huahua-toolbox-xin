export type LocalEdit = {
  kind: "scenes" | "caption" | "music" | "sfx";
  count?: number;
  query?: string;
  libraryOnly?: boolean;
  atPlayhead?: boolean;
  fromEnd?: boolean;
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
function numberValue(value: string) {
  const digits = value.replace(/两/g, "二").replace(/[一二三四五六七八九零]/g, c => String("零一二三四五六七八九".indexOf(c)));
  if (/[^\d.]/.test(digits) || /[一二三四五六七八九零两]/.test(value)) {
    if (!/^(?:\d|[1-9]?十[1-9]?)$/.test(digits)) return NaN;
    const [tens, ones] = digits.split("十");
    if (ones !== undefined) return (Number(tens || 1) * 10 + Number(ones));
  }
  return Number(digits);
}
function microseconds(value: string) {
  return Math.round(numberValue(value) * 1e6);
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

// Audio requests must stay on the local path even when the instruction is incomplete.
// The engine receives typed fields only, never a prompt, path or client media requirement.
const musicWord = /背景音乐|背景乐|配乐|音乐|伴奏|钢琴曲|轻音乐|bgm/i;
const effectWord = /声音效果|音效|声效|sfx/i;
const soundName = /脚步声?|敲门声?|开门声?|关门声?|转场声|打雷|雨声|雷声|风声|鸟鸣声?|鸟叫声?|流水声|水声|心跳声?|掌声|笑声|爆炸声?|碰撞声?|打斗声?|键盘声|铃声|环境声|提示音/;
const source = /(?:从|在|用|使用|到|去)?(?:我的)?(?:本地|本机)?(?:个人|私人|已绑定的?)?(?:音乐音效|音乐|配乐|声音|音频|音效|素材|曲)?库(?:里面|里|中|内)?(?:的)?|(?:从|用|在)(?:本地|本机)(?=找|选|挑|加|配)/;
const timing = String.raw`(?:第?${seconds}秒(?:钟)?|\d{1,3}:[0-5]\d(?:\.\d{1,6})?)`;
const timeRange = new RegExp(String.raw`(?:从|在)?(${timing})(?:(?:到|至|[-~])(${timing}))?(?:之间|开始|位置|处|内)?`);
const lengthSpec = new RegExp(String.raw`(?:在)?(前|最后|持续|时长为?|长达|播放)(${seconds})秒(?:钟)?`);
const amount = /^(\d+|[零一二两三四五六七八九十百]+)(?:个|条|段|首|处|种|次|款|组|道|支|遍)?/;

function timeValue(value: string) {
  const [n, s] = value.split(":");
  return s == null ? microseconds(n.replace(/^第|秒钟?$/g, "")) : Number(n) * 60e6 + microseconds(s);
}

function audioIntent(command: string): LocalEdit | null {
  let rest = command.normalize("NFKC").replace(/\s+/g, "").replace(/配(?:个|点|一个|一段)乐$/, "加配乐");
  rest = rest.replace(/^(我只想|我想要|我要|我需要|我想)(?=从)/, "")
    .replace(/首歌$/, "首音乐");
  const library = rest.match(source)?.[0];
  const path = /[\\/]|(?:https?|file|smb):|\.\.|[a-z]:[^\s]*\.|\.(?:wav|mp3|m4a|aac|flac|ogg)\b/i.test(rest);
  if (!musicWord.test(rest) && !effectWord.test(rest) &&
      !(soundName.test(rest) && /配|加|选|插|找|放/.test(rest)) &&
      !((library || path) && /配|加|选|插|找|放|用|来|挑/.test(rest))) return null;

  // Preserve explicit volume changes on an existing clip, never mixed requests.
  if (/^(?:把|将)?(?:已导入|现有|选中|原有|当前)的?(?:背景音乐|音乐|音效)(?:的?音量)?(?:调低|调高|降低|提高)(?:到|至)?\d+%?$/.test(rest)) return null;
  const tail = rest.match(/(选择|选取|挑选|挑|找|选)$/)?.[0];
  if (library && tail && rest.endsWith(library + tail)) rest = rest.slice(0, -tail.length);
  rest = rest.replace(source, "");
  const music = musicWord.test(rest) || (!!library && !effectWord.test(rest) && /音乐库|配乐库/.test(library));
  const effect = effectWord.test(rest);
  const result: LocalEdit = {kind: music ? "music" : "sfx", label: music ? "本机配乐" : "本机音效"};
  if (library) result.libraryOnly = true;
  const reject = (reason: string): LocalEdit => ({...result, reason});
  if (path)
    return reject("请在左侧「音频」里绑定本机库，不要在指令中填写路径或网址");
  if (/不要|不想|不需要|不再|不加|不用|禁止|别给|别加|别配|取消|先别|暂不|请勿|^别|^勿/.test(rest))
    return reject("已识别到否定指令，不会添加音频");
  if (/云端|付费|联网|在线|上传|下载|生成|合成|作曲|洛雪/.test(rest))
    return reject("这里仅从本机库选取音频，请指定本机配乐或音效");
  if ((library && /音效库/.test(library) && !library.includes("音乐") && music) ||
      (library?.includes("音乐库") && effect)) return reject("请选择与音频类别一致的本地库");
  if ((music && effect) || /然后|并且|同时|顺便|再加|再配|接着|以及|或者|还是|(?<!柔|温|平|缓)和|[或与及+、;?]|字幕|剪切|裁剪|分割|删除|替换|音量|静音|导出|配音(?!效|乐)/.test(rest))
    return reject("请一次指定一种音频和一个操作");
  rest = rest.replace(/[,。!]/g, "");

  rest = rest.replace(/(\d+(?:\.\d+)?)(?=(?:-|~|至|到)第?\d+(?:\.\d+)?秒)/, "$1秒");
  const length = rest.match(lengthSpec);
  if (length) {
    result.durationUs = microseconds(length[2]);
    if (length[1] === "最后") result.fromEnd = true;
    else if (length[1] === "前") result.atUs = 0;
    rest = rest.replace(length[0], "");
  }
  const range = rest.match(timeRange);
  const cursor = rest.match(/(?:在|从)?(?:当前)?(?:播放头|光标)(?:处|位置|开始)?/);
  const beginning = rest.match(/(?:从|在)?(?:片头|开头|最开始)(?:处|开始)?/);
  const selection = rest.match(/(?:给|在|为)?(?:选中|所选)(?:的)?(?:视频片段|片段|视频|区间)?(?:里|中)?/);
  if ([range, cursor, beginning, selection, result.fromEnd || result.atUs === 0].filter(Boolean).length > 1 ||
      (range?.[2] && length)) return reject("请只指定一个音频时间范围");
  if (range) {
    if (!range[2] && !/^(?:从|在|第)|(?:开始|位置|处)$/.test(range[0])) {
      if (length) return reject("请明确音频起点和持续时长");
      result.durationUs = timeValue(range[1]);
    } else result.atUs = timeValue(range[1]);
    if (range[2]) result.durationUs = timeValue(range[2]) - (result.atUs ?? 0);
    rest = rest.replace(range[0], "");
  } else if (beginning) {
    result.atUs = 0;
    rest = rest.replace(beginning[0], "");
  } else if (cursor) {
    result.atPlayhead = true;
    rest = rest.replace(cursor[0], "");
  } else if (selection) {
    result.scope = "selected";
    rest = rest.replace(selection[0], "");
  }
  if (!Number.isSafeInteger(result.atUs ?? 0) || !Number.isSafeInteger(result.durationUs ?? 1) ||
      (result.durationUs ?? 1) <= 0) return reject("请检查音频起点和持续时长");

  const byPicture = /(?:根据|按照|按|结合|匹配)(?:视频)?(?:画面|场景|镜头|节奏|内容|剧情)(?:变化)?(?:来)?/;
  const target = /(?:给|为|在|帮|替)?(?:这段|这个|整个|当前)?(?:全片|整段视频|视频|影片|片子|画面|短片)(?:里|中|上)?/;
  rest = rest.replace(/(?:符合|适合|贴合|匹配)(?:视频)?画面的/g, "")
    .replace(byPicture, "").replace(target, "").replace(/^(?:帮我|给我|为我|替我)/, "")
    .replace(/^(?:我想要?|我需要|想要|需要|请)(?=[一二两三四五六七八九十\d个首段条])/, "加")
    .replace(/^(?:我想要?|我需要|想要|需要|请)/, "")
    .replace(/(?:不同的|不重复的|本地|本机|智能|自动|随机|合适的|合适|适合的)/g, "");
  const verb = /^(?:来|添加|增加|加上|加点|加入|加|插入|新增|找出|找个|找|选择|挑选|挑|选取|选|推荐|安排|放上|放|铺上|配上|匹配|配(?!乐))(?:一下)?/;
  const action = rest.match(verb);
  if (!action && !/^配乐$/.test(rest)) return reject("请明确要从本机库添加的音乐或音效");
  if (action) rest = rest.slice(action[0].length);
  rest = rest.replace(/^(?:一点|点)/, "");
  const number = rest.match(amount);
  result.count = number ? numberValue(number[1]) : 1;
  if (!Number.isInteger(result.count) || result.count < 1 || result.count > 20)
    return reject("每次可添加 1 到 20 条音频");
  rest = number ? rest.slice(number[0].length) : rest.replace(/^[个条首段]/, "");

  const word = rest.match(music ? musicWord : effectWord);
  if (word) {
    if (word.index !== 0 && !rest.endsWith(word[0])) return reject("请明确一种音频类别");
    const keyword = word[0];
    rest = rest.replace(keyword, "").replace(/^(?:类别|类型|风格)(?:是|为)?/, "")
      .replace(/^[:：]|^的|的$/g, "").replace(/(?:一点|一些)$/, "");
    if (keyword === "钢琴曲") rest += "钢琴";
    if (keyword === "轻音乐") rest += "轻柔";
  } else if (!soundName.test(rest) && !(library && !rest && /(?:音乐|配乐|音效)库/.test(library))) {
    return reject("请明确要添加配乐还是音效");
  }
  rest = rest.replace(/的声音$/, "");
  const uncertain = /不|别|无须|再|并|还要|需要|要求|先|后|顺序|重复|一共|第|几|若干|些|数条|多条|多个|每|另外|吗|么|如何/;
  const extraAction = /剪|删|改|取消|去掉|插入|加|选|找|放在|开始|结束|播放|调|淡入|淡出|循环|保留|做成|移除|移动|切开|换成|停止/;
  const extraTarget = /秒|分钟|小时|片尾|片头|库|音效|声效|音乐|配乐|条|首|段|个|两|三|四|五|六|七|八|九|十/;
  if (rest && (!/^[\p{L}]{1,20}$/u.test(rest) || uncertain.test(rest) || extraAction.test(rest) || extraTarget.test(rest)))
    return reject("请写明数量、单一类别和时间范围，例如：添加 3 条脚步音效");
  if (rest) result.query = rest;
  return result;
}

// Only whole instructions can create an edit. A quoted caption may itself describe a command.
export function parseLocalEdit(input: string): LocalEdit | null {
  const command = input.trim().replace(/^(?:麻烦(?:你)?|请(?:你)?|劳驾)?\s*(?:帮我|给我|为我|替我|帮忙)?\s*/, "")
    .replace(/[。！!]+$/u, "").trim();
  if (!command) return null;
  const captionIntent = caption(command);
  if (captionIntent && !/[?？]$/.test(command) && (/[「“『"]/.test(command) || !/(音乐|配乐|音效|声效|bgm)/i.test(command))) return captionIntent;
  const audio = audioIntent(command);
  if (audio) return audio;
  if (/[?？]$/.test(command)) return null;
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
