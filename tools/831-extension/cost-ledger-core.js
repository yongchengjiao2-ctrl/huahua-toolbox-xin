(function (root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.HuahuaCostLedgerCore = api;
})(typeof globalThis !== "undefined" ? globalThis : this, function () {
  "use strict";

  const EPISODE_RX = /(?:第\s*)?(\d{1,4})(?:\s*[章节集])?(?:\s*[-－–—]\s*(\d{1,4}))?(?:\s*[-－–—]\s*(\d{1,4}))?/;

  function money(value) {
    const number = Number(value);
    return Number.isFinite(number) ? Math.round(number * 100) / 100 : 0;
  }

  function normalizeEpisode(value) {
    const text = String(value || "").replace(/\s+/g, "").replace(/[－–—]/g, "-");
    const chineseMatch = text.match(/^第([零〇一二三四五六七八九十百两]+)[章节集](?:-(\d{1,4}))?(?:-(\d{1,4}))?/);
    if (chineseMatch) {
      const chineseNumber = parseChineseNumber(chineseMatch[1]);
      if (chineseNumber > 0) return [chineseNumber, chineseMatch[2], chineseMatch[3]].filter(Boolean).join("-");
    }
    const match = text.match(EPISODE_RX);
    if (!match) return "未识别集数";
    return [match[1], match[2], match[3]].filter(Boolean).join("-");
  }

  function parseChineseNumber(value) {
    const digits = { 零: 0, 〇: 0, 一: 1, 二: 2, 两: 2, 三: 3, 四: 4, 五: 5, 六: 6, 七: 7, 八: 8, 九: 9 };
    let total = 0; let current = 0;
    for (const char of String(value || "")) {
      if (Object.prototype.hasOwnProperty.call(digits, char)) current = digits[char];
      else if (char === "十") { total += (current || 1) * 10; current = 0; }
      else if (char === "百") { total += (current || 1) * 100; current = 0; }
    }
    return total + current;
  }

  function episodeNumber(value) {
    const normalized = normalizeEpisode(value);
    return normalized === "未识别集数" ? "" : normalized.split("-")[0];
  }

  function parsePlanText(value) {
    const text = String(value || "").replace(/\s+/g, " ").trim();
    const durationMatch = text.match(/(\d{1,3})\s*秒/);
    const explicitMoney = text.match(/(?:¥|￥)\s*(\d+(?:\.\d{1,2})?)|(?:费用|价格|花费)\s*[:：]?\s*(\d+(?:\.\d{1,2})?)\s*元?|([0-9]+(?:\.[0-9]{1,2})?)\s*元/);
    let amount = explicitMoney ? money(explicitMoney[1] || explicitMoney[2] || explicitMoney[3]) : 0;
    if (!amount && durationMatch) {
      const decimals = [...text.matchAll(/(?:^|[^\d])(\d{1,3}\.\d{1,2})(?!\d)/g)]
        .map((item) => money(item[1])).filter((item) => item > 0 && item < 1000);
      amount = decimals[0] || 0;
    }
    return {
      duration: durationMatch ? Number(durationMatch[1]) : 0,
      amount,
      matched: Boolean(durationMatch && amount > 0),
      text
    };
  }

  function recordIdentity(record) {
    return String(record?.id || [record?.deviceId, record?.createdAt, record?.projectId, record?.episode, record?.amount].join("|"));
  }

  function mergeRecords(...lists) {
    const result = [];
    const seen = new Set();
    lists.flat().forEach((record) => {
      if (!record || typeof record !== "object") return;
      const identity = recordIdentity(record);
      if (!identity || seen.has(identity)) return;
      seen.add(identity);
      result.push({ ...record, amount: money(record.amount), episode: normalizeEpisode(record.episode) });
    });
    return result.sort((a, b) => String(a.createdAt || "").localeCompare(String(b.createdAt || "")));
  }

  function summarize(records, projectId) {
    const filtered = (Array.isArray(records) ? records : []).filter((record) =>
      !projectId || String(record.projectId || "") === String(projectId)
    );
    const byEpisode = {};
    const byMember = {};
    filtered.forEach((record) => {
      const episode = normalizeEpisode(record.episode);
      const member = String(record.member || "未填写成员").trim() || "未填写成员";
      const amount = money(record.amount);
      const episodeRow = byEpisode[episode] || (byEpisode[episode] = { episode, amount: 0, count: 0, members: {} });
      episodeRow.amount = money(episodeRow.amount + amount);
      episodeRow.count += 1;
      episodeRow.members[member] = money((episodeRow.members[member] || 0) + amount);
      const memberRow = byMember[member] || (byMember[member] = { member, amount: 0, count: 0, episodes: new Set() });
      memberRow.amount = money(memberRow.amount + amount);
      memberRow.count += 1;
      memberRow.episodes.add(episode);
    });
    return {
      total: money(filtered.reduce((sum, record) => sum + money(record.amount), 0)),
      count: filtered.length,
      byEpisode: Object.values(byEpisode),
      byMember: Object.values(byMember).map((row) => ({ ...row, episodes: [...row.episodes] }))
    };
  }

  return { money, normalizeEpisode, episodeNumber, parsePlanText, mergeRecords, summarize };
});
