import {MATERIAL_TYPES,assembleProjectContext,projectSources} from './confirmed-materials.js';
import {composerIcon} from './composer-icons.js';

function decorate(d,kind){
  d.body.closest('dialog')?.classList.add('ysa-materials-dialog',kind);
  d.body.classList.add('ysa-materials-body');
}

export function renderSourceEntry(parent,title,description,text,el){
  const row=el('details',null,parent,'ysa-source-entry');
  const summary=el('summary',null,row);
  const label=el('span',null,summary,'ysa-source-label');
  el('strong',title,label);
  if(description)el('small',description,label);
  if(typeof text==='string')el('pre',text,row);
  else el('p','这条历史回复仅记录了引用标识，未保存引用正文。',row,'ysa-materials-hint');
  return row;
}

function sourceGroups(parent,sources,el){
  const group=(title,items,empty,describe)=>{
    const section=el('section',null,parent,'ysa-source-group');
    el('h4',`${title} · ${items.length}`,section);
    if(!items.length)el('p',empty,section,'ysa-materials-hint');
    for(const item of items){const [name,description]=describe(item);renderSourceEntry(section,name,description,item.text,el);}
  };
  group('已确认资料',sources.materials,'没有从资料库带入资料。',item=>[item.title,[MATERIAL_TYPES[item.type],item.revision&&`第 ${item.revision} 版`].filter(Boolean).join(' · ')]);
  group('手动引用',sources.references,'没有选用章节、文件或历史对话。',item=>[item.label]);
  if(sources.inlineFiles?.length)group('行内引用',sources.inlineFiles,'',item=>[item.token]);
  group('最近回复',sources.draft?[sources.draft]:[],'本轮没有带入最近回复。',item=>[item.label,'未确认工作稿']);
}

export async function openMaterials({store,projectId,dialog,el,button,seed,onSaved,onPreview,materialIds,onSelectionChange,assertActive}){
  assertActive();
  if(!projectId)throw Error('请先打开一个项目');
  let records=await store.list();
  assertActive();
  const d=dialog('项目资料库');
  decorate(d,'ysa-library-dialog');
  let changingSelection=false;

  async function saveMaterial(draft){
    assertActive();
    const saved=await store.save(draft,projectId);
    records=[...records.filter(record=>record.id!==saved.id),saved];
    return saved;
  }

  function showLibrary(saved,mode='linked'){
    d.body.replaceChildren();d.footer?.replaceChildren();
    const own=records.filter(r=>r.projectId===projectId&&!r.archived);
    const enabled=own.filter(r=>r.enabled),paused=own.filter(r=>!r.enabled);
    const linkedIds=materialIds??enabled.map(item=>item.id);
    const linked=enabled.filter(item=>linkedIds.includes(item.id));
    const available=enabled.filter(item=>!linkedIds.includes(item.id));
    const items=mode==='available'?available:mode==='paused'?paused:linked;
    const toolbar=el('div',null,d.body,'ysa-materials-toolbar');
    const heading=el('div',null,toolbar);
    el('h2',mode==='available'?'添加资料库引用':mode==='paused'?'已停用资料':'本对话的资料库引用',heading);
    if(mode==='linked')el('p',`已引用 ${linked.length} 项`,heading,'ysa-materials-hint');
    const add=mode==='linked'?button(toolbar,'新增资料',()=>edit(null),'ysa-primary'):button(toolbar,'返回本对话的引用',()=>showLibrary());
    if(mode==='linked')el('p','展开条目可看正文，点 × 可从本对话移除。其他资料可通过「添加引用」选用。',d.body,'ysa-materials-hint');
    if(saved){const status=el('p',saved,d.body,'ysa-materials-notice');status.setAttribute('role','status');}
    if(!items.length){
      const empty=el('div',null,d.body,'ysa-materials-empty');
      el('strong',mode==='available'?'没有可添加的资料':mode==='paused'?'没有已停用的资料':'本对话还没有资料库引用',empty);
    }
    if(items.length){
      const group=el('section',null,d.body,'ysa-source-group');
      for(const item of items){
        const row=el('div',null,group,'ysa-material-row');
        renderSourceEntry(row,item.title,`${MATERIAL_TYPES[item.type]||'资料'} · 第 ${item.revision} 版`,item.content,el);
        const actions=el('div',null,row,'ysa-material-row-actions');
        const editButton=button(actions,'编辑',()=>edit(item));
        editButton.setAttribute('aria-label',`编辑 ${item.title}`);
        const toggleLabel=mode==='linked'?'从本对话移除':mode==='available'?'引用到本对话':'恢复可引用';
        const toggle=button(actions,mode==='linked'?'':mode==='available'?'引用':'启用',async()=>{
          if(changingSelection)return;
          changingSelection=true;toggle.disabled=true;
          try{
            if(mode==='paused')await saveMaterial({...item,enabled:true});
            else{
              const ids=mode==='linked'?linkedIds.filter(id=>id!==item.id):[...linkedIds,item.id];
              assertActive();await onSelectionChange(ids);materialIds=ids;
            }
            if(row.isConnected)showLibrary(`${toggleLabel}《${item.title}》`,mode);
          }finally{changingSelection=false;toggle.disabled=false;}
        },mode==='linked'?'ysa-material-stop':'');
        toggle.title=toggleLabel;
        toggle.setAttribute('aria-label',`${toggleLabel} ${item.title}`);
        if(mode==='linked')toggle.append(composerIcon('close'));
      }
    }
    if(d.footer){
      d.footer.hidden=mode!=='linked';
      if(mode==='linked'){
        if(paused.length)button(d.footer,'管理停用资料',()=>{if(!changingSelection)showLibrary(null,'paused');});
        if(available.length)button(d.footer,`添加引用 · ${available.length}`,()=>{if(!changingSelection)showLibrary(null,'available');});
        if(onPreview)button(d.footer,'预览下轮引用',()=>{if(!changingSelection){d.close();return onPreview();}});
      }
    }
    add.focus();
  }

  function edit(item){
    if(changingSelection)return;
    d.body.replaceChildren();d.footer?.replaceChildren();
    if(d.footer)d.footer.hidden=false;
    const editor=el('form',null,d.body,'ysa-material-editor');
    el('h2',item?.id?'编辑已确认资料':seed?'确认采用为项目资料':'新增资料',editor);
    const fields=el('div',null,editor,'ysa-material-fields');
    const field=(parent,label,tag)=>{const wrapper=el('label',null,parent);el('span',label,wrapper);return el(tag,null,wrapper);};
    const type=field(fields,'分类','select');
    for(const [value,label] of Object.entries(MATERIAL_TYPES))el('option',label,type).value=value;
    type.value=item?.type||'setting';
    const title=field(fields,'标题','input');title.value=item?.title||'';title.required=true;title.placeholder='例如：主角 Mara 的人物设定';
    const content=field(editor,'确认正文','textarea');content.value=item?.content||'';content.rows=7;content.required=true;
    if(seed&&!item?.id)el('p','保留要作为正式依据的内容，可先删去讨论和备选方案。',editor,'ysa-materials-hint');
    const toggle=el('label',null,editor,'ysa-material-toggle');
    const enabled=el('input',null,toggle);enabled.type='checkbox';enabled.checked=item?.enabled!==false;
    el('span','允许在项目中引用此资料',toggle);
    if(item?.revisions?.length){
      const versions=el('details',null,editor,'ysa-material-versions');
      el('summary',`查看 ${item.revisions.length} 个旧版本`,versions);
      for(const version of [...item.revisions].reverse())renderSourceEntry(versions,version.title,`第 ${version.revision} 版`,version.content,el);
    }
    const feedback=el('p','',editor,'ysa-materials-error');feedback.setAttribute('role','alert');
    const actions=d.footer||editor;
    const cancel=button(actions,'返回资料列表',()=>showLibrary());
    let saving=false;
    const save=button(actions,item?.id?'保存修改':seed?'确认采用':'保存资料',async()=>{
      if(saving||!editor.reportValidity())return;
      saving=true;save.disabled=cancel.disabled=true;feedback.textContent='';
      try{
        const saved=await saveMaterial({...item,type:type.value,title:title.value,content:content.value,enabled:enabled.checked});
        if(!item?.id&&saved.enabled){
          const ids=[...new Set([...(materialIds??records.filter(r=>r.projectId===projectId&&r.enabled&&!r.archived).map(r=>r.id)),saved.id])];
          await onSelectionChange(ids);materialIds=ids;
        }
        showLibrary(`已保存《${saved.title}》`);await onSaved?.();
      }catch(e){feedback.textContent=e.message;}
      finally{saving=false;save.disabled=cancel.disabled=false;}
    },'ysa-primary');
    editor.onsubmit=e=>{e.preventDefault();save.click();};
    title.focus();
  }

  if(seed)edit(seed);else showLibrary();
  return d;
}

export async function openContextPreview({store,projectId,session,prompt,dialog,el,skills=[],inlineFiles=[],cachePrefix=false,assertActive=()=>{}}){
  const request=prompt?.trim();
  const sources=projectSources(await store.list(),projectId,session.references||[],session.messages||[],session.includeWorkingDraft!==false,inlineFiles,{materialIds:session.materialIds,cachePrefix});
  assertActive();
  const d=dialog('下轮引用预览');
  decorate(d,'ysa-context-dialog');
  if(d.footer)d.footer.hidden=true;
  el('p',request?'按当前设置，发送时会带入以下内容。点开条目可查看正文。':'以下是当前会带入的资料。填写要求后即可发送。',d.body,'ysa-materials-hint');
  sourceGroups(d.body,sources,el);
  const skillGroup=el('section',null,d.body,'ysa-source-group');
  el('h4',`已选技能 · ${skills.length}`,skillGroup);
  el('p',skills.length?skills.join('、'):'没有选择技能。',skillGroup,'ysa-materials-hint');
  try{
    const context=assembleProjectContext(sources,request||'（尚未填写本轮要求）');
    const details=el('details',null,d.body,'ysa-source-entry');
    el('summary','查看组装后的请求（技能指令在发送时加载）',details);
    el('pre',context.prompt,details);
  }catch(error){
    const warning=el('p',error.message,d.body,'ysa-materials-error');warning.setAttribute('role','alert');
  }
  return d;
}

export function renderReplySources(parent,provenance,el,skillName){
  const saved=provenance.inputSources;
  const sources=saved||{materials:provenance.confirmedMaterials||[],references:provenance.references||[],draft:provenance.workingDraftId?{label:'最近回复'}:null};
  const skills=provenance.skillIds||[];
  const details=el('details',null,parent,'ysa-reply-sources');
  const count=sources.materials.length+sources.references.length+(sources.inlineFiles?.length||0)+(sources.draft?1:0);
  el('summary',`本轮引用 · ${count} 项${skills.length?` · ${skills.length} 个技能`:''}`,details);
  sourceGroups(details,sources,el);
  if(skills.length){
    const group=el('section',null,details,'ysa-source-group');
    el('h4','已加载技能',group);
    const names=new Map((provenance.inputSkills||[]).map(skill=>[skill.id,skill.title]));
    for(const id of skills){
      const version=provenance.skillVersions?.find(item=>item.skillId===id)?.version;
      const name=names.get(id)||skillName(id)||id;
      const files=(provenance.skillFiles||[]).filter(file=>file.skillId===id).map(file=>file.path);
      renderSourceEntry(group,version?`${name} · ${version}`:name,'技能文件',files.join('\n')||'没有文件明细。',el);
    }
  }
}
