const assert = require("node:assert/strict");
const test = require("node:test");
const vm = require("node:vm");
const fs = require("node:fs");
const duration = require("../tools/831-extension/duration-core");
const core = require("../tools/831-extension/generation-core");

test("prompt timelines, missing seconds and contiguous episode allocation", async () => {
  const rows = await duration.collectRows(["1","1-1","2","3","4"].map((name,id)=>({name,id})),
    async (_, {chapterId}) => [{id:1, chapterId, content: chapterId===4?"no timestamp":"0-2秒\n2-10.5秒"}]);
  const s = duration.summarize(rows);
  assert.equal(s.total,42);
  assert.equal(s.known,4);
  for (const mode of ["minutes","episodes"]) {
    const plan = duration.allocate(s.chapters,2,mode);
    assert.equal(plan.length,2);
    assert.equal(plan.reduce((a,g)=>a+g.count,0),4);
    assert.equal(plan.reduce((a,g)=>a+g.seconds,0),42);
    assert.equal(plan[1].uncertain,true);
  }
  const uneven = [80,10,5,5].map((seconds,i)=>({title:String(i+1),seconds,shots:[{}]}));
  assert.equal(duration.allocate(uneven,2,"minutes")[0].count,1);
  assert.equal(duration.allocate(uneven,2,"episodes")[0].count,2);
  assert.equal(duration.allocate(uneven,8,"episodes").length,4);
  assert.throws(()=>duration.allocate(uneven,0,"minutes"));
});

function engine() {
  const data = new Map([["token","demo"]]);
  const state = {now: Date.now(), posts: [], supplierId:7, content:"0-8秒"};
  const env = {
    HuahuaGeneration:core, HuahuaDuration:duration, location:{pathname:"/video-generation/683/clip-manage"},
    document:{querySelectorAll:()=>[]}, localStorage:{getItem:k=>data.get(k),setItem:(k,v)=>data.set(k,v)},
    navigator:{locks:{request:(k,o,callback)=>callback({})}},
    Date:class extends Date { static now(){return state.now;} },
    crypto:require("node:crypto").webcrypto, TextEncoder, AbortController, setTimeout, clearTimeout,
    setInterval:fn=>state.tick=fn,
    fetch:async (url,opt)=>{
      const id=Number(url.split("=")[1]);
      const videos=id===2?[{status:2,videoUrl:"https://example.org/test.mp4"}]:id===3?[{status:1}]:[];
      const path=url.split("?")[0];
      const reply={
        "/api/getLoginUserInfo":{id:1},
        "/api/secret/queryByType":[{id:7,name:"test channel"}],
        "/api/model/queryByType":{2:[{id:8,name:"test",prices:[{supplierId:state.supplierId,priceList:'[{"name":"720p"}]'}]}]},
        "/api/chapter/getAll":[{id:4,name:"4"}],
        "/api/chapterSence/queryByChapterId":[1,2,3,4].map(id=>({id,chapterId:4})),
        "/api/chapterSence/queryById":{id,chapterId:4,content:id===4?"unknown":state.content,analysisJson:[{}],videoUrls:videos},
        "/api/ai/video/createVideoTask":{id:12}
      };
      if(opt.method==="POST")state.posts.push({path,...JSON.parse(opt.body)});
      assert.ok(path in reply,path);
      return {ok:true,text:async()=>JSON.stringify({code:0,data:reply[path]})};
    }
  };
  vm.runInNewContext(fs.readFileSync(require.resolve("../tools/831-extension/generation-engine"),"utf8"),env);
  state.call=operation=>env.HuahuaGenerationEngineV3.action({operation,from:4,to:4,startAt:state.now+60000,
    config:{modelId:8,supplierId:7,resolution:"720p",ratio:"9:16",concurrency:2}});
  return state;
}

test("scheduled job honors resume time, rereads prompts and avoids duplicates",async()=>{
  const e=engine();
  assert.equal((await e.call("read")).models[0].prices[0].name,"test channel");
  await e.call("start");
  await e.call("stop");
  assert.equal((await e.call("resume")).state,"scheduled");
  await e.tick();
  assert.equal(e.posts.length,0);
  e.content="0-5秒\n5-12秒";
  e.now+=61000;
  await e.tick();
  assert.deepEqual((await e.call("status")).items.map(i=>i.state).join(","),"pending,success,pending,blocked");
  e.now+=5000;
  await e.tick();
  assert.equal(e.posts.length,1);
  assert.equal(e.posts[0].path,"/api/ai/video/createVideoTask");
  assert.equal(e.posts[0].supplierId,7);
  assert.equal(e.posts[0].duration,12);
});

test("changed channel pauses before any submission",async()=>{
  const e=engine();
  await e.call("start");
  e.supplierId=9;
  e.now+=61000;
  await e.tick();
  assert.equal((await e.call("status")).state,"paused");
  assert.equal(e.posts.length,0);
});

test("831 retries transient details and delivery once per missing material, keeps permanent errors", async () => {
  const source = fs.readFileSync(require.resolve("../tools/831-extension/episode-content"),"utf8");
  const faults = new Set([9,10,11]);
  const saved = new Set();
  let firstDelivery = true, permanent = false;
  const env = {
    URL, location:{pathname:"/video-storyboarding/683/storyboard/57556"},
    getProjectId:()=>683, throwIfEpisodeDownloadCancelled(){}, setTimeout(fn){fn();},
    async apiFetch(path,{id}) {
      if (!id) return Array.from({length:26},(_,i)=>({id:i+1}));
      if (faults.delete(id) || (permanent && id===11)) throw Error("timeout");
      const length = id===5 ? 0 : id%3===0 ? 2 : 1;
      return {id,videoUrls:Array.from({length},(_,j)=>({
        type:1,status:2,videoUrl:"https://example.invalid/"+id+"/"+j
      }))};
    }
  };
  vm.runInNewContext(source.slice(source.indexOf("async function collectVideosByCurrentApi"),
    source.indexOf("async function collectVideosByShotMaterialPanel")),env);
  const result=await env.collectVideosByCurrentApi("test",async row=>{
    if (row.sceneOrder===10 && firstDelivery) {firstDelivery=false;return {ok:false,error:"disk"};}
    assert.ok(!saved.has(row.videoUrl));
    saved.add(row.videoUrl);
  },{});
  assert.equal(result.complete,true);
  assert.equal(result.videos.length,33);
  assert.equal(saved.size,33);
  permanent=true;
  const failed=await env.collectVideosByCurrentApi("test",null,{});
  assert.equal(failed.complete,false);
  assert.deepEqual([...failed.failedShots],[11]);
  assert.match(failed.failureReason,/timeout/);
});
