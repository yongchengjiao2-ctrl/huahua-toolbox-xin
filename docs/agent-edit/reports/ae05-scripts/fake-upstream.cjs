// 本地假上游：CONNECT 代理 + HTTPS 的 OpenAI 兼容服务。按用户指令里的关键词决定怎么回，不联网，只听 127.0.0.1。
// 用法 node fake-upstream.cjs <工作目录>（由 up.sh 启动，证书也由它生成）
const http=require('http'),https=require('https'),net=require('net'),fs=require('fs');const D=process.argv[2];
const log=(o)=>fs.appendFileSync(D+'/calls.jsonl',JSON.stringify(o)+'\n');
const tool=(n,a)=>({name:n,arguments:JSON.stringify(a)});
const srv=https.createServer({key:fs.readFileSync(D+'/srv.key'),cert:fs.readFileSync(D+'/srv.pem')},(q,s)=>{
  const bufs=[];q.on('data',b=>bufs.push(b));q.on('end',async()=>{const body=Buffer.concat(bufs);const J=(c,o)=>{s.writeHead(c,{'content-type':'application/json'});s.end(JSON.stringify(o));};
  const auth=q.headers.authorization||'';log({t:Date.now(),m:q.method,u:q.url,len:body.length,auth:auth.slice(0,16)});
  if(!/^Bearer sk-demo/.test(auth))return J(401,{error:{message:'Invalid API key'}});
  if(q.url.endsWith('/models'))return J(200,{object:'list',data:[{id:'demo-vision',object:'model'},{id:'demo-text',object:'model'},{id:'demo-asr',object:'model'}]});
  if(q.url.endsWith('/audio/transcriptions'))return J(200,{text:'三年了，我回来了。你还知道回来？',segments:[{start:0.4,end:2.1,text:'三年了，我回来了。'},{start:2.8,end:4.6,text:'你还知道回来？'}],duration:6});
  let r;try{r=JSON.parse(body)}catch{return J(400,{error:{message:'bad json'}})}
  const raw=body.toString();const msgs=r.messages||[];const turn=msgs.filter(m=>m.role==='assistant').length;const images=(raw.match(/data:image/g)||[]).length;
  const users=msgs.filter(m=>m.role==='user').map(m=>typeof m.content==='string'?m.content:m.content.filter(c=>c.type==='text').map(c=>c.text).join('\n')).join('\n');
  const res=msgs.filter(m=>m.role==='tool').map(m=>{try{return JSON.parse(m.content)}catch{return m.content}});
  log({turn,images,tools:(r.tools||[]).map(t=>t.function.name),stream:!!r.stream,users:users.slice(0,1500),res:JSON.stringify(res).slice(-3000)});
  fs.writeFileSync(D+'/last.json',raw);
  const has=(w)=>users.includes(w);
  if(has('模拟出错'))return J(500,{error:{message:'upstream exploded'}});
  if(has('模拟拒绝'))return J(400,{error:{message:'bad request'}});
  let out={text:'可以的，连接正常。',calls:[]};
  if(r.tools?.length){
    const names=r.tools.map(t=>t.function.name);const flat=JSON.stringify(res);
    const proj=res.find(x=>x&&typeof x==='object'&&(x.tracks||x.project||x.clips))||{};
    fs.writeFileSync(D+'/proj.json',JSON.stringify(proj,null,1));
    const clips=[...flat.matchAll(/"id":"([^"]+)"/g)].map(m=>m[1]);
    const media=[...new Set([...(users+flat).matchAll(/"mediaId":"([^"]+)"/g)].map(m=>m[1]))];
    const tracks=proj.tracks||proj.project?.tracks||[];const v=tracks.filter(t=>t.kind==='video').flatMap(t=>t.clips||[]).sort((a,b)=>(a.start??a.startUs)-(b.start??b.startUs));
    if(has('只回答'))out={text:'时间线上现在有 '+v.length+' 段画面，这次没有需要改动的地方。',calls:[]};
    else if(turn===0)out={text:'我先看一下时间线和素材。',calls:[tool('get_project',{}),...(names.includes('list_media')?[tool('list_media',{})]:[])]};
    else if(turn===1&&names.includes('set_captions'))out={text:'先听一下台词，',calls:[tool('get_transcript',{clipIds:v.slice(0,1).map(c=>c.id)})]};
    else if(turn===1)out={text:'再看看前两段的画面，',calls:(media.slice(0,2)).map(m=>names.includes('look_at_media')?tool('look_at_media',{mediaId:m,frames:3}):tool('get_frame',{at:1}))};
    else if(has('慢慢来')){return setTimeout(()=>s.destroy(),120000)}
    else if(has('模拟断线')&&!fs.existsSync(D+'/heal')){s.writeHead(200,{'content-type':'text/event-stream'});s.write('data: '+JSON.stringify({choices:[{delta:{content:'准备排步骤，'}}]})+'\n\n');return setTimeout(()=>s.destroy(),400)}
    else if(turn===2){const c=[];const v0=v[0];
      if(names.includes('split_clip')&&v0)c.push(tool('split_clip',{clipId:v0.id,at:1.5}));
      if(names.includes('trim_clip')&&v[1])c.push(tool('trim_clip',{clipId:v[1].id,end:((v[1].end??0)-1)||undefined}));
      if(names.includes('set_captions'))c.push(tool('set_captions',{cues:[{start:0.4,end:2.1,text:'三年了，我回来了'},{start:2.8,end:4.6,text:'你还知道回来？'}]}));
      if(names.includes('set_audio')&&v0)c.push(tool('set_audio',{clipIds:[v0.id],volumeDb:-3,fadeIn:0.3}));
      if(!c.length)c.push(tool('get_frame',{at:2}));
      out={text:'开头有一段停顿，先切开再收短，',calls:c};}
    else if(turn===3&&names.includes('submit_plan')&&(names.includes('split_clip')||names.includes('set_captions')||names.includes('set_audio')))out={text:'排好了，请你确认。',calls:[tool('submit_plan',{title:'收紧开头节奏',summary:'切开第一段开头，第二段收短一秒。'})]};
    else out={text:'画面和字幕都看过了，没有发现黑帧和错位。',calls:[]};
  } else if(/JSON|json/.test(raw)) out={text:'{}',calls:[]};
  const usage={prompt_tokens:Math.round(raw.length/4),completion_tokens:80,total_tokens:Math.round(raw.length/4)+80};
  const tc=out.calls.map((c,i)=>({index:i,id:`call_${turn}_${i}_${Date.now()%1e6}`,type:'function',function:c}));
  if(!r.stream)return J(200,{id:'x',object:'chat.completion',model:r.model,choices:[{index:0,message:{role:'assistant',content:out.text,...(tc.length?{tool_calls:tc.map(({index,...x})=>x)}:{})},finish_reason:tc.length?'tool_calls':'stop'}],usage});
  s.writeHead(200,{'content-type':'text/event-stream'});const w=(d,f=null)=>s.write('data: '+JSON.stringify({id:'x',object:'chat.completion.chunk',model:r.model,choices:[{index:0,delta:d,finish_reason:f}]})+'\n\n');
  const pause=(ms)=>new Promise(k=>setTimeout(k,ms));w({role:'assistant',content:''});await pause(400);for(const ch of out.text.match(/.{1,4}/gsu)||[]){w({content:ch});await pause(60)}
  for(const c of tc)w({tool_calls:[c]});w({},tc.length?'tool_calls':'stop');s.write('data: '+JSON.stringify({choices:[],usage})+'\n\n');s.end('data: [DONE]\n\n');
  });});
srv.listen(19101,'127.0.0.1');
const px=http.createServer((q,s)=>{s.writeHead(502);s.end()});px.on('connect',(q,c,h)=>{const host=q.url.split(':')[0];if(!/\.test$/.test(host)){c.end('HTTP/1.1 403 Forbidden\r\n\r\n');return;}
  const u=net.connect(19101,'127.0.0.1',()=>{c.write('HTTP/1.1 200 OK\r\n\r\n');if(h.length)u.write(h);u.pipe(c);c.pipe(u)});u.on('error',()=>c.destroy());c.on('error',()=>u.destroy())});
px.listen(19100,'127.0.0.1',()=>console.log('fake ready'));
