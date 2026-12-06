import {readReferenceFile,referenceFileAccept,referencedFiles,mentionPattern} from './file-reference.js';
import {composerIcon} from './composer-icons.js';

function mentionAtCursor(input){
  const end=input.selectionStart;
  if(end!==input.selectionEnd)return null;
  const match=/[@＠]([^@＠「」\r\n]{0,120})$/.exec(input.value.slice(0,end));
  if(!match||/[\w.%+-]/.test(input.value[match.index-1]||''))return null;
  return {start:match.index,end,query:match[1].trim().toLowerCase()};
}

const referenceName=ref=>ref.label.replace(/^资料 · /,'');

export function agentFileMentions({compose,input,el,read,showError,onRemove}){
  const drafts=new Map();
  const bindings=key=>{
    if(!drafts.has(key))drafts.set(key,new Map());
    return drafts.get(key);
  };
  const menu=el('div',null,compose,'ysa-file-mentions');
  menu.id='ysa-file-mentions-'+crypto.randomUUID();
  menu.setAttribute('role','listbox');menu.setAttribute('aria-label','选择行内引用');menu.hidden=true;
  input.setAttribute('aria-autocomplete','list');
  const picker=el('input',null,compose);
  picker.type='file';picker.accept=referenceFileAccept;picker.hidden=true;
  const overlay=el('div',null,compose,'ysa-reference-highlight');overlay.hidden=true;
  const mirror=el('div',null,overlay);
  let active=0,options=[],pendingUpload;
  let draftKey=read()?.key;
  const draftText=new Map();
  let paintedValue,paintedKey,paintedDisabled;

  function alignHighlight(){
    if(overlay.hidden)return;
    const style=input.ownerDocument.defaultView.getComputedStyle(input);
    Object.assign(overlay.style,{left:input.offsetLeft+'px',top:input.offsetTop+'px',width:input.clientWidth+'px',height:input.clientHeight+'px'});
    Object.assign(mirror.style,{font:style.font,lineHeight:style.lineHeight,letterSpacing:style.letterSpacing,padding:style.padding,transform:`translate(${-input.scrollLeft}px,${-input.scrollTop}px)`});
  }
  function paint(){
    const value=input.value,key=draftKey,disabled=input.disabled;
    if(value===paintedValue&&key===paintedKey&&disabled===paintedDisabled){alignHighlight();return;}
    paintedValue=value;paintedKey=key;paintedDisabled=disabled;
    mirror.replaceChildren();let offset=0;
    for(const match of value.matchAll(mentionPattern)){
      const token=match[0],file=bindings(key).get(token);
      if(!file)continue;
      const start=match.index,end=start+token.length;
      mirror.append(document.createTextNode(value.slice(offset,start)));
      const mark=el('mark',null,mirror,'ysa-inline-reference');
      mark.append(document.createTextNode(token.slice(0,-1)));
      const anchor=el('span','」',mark,'ysa-inline-reference-anchor');
      const remove=el('button',null,anchor,'ysa-inline-reference-remove');
      remove.type='button';remove.disabled=disabled;remove.title=`移除 ${referenceName(file)}`;
      remove.setAttribute('aria-label',remove.title);remove.append(composerIcon('close'));
      remove.onmousedown=event=>event.preventDefault();
      remove.onclick=async()=>{
        if(input.disabled||draftKey!==key||input.value!==value)return;
        input.setRangeText('',start,end,'end');const updated=input.value;
        input.focus();input.dispatchEvent(new Event('input',{bubbles:true}));
        try{if(!updated.includes(token))await onRemove?.(file);}
        catch(error){
          if(draftKey===key&&input.value===updated){input.setRangeText(token,start,start,'end');input.dispatchEvent(new Event('input',{bubbles:true}));}
          showError(error);
        }
      };
      offset=end;
    }
    overlay.hidden=offset===0;
    if(!overlay.hidden){mirror.append(document.createTextNode(value.slice(offset)));alignHighlight();}
  }
  const resize=typeof ResizeObserver==='function'?new ResizeObserver(alignHighlight):null;
  resize?.observe(input);input.addEventListener('scroll',alignHighlight);

  function close(){
    menu.hidden=true;
    input.removeAttribute('aria-activedescendant');input.removeAttribute('aria-controls');
  }
  function select(index,scroll=false){
    active=index;
    options.forEach((item,i)=>item.setAttribute('aria-selected',String(index===i)));
    input.setAttribute('aria-activedescendant',options[index].id);
    if(scroll)options[index].scrollIntoView?.({block:'nearest'});
  }
  function insert(file,target){
    const state=read();
    if(state?.key!==target.key||state.busy||input.disabled||input.value!==target.value)throw Error('输入内容已变化，请在新的位置重新输入 @ 选择引用');
    const files=bindings(target.key),name=referenceName(file).replace(/[」\r\n]/g,' ');
    let token=`@「${name}」`,index=2;
    while(files.has(token)&&files.get(token).text!==file.text)token=`@「${name}（${index++}）」`;
    files.set(token,{...file,token});
    const separator=target.end===target.value.length?' ':'';
    input.setRangeText(token+separator,target.start,target.end,'end');
    input.focus();input.dispatchEvent(new Event('input',{bubbles:true}));close();
  }
  function refresh(){
    const state=read(),range=mentionAtCursor(input);
    if(!state||state.busy||!range||input.disabled||document.activeElement!==input){close();return;}
    const target={...range,key:state.key,value:input.value};
    const files=new Map();
    for(const file of [...state.files,...bindings(state.key).values()])files.set(file.id||file.sourceKey,file);
    menu.replaceChildren();options=[];
    const add=(name,action,secondary)=>{
      const row=el('div',name,menu,'ysa-file-mention-option');
      row.id=menu.id+'-'+options.length;row.setAttribute('role','option');
      if(secondary)el('small',secondary,row);
      row.onmouseenter=()=>select(options.indexOf(row));
      row.onclick=()=>{try{action();}catch(error){showError(error);}};
      options.push(row);
    };
    for(const file of files.values()){
      const name=referenceName(file);
      if(name.toLowerCase().includes(range.query))add(name,()=>insert(file,target));
    }
    add('选择本地文件…',()=>{pendingUpload=target;close();picker.click();},'TXT、MD、JSON、CSV');
    menu.hidden=false;input.setAttribute('aria-controls',menu.id);select(0);
  }
  picker.onchange=async()=>{
    const target=pendingUpload,file=picker.files?.[0];pendingUpload=null;picker.value='';
    if(!target||!file)return;
    try{insert({...await readReferenceFile(file),id:crypto.randomUUID()},target);}catch(error){showError(error);}
  };
  menu.addEventListener('mousedown',event=>event.preventDefault());
  input.addEventListener('input',event=>{paint();if(!event.isComposing)refresh();});
  input.addEventListener('compositionend',()=>{paint();refresh();});
  input.addEventListener('focus',refresh);
  input.addEventListener('blur',close);
  input.addEventListener('click',refresh);
  input.addEventListener('keyup',event=>{if(['ArrowLeft','ArrowRight','Home','End'].includes(event.key))refresh();});
  input.addEventListener('keydown',event=>{
    if(menu.hidden||event.isComposing||event.ctrlKey||event.metaKey||event.altKey)return;
    if(event.key==='Escape'){event.preventDefault();event.stopPropagation();close();}
    if(event.key==='ArrowDown'||event.key==='ArrowUp'){
      event.preventDefault();select((active+(event.key==='ArrowDown'?1:-1)+options.length)%options.length,true);
    }
    if(event.key==='Enter'&&!event.shiftKey){event.preventDefault();options[active].click();}
  });
  return {
    sync(){
      const state=read(),key=state?.key;
      if(key!==draftKey){
        if(draftKey)draftText.set(draftKey,input.value);
        input.value=draftText.get(key)||'';
        draftKey=key;close();
      }
      if(!state||state.busy)close();
      paint();
    },
    files:prompt=>referencedFiles(prompt,bindings(read()?.key)),
    clear(){drafts.delete(draftKey);draftText.delete(draftKey);close();paint();},
    destroy(){resize?.disconnect();input.removeEventListener('scroll',alignHighlight);},
  };
}
