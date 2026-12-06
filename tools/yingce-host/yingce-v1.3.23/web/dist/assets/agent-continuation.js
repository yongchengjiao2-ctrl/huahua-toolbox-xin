import {contextCharacterLimit} from './skill-agent-core.js';

export const continuationComplete='[[YINGCE_CONTINUATION_COMPLETE]]';

export function continuationPrompt(original,received){
  const instruction='\n\n【本轮补齐要求】\n上面的原始要求仍然适用。下面是已收到正文的末尾，最后一句可能没写完。直接从断点接着写，先补完整当前句或当前集，再完成原要求中尚未输出的部分。只输出新增正文，沿用编号、语言和排版，保留衔接需要的空格和换行。不要复述已收到的正文，不要添加说明。如果原要求已完整完成，只输出 '+continuationComplete+'。\n\n【已收到正文末尾】\n';
  const budget=contextCharacterLimit-original.length-instruction.length;
  if(budget<Math.min(512,received.length))throw Error('原请求的引用过长，无法加入续写断点。可以发一条新消息，指定从未写完的集数继续。');
  const tail=received.slice(-Math.min(6000,budget));
  return original+instruction+tail;
}

export function appendContinuation(received,output){
  const candidate=output.trimStart();
  const trimmed=candidate.trimEnd();
  if(!trimmed||continuationComplete.startsWith(trimmed))return received;
  const prefix=received.trimStart();
  if(prefix.trim().length>=8&&candidate.startsWith(prefix))return received+candidate.slice(prefix.length);

  const boundary=received.trimEnd();
  const lastLine=boundary.slice(boundary.lastIndexOf('\n')+1).trimStart();
  const trailing=received.slice(boundary.length);
  const afterOverlap=length=>{
    const suffix=candidate.slice(length);
    return received+(suffix.startsWith(trailing)?suffix.slice(trailing.length):suffix);
  };
  if(lastLine.length>=4&&candidate.startsWith(lastLine))return afterOverlap(lastLine.length);
  if(candidate.length>=8&&lastLine.startsWith(candidate))return received;
  for(let length=Math.min(boundary.length,candidate.length,600);length>=8;length--){
    const overlap=boundary.slice(-length);
    if(overlap.trim().length>=8&&candidate.startsWith(overlap))return afterOverlap(length);
  }
  const startsBlock=/^(?:#{1,6}\s|[-*+]\s|\d+[.)]\s|第\s*[\d一二三四五六七八九十百]+\s*[集章节])/.test(candidate);
  return received+(startsBlock&&!/\n\s*$/.test(received)&&!/^\s*\n/.test(output)?'\n\n':'')+output;
}
