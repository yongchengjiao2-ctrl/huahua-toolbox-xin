const {chromium}=require('playwright');
const [mode,a,b,out]=process.argv.slice(2);
(async()=>{const br=await chromium.launch();const pg=await br.newPage({viewport:{width:1280,height:720},deviceScaleFactor:1.5});
pg.on('pageerror',e=>console.log('ERR',e.message));
await pg.goto('http://127.0.0.1:8765/dots.html?mode=app&t=0',{waitUntil:'networkidle'});await pg.addStyleTag({content:'#hint,#mark,#sound{display:none!important}'});await pg.waitForTimeout(2500);
const info=await pg.evaluate(()=>JSON.stringify(window.__info&&window.__info()));console.log(info);
if(mode==='times'){for(const t of a.split(',')){await pg.evaluate(t=>window.__seek(t),+t);await pg.waitForTimeout(60);await pg.screenshot({path:`${b}/b_${t}.jpg`,type:'jpeg',quality:80});}}
else{for(let f=+a;f<+b;f++){await pg.evaluate(t=>window.__seek(t),1500+f*1000/30);await pg.screenshot({path:`${out}/b_${String(f).padStart(4,'0')}.jpg`,type:'jpeg',quality:94});}}
await br.close();})();
