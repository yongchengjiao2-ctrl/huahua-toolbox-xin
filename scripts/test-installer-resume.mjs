import {readFileSync} from 'node:fs';
import {createServer} from 'node:http';
import {once} from 'node:events';
import {webcrypto,createHash} from 'node:crypto';
import assert from 'node:assert/strict';

const text = readFileSync(new URL('../apps/website/app.js',import.meta.url),'utf8');
const start=text.indexOf('  let partialInstaller =');
const end=text.indexOf('  async function downloadMain',start);
assert(start>0 && end>start);
const fetchInstaller = new Function('crypto',text.slice(start,end)+';return fetchInstaller')(webcrypto);
const bytes=Buffer.alloc(128*1024,37);
const release={version:'6.9.17',sha256:createHash('sha256').update(bytes).digest('hex'),sizeBytes:bytes.length};
let steps=[];
const server=createServer((req,res)=>{
  const offset=Number(req.headers.range?.match(/^bytes=(\d+)-$/)?.[1]||0);
  steps.push(offset);
  if (offset) assert.equal(req.headers['if-range'], '"'+release.sha256+'"');
  res.setHeader('ETag','"'+release.sha256+'"');
  res.setHeader('X-Huahua-Release-Version',release.version);
  res.setHeader('X-Huahua-SHA256',release.sha256);
  res.setHeader('content-length',bytes.length-offset);
  if(offset){
    res.statusCode=206;
    res.setHeader('Content-Range', 'bytes '+offset+'-'+(bytes.length-1)+'/'+bytes.length);
  }
  if(steps.length===2){
    res.writeHead(503,{'content-length':0});
    res.end();
  } else if(steps.length===1){
    res.write(bytes.subarray(0,32768));
    setTimeout(()=>res.destroy(),60);
  } else if(steps.length===3){
    res.end(Buffer.alloc(bytes.length-offset,11));
  } else res.end(bytes.subarray(offset));
});
server.listen(0,'127.0.0.1');
await once(server,'listening');
try {
  const {blob}=await fetchInstaller('http://127.0.0.1:'+server.address().port,{},release,'fixture',()=>{});
  assert.deepEqual(Buffer.from(await blob.arrayBuffer()),bytes);
  assert.deepEqual(steps,[0,32768,32768,0]);
  console.log('PASS interrupted, 503 retry with If-Range, Range resumed at 32768, corrupt content discarded, full SHA matched');
} finally {server.closeAllConnections();server.close();}
