(function(root){
 'use strict';
 function array(v){if(typeof v==='string')v=JSON.parse(v||'[]');if(v==null)return [];if(!Array.isArray(v))throw Error('列表格式变化');return v;}
 function transient(message){return /AccountFlowLimitExceeded|flow control limit|HTTP\s*429|Too Many Requests|创建任务失败.*视频生成任务创建失败|视频生成任务创建失败|(?:素材\s*\d+\s*[:：].*HTTP\s*400)|(?:CreateAsset failed.*HTTP\s*400)/is.test(String(message));}
 function inspect(shot,options={}){
  const videos=array(shot.videoUrls);
  if(videos.some(v=>Number(v.status)===2&&v.videoUrl))return {state:'success',failures:0,video:videos.find(v=>Number(v.status)===2&&v.videoUrl)};
  if(videos.some(v=>Number(v.status)===1))return {state:'pending',failures:0};
  if(videos.some(v=>![2,3].includes(Number(v.status))||Number(v.status)===2&&!v.videoUrl))return {state:'unknown',failures:0};
  const ignored=new Set(options.failureIgnoreIds||[]);
  const failures=videos.filter(v=>Number(v.status)===3&&!ignored.has(String(v.id))&&!transient(v.message||v.failReason||v.errorMsg||'' )).length;
  const failed=videos.find(v=>Number(v.status)===3);
  return {state:failures>=2?'blocked':'ready',failures,reason:failed?.message||failed?.failReason||failed?.errorMsg||''};
 }
 function prepare(shot,config,parseShot,options={}){
  const state=inspect(shot,options);if(state.state!=='ready')return state;
  const a=array(shot.analysisJson),s=a[0]||{};
  const parsed=parseShot(shot),duration=parsed.seconds;
  if(duration==null)return {state:'blocked',reason:'时长待人工核对：'+parsed.reason+'（与时长统计相同），未点击生成'};
  const max=/2-5|2\.5/.test(config.modelName)?30:15;
  if(!(duration>=1&&duration<=max))return {state:'blocked',reason:'最终秒数缺失或超出模型1–'+max+'秒范围'};
  if(a.length!==1)return {state:'blocked',reason:'分镜参考结构异常，请核对'};
  if(array(s.selectedImgs).some(i=>Number(i.status)===1))return {state:'blocked',reason:'参考图片正在生成'};
  const totalDuration=array(s.resource).filter(r=>r.type==='video').reduce((n,r)=>n+Number(r.duration||0),0);
  if(!Number.isFinite(totalDuration))return {state:'blocked',reason:'参考视频时长异常'};
  return {state:'ready',failures:state.failures,reason:state.reason,payload:{senceId:shot.id,chapterId:shot.chapterId,creationId:config.creationId,modelId:config.modelId,supplierId:config.supplierId,ratio:config.ratio,resolution:config.resolution,duration,totalDuration}};
 }
 function nextTime(value,now=Date.now()){const date=new Date(value);if(!Number.isFinite(+date)||+date<=now)throw Error('请选择未来的启动日期和时间');return +date;}
 function reconcile(item,shot,now=Date.now(),confirmed=false){
  const current=inspect(shot);if(current.state!=='ready')return current;
  if(!Array.isArray(item.beforeIds)||!Number.isFinite(item.submittedAt))return {state:'uncertain',reason:'缺少上次提交基线，请人工核对'};
  const newer=array(shot.videoUrls).filter(v=>!item.beforeIds.includes(String(v.id)));
  if(newer.length)return {...current,reason:'已查到上次任务返回失败，可按规则继续'};
  if(now-item.submittedAt<300000)return {state:'uncertain',reason:'距上次提交不足5分钟，继续等待，暂不重复提交'};
  return confirmed?{...current,reason:'已间隔复查两次，均无新增任务，可重新提交'}:{state:'checking',reason:'正在间隔复查831任务记录'};
 }
 function resolveRange(chapters,start,end){
  const normalize=v=>String(v??'').trim().replace(/[–—－]/g,'-').replace(/\s+/g,'');
  function matches(value){const v=normalize(value);if(!v)throw Error('请填写开始与结束章节，例如30或30-1');
   const hits=chapters.map((c,i)=>({c,i,name:normalize(c.name)})).filter(r=>/^\d+$/.test(v)?r.name===v||r.name.startsWith(v+'-'):r.name===v);
   if(!hits.length)throw Error('没有找到章节“'+value+'”，请核对当前作品');return hits;
  }
  const from=matches(start)[0],ends=matches(end),to=ends[ends.length-1];
  if(from.i>to.i)throw Error('开始章节不能在结束章节之后');
  return {from:from.c.id,to:to.c.id,first:from.c.name,last:to.c.name,count:to.i-from.i+1};
 }
 const api={array,transient,inspect,prepare,nextTime,resolveRange,reconcile};root.HuahuaGeneration=api;if(typeof module!=='undefined')module.exports=api;
})(globalThis);
