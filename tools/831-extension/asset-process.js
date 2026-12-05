(()=>{
  const core=globalThis.AssetProcessCore,$=id=>document.getElementById('assetProcess'+id);
  let data=null,loading=false;
  const counts=[$('CharacterCount'),$('SceneCount')];
  counts.forEach(input=>{input.readOnly=true;});
  function render(){
    const groups=data?[data.characters,data.scenes]:[];
    const messages=groups.map((group,i)=>`${i?'场景':'人物'}：主体 ${group.parents} 个 + 附加造型 ${group.styles} 个 = ${group.entries.length} 项；已生图片 ${group.ready} 项，生成中 ${group.pending} 项，待生图片 ${group.missing} 项。`);
    if(data)messages.push('网页左侧统计主体数；导出另外保留附加造型。已有图与生成中项不重复生成。');
    const verified=!!data&&data.complete&&groups.every((g,i)=>Number(counts[i].value)===g.parents);
    $('Copy').disabled=$('Download').disabled=!verified||loading;
    if(data){$('Status').textContent=messages.join('\n');$('Output').value=core.format(data,$('Style').value,$('Script').value,$('Prompt').checked);}
  }
  document.querySelector('.tabs').addEventListener('click',event=>{
    const button=event.target.closest('button');if(!button)return;
    const active=button.id==='tabAssetProcess';
    document.getElementById('sectionAssetProcess').style.display=active?'block':'none';
    if(active){
      for(const id of ['sectionEpisode','sectionScript','sectionAnalysis','sectionAssetUpload'])document.getElementById(id).style.display='none';
      document.querySelector('.path-card').style.display='none';
    }
  });
  $('Scan').addEventListener('click',async()=>{
    if(loading)return;loading=true;data=null;$('Output').value='';$('Scan').disabled=true;render();
    $('Status').textContent='正在读取主体、附加造型和每项图片状态…';
    try{
      const id=Number(new URLSearchParams(location.search).get('sourceTab'));
      const tabs=await chrome.tabs.query({url:['https://*.831xz.com/*','https://831xz.com/*']});
      const tab=id?await chrome.tabs.get(id):tabs.find(t=>t.active)||tabs[0];
      const target=globalThis.AssetUploadCore.target(tab?.url);
      if(!target)throw new Error('请先在左侧打开目标作品的角色管理或场景管理。');
      const results=await chrome.scripting.executeScript({target:{tabId:tab.id},world:'MAIN',func:core.pageAction,args:[target.projectId]});
      const result=results?.[0]?.result;if(!result?.ok)throw new Error(result?.error||'网页连接失败');
      counts[0].value=String(result.totals.characters);counts[1].value=String(result.totals.scenes);
      data={complete:result.complete,projectId:result.projectId,characters:core.summarize(result.characters),scenes:core.summarize(result.scenes)};
    }catch(e){$('Status').textContent=e.message;}
    finally{loading=false;$('Scan').disabled=false;render();}
  });
  for(const el of [...counts,$('Style'),$('Script'),$('Prompt')])el.addEventListener('input',render);
  $('File').addEventListener('change',async()=>{
    const file=$('File').files[0];if(!file)return;
    try{
      const buffer=await file.arrayBuffer();
      $('Script').value=/\.docx?$/i.test(file.name)?await WordFileReader.extract(buffer):new TextDecoder('utf-8').decode(buffer);
      render();
    }catch(e){$('Status').textContent='剧本读取失败：'+e.message;}
  });
  $('Copy').addEventListener('click',async()=>{
    try{await navigator.clipboard.writeText($('Output').value);$('Status').textContent+='\n已复制，可粘贴到 ChatGPT。';}
    catch{$('Output').focus();$('Output').select();$('Status').textContent+='\n请按 Ctrl+C 复制预览文本。';}
  });
  $('Download').addEventListener('click',()=>{
    const url=URL.createObjectURL(new Blob(['\uFEFF'+$('Output').value],{type:'text/plain;charset=utf-8'}));
    const a=document.createElement('a');a.href=url;a.download=`831_作品${data.projectId}_资产清单.txt`;a.click();setTimeout(()=>URL.revokeObjectURL(url),10000);
  });
})();
