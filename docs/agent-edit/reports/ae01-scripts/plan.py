import json,urllib.request,sys
D=json.load(open("/tmp/hh/demo.json")); op=urllib.request.build_opener(urllib.request.ProxyHandler({}))
def req(m,p,b=None):
    r=urllib.request.Request("http://127.0.0.1:18688"+p,method=m,data=None if b is None else json.dumps(b).encode(),headers={"Content-Type":"application/json","X-Cut-Token":D["token"],"X-Client-Name":"Claude Code"})
    return json.loads(op.open(r).read())
P=req("GET","/api/cut/projects/"+D["pid"])["project"]; M={m["name"].split(".")[0]:m["id"] for m in P["media"]}
V2=next(t for t in P["tracks"] if t["kind"]=="video" and not t.get("main")); main=next(t for t in P["tracks"] if t.get("main")); txt=next(t for t in P["tracks"] if t["kind"]=="text")
U=1000000; e=max(c["startUs"]+c["durationUs"] for c in main["clips"]); c=main["clips"]; mus=P["tracks"][-1]["clips"][0]["id"]
S=[("放入 夜市相遇","add_clip",dict(mediaId=M["夜市相遇"],trackId=main["id"],startUs=e,durationUs=5200000)),
("放入 河岸夜景","add_clip",dict(mediaId=M["河岸夜景"],trackId=V2["id"],startUs=e+5200000,durationUs=3900000)),
("放入 路口俯拍","add_clip",dict(mediaId=M["路口俯拍"],trackId=V2["id"],startUs=e+9100000,durationUs=4200000)),
("修剪 茶室对话 结尾","trim_clip",dict(clipId=c[3]["id"],side="right",toUs=c[3]["startUs"]+c[3]["durationUs"]-1100000)),
("修剪 雨窗特写 开头","trim_clip",dict(clipId=c[2]["id"],side="left",toUs=c[2]["startUs"]+700000)),
("写入字幕 你还知道回来？","add_text",dict(text="你还知道回来？",trackId=txt["id"],startUs=13800000,durationUs=3800000)),
("写入字幕 我说过会回来","add_text",dict(text="我说过会回来",trackId=txt["id"],startUs=22000000,durationUs=3800000)),
("写入字幕 这一次不走了","add_text",dict(text="这一次不走了",trackId=txt["id"],startUs=28400000,durationUs=3800000)),
("压低 紧张鼓点","mix_audio",dict(action="duck",clipIds=[mus],amountDb=-12))]
r=req("POST","/mcp",dict(jsonrpc="2.0",id=1,method="tools/call",params=dict(name="submit_edit_plan",arguments=dict(projectId=D["pid"],title="按鼓点重排第 1 集",summary="补进夜景段落，修剪 2 处停顿，铺 3 条字幕，对白处压低音乐",steps=[dict(label=l,op=dict(type=t,args=a)) for l,t,a in S]))))
print(str(r)[:400])
