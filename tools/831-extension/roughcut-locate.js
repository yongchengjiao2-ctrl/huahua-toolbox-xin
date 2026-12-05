/* Read-only navigation: locate the exact drama, then its existing clip manager. */
window.HuahuaRoughLocate={
 step(flow){
  const norm=s=>String(s||'').replace(/\s+/g,'').normalize('NFKC');
  const visible=e=>e.getBoundingClientRect().width>0&&e.getBoundingClientRect().height>0;
  const match=location.pathname.match(/\/video-generation\/(\d+)/);
  if(match&&/\/(clip|fragment)-manage/.test(location.pathname))return {status:'ready',projectId:match[1]};
  // Do not click, search, redirect or overwrite browser history.
  if(document.querySelector('input[type=password]')&&[...document.querySelectorAll('input[type=password]')].some(visible))return {status:'login'};
  return {status:'manual',error:'请自由选择该剧的片段管理，再使用当前网页下载'};
 },
 focus(title){const e=[...document.querySelectorAll('span,div,h3,h4,a')].find(e=>e.children.length===0&&e.textContent.trim()===title);if(e){e.scrollIntoView({block:'center',behavior:'auto'});e.style.outline='2px solid #16a36a';return true;}return false;}
};
