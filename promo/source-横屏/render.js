const {chromium}=require('playwright');const fs=require('fs');
const V='/tmp/claude-0/s/143711368837/scratchpad/v2';const TL=JSON.parse(fs.readFileSync(V+'/timeline.json'));
const [mode,a,b,out]=process.argv.slice(2);
(async()=>{const br=await chromium.launch();const pg=await br.newPage({viewport:{width:1920,height:1080}});
pg.on('pageerror',e=>console.log('ERR',e.message));pg.on('console',m=>{if(m.type()==='error')console.log('CERR',m.text())});
await pg.addInitScript(`window.TIMELINE=${JSON.stringify(TL)}`);
await pg.goto('file://'+V+'/web/index.html');await pg.evaluate(()=>window.ready);
const shot=async(t,f,path,q)=>{await pg.evaluate(async([t,f])=>{const w=renderAt(t,f);if(w)await w},[t,f]);await pg.screenshot({path,type:'jpeg',quality:q})};
if(mode==='times'){for(const t of a.split(','))await shot(+t,Math.round(+t*30),`${b}/p_${t}.jpg`,80)}
else{fs.mkdirSync(out,{recursive:true});for(let f=+a;f<+b;f++)await shot(f/30,f,`${out}/f_${String(f).padStart(5,'0')}.jpg`,93)}
await br.close();})();
