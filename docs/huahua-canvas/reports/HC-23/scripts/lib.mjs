import fs from 'node:fs';
export const S='/tmp/claude-0/s/167953626408/scratchpad';
export const PASS='E2e-pass-2026';
export const SITES={up:{name:'up',base:'http://127.0.0.1:13000',app:'',api:'http://127.0.0.1:13000/api'},hh:{name:'hh',base:'http://127.0.0.1:18790',app:'/yingce-canvas',api:'http://127.0.0.1:18790/yingce-canvas/api'}};
const J={'content-type':'application/json'};
export async function login(site,...a){const f=`${S}/par/cred-${site.name}-${a[0]||'huahua_e2e'}.json`;try{const c=JSON.parse(fs.readFileSync(f));if(Date.now()-c.t<3*3600e3)return c.v}catch{}const v=await login0(site,...a);fs.writeFileSync(f,JSON.stringify({t:Date.now(),v}));return v}
async function login0(site,user='huahua_e2e',displayName='花花测试员',pass=PASS){
  if(site.name==='hh'){
    const go=async()=>{const r=await fetch(site.base+'/api/v1/auth/login',{method:'POST',headers:J,body:JSON.stringify({username:user,password:pass})});const b=await r.json().catch(()=>({}));return b.token||b.accessToken};
    let t=await go(); if(!t){await fetch(site.base+'/api/v1/auth/register',{method:'POST',headers:J,body:JSON.stringify({username:user,password:pass,displayName})});t=await go()}
    if(!t)throw Error('login hh '+user); return {token:t,cookie:'huahua_canvas_token='+t};
  }
  const go=async()=>{const r=await fetch(site.api+'/auth/login',{method:'POST',headers:J,body:JSON.stringify({username:user,password:pass})});return r.ok?r.headers.getSetCookie().map(c=>c.split(';')[0]).join('; '):''};
  let c=await go(); if(!c){const r=await fetch(site.api+'/auth/register',{method:'POST',headers:J,body:JSON.stringify({username:user,password:pass,displayName,acceptedTerms:true})});if(!r.ok)console.log(await r.text());c=await go()}
  if(!c)throw Error('login up '+user); return {cookie:c};
}
export async function api(site,auth,method,path,body){
  const form=body instanceof FormData;
  const r=await fetch(site.api+path,{method,headers:{...(form?{}:J),Cookie:auth.cookie,Origin:site.base},body:body===undefined?undefined:form?body:JSON.stringify(body)});
  const t=await r.text();let j;try{j=JSON.parse(t)}catch{j={code:-1,msg:t.slice(0,200)}}
  if(!r.ok||j.code)throw Error(`${site.name} ${method} ${path} ${r.status} ${t.slice(0,300)}`);
  return j.data;
}
