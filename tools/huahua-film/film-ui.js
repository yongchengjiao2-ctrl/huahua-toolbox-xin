"use strict";
// 6.9.8：玻璃质感外观的交互补充（分类胶囊、导航折叠、首页大图轮播、详情背景）；业务逻辑仍在 film.js
(function(){
 const $=id=>document.getElementById(id);
 const nav=$("nav"),chips=$("chips");
 const sync=()=>{const active=nav.querySelector("button.active");const m=active?active.dataset.mode:"";chips.querySelectorAll("button").forEach(b=>b.classList.toggle("active",b.dataset.mode===m));};
 chips.addEventListener("click",e=>{const b=e.target.closest("button[data-mode]");if(!b)return;const target=nav.querySelector('button[data-mode="'+b.dataset.mode+'"]');if(target)target.click();});
 new MutationObserver(sync).observe(nav,{subtree:true,attributes:true,attributeFilter:["class"]});
 $("menuToggle").addEventListener("click",()=>document.body.classList.toggle("guide-mini"));
 if(window.innerWidth<1100)document.body.classList.add("guide-mini");
 sync();

 // 顶栏滚动后加深玻璃
 const onScroll=()=>document.body.classList.toggle("scrolled",window.scrollY>8);
 window.addEventListener("scroll",onScroll,{passive:true});onScroll();

 // 首页大图轮播：取「最近热门」前 5 部
 const hot=$("hotGrid"),stage=$("heroStage"),dots=$("heroDots");let slides=[],index=0,timer=0;
 const setAmbient=src=>{$("ambient").style.backgroundImage=src?'url("'+src.replace(/"/g,'%22')+'")':"none";};
 function render(i){
  if(!slides.length)return;index=(i+slides.length)%slides.length;const s=slides[index];
  stage.classList.remove("swap");void stage.offsetWidth;stage.classList.add("swap");
  $("heroBg").src=s.img;$("heroPoster").src=s.img;$("heroTitle").textContent=s.title;$("heroMeta").textContent=s.meta;setAmbient(s.img);
  dots.querySelectorAll("button").forEach((d,n)=>d.classList.toggle("active",n===index));
 }
 function restart(){clearInterval(timer);timer=setInterval(()=>{if(!document.hidden&&!$("home").hidden)render(index+1);},7000);}
 function build(){
  const cards=[...hot.querySelectorAll(".film-card:not(.skeleton)")].slice(0,5);
  slides=cards.map(c=>({card:c,img:c.querySelector("img")?.src||"",title:c.querySelector("h3")?.textContent||"",meta:c.querySelector("p")?.textContent||""})).filter(s=>s.img);
  stage.hidden=!slides.length;if(!slides.length)return;
  dots.replaceChildren(...slides.map((_,n)=>{const d=document.createElement("button");d.setAttribute("aria-label","第 "+(n+1)+" 部");d.onclick=()=>{render(n);restart();};return d;}));
  render(0);restart();
 }
 new MutationObserver(build).observe(hot,{childList:true});
 $("heroPlay").onclick=()=>slides[index]?.card.click();
 $("heroMore").onclick=()=>$("allHot").click();
 $("heroPoster").onerror=$("heroBg").onerror=function(){this.style.opacity="0";};
 $("heroPoster").onload=$("heroBg").onload=function(){this.style.opacity="";};

 // 详情弹窗：用海报做模糊背景
 const detail=$("detail");
 new MutationObserver(()=>{const img=detail.querySelector(".detail-poster");detail.style.setProperty("--detail-bg",img&&img.src?'url("'+img.src.replace(/"/g,'%22')+'")':"none");}).observe($("detailBody"),{childList:true,subtree:true});
})();
