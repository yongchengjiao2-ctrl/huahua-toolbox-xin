import {Z as reactModule,t as reactServer} from './vendor-react-DaNkUq-_.js';
import {n as initMarkdown,t as Markdown} from './ai-message-markdown-DMCN6WQ7.js';
import {formatScriptOutput} from './script-output.js';
initMarkdown();const React=reactModule();
export function outputRichText(text){
  const markup=reactServer().renderToStaticMarkup(React.createElement(Markdown,{isStreaming:false,streamingAnimation:'none'},formatScriptOutput(text)));
  const parsed=new DOMParser().parseFromString(markup,'text/html'),out=document.createElement('div');
  const allowed=new Set(['p','h1','h2','h3','strong','em','s','u','ul','ol','li','blockquote','pre','code','hr','br','table','thead','tbody','tr','th','td','a']);
  function copy(node,parent,inParagraph=false){
    if(node.nodeType===3){
      const value=inParagraph&&node.previousSibling?.nodeName==='BR'?node.textContent.replace(/^\n/,''):node.textContent;
      const lines=inParagraph?value.split('\n'):[value];
      lines.forEach((line,index)=>{if(index)parent.append(document.createElement('br'));if(line)parent.append(document.createTextNode(line));});
      return;
    }
    if(node.nodeType!==1)return;
    let tag=node.tagName.toLowerCase();if(['script','style','button','input','svg'].includes(tag)||node.classList.contains('ai-message-codeblock-header'))return;
    const heading=node.className.match?.(/\bai-message-markdown-heading-([1-6])\b/);
    const kind=node.getAttribute('data-streamdown');
    if(heading)tag='h'+Math.min(3,Number(heading[1]));
    else if(kind==='strong'||(tag==='span'&&node.classList.contains('font-semibold')))tag='strong';
    else if(kind==='em')tag='em';
    else if(/^h[4-6]$/.test(tag))tag='h3';
    const target=allowed.has(tag)?document.createElement(tag):parent;
    if(target!==parent){if(tag==='a'){const href=node.getAttribute('href')||'';if(/^(https?:|mailto:|#)/i.test(href))target.setAttribute('href',href);}if(tag==='ol'&&node.hasAttribute('start'))target.setAttribute('start',node.getAttribute('start'));parent.append(target);}
    for(const child of node.childNodes)copy(child,target,inParagraph||tag==='p');
  }
  for(const child of parsed.body.childNodes)copy(child,out);
  return out.innerHTML;
}
