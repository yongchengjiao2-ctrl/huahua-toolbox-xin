import fs from 'node:fs';import {SITES,S,login,api} from './lib.mjs';
const hh=SITES.hh,up=SITES.up;
const ha=await login(hh,'zhanzhang','x','Zz-pass-2026'),ua=await login(up,'up_admin');
// ---- 上游：功能开关、渠道与模型（同一演练网关、同一批模型）
const f=(await api(up,ua,'GET','/admin/settings/features')).features;const want={...f};
for(const k of ['teamsEnabled','imageWorkbenchEnabled','videoWorkbenchEnabled','ecommerceEnabled','ecommerceVideoEnabled'])want[k]=true;
const upd=async(site,auth,v)=>{const keep={};for(const k of Object.keys(v))if(typeof v[k]==='boolean'||k==='homeHallMode')keep[k]=v[k];return api(site,auth,'PATCH','/admin/settings/features',keep)};
const sys=(await api(hh,ha,'GET','/channels/system')).channels[0];
let ch=(await api(up,ua,'GET','/admin/channels')).channels?.[0];
if(!ch){ch=(await api(up,ua,'POST','/admin/channels',{name:sys.name,baseUrl:'http://127.0.0.1:18790/api/v1/yingce/official-gateway/v1',apiKey:'rehearsal',apiFormat:'openai',enabled:true})).channel;
 for(const m of sys.modelCosts){try{await api(up,ua,'POST',`/admin/channels/${ch.id}/models`,{protocolSelectionExplicit:false,modelKey:m.model,providerModelKey:m.model,displayName:m.displayName,tags:m.tags,description:m.description,capability:m.capability,protocol:m.protocol,enabled:true,priceConfigured:true,capabilityConfig:m.capabilityConfig,billingMode:m.billingMode,unitPriceMicrocredits:m.unitPriceMicrocredits,inputTokenPriceMicrocredits:m.inputTokenPriceMicrocredits,outputTokenPriceMicrocredits:m.outputTokenPriceMicrocredits})}catch(e){console.log('model',m.model,e.message.slice(0,200))}}}
await upd(up,ua,want).catch(e=>console.log(e.message));
// ---- 两边：普通用户数据
for(const site of [up,hh]){
 const a=await login(site);const adm=site===up?ua:ha;const out={};
 const upl=async(file,kind,mime)=>{const fd=new FormData();fd.append('file',new File([fs.readFileSync(`${S}/media/${file}`)],file,{type:mime}));fd.append('kind',kind);return (await api(site,a,'POST','/resources',fd)).resource};
 const R=[];for(const i of [1,2,3])R.push(await upl(`i${i}.png`,'image','image/png'));const V=await upl('v.mp4','video','video/mp4'),A=await upl('a.mp3','audio','audio/mpeg');
 const now='2026-12-20T08:00:00.000Z';const rk=r=>'resource:'+r.id,ru=r=>`/api/resources/${r.id}/file`;
 const asset=async(id,kind,title,data,category,tags=[])=>api(site,a,'PUT','/assets/'+id,{asset:{id,kind,title,coverUrl:'',tags,category,createdAt:now,updatedAt:now,data}}).catch(e=>console.log(e.message));
 await asset('as-t1','text','雨夜古宅开场',{content:'雨夜古宅，第三声钟响。'},'other',['文案']);
 for(const [i,r] of R.entries())await asset('as-i'+(i+1),'image',['城门清晨','少女背影','古宅内景'][i],{dataUrl:ru(r),storageKey:rk(r),width:1280,height:720,bytes:r.bytes||1000,mimeType:'image/png'},['scene','character','scene'][i],['样图']);
 await asset('as-v1','video','城门推镜',{url:ru(V),storageKey:rk(V),width:1280,height:720,durationMs:4000,hasAudio:true,bytes:V.bytes||1000,mimeType:'video/mp4'},'other');
 await asset('as-a1','audio','旁白试音',{url:ru(A),storageKey:rk(A),durationMs:6000,bytes:A.bytes||1000,mimeType:'audio/mpeg'},'other');
 await api(site,a,'POST','/asset-folders',{name:'第一集素材'}).catch(e=>console.log(e.message));
 const N=(id,type,title,x,y,width,height,metadata={})=>({id,type,title,createdAt:now,updatedAt:now,position:{x,y},width,height,metadata});
 const row=(n,p)=>({id:'row'+n,shotNumber:n,durationSeconds:4,plotDescription:p,dialogue:'',characters:[],narrativeIntent:'',viewerPOV:'',performanceBlocking:'',shotSize:'中景',emotion:'',lightingAndAtmosphere:'',audioEffects:'',camera:'推',motion:'',timeBeats:'',imageGenerationPrompt:p,videoMotionPrompt:p,mustHave:[],optionalDetails:[],continuityOut:'',negativePrompt:'',assetBindings:[]});
 const nodes=[N('n-text','text','文本',0,0,340,240,{content:'雨夜古宅，第三声钟响。',status:'success',fontSize:14}),
  N('n-img','image','城门清晨',440,0,480,270,{assetId:'as-i1',content:ru(R[0]),storageKey:rk(R[0]),status:'success',mimeType:'image/png',naturalWidth:1280,naturalHeight:720,prompt:'清晨的城门'}),
  N('n-imgempty','image','图片',440,340,480,270,{content:'',status:'idle'}),
  N('n-video','video','城门推镜',1000,0,480,270,{assetId:'as-v1',content:ru(V),storageKey:rk(V),status:'success',mimeType:'video/mp4',durationMs:4000,naturalWidth:1280,naturalHeight:720}),
  N('n-audio','audio','音频',0,300,340,120,{assetId:'as-a1',content:ru(A),storageKey:rk(A),status:'success',mimeType:'audio/mpeg',durationMs:6000}),
  N('n-draw','drawing','绘图',0,480,340,240,{status:'success',drawingId:'n-draw-document'}),
  N('n-script','script','分镜脚本',0,780,920,360,{status:'idle',workflowKind:'script',storyboard:{rows:[row(1,'清晨的城门缓缓打开'),row(2,'少女背着行囊走出城门')],visibleColumns:['shotNumber','durationSeconds','videoMotionPrompt','dialogue','assets'],referenceNodeIds:[]}}),
  N('n-frame','frame','第一幕',1000,340,480,300,{frame:{color:'blue'}}),
  N('n-conv','media-conversion','转换',1000,700,480,460,{}),
  N('n-batch','batch-table','批量创作表',1540,0,1280,560,{}),N('n-config','config','生成配置',1540,640,480,390,{})];
 const ops=(id,title,ns,cs=[])=>api(site,a,'PATCH',`/canvas-projects/${id}/operations`,{mutationId:'seed-'+id,operations:[{type:'create_canvas',id,patch:{title}},...ns.map(node=>({type:'create_node',node})),...cs.map(connection=>({type:'create_connection',connection}))]}).catch(e=>console.log(e.message));
 await ops('cv-main','对照画布 A',nodes,[{id:'c1',fromNodeId:'n-text',toNodeId:'n-img'},{id:'c2',fromNodeId:'n-img',toNodeId:'n-video'}]);
 await ops('cv-b','对照画布 B',[nodes[0]]);
 const d=await api(site,a,'POST','/dramas',{name:'古宅钟声',chapters:[{title:'第一集',text:'镜号,时长,画面,台词\n1,4,清晨的城门缓缓打开,\n2,4,少女背着行囊走出城门,\n3,4,她回头望向城楼,'}],settings:{passthrough:true,videoContinuity:'tail_frame'},budgetMicrocredits:0,start:false,sourceFormat:'storyboard',episodeMode:'chapter'}).catch(e=>console.log(e.message));
 if(d){out.drama=d.project.id;await api(site,a,'POST',`/dramas/${out.drama}/start`).catch(e=>console.log(e.message));for(let i=0;i<40;i++){const x=await api(site,a,'GET','/dramas/'+out.drama);const e=x.episodes?.[0];if(e){out.ep=e.id;if(e.stage==='review')break}await new Promise(r=>setTimeout(r,1000))}}
 const an=await api(site,adm,'POST','/admin/announcements',{title:'对照公告',content:'这是两边相同的公告。',level:'info'}).catch(e=>console.log('ann',e.message.slice(0,200)));
 out.res={R:R.map(r=>r.id),V:V.id,A:A.id};fs.writeFileSync(`${S}/par/seed-${site.name}.json`,JSON.stringify(out));console.log(site.name,JSON.stringify(out));
}
// 团队：上游在画布里建，花花在工具箱建
const a=await login(up);const T=await api(up,a,'POST','/teams',{name:'星河工作室'}).catch(e=>console.log(e.message));console.log(JSON.stringify(T||{}).slice(0,200));
const h=await login(hh);const r=await fetch(hh.base+'/api/v1/teams/create',{method:'POST',headers:{'content-type':'application/json',authorization:'Bearer '+h.token},body:JSON.stringify({name:'星河工作室',description:'对照'})});console.log(r.status,(await r.text()).slice(0,200));
