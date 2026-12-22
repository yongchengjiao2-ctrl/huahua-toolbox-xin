// 准备截图用的工程：本机云端登录、建工程、导入素材、上轨。用法：node setup.cjs
const fs=require('fs');
const B='http://127.0.0.1:18688';
const tok=JSON.parse(fs.readFileSync('/tmp/hh/cut/engine.json')).token;
const H={'Content-Type':'application/json','X-Cut-Token':tok};
const call=async(m,p,b)=>{const r=await fetch(B+p,{method:m,headers:H,body:b&&JSON.stringify(b)});const j=await r.json();if(!r.ok)throw Error(p+' '+JSON.stringify(j));return j};
(async()=>{
  const login=await call('POST','/api/cut/cloud/login',{url:'http://127.0.0.1:18661',username:'siteadmin',password:'Admin@2026x'});
  console.log('cloud',login.loggedIn,login.user&&login.user.username,login.balance);
  const list=await call('GET','/api/cut/projects');
  let p=(list.projects||list).find?.(x=>x.name==='霸总归来 · 第 1 集');
  if(!p){p=await call('POST','/api/cut/projects',{name:'霸总归来 · 第 1 集',ratio:'9:16',shortSide:1080,fps:25,script:'我回来了。三年了。你以为我真的不会回来？这一次，我要拿回属于我的一切，包括你。'});}
  const id=p.id||p.project?.id; fs.writeFileSync(__dirname+'/pid',id);
  let pr=(await call('GET','/api/cut/projects/'+id)).project;
  if(!pr.media.length){
    const files=['clip1.mp4','clip2.mp4','clip3.mp4','clip4.mp4','配音.mp3','心跳鼓点.mp3'].map(f=>'/tmp/hh/media/'+f);
    await call('POST','/api/cut/projects/'+id+'/media',{paths:files});
    pr=(await call('GET','/api/cut/projects/'+id)).project;
  }
  if(!pr.tracks.some(t=>t.clips.length)){
    const m=n=>pr.media.find(x=>x.name.startsWith(n));
    const v=pr.tracks.find(t=>t.kind==='video');
    const ops=[];
    let at=0;for(const [n,d] of [['clip1',8e6],['clip2',5.6e6],['clip3',7e6],['clip4',7e6]]){ops.push({type:'add_clip',args:{mediaId:m(n).id,trackId:v.id,startUs:at,durationUs:Math.min(d,7e6)}});at+=Math.min(d,7e6)}
    await call('POST','/api/cut/projects/'+id+'/ops',{ops,label:'上轨'});
    pr=(await call('GET','/api/cut/projects/'+id)).project;
    const tr=async(name,kind='audio')=>{await call('POST','/api/cut/projects/'+id+'/ops',{ops:[{type:'add_track',args:{kind,name}}]});pr=(await call('GET','/api/cut/projects/'+id)).project;return pr.tracks.filter(t=>t.name===name).at(-1)};
    const vo=pr.tracks.find(t=>t.kind==='audio'&&t.name==='配音')||await tr('配音');
    const mu=pr.tracks.find(t=>t.kind==='audio'&&t.name==='音乐')||await tr('音乐');
    await call('POST','/api/cut/projects/'+id+'/ops',{ops:[
      {type:'add_clip',args:{mediaId:m('配音').id,trackId:vo.id,startUs:300000,durationUs:6e6}},
      {type:'add_clip',args:{mediaId:m('配音').id,trackId:vo.id,startUs:8.4e6,durationUs:4e6}},
      {type:'add_clip',args:{mediaId:m('心跳鼓点').id,trackId:mu.id,startUs:0,durationUs:28e6}},
      ...[['我回来了',.4,2.2],['三年了',3.2,1.6],['你以为我真的不会回来？',8.6,3.4],['这一次',13.9,1.8],['我要拿回属于我的一切',16,3.6],['包括你',22,2]]
        .map(([text,s,d])=>({type:'add_text',args:{text,startUs:s*1e6,durationUs:d*1e6}})),
    ],label:'配音音乐字幕'});
  }
  console.log('project',id);
})().catch(e=>{console.error(e);process.exit(1)});
