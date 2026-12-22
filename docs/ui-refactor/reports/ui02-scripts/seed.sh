set -e
T=$(python3 -c "import json;print(json.load(open('/tmp/hh/cut/engine.json'))['token'])")
B=http://127.0.0.1:18688
H="X-Cut-Token: $T"
c(){ curl -s -X "$1" "$B$2?token=$T" -H 'Content-Type: application/json' ${3:+-d "$3"}; }
c POST /api/cut/cloud/login '{"url":"http://127.0.0.1:18661","username":"siteadmin","password":"Admin@2026x"}' | head -c 300; echo
P=$(c POST /api/cut/projects '{"name":"霸总归来 · 第 1 集","ratio":"9:16","fps":25}' | python3 -c "import json,sys;print(json.load(sys.stdin)['id'])")
echo PID=$P
c POST /api/cut/projects/$P/media '{"paths":["/tmp/hh/media/clip1.mp4","/tmp/hh/media/clip2.mp4","/tmp/hh/media/clip3.mp4","/tmp/hh/media/clip4.mp4"]}' > m.json
python3 - "$P" <<PY
import json,sys
d=json.load(open('m.json')); print(d.get('failed'))
ms=[m['id'] for m in d['project']['media']]
ops=[{"type":"add_clip","args":{"mediaId":m}} for m in ms]
texts=[("我回来了",0.5),("三年了",2.2),("你以为我真的不会回来？",8.4),("这一次",13.5),("我要拿回属于我的一切",15.2),("包括你",20.3)]
for t,s in texts: ops.append({"type":"add_text","args":{"text":t,"startUs":int(s*1e6),"durationUs":1600000}})
json.dump({"ops":ops,"label":"种子"},open('ops.json','w'))
PY
curl -s -X POST "$B/api/cut/projects/$P/ops?token=$T" -H 'Content-Type: application/json' -d @ops.json | head -c 300; echo
echo $P > pid
