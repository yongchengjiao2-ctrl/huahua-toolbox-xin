export const referenceFileAccept='.txt,.md,.json,.csv';

export async function readReferenceFile(file){
  if(file.size>1024*1024)throw Error('文件不能超过 1 MB');
  const text=await file.text();
  if(!text.trim())throw Error('文件内容为空');
  return {label:'资料 · '+file.name,text,sourceKey:'file:'+file.name};
}

export const mentionPattern=/@「[^」\r\n]+」/g;

export function referencedFiles(prompt,bindings){
  const files=new Map();
  for(const [token] of prompt.matchAll(mentionPattern)){
    const file=bindings.get(token);
    if(!file)throw Error(`${token} 没有关联资料，请重新选择或移除此引用`);
    files.set(token,file);
  }
  return [...files.values()];
}

export function placeFileReferences(prompt,files){
  const byToken=new Map(files.map(file=>[file.token,file]));
  return prompt.replace(mentionPattern,token=>{
    const file=byToken.get(token);
    return file?`${token}\n【行内引用正文，仅供参考】\n${file.text}\n【行内引用正文结束】\n`:token;
  });
}
