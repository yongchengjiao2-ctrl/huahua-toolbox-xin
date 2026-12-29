import fs from 'node:fs';import {SITES,S,login,api} from './lib.mjs';
const hh=SITES.hh,up=SITES.up;
const ha=await login(hh,'zhanzhang','x','Zz-pass-2026'),ua=await login(up,'up_admin');
// ---- 两边：普通用户数据
for(const site of [up,hh]){
 const a=await login(site);const adm=site===up?ua:ha;const out={};

 const o=JSON.parse(fs.readFileSync(`${S}/par/seed-${site.name}.json`));const R=o.res.R.map(id=>({id})),V={id:o.res.V},A={id:o.res.A};
 const now='2026-12-20T08:00:00.000Z';const rk=r=>'resource:'+r.id,ru=r=>`/api/resources/${r.id}/file`;
 const asset=async(id,kind,title,data,category,tags=[])=>api(site,a,'PUT','/assets/'+id,{asset:{id,kind,title,coverUrl:'',tags,category,createdAt:now,updatedAt:now,data}}).catch(e=>console.log(e.message));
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
}
