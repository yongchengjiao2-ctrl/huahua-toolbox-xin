(function (root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) module.exports = api;
  root.ScriptParser = api;
})(typeof globalThis !== "undefined" ? globalThis : this, function () {
  "use strict";

  const HIDDEN_RE = /[\u00ad\u034f\u061c\u115f\u1160\u17b4\u17b5\u180b-\u180f\u200b-\u200f\u202a-\u202e\u2060-\u206f\ufeff\ufff9-\ufffb]/g;
  const DASH_RE = /[‐‑‒–—―﹘﹣－−]/g;
  const CHINESE_DIGITS = { 零: 0, 〇: 0, 一: 1, 二: 2, 两: 2, 兩: 2, 三: 3, 四: 4, 五: 5, 六: 6, 七: 7, 八: 8, 九: 9 };
  const CHINESE_UNITS = { 十: 10, 百: 100, 千: 1000, 万: 10000, 萬: 10000 };

  function normalizeDigits(text) {
    return String(text || "").replace(/[０-９]/g, (char) => String(char.charCodeAt(0) - 0xff10));
  }

  function normalizeText(text) {
    return normalizeDigits(String(text || ""))
      .replace(/\r\n?/g, "\n")
      .replace(HIDDEN_RE, "")
      .replace(DASH_RE, "-")
      .replace(/\u0000/g, "")
      .replace(/[\u0001-\u0008\u000b\u000c\u000e-\u001f\u007f]/g, "")
      .replace(/[ \t]+$/gm, "")
      .trim();
  }

  function chineseToNumber(value) {
    const text = String(value || "").trim();
    if (!text) return NaN;
    if (/^\d+$/.test(text)) return Number(text);
    let total = 0;
    let section = 0;
    let digit = 0;
    for (const char of text) {
      if (Object.prototype.hasOwnProperty.call(CHINESE_DIGITS, char)) {
        digit = CHINESE_DIGITS[char];
        continue;
      }
      const unit = CHINESE_UNITS[char];
      if (!unit) return NaN;
      if (unit === 10000) {
        section += digit;
        total += (section || 1) * unit;
        section = 0;
      } else {
        section += (digit || 1) * unit;
      }
      digit = 0;
    }
    return total + section + digit;
  }

  function numberToChinese(value) {
    const number = Math.floor(Number(value));
    if (!Number.isFinite(number) || number < 0) return "";
    if (number === 0) return "零";
    if (number > 99999) return String(number);
    const digits = ["零", "一", "二", "三", "四", "五", "六", "七", "八", "九"];
    const units = ["", "十", "百", "千"];
    const sectionToChinese = (section) => {
      let output = "";
      let unitIndex = 0;
      let pendingZero = false;
      while (section > 0) {
        const digit = section % 10;
        if (digit === 0) {
          if (output) pendingZero = true;
        } else {
          output = digits[digit] + units[unitIndex] + (pendingZero ? "零" : "") + output;
          pendingZero = false;
        }
        unitIndex += 1;
        section = Math.floor(section / 10);
      }
      return output;
    };
    const high = Math.floor(number / 10000);
    const low = number % 10000;
    let result = high ? `${sectionToChinese(high)}万` : "";
    if (high && low && low < 1000) result += "零";
    result += low ? sectionToChinese(low) : "";
    return result.replace(/^一十/, "十").replace(/零+$/g, "").replace(/零+/g, "零");
  }

  function parseEpisodeLine(line) {
    const normalized = normalizeDigits(String(line || "").replace(HIDDEN_RE, "")).replace(DASH_RE, "-");
    const match = normalized.match(/^[\s\-_=~*#·•:：|｜─━┄┅┈┉…⋯【】\[\]()（）<>《》]*第\s*[《〈<【\[(（]?\s*([0-9零〇一二两兩三四五六七八九十百千万萬]+)\s*[》〉>】\])）]?\s*集(?:$|[\s：:._\-（(【\[].*)/);
    if (match) {
      const episode = chineseToNumber(match[1]);
      return Number.isInteger(episode) && episode > 0 ? { episode } : null;
    }
    // 常见 Word 剧本会把集标题写成“02 标题”，而不是“第 2 集”。
    // 识别这种两/三位数的独立标题，避免后续场次进入新集时仍沿用上一集的标题状态。
    const compactTitle = normalized.match(/^\s*(0*[1-9]\d{1,2})\s+(?=[一-龥《〈【])/);
    if (!compactTitle) return null;
    const episode = Number(compactTitle[1]);
    return Number.isInteger(episode) && episode > 0 ? { episode } : null;
  }

  function parseSceneLine(line) {
    // Bold markup can end between the label and colon: **场次**：2-01.
    // Ignore emphasis only for recognition; keep the original line in uploaded content.
    const normalized = normalizeDigits(String(line || "").replace(HIDDEN_RE, ""))
      .replace(DASH_RE, "-").replace(/\*\*|__/g, "");
    // Markdown 粗体标题可能只包住整行，也可能只在编号末尾闭合，例如：
    // “**场次：49 - 7**”或“场次：42 - 6**”。星号应视为标题边界，不能让场次漏识别。
    const match = normalized.match(/^[\s\-_=~*#·•:：|｜─━┄┅┈┉…⋯【】\[\]()（）<>《》]*(?:场次|場次)\s*[：:]?\s*([0-9零〇一二两兩三四五六七八九十百千万萬]+)\s*-\s*0*([0-9零〇一二两兩三四五六七八九十百千万萬]+)(?:\s|$|[*：:._\-（）()【】\[\]])/);
    if (!match) return null;
    const episode = chineseToNumber(match[1]);
    const scene = chineseToNumber(match[2]);
    return Number.isInteger(episode) && episode > 0 && Number.isInteger(scene) && scene > 0
      ? { episode, scene }
      : null;
  }

  function pageWordCount(text) {
    const source = String(text || "").replace(/\r\n?/g, "\n");
    const compact = source.replace(/ /g, "").replace(/\n/g, "").replace(/\*\*/g, "");
    return Math.floor((new TextEncoder().encode(source).length - compact.length) / 2);
  }

  function findCutIndex(text, start, desiredCount, maximumCount) {
    const countTo = (index) => pageWordCount(text.slice(start, index));
    const binary = (target) => {
      let low = start + 1;
      let high = text.length;
      let best = low;
      while (low <= high) {
        const middle = Math.floor((low + high) / 2);
        if (countTo(middle) <= target) {
          best = middle;
          low = middle + 1;
        } else {
          high = middle - 1;
        }
      }
      return best;
    };
    const hard = binary(maximumCount);
    const desired = Math.min(hard, binary(desiredCount));
    const from = Math.max(start + 1, desired - 220);
    const to = Math.min(hard, desired + 220);
    let bestBoundary = -1;
    let bestDistance = Infinity;
    for (let index = from; index <= to; index += 1) {
      if (!/[\n。！？!?；;，,、：:）)】》]/.test(text[index - 1] || "")) continue;
      const count = countTo(index);
      if (count <= 0 || count > maximumCount) continue;
      const distance = Math.abs(count - desiredCount);
      if (distance < bestDistance) {
        bestBoundary = index;
        bestDistance = distance;
      }
    }
    return bestBoundary > start ? bestBoundary : Math.max(start + 1, desired);
  }

  function splitText(text, maximumCount = 1500) {
    const source = String(text || "").trim();
    const total = pageWordCount(source);
    if (total <= 0) return [];
    if (total <= maximumCount) return [source];
    const partCount = Math.ceil(total / maximumCount);
    const parts = [];
    let start = 0;
    let remainingCount = total;
    for (let partIndex = 0; partIndex < partCount - 1; partIndex += 1) {
      const remainingParts = partCount - partIndex;
      const desired = Math.ceil(remainingCount / remainingParts);
      const cut = findCutIndex(source, start, desired, maximumCount);
      const part = source.slice(start, cut).trim();
      if (part && pageWordCount(part) > 0) parts.push(part);
      start = cut;
      remainingCount = pageWordCount(source.slice(start));
    }
    const tail = source.slice(start).trim();
    if (tail && pageWordCount(tail) > 0) parts.push(tail);
    if (!parts.length || parts.some((part) => pageWordCount(part) > maximumCount)) {
      throw new Error("正文分段失败：存在超过 1500 字的分段。");
    }
    return parts;
  }

  function createUnit(episode, scene, lines, sourceMarker) {
    const content = lines.join("\n").trim();
    if (!episode || !scene || !content) return null;
    return {
      episode,
      scene,
      sourceMarker,
      baseTitle: `${episode}-${scene}`,
      content
    };
  }

  function parseSceneUnits(lines) {
    const units = [];
    let currentEpisode = null;
    let currentScene = null;
    let currentMarker = "";
    let activeEpisodeHeader = null;
    let currentLines = [];
    let pendingLines = [];
    const flushCurrent = () => {
      const unit = createUnit(currentEpisode, currentScene, currentLines, currentMarker);
      if (unit) units.push(unit);
      currentScene = null;
      currentMarker = "";
      currentLines = [];
    };

    for (const line of lines) {
      const episodeMarker = parseEpisodeLine(line);
      const sceneMarker = parseSceneLine(line);
      if (episodeMarker) {
        flushCurrent();
        activeEpisodeHeader = episodeMarker.episode;
        pendingLines = [line];
        continue;
      }
      if (sceneMarker) {
        // Word 剧本的集标题格式并不统一（例如“02 标题”、仅“02”、或标题在文本框中）。
        // 场次“集数-场次”是实际上传名称的权威来源；旧集标题滞留时不能阻断后续正常场次。
        // 因此不再将两者差异视为致命错误，直接按当前场次标注切换集数。
        flushCurrent();
        currentEpisode = sceneMarker.episode;
        currentScene = sceneMarker.scene;
        currentMarker = line.slice(Math.max(0, line.search(/场次|場次/))).trim();
        currentLines = [...pendingLines, line];
        pendingLines = [];
        activeEpisodeHeader = sceneMarker.episode;
        continue;
      }
      if (currentScene !== null) currentLines.push(line);
      else pendingLines.push(line);
    }
    flushCurrent();
    return units;
  }

  function parseEpisodeUnits(lines) {
    const units = [];
    let episode = null;
    let content = [];
    const flush = () => {
      const unit = createUnit(episode, null, content);
      if (unit) units.push(unit);
      content = [];
    };
    for (const line of lines) {
      const marker = parseEpisodeLine(line);
      if (marker) {
        flush();
        episode = marker.episode;
        content = [line];
      } else if (episode !== null) {
        content.push(line);
      }
    }
    flush();
    return units;
  }

  function parseScript(rawText, options = {}) {
    const preserveChapters = options.preserveChapters === true;
    const maximumCount = preserveChapters ? 2000 : Number(options.maximumCount) || 1500;
    const normalized = normalizeText(rawText);
    if (!normalized) throw new Error("剧本文件没有可识别的正文。");
    const lines = normalized.split("\n");
    const hasScenes = lines.some((line) => parseSceneLine(line));
    if (!hasScenes) {
      throw new Error("没有识别到“场次：1-01”格式。为避免整集误并为一章，已停止；请检查场次标题。");
    }
    const units = parseSceneUnits(lines);
    if (!units.length) throw new Error("已识别场次标题，但没有得到可上传的场次正文。");
    const seenTitles = new Map();
    for (const unit of units) {
      if (seenTitles.has(unit.baseTitle)) {
        throw new Error(`发现重复场次标注：${unit.baseTitle}。原文分别为“${seenTitles.get(unit.baseTitle)}”和“${unit.sourceMarker}”。已停止，未自动改号。`);
      }
      seenTitles.set(unit.baseTitle, unit.sourceMarker);
    }

    const chapters = [];
    const oversizedUnits = [];
    for (const unit of units) {
      const originalWordCount = pageWordCount(unit.content);
      const parts = preserveChapters ? [unit.content] : splitText(unit.content, maximumCount);
      if (!parts.length) throw new Error(`${unit.baseTitle} 正文字数为 0，已停止。`);
      if (originalWordCount > maximumCount) {
        oversizedUnits.push({ title: unit.baseTitle, wordCount: originalWordCount, parts: parts.length });
      }
      parts.forEach((content, index) => {
        const title = parts.length > 1 ? `${unit.baseTitle}-${index + 1}` : unit.baseTitle;
        const wordCount = pageWordCount(content);
        if (!title || /^第\s*\d+\s*章$/.test(title) || wordCount <= 0 || (!preserveChapters && wordCount > maximumCount)) {
          throw new Error(`${title || unit.baseTitle} 校验失败：标题或正文不合格。`);
        }
        chapters.push({ title, content, wordCount, episode: unit.episode, scene: unit.scene, part: index + 1, parts: parts.length });
      });
    }

    return {
      normalized,
      units,
      chapters,
      stats: {
        sourceUnits: units.length,
        outputChapters: chapters.length,
        preserveChapters,
        maximumCount,
        splitUnits: preserveChapters ? 0 : oversizedUnits.length,
        oversizedUnits,
        sceneMappings: units.map((unit) => ({ sourceMarker: unit.sourceMarker, title: unit.baseTitle })),
        totalWordCount: chapters.reduce((sum, chapter) => sum + chapter.wordCount, 0)
      }
    };
  }

  // Whole scenes sort after their split parts: an existing 33-3 means the
  // complete scene is already present, while 33-3-1 only covers its first part.
  function chapterPosition(value) {
    const text = String(value || "").normalize("NFKC").trim()
      .replace(/^(?:场次|场景)\s*[:：]\s*/, "").replace(/[‐‑‒–—−]/g, "-");
    const match = text.match(/^(\d+)\s*-\s*(\d+)(?:\s*-\s*(\d+))?$/);
    if (!match) return null;
    const numbers = match.slice(1).map((part) => part === undefined ? Infinity : Number(part));
    return numbers.slice(0, match[3] === undefined ? 2 : 3).every(Number.isSafeInteger) ? numbers : null;
  }

  function compareChapterPositions(left, right) {
    for (let i = 0; i < 3; i += 1) {
      if (left[i] !== right[i]) return left[i] < right[i] ? -1 : 1;
    }
    return 0;
  }

  function planContinuation(chapters, existing, options = {}) {
    if (!Array.isArray(existing)) throw new Error("网页章节列表无效，无法确定续传位置。");
    let latest = null;
    let latestTitle = "";
    for (const row of existing) {
      const name = String(row?.name || "").trim();
      const position = chapterPosition(name);
      if (!position) {
        // The site's untouched initial placeholder is not an uploaded scene.
        if (/^第\s*1\s*章$/.test(name) && Number(row.wordCount) === 0) continue;
        throw new Error(`无法识别网页已有章节“${name}”的场次编号，请核对后重试。`);
      }
      if (!latest || compareChapterPositions(position, latest) > 0) {
        latest = position;
        latestTitle = name;
      }
    }
    if (options.preserveChapters === true && latest && latest[2] !== Infinity &&
        chapters.some(chapter => {
          const position = chapterPosition(chapter.title);
          return position && position[0] === latest[0] && position[1] === latest[1];
        })) {
      throw new Error(`网页最大场次“${latestTitle}”已按拆分模式上传，请先用原拆分模式完成续传或核对该场次，避免重复上传整章。`);
    }
    const pending = [], skipped = [];
    chapters.forEach((chapter, index) => {
      const position = chapterPosition(chapter.title);
      if (!position) throw new Error(`无法识别本地场次“${chapter.title}”。`);
      const entry = { chapter, index, position };
      (latest && compareChapterPositions(position, latest) <= 0 ? skipped : pending).push(entry);
    });
    pending.sort((a, b) => compareChapterPositions(a.position, b.position));
    return { pending, skipped, latestTitle };
  }

  return {
    chapterPosition,
    compareChapterPositions,
    planContinuation,
    normalizeText,
    parseEpisodeLine,
    parseSceneLine,
    numberToChinese,
    chineseToNumber,
    pageWordCount,
    splitText,
    parseScript
  };
});
