import {outputRichText} from './output-rich-text.js';
import {scriptSections} from './script-output.js';
import {chapterPath} from './chapter-navigation.js';
import {a as api,o as initRequest} from './request-Dlp4yxtR.js';
import {r as storageFor,t as initStorage} from './localforage-storage-BDs_z-cE.js';
import {t as userScope,n as initScope} from './user-scope-CMp2r8yk.js';
initRequest();initStorage();initScope();
export function completedTextMessages(messages){return(messages||[]).filter(m=>['user','assistant'].includes(m.role)&&typeof m.content==='string'&&m.content.trim()&&(!m.status||['done','succeeded'].includes(m.status))&&(m.mode||'text')==='text');}
export function conversationText(conversation){return completedTextMessages(conversation.messages).map(m=>(m.role==='user'?'【用户】':'【影策】')+'\n'+m.content).join('\n\n');}
export function downloadOutput(text,title='Skill 输出'){
  const url=URL.createObjectURL(new Blob([text],{type:'text/markdown;charset=utf-8'})),a=document.createElement('a');a.href=url;a.download=title.replace(/[\\/:*?"<>|]/g,'_').slice(0,100)+'.md';a.click();setTimeout(()=>URL.revokeObjectURL(url),1000);
}
const enc=encodeURIComponent;
const html=outputRichText;
export function appendChapterOutput(unit,text){
  if(unit.screenplayText){
    const before=unit.screenplayText;
    const markup=html(text).replace(/<br\s*\/?>|<\/(?:p|h[1-6]|li|div|blockquote|pre)>/gi,'$&\n');
    const formatted=new DOMParser().parseFromString(markup,'text/html').body.textContent.trim();
    return{field:'screenplayText',before,after:before+'\n\n'+formatted};
  }
  const before=unit.sourceText||'';
  const legacy=document.createElement('p');
  legacy.textContent=before;
  const existing=!before||/^\s*<\w/.test(before)?before:legacy.outerHTML.replace(/\r\n?|\n/g,'<br>');
  return{field:'sourceText',before,after:existing+html(text)};
}
export function projectRows(data){return(data.projects||[]).map(row=>row.project||row).filter(p=>p.id);}
export async function showChapterSave({text,title='创作内容',conversationId='',messageId='',provenance}){
  const scope=userScope(),root=document.querySelector('.app-user-workspace')||document.body;
  if(document.getElementById('yingce-chapter-output-dialog'))return;
  const el=(tag,label,parent)=>{const n=document.createElement(tag);if(label!=null)n.textContent=label;parent?.append(n);return n;};
  const d=el('dialog',null,root);d.id='yingce-chapter-output-dialog';d.className='ysa-dialog ysa-output-dialog';let busy=false,preparing=false,plan,loadVersion=0,committed=false;
  const head=el('header',null,d);el('strong','保存到章节',head);const close=el('button','关闭',head);close.type='button';const dismiss=()=>{if(!busy&&!preparing){d.close();d.remove();}};close.onclick=dismiss;d.oncancel=e=>{e.preventDefault();dismiss();};
  const body=el('section',null,d);body.className='ysa-dialog-body';const fields=el('div',null,body);fields.className='ysa-output-targets';
  const project=el('select',null,fields),chapter=el('select',null,fields),name=el('input',null,fields);project.setAttribute('aria-label','保存到项目');chapter.setAttribute('aria-label','保存到章节');name.setAttribute('aria-label','新章节名称');name.placeholder='新章节名称';name.value=title;name.id='ysa-new-chapter-name';const nameLabel=el('label','新章节名称',fields);nameLabel.htmlFor=name.id;name.before(nameLabel);
  const option=(select,value,label)=>{const n=el('option',label,select);n.value=value;return n;};option(project,'','选择项目');
  const sections=messageId?scriptSections(text):[];
  const part=el('select',null,fields);part.className='ysa-output-part';part.setAttribute('aria-label','选择要保存的内容');part.hidden=sections.length<2;fields.prepend(part);
  option(part,'all','整条回复');
  sections.forEach((section,i)=>option(part,String(i),section.title));
  if(sections.length>1)option(part,'split',`按标题拆分 · 新建 ${sections.length} 个章节`);
  const help=el('p','可编辑待保存内容，预览会显示写入正文的排版。',body);
  const content=el('textarea',null,body);content.setAttribute('aria-label','保存内容');content.rows=10;content.value=text;
  const preview=el('div','选择项目和章节后，点击预览。',body),status=el('p','正在读取项目…',body);status.setAttribute('role','status');preview.className='ysa-rich-preview';preview.hidden=true;
  const footer=el('footer',null,d),previewButton=el('button','预览',footer),save=el('button','确认保存',footer);previewButton.type=save.type='button';save.className='ysa-primary';save.disabled=true;
  const error=e=>{status.textContent=e.message||String(e);status.setAttribute('role','alert');};
  const invalidate=()=>{plan=null;save.disabled=!project.value||!content.value.trim();preview.hidden=true;name.hidden=chapter.hidden||chapter.value!=='new';nameLabel.hidden=name.hidden;status.setAttribute('role','status');status.textContent=chapter.hidden?'将为每个集／章标题创建独立章节。':chapter.value==='new'?'将创建新章节。':'将追加到所选章节的正文末尾。';};
  let draftKey='all';
  const drafts=new Map();
  content.oninput=()=>{drafts.set(draftKey,content.value);invalidate();};
  name.oninput=chapter.onchange=invalidate;
  part.onchange=()=>{
    const selected=sections[Number(part.value)];
    chapter.hidden=part.value==='split';
    draftKey=selected?part.value:'all';
    content.value=drafts.get(draftKey)??selected?.text??text;
    name.value=selected?.title||title;
    help.textContent=chapter.hidden?'按集／章标题拆分。首个标题前的说明只在保存整条回复时写入。':'可编辑待保存内容，预览会显示写入正文的排版。';
    invalidate();
  };
  if(sections.length===1)name.value=sections[0].title;
  const checkScope=()=>{if(scope!==userScope())throw Error('账号已切换，请重新打开保存窗口');};
  project.onchange=async()=>{
    const request=++loadVersion;
    chapter.replaceChildren();option(chapter,'new','新建章节');invalidate();
    if(!project.value)return;
    try{
      const data=await api.get('/projects/'+enc(project.value)+'/units');
      if(request!==loadVersion||busy||committed)return;
      for(const u of data.units||[])if(u.kind==='chapter')option(chapter,u.id,'追加到 · '+u.title);
    }catch(e){if(request===loadVersion&&!busy&&!committed)error(e);}
  };
  option(chapter,'new','新建章节');
  previewButton.onclick=async(show=true)=>{
    if(busy||committed)return;
    try{
      checkScope();
      const p=project.value,c=chapter.value,t=content.value,selection=part.value;
      if(!p||!t.trim())throw Error('请选择项目并填写保存内容');
      if(selection==='split'){
        const units=scriptSections(t).map(({title,text})=>({kind:'chapter',title,sourceText:html(text)}));
        if(units.length<2)throw Error('至少保留两个独立的集／章标题，或选择保存整条回复');
        plan={projectId:p,title:`${units.length} 个章节`,units};
      }else if(c==='new'){
        if(!name.value.trim())throw Error('请填写新章节名称');
        plan={projectId:p,chapterId:'',title:name.value.trim(),after:html(t),field:'sourceText'};
      }else{
        const res=await api.get('/projects/'+enc(p)+'/units/'+enc(c));
        if(p!==project.value||c!==chapter.value||t!==content.value||selection!==part.value)throw Error('选择已变化，请重新预览');
        const unit=res.unit||res;
        plan={projectId:p,chapterId:c,title:unit.title,...appendChapterOutput(unit,t)};
      }
      const plain=plan.field==='screenplayText';
      if(plain){preview.replaceChildren();el('pre',plan.after.slice(plan.before.length).trim(),preview);}
      else preview.innerHTML=plan.units?plan.units.map(unit=>unit.sourceText).join('<hr>'):html(t);
      preview.hidden=show===false;save.disabled=false;status.textContent=plain?'画面剧本以纯文本保存。选择新建章节可保留标题和加粗。':'确认后写入章节。';
    }catch(e){plan=null;save.disabled=!project.value||!content.value.trim();error(e);}
  };
  const controls=[project,chapter,part,name,content,previewButton];
  save.onclick=async()=>{if(busy||preparing||committed)return;if(!plan){preparing=true;try{await previewButton.onclick(false);}finally{preparing=false;}}if(!plan)return;busy=true;save.disabled=true;for(const control of controls)control.disabled=true;const record={id:crypto.randomUUID(),...plan,mode:plan.units?'batch':plan.chapterId?'append':'new',conversationId,messageId,provenance,createdAt:new Date().toISOString(),status:'pending'};const store=storageFor(scope),key='yingce-chapter-outputs-v1';let journal;
    try{checkScope();const created=[];
      if(!plan.chapterId){
        const active=/^\/projects\/([^/]+)\/chapters(?:\/([^/]+))?/.exec(location.pathname);
        if(active){
          const projectId=decodeURIComponent(active[1]),chapterId=active[2]?decodeURIComponent(active[2]):sessionStorage.getItem('project-active-chapter:'+projectId);
          let editor;window.dispatchEvent(new CustomEvent('yingce-agent-editor-request',{detail:{projectId,chapterId,action:'snapshot',done:value=>editor=value}}));
          if(editor?.dirty)throw Error('请先保存当前章节的修改，再创建并打开新章节');
        }
      }
      journal=JSON.parse(await store.getItem(key)||'[]');journal.push(record);await store.setItem(key,JSON.stringify(journal));
      if(plan.units){
        const response=await api.post('/projects/'+enc(plan.projectId)+'/units/import',{units:plan.units});
        committed=true;
        record.chapterIds=(response.units||[]).map(unit=>unit.id);
        record.chapterId=record.chapterIds[0];
        if(record.chapterIds.length!==plan.units.length||record.chapterIds.some(id=>!id))throw Error('新建章节数量未确认，请到章节列表核对');
        for(let offset=0;offset<record.chapterIds.length;offset+=8){
          const checks=await Promise.all(record.chapterIds.slice(offset,offset+8).map(id=>api.get('/projects/'+enc(plan.projectId)+'/units/'+enc(id))));
          if(checks.some((check,index)=>(check.unit||check).sourceText!==plan.units[offset+index].sourceText))throw Error('章节已创建，但正文格式未确认，请到章节列表核对');
          created.push(...checks.map(check=>check.unit||check));
        }
      }
      else if(plan.chapterId){
        const path='/projects/'+enc(plan.projectId)+'/units/'+enc(plan.chapterId),r=await api.get(path),unit=r.unit||r;
        let editor;
        window.dispatchEvent(new CustomEvent('yingce-agent-editor-request',{detail:{projectId:plan.projectId,chapterId:plan.chapterId,action:'snapshot',done:v=>editor=v}}));
        if(editor?.dirty)throw Error('请先保存章节中的手动修改，再保存聊天内容');
        if(Boolean(unit.screenplayText)!==(plan.field==='screenplayText')||(unit[plan.field]||'')!==plan.before)throw Error('章节已有修改，请再次点击保存读取最新内容');
        const payload=plan.field==='screenplayText'?{sourceText:unit.sourceText||'',screenplayText:plan.after,expectedScreenplayText:plan.before}:{sourceText:plan.after};
        await api.patch(path,payload);committed=true;
        const check=await api.get(path);
        if(((check.unit||check)[plan.field]||'')!==plan.after)throw Error('保存回读不一致，请到章节中核对');
      }
      else{
        const base='/projects/'+enc(plan.projectId)+'/units',existing=await api.get(base),position=Math.max(-1,...(existing.units||[]).map(u=>Number(u.position)||0))+1;
        const r=await api.post(base,{kind:'chapter',title:plan.title,sourceText:plan.after,position});
        committed=true;record.chapterId=(r.unit||r).id;
        if(!record.chapterId)throw Error('新建章节未返回编号，请到章节列表核对');
        await store.setItem(key,JSON.stringify(journal));
        const path=base+'/'+enc(record.chapterId);let check=await api.get(path);
        if(!(check.unit||check).sourceText&&plan.after){await api.patch(path,{sourceText:plan.after});check=await api.get(path);}
        if(((check.unit||check).sourceText||'')!==plan.after)throw Error('章节已创建，但正文回读不一致，请打开章节核对');
        created.push(check.unit||check);
      }
      record.status='succeeded';await store.setItem(key,JSON.stringify(journal));
      if(created.length){
        const detail={projectId:plan.projectId,chapterId:record.chapterId,units:created};
        const handled=!window.dispatchEvent(new CustomEvent('yingce-chapters-created',{detail,cancelable:true}));
        d.close();d.remove();
        window.dispatchEvent(new CustomEvent('yingce-reveal-created-chapter'));
        if(!handled)location.assign(chapterPath(plan.projectId,record.chapterId));
      }else{
        window.dispatchEvent(new CustomEvent('yingce-agent-editor-saved',{detail:{projectId:plan.projectId,chapterId:record.chapterId,field:plan.field,content:plan.after}}));
        status.textContent='已保存到章节：'+plan.title;const link=el('a','打开章节',status);link.href=chapterPath(plan.projectId,record.chapterId);link.style.marginLeft='12px';save.textContent='已保存';save.disabled=true;close.textContent='完成';
      }
    }catch(e){if(journal){record.status=committed?'needs-review':'failed';record.error=e.message;await store.setItem(key,JSON.stringify(journal)).catch(()=>{});}error(e);plan=null;save.disabled=committed;}
    finally{busy=false;if(!committed)for(const control of controls)control.disabled=false;}
  };
  d.showModal();
  try{const seen=new Set();for(let page=1;page<=100;page++){const data=await api.get('/projects',{params:{page,pageSize:100}}),rows=projectRows(data);let added=0;for(const p of rows)if(!seen.has(p.id)){seen.add(p.id);added++;option(project,p.id,p.name);}if(rows.length<100||!added)break;}status.textContent=seen.size?'':'请先创建一个短剧项目，再保存内容。';const match=/^\/projects\/([^/]+)/.exec(location.pathname);const preferred=match?decodeURIComponent(match[1]):seen.size===1?[...seen][0]:'';if(preferred&&seen.has(preferred)){project.value=preferred;await project.onchange();}}catch(e){error(e);}
}
