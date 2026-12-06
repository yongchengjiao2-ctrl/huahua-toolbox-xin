(function(root){
  const normalize=value=>String(value||'').normalize('NFKC').replace(/\s+/g,' ').trim();
  function dedupe(values){
    const seen=new Set(),names=[],duplicates=[];
    for(const value of values){const name=normalize(value),key=name.toLowerCase().replace(/\s*([()\/\-])\s*/g,'$1');if(name&&!seen.has(key)){seen.add(key);names.push(name);}else if(name)duplicates.push(name);}
    return {names,duplicates,removed:values.length-names.length};
  }
  function summarize(records){
    const group=dedupe(records.map(row=>row.name));
    return {...group,entries:records,ready:records.filter(row=>row.imageState==='ready').length,pending:records.filter(row=>row.imageState==='pending').length,missing:records.filter(row=>row.imageState==='missing').length,styles:records.filter(row=>row.isStyle).length,parents:records.filter(row=>!row.isStyle).length};
  }
  function format(data,style='',script='',prompt=false){
    const lines=[`作品 ${data.projectId} · 资产清单`];
    if(prompt)lines.push('请根据资产清单、画面风格和剧本，仅为标注【待生图片】的具体素材/造型编写中文出图提示词。标注【已生图片】的直接沿用现有图片，不再生成、不改图、不重复编写出图提示词；【生成中】的等待现有任务，不重复提交。逐项核对状态，不要根据主角色有图就跳过无图的新造型，不要合并甲乙、内外景或不同造型。剧本仅作参考。');
    if(style.trim())lines.push('\n画面风格：\n'+style.trim());
    for(const [label,g] of [['人物',data.characters],['场景',data.scenes]]){
      lines.push(`\n${label}（主体 ${g.parents} 个 + 附加造型 ${g.styles} 个 = ${g.entries.length} 项；已生图片 ${g.ready} 项，生成中 ${g.pending} 项，待生图片 ${g.missing} 项）：`);
      for(const row of g.entries){const state=row.imageState==='ready'?'已生图片，不再重复生成':row.imageState==='pending'?'生成中，不重复提交':'待生图片';lines.push(`- 【${state}】${row.name}${row.isStyle?'（附加造型）':''}`);}
      if(g.duplicates.length)lines.push(`同名 ${g.removed} 项：${g.duplicates.join('、')}；保留逐项图片状态，避免误跳过未出图素材。`);
    }
    lines.push(`\n统计说明：网页素材总数统计主体，附加造型另计。人物 ${data.characters.parents}+${data.characters.styles}=${data.characters.entries.length}；场景 ${data.scenes.parents}+${data.scenes.styles}=${data.scenes.entries.length}。未触发任何生成任务。`);
    if(script.trim())lines.push('\n剧本参考：\n'+script.trim());
    return lines.join('\n');
  }
  // Serialized into the existing authenticated source page; GET requests only.
  async function pageAction(projectId){
    try{
      const current=()=>/^https:\/\/(?:[\w-]+\.)*831xz\.com$/i.test(location.origin)&&location.pathname.match(/^\/video-generation\/(\d+)\//)?.[1]===String(projectId);
      if(!current())throw Error('当前作品已切换，请重新读取。');
      let token=localStorage.getItem('token')||'';try{token=JSON.parse(token);}catch{}
      if(!token){try{token=JSON.parse(localStorage.getItem('user')||'{}').token;}catch{}}
      if(!token||typeof token!=='string')throw Error('请先登录831。');
      const routeType=location.pathname.endsWith('/character-manage')?'character':location.pathname.endsWith('/scene-manage')?'background':null;
      const visibleCounts=typeof document==='undefined'?[]:[...document.querySelectorAll('span')].filter(n=>n.textContent.trim()==='素材总数').map(n=>n.parentElement?.querySelector('b')?.textContent.trim()).filter(n=>/^\d+$/.test(n||'')).map(Number);
      const visibleTotal=visibleCounts.length===1?visibleCounts[0]:null;
      function imageState(row){
        const deleted=value=>value===true||value===1||value==='1';
        const url=value=>typeof value==='string'&&value.trim()!==''&&!/^(null|undefined)$/i.test(value.trim());
        let images=row.imgs??row.images??[];if(typeof images==='string'){try{images=JSON.parse(images||'[]');}catch{throw Error('图片记录格式异常，请刷新后重试，避免重复生成');}}
        if(!Array.isArray(images))throw Error('图片记录格式异常');
        const pending=images.some(img=>img&&!deleted(img.deletedFlag)&&(['0','1'].includes(String(img.status))||['QUEUED','RUNNING','PENDING'].includes(String(img.executionState).toUpperCase())));
        const ready=images.some(img=>{
          if(!img||deleted(img.deletedFlag)||!url(img.url||img.thumbnail))return false;
          const status=img.status==null?'':String(img.status),state=String(img.executionState||'').toUpperCase();
          if(['0','1','3','-1'].includes(status)||['QUEUED','RUNNING','PENDING','FAILED','FAILURE','ERROR','CANCELED','CANCELLED'].includes(state))return false;
          return status==='2'||['SUCCESS','SUCCEEDED','COMPLETED','FINISHED'].includes(state)||(!status&&!state);
        });
        return url(row.selectedImg)||ready?'ready':pending?'pending':'missing';
      }
      async function collect(type){
        const parents=[],parentIds=new Set();let total=Infinity,expectedTotal=null;
        for(let page=1;parents.length<total&&page<=1000;page++){
          if(!current())throw Error('当前作品已切换，请重新读取。');
          const controller=new AbortController(),timer=setTimeout(()=>controller.abort(),30000);let body;
          try{
            const response=await fetch(`/api/chapterMaterial/queryByCreationId?creationId=${encodeURIComponent(projectId)}&type=${type}&pageNum=${page}&pageSize=1000&name=&generateStatus=`,{credentials:'include',cache:'no-store',signal:controller.signal,headers:{Authorization:'Bearer '+token}});
            if(!response.ok)throw Error('读取失败 HTTP '+response.status);body=await response.json();
          }finally{clearTimeout(timer);}
          if(!current())throw Error('当前作品已切换，请重新读取。');
          if(body.code!==0||body.ok===false)throw Error(body.msg||'读取资产失败');
          const part=body.data?.list;total=Number(body.data?.total);
          if(!Array.isArray(part)||!Number.isInteger(total)||total<0)throw Error('主体列表格式异常，无法确认完整性');
          if(expectedTotal!==null&&expectedTotal!==total)throw Error('读取期间素材数量变化，请重新读取');expectedTotal=total;
          let added=0;
          for(const row of part){if(!row||row.id==null)throw Error('素材编号缺失');if(parentIds.has(String(row.id)))continue;parentIds.add(String(row.id));parents.push(row);added++;}
          if(parents.length<total&&!added)throw Error('分页数据不完整，请重试');
        }
        if(parents.length!==total)throw Error('主体数量与网站接口总数不符，请重新读取');
        if(type===routeType&&visibleTotal!==null&&total!==visibleTotal)throw Error(`页面显示 ${visibleTotal} 个主体，接口返回 ${total} 个，请先刷新网页后重新读取`);
        const entries=[],seen=new Set();
        function add(row,isStyle=false,parentId=null){
          if(!row||row.id==null||(row.creationId!=null&&String(row.creationId)!==String(projectId))||(row.type&&row.type!==type))throw Error('素材归属或编号异常');
          if(row.deletedFlag===true||row.deletedFlag===1)throw Error('网站主体列表包含已删除素材，无法确认统计口径');
          if(seen.has(String(row.id)))throw Error('素材/造型编号重复，请刷新重试');seen.add(String(row.id));
          const name=row.characterName||row.name;if(typeof name!=='string'||!name.trim())throw Error('素材缺少名称');
          entries.push({id:String(row.id),name:name.trim(),isStyle,parentId,imageState:imageState(row)});
          if(row.styles!=null&&!Array.isArray(row.styles))throw Error('造型列表格式异常');
          for(const child of row.styles||[])add(child,true,String(row.id));
        }
        for(const row of parents)add(row);
        return {entries,total,styles:entries.length-total,visibleTotal:type===routeType?visibleTotal:null};
      }
      const characters=await collect('character'),scenes=await collect('background');
      return {ok:true,complete:true,projectId:String(projectId),characters:characters.entries,scenes:scenes.entries,totals:{characters:characters.total,scenes:scenes.total},styles:{characters:characters.styles,scenes:scenes.styles},visibleTotals:{characters:characters.visibleTotal,scenes:scenes.visibleTotal}};
    }catch(e){return {ok:false,error:e.message};}
  }
  const api={dedupe,summarize,format,pageAction};root.AssetProcessCore=api;if(typeof module!=='undefined')module.exports=api;
})(globalThis);
