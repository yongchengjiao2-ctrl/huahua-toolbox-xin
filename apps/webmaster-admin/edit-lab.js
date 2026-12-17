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
  function show(item) {
    current = item;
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
    el("Title").textContent = item.id ? "编辑 · " + item.name : "新增剪辑 Skill";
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
    const rows = data.skills.filter(x =>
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
      const badge = text("span", v.enabled ? "展示中" : "已停用");
      badge.className = v.enabled ? "esOn" : "esOff";
      info.append(text("strong",v.name),badge,
        text("small",[data.builtinIds?.includes(v.id) ? "内置" : "自定义",v.category,
          v.channelName || "通用", sounds[v.soundMode] || "全部声音"].join(" · ")),
        text("small",v.summary));
      const price = document.createElement("div");
      price.append(text("small","成片 "+(v.pointsPerMinute ?? "—")+" 分/分钟"),
        text("small","改片 "+(v.editPoints ?? "—")+" 分/次"));
      const ops = document.createElement("div");
      ops.append(action("编辑",()=>show(v)),action("复制",()=>show({...v,id:"",name:v.name+" 副本",enabled:false})));
      row.append(info,price,ops);
      el("Rows").append(row);
    }
    status("显示 "+rows.length+" / "+data.skills.length+" 条 · 价格仅展示");
    if (!rows.length) el("Rows").append(text("p","当前筛选没有方案，请选择全部渠道或清空搜索。"));
  }
  async function load(skills, id) {
    if (saving) return;
    saving = true;
    el("Save").disabled = true;
    try {
      const next = await api(
        root,
        skills ? { method: "PUT", json: { rev: data.rev, skills } } : {},
      );
      const entries = Object.entries(next.channels);
      const key = data ? value("Filter") : (channel && next.skills.some(v=>v.channelId===channel) ? channel : "*");
      data = next;
      options("Channel", [["", "通用"], ...entries]);
      options("Filter", [["*", "全部渠道"], ["", "通用"], ...entries]);
      el("Filter").value =
        key === "" || Object.hasOwn(next.channels, key) ? key : "*";
      if (id && value("Filter") !== "*")
        el("Filter").value =
          next.skills.find((x) => x.id === id)?.channelId ?? "*";
      if (skills) {
        el("Editor").close();
        el("Search").value = "";
      }
      filter();
      if (skills) status("已保存 · 请在剪辑端刷新目录");
    } catch (e) {
      if (el("Editor").open) el("Error").textContent = e.message;
      else status(e.message);
    } finally {
      saving = false;
      el("Save").disabled = !data;
    }
  }
  el("Filter").onchange = filter;
  el("Search").oninput = filter;
  el("Refresh").onclick = () => load();
  el("Add").onclick = () => { if(data && !saving) show(fresh()); };
  el("Close").onclick = () => { if(!saving) el("Editor").close(); };
  el("Editor").oncancel = e => { if(saving) e.preventDefault(); };
  el("Delete").onclick = () => {
    if (current?.id && confirm("删除「" + current.name + "」？"))
      load(data.skills.filter((v) => v.id !== current.id));
  };
  el("Form").onsubmit = (e) => {
    e.preventDefault();
    if (!current || !data || saving) return;
    const number = (id) => (value(id) === "" ? null : Number(value(id)));
    const item = {
      serviceIds: current.serviceIds,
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
    load(
      current.id
        ? data.skills.map((v) => (v.id === item.id ? item : v))
        : [...data.skills, item],
      item.id,
    );
  };
  load();
};
