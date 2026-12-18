window.editLab = function (api, channel) {
  const el = (id) => document.getElementById("es" + id);
  const status = (s) => (el("Status").textContent = s);
  const root = "/api/v1/cut/admin/edit-skills";
  const options = (field, pairs) =>
    el(field).replaceChildren(
      ...pairs.map(([id, label]) => new Option(label, id)),
    );
  const value = (id) => el(id).value;
  let data,
    current,
    saving = false;
  options(
    "Cat",
    ["口播", "带货", "Vlog", "混剪", "短剧", "自由"].map((c) => [c, c]),
  );
  const layers={common:"通用规则",software:"软件执行规则",plan:"用户方案"};
  let refs;
  function layerFields(){
    const layer=value("Layer"),plan=layer==="plan";
    for(const id of ["Channel","Cat","Mode","Minute","Edit","Enabled"])
      el(id).closest("label").hidden=!plan;
    el("Refs").replaceChildren();
    for(const rule of data.rules){
      if(rule.id===current.id || layer==="common" && rule.layer!=="common")continue;
      const label=document.createElement("label"),box=document.createElement("input");
      box.type="checkbox";box.checked=refs.has(rule.id);
      box.onchange=()=>box.checked?refs.add(rule.id):refs.delete(rule.id);
      label.append(box," "+layers[rule.layer]+" · "+rule.name+" v"+rule.version);
      el("Refs").append(label);
    }
    if(!el("Refs").childElementCount)el("Refs").textContent="暂无可引用规则";
  }
  el("Layer").onchange=()=>{refs.clear();layerFields()};
  el("Preview").onclick=async()=>{
    const id=current.id;
    try{
      const reply=await api(root+"?preview="+encodeURIComponent(id));
      if(current.id===id)el("Steps").textContent=reply.steps.map(v=>layers[v.layer]+" · "+v.name+" v"+v.version+"\n"+v.prompt).join("\n\n");
    }catch(e){el("Error").textContent=e.message}
  };
  function show(item) {
    current = item;
    el("Layer").value=item.layer||value("LayerFilter")||"plan";
    el("Layer").disabled=!!item.layer;
    el("Sort").value=item.sort??0;
    el("Vars").value=JSON.stringify(item.variables||{},null,2);
    el("Preview").disabled=!item.id;
    el("Steps").textContent="";
    refs=new Set(item.refs||[]);
    layerFields();
    for (const [field, key] of Object.entries({
      Channel: "channelId",
      Cat: "category",
      Mode: "soundMode",
      Name: "name",
      Minute: "pointsPerMinute",
      Edit: "editPoints",
      Desc: "summary",
      Prompt: "prompt",
    })) {
      el(field).value = item[key] ?? "";
    }
    el("Enabled").checked = !!item.enabled;
    el("Delete").disabled = !item.id;
    el("Title").textContent = item.id ? "编辑 · " + item.name+" v"+item.version : "新增剪辑 Skill";
    el("Error").textContent = "";
    el("Editor").showModal();
    el("Name").focus();
  }
  const fresh = () => ({
    channelId: value("Filter") === "*" ? "" : value("Filter"),
    category: "口播",
    enabled: false,
  });
  function filter() {
    if (!data) return;
    const query = value("Search").trim().toLowerCase();
    const all=[...data.rules,...data.skills];
    const rows = all.filter(x =>
      (!value("LayerFilter")||x.layer===value("LayerFilter"))&&
      (value("Filter") === "*" || x.channelId === value("Filter")) &&
      [x.name,x.summary,x.category,x.id].join(" ").toLowerCase().includes(query));
    el("Rows").replaceChildren();
    const text = (tag, content) => {
      const node = document.createElement(tag);
      node.textContent = content;
      return node;
    };
    const action = (name, fn) => {
      const b = text("button", name);
      b.className = "btn btn-ghost";
      b.onclick = () => { if (!saving) fn(); };
      return b;
    };
    const sounds = {local:"本机库", lx:"洛雪音乐", cloud:"画面分析"};
    for (const v of rows) {
      const row = document.createElement("article");
      const info = document.createElement("div");
      const badge = text("span", v.layer!=="plan"?"内部":v.enabled ? "展示中" : "已停用");
      badge.className = v.enabled ? "esOn" : "esOff";
      info.append(text("strong",v.name),badge,
        text("small",[layers[v.layer],"v"+v.version,"排序 "+v.sort,data.builtinIds?.includes(v.id) ? "内置" : "自定义",v.category,
          v.channelName || "通用", sounds[v.soundMode] || "全部声音"].join(" · ")),
        text("small",v.summary));
      const price = document.createElement("div");
      price.append(text("small","成片 "+(v.pointsPerMinute ?? "—")+" 分/分钟"),
        text("small","改片 "+(v.editPoints ?? "—")+" 分/次"));
      const ops = document.createElement("div");
      ops.append(action("编辑",()=>show(v)),action("复制",()=>show({...v,id:"",name:v.name+" 副本",enabled:false})));
      if(v.layer!=="plan")price.textContent="引用 "+(v.refs?.length||0)+" 条规则";
      row.append(info,price,ops);
      el("Rows").append(row);
    }
    status("显示 "+rows.length+" / "+all.length+" 条 · 价格仅展示");
    if (!rows.length) el("Rows").append(text("p","当前筛选没有方案，请选择全部渠道或清空搜索。"));
  }
  async function load(change, id) {
    if (saving) return;
    saving = true;
    el("Save").disabled = true;
    try {
      const next = await api(
        change ? root+"?draft=1" : root,
        change ? { method: "PUT", json: { rev: data.rev, ...change } } : {},
      );
      const entries = Object.entries(next.channels);
      const key = data ? value("Filter") : (channel && next.skills.some(v=>v.channelId===channel) ? channel : "*");
      data = next;
      options("Channel", [["", "通用"], ...entries]);
      options("Filter", [["*", "全部渠道"], ["", "通用"], ...entries]);
      el("Filter").value =
        key === "" || Object.hasOwn(next.channels, key) ? key : "*";
      if(id)el("LayerFilter").value=[...next.rules,...next.skills].find(x=>x.id===id)?.layer||"";
      if (id && value("Filter") !== "*")
        el("Filter").value =
          next.skills.find((x) => x.id === id)?.channelId ?? "*";
      if (change) {
        el("Editor").close();
        el("Search").value = "";
      }
      filter();
      if (change) status("草稿已保存 · 在配置发布中心发布后对新版客户端生效，旧版目录保持不变");
    } catch (e) {
      if (el("Editor").open) el("Error").textContent = e.message;
      else status(e.message);
    } finally {
      saving = false;
      el("Save").disabled = !data;
    }
  }
  el("LayerFilter").onchange=filter;
  el("Filter").onchange = filter;
  el("Search").oninput = filter;
  el("Refresh").onclick = () => load();
  el("Add").onclick = () => { if(data && !saving) show(fresh()); };
  el("Close").onclick = () => { if(!saving) el("Editor").close(); };
  el("Editor").oncancel = e => { if(saving) e.preventDefault(); };
  el("Delete").onclick = () => {
    if (current?.id && confirm("删除「" + current.name + "」？"))
      load({skills:data.skills.filter(v=>v.id!==current.id),rules:data.rules.filter(v=>v.id!==current.id)});
  };
  el("Form").onsubmit = (e) => {
    e.preventDefault();
    if (!current || !data || saving) return;
    const number = (id) => (value(id) === "" ? null : Number(value(id)));
    let variables;
    try {
      variables=JSON.parse(value("Vars")||"{}");
      if(!variables||Array.isArray(variables)||typeof variables!=="object"||Object.values(variables).some(v=>typeof v!=="string"))throw Error();
    } catch {el("Error").textContent="变量须为 JSON 对象，值为文本";return}
    const item = {
      ...current, layer:value("Layer"),sort:Number(value("Sort")),refs:[...refs],variables,
      id: current.id || "skill-" + crypto.randomUUID(),
      name: value("Name").trim(),
      category: value("Cat"),
      soundMode: value("Mode"),
      channelId: value("Channel"),
      summary: value("Desc"),
      prompt: value("Prompt"),
      enabled: el("Enabled").checked,
      pointsPerMinute: number("Minute"),
      editPoints: number("Edit"),
    };
    if(item.layer!=="plan")Object.assign(item,{channelId:"",soundMode:"",pointsPerMinute:null,editPoints:null});
    load({skill:item},item.id);
  };
  load();
};
