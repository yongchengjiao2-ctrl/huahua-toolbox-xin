import {spawn,spawnSync} from 'node:child_process';import {SITES,login,api} from './lib.mjs';import fs from 'node:fs';
const h='/tmp/claude-0/s/167953626408/scratchpad/ybhome';fs.rmSync(h,{recursive:true,force:true});fs.mkdirSync(h);
const env={...process.env,HOME:h,XDG_CONFIG_HOME:h+'/c',XDG_DATA_HOME:h+'/d',BROWSER:'true'};const B='/tmp/claude-0/s/167953626408/scratchpad/hc/yb';
const p=spawn(B,['login','--server','http://127.0.0.1:18790'],{env});let o='';p.stdout.on('data',d=>o+=d);p.stderr.on('data',d=>o+=d);
await new Promise(r=>setTimeout(r,3000));console.log(o);const code=o.match(/配对码[:：]\s*(\S+)/)?.[1]||o.match(/code=([\w-]+)/)?.[1];
const uri=o.match(/https?:\S*bridge\/pair\S*/)?.[0];if(uri){const r=await fetch(uri,{redirect:'manual'});console.log('配对页',r.status,r.headers.get('location'))}
const a=await login(SITES.hh);const pv=await api(SITES.hh,a,'GET','/bridge/device-authorizations/preview?userCode='+code+'&code='+code).catch(e=>e.message);console.log('preview',JSON.stringify(pv));
console.log('approve',JSON.stringify(await api(SITES.hh,a,'POST','/bridge/device-authorizations/approve',{userCode:code,code,decision:'approve'}).catch(e=>e.message)));
await new Promise(r=>setTimeout(r,6000));console.log(o.split('\n').slice(-6).join('\n'));
const st=spawnSync(B,['status'],{env,encoding:'utf8'});console.log('status',st.stdout,st.stderr);
const d=spawn(B,['start'],{env});let q='';d.stdout.on('data',x=>q+=x);d.stderr.on('data',x=>q+=x);await new Promise(r=>setTimeout(r,5000));
console.log('start',q.slice(0,600));console.log('devices',JSON.stringify(await api(SITES.hh,a,'GET','/bridge/devices')).slice(0,500));
const doc=spawnSync(B,['doctor'],{env,encoding:'utf8'});console.log(doc.stdout.slice(0,800));spawnSync(B,['stop'],{env});d.kill();p.kill();process.exit(0);
