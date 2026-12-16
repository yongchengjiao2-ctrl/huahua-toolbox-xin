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
    status(item.id ? "" : "新方案，保存后生效");
  }
  const fresh = () => ({
    channelId: value("Filter") === "*" ? "" : value("Filter"),
    category: "口播",
    enabled: false,
  });
  function filter(id) {
    const rows = data.skills.filter(
      (x) => value("Filter") === "*" || x.channelId === value("Filter"),
    );
    options(
      "List",
      rows.map((x) => [
        x.id,
        (x.enabled ? "" : "[停用] ") + x.category + " · " + x.name,
      ]),
    );
    if (rows.some((x) => x.id === id)) el("List").value = id;
    show(rows.find((x) => x.id === value("List")) || fresh());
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
      const key = data ? value("Filter") : (channel ?? "*");
      data = next;
      options("Channel", [["", "通用"], ...entries]);
      options("Filter", [["*", "全部渠道"], ["", "通用"], ...entries]);
      el("Filter").value =
        key === "" || Object.hasOwn(next.channels, key) ? key : "*";
      if (id && value("Filter") !== "*")
        el("Filter").value =
          next.skills.find((x) => x.id === id)?.channelId ?? "*";
      filter(id);
      status(
        skills
          ? "已保存 · 请在剪辑端刷新目录"
          : "共 " + next.skills.length + " 个方案 · 计费锁定",
      );
    } catch (e) {
      status(e.message);
    } finally {
      saving = false;
      el("Save").disabled = !data;
    }
  }
  el("Filter").onchange = () => data && filter();
  el("List").onchange = () => data && filter(value("List"));
  el("Refresh").onclick = () => load();
  el("Add").onclick = () => {
    if (!data) return;
    el("List").selectedIndex = -1;
    show(fresh());
    el("Name").focus();
  };
  el("Copy").onclick = () => {
    if (!current) return;
    el("List").selectedIndex = -1;
    show({ ...current, id: "", name: current.name + " 副本", enabled: false });
  };
  el("Delete").onclick = () => {
    if (current?.id && confirm("删除「" + current.name + "」？"))
      load(data.skills.filter((v) => v.id !== current.id));
  };
  el("Form").onsubmit = (e) => {
    e.preventDefault();
    if (!current || !data || saving) return;
    const number = (id) => (value(id) === "" ? null : Number(value(id)));
    const item = {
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
