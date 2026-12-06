import {x as getChapter,w as initProjects} from './projects-DAnF4Ptj.js';
import {outputRichText} from './output-rich-text.js';
initProjects();

const allowed=new Set(['h1','h2','h3','h4','h5','h6','p','strong','b','em','i','s','u','mark','br','hr','blockquote','ul','ol','li','pre','code','table','thead','tbody','tr','th','td']);
const blocked=new Set(['script','style','iframe','object','template','svg']);

export function scriptExportDocument(projectName,units){
  const doc=document.implementation.createHTMLDocument(projectName+' · 剧本');
  const charset=doc.createElement('meta');charset.setAttribute('charset','utf-8');doc.head.prepend(charset);
  const heading=doc.createElement('h1');heading.textContent=projectName;doc.body.append(heading);
  const style=doc.createElement('style');
  style.textContent='body{max-width:76ch;margin:40px auto;padding:0 24px;font:16px/1.75 system-ui,sans-serif;color:#202124;background:white}section{margin:2.5em 0}h1,h2,h3{line-height:1.35}p,li{white-space:pre-wrap}table{border-collapse:collapse}td,th{border:1px solid #d4d4d4;padding:6px}pre{white-space:pre-wrap}';
  doc.head.prepend(style);
  const copy=(node,parent)=>{
    if(node.nodeType===3){parent.append(doc.createTextNode(node.textContent));return;}
    if(node.nodeType!==1||blocked.has(node.localName))return;
    const target=allowed.has(node.localName)?doc.createElement(node.localName):parent;
    if(target!==parent)parent.append(target);
    for(const child of node.childNodes)copy(child,target);
  };
  for(const unit of units){
    const section=doc.createElement('section'),title=doc.createElement('h2');
    title.textContent=unit.title;section.append(title);doc.body.append(section);
    const source=unit.screenplayText?.trim()||unit.sourceText?.trim()||'';
    const markup=source&&!unit.screenplayText&&/^\s*</.test(source)?source:outputRichText(source||'（本章暂无正文）');
    const parsed=new DOMParser().parseFromString(markup,'text/html');
    for(const child of parsed.body.childNodes)copy(child,section);
  }
  return '<!doctype html>\n'+doc.documentElement.outerHTML;
}

export async function downloadChapterScripts(project,chapters,readChapter=getChapter){
  if(!chapters.length)throw Error('当前项目还没有章节');
  const units=[];
  for(let offset=0;offset<chapters.length;offset+=8){
    const batch=await Promise.all(chapters.slice(offset,offset+8).map(chapter=>readChapter(project.id,chapter.id)));
    units.push(...batch.map(({unit})=>unit));
  }
  const url=URL.createObjectURL(new Blob([scriptExportDocument(project.name,units)],{type:'text/html;charset=utf-8'}));
  const link=document.createElement('a');link.href=url;link.download=project.name.replace(/[\\/:*?"<>|]/g,'_').slice(0,100)+'-剧本.html';
  link.click();setTimeout(()=>URL.revokeObjectURL(url),1000);
}
