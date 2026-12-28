// 从源码列出：路由、设置分区、右键/下拉菜单、弹窗（含确认框），并标出对应源文件花花是否改过
import {readFileSync,readdirSync,statSync,existsSync,writeFileSync} from 'node:fs';import {join,relative} from 'node:path';
const U='/tmp/claude-0/s/167953626408/scratchpad/up/web/src',H='/home/user/huahua-toolbox-xin/apps/huahua-canvas-ui/src';
const cat:Record<string,any>={};const merge=(a:any,b:any)=>{for(const k in b)if(b[k]&&typeof b[k]==='object'&&!Array.isArray(b[k]))merge(a[k]??={},b[k]);else a[k]=b[k]};
const walk=(d:string,o:string[]=[])=>{for(const n of readdirSync(d)){const f=join(d,n);statSync(f).isDirectory()?walk(f,o):o.push(f)}return o};
for(const f of walk(join(U,'i18n/messages')).filter(f=>/zh-CN\.ts$/.test(f))){const m=await import(f);const area=f.match(/areas\/(\w+)\//)?.[1];for(const v of Object.values(m))if(v&&typeof v==='object'){if(area)merge(cat[area]??={},v);else merge(cat,v)}}
const T=(k:string)=>{let v:any=cat;for(const p of k.split('.'))v=v?.[p];return typeof v==='string'?v:''};
const files=walk(U).filter(f=>/\.tsx?$/.test(f)&&!/\.test\./.test(f));const rows:any[]=[];
for(const f of files){const s=readFileSync(f,'utf8'),r=relative(U,f),h=join(H,r);const same=existsSync(h)?readFileSync(h,'utf8')===s:null;
 const add=(kind:string,label:string)=>{label=label.replace(/\s+/g,' ').trim();if(label&&!rows.some(x=>x.file===r&&x.kind===kind&&x.label===label))rows.push({file:r,kind,label,same})};
 const lab=(x:string)=>{const m=x.match(/^\s*(?:=\s*)?(?:"([^"]+)"|\{\s*t\("([^"]+)"|\{\s*`([^`]+)`|\{\s*translate\("([^"]+)"|\{[^}]*?"([^"]*[\u4e00-\u9fa5][^"]*)")/);return m?(m[1]||(m[2]&&(T(m[2])||m[2]))||m[3]||(m[4]&&(T(m[4])||m[4]))||m[5]||''):''};
 for(const m of s.matchAll(/<(AppModal|Modal|AppDrawer|Drawer|AdminModal|AdminDrawer|AdminDialog|Dialog)\b([\s\S]{0,1200}?)(?=\n\s*>|>\s*\n)/g)){const t=m[2].match(/\b(?:title|aria-label|ariaLabel)=([\s\S]{0,160})/);add('弹窗',t?lab('='+t[1])||'（标题为变量）':'（无标题属性）')}
 for(const m of s.matchAll(/(?:modal|Modal)\.(confirm|info|warning)\(\{([\s\S]{0,500})/g)){const t=m[2].match(/title:\s*([\s\S]{0,140})/);const q=t?.[1].match(/^"([^"]+)"|^t\("([^"]+)"|^translate\("([^"]+)"|^`([^`]+)`|"([^"]*[\u4e00-\u9fa5][^"]*)"/);add('确认框',q?q[1]||T(q[2]||q[3]||'')||q[4]||q[5]||q[2]||q[3]||'':'（标题为变量）')}
 for(const m of s.matchAll(/<MenuButton\b[\s\S]{0,200}?label=([\s\S]{0,140})/g))add('右键菜单',lab('='+m[1])||'（变量）');
 if(/<Dropdown|menu=\{\{|onContextMenu|items: MenuProps|DropdownMenu/.test(s))for(const m of s.matchAll(/\bkey:\s*"[^"]+",[^{}]{0,160}?label:\s*(?:"([^"]+)"|t\("([^"]+)"|translate\("([^"]+)")/g))add('下拉菜单',m[1]||T(m[2]||m[3])||m[2]||m[3]);
}
writeFileSync('/tmp/claude-0/s/167953626408/scratchpad/par/inv.json',JSON.stringify(rows,null,1));
const c:any={};for(const r of rows){const a=r.file.startsWith('pages/admin')?'运维':'用户端';const k=a+r.kind;c[k]??=[0,0];c[k][0]++;if(!r.same)c[k][1]++}console.log(c);console.log(rows.filter(r=>/变量|无标题/.test(r.label)).length);console.log(rows.filter(r=>!/admin/.test(r.file)).slice(0,30).map(r=>[r.kind,r.label,r.file,r.same].join(' | ')).join('\n'));
