const {chromium}=require('playwright');const fs=require('fs');
const V='/tmp/claude-0/s/143711368837/scratchpad/video';
const TL=JSON.parse(fs.readFileSync(V+'/timeline.json'));
const [mode,a,b,out]=process.argv.slice(2); // mode=times "t1,t2" out dir | mode=range startFrame endFrame outdir
(async()=>{const br=await chromium.launch();const pg=await br.newPage({viewport:{width:1080,height:1920}});
pg.on('pageerror',e=>console.log('ERR',e.message));
await pg.addInitScript(`window.TIMELINE=${JSON.stringify(TL)}`);
await pg.goto('file://'+V+'/index.html');await pg.evaluate(()=>window.ready);await pg.waitForTimeout(500);
if(mode==='times'){for(const t of a.split(',')){await pg.evaluate(([t])=>renderAt(t,Math.round(t*30)),[+t]);await pg.screenshot({path:`${b}/p_${t}.jpg`,type:'jpeg',quality:80});}}
else{fs.mkdirSync(out,{recursive:true});for(let f=+a;f<+b;f++){await pg.evaluate(([t,f])=>renderAt(t,f),[f/30,f]);await pg.screenshot({path:`${out}/f_${String(f).padStart(5,'0')}.jpg`,type:'jpeg',quality:93});}}
await br.close();})();
