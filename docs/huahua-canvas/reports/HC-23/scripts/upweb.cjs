// 上游静态站 + /api 反代（含 WebSocket），对应上游 nginx.conf 的规则
const http=require('http'),fs=require('fs'),path=require('path'),net=require('net');
const root=process.argv[2],port=+process.argv[3],bport=+process.argv[4];
const mime={'.html':'text/html; charset=utf-8','.js':'text/javascript','.mjs':'text/javascript','.css':'text/css','.json':'application/json','.svg':'image/svg+xml','.png':'image/png','.jpg':'image/jpeg','.webp':'image/webp','.wasm':'application/wasm','.ico':'image/x-icon','.woff2':'font/woff2','.mp4':'video/mp4'};
const s=http.createServer((q,r)=>{
  const p=decodeURIComponent(q.url.split('?')[0]);
  if(p.startsWith('/api/')||p==='/brand-icon'||p==='/'){
    const u=http.request({host:'127.0.0.1',port:bport,path:q.url,method:q.method,headers:{...q.headers,'x-forwarded-for':'127.0.0.1','x-forwarded-proto':'http'}},x=>{r.writeHead(x.statusCode,x.headers);x.pipe(r)});
    u.on('error',()=>{r.writeHead(502);r.end()});q.pipe(u);return;}
  let f=path.join(root,path.normalize(p));
  if(!f.startsWith(root)||!fs.existsSync(f)||fs.statSync(f).isDirectory())f=path.join(root,'index.html');
  r.writeHead(200,{'content-type':mime[path.extname(f)]||'application/octet-stream'});fs.createReadStream(f).pipe(r);
});
s.on('upgrade',(q,c,h)=>{const b=net.connect(bport,'127.0.0.1',()=>{b.write(`${q.method} ${q.url} HTTP/1.1\r\n`+Object.entries(q.headers).map(([k,v])=>`${k}: ${v}`).join('\r\n')+'\r\n\r\n');b.write(h);b.pipe(c);c.pipe(b)});b.on('error',()=>c.destroy());c.on('error',()=>b.destroy())});
s.listen(port,'127.0.0.1');
