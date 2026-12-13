// Match bare addresses only for known platforms. Keep signed query strings intact.
const linkStart = /https?:\/\/|(?<![\w.@-])(?:[\w-]+\.)*(?:douyin\.com|iesdouyin\.com|tiktok\.com|novelquickapp\.com|hongguoduanju\.com|bilibili\.com|b23\.tv|youtube\.com|youtu\.be|xiaohongshu\.com|xhslink\.com)\//gi;

export function parseLinks(raw: string): string[] {
  const links = new Set<string>();
  const text = raw
    .replace(/\[[^\]\r\n]*\]\((https?:\/\/[^\s)]+)\)/gi, " $1 ")
    .replace(/[\u200b\ufeff]/g, "").replace(/&amp;/gi, "&");
  for (const token of text.split(/[\s"'<>，。！？；、：（）【】《》“”‘’]+/u)) {
    for (const part of token.split(/[,;|](?=https?:\/\/)/i)) {
      if (/^BV[0-9A-Za-z]{10}$/.test(part)) {
        links.add(`https://www.bilibili.com/video/${part}/`);
        continue;
      }
      const start = part.search(linkStart);
      if (start < 0) continue;
      let value = part.slice(start).replace(/[.,;!\]}]+$/, "");
      if (!value.includes("(")) value = value.replace(/\)+$/, "");
      if (!/^https?:\/\//i.test(value)) value = "https://" + value;
      try {
        const url = new URL(value);
        if (url.username || url.password || !url.hostname) continue;
        links.add(url.href);
      } catch {
        // Ignore malformed fragments in pasted captions.
      }
    }
  }
  return [...links];
}
