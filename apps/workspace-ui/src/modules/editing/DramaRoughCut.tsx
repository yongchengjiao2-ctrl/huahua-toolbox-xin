import { useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  ArrowRight,
  Check,
  CheckCircle2,
  Copy,
  Film,
  FlaskConical,
  Globe,
  ListOrdered,
  Palette,
  Scissors,
  Search,
  Sparkles,
  Subtitles,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import { copyText } from "@/core/format";
import { navigate } from "@/core/router";
import { useSession } from "@/core/session";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  Field,
  FormGrid,
  Input,
  Page,
  PageHeader,
  Panel,
  Segmented,
  Select,
  Switch,
  Table,
  Tabs,
  Textarea,
  Tooltip,
  toast,
} from "@/ui";
import { useEditStore } from "./editStore";
import {
  RATIO_OPTIONS,
  fmtMsToSrtTime,
  resolveCanvasDimensions,
  type EditProject,
  type SubtitleStyleConfig,
} from "./editTypes";
import { useSessionState } from "@/modules/create/shared";
import { InlineMediaUploadButton, useEditingRuntime } from "./SandboxBar";
import { SandboxPathInput, SCRIPT_FILE_FILTERS } from "./SandboxPathInput";
import { SubtitleStyleStudio } from "./SubtitleStyleStudio";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";

// 纯本机 FFmpeg + 离线语音识别模型驱动（无云端大模型 AI 依赖）
const ROUGHCUT_ENGINE_OPTIONS = [
  { value: "auto", label: "离线语音识别 + FFmpeg 均衡模式（推荐 · 识别准且快，适合绝大多数短剧）" },
  { value: "python", label: "离线语音识别精修模型（高准度 · 本地 ASR 模型逐句对齐，适合复杂背景音）" },
  { value: "vad_fallback", label: "纯 FFmpeg 静音波形切分（速度最快 · 秒级对齐，适合清晰干音配音）" },
];

const ENGINE_USED_LABELS: Record<string, string> = {
  python_roughcut: "本地语音识别模型精修对齐",
  python_overseas: "海外双语本地语音识别对齐",
  silero_vad_align: "本地 VAD 语音活动检测对齐",
  ffmpeg_silencedetect_align: "纯 FFmpeg 静音波形切分对齐",
  asr_cues_align: "外部字幕时间轴核验对齐",
  script_review: "纯字幕台词预检（未伪造时间轴）",
};

const DOMESTIC_PLACEHOLDER = `粘贴整集或整部短剧剧本原文（自动过滤场次/镜号/动作△/音效/屏幕字，零遗漏提取全部对白）：
示例支持格式：
第1集
场景：古刹庭院 夜 内景
人物：萧寒、苏晚
△ 狂风震碎木门，积雪卷入大殿。
【屏幕字：禁地古刹】
萧寒（冷笑/OS）：（拔剑音效）是谁在门外装神弄鬼？交出寒冰王冠！
苏晚（内心独白）：他战力竟然飙升了3.14倍……（倒吸凉气）[后退半步]这怎么可能？！
夜枭猛地转身冷喝：“三息之内不退，休怪剑下无情！”
旁白：风雪未歇，真正的较量才刚刚开始。`;

const OVERSEAS_PLACEHOLDER = `粘贴海外漫剧英文或中英双语剧本原文（自动过滤 Shot 头、[On-screen text] 与音效括号）：
示例：
Shot 01
[On-screen text: Forbidden Temple]
Who dares hide outside in the snowstorm? | 是谁敢在风雪门外藏头露尾？
(gasps) His power surged 3.14 times... Don't blink! | 他的战力暴涨了3.14倍……千万别眨眼！`;

export interface ExtractedScriptDialogueItem {
  index: number;
  speaker: string;
  voiceTag?: string;
  text: string;
  textEn?: string;
  sourceLine: number;
}

export interface CleanScriptExtractionResult {
  items: ExtractedScriptDialogueItem[];
  filteredCount: number;
  cleanedScriptForApi: string;
  plainSubtitlesText: string;
}

const META_HEADER_KEY_SET = new Set([
  "剧名",
  "片名",
  "项目",
  "项目名",
  "编剧",
  "导演",
  "集数",
  "场次",
  "场景",
  "时间",
  "地点",
  "人物",
  "角色",
  "主要人物",
  "出场人物",
  "人物小传",
  "人物介绍",
  "人物状态",
  "角色设定",
  "内景",
  "外景",
  "内外景",
  "日",
  "夜",
  "晨",
  "昏",
  "日景",
  "夜景",
  "正文",
  "剧本正文",
  "镜号",
  "镜头",
  "分镜",
  "shot",
  "scene",
  "bgm",
  "音效",
  "音乐",
  "配乐",
  "环境音",
  "转场",
  "画面",
  "画面描述",
  "景别",
  "运镜",
  "机位",
  "动作",
  "表情",
  "时长",
  "字幕",
  "花字",
  "屏幕字",
  "道具字",
  "画面字",
  "备注",
  "提示",
  "提示词",
  "prompt",
  "特效",
  "vfx",
  "sfx",
]);

const RE_EPISODE_HEADER = /^第\s*[0-9一二三四五六七八九十百千万零两]+\s*[集章节幕场回部季](?:\s*$|[\s：:·\-—_【\[(].*)/;
const RE_META_LINE =
  /^(?:剧名|片名|项目|编剧|集数|场次|场景|时间|地点|人物|角色|人物小传|人物介绍|人物状态|角色设定|内景|外景|日|夜|晨|昏|正文|BGM|音效|音乐|配乐|环境音|转场|画面|景别|运镜|机位|时长|屏幕字|花字|道具字|备注|提示|提示词|Prompt|特效|VFX|SFX)(?:[：:\s]|$)/i;
const RE_BIO_BLOCK_START = /^(?:人物小传|人物介绍|人物状态|角色设定|主要人物|出场人物)\s*[：:]?\s*$/;
const RE_SCENE_CODE_LINE = /^(?:场次?\s*)?\d+\s*[-.]\s*\d+(?:\s+[日夜晨昏内外景\u4e00-\u9fa5]+|\s*$)/;
const RE_SHOT_PURE_LINE = /^(?:镜号|镜头|分镜|Shot|SHOT)\s*[0-9A-Za-z.\-_]*\s*$/;
const RE_SHOT_TECH_HEADER =
  /^(?:镜号|镜头|分镜|Shot|SHOT)\s*[0-9A-Za-z.\-_]+\s*(?:[：:|\-]\s*)?(?:景别|画面|运镜|机位|时长|【(?:屏幕字|花字|道具字|字幕|转场|闪回|卡黑))/i;
const RE_TRIANGLE_ACTION = /^[△▲▽▼]/;
const RE_SRT_INDEX = /^\d+$/;
const RE_SRT_TIMECODE = /^\d{1,2}:\d{2}:\d{2}[,.:]\d{2,3}\s*-->\s*\d{1,2}:\d{2}:\d{2}/;

const RE_STANDALONE_NON_DIALOGUE_TAG =
  /^(?:【\s*(?:屏幕字|花字|字幕|道具字|画面字|地点|时间|提示|系统提示|音效|环境音|音乐|BGM|配乐|闪回|闪白|回忆|转场|切镜|完|本集完|全剧终|卡黑|黑场|空镜)[^】]*】|\[\s*(?:On-screen\s*text|Screen\s*text|Caption|Prop|Sign|SFX|BGM|Music|Transition|Flashback|Cut\s*to|End|Blackout)[^\]]*\]|（\s*(?:音效|环境音|BGM|音乐|配乐|转场|闪回|画面|黑场|卡黑|完|无台词|空镜)[^）]*）|\(\s*(?:SFX|BGM|Music|Transition|Flashback|Blackout|End|No\s*dialogue)[^)]*\))\s*$/i;

const RE_INLINE_TECH_FULL_BRACKET =
  /【\s*(?:屏幕字|花字|字幕|道具字|画面字|音效|环境音|音乐|BGM|配乐|转场|闪回|闪白|画面|景别|运镜|备注|提示|卡黑|黑场|完)[^】]*】/gi;

const RE_INLINE_SQUARE_BRACKET = /\[[^\]]{1,48}\]/g;
const RE_INLINE_PAREN_ZH = /（[^）]{1,36}）/g;
const RE_INLINE_PAREN_EN = /\([^)]{1,40}\)/g;

const RE_VOICE_TAG_TOKEN = /(?:^|[\s/、，,|])(OS|V\.?O\.?|内心独白|内心OS|内心|独白|画外音|旁白|混响|电话音|心声)(?:$|[\s/、，,|])/i;
const RE_SYSTEM_SPEAKER = /^(?:系统音|系统提示音|系统播报|系统|提示音|机械音|电子音)$/;

/**
 * 将单条长台词按句末标点 `。！？；` 切分为适合短剧字幕条的短句：
 * - 严格保护小数点（如 `3.14倍`、`9.9元`）、英文缩写（`Mr.`、`Dr.`、`U.S.`）与省略号（`……`、`...`）不断句；
 * - 连续情绪标点（如 `？！`、`！！`、`……！`）完整保留在同一句末尾。
 */
export function splitDialogueIntoSubtitleClauses(rawText: string): string[] {
  const text = rawText.replace(/\s+/g, " ").trim();
  if (!text) return [];

  const clauses: string[] = [];
  let buf = "";

  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    buf += ch;

    const isZhEnd = ch === "。" || ch === "！" || ch === "？" || ch === "；";
    const isAsciiEnd = ch === "!" || ch === "?" || ch === ";";

    if (!isZhEnd && !isAsciiEnd) continue;

    // 吸收紧随其后的连续句末标点或闭合引号（如 ？！ / ！！）
    while (i + 1 < text.length && /[。！？!?；;”"」』']/.test(text[i + 1])) {
      i++;
      buf += text[i];
    }

    const trimmed = buf.trim();
    if (trimmed) {
      clauses.push(trimmed);
    }
    buf = "";
  }

  const tail = buf.trim();
  if (tail) {
    // 若尾段仅剩闭合标点，并入上一句
    if (clauses.length > 0 && /^[”"」』'….\s]+$/.test(tail)) {
      clauses[clauses.length - 1] += tail.trim();
    } else {
      clauses.push(tail);
    }
  }

  return clauses.map((c) => c.replace(/^[，,、\s]+/, "").trim()).filter(Boolean);
}

function stripInlineNonDialogue(
  input: string,
  speaker: string
): { cleaned: string; strippedAnnotations: number } {
  let count = 0;
  let text = input;

  // 1. 移除【屏幕字/花字/道具字/音效/BGM/转场/闪回/卡黑...】
  text = text.replace(RE_INLINE_TECH_FULL_BRACKET, () => {
    count++;
    return "";
  });

  // 若说话人为系统音，例如 系统音：【叮，宿主战力提升3.14倍！】，解包保留真实播报文字
  if (RE_SYSTEM_SPEAKER.test(speaker)) {
    text = text.replace(/【([^】]+)】/g, "$1");
  } else {
    // 非系统音中的残余【动作/画面提示】若含典型非台词关键词同样剥离
    text = text.replace(/【([^】]{1,28})】/g, (full, inner: string) => {
      if (/(?:音效|动作|神态|表情|特写|切镜|镜头|字幕|道具|花字|BGM|配乐|转场|闪回|黑场|卡黑)/i.test(inner)) {
        count++;
        return "";
      }
      return inner;
    });
  }

  // 2. 移除行内方括号动作/屏幕字批注，如 [拍桌]、[冷笑]、[On-screen text: ...]
  text = text.replace(RE_INLINE_SQUARE_BRACKET, () => {
    count++;
    return "";
  });

  // 3. 移除行内圆括号舞台动作/音效/情绪批注，如（拔剑音效）、（倒吸凉气）、（冷笑转身）、(gasps)
  text = text.replace(RE_INLINE_PAREN_ZH, () => {
    count++;
    return "";
  });
  text = text.replace(RE_INLINE_PAREN_EN, () => {
    count++;
    return "";
  });

  return {
    cleaned: text.replace(/\s{2,}/g, " ").trim(),
    strippedAnnotations: count,
  };
}

function extractVoiceTagFromMeta(metaChunk: string): { voiceTag: string; strippedNonVoiceCount: number } {
  if (!metaChunk.trim()) return { voiceTag: "", strippedNonVoiceCount: 0 };
  const groups = metaChunk.match(/[（(【\[][^）)】\]]*[）)】\]]/g) || [];
  let voiceTag = "";
  let stripped = 0;
  for (const g of groups) {
    const inner = g.slice(1, -1).trim();
    const m = RE_VOICE_TAG_TOKEN.exec(inner);
    if (m) {
      const rawTok = m[1].toUpperCase();
      voiceTag = rawTok.startsWith("V") ? "VO" : rawTok === "OS" ? "OS" : m[1];
      // 若同括号内还夹杂了情绪/动作（如 "愤怒/OS"），记为已清洗动作标注
      if (inner.length > m[1].length + 1) stripped++;
    } else if (inner) {
      stripped++;
    }
  }
  return { voiceTag, strippedNonVoiceCount: stripped };
}

interface QuoteSegmentMatch {
  speakerHint: string;
  quoteBody: string;
}

function extractAllQuotedDialoguesFromLine(line: string, initialSpeaker = ""): QuoteSegmentMatch[] {
  const results: QuoteSegmentMatch[] = [];
  // 支持中文双引号 “...” 、直角引号 「...」 / 『...』 与标准英文双引号 "..."
  const quoteRe = /“([^”]+)”|「([^」]+)」|『([^』]+)』|"([^"]+)"/g;
  let lastEnd = 0;
  let currentSpeaker = initialSpeaker;
  let m: RegExpExecArray | null;

  while ((m = quoteRe.exec(line)) !== null) {
    const prefixBetween = line.slice(lastEnd, m.index).trim();
    if (prefixBetween) {
      // 检查引号前是否出现了新的说话人，例如：说完挥掌。沈青衣：“休想！” 或 萧寒猛地转身冷喝：“...”
      const spColon = prefixBetween.match(
        /([A-Za-z0-9\u4e00-\u9fa5·]{1,10})\s*(?:[（(【\[][^）)】\]]*[）)】\]]\s*)*[：:]\s*$/
      );
      if (spColon && !META_HEADER_KEY_SET.has(spColon[1].toLowerCase())) {
        currentSpeaker = spColon[1];
      } else if (!initialSpeaker || lastEnd > 0) {
        const spVerb = prefixBetween.match(
          /(?:^|[。！？；，,\s])([A-Za-z\u4e00-\u9fa5]{1,6}?)(?:猛地|突然|冷冷|轻声|低声|大声|怒|冷|沉声|笑着|咬牙|转身|抬头)?(?:冷喝|怒喝|暴喝|大喝|怒斥|呵斥|叱道|喝道|喊道|叫道|说道|问道|答道|笑道|冷笑|叹道|低语|喃喃|开口|道|说|问|喊)[：:\s]*$/
        );
        if (spVerb && !META_HEADER_KEY_SET.has(spVerb[1].toLowerCase())) {
          currentSpeaker = spVerb[1];
        }
      }
    }
    const body = (m[1] ?? m[2] ?? m[3] ?? m[4] ?? "").trim();
    if (body) {
      results.push({ speakerHint: currentSpeaker, quoteBody: body });
    }
    lastEnd = m.index + m[0].length;
  }
  return results;
}

/**
 * Item 7b: 零漏提、零非台词污染的短剧剧本台词/字幕提取引擎
 */
export function extractCleanDialoguesFromRawScript(
  rawScript: string,
  mode: "domestic" | "overseas" = "domestic"
): CleanScriptExtractionResult {
  if (!rawScript || !rawScript.trim()) {
    return {
      items: [],
      filteredCount: 0,
      cleanedScriptForApi: "",
      plainSubtitlesText: "",
    };
  }

  const normalized = rawScript.replace(/\r\n/g, "\n").replace(/\r/g, "\n");
  const lines = normalized.split("\n");

  // 预扫描：判断剧本是否为结构化格式（含角色冒号对白、引号台词、△动作、镜号/场次头）
  const speakerLineProbe =
    /^\s*([A-Za-z0-9\u4e00-\u9fa5·]{1,12})\s*(?:[（(【\[][^）)】\]]*[）)】\]]\s*)*[：:]\s*\S+/;
  let hasStructuredMarkers = false;
  for (const rawLn of lines) {
    const t = rawLn.trim();
    if (!t) continue;
    if (
      RE_TRIANGLE_ACTION.test(t) ||
      RE_SHOT_PURE_LINE.test(t) ||
      RE_EPISODE_HEADER.test(t) ||
      /[“”「」『』]/.test(t)
    ) {
      hasStructuredMarkers = true;
      break;
    }
    const pm = speakerLineProbe.exec(t);
    if (pm && !META_HEADER_KEY_SET.has(pm[1].toLowerCase())) {
      hasStructuredMarkers = true;
      break;
    }
  }

  const items: ExtractedScriptDialogueItem[] = [];
  let filteredCount = 0;
  let inBioBlock = false;
  let pendingSpeaker: { name: string; voiceTag: string } | null = null;

  const pushDialogueText = (
    speaker: string,
    voiceTag: string,
    rawBody: string,
    sourceLine: number
  ) => {
    const trimmedBody = rawBody.trim();
    if (!trimmedBody || trimmedBody === "无" || trimmedBody === "-" || trimmedBody === "—") {
      filteredCount++;
      return;
    }

    // 海外双语对照行 (English | 中文)
    if (mode === "overseas" && trimmedBody.includes("|")) {
      const pipeIdx = trimmedBody.indexOf("|");
      const leftRaw = trimmedBody.slice(0, pipeIdx).trim();
      const rightRaw = trimmedBody.slice(pipeIdx + 1).trim();
      const leftClean = stripInlineNonDialogue(leftRaw, speaker);
      const rightClean = stripInlineNonDialogue(rightRaw, speaker);
      filteredCount += leftClean.strippedAnnotations + rightClean.strippedAnnotations;

      const leftHasCjk = /[\u4e00-\u9fff]/.test(leftClean.cleaned);
      const rightHasCjk = /[\u4e00-\u9fff]/.test(rightClean.cleaned);
      const textEn = !leftHasCjk && rightHasCjk ? leftClean.cleaned : rightClean.cleaned;
      const textZh = !leftHasCjk && rightHasCjk ? rightClean.cleaned : leftClean.cleaned;

      if (textZh || textEn) {
        items.push({
          index: items.length + 1,
          speaker,
          voiceTag: voiceTag || undefined,
          text: textZh || textEn,
          textEn: textZh && textEn ? textEn : undefined,
          sourceLine,
        });
      }
      return;
    }

    const { cleaned, strippedAnnotations } = stripInlineNonDialogue(trimmedBody, speaker);
    filteredCount += strippedAnnotations;

    const unquoted = cleaned.replace(/^[“"「『]+|[”"」』]+$/g, "").trim();
    if (!unquoted || unquoted === "无") return;

    const clauses = splitDialogueIntoSubtitleClauses(unquoted);
    for (const clause of clauses) {
      if (!clause) continue;
      items.push({
        index: items.length + 1,
        speaker,
        voiceTag: voiceTag || undefined,
        text: clause,
        sourceLine,
      });
    }
  };

  for (let idx = 0; idx < lines.length; idx++) {
    const lineNo = idx + 1;
    const trimmed = lines[idx].trim();
    if (!trimmed) {
      pendingSpeaker = null;
      continue;
    }

    // 分隔线、Markdown 标题头、SRT 序号与时间轴
    if (
      /^[-=_*#~]{2,}\s*$/.test(trimmed) ||
      /^#{1,6}\s+/.test(trimmed) ||
      RE_SRT_INDEX.test(trimmed) ||
      RE_SRT_TIMECODE.test(trimmed)
    ) {
      inBioBlock = false;
      pendingSpeaker = null;
      filteredCount++;
      continue;
    }

    // 人物小传/状态块起点与终点判断
    if (RE_BIO_BLOCK_START.test(trimmed)) {
      inBioBlock = true;
      pendingSpeaker = null;
      filteredCount++;
      continue;
    }
    if (
      inBioBlock &&
      (/^(?:正文|剧本正文)\s*[：:]?\s*$/.test(trimmed) ||
        RE_EPISODE_HEADER.test(trimmed) ||
        RE_SCENE_CODE_LINE.test(trimmed) ||
        RE_SHOT_PURE_LINE.test(trimmed) ||
        RE_TRIANGLE_ACTION.test(trimmed))
    ) {
      inBioBlock = false;
    }

    // △ / ▲ 动作行：纯动作描述直接过滤；若内嵌引号对白（如 △萧寒怒喝：“住手！”）则精准提取引号内对白
    if (RE_TRIANGLE_ACTION.test(trimmed)) {
      pendingSpeaker = null;
      const withoutTech = trimmed.replace(RE_INLINE_TECH_FULL_BRACKET, "").replace(/^[△▲▽▼]\s*/, "");
      const triQuotes = extractAllQuotedDialoguesFromLine(withoutTech);
      if (triQuotes.length > 0) {
        filteredCount++;
        for (const q of triQuotes) {
          pushDialogueText(q.speakerHint || "", "", q.quoteBody, lineNo);
        }
      } else {
        filteredCount++;
      }
      continue;
    }

    // 1. 过滤纯集数头、场次头、镜号头、技术参数行、独立【屏幕字/花字/字幕/道具字/闪回/转场/完/卡黑】
    if (
      RE_EPISODE_HEADER.test(trimmed) ||
      RE_SCENE_CODE_LINE.test(trimmed) ||
      RE_SHOT_PURE_LINE.test(trimmed) ||
      RE_SHOT_TECH_HEADER.test(trimmed) ||
      RE_STANDALONE_NON_DIALOGUE_TAG.test(trimmed) ||
      RE_META_LINE.test(trimmed)
    ) {
      pendingSpeaker = null;
      filteredCount++;
      continue;
    }

    if (inBioBlock) {
      filteredCount++;
      continue;
    }

    // 剥离可选的前导 "台词：" / "对白：" 标签
    let working = trimmed;
    const dlgPfx = working.match(/^(?:台词|对白)\s*[：:]\s*(.*)$/);
    if (dlgPfx) {
      working = dlgPfx[1].trim();
      if (!working || working === "无" || working === "（无）" || working === "(无)") {
        filteredCount++;
        continue;
      }
    }

    // 检查单独占一行的说话人头，如 `萧寒（OS）：` 后跟下一行台词
    const standaloneSp = working.match(
      /^([A-Za-z0-9\u4e00-\u9fa5·]{1,12})((?:\s*[（(【\[][^）)】\]]*[）)】\]])*)\s*[：:]\s*$/
    );
    if (standaloneSp && !META_HEADER_KEY_SET.has(standaloneSp[1].toLowerCase())) {
      const vt = extractVoiceTagFromMeta(standaloneSp[2] || "");
      filteredCount += vt.strippedNonVoiceCount;
      pendingSpeaker = { name: standaloneSp[1].trim(), voiceTag: vt.voiceTag };
      continue;
    }

    // 2A. 匹配 `角色名（情绪/动作/OS/内心独白/混响/电话音）[动作]：台词正文`（含 旁白：/ 画外音：/ 系统音：）
    const spMatch = working.match(
      /^([A-Za-z0-9\u4e00-\u9fa5·]{1,12})((?:\s*[（(【\[][^）)】\]]*[）)】\]])*)\s*[：:]\s*(.+)$/
    );
    if (spMatch) {
      const rawSpeaker = spMatch[1].trim();
      const speakerLower = rawSpeaker.toLowerCase();
      if (META_HEADER_KEY_SET.has(speakerLower)) {
        pendingSpeaker = null;
        filteredCount++;
        continue;
      }

      const rhs = spMatch[3].trim();
      // 排除人物设定行，例如 `林风：22岁，身穿玄色劲装，眼神冰冷`
      if (/^\d{1,3}\s*岁[，,、\s]/.test(rhs)) {
        pendingSpeaker = null;
        filteredCount++;
        continue;
      }

      pendingSpeaker = null;
      const vt = extractVoiceTagFromMeta(spMatch[2] || "");
      filteredCount += vt.strippedNonVoiceCount;

      // 若冒号后以引号开头，可能一行内包含动作穿插或多角色对话：
      // 例如 玄冥长老[怒斥]：“交出残卷！”说完挥掌。沈青衣：“凭你也配！”
      if (/^[“"「『]/.test(rhs)) {
        const quotedSegs = extractAllQuotedDialoguesFromLine(rhs, rawSpeaker);
        if (quotedSegs.length > 0) {
          // 检查引号外是否还有动作描述被剥离
          const totalQuotedLen = quotedSegs.reduce((acc, s) => acc + s.quoteBody.length + 2, 0);
          if (rhs.length > totalQuotedLen + 2) filteredCount++;
          for (const seg of quotedSegs) {
            pushDialogueText(
              seg.speakerHint || rawSpeaker,
              seg.speakerHint && seg.speakerHint !== rawSpeaker ? "" : vt.voiceTag,
              seg.quoteBody,
              lineNo
            );
          }
          continue;
        }
      }

      pushDialogueText(rawSpeaker, vt.voiceTag, rhs, lineNo);
      continue;
    }

    // 若上一行是单独的 `角色名：`，本行承接为该角色台词
    if (pendingSpeaker) {
      const sp = pendingSpeaker;
      pendingSpeaker = null;
      pushDialogueText(sp.name, sp.voiceTag, working, lineNo);
      continue;
    }

    // 2B. 叙述/动作行中嵌有引号对白：例如 `萧寒猛地转身冷喝：“是谁在门外装神弄鬼？交出寒冰之冠！”`
    if (/[“"「『]/.test(working)) {
      const quotedSegs = extractAllQuotedDialoguesFromLine(working, "");
      if (quotedSegs.length > 0) {
        filteredCount++; // 剥离了引号外的叙述动作描写
        for (const seg of quotedSegs) {
          pushDialogueText(seg.speakerHint, "", seg.quoteBody, lineNo);
        }
        continue;
      }
    }

    // 2C. 海外双模无角色前缀行 (English | 中文) 或纯口播/纯台词文稿
    if (mode === "overseas" || working.includes("|") || !hasStructuredMarkers) {
      pushDialogueText("", "", working, lineNo);
    } else {
      // 结构化剧本中的无引号、无说话人纯环境/动作散文描写 -> 过滤，杜绝非台词污染字幕
      filteredCount++;
    }
  }

  // 生成可直接喂给后端粗剪对齐引擎的标准干净台词文本（与预览列表 1:1 严格对应）
  const cleanedLinesForApi = items.map((it) => {
    if (it.textEn) {
      return `${it.textEn} | ${it.text}`;
    }
    if (it.speaker) {
      const osSuffix = it.voiceTag && /^(?:OS|VO|内心|旁白|画外音)$/i.test(it.voiceTag) ? `(${it.voiceTag})` : "";
      return `${it.speaker}${osSuffix}：${it.text}`;
    }
    return it.text;
  });

  return {
    items,
    filteredCount,
    cleanedScriptForApi: cleanedLinesForApi.join("\n"),
    plainSubtitlesText: items.map((it) => it.text).join("\n"),
  };
}

function buildSrtFromAlignedItems(items: any[], field: "textZh" | "textEn"): string {
  const blocks: string[] = [];
  let idx = 1;
  for (const it of items || []) {
    const text = String(it?.[field] || "").trim();
    if (!text) continue;
    const st = Number(it.startMs || 0);
    const ed = Math.max(st + 400, Number(it.endMs || st + 1500));
    blocks.push(`${idx}\n${fmtMsToSrtTime(st)} --> ${fmtMsToSrtTime(ed)}\n${text}`);
    idx++;
  }
  return blocks.join("\n\n");
}

export default function DramaRoughCut({ tool }: ToolPageProps) {
  useEditingRuntime();

  const roughCut = useEditStore((st) => st.roughCut);
  const styleConfig = useEditStore((st) => st.subtitleStyleConfig);
  const setStyleConfig = useEditStore((st) => st.setSubtitleStyleConfig);
  const activeProject = useEditStore((st) => st.activeProject);
  const patchStore = useEditStore((st) => st.patch);
  const setActiveProject = useEditStore((st) => st.setActiveProject);
  const refreshMembership = useSession((st) => st.refreshMembership);

  const task = useEditTask();

  const mode = roughCut.mode || "domestic";
  const sess = roughCut.session;

  const [viewTab, setViewTab] = useState<"roughcut" | "subtitles">("roughcut");
  // 所有素材目录与导出目录保存一次永久记忆（基于 localStorage）
  const [title, setTitle] = useSessionState<string>("roughcut:title", "");
  const [mediaDir, setMediaDir] = useSessionState<string>("roughcut:mediaDir", "media");
  const [scriptPath, setScriptPath] = useSessionState<string>("roughcut:scriptPath", "");
  const [chineseScriptPath, setChineseScriptPath] = useSessionState<string>("roughcut:chineseScriptPath", "");
  const [exportDraftDir, setExportDraftDir] = useSessionState<string>("roughcut:exportDraftDir", "drafts");
  const [engine, setEngine] = useSessionState<string>("roughcut:engine", "auto");
  const [exportSrt, setExportSrt] = useSessionState<boolean>("roughcut:exportSrt", true);
  // Item 8: 识别引擎就绪绿色通知提示 2.5 秒后自动隐藏 (display: none)
  const [showEngineReadyBanner, setShowEngineReadyBanner] = useState(false);
  const [lastRunMeta, setLastRunMeta] = useState<{
    engineUsed?: string;
    exportedSrtPath?: string;
    exportedDrafts?: string[];
  } | null>(null);
  const [ratio, setRatio] = useState(styleConfig.aspectRatio || "9:16");
  const [reviewEdits, setReviewEdits] = useState<Record<string, { startMs: string; endMs: string }>>({});
  const [injectedZhSrt, setInjectedZhSrt] = useState<string | undefined>(undefined);
  const [injectedEnSrt, setInjectedEnSrt] = useState<string | undefined>(undefined);

  useEffect(() => {
    let hideTimer: number | null = null;
    let cancelled = false;
    api<{ env?: any }>("/api/v1/editing/tools/env")
      .then((res) => {
        if (cancelled) return;
        if (res?.env) {
          setShowEngineReadyBanner(true);
          hideTimer = window.setTimeout(() => {
            if (!cancelled) setShowEngineReadyBanner(false);
          }, 2500);
        }
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
      if (hideTimer !== null) window.clearTimeout(hideTimer);
    };
  }, []);

  useEffect(() => {
    if (styleConfig.aspectRatio && styleConfig.aspectRatio !== ratio) {
      setRatio(styleConfig.aspectRatio);
    }
  }, [styleConfig.aspectRatio]); // eslint-disable-line react-hooks/exhaustive-deps

  // Item 7b: 实时无漏提取预览（随用户输入即时更新）
  const liveExtraction = useMemo(
    () => extractCleanDialoguesFromRawScript(roughCut.scriptText || "", mode),
    [roughCut.scriptText, mode]
  );

  const unresolvedReviews = useMemo(() => (sess?.reviewItems || []).filter((r: any) => !r.resolved), [sess]);

  useEffect(() => {
    if (!unresolvedReviews.length) return;
    setReviewEdits((prev) => {
      const next = { ...prev };
      unresolvedReviews.forEach((r: any, idx: number) => {
        if (!next[r.id]) {
          const st = Number(r.suggestedMs || 2200) + idx * 1500;
          next[r.id] = { startMs: String(st), endMs: String(st + 1200) };
        }
      });
      return next;
    });
  }, [unresolvedReviews]);

  const switchMode = (nextMode: "domestic" | "overseas") => {
    if (nextMode === mode) return;
    patchStore({
      roughCut: {
        ...roughCut,
        mode: nextMode,
      },
    });
  };

  const handleRatioChange = (nextRatio: string) => {
    setRatio(nextRatio);
    const dims =
      nextRatio === "custom"
        ? resolveCanvasDimensions("custom", styleConfig.canvasWidth, styleConfig.canvasHeight)
        : resolveCanvasDimensions(nextRatio);
    setStyleConfig({
      ...styleConfig,
      aspectRatio: dims.ratio,
      canvasWidth: dims.width,
      canvasHeight: dims.height,
    });
  };

  const setScriptText = (val: string) => {
    patchStore({ roughCut: { ...roughCut, scriptText: val } });
  };

  const handleCopyCleanSubtitles = async () => {
    if (liveExtraction.items.length === 0) return;
    const ok = await copyText(liveExtraction.plainSubtitlesText);
    if (ok) {
      toast.success(`已复制 ${liveExtraction.items.length} 句纯字幕文本`);
    }
  };

  const executeRoughCut = async (inspectOnly: boolean, withAnomalyDemo: boolean) => {
    const rawInput = (roughCut.scriptText || "").trim();
    const cleanedScript =
      liveExtraction.items.length > 0 ? liveExtraction.cleanedScriptForApi : rawInput;

    if (!cleanedScript && !(mode === "overseas" && scriptPath.trim())) {
      toast.warning("请先在「剧本原文」框中粘贴剧本文本");
      return;
    }

    const fallbackTitle = mode === "overseas" ? "海外漫剧双语粗剪" : "短剧粗剪工程";
    const payload: Record<string, any> = {
      mode,
      title: title.trim() || fallbackTitle,
      mediaDir: mediaDir.trim() || "media",
      scriptPath: mode === "overseas" ? scriptPath.trim() || undefined : undefined,
      chineseScriptPath: mode === "overseas" ? chineseScriptPath.trim() || undefined : undefined,
      engine,
      exportSrt,
      ratio,
      aspectRatio: styleConfig.aspectRatio || ratio,
      canvasWidth: styleConfig.canvasWidth,
      canvasHeight: styleConfig.canvasHeight,
      styleConfig,
      scriptText: cleanedScript,
      inspectOnly,
    };
    if (withAnomalyDemo) {
      payload.asrCues = [
        { index: 1, startMs: 0, endMs: 2100, confidence: 0.96 },
        { index: 2, startMs: 1600, endMs: 3200, confidence: 0.91 },
      ];
    }

    const key = inspectOnly ? "inspect" : withAnomalyDemo ? "anomaly" : "run";
    const label = inspectOnly ? "预检章节与纯字幕" : withAnomalyDemo ? "模拟异常复核" : "执行智能粗剪对齐";

    const res = await task.run(
      key,
      label,
      async () => {
        const r = await api<any>("/api/v1/editing/roughcut/run", { method: "POST", body: payload });
        if (!inspectOnly) refreshMembership().catch(() => undefined);
        return r;
      },
      {
        success: (r) => {
          const engLabel = ENGINE_USED_LABELS[r.engineUsed] || r.engineUsed || "智能对齐";
          return inspectOnly
            ? `章节自然排序与剧本纯字幕预检完成（${engLabel}）`
            : `粗剪对齐完成 · ${engLabel} (${r.billingStatus || "已完成"})`;
        },
      }
    );

    if (res?.session) {
      setReviewEdits({});
      setLastRunMeta({
        engineUsed: res.engineUsed,
        exportedSrtPath: res.exportedSrtPath,
        exportedDrafts: res.exportedDrafts,
      });
      patchStore({ roughCut: { ...roughCut, session: res.session } });
    }
  };

  const confirmReview = async (reviewId: string) => {
    if (!sess) return;
    const ed = reviewEdits[reviewId];
    const startMs = Number(ed?.startMs || 0);
    const endMs = Number(ed?.endMs || 1000);
    const res = await task.run(
      `fix:${reviewId}`,
      "核对放行异常台词",
      () =>
        api<any>("/api/v1/editing/roughcut/review-fix", {
          method: "POST",
          body: { sessionId: sess.id, reviewId, startMs, endMs },
        }),
      { success: "已核对确认并并入正式字幕轨" }
    );
    if (res?.session) {
      patchStore({ roughCut: { ...roughCut, session: res.session } });
    }
  };

  const transferToTimeline = async (alsoExport: boolean) => {
    if (!sess) return;
    const fallbackTitle = mode === "overseas" ? "海外漫剧双语粗剪" : "短剧粗剪工程";
    const res = await task.run(
      alsoExport ? "transfer-export" : "transfer",
      "转入花花剪辑时间线",
      async () => {
        const transferred = await api<{ project?: EditProject; draftExport?: any }>("/api/v1/editing/roughcut/transfer", {
          method: "POST",
          body: { sessionId: sess.id, exportDraftDir: "" },
        });
        let finalProj = transferred.project;
        let finalExport = transferred.draftExport;
        if (finalProj) {
          try {
            const styled = await api<{ project: EditProject }>("/api/v1/editing/projects/op", {
              method: "POST",
              body: {
                projectId: finalProj.id,
                op: "set_settings",
                ratio: styleConfig.aspectRatio,
                aspectRatio: styleConfig.aspectRatio,
                canvasWidth: styleConfig.canvasWidth,
                canvasHeight: styleConfig.canvasHeight,
                styleConfig,
              },
            });
            if (styled?.project) finalProj = styled.project;
          } catch {
            /* 保留已转入的工程 */
          }
          if (alsoExport) {
            const exported = await api<{ export: any }>("/api/v1/editing/projects/export-jianying", {
              method: "POST",
              body: {
                projectId: finalProj.id,
                draftName: finalProj.timeline?.name || title.trim() || fallbackTitle,
                outputParentDir: exportDraftDir.trim() || "drafts",
                allowOverwrite: true,
                allowWhileRunning: false,
                aspectRatio: styleConfig.aspectRatio,
                canvasWidth: styleConfig.canvasWidth,
                canvasHeight: styleConfig.canvasHeight,
                styleConfig,
              },
            });
            if (exported?.export) finalExport = exported.export;
          }
        }
        return { project: finalProj, draftExport: finalExport };
      },
      {
        success: alsoExport
          ? `已导出剪映专业版工程草稿至目标目录（${styleConfig.aspectRatio} · ${styleConfig.canvasWidth}×${styleConfig.canvasHeight}）`
          : "已生成帧精确时间线工程并同步双行字幕样式",
      }
    );
    if (res?.project) {
      setActiveProject(res.project);
      if (res.draftExport) patchStore({ lastExportDraft: res.draftExport });
    }
  };

  const openAlignedInSubtitleStudio = () => {
    const items = sess?.alignedItems || [];
    if (items.length > 0) {
      const zhSrt = buildSrtFromAlignedItems(items, "textZh");
      const enSrt = buildSrtFromAlignedItems(items, "textEn");
      if (zhSrt) setInjectedZhSrt(zhSrt);
      if (enSrt) setInjectedEnSrt(enSrt);
      toast.success(`已将 ${items.length} 条粗剪对白载入双行字幕工作室`);
    }
    setViewTab("subtitles");
  };

  const saveStyleToActiveProject = async (cfg: SubtitleStyleConfig) => {
    setStyleConfig(cfg);
    if (!activeProject) {
      toast.success(`已保存画幅 ${cfg.aspectRatio} (${cfg.canvasWidth}×${cfg.canvasHeight}) 与双行独立样式，导出剪映草稿时自动生效`);
      return;
    }
    const res = await task.run(
      "sync-style",
      "同步样式到当前工程",
      () =>
        api<{ project: EditProject }>("/api/v1/editing/projects/op", {
          method: "POST",
          body: {
            projectId: activeProject.id,
            op: "set_settings",
            ratio: cfg.aspectRatio,
            aspectRatio: cfg.aspectRatio,
            canvasWidth: cfg.canvasWidth,
            canvasHeight: cfg.canvasHeight,
            styleConfig: cfg,
          },
        }),
      { success: `已将画幅与双行字幕样式同步到工程「${activeProject.timeline.name}」` }
    );
    if (res?.project) setActiveProject(res.project);
  };

  const alignedItems = sess?.alignedItems || [];
  const chapters: string[] = sess?.chapters || [];

  return (
    <div className={s.roughCutFullViewport}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="纯本机 FFmpeg 静音切分 + 离线语音识别模型驱动（无云端 AI 依赖 · 首月全免费无积分）· 所有导出目录保存一次永久记忆"
        badge={
          <Badge tone="accent">
            {styleConfig.aspectRatio} · {styleConfig.canvasWidth}×{styleConfig.canvasHeight}
          </Badge>
        }
        actions={
          <div className="hh-row hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
            <InlineMediaUploadButton
              label="上传视频素材"
              onUploaded={(firstPath) => {
                if (firstPath.includes("/")) {
                  setMediaDir(firstPath.split("/").slice(0, -1).join("/") || "media");
                }
              }}
            />
            <Segmented
              value={mode}
              onChange={switchMode}
              items={[
                { value: "domestic", label: "普通短剧粗剪", icon: <Film size={14} /> },
                { value: "overseas", label: "海外漫剧双模", icon: <Globe size={14} /> },
              ]}
            />
          </div>
        }
      />

      {/* Item 8: 识别对齐引擎就绪绿色通知横幅 —— 显示 2.5 秒后自动收起隐藏 (display: none) */}
      <div style={{ display: showEngineReadyBanner ? undefined : "none" }}>
        <Alert tone="success" icon={<CheckCircle2 />} title="本机 FFmpeg 与离线语音识别对齐引擎已就绪（无云端 AI 依赖）" />
      </div>

      <TaskStatusPanel task={task} />

      <Tabs
        value={viewTab}
        onChange={setViewTab}
        items={[
          { value: "roughcut", label: "章节粗剪与语音台词对齐", icon: <Film size={14} />, count: alignedItems.length || undefined },
          { value: "subtitles", label: "自由画幅与双行字幕精排工作室", icon: <Palette size={14} /> },
        ]}
        trailing={
          viewTab === "roughcut" ? (
            <Button size="sm" variant="soft" icon={<Subtitles />} onClick={openAlignedInSubtitleStudio}>
              {alignedItems.length > 0 ? "导入当前对白到双行字幕工作室" : "打开自由画幅与双行字幕工作室"}
            </Button>
          ) : undefined
        }
      />

      {viewTab === "subtitles" ? (
        <SubtitleStyleStudio
          styleConfig={styleConfig}
          onStyleConfigChange={(next) => {
            setStyleConfig(next);
            setRatio(next.aspectRatio);
          }}
          projectId={activeProject?.id}
          onSaveToProject={saveStyleToActiveProject}
          onProjectApplied={(proj) => {
            if (proj) setActiveProject(proj);
          }}
          initialZhSrt={injectedZhSrt}
          initialEnSrt={injectedEnSrt}
          previewLine1Text={alignedItems[0]?.textZh || undefined}
          previewLine2Text={alignedItems[0]?.textEn || undefined}
          defaultMode={mode === "overseas" ? "bilingual" : "zh_only"}
        />
      ) : (
        <>
          <div className={s.roughCutMainGrid}>
            {/* -------------------------------------------------- Left Config */}
            <Panel
              title={mode === "overseas" ? "海外漫剧双语粗剪配置（FFmpeg + 语音识别）" : "剧本原文粗剪配置（FFmpeg + 离线语音识别）"}
              icon={mode === "overseas" ? <Globe /> : <Film />}
              subtitle={
                mode === "overseas"
                  ? "英音中字 / 中英双语对照稿本地语音对齐 · 目录保存一次永久生效"
                  : "章节自然排序 + 剧本纯对白无漏提取 + FFmpeg/语音识别精准对齐"
              }
              footer={
                <div className="hh-row hh-row-wrap hh-between hh-gap-2">
                  <div className="hh-row hh-row-wrap hh-gap-2">
                    <Button size="sm" icon={<Search />} loading={task.isBusy("inspect")} onClick={() => void executeRoughCut(true, false)}>
                      预检章节与纯对白
                    </Button>
                    <Tooltip content="模拟部分时间轴缺失或重叠以验证待核对复核队列">
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<FlaskConical />}
                        loading={task.isBusy("anomaly")}
                        onClick={() => void executeRoughCut(false, true)}
                      >
                        模拟异常复核
                      </Button>
                    </Tooltip>
                  </div>
                  <Button
                    variant="primary"
                    icon={<Sparkles />}
                    loading={task.isBusy("run")}
                    onClick={() => void executeRoughCut(false, false)}
                  >
                    开始 FFmpeg + 语音识别粗剪对齐
                  </Button>
                </div>
              }
            >
              <div className={s.roughCutFormStretch}>
                <FormGrid cols={3}>
                  <Field label="剧集粗剪名称">
                    <Input
                      value={title}
                      onChange={(e) => setTitle(e.target.value)}
                      placeholder="如：星河战神_第01集粗剪"
                    />
                  </Field>
                  <Field label="章节素材目录（选一次自动记忆）" hint="按自然章节顺序自动排序">
                    <SandboxPathInput mode="folder" value={mediaDir} onChange={setMediaDir} title="选择章节素材目录" />
                  </Field>
                  <Field label="自由目标画幅" hint={`当前 ${styleConfig.canvasWidth}×${styleConfig.canvasHeight}`}>
                    <Select value={ratio} onChange={(e) => handleRatioChange(e.target.value)} options={RATIO_OPTIONS} />
                  </Field>
                </FormGrid>

                <FormGrid cols={2}>
                  <Field label="FFmpeg / 离线语音识别模式">
                    <Select value={engine} onChange={(e) => setEngine(e.target.value)} options={ROUGHCUT_ENGINE_OPTIONS} />
                  </Field>
                  <Field label="草稿导出目标目录（选一次永久保存）" hint="直接生成剪映专业版工程草稿">
                    <SandboxPathInput
                      mode="folder"
                      value={exportDraftDir}
                      onChange={setExportDraftDir}
                      title="选择剪映草稿导出目录"
                    />
                  </Field>
                </FormGrid>

                {mode === "overseas" && (
                  <FormGrid cols={2}>
                    <Field label="主剧本 / 英文对白文件（可选）" hint="支持 .txt / .docx / .srt 原生文件选择">
                      <SandboxPathInput
                        mode="file"
                        filters={SCRIPT_FILE_FILTERS}
                        value={scriptPath}
                        onChange={setScriptPath}
                        title="选择剧本或字幕文件"
                        placeholder="可留空直接粘贴下方剧本文本"
                      />
                    </Field>
                    <Field label="中文对照台词文件（可选）" hint="海外双模英音中字对照稿">
                      <SandboxPathInput
                        mode="file"
                        filters={SCRIPT_FILE_FILTERS}
                        value={chineseScriptPath}
                        onChange={setChineseScriptPath}
                        title="选择中文对照剧本文件"
                        placeholder="可选：选择中文翻译对照稿 (.txt/.docx/.srt)"
                      />
                    </Field>
                  </FormGrid>
                )}

                <Switch label="同步生成标准 .srt 字幕文件（基于真实语音时间轴）" checked={exportSrt} onChange={setExportSrt} />

                {/* Item 7a & 7b: 剧本原文 + 右侧并排「字幕无漏提取规则 & 实时提取预览」自动铺满高度 */}
                <div className={s.scriptExtractSplit}>
                  <div className={s.roughCutScriptField}>
                    <Field
                      label={mode === "overseas" ? "中英双语对照稿" : "剧本原文"}
                      hint="粘贴后右侧即时预览提取出的纯对白字幕"
                    >
                      <Textarea
                        rows={12}
                        value={roughCut.scriptText}
                        onChange={(e) => setScriptText(e.target.value)}
                        placeholder={mode === "overseas" ? OVERSEAS_PLACEHOLDER : DOMESTIC_PLACEHOLDER}
                      />
                    </Field>
                  </div>

                  <div className={s.scriptExtractPanel}>
                    <div className={s.scriptExtractHead}>
                      <span className="hh-row hh-gap-1" style={{ alignItems: "center" }}>
                        <Subtitles size={14} style={{ color: "var(--accent-text)" }} />
                        <span>字幕无漏提取规则 & 实时提取预览</span>
                      </span>
                      <div className="hh-row-wrap hh-gap-1" style={{ alignItems: "center" }}>
                        <Badge tone={liveExtraction.items.length > 0 ? "success" : "neutral"}>
                          已提取 {liveExtraction.items.length} 句纯字幕
                        </Badge>
                        <Badge tone="info">已过滤 {liveExtraction.filteredCount} 处非台词标注</Badge>
                        {liveExtraction.items.length > 0 && (
                          <Button
                            size="sm"
                            variant="ghost"
                            icon={<Copy size={11} />}
                            onClick={() => void handleCopyCleanSubtitles()}
                          >
                            复制
                          </Button>
                        )}
                      </div>
                    </div>

                    <div className={s.scriptExtractRules}>
                      自动剔除集数/场次/镜号、△动作、音效/BGM、【屏幕字/花字/道具字/转场/卡黑】与行内动作括号；完整保留角色台词、（OS/内心/独白/画外音/旁白/系统音）与叙述句中“引号对白”，并按句智能断行（保护 3.14 等小数点与省略号）。
                    </div>

                    <div className={s.scriptExtractList}>
                      {liveExtraction.items.length === 0 ? (
                        <div className="hh-xs hh-subtle" style={{ padding: "24px 8px", textAlign: "center" }}>
                          在左侧粘贴剧本原文后，这里将实时列出提取出的每一句纯字幕（0 漏提 · 0 动作音效污染）
                        </div>
                      ) : (
                        liveExtraction.items.map((item) => (
                          <div key={`${item.index}-${item.sourceLine}`} className={s.scriptExtractRow}>
                            <span className={s.scriptExtractIdx}>#{item.index}</span>
                            {item.speaker && (
                              <span className={s.scriptExtractSpeaker}>
                                {item.speaker}
                                {item.voiceTag ? `·${item.voiceTag}` : ""}
                              </span>
                            )}
                            <div style={{ minWidth: 0, flex: 1 }}>
                              <div>{item.text}</div>
                              {item.textEn && <div className="hh-xs hh-muted">{item.textEn}</div>}
                            </div>
                          </div>
                        ))
                      )}
                    </div>
                  </div>
                </div>
              </div>
            </Panel>

            {/* -------------------------------------------------- Right Chapters & Transfer */}
            <Panel
              title="扫描章节自然排序结果"
              icon={<ListOrdered />}
              subtitle={chapters.length ? `${chapters.length} 个章节` : undefined}
              footer={
                sess ? (
                  <div className="hh-col hh-gap-2">
                    <Button
                      variant="primary"
                      block
                      icon={<Scissors />}
                      iconRight={<ArrowRight />}
                      loading={task.isBusy("transfer-export")}
                      onClick={() => void transferToTimeline(true)}
                    >
                      一键导出剪映专业版草稿
                    </Button>
                    <Button
                      size="sm"
                      variant="ghost"
                      block
                      onClick={() => navigate("jianying-draft-library")}
                    >
                      前往剪映草稿库查看已导出工程
                    </Button>
                  </div>
                ) : undefined
              }
            >
              <div className="hh-xs hh-muted" style={{ marginBottom: 10 }}>
                主章（如 <code className="hh-mono">第4章</code>）严格排在续章（<code className="hh-mono">4-1</code>、
                <code className="hh-mono">4-2</code>、<code className="hh-mono">4-10</code>）之前，
                <code className="hh-mono">-2</code> 排在 <code className="hh-mono">-10</code> 之前。
              </div>
              <div className="hh-xs hh-muted" style={{ marginBottom: 10 }}>
                当前双行字幕预设：第一行{" "}
                <code className="hh-mono">
                  {styleConfig.line1.fontFamily} {styleConfig.line1.fontSize}pt (Y {styleConfig.line1.posY.toFixed(2)})
                </code>{" "}
                · 第二行{" "}
                <code className="hh-mono">
                  {styleConfig.line2.fontFamily} {styleConfig.line2.fontSize}pt (Y {styleConfig.line2.posY.toFixed(2)})
                </code>
              </div>
              {lastRunMeta?.engineUsed && (
                <div className="hh-col hh-gap-1" style={{ marginBottom: 10 }}>
                  <Badge tone="accent">{ENGINE_USED_LABELS[lastRunMeta.engineUsed] || lastRunMeta.engineUsed}</Badge>
                  {lastRunMeta.exportedSrtPath && (
                    <div className="hh-xs hh-muted">
                      已导出 SRT：<code className="hh-mono">{lastRunMeta.exportedSrtPath}</code>
                    </div>
                  )}
                </div>
              )}
              {chapters.length > 0 ? (
                <ol style={{ margin: 0, paddingLeft: 20, display: "flex", flexDirection: "column", gap: 6 }}>
                  {chapters.map((c, idx) => (
                    <li key={`${c}-${idx}`} className="hh-small hh-mono">
                      {c}
                    </li>
                  ))}
                </ol>
              ) : (
                <EmptyState
                  compact
                  title="尚未扫描章节"
                  description="粘贴剧本后点击左侧「预检章节与纯对白」或「开始 FFmpeg + 语音识别粗剪对齐」查看章节自然排序。"
                />
              )}
            </Panel>
          </div>

          {/* -------------------------------------------------- Aligned & Review Results */}
          {sess && (
            <div className={s.splitHost}>
              <div className={s.splitHalf}>
                <Panel
                  title="已对齐字幕轴线"
                  icon={<CheckCircle2 />}
                  subtitle={`${alignedItems.length} 条`}
                  actions={
                    <Button size="sm" variant="ghost" icon={<Palette />} onClick={openAlignedInSubtitleStudio}>
                      精排双行高度与 ASS
                    </Button>
                  }
                  flush
                >
                  <Table
                    flush
                    compact
                    data={alignedItems}
                    rowKey={(a: any, i) => a.id || `${a.lineIndex}-${i}`}
                    empty="暂无已对齐项"
                    columns={[
                      {
                        key: "line",
                        title: "行号",
                        width: 64,
                        numeric: true,
                        render: (a: any) => <span className="hh-mono">#{a.lineIndex}</span>,
                      },
                      { key: "speaker", title: "角色", width: 88, render: (a: any) => a.speaker || "—" },
                      {
                        key: "text",
                        title: "对白内容",
                        render: (a: any) => (
                          <div>
                            <div className="hh-strong">{a.textZh || ""}</div>
                            {a.textEn && <div className="hh-xs hh-muted">{a.textEn}</div>}
                          </div>
                        ),
                      },
                      {
                        key: "range",
                        title: "时间区间 (ms)",
                        width: 140,
                        numeric: true,
                        render: (a: any) => (
                          <span className="hh-mono">
                            {a.startMs} ~ {a.endMs}
                          </span>
                        ),
                      },
                    ]}
                  />
                </Panel>

                <Panel
                  title="待核对异常复核列表"
                  icon={<AlertTriangle />}
                  subtitle="绝不伪造重叠字幕"
                  actions={
                    <Badge tone={unresolvedReviews.length > 0 ? "warning" : "success"}>
                      {unresolvedReviews.length > 0 ? `待核对 ${unresolvedReviews.length} 条` : "全部精准对齐"}
                    </Badge>
                  }
                  flush
                >
                  {unresolvedReviews.length === 0 ? (
                    <div style={{ padding: 16 }}>
                      <Alert tone="success" title="无异常待核对项">
                        当前全部对白均已精准对齐，可以直接转入花花剪辑时间线或切到「自由画幅与双行字幕精排工作室」调整样式。
                      </Alert>
                    </div>
                  ) : (
                    <Table
                      flush
                      compact
                      data={unresolvedReviews}
                      rowKey={(r: any) => r.id}
                      columns={[
                        {
                          key: "line",
                          title: "行号",
                          width: 58,
                          numeric: true,
                          render: (r: any) => <span className="hh-mono">#{r.lineIndex}</span>,
                        },
                        {
                          key: "detail",
                          title: "待核对台词 & 异常原因",
                          render: (r: any) => (
                            <div>
                              <div className="hh-strong">{r.textZh || r.textEn}</div>
                              <div className="hh-xs hh-warning" style={{ marginTop: 2 }}>
                                [{r.reasonCode}] {r.reasonDetail}
                              </div>
                            </div>
                          ),
                        },
                        {
                          key: "fix",
                          title: "人工指定毫秒并放行",
                          width: 220,
                          render: (r: any) => {
                            const ed = reviewEdits[r.id] || {
                              startMs: String(r.suggestedMs || 2200),
                              endMs: String(Number(r.suggestedMs || 2200) + 1200),
                            };
                            return (
                              <div className="hh-row hh-gap-1">
                                <Input
                                  size="sm"
                                  type="number"
                                  style={{ width: 72 }}
                                  value={ed.startMs}
                                  onChange={(e) =>
                                    setReviewEdits((prev) => ({ ...prev, [r.id]: { ...ed, startMs: e.target.value } }))
                                  }
                                />
                                <Input
                                  size="sm"
                                  type="number"
                                  style={{ width: 72 }}
                                  value={ed.endMs}
                                  onChange={(e) =>
                                    setReviewEdits((prev) => ({ ...prev, [r.id]: { ...ed, endMs: e.target.value } }))
                                  }
                                />
                                <Button
                                  size="sm"
                                  variant="soft"
                                  icon={<Check />}
                                  loading={task.isBusy(`fix:${r.id}`)}
                                  onClick={() => void confirmReview(r.id)}
                                >
                                  确认
                                </Button>
                              </div>
                            );
                          },
                        },
                      ]}
                    />
                  )}
                </Panel>
              </div>
            </div>
          )}
        </>
      )}
    </div>
  );
}
