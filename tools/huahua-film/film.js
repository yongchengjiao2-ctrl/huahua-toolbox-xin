"use strict";
const $=id=>document.getElementById(id),pending=new Map();
let source="",sources=[],categories=[],mode="home",page=1,pages=1,query="",category="",generation=0,selected=null,selectedSource="",line=0;
const esc=s=>String(s??"").replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const imageUrl=s=>/^https?:\/\//i.test(String(s||""))?"https://posters.huahua.local/poster?url="+encodeURIComponent(s):"";
function request(type,data={},progress){return new Promise((resolve,reject)=>{const requestId=crypto.randomUUID(),p={resolve,reject,progress};p.reset=()=>{clearTimeout(p.timeout);p.timeout=setTimeout(()=>{pending.delete(requestId);reject(new Error("连接超时，请稍后重试。"));},65000);};p.reset();pending.set(requestId,p);chrome.webview.postMessage({type,requestId,source,...data});});}
chrome.webview.addEventListener("message",e=>{const m=e.data;if(m.type==="historyError"){notice(m.error);return;}if(m.type==="playerClosed"){if($("detail").open)$("detail").close();if(mode==="history")show("history");return;}if(m.type==="catalog"){sources=m.sources;$("source").replaceChildren(...sources.map(s=>new Option(s.Name.replace(/^\[[^\]]+\]\s*/,""),s.Url)));source=sources.some(s=>s.Url===source)?source:sources[0]?.Url||"";$("source").value=source;$("sourceStatus").textContent=m.status;$("manage").hidden=!m.admin;loadCategories();show("home");return;}const p=pending.get(m.requestId);if(!p)return;if(m.type==="searchProgress"){p.reset();p.progress?.(m);return;}clearTimeout(p.timeout);pending.delete(m.requestId);m.error?p.reject(new Error(m.error)):p.resolve(m.data);});
function notice(text){$("notice").textContent=text;$("notice").hidden=!text;}
function skeleton(node,count=6){node.innerHTML=Array.from({length:count},()=>'<div class="film-card skeleton"><div class="poster"></div><h3></h3></div>').join("");}
function empty(node,text,retry){node.innerHTML='<div class="empty">'+esc(text)+(retry?'<button>重试</button>':'')+'</div>';if(retry)node.querySelector("button").onclick=retry;}
function cards(node,items,origin=source,onSelect=null){node.replaceChildren();if(!items.length){empty(node,"暂时没有找到影片，可以换个名称或切换片源试试。");return;}for(const f of items){const b=document.createElement("button");b.className="film-card";b.title=f.Name;b.innerHTML=`<div class="poster"><img loading="lazy" referrerpolicy="no-referrer" src="${esc(imageUrl(f.Poster))}" alt="${esc(f.Name)}"><span class="remark">${esc(f.Remark||f.Category||"精选影片")}</span>${Number(f.Score)>0?`<span class="score">${esc(f.Score)}</span>`:""}<span class="play-hover"><svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true"><path d="M8 5v14l11-7z" fill="currentColor"/></svg></span></div><h3>${esc(f.Name)}</h3><p>${esc([f.Year,f.Area,f.Category].filter(Boolean).join(" · ")||"点击查看详情")}</p>`;b.querySelector("img").onerror=function(){this.style.opacity="0";};b.onclick=()=>onSelect?onSelect(f,b):f.Id?quickPlay(f,origin):search(f.Name);node.append(b);}}
async function loadCategories(){const origin=source;try{const data=await request("categories");if(source!==origin)return;categories=Array.isArray(data)?data:[];renderFilters();}catch{categories=[];}}
function renderFilters(){const node=$("filters");node.replaceChildren();if(["home","hot","history","search"].includes(mode))return;const matches=categories.filter(c=>mode==="电视剧"?/剧/.test(c.type_name)&&!/短剧/.test(c.type_name):mode==="电影"?/片/.test(c.type_name)&&!/综艺|动漫|解说|预告|伦理/.test(c.type_name):mode==="动漫"?/动漫|动画/.test(c.type_name):mode==="综艺"?/综艺/.test(c.type_name):/短剧/.test(c.type_name));for(const c of matches){const b=document.createElement("button");b.textContent=c.type_name;b.classList.toggle("active",String(c.type_id)===category);b.onclick=()=>{category=String(c.type_id);page=1;renderFilters();loadListing();};node.append(b);}}
function defaultCategory(){const names={电影:["电影片","电影"],电视剧:["连续剧","电视剧"],动漫:["动漫片","动漫"],综艺:["综艺片","综艺"],短剧:["短剧"]};const match=categories.find(c=>(names[mode]||[]).includes(c.type_name));return match?String(match.type_id):"";}
async function show(nextMode){mode=nextMode;page=1;category=defaultCategory();const ticket=++generation;notice("");$("home").hidden=mode!=="home";$("listing").hidden=mode==="home";$("breadcrumb").innerHTML='探索 / <b>'+esc({home:"精选首页",hot:"最近热门",history:"观看记录",search:"影片搜索"}[mode]||mode)+'</b>';document.querySelectorAll("#nav button").forEach(b=>b.classList.toggle("active",b.dataset.mode===mode));$("pager").hidden=["hot","history","home"].includes(mode);$("listingTitle").textContent=mode==="search"?'搜索「'+query+'」':({hot:"最近热门",history:"观看记录"}[mode]||mode);renderFilters();window.scrollTo({top:0});if(mode==="home"){skeleton($("hotGrid"));skeleton($("latestGrid"));request("hot",{kind:"movie"}).then(items=>{if(ticket!==generation)return;cards($("hotGrid"),items.slice(0,6));$("heroPosters").replaceChildren(...items.slice(0,3).map(f=>{const img=new Image();img.referrerPolicy="no-referrer";img.src=imageUrl(f.Poster);img.alt=f.Name;img.onerror=()=>img.style.opacity="0";return img;}));}).catch(e=>{if(ticket===generation)empty($("hotGrid"),"热门推荐暂不可用，仍可浏览下方影片。",()=>show("home"));});request("browse",{page:1}).then(data=>{if(ticket===generation)cards($("latestGrid"),data.Items.slice(0,12));}).catch(e=>{if(ticket===generation)empty($("latestGrid"),e.message,()=>show("home"));});return;}if(mode==="hot"){skeleton($("results"),12);try{const items=await request("hot",{kind:"movie"});if(ticket===generation){cards($("results"),items);$("count").textContent="豆瓣近期热门 · 点击查找片源";}}catch(e){if(ticket===generation)empty($("results"),e.message,()=>show("hot"));}return;}if(mode==="history"){
 skeleton($("results"),12);$("count").textContent="仅保存在本机 · 最近 60 部";
 try{const items=await request("history",{entries:history()});if(ticket!==generation)return;
 $("results").replaceChildren();if(!items.length)empty($("results"),"还没有观看记录。选一部喜欢的影片开始吧。");
 for(const entry of items){const holder=document.createElement("div");cards(holder,[entry.film],entry.source,(_,button)=>resumeHistory(entry,button));
 const card=holder.firstElementChild;card.title="继续观看："+entry.film.Name;
 card.querySelector("p").textContent=(entry.episodeName||entry.film.Remark||"继续观看")+(entry.position>0?" · 已看 "+historyClock(entry.position):" · 点击续播");
 $("results").append(...holder.children);}}
 catch(e){if(ticket===generation)empty($("results"),e.message,()=>show("history"));}return;}await loadListing();}
async function loadListing(){if(mode==="search")return searchEverySource();const ticket=++generation;skeleton($("results"),12);$("count").textContent="正在加载…";$("prev").disabled=$("next").disabled=true;try{const origin=source,data=await request("browse",{search:mode==="search"?query:"",category,page});if(ticket!==generation)return;cards($("results"),data.Items,origin);pages=data.Pages;$("count").textContent=`第 ${page} 页 · ${data.Items.length} 部影片`;$("pageNumber").textContent=`${page} / ${pages}`;$("prev").disabled=page<=1;$("next").disabled=page>=pages;}catch(e){if(ticket===generation){empty($("results"),e.message,loadListing);$("count").textContent="暂时无法连接当前片源";}}}
function search(value){query=value.trim();if(!query)return;$("search").value=query;show("search");}
function history(){try{const list=JSON.parse(localStorage.getItem("huahua-film-history")||"[]");return Array.isArray(list)?list.slice(0,60):[];}catch{return [];}}
async function detail(item,origin){selected=null;selectedSource=origin;line=0;const dialog=$("detail");$("detailBody").innerHTML='<div class="empty">正在读取影片详情与播放线路…</div>';if(!dialog.open)dialog.showModal();try{const data=await request("detail",{source:origin,id:item.Id});if(!dialog.open)return;selected=data.Items.find(f=>f.Id===item.Id)||data.Items[0];if(!selected)throw new Error("影片已下架，请返回重新搜索。");renderDetail();}catch(e){empty($("detailBody"),e.message,()=>detail(item,origin));}}
function renderDetail(){const f=selected;$("detailBody").innerHTML=`<div class="detail-top"><img class="detail-poster" referrerpolicy="no-referrer" src="${esc(imageUrl(f.Poster))}" alt="${esc(f.Name)}"><div><div class="eyebrow">HUAHUA CINEMA</div><h1>${esc(f.Name)}</h1><p>${esc([f.Year,f.Area,f.Category,f.Remark].filter(Boolean).join(" · "))}</p><p>主演：${esc(f.Actor||"暂无资料")}</p><div class="description">${esc(f.Description||"暂无剧情介绍")}</div></div></div><div class="episode-head"><h2>选集播放</h2><button id="findAlternatives">在其他线路中查找</button><select id="lineSelect" aria-label="播放线路"></select><span class="muted">${f.Lines.length?"播放失败可切换线路":"暂无可用播放线路"}</span></div><div class="episodes" id="episodes"></div>`;$("detailBody").querySelector("img").onerror=function(){this.style.opacity="0";};for(let n=0;n<f.Lines.length;n++)$("lineSelect").add(new Option("线路 "+(n+1)+" · "+f.Lines[n].Name,n));$("lineSelect").onchange=()=>{line=Number($("lineSelect").value);renderEpisodes();};renderEpisodes();$("findAlternatives").onclick=()=>findAlternatives(f.Name);}
function renderEpisodes(){const node=$("episodes");node.replaceChildren();for(const [index,e] of (selected.Lines[line]?.Episodes||[]).entries()){const b=document.createElement("button");b.textContent=e.Name;b.onclick=async()=>{b.disabled=true;try{await request("play",{source:selectedSource,id:selected.Id,line,episode:index,position:0});node.querySelectorAll("button").forEach(x=>x.classList.remove("playing"));b.classList.add("playing");const compact={...selected,Lines:[],Remark:e.Name};try{localStorage.setItem("huahua-film-history",JSON.stringify([{film:compact,source:selectedSource,line,episode:index,lineName:selected.Lines[line].Name,episodeName:e.Name,position:0},...history().filter(x=>x.film.Id!==compact.Id||x.source!==selectedSource)].slice(0,60)));}catch{}}catch(error){notice(error.message);}finally{b.disabled=false;}};node.append(b);}}
$("nav").onclick=e=>{const b=e.target.closest("button[data-mode]");if(b)show(b.dataset.mode);};$("searchForm").onsubmit=e=>{e.preventDefault();search($("search").value);};$("heroAction").onclick=$("allHot").onclick=()=>show("hot");$("source").onchange=async()=>{source=$("source").value;await loadCategories();show(mode);};$("sync").onclick=async()=>{try{await request("sync");}catch(e){notice(e.message);}};$("manage").onclick=()=>chrome.webview.postMessage({type:"manage"});$("prev").onclick=()=>{page--;loadListing();};$("next").onclick=()=>{page++;loadListing();};$("closeDetail").onclick=()=>$("detail").close();$("detail").onclick=e=>{if(e.target===$("detail"))$("detail").close();};request("ready").catch(e=>notice(e.message));

async function searchEverySource(){
 const ticket=++generation,node=$("results");node.replaceChildren();$("count").textContent="正在搜索全部 "+sources.length+" 个片源…";$("prev").disabled=$("next").disabled=true;let count=0,failed=0;pages=1;
 try{await request("searchAll",{search:query,page},m=>{
  if(ticket!==generation)return;const g=m.data;pages=Math.max(pages,g.Pages||1);if(g.Error)failed++;
  if(g.Items.length){const heading=document.createElement("h2");heading.className="source-heading";heading.textContent=g.Name;node.append(heading);const holder=document.createElement("div");cards(holder,g.Items,g.Url);node.append(...holder.children);count+=g.Items.length;}
  $("count").textContent=`已搜索 ${m.completed}/${m.total} 个片源 · ${count} 个结果${failed?` · ${failed} 个暂不可用`:""}`;
 });if(ticket!==generation)return;
 if(!count)empty(node,failed===sources.length?"片源暂时无法连接，请稍后重试。":"全部片源暂未找到结果，请尝试更短的名称。",()=>loadListing());
 $("pageNumber").textContent=`${page} / ${pages}`;$("prev").disabled=page<=1;$("next").disabled=page>=pages;
 }catch(e){if(ticket===generation){if(!count)empty(node,e.message,()=>loadListing());else notice("部分结果已显示；"+e.message);}}
}
function findAlternatives(title){$("detail").close();search(title);}

$("openSource").onclick=()=>request("openSource").catch(e=>notice(e.message));
$("copySource").onclick=()=>request("copySource").then(()=>notice("接口地址已复制，可粘贴到兼容播放器。")).catch(e=>notice(e.message));
async function checkWex(){
 if($("refreshWex").disabled)return;
 $("refreshWex").disabled=true;$("subscriptionStatus").textContent="正在读取王二小订阅并检查兼容性…";
 try{const result=await request("wex");sources=result.sources;$("source").replaceChildren(...sources.map(s=>new Option(s.Name,s.Url)));$("source").value=source;
 $("subscriptionStatus").textContent=`检查完成：${result.playable} 个可直接播放接口，${result.plugins} 个 TVBox 插件。`+(result.playable?"兼容接口已加入本次全源搜索。":"此订阅当前需在影视仓等兼容播放器中使用。");
 }catch(e){$("subscriptionStatus").textContent="暂时无法检查订阅："+e.message+" 地址已内置，可复制到影视仓。";}
 finally{$("refreshWex").disabled=false;}
}
$("wexSubscription").onclick=()=>{$("subscriptionDialog").showModal();checkWex();};
$("refreshWex").onclick=checkWex;
$("copyWex").onclick=()=>request("copyWex").then(()=>{$("copyWex").textContent="已复制订阅地址";}).catch(e=>{$("subscriptionStatus").textContent=e.message;});
$("closeSubscription").onclick=()=>$("subscriptionDialog").close();
$("subscriptionDialog").onclick=e=>{if(e.target===$("subscriptionDialog"))$("subscriptionDialog").close();};

function historyClock(ms){const seconds=Math.floor(Math.max(0,Number(ms)||0)/1000);return [Math.floor(seconds/3600),Math.floor(seconds/60)%60,seconds%60].map(x=>String(x).padStart(2,"0")).join(":");}
function historyDestination(film,entry){
 const lines=film.Lines||[];let lineIndex=entry.lineName?lines.findIndex(x=>x.Name===entry.lineName):-1;
 if(lineIndex<0 && Number.isInteger(entry.line)&&entry.line>=0&&entry.line<lines.length)lineIndex=entry.line;
 const name=entry.episodeName||entry.film?.Remark;
 if(lineIndex<0)lineIndex=lines.findIndex(x=>(x.Episodes||[]).some(e=>e.Name===name));
 if(lineIndex<0)throw new Error("原观看线路已变化，请打开详情重新选集。");
 const episodes=lines[lineIndex].Episodes||[];let episodeIndex=episodes.findIndex(x=>x.Name===name);
 if(episodeIndex<0 && !name && Number.isInteger(entry.episode)&&entry.episode>=0&&entry.episode<episodes.length)episodeIndex=entry.episode;
 if(episodeIndex<0)throw new Error("上次观看的集数已不在该线路，请打开详情重新选集。");
 return {line:lineIndex,episode:episodeIndex,position:Math.max(0,Number(entry.position)||0)};
}
async function resumeHistory(entry,button){
 if(button.disabled)return;button.disabled=true;notice("正在恢复上次观看…");
 try{const data=await request("detail",{source:entry.source,id:entry.film.Id});const film=data.Items.find(x=>x.Id===entry.film.Id);
 if(!film)throw new Error("影片已下架，请重新搜索。");
 const destination=historyDestination(film,entry);await request("play",{source:entry.source,id:film.Id,...destination});notice("");}
 catch(e){await quickPlay(entry.film,entry.source,{fresh:true});}
 finally{button.disabled=false;}
}

// 点影片直接播放：不再弹详情窗。等待时显示小猫转圈；有观看记录则从上次的集数和位置续播
let opening=0;
function showOpening(name,text){$("openingTitle").textContent=name?"正在打开《"+name+"》":"正在打开影片";$("openingText").textContent=text||"正在寻找可播放的线路…";$("opening").hidden=false;}
function hideOpening(){$("opening").hidden=true;}
$("openingCancel").onclick=()=>{opening++;hideOpening();};
async function quickPlay(item,origin,options={}){
 const ticket=++opening;notice("");showOpening(item.Name);
 try{
  const data=await request("detail",{source:origin,id:item.Id});if(ticket!==opening)return;
  const film=data.Items.find(x=>x.Id===item.Id)||data.Items[0];
  if(!film)throw new Error("《"+(item.Name||"影片")+"》已下架，可以搜索片名换个片源。");
  let target=null;
  if(!options.fresh){try{const records=await request("history",{entries:history()});const record=(records||[]).find(r=>r.film&&r.film.Id===film.Id&&r.source===origin);if(record)target=historyDestination(film,record);}catch{}}
  if(ticket!==opening)return;
  if(!target){const lineIndex=film.Lines.findIndex(l=>(l.Episodes||[]).length>0);if(lineIndex<0)throw new Error("《"+film.Name+"》暂时没有可播放的线路，可以搜索片名换个片源。");target={line:lineIndex,episode:0,position:0};}
  $("openingText").textContent=target.position>0?"正在从上次看到的位置继续…":"正在启动播放器…";
  await request("play",{source:origin,id:film.Id,...target});
  const ep=film.Lines[target.line].Episodes[target.episode];
  try{const compact={...film,Lines:[],Remark:ep.Name};localStorage.setItem("huahua-film-history",JSON.stringify([{film:compact,source:origin,line:target.line,episode:target.episode,lineName:film.Lines[target.line].Name,episodeName:ep.Name,position:target.position},...history().filter(x=>x.film.Id!==compact.Id||x.source!==origin)].slice(0,60)));}catch{}
 }catch(e){if(ticket===opening)notice(e.message);}
 finally{if(ticket===opening)hideOpening();}
}
