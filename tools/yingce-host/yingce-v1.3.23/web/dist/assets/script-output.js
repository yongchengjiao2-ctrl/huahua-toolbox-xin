const episode = /^(?:第\s*[\d零〇一二两三四五六七八九十百千]+\s*[集章节]|(?:Episode|Chapter)\s+\d+)(?=$|[\s：:、.．—–（(《【-]).*$/i;
const episodeNumber=/^(第\s*[\d零〇一二两三四五六七八九十百千]+\s*[集章节]|(?:Episode|Chapter)\s+\d+)/i;
const episodeField=/^(?:\d+\s*[:：、.)]\s*)?当前集数\s*[:：]\s*(第\s*[\d零〇一二两三四五六七八九十百千]+\s*[集章节])\s*[。.]?$/;
const scene = /^(?:场(?:次\s*[:：]\s*)?\s*\d+\s*[-–—.]\s*\d+|场次\s*[:：]\s*\d+|Scene\s+\d+(?:[-.]\d+)?)(?=$|[\s【（(:：.．])/i;
const fence = /^ {0,3}(`{3,}|~{3,})/;
const action = '[△▲Δ]';
const translation = '中文(?:对照|译文|翻译)\\s*[:：]';
const speaker = String.raw`(?:[\p{Script=Han}]{1,10}(?:[ \t]+)?(?:[A-Z][\w'-]*(?:[ \t]+[A-Z][\w'-]*){0,2})?|[A-Z][\w'-]*(?:[ \t]+[A-Z][\w'-]*){0,2})[ \t]*(?:[（(][^）()\n]{1,48}[）)]|【[^】\n]{1,48}】)[ \t]*[:：]`;
const cue = new RegExp(`^(${speaker}|${translation})[ \\t]*`, 'u');
const inlineCue = new RegExp(`(^|[ \\t]+|(?<=[。！？!?；;…—”]))(${speaker}|${translation}|${action}(?=\\s|[【\\p{Script=Han}]))`, 'gu');

function outsideFences(text, visit) {
  let open = '';
  return text.replace(/\r\n?/g, '\n').split('\n').map((line, index) => {
    const marker = line.match(fence)?.[1];
    if (open) {
      if (marker?.[0] === open[0] && marker.length >= open.length && line.trim() === marker) open = '';
      return line;
    }
    if (marker) {
      open = marker;
      return line;
    }
    if (/^(?: {4}|\t)/.test(line)) return line;
    return visit(line, index);
  });
}

function headingText(line) {
  const title = line.trim().replace(/^(?:#{1,6}|[-*+]|\d+[.)])\s+/, '');
  return title.replace(/^(\*\*|__)(.+?)\1(.*)$/, (match, _, label, rest) =>
    episode.test(label) || scene.test(label) ? label + rest : match).trim();
}

export function scriptSections(text) {
  const starts = [];
  const lines = outsideFences(text, (line, index) => {
    const heading=headingText(line);
    const field=headingText(line.replace(/^(?:\s*>\s*)+/, '')).replace(/\*\*|__/g,'');
    const marker=field.match(episodeField)?.[1];
    const title=episode.test(heading)?heading:marker;
    if(title){
      const key=title.match(episodeNumber)[1].replace(/\s+/g,'').toLowerCase();
      const previous=starts.at(-1);
      if(previous?.key!==key)starts.push({title,index,key,marker:Boolean(marker)});
      else if(previous.marker&&!marker){previous.title=title;previous.marker=false;}
    }
    return line;
  });
  return starts.map(({ title, index, marker }, i) => {
    const next = starts[i + 1];
    const body = lines.slice(index, next?.index).join('\n');
    const content=(next?body.replace(/\n\s*(?:---+|\*\*\*+)\s*$/, ''):body).trim();
    return {title,text:marker?`# ${title}\n\n${content}`:content};
  });
}

export function formatScriptOutput(text) {
  let structured = false;
  outsideFences(text, line => {
    const title = headingText(line);
    structured ||= episode.test(title) || scene.test(title);
    return line;
  });
  if (!structured) return text;

  let inScene = false;
  return outsideFences(text, line => {
    const title = headingText(line);
    if (episode.test(title)) {
      inScene = false;
      return `\n# ${title}\n`;
    }
    if (scene.test(title)) {
      inScene = true;
      const split = title.search(/\s+[△▲Δ]/);
      const header = split < 0 ? title : title.slice(0, split);
      const body = split < 0 ? '' : formatSceneLine(title.slice(split).trim());
      return `\n## ${header}\n${body ? `\n${body}` : ''}`;
    }
    return inScene ? formatSceneLine(line) : line;
  }).join('\n');
}

function formatSceneLine(line) {
  if (/^\s*(?:$|#|>|[-*+]\s|\d+[.)]\s|\|| {4}|\t)/.test(line)) return line;
  const rows = line.replace(inlineCue, (_, space, label, offset) =>
    offset === 0 ? space + label : `\n${label}`);
  return rows.split('\n').map(row => row.replace(cue, '**$1** ')).join('\n');
}
