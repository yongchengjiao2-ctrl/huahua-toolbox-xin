import { useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  Check,
  CheckCircle2,
  Copy,
  Film,
  FolderOpen,
  Globe,
  ListOrdered,
  Scissors,
  Search,
  Sparkles,
  Subtitles,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { copyText } from "@/core/format";
import { navigate } from "@/core/router";
import { useSession } from "@/core/session";
import {
  Badge,
  Button,
  EmptyState,
  Field,
  FormGrid,
  Input,
  PageHeader,
  Panel,
  Progress,
  Select,
  Switch,
  Table,
  Textarea,
  toast,
} from "@/ui";
import { useEditStore } from "./editStore";
import {
  ASPECT_RATIO_PRESETS,
  DEFAULT_LINE1_STYLE,
  DEFAULT_LINE2_STYLE,
  SUBTITLE_FONT_PRESETS,
  fmtMsToSrtTime,
  resolveCanvasDimensions,
  type EditProject,
  type SubtitleLineStyle,
} from "./editTypes";
import { useSessionState } from "@/modules/create/shared";
import { useEditingRuntime } from "./SandboxBar";
import { RoughCutPreview } from "./RoughCutPreview";
import { openInExplorer } from "@/core/desktop";
import { SandboxPathInput, SCRIPT_FILE_FILTERS } from "./SandboxPathInput";
import { buildSubtitlePreviewCss } from "./SubtitleStyleStudio";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { RoughCutEnvCard, type RoughCutEnvState } from "./RoughCutEnvCard";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";
import w from "./DramaRoughCut.module.css";

const ROUGHCUT_ENGINE_OPTIONS = [
  { value: "auto", label: "自动（推荐）", desc: "按素材自动选择" },
  { value: "python", label: "精细", desc: "背景音复杂、台词密集时用" },
  { value: "vad_fallback", label: "快速", desc: "快速逐词识别，适合清晰对白" },
];

const STEPS: Array<{ title: string; sub: (mode: string) => string }> = [
  {
    title: "字幕语言",
    sub: (m) => (m === "overseas" ? "中英双语" : "只要中文"),
  },
  { title: "剧名与位置", sub: () => "素材 · 草稿" },
  { title: "剧本与匹配", sub: () => "台词 · 匹配程度" },
  { title: "画幅与字幕", sub: () => "比例 · 字号 · 高度" },
  { title: "输出", sub: () => "粗剪 · 导出草稿" },
];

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

const RE_EPISODE_HEADER =
  /^第\s*[0-9一二三四五六七八九十百千万零两]+\s*[集章节幕场回部季](?:\s*$|[\s：:·\-—_【\[(].*)/;
const RE_META_LINE =
  /^(?:剧名|片名|项目|编剧|集数|场次|场景|时间|地点|人物|角色|人物小传|人物介绍|人物状态|角色设定|内景|外景|日|夜|晨|昏|正文|BGM|音效|音乐|配乐|环境音|转场|画面|景别|运镜|机位|时长|屏幕字|花字|道具字|备注|提示|提示词|Prompt|特效|VFX|SFX)(?:[：:\s]|$)/i;
const RE_BIO_BLOCK_START =
  /^(?:人物小传|人物介绍|人物状态|角色设定|主要人物|出场人物)\s*[：:]?\s*$/;
const RE_SCENE_CODE_LINE =
  /^(?:场次?\s*)?\d+\s*[-.]\s*\d+(?:\s+[日夜晨昏内外景\u4e00-\u9fa5]+|\s*$)/;
const RE_SHOT_PURE_LINE =
  /^(?:镜号|镜头|分镜|Shot|SHOT)\s*[0-9A-Za-z.\-_]*\s*$/;
const RE_SHOT_TECH_HEADER =
  /^(?:镜号|镜头|分镜|Shot|SHOT)\s*[0-9A-Za-z.\-_]+\s*(?:[：:|\-]\s*)?(?:景别|画面|运镜|机位|时长|【(?:屏幕字|花字|道具字|字幕|转场|闪回|卡黑))/i;
const RE_TRIANGLE_ACTION = /^[△▲▽▼]/;
const RE_SRT_INDEX = /^\d+$/;
const RE_SRT_TIMECODE =
  /^\d{1,2}:\d{2}:\d{2}[,.:]\d{2,3}\s*-->\s*\d{1,2}:\d{2}:\d{2}/;

const RE_STANDALONE_NON_DIALOGUE_TAG =
  /^(?:【\s*(?:屏幕字|花字|字幕|道具字|画面字|地点|时间|提示|系统提示|音效|环境音|音乐|BGM|配乐|闪回|闪白|回忆|转场|切镜|完|本集完|全剧终|卡黑|黑场|空镜)[^】]*】|\[\s*(?:On-screen\s*text|Screen\s*text|Caption|Prop|Sign|SFX|BGM|Music|Transition|Flashback|Cut\s*to|End|Blackout)[^\]]*\]|（\s*(?:音效|环境音|BGM|音乐|配乐|转场|闪回|画面|黑场|卡黑|完|无台词|空镜)[^）]*）|\(\s*(?:SFX|BGM|Music|Transition|Flashback|Blackout|End|No\s*dialogue)[^)]*\))\s*$/i;

const RE_INLINE_TECH_FULL_BRACKET =
  /【\s*(?:屏幕字|花字|字幕|道具字|画面字|音效|环境音|音乐|BGM|配乐|转场|闪回|闪白|画面|景别|运镜|备注|提示|卡黑|黑场|完)[^】]*】/gi;

const RE_INLINE_SQUARE_BRACKET = /\[[^\]]{1,48}\]/g;
const RE_INLINE_PAREN_ZH = /（[^）]{1,36}）/g;
const RE_INLINE_PAREN_EN = /\([^)]{1,40}\)/g;

const RE_VOICE_TAG_TOKEN =
  /(?:^|[\s/、，,|])(OS|V\.?O\.?|内心独白|内心OS|内心|独白|画外音|旁白|混响|电话音|心声)(?:$|[\s/、，,|])/i;
const RE_SYSTEM_SPEAKER =
  /^(?:系统音|系统提示音|系统播报|系统|提示音|机械音|电子音)$/;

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

  return clauses
    .map((c) => c.replace(/^[，,、\s]+/, "").trim())
    .filter(Boolean);
}

function stripInlineNonDialogue(
  input: string,
  speaker: string,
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
      if (
        /(?:音效|动作|神态|表情|特写|切镜|镜头|字幕|道具|花字|BGM|配乐|转场|闪回|黑场|卡黑)/i.test(
          inner,
        )
      ) {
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

function extractVoiceTagFromMeta(metaChunk: string): {
  voiceTag: string;
  strippedNonVoiceCount: number;
} {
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

function extractAllQuotedDialoguesFromLine(
  line: string,
  initialSpeaker = "",
): QuoteSegmentMatch[] {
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
        /([A-Za-z0-9\u4e00-\u9fa5·]{1,10})\s*(?:[（(【\[][^）)】\]]*[）)】\]]\s*)*[：:]\s*$/,
      );
      if (spColon && !META_HEADER_KEY_SET.has(spColon[1].toLowerCase())) {
        currentSpeaker = spColon[1];
      } else if (!initialSpeaker || lastEnd > 0) {
        const spVerb = prefixBetween.match(
          /(?:^|[。！？；，,\s])([A-Za-z\u4e00-\u9fa5]{1,6}?)(?:猛地|突然|冷冷|轻声|低声|大声|怒|冷|沉声|笑着|咬牙|转身|抬头)?(?:冷喝|怒喝|暴喝|大喝|怒斥|呵斥|叱道|喝道|喊道|叫道|说道|问道|答道|笑道|冷笑|叹道|低语|喃喃|开口|道|说|问|喊)[：:\s]*$/,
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
  mode: "domestic" | "overseas" = "domestic",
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
    sourceLine: number,
  ) => {
    const trimmedBody = rawBody.trim();
    if (
      !trimmedBody ||
      trimmedBody === "无" ||
      trimmedBody === "-" ||
      trimmedBody === "—"
    ) {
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
      filteredCount +=
        leftClean.strippedAnnotations + rightClean.strippedAnnotations;

      const leftHasCjk = /[\u4e00-\u9fff]/.test(leftClean.cleaned);
      const rightHasCjk = /[\u4e00-\u9fff]/.test(rightClean.cleaned);
      const textEn =
        !leftHasCjk && rightHasCjk ? leftClean.cleaned : rightClean.cleaned;
      const textZh =
        !leftHasCjk && rightHasCjk ? rightClean.cleaned : leftClean.cleaned;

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

    const { cleaned, strippedAnnotations } = stripInlineNonDialogue(
      trimmedBody,
      speaker,
    );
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
      const withoutTech = trimmed
        .replace(RE_INLINE_TECH_FULL_BRACKET, "")
        .replace(/^[△▲▽▼]\s*/, "");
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
      if (
        !working ||
        working === "无" ||
        working === "（无）" ||
        working === "(无)"
      ) {
        filteredCount++;
        continue;
      }
    }

    // 检查单独占一行的说话人头，如 `萧寒（OS）：` 后跟下一行台词
    const standaloneSp = working.match(
      /^([A-Za-z0-9\u4e00-\u9fa5·]{1,12})((?:\s*[（(【\[][^）)】\]]*[）)】\]])*)\s*[：:]\s*$/,
    );
    if (
      standaloneSp &&
      !META_HEADER_KEY_SET.has(standaloneSp[1].toLowerCase())
    ) {
      const vt = extractVoiceTagFromMeta(standaloneSp[2] || "");
      filteredCount += vt.strippedNonVoiceCount;
      pendingSpeaker = { name: standaloneSp[1].trim(), voiceTag: vt.voiceTag };
      continue;
    }

    // 2A. 匹配 `角色名（情绪/动作/OS/内心独白/混响/电话音）[动作]：台词正文`（含 旁白：/ 画外音：/ 系统音：）
    const spMatch = working.match(
      /^([A-Za-z0-9\u4e00-\u9fa5·]{1,12})((?:\s*[（(【\[][^）)】\]]*[）)】\]])*)\s*[：:]\s*(.+)$/,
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
          const totalQuotedLen = quotedSegs.reduce(
            (acc, s) => acc + s.quoteBody.length + 2,
            0,
          );
          if (rhs.length > totalQuotedLen + 2) filteredCount++;
          for (const seg of quotedSegs) {
            pushDialogueText(
              seg.speakerHint || rawSpeaker,
              seg.speakerHint && seg.speakerHint !== rawSpeaker
                ? ""
                : vt.voiceTag,
              seg.quoteBody,
              lineNo,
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
      const osSuffix =
        it.voiceTag && /^(?:OS|VO|内心|旁白|画外音)$/i.test(it.voiceTag)
          ? `(${it.voiceTag})`
          : "";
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

function buildSrtFromAlignedItems(
  items: any[],
  field: "textZh" | "textEn",
): string {
  const blocks: string[] = [];
  let idx = 1;
  for (const it of items || []) {
    const text = String(it?.[field] || "").trim();
    if (!text) continue;
    const st = Number(it.startMs || 0);
    const ed = Math.max(st + 400, Number(it.endMs || st + 1500));
    blocks.push(
      `${idx}\n${fmtMsToSrtTime(st)} --> ${fmtMsToSrtTime(ed)}\n${text}`,
    );
    idx++;
  }
  return blocks.join("\n\n");
}

function fmtClock(ms: number): string {
  const t = Math.max(0, Number(ms) || 0) / 1000;
  const m = Math.floor(t / 60);
  return `${m}:${(t - m * 60).toFixed(1).padStart(4, "0")}`;
}

export default function DramaRoughCut({ tool }: ToolPageProps) {
  useEditingRuntime();

  const roughCut = useEditStore((st) => st.roughCut);
  const styleConfig = useEditStore((st) => st.subtitleStyleConfig);
  const setStyleConfig = useEditStore((st) => st.setSubtitleStyleConfig);
  const patchStore = useEditStore((st) => st.patch);
  const setActiveProject = useEditStore((st) => st.setActiveProject);
  const refreshMembership = useSession((st) => st.refreshMembership);

  const task = useEditTask();
  const [envState, setEnvState] = useState<RoughCutEnvState>({ loaded: false, ffmpegReady: true, zhReady: false, enReady: false });
  const [runJob, setRunJob] = useState<{ id: string; status: string; progress: number; stage: string; logs?: string[]; startedAt: number } | null>(null);
  const [runNow, setRunNow] = useState(Date.now());
  useEffect(() => {
    if (!runJob?.id) return;
    setRunNow(Date.now());
    const t = window.setInterval(() => setRunNow(Date.now()), 1000);
    return () => window.clearInterval(t);
  }, [runJob?.id]);

  const mode = roughCut.mode || "domestic";
  const sess = roughCut.session;

  const [step, setStep] = useSessionState<number>("roughcut:step", 1);
  // 所有素材目录与导出目录保存一次永久记忆（基于 localStorage）
  const [title, setTitle] = useSessionState<string>("roughcut:title", "");
  const [mediaDir, setMediaDir] = useSessionState<string>(
    "roughcut:mediaDir",
    "media",
  );
  const [scriptPath, setScriptPath] = useSessionState<string>(
    "roughcut:scriptPath",
    "",
  );
  const [chineseScriptPath, setChineseScriptPath] = useSessionState<string>(
    "roughcut:chineseScriptPath",
    "",
  );
  const [exportDraftDir, setExportDraftDir] = useSessionState<string>(
    "roughcut:exportDraftDir",
    "drafts",
  );
  const [engine, setEngine] = useSessionState<string>(
    "roughcut:engine",
    "auto",
  );
  const [exportSrt, setExportSrt] = useSessionState<boolean>(
    "roughcut:exportSrt",
    true,
  );
  const [lastRunMeta, setLastRunMeta] = useState<{
    engineUsed?: string;
    exportedSrtPath?: string;
    exportedDrafts?: string[];
  } | null>(null);
  const [draftResult, setDraftResult] = useState<{
    draftDir?: string;
    draftName?: string;
  } | null>(null);
  const [ratio, setRatio] = useState(styleConfig.aspectRatio || "9:16");
  const [reviewEdits, setReviewEdits] = useState<
    Record<string, { startMs: string; endMs: string }>
  >({});

  useEffect(() => {
    if (styleConfig.aspectRatio && styleConfig.aspectRatio !== ratio) {
      setRatio(styleConfig.aspectRatio);
    }
  }, [styleConfig.aspectRatio]); // eslint-disable-line react-hooks/exhaustive-deps

  // Item 7b: 实时无漏提取预览（随用户输入即时更新）
  const [liveExtraction, setLiveExtraction] = useState<{items: ExtractedScriptDialogueItem[]; plainSubtitlesText: string}>({items: [], plainSubtitlesText: ""});
  const [previewNote, setPreviewNote] = useState("");
  useEffect(() => {
    setLiveExtraction({items: [], plainSubtitlesText: ""});
    setPreviewNote("");
  }, [roughCut.scriptText, mode, scriptPath, chineseScriptPath]);

  const unresolvedReviews = useMemo(
    () => (sess?.reviewItems || []).filter((r: any) => !r.resolved),
    [sess],
  );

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
        ? resolveCanvasDimensions(
            "custom",
            styleConfig.canvasWidth,
            styleConfig.canvasHeight,
          )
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

  const executeRoughCut = async (inspectOnly: boolean) => {
    const rawInput = (roughCut.scriptText || "").trim();
    if (!rawInput && !(mode === "overseas" && scriptPath.trim())) {
      toast.warning("请先在「剧本原文」框中粘贴剧本文本");
      return;
    }

    const fallbackTitle =
      mode === "overseas" ? "海外漫剧双语粗剪" : "短剧粗剪工程";
    const payload: Record<string, any> = {
      mode,
      title: title.trim() || fallbackTitle,
      mediaDir: inspectOnly ? undefined : mediaDir.trim() || "media",
      scriptPath:
        mode === "overseas" && !rawInput ? scriptPath.trim() || undefined : undefined,
      chineseScriptPath:
        mode === "overseas" ? chineseScriptPath.trim() || undefined : undefined,
      engine,
      exportSrt,
      ratio,
      aspectRatio: styleConfig.aspectRatio || ratio,
      canvasWidth: styleConfig.canvasWidth,
      canvasHeight: styleConfig.canvasHeight,
      styleConfig,
      scriptText: rawInput,
      inspectOnly,
    };
    const key = inspectOnly ? "inspect" : "run";
    const label = inspectOnly ? "预检台词" : "粗剪";

    const res = await task.run(
      key,
      label,
      async () => {
        if (inspectOnly) {
          return api<any>("/api/v1/editing/roughcut/run", { method: "POST", body: payload });
        }
        // 正式粗剪走后台任务，实时显示进度
        const started = await api<{ job: any }>("/api/v1/editing/roughcut/start", { method: "POST", body: payload });
        const id = started?.job?.id;
        if (!id) throw new Error("粗剪任务没有启动");
        const begin = Date.now();
        setRunJob({ id, status: "running", progress: 0, stage: started.job.stage || "正在准备粗剪…", startedAt: begin });
        let job = started.job;
        try {
          while (job && (job.status === "queued" || job.status === "running")) {
            await new Promise((r) => window.setTimeout(r, 800));
            const d = await api<{ job: any }>(`/api/v1/editing/jobs/detail?jobId=${encodeURIComponent(id)}`).catch(() => null);
            if (d?.job) {
              job = d.job;
              setRunJob({ id, status: "running", progress: job.progress || 0, stage: job.stage || "", logs: job.logs, startedAt: begin });
            }
          }
        } finally {
          refreshMembership().catch(() => undefined);
        }
        setRunJob(null);
        if (job?.status === "cancelled") throw new Error("已取消粗剪");
        if (job?.status !== "completed") throw new Error(job?.error || "粗剪失败");
        return job.result;
      },
      {
        success: (r) => {
          const n = r?.session?.alignedItems?.length || 0;
          return inspectOnly ? "预检完成" : `粗剪完成，对上 ${n} 句台词`;
        },
      },
    );

    if (res?.session) {
      const items: ExtractedScriptDialogueItem[] = (res.session.extractedLines || []).map((line: any) => ({
        index: line.index, sourceLine: line.index, speaker: line.speaker || "",
        text: line.textZh || line.textEn || "", textEn: line.textZh ? line.textEn : undefined,
      }));
      setLiveExtraction({items, plainSubtitlesText: items.map(it => [it.text,it.textEn].filter(Boolean).join("\n")).join("\n")});
      setPreviewNote(items.length ? "" : "没有提取到角色对白，请检查剧本格式");
      if (inspectOnly) return;
      setReviewEdits({});
      setDraftResult(null);
      setLastRunMeta({
        engineUsed: res.engineUsed,
        exportedSrtPath: res.exportedSrtPath,
        exportedDrafts: res.exportedDrafts,
      });
      patchStore({ roughCut: { ...roughCut, session: res.session } });
      if (!inspectOnly) {
        window.setTimeout(
          () =>
            document
              .getElementById("hh-rc-result")
              ?.scrollIntoView({ behavior: "smooth", block: "start" }),
          120,
        );
      }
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
      { success: "已核对确认并并入正式字幕轨" },
    );
    if (res?.session) {
      patchStore({ roughCut: { ...roughCut, session: res.session } });
    }
  };

  const transferToTimeline = async (alsoExport: boolean) => {
    if (!sess) return;
    if (alsoExport && unresolvedReviews.length && !window.confirm("还有 " + unresolvedReviews.length + " 句未定位，继续只导出已对齐的字幕？")) return;
    const fallbackTitle =
      mode === "overseas" ? "海外漫剧双语粗剪" : "短剧粗剪工程";
    const res = await task.run(
      alsoExport ? "transfer-export" : "transfer",
      alsoExport ? "导出剪映草稿" : "转入时间线",
      async () => {
        const transferred = await api<{
          project?: EditProject;
          draftExport?: any;
        }>("/api/v1/editing/roughcut/transfer", {
          method: "POST",
          body: { sessionId: sess.id, exportDraftDir: "" },
        });
        let finalProj = transferred.project;
        if (!finalProj?.id) throw new Error("粗剪时间线未创建，请检查章节原片");
        let finalExport = transferred.draftExport;
        if (finalProj) {
          try {
            const styled = await api<{ project: EditProject }>(
              "/api/v1/editing/projects/op",
              {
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
              },
            );
            if (styled?.project) finalProj = styled.project;
          } catch {
            /* 保留已转入的工程 */
          }
          if (alsoExport) {
            const exported = await api<{ export: any; registeredDir: string }>(
              "/api/v1/editing/projects/register-jianying",
              {
                method: "POST",
                body: {
                  projectId: finalProj.id,
                  draftName:
                    finalProj.timeline?.name || title.trim() || fallbackTitle,
                  outputParentDir: exportDraftDir.trim() || "drafts",
                  allowOverwrite: true,
                  allowWhileRunning: false,
                  aspectRatio: styleConfig.aspectRatio,
                  canvasWidth: styleConfig.canvasWidth,
                  canvasHeight: styleConfig.canvasHeight,
                  styleConfig,
                },
              },
            );
            if (!exported.registeredDir) throw new Error("剪映未返回已登记的草稿路径");
            finalExport = { ...exported.export, draftDir: exported.registeredDir };
          }
        }
        return { project: finalProj, draftExport: finalExport };
      },
      {
        success: alsoExport ? "已写入剪映草稿列表" : "已转入时间线",
      },
    );
    if (res?.project) {
      setActiveProject(res.project);
      if (res.draftExport) {
        patchStore({ lastExportDraft: res.draftExport });
        setDraftResult({
          draftDir: res.draftExport.draftDir,
          draftName: res.draftExport.draftName,
        });
      }
    }
  };

  const alignedItems = sess?.alignedItems || [];
  const chapters: string[] = sess?.chapters || [];
  const bilingual = mode === "overseas";
  const ratioPreset =
    ASPECT_RATIO_PRESETS.find((p) => p.value === styleConfig.aspectRatio) ||
    ASPECT_RATIO_PRESETS[0];
  const draftNamePreview =
    title.trim() || (bilingual ? "海外漫剧双语粗剪" : "短剧粗剪工程");
  const draftDirPreview = `${(exportDraftDir.trim() || "drafts").replace(/[\\/]+$/, "")}/${draftNamePreview}`;
  const hasScript =
    !!(roughCut.scriptText || "").trim() || (bilingual && !!scriptPath.trim());

  const updateLine = (
    which: "line1" | "line2",
    patch: Partial<SubtitleLineStyle>,
  ) => {
    setStyleConfig({
      ...styleConfig,
      [which]: { ...styleConfig[which], ...patch },
    });
  };

  const resetLines = () => {
    setStyleConfig({
      ...styleConfig,
      line1: { ...DEFAULT_LINE1_STYLE },
      line2: { ...DEFAULT_LINE2_STYLE },
    });
  };

  const goStep = (next: number) => {
    setStep(Math.min(STEPS.length, Math.max(1, next)));
  };

  const nextStep = () => {
    if (step === 3 && !hasScript) {
      toast.warning("先粘贴剧本，或选择剧本文件");
      return;
    }
    goStep(step + 1);
  };

  // 预览舞台：按画幅等比缩放
  const stageMaxW = 300;
  const stageMaxH = 440;
  const ar =
    Math.max(1, styleConfig.canvasWidth) /
    Math.max(1, styleConfig.canvasHeight);
  let stageW = stageMaxW;
  let stageH = stageW / ar;
  if (stageH > stageMaxH) {
    stageH = stageMaxH;
    stageW = stageH * ar;
  }
  const hasCjk = (v?: string) => !!v && /[\u4e00-\u9fff]/.test(v);
  const sampleZh =
    [alignedItems[0]?.textZh, liveExtraction.items[0]?.text].find(hasCjk) ||
    "是谁在门外装神弄鬼？";
  const sampleEn =
    alignedItems[0]?.textEn ||
    liveExtraction.items[0]?.textEn ||
    "Who dares lurk outside the gate?";

  const heightPct = (posY: number) => Math.round(((posY + 1) / 2) * 100);

  const lineControls = (which: "line1" | "line2", label: string) => {
    const line = styleConfig[which];
    return (
      <div className={w.lineCard}>
        <div className={w.lineCardHead}>
          <span className={w.lineDot} data-line={which} />
          <span className="hh-strong">{label}</span>
        </div>
        <div className={w.ctrlRow}>
          <span className={w.ctrlLabel}>字体</span>
          <Select
            size="sm"
            value={line.fontFamily}
            onChange={(e) => updateLine(which, { fontFamily: e.target.value })}
            options={SUBTITLE_FONT_PRESETS.map((f) => ({ value: f, label: f }))}
          />
        </div>
        <div className={w.ctrlRow}>
          <span className={w.ctrlLabel}>字号</span>
          <input
            className={w.range}
            type="range"
            min={4}
            max={36}
            step={0.5}
            value={line.fontSize}
            onChange={(e) =>
              updateLine(which, { fontSize: Number(e.target.value) })
            }
          />
          <span className={w.ctrlValue}>{line.fontSize}</span>
        </div>
        <div className={w.ctrlRow}>
          <span className={w.ctrlLabel}>离底高度</span>
          <input
            className={w.range}
            type="range"
            min={0}
            max={100}
            step={1}
            value={heightPct(line.posY)}
            onChange={(e) =>
              updateLine(which, {
                posY:
                  Math.round((Number(e.target.value) / 50 - 1) * 100) / 100,
              })
            }
          />
          <span className={w.ctrlValue}>{heightPct(line.posY)}%</span>
        </div>
        <div className={w.ctrlRow}>
          <span className={w.ctrlLabel}>颜色</span>
          <input
            className={w.color}
            type="color"
            value={line.textColor}
            onChange={(e) => updateLine(which, { textColor: e.target.value })}
          />
          <Button
            size="sm"
            variant={line.bold ? "soft" : "ghost"}
            onClick={() => updateLine(which, { bold: !line.bold })}
          >
            粗体
          </Button>
        </div>
      </div>
    );
  };

  const outputs: Array<{ icon: React.ReactNode; title: string; detail: React.ReactNode }> = [
    {
      icon: <Scissors size={16} />,
      title: "剪映草稿",
      detail: (
        <>
          视频按章节顺序排好，字幕已对上时间
          <code className={w.path}>{draftDirPreview}</code>
        </>
      ),
    },
    {
      icon: <Subtitles size={16} />,
      title: bilingual ? "字幕轨 × 2" : "字幕轨 × 1",
      detail: bilingual
        ? `中文 ${styleConfig.line1.fontSize} 号 · 离底 ${heightPct(styleConfig.line1.posY)}%；英文 ${styleConfig.line2.fontSize} 号 · 离底 ${heightPct(styleConfig.line2.posY)}%`
        : `中文 ${styleConfig.line1.fontSize} 号 · 离底 ${heightPct(styleConfig.line1.posY)}%`,
    },
    {
      icon: <Film size={16} />,
      title: "画幅",
      detail: `${ratioPreset.shortLabel} · ${styleConfig.canvasWidth}×${styleConfig.canvasHeight}`,
    },
  ];

  return (
    <div className={s.roughCutFullViewport}>
      <PageHeader icon={<tool.Icon />} title={tool.name} />

      <nav className={w.stepper} aria-label="粗剪步骤">
        {STEPS.map((it, idx) => {
          const n = idx + 1;
          const state = n === step ? "on" : n < step ? "done" : "todo";
          return (
            <button
              key={it.title}
              type="button"
              className={w.stepItem}
              data-state={state}
              onClick={() => goStep(n)}
            >
              <span className={w.stepNum}>
                {state === "done" ? <Check size={13} /> : n}
              </span>
              <span className={w.stepText}>
                <b>{it.title}</b>
                <small>{it.sub(mode)}</small>
              </span>
            </button>
          );
        })}
      </nav>

      {!runJob && <TaskStatusPanel task={task} />}

      <section className={w.body}>
        {step === 1 && (
          <div className={w.stepPane}>
            <h3 className={w.paneTitle}>要不要中英双语字幕？</h3>
            <div className={w.choiceGrid}>
              {[
                {
                  value: "domestic" as const,
                  icon: <Film size={22} />,
                  title: "只要中文字幕",
                  desc: "国内短剧 · 一行中文",
                  zh: "是谁在门外装神弄鬼？",
                  en: "",
                },
                {
                  value: "overseas" as const,
                  icon: <Globe size={22} />,
                  title: "中英双语字幕",
                  desc: "海外剧 · 中文 + 英文两行",
                  zh: "是谁在门外装神弄鬼？",
                  en: "Who dares lurk outside the gate?",
                },
              ].map((c) => (
                <button
                  key={c.value}
                  type="button"
                  className={w.choice}
                  data-on={mode === c.value}
                  onClick={() => switchMode(c.value)}
                >
                  <span className={w.choiceIcon}>{c.icon}</span>
                  <span className={w.choiceTitle}>{c.title}</span>
                  <span className={w.choiceDesc}>{c.desc}</span>
                  <span className={w.choiceDemo}>
                    <span>{c.zh}</span>
                    {c.en && <span className={w.choiceDemoEn}>{c.en}</span>}
                  </span>
                  {mode === c.value && (
                    <span className={w.choiceTick}>
                      <Check size={14} />
                    </span>
                  )}
                </button>
              ))}
            </div>
          </div>
        )}

        {step === 2 && (
          <div className={w.stepPane}>
            <h3 className={w.paneTitle}>剧名和存放位置</h3>
            <div className={w.formNarrow}>
              <Field label="剧名">
                <Input
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  placeholder="如：星河战神-第1集"
                />
              </Field>
              <Field label="素材文件夹" hint="每集视频放在这个文件夹里">
                <SandboxPathInput
                  mode="folder"
                  value={mediaDir}
                  onChange={setMediaDir}
                  title="选择素材文件夹"
                />
              </Field>
              <Field label="剪映草稿保存到">
                <SandboxPathInput
                  mode="folder"
                  value={exportDraftDir}
                  onChange={setExportDraftDir}
                  title="选择剪映草稿文件夹"
                />
              </Field>
              <div className={w.pathHint}>
                <FolderOpen size={14} />
                <span>草稿会保存为</span>
                <code className={w.path}>{draftDirPreview}</code>
              </div>
            </div>
          </div>
        )}

        {step === 3 && (
          <div className={w.stepPane}>
            <h3 className={w.paneTitle}>剧本和字幕匹配</h3>
            {bilingual && (
              <FormGrid cols={2}>
                <Field label="英文剧本文件（可选）">
                  <SandboxPathInput
                    mode="file"
                    filters={SCRIPT_FILE_FILTERS}
                    value={scriptPath}
                    onChange={setScriptPath}
                    title="选择剧本或字幕文件"
                    placeholder="也可以直接粘贴到下方"
                  />
                </Field>
                <Field label="中文对照文件（可选）">
                  <SandboxPathInput
                    mode="file"
                    filters={SCRIPT_FILE_FILTERS}
                    value={chineseScriptPath}
                    onChange={setChineseScriptPath}
                    title="选择中文对照剧本"
                    placeholder="可选"
                  />
                </Field>
              </FormGrid>
            )}

            <div className={s.scriptExtractSplit}>
              <div className={s.roughCutScriptField}>
                <Field label={bilingual ? "中英剧本" : "剧本"}>
                  <Textarea
                    rows={12}
                    value={roughCut.scriptText}
                    onChange={(e) => setScriptText(e.target.value)}
                    placeholder={
                      bilingual ? OVERSEAS_PLACEHOLDER : DOMESTIC_PLACEHOLDER
                    }
                  />
                </Field>
              </div>

              <div className={s.scriptExtractPanel}>
                {previewNote && <div role="status">{previewNote}</div>}
                <div className={s.scriptExtractHead}>
                  <span className="hh-row hh-gap-1" style={{ alignItems: "center" }}>
                    <Subtitles size={14} style={{ color: "var(--accent-text)" }} />
                    <span>提取出的台词</span>
                  </span>
                  <div className="hh-row-wrap hh-gap-1" style={{ alignItems: "center" }}>
                    <Button size="sm" icon={<Search size={12} />} loading={task.isBusy("inspect")}
                      onClick={() => void executeRoughCut(true)}>预检台词</Button>
                    <Badge tone={liveExtraction.items.length > 0 ? "success" : "neutral"}>
                      {liveExtraction.items.length} 句
                    </Badge>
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
                <div className={s.scriptExtractList}>
                  {liveExtraction.items.length === 0 ? (
                    <div className="hh-xs hh-subtle" style={{ padding: "24px 8px", textAlign: "center" }}>
                      粘贴剧本或选好文件后，点击「预检台词」查看对白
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

            <div className={w.subHead}>字幕匹配程度</div>
            <div className={w.engineGrid}>
              {ROUGHCUT_ENGINE_OPTIONS.map((o) => (
                <button
                  key={o.value}
                  type="button"
                  className={w.engine}
                  data-on={engine === o.value}
                  onClick={() => setEngine(o.value)}
                >
                  <b>{o.label}</b>
                  <small>{o.desc}</small>
                </button>
              ))}
            </div>
          </div>
        )}

        {step === 4 && (
          <div className={w.stepPane}>
            <h3 className={w.paneTitle}>画幅和字幕样式</h3>
            <div className={w.styleGrid}>
              <div className={w.stageWrap}>
                <div
                  className={w.stage}
                  style={{ width: Math.round(stageW), height: Math.round(stageH) }}
                >
                  <span className={w.stageTag}>
                    {ratioPreset.shortLabel} · {styleConfig.canvasWidth}×{styleConfig.canvasHeight}
                  </span>
                  <div
                    className={w.stageLine}
                    style={buildSubtitlePreviewCss(
                      styleConfig.line1,
                      stageW,
                      stageH,
                      styleConfig.canvasWidth,
                      styleConfig.canvasHeight,
                    )}
                  >
                    {sampleZh}
                  </div>
                  {bilingual && (
                    <div
                      className={w.stageLine}
                      style={buildSubtitlePreviewCss(
                        styleConfig.line2,
                        stageW,
                        stageH,
                        styleConfig.canvasWidth,
                        styleConfig.canvasHeight,
                      )}
                    >
                      {sampleEn}
                    </div>
                  )}
                </div>
              </div>

              <div className={w.styleSide}>
                <div className={w.subHead}>画幅比例</div>
                <div className={w.ratioGrid}>
                  {ASPECT_RATIO_PRESETS.filter((p) => p.value !== "custom").map((p) => (
                    <button
                      key={p.value}
                      type="button"
                      className={w.ratio}
                      data-on={styleConfig.aspectRatio === p.value}
                      onClick={() => handleRatioChange(p.value)}
                    >
                      <span
                        className={w.ratioShape}
                        style={{
                          aspectRatio: `${p.width} / ${p.height}`,
                          [p.width >= p.height ? "width" : "height"]: 20,
                        }}
                      />
                      <b>{p.value}</b>
                      <small>{p.desc}</small>
                    </button>
                  ))}
                </div>

                <div className={w.subHead}>
                  字幕
                  <Button size="sm" variant="ghost" onClick={resetLines}>
                    恢复默认
                  </Button>
                </div>
                <div className={w.lineGrid}>
                  {lineControls("line1", bilingual ? "中文（上行）" : "中文字幕")}
                  {bilingual && lineControls("line2", "英文（下行）")}
                </div>
              </div>
            </div>
          </div>
        )}

        {step === 5 && (
          <div className={w.stepPane}>
            <h3 className={w.paneTitle}>最终输出</h3>
            <div className={w.outGrid}>
              {outputs.map((o) => (
                <div key={o.title} className={w.outCard}>
                  <span className={w.outIcon}>{o.icon}</span>
                  <div className={w.outText}>
                    <b>{o.title}</b>
                    <span>{o.detail}</span>
                  </div>
                </div>
              ))}
              <div className={w.outCard}>
                <span className={w.outIcon}>
                  <Copy size={16} />
                </span>
                <div className={w.outText}>
                  <b>SRT 字幕文件</b>
                  <span>{bilingual ? "中英字幕各一份" : "中文字幕一份"}</span>
                </div>
                <Switch checked={exportSrt} onChange={setExportSrt} />
              </div>
            </div>

            <RoughCutEnvCard bilingual={bilingual} onState={setEnvState} />

            {runJob && (
              <div className={w.runCard}>
                <div className={w.runTop}>
                  <Sparkles size={16} />
                  <b>{runJob.stage || "正在粗剪…"}</b>
                  <span className={w.runPct}>{Math.round(runJob.progress)}%</span>
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() =>
                      void api("/api/v1/editing/jobs/cancel", { method: "POST", body: { jobId: runJob.id } }).catch((e) => toast.error(errMsg(e)))
                    }
                  >
                    取消
                  </Button>
                </div>
                <Progress value={runJob.progress} indeterminate={runJob.progress <= 0} />
                <div className={w.runMeta}>
                  <span>{(runJob.logs || []).filter((l) => !/^[A-Z_]+=/.test(l)).slice(-1)[0] || ""}</span>
                  <span>已用时 {Math.max(0, Math.floor((runNow - runJob.startedAt) / 1000))} 秒</span>
                </div>
              </div>
            )}

            <div className={w.runBar}>
              {envState.loaded && !envState.ffmpegReady && <span className="hh-xs hh-muted">先安装 FFmpeg 才能开始粗剪</span>}

              <Button
                variant="primary"
                size="lg"
                icon={<Sparkles />}
                loading={task.isBusy("run")}
                disabled={envState.loaded && !envState.ffmpegReady}
                onClick={() => void executeRoughCut(false)}
              >
                {sess ? "重新粗剪" : "开始粗剪"}
              </Button>
              {sess && alignedItems.length > 0 && (
                <Button
                  variant="primary"
                  size="lg"
                  icon={<Scissors />}
                  iconRight={<ArrowRight />}
                  loading={task.isBusy("transfer-export")}
                  onClick={() => void transferToTimeline(true)}
                >
                  导出剪映草稿
                </Button>
              )}
            </div>

            {draftResult?.draftDir && (
              <div className={s.rcDraftDone}>
                <CheckCircle2 size={15} />
                <span className="hh-grow">
                  草稿已保存：<code className="hh-mono">{draftResult.draftDir}</code>
                </span>
                <Button
                  size="sm"
                  variant="soft"
                  icon={<FolderOpen />}
                  onClick={() => void openInExplorer(draftResult.draftDir!, false)}
                >
                  打开文件夹
                </Button>
                <Button size="sm" variant="ghost" onClick={() => navigate("jianying-draft-library")}>
                  草稿库
                </Button>
              </div>
            )}
            {lastRunMeta?.exportedSrtPath && (
              <div className="hh-xs hh-muted">
                SRT：<code className="hh-mono">{lastRunMeta.exportedSrtPath}</code>
              </div>
            )}

            {sess && chapters.length > 0 && (
              <div id="hh-rc-result">
                <Panel
                  title="粗剪结果"
                  icon={<ListOrdered />}
                  subtitle={`${chapters.length} 段 · ${alignedItems.length} 句字幕`}
                >
                  <RoughCutPreview chapters={chapters} cues={alignedItems} />
                </Panel>
              </div>
            )}

            {sess && (
              <div className={s.splitHost}>
                <div className={s.splitHalf}>
                  <Panel title="字幕时间轴" icon={<CheckCircle2 />} subtitle={`${alignedItems.length} 句`} flush>
                    <Table
                      flush
                      compact
                      data={alignedItems}
                      rowKey={(a: any, i) => a.id || `${a.lineIndex}-${i}`}
                      empty="还没有对上的台词"
                      columns={[
                        {
                          key: "line",
                          title: "#",
                          width: 52,
                          numeric: true,
                          render: (a: any) => <span className="hh-mono">{a.lineIndex}</span>,
                        },
                        { key: "speaker", title: "角色", width: 80, render: (a: any) => a.speaker || "—" },
                        {
                          key: "text",
                          title: "台词",
                          render: (a: any) => (
                            <div>
                              <div className="hh-strong">{a.textZh || ""}</div>
                              {a.textEn && <div className="hh-xs hh-muted">{a.textEn}</div>}
                            </div>
                          ),
                        },
                        {
                          key: "range",
                          title: "时间",
                          width: 130,
                          numeric: true,
                          render: (a: any) => (
                            <span className="hh-mono">
                              {fmtClock(a.startMs)} – {fmtClock(a.endMs)}
                            </span>
                          ),
                        },
                      ]}
                    />
                  </Panel>

                  <Panel
                    title="待核对"
                    icon={<AlertTriangle />}
                    actions={
                      <Badge tone={unresolvedReviews.length > 0 ? "warning" : "success"}>
                        {unresolvedReviews.length > 0 ? `${unresolvedReviews.length} 句` : "没有"}
                      </Badge>
                    }
                    flush
                  >
                    {unresolvedReviews.length === 0 ? (
                      <div className="hh-xs hh-subtle" style={{ padding: 16 }}>
                        全部台词都已对上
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
                            title: "#",
                            width: 52,
                            numeric: true,
                            render: (r: any) => <span className="hh-mono">{r.lineIndex}</span>,
                          },
                          {
                            key: "detail",
                            title: "台词",
                            render: (r: any) => (
                              <div>
                                <div className="hh-strong">{r.textZh || r.textEn}</div>
                                <div className="hh-xs hh-warning" style={{ marginTop: 2 }}>
                                  {r.reasonDetail}
                                </div>
                              </div>
                            ),
                          },
                          {
                            key: "fix",
                            title: "手动填时间（毫秒）",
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
                                      setReviewEdits((prev) => ({
                                        ...prev,
                                        [r.id]: { ...ed, startMs: e.target.value },
                                      }))
                                    }
                                  />
                                  <Input
                                    size="sm"
                                    type="number"
                                    style={{ width: 72 }}
                                    value={ed.endMs}
                                    onChange={(e) =>
                                      setReviewEdits((prev) => ({
                                        ...prev,
                                        [r.id]: { ...ed, endMs: e.target.value },
                                      }))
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
          </div>
        )}
      </section>

      <footer className={w.navBar}>
        <Button
          icon={<ArrowLeft />}
          disabled={step === 1}
          onClick={() => goStep(step - 1)}
        >
          上一步
        </Button>
        <span className={w.navCount}>
          {step} / {STEPS.length}
        </span>
        {step < STEPS.length ? (
          <Button variant="primary" iconRight={<ArrowRight />} onClick={nextStep}>
            下一步：{STEPS[step].title}
          </Button>
        ) : (
          <Button variant="primary" icon={<Scissors />}
            disabled={!sess || !alignedItems.length || task.isBusy("run")}
            loading={task.isBusy("transfer-export")}
            onClick={() => void transferToTimeline(true)}>
            导出到剪映
          </Button>
        )}
      </footer>
    </div>
  );
}
