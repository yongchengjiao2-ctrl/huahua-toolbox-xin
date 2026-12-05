(function(root) {
  'use strict';
  function build(document, projectId) {
    if (!document || String(document.projectId) !== String(projectId) || !document.chapters || typeof document.chapters !== 'object') throw new Error('共享账本项目不匹配');
    const chapters = new Map();
    for (const [key, chapter] of Object.entries(document.chapters)) {
      const records = chapter.suppressed === true ? [] : (Array.isArray(chapter.records) ? chapter.records : []);
      const rows = records.map(r => ({...r, amount: Math.round((Number(r.amount)||0)*100)/100}));
      chapters.set(key, {name:key, rows, cents:rows.reduce((n,r)=>n+Math.round(r.amount*100),0), seconds:rows.reduce((n,r)=>n+(Number(r.duration)||0),0)});
    }
    return {projectId:String(projectId), chapters, cents:[...chapters.values()].reduce((n,c)=>n+c.cents,0), updatedAt:String(document.updatedAt||''), version:String(document.calculationVersion||'legacy')};
  }
  function chapter(snapshot,name) {return snapshot.chapters.get(name)||{name,rows:[],cents:0,seconds:0};}
  root.HuahuaCostSnapshot={build,chapter};
  if(typeof module==='object')module.exports=root.HuahuaCostSnapshot;
})(globalThis);
