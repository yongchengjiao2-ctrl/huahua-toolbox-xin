import sqlite3,re,os,sys,json,struct,zlib
src=open('/home/user/huahua-toolbox-xin/services/yingce-engine/internal/huahua/legacy_test.go').read()
ddl=re.findall(r'`(CREATE TABLE .*?)`',src)
root=sys.argv[1]; os.makedirs(root+'/data/resources/u'); 
w,h=480,320
raw=b''.join(b'\0'+bytes(v for x in range(w) for v in (230-(x*120//w),138,46+(y*150//h))) for y in range(h))
c=lambda t,d: struct.pack('>I',len(d))+t+d+struct.pack('>I',zlib.crc32(t+d))
png=b'\x89PNG\r\n\x1a\n'+c(b'IHDR',struct.pack('>IIBBBBB',w,h,8,2,0,0,0))+c(b'IDAT',zlib.compress(raw))+c(b'IEND',b'')
open(root+'/data/resources/u/pic.png','wb').write(png)
db=sqlite3.connect(root+'/data/open_ai_canvas.db')
for d in ddl: db.execute(d)
at='2025-03-04 05:06:07+00:00'; U='11111111-aaaa-4aaa-8aaa-000000000001'; P='22222222-aaaa-4aaa-8aaa-000000000001'; R='44444444-aaaa-4aaa-8aaa-000000000001'; C='legacy-canvas-0001'
db.execute('INSERT INTO users VALUES (?,?,?,?,?,?,?)',(U,'local','本机用户','admin','active',at,at))
db.execute('INSERT INTO projects VALUES (?,?,?,?,?,?,?,?,?,?,?,?)',(P,U,'旧版短剧 寒江孤影','drama','9:16','novel','旧版项目','active',3,'x',at,at))
pl={"id":C,"title":"旧版画布 破庙夜战","nodes":[{"id":"n1","type":"image","title":"旧版图片","position":{"x":80,"y":80},"width":480,"height":320,"metadata":{"status":"success","storageKey":"resource:"+R,"content":f"http://127.0.0.1:31327/api/resources/{R}/file","mimeType":"image/png","naturalWidth":480,"naturalHeight":320}},{"id":"n2","type":"text","title":"旧版文本","position":{"x":640,"y":80},"width":320,"height":220,"metadata":{"content":"旧版画布里的文字","status":"success"}}],"connections":[{"id":"conn-1","fromNodeId":"n1","toNodeId":"n2"}],"chatSessions":[],"viewport":{"x":60,"y":60,"k":1},"createdAt":"2025-03-04T05:06:07Z","updatedAt":"2025-03-04T05:06:07Z"}
db.execute('INSERT INTO canvas_projects VALUES (?,?,?,?,?,?,?,?)',(C,U,'','旧版画布 破庙夜战',json.dumps(pl,ensure_ascii=False),7,at,at))
db.execute('INSERT INTO resources VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)',(R,U,'image','ready','local','u/pic.png','image/png',len(png),'','',None,'',at,at))
db.execute('INSERT INTO assets VALUES (?,?,?,?,?,?,?,?,?,?,?)',('asset-000000000001',U,'','image','character','confirmed','','旧版素材 女主',json.dumps({"id":"asset-000000000001","kind":"image","title":"旧版素材 女主","tags":[],"coverUrl":f"/api/resources/{R}/file","data":{"dataUrl":f"/api/resources/{R}/file","storageKey":"resource:"+R,"width":480,"height":320,"bytes":len(png),"mimeType":"image/png"}},ensure_ascii=False),at,at))
db.commit(); db.close()
