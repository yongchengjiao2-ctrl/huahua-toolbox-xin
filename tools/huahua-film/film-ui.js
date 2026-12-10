"use strict";
// 6.9.6：YouTube 式外观的交互补充（分类胶囊、导航折叠）；业务逻辑仍在 film.js
(function(){
 const nav=document.getElementById("nav"),chips=document.getElementById("chips");
 const sync=()=>{const active=nav.querySelector("button.active");const m=active?active.dataset.mode:"";chips.querySelectorAll("button").forEach(b=>b.classList.toggle("active",b.dataset.mode===m));};
 chips.addEventListener("click",e=>{const b=e.target.closest("button[data-mode]");if(!b)return;const target=nav.querySelector('button[data-mode="'+b.dataset.mode+'"]');if(target)target.click();});
 new MutationObserver(sync).observe(nav,{subtree:true,attributes:true,attributeFilter:["class"]});
 document.getElementById("menuToggle").addEventListener("click",()=>document.body.classList.toggle("guide-mini"));
 if(window.innerWidth<1100)document.body.classList.add("guide-mini");
 sync();
})();
