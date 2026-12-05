/* Shared, dependency-free matching and page API. pageAction is injected in the 831 tab. */
(function (root) {
  const types = { 'scene-manage': 'background', 'character-manage': 'character', 'props-manage': 'prop', 'creature-manage': 'creature' };
  function target(value) {
    try {
      const u = new URL(value), m = u.pathname.match(/^\/video-generation\/(\d+)\/(scene-manage|character-manage|props-manage|creature-manage)\/?$/);
      return u.protocol === 'https:' && /^(www\.|w1\.)?831xz\.com$/i.test(u.hostname) && m ? { url: u.origin + u.pathname.replace(/\/$/, ''), projectId: m[1], type: types[m[2]] } : null;
    } catch (_) { return null; }
  }
  function normalize(name) {
    return String(name || '').normalize('NFKC').toLowerCase().replace(/\.(png|jpe?g|webp|gif|bmp|avif)$/i, '')
      .replace(/[\s_\-—·.,，。:：;；【】\[\]（）()]+/g, '');
  }
  function nameVariants(file) {
    const raw=String(file.name||'').replace(/\.(png|jpe?g|webp|gif|bmp|avif)$/i,'');
    const cleaned=raw.replace(/^(?:道具|角色|场景|生物)(?:管理)?[_\- ]+/,'').replace(/(?:[_\- ]+(?:原图|高清|下载|副本|\d+)|[（(]\d+[）)])+$/g,'');
    const values=[raw,cleaned];
    if(/^(?:image|img|素材|图片|原图|\d+)(?:[_\- ]*\d+)?$/i.test(raw)) {
      const parts=String(file.webkitRelativePath||'').split('/');if(parts.length>2)values.push(parts[parts.length-2]);
    }
    return [...new Set(values.filter(Boolean))];
  }
  function selectFiles(files,type) {
    const categories={prop:'道具管理',character:'角色管理',background:'场景管理',creature:'生物管理'};
    const known=Object.values(categories),label=categories[type];
    if(!label)return files;
    const classified=files.some(f=>String(f.webkitRelativePath||'').split('/').some(p=>known.includes(p)));
    return classified?files.filter(f=>{const parts=String(f.webkitRelativePath||'').split('/');return parts.includes(label)||!parts.some(p=>known.includes(p));}):files;
  }
  function score(a, b) {
    a = normalize(a); b = normalize(b);
    if (!a || !b) return 0;
    if (a === b) return 1;
    let prev = Array.from({length: b.length + 1}, (_, i) => i);
    for (let i = 1; i <= a.length; i++) {
      const next = [i];
      for (let j = 1; j <= b.length; j++) next[j] = Math.min(next[j-1]+1, prev[j]+1, prev[j-1]+(a[i-1] === b[j-1] ? 0 : 1));
      prev = next;
    }
    return 1 - prev[b.length] / Math.max(a.length, b.length);
  }
  function plan(cards, files) {
    const rows = cards.map(card => {
      const candidates = files.map((file, index) => ({index, score: Math.max(...nameVariants(file).map(name=>score(card.name,name)))}))
        .filter(x => x.score >= .45).sort((a,b) => b.score-a.score || a.index-b.index);
      const best = candidates[0];
      // User-selected policy: >=70%, highest score wins; ties keep file order.
      const selected = best && best.score >= .7 ? best.index : -1;
      return {card, candidates: candidates.slice(0, 5), fileIndex: selected, reason: selected >= 0 ? `自动选择（相似度 ${Math.round(best.score*100)}%）` : best ? '相似度不足70%，可手动选择' : '未匹配'};
    });
    return rows;
  }
  async function pageAction(request) {
    try {
      const {operation, target, payload = {}} = request;
      if (location.origin + location.pathname.replace(/\/$/, '') !== target.url) throw new Error('网页地址已改变，请返回目标页面并重新扫描。');
      let token = localStorage.getItem('token') || '';
      if (token.startsWith('"')) { try { token = JSON.parse(token); } catch (_) {} }
      if (!token) {try {token=JSON.parse(localStorage.getItem('user')||'{}').token||'';}catch(_){}}
      if (!token) throw new Error('请先登录 831。');
      const api = async (path, body, form = false) => {
        if (location.origin + location.pathname.replace(/\/$/, '') !== target.url) throw new Error('页面已切换，已停止上传。');
        const controller = new AbortController(), timer = setTimeout(() => controller.abort(), 90000);
        try {
          const response = await fetch('/api' + path, {method: body ? 'POST' : 'GET', credentials:'include', cache:'no-store', signal:controller.signal,
            headers:{Authorization:'Bearer '+token, ...(body && !form ? {'Content-Type':'application/json'} : {})}, body: body ? (form ? body : JSON.stringify(body)) : undefined});
          if (!response.ok) throw new Error('HTTP '+response.status);
          const data = await response.json();
          if (data.code !== 0 || data.ok === false) throw new Error(data.msg || '网站拒绝了请求');
          return data.data;
        } finally { clearTimeout(timer); }
      };
      const images = row => { const raw=row.imgs ?? row.images ?? []; const a=typeof raw==='string'?JSON.parse(raw||'[]'):raw; if(!Array.isArray(a))throw new Error('网站图片数据格式异常');return a; };
      const owned = row => {
        if(!row || (row.creationId!=null && String(row.creationId)!==target.projectId) || (row.type && row.type!==target.type))throw new Error('资产所属项目或分类不一致');
        return row;
      };
      const list = data => {if(Array.isArray(data))return data;if(Array.isArray(data?.list))return data.list;throw new Error('网站资产列表格式已变化');};
      const detail = async id => list(await api('/chapterMaterial/getDetail?id='+encodeURIComponent(id))).map(owned);
      const current = async () => {
        if (!['prop','creature'].includes(target.type)) return (await detail(payload.groupId)).find(r=>String(r.id)===String(payload.id));
        const data=await api('/chapterMaterial/queryByType?creationId='+encodeURIComponent(target.projectId)+'&type='+target.type+'&pageNum=1&pageSize=1000&name='+encodeURIComponent(payload.name));
        if(Number(data?.total)>1000)throw new Error('同名资产过多，请缩小范围后重试');
        return list(data).map(owned).find(r=>String(r.id)===String(payload.id));
      };
      const check = row => {owned(row);if(row.name!==payload.name)throw new Error('资产名称已变化，请重新扫描。');return row;};
      const busy = row => Number(row.status)===1 || Number(row.loadingCount)>0 || images(row).some(i=>Number(i.status)===1 || Number(i.status)===0);
      if (operation === 'scan') {
        const groups=[],seenGroups=new Set();let total=Infinity;
        for(let page=1;groups.length<total&&page<=1000;page++) {
          const data=await api('/chapterMaterial/queryByType?creationId='+encodeURIComponent(target.projectId)+'&type='+encodeURIComponent(target.type)+'&pageNum='+page+'&pageSize=1000');
          const part=list(data);total=Array.isArray(data)?part.length:Number(data.total);
          if(!Number.isFinite(total))throw new Error('资产总数缺失，无法确认列表完整');
          let added=0;for(const item of part){owned(item);if(item.id==null)throw new Error('资产编号缺失');if(!seenGroups.has(String(item.id))){seenGroups.add(String(item.id));groups.push(item);added++;}}
          if(groups.length<total&&!added)throw new Error('资产分页没有返回完整数据，请重新扫描');
        }
        if(groups.length<total)throw new Error('资产列表不完整');
        const results = new Array(groups.length); let next = 0;
        await Promise.all(Array.from({length:Math.min(4, groups.length)}, async () => {
          while (next < groups.length) { const index = next++; const group = groups[index];
            const rows=['prop','creature'].includes(target.type)?[group]:await detail(group.id);
            results[index] = rows.map(row => ({id:row.id,groupId:group.id,groupName:group.name,name:row.name,
              hasImage:!!row.selectedImg||images(row).some(i=>i.url),busy:busy(row)}));
          }
        }));
        const seen=new Set();return {ok:true,cards:results.flat().filter(r=>!seen.has(String(r.id))&&seen.add(String(r.id)))};
      }
      const row = check(await current());
      const old = images(row), marker = 'huahua-upload-'+payload.hash;
      if (old.some(i=>i.id===marker)) return {ok:true, state:'already', url:old.find(i=>i.id===marker).url};
      if (busy(row)) throw new Error('该资产正在生成图片，请稍后重试');
      if (payload.skipExisting && (row.selectedImg || old.some(i=>i.url))) return {ok:true,state:'skipped'};
      if (operation === 'upload') {
        if (!/^[a-f0-9]{64}$/.test(payload.hash)) throw new Error('图片校验值无效');
        const bytes = Uint8Array.from(atob(payload.base64), c=>c.charCodeAt(0));
        if (!bytes.length || bytes.length > 10*1024*1024) throw new Error('图片大小必须在 0～10MB 之间');
        const digest = Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',bytes)),b=>b.toString(16).padStart(2,'0')).join('');
        if (digest!==payload.hash) throw new Error('图片传输校验失败');
        const form = new FormData(); form.append('file',new Blob([bytes],{type:payload.mime}),payload.filename);

        const result = await api('/support/file/upload',form,true);
        const url=result?.fileUrl || result?.url;
        if (!url || !/^https:\/\//.test(url)) throw new Error('网站未返回有效图片地址');
        return {ok:true,state:'uploaded',url};
      }
      if (operation === 'commit') {
        if (!/^https:\/\//.test(payload.url || '') || !/^[a-f0-9]{64}$/.test(payload.hash)) throw new Error('上传结果无效');
        const added={id:marker,url:payload.url,thumbnail:payload.url,status:2,type:'image',createTime:new Date().toISOString().slice(0,19).replace('T',' ')};
        await api('/chapterMaterial/saveOrUpdate',{id:row.id,imgs:JSON.stringify([...old,added]),selectedImg:payload.url});
        const saved=check(await current());
        if (!images(saved).some(i=>i.url===payload.url) || saved.selectedImg!==payload.url) throw new Error('保存后回读未确认成功，请重试核验');
        return {ok:true,state:'success',url:payload.url};
      }
      throw new Error('未知上传操作');
    } catch (e) { return {ok:false,error:e.name==='AbortError'?'网站请求超时，请重试核验':e.message}; }
  }
  const api = {target, normalize, score, plan, nameVariants, selectFiles, pageAction};
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
  else root.AssetUploadCore = api;
})(globalThis);
