# 在本机后台发布 UI-03 截图用的测试方案（只用于隔离的本机数据目录）。
# 用法：python3 publish.py [publish|clear]
import json,sys,urllib.request
B="http://127.0.0.1:18661"
def req(method,path,body=None,tok=None):
    url=B+(path if path.startswith("/api/v1/webmaster") or path.startswith("/api/v1/auth") else "/api/v1/cut"+path)
    r=urllib.request.Request(url,method=method,data=json.dumps(body).encode() if body is not None else None)
    r.add_header("Content-Type","application/json");r.add_header("X-Admin-Reason","publishing")
    if tok:r.add_header("Authorization","Bearer "+tok)
    try:
        with urllib.request.urlopen(r) as f:return json.loads(f.read() or b"{}")
    except urllib.error.HTTPError as e:
        raise SystemExit(f"{method} {path}: {e.code} {e.read()[:400].decode()}")
tok=req("POST","/api/v1/auth/login",{"username":"siteadmin","password":"Admin@2026x"})["token"]
me=req("GET","/api/v1/auth/me",tok=tok); uid=(me.get("user") or me)["id"]
get=lambda p:req("GET",p,tok=tok); put=lambda p,b:req("PUT",p,b,tok); post=lambda p,b:req("POST",p,b,tok)
REL="/api/v1/webmaster/config-release"
def cut_sync():
    # 让本机剪辑引擎（已用 siteadmin 登录本机云端）按兼容剪辑端的身份同步一次灰度配置
    import time
    tok2=json.load(open("/tmp/hh/cut/engine.json"))["token"]
    r=urllib.request.Request("http://127.0.0.1:18688/api/cut/ai/catalog?refresh=1",headers={"X-Cut-Token":tok2})
    urllib.request.urlopen(r).read();time.sleep(1.5)
def publish(feature,plans):
    order=["preview","pilot","pass","full"]
    live=get(REL)["Live"]
    start=0
    if live.get("Tester") and live.get("Action") in ("preview","pilot","pass"):  # 上次中断：撤回灰度后重新预览
        st=get(REL);post(REL,{"FeatureID":live.get("FeatureID",""),"Action":"rollback","Revision":st["Live"]["Revision"],"Seq":st["Seq"]})
    for action in order[start:]:
        print(" ",feature,action)
        st=get(REL)
        post(REL,{"FeatureID":feature,"Plans":[{"FeatureID":feature,"PlanID":p} for p in plans],"Action":action,"Tester":uid,"Revision":st["Live"]["Revision"],"Seq":st["Seq"]})
        if action=="pilot":
            get("/client-config?appId=cut&version=6.9.21&schema=1&feature="+feature)
            get("/client-config?appId=cut&version=6.9.21&schema=1"+"".join("&feature="+f for f in FEATURES))
FEATURES={
 "cut.sfx.video":[("sfx-foley","拟音 · 标准",2e5,"拟音"),("sfx-ambient","环境声 · 自然",2e5,"环境声"),("sfx-music","背景音乐 · 情绪",3e5,"背景音乐"),("sfx-special","特殊音效 · 电影",2e5,"特殊音效"),("sfx-voice","人声 · 清澈",3e5,"人声")],
 "cut.sfx.text":[("sfx-text","文字生成音效",2e5,"")],
 "cut.agent":[("agent-std","对话改片",None,"")],
 "cut.copywrite":[("rough-std","短剧粗剪 · 标准",None,"短剧"),("rough-fast","短剧粗剪 · 快节奏",None,"短剧")],
}
if sys.argv[1:]==["clear"]:
    for f in FEATURES:publish(f,[])
    print("cleared");sys.exit()
old=[c for c in (get("/admin/channels").get("items") or []) if c["id"]=="ui03"]
ch=old[0] if old else put("/admin/channels",{"id":"ui03","name":"UI-03 测试渠道","directory":"openai","baseUrl":"https://a6api.vip/v1","credential":"fixture-only",
  "models":[{"id":"text-a","kind":"text","protocol":"chat","capability":"copywrite","basePrice":1,"multiplier":1}]})
model={"cut.sfx.video":"sfx-v","cut.sfx.text":"sfx-t"}
only=sys.argv[2:]
for feature,plans in FEATURES.items():
    if only and feature not in only:continue
    if feature in model:
        mode=feature.split(".")[-1]
        put("/admin/routes",{"id":"ui03.sfx."+mode,"name":"测试音效 "+mode,"model":"ui03-sfx","kind":"sfx","capability":"sfx","mode":mode,
            "baseUrl":"https://ark.cn-beijing.volces.com/api/v3","unit":"分钟","price":1,"apiKey":"fixture-only","enabled":True})
        bound=put("/admin/model-binding",{"featureId":feature,"routeId":"ui03.sfx."+mode})
    else:
        bound=put("/admin/model-binding",{"featureId":feature,"channelId":"ui03","modelId":"text-a","channelRev":ch["rev"]})
    target=bound["target"]
    for pid,name,sec,cat in plans:
        pricing={"unit":"second","secondMicros":int(sec),"points":0,"basis":"output","rounding":"exact"} if sec else \
          {"unit":"call","points":2 if feature=="cut.agent" else 12,"basis":"input","rounding":"ceil"}
        skill={"featureId":feature,"id":pid,"name":name,"prompt":"ui03 fixture","enabled":True,"selected":True,"pricing":pricing}
        if cat:skill["category"]=cat
        skills=get("/admin/edit-skills")
        if not any(x.get("id")==pid and x.get("featureId")==feature for x in skills.get("skills") or skills.get("items") or []):
          put("/admin/edit-skills?draft=1",{"rev":get("/admin/edit-skills")["rev"],"skill":skill})
        wf=[w for w in get("/admin/workflows?featureId="+feature)["items"] if w["planId"]==pid]
        if not wf:put("/admin/workflows",{"featureId":feature,"planId":pid,"steps":[{"id":pid,"skillId":pid,"featureId":feature,"primary":target,"onFailure":"stop"}]})
    publish(feature,[p[0] for p in plans])
    print("published",feature,len(plans))
