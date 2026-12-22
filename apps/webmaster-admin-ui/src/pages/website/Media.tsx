/* 音乐与影视：照搬旧版 app.js 渠道表单（洛雪音源、影视片源）与资源引用表。
 * 资源 GET webmaster/resources；渠道 GET portal/admin/overview，保存 PUT portal/admin/site-config {musicSources, filmSources}；
 * 409 带 impact 时列出影响，确认后带 X-Media-Impact 重试。只有站长能改渠道 */
import { useCallback, useEffect, useMemo, useState } from "react";
import { ArrowDown, ArrowUp, Film, Library, Music, Plus, RefreshCw, RotateCcw, Save, Trash2 } from "lucide-react";
import { Button, Card, Chip, Input, SearchInput, Select, Table, useToast, type Column } from "@hh/ui";
import { ApiError, request } from "@/api/client";
import { useConfirm } from "@/components/kit";
import { useAuth } from "@/store/auth";
import { useApp } from "@/store/app";

const MUSIC_IDS = "flower lx changqing grass huanyin huibq ikun juhe qdy sixyin".split(" ");
interface FilmRow {
  key: number;
  Name: string;
  Url: string;
  Kind: string;
}
interface Resource {
  resourceId: string;
  kind: string;
  name: string;
  origin: string;
  billing: string;
  impact: string;
  references: { appId: string; featureId: string; name: string; entryIds: string[] }[];
  skills?: { id: string; name: string; enabled?: boolean }[];
}
const BILLING: Record<string, string> = { free: "免费", tool: "工具权限", gateway: "云端报价" };
let seq = 1;

export function Media() {
  const role = useAuth((s) => s.role);
  const [rows, setRows] = useState<Resource[] | null>(null);
  const [status, setStatus] = useState("读取中…");
  const loadResources = useCallback(async () => {
    setRows(null);
    setStatus("读取中…");
    try {
      const data = await request<{ items: Resource[] }>("/api/v1/webmaster/resources");
      setRows(data.items || []);
      setStatus("");
    } catch (e) {
      setStatus((e as Error).message);
    }
  }, []);
  useEffect(() => {
    loadResources();
  }, [loadResources]);
  return (
    <>
      <Resources rows={rows} status={status} reload={loadResources} />
      {role === "super" && <ChannelsForm onSaved={loadResources} />}
    </>
  );
}

function Resources({ rows, status, reload }: { rows: Resource[] | null; status: string; reload: () => void }) {
  const goSub = useApp((s) => s.goSub);
  const [kind, setKind] = useState("");
  const [q, setQ] = useState("");
  const shown = useMemo(() => {
    const f = q.trim().toLowerCase();
    return (rows || []).filter((r) => (!kind || r.kind === kind) && JSON.stringify([r.resourceId, r.name, r.origin, r.references, r.skills]).toLowerCase().includes(f));
  }, [rows, kind, q]);
  const columns: Column<Resource>[] = [
    {
      key: "res",
      title: "资源 / 来源",
      render: (r) => (
        <>
          <b>{r.name}</b>
          <small className="u6-sub hh-mono">{r.resourceId}</small>
          <small className="u6-sub">{r.origin}</small>
        </>
      ),
    },
    {
      key: "bill",
      title: "计费方式",
      render: (r) => (
        <Chip size="sm" tone={r.billing === "free" ? "success" : r.billing === "gateway" ? "warning" : "info"}>
          {BILLING[r.billing] || r.billing}
        </Chip>
      ),
    },
    {
      key: "refs",
      title: "引用功能",
      render: (r) =>
        r.references.map((f) => (
          <div key={f.featureId + f.appId}>
            <button
              type="button"
              className="adm-linkbtn"
              onClick={() => {
                setKind("");
                setQ(f.featureId);
              }}
            >
              {f.name}
            </button>
            <small className="u6-sub hh-mono">{f.featureId}</small>
          </div>
        )),
    },
    {
      key: "impact",
      title: "停用检查",
      render: (r) => {
        const entries = [...new Set(r.references.flatMap((f) => f.entryIds))];
        return (
          <details>
            <summary>查看影响 · {r.references.length} 项功能</summary>
            <p>{r.impact}</p>
            <small>入口：{entries.join("、")}</small>
            {!!r.skills?.length && <small className="u6-sub">关联 Skill：{r.skills.map((s) => s.name + " · " + s.id + (s.enabled ? "" : "（已停用）")).join("、")}</small>}
          </details>
        );
      },
    },
  ];
  return (
    <Card
      padding="none"
      title="资源与功能引用"
      icon={<Library />}
      subtitle={rows ? `${shown.length} / ${rows.length} · 本地和洛雪免费，资源缺失时不会切换到云端。展开停用影响可核对入口与关联 Skill。` : status}
      actions={
        <>
          <Button size="sm" variant="ghost" onClick={() => goSub("website", "announcements")}>
            公告管理
          </Button>
          <Button size="sm" variant="secondary" icon={<RefreshCw />} onClick={reload}>
            刷新目录
          </Button>
        </>
      }
    >
      <div className="adm-toolbar">
        <Select
          aria-label="资源分类"
          value={kind}
          onChange={setKind}
          options={[
            { value: "", label: "全部分类" },
            { value: "music", label: "音乐" },
            { value: "sfx", label: "音效" },
            { value: "film", label: "影视" },
            { value: "asset", label: "素材" },
            { value: "template", label: "模板" },
          ]}
        />
        <SearchInput className="adm-toolbar__search" value={q} onChange={setQ} placeholder="资源、来源、功能、入口 ID 或 Skill" aria-label="搜索资源" />
      </div>
      <Table columns={columns} rows={shown} rowKey={(r) => r.resourceId} minWidth={860} maxHeight={460} loading={!rows} aria-label="资源与功能引用" empty={<p className="hh-muted u6-pad">{rows ? "没有匹配的资源，清空搜索或换一个分类。" : status}</p>} />
    </Card>
  );
}

function ChannelsForm({ onSaved }: { onSaved: () => void }) {
  const toast = useToast();
  const [confirmNode, ask] = useConfirm();
  const [music, setMusic] = useState<string[] | null>(null);
  const [films, setFilms] = useState<FilmRow[]>([]);
  const [dirty, setDirty] = useState(false);
  const [summary, setSummary] = useState("加载中…");
  const [busy, setBusy] = useState(false);
  const apply = (cfg: { musicSources: string; filmSources: string }) => {
    setMusic(cfg.musicSources.split(",").filter(Boolean));
    setFilms((JSON.parse(cfg.filmSources || "[]") as Omit<FilmRow, "key">[]).map((f) => ({ key: seq++, Name: f.Name || "", Url: f.Url || "", Kind: f.Kind || "cms" })));
    setDirty(false);
  };
  const load = useCallback(async () => {
    setSummary("加载中…");
    try {
      const data = await request<{ siteConfig: { musicSources: string; filmSources: string } }>("/api/v1/portal/admin/overview");
      apply(data.siteConfig);
      setSummary("已加载云端配置");
    } catch (e) {
      setSummary("加载失败，请刷新重试");
      toast.show({ tone: "danger", title: "渠道读取失败", description: (e as Error).message });
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(() => {
    load();
  }, [load]);
  const touch = () => {
    setDirty(true);
    setSummary("有未保存的修改");
  };
  const move = <T,>(list: T[], i: number, d: number) => {
    const next = [...list];
    next.splice(i + d, 0, next.splice(i, 1)[0]);
    return next;
  };
  const save = async () => {
    if (!music || !dirty) return;
    const list = films.map((f) => ({ Name: f.Name.trim(), Url: f.Url.trim(), Kind: f.Kind }));
    if (new Set(music).size !== music.length) return toast.show({ tone: "warning", title: "音源重复，请重新选择" });
    if (new Set(list.map((f) => f.Url)).size !== list.length) return toast.show({ tone: "warning", title: "片源接口重复" });
    if (list.some((f) => !f.Name || !/^https?:\/\//i.test(f.Url))) return toast.show({ tone: "warning", title: "请填写片源名称和以 http(s):// 开头的接口地址" });
    setBusy(true);
    setSummary("正在保存…");
    const send = (headers?: Record<string, string>) =>
      request<{ siteConfig: { musicSources: string; filmSources: string } }>("/api/v1/portal/admin/site-config", { headers, method: "PUT", json: { musicSources: music.join(","), filmSources: JSON.stringify(list) } });
    try {
      let data;
      try {
        data = await send();
      } catch (e) {
        const err = e as ApiError;
        const d = err.data as { impact?: { name: string; impact: string; references: { name: string; featureId: string }[] }[]; impactRevision?: string } | null;
        if (err.status !== 409 || !d?.impactRevision || !Array.isArray(d.impact)) throw err;
        const ok = await ask({
          title: "确认移除以下资源并保存？",
          body: d.impact.map((r) => r.name + " → " + r.references.map((f) => f.name + " (" + f.featureId + ")").join("、") + "\n" + r.impact).join("\n\n"),
          confirm: "确认移除并保存",
          tone: "danger",
        });
        if (!ok) {
          setSummary("已取消，原资源未变");
          return;
        }
        data = await send({ "X-Media-Impact": d.impactRevision });
      }
      onSaved();
      apply(data.siteConfig);
      setSummary("已保存到云端");
      toast.show({ tone: "success", title: "渠道已保存" });
    } catch (e) {
      setSummary("保存失败，请检查后重试");
      toast.show({ tone: "danger", title: "保存失败", description: (e as Error).message });
    } finally {
      setBusy(false);
    }
  };
  const tools = (i: number, len: number, onMove: (d: number) => void, onRemove: () => void) => (
    <div className="u6-rowtools">
      <Button size="sm" variant="ghost" icon={<ArrowUp />} aria-label="上移" disabled={i === 0} onClick={() => onMove(-1)} />
      <Button size="sm" variant="ghost" icon={<ArrowDown />} aria-label="下移" disabled={i === len - 1} onClick={() => onMove(1)} />
      <Button size="sm" variant="ghost" icon={<Trash2 />} disabled={len === 1} onClick={onRemove}>
        删除
      </Button>
    </div>
  );
  return (
    <>
      <div className="u6-split">
        <Card
          padding="md"
          title={`洛雪音乐 · ${music?.length ?? 0} 条`}
          icon={<Music />}
          subtitle="从播放器已安装的音源中选择。保存后，退出并重新打开洛雪即可应用。"
          actions={
            <Button
              size="sm"
              variant="secondary"
              icon={<Plus />}
              disabled={!music || music.length >= MUSIC_IDS.length}
              onClick={() => {
                const id = MUSIC_IDS.find((x) => !music!.includes(x));
                if (id) {
                  setMusic([...music!, id]);
                  touch();
                }
              }}
            >
              新增音源
            </Button>
          }
        >
          {(music || []).map((id, i) => (
            <div key={i + id} className="u6-chrow">
              <b className="hh-mono">{String(i + 1).padStart(2, "0")}</b>
              <Select
                aria-label="音源"
                value={id}
                onChange={(v) => {
                  setMusic(music!.map((x, j) => (j === i ? v : x)));
                  touch();
                }}
                options={MUSIC_IDS.map((x) => ({ value: x, label: x }))}
              />
              {tools(
                i,
                music!.length,
                (d) => {
                  setMusic(move(music!, i, d));
                  touch();
                },
                () => {
                  setMusic(music!.filter((_, j) => j !== i));
                  touch();
                },
              )}
            </div>
          ))}
        </Card>
        <Card
          padding="md"
          title={`花花影视 · ${films.length} 条`}
          icon={<Film />}
          subtitle="按优先顺序填写 CMS 接口，客户端只显示线路编号。"
          actions={
            <Button
              size="sm"
              variant="secondary"
              icon={<Plus />}
              disabled={!music || films.length >= 100}
              onClick={() => {
                setFilms([...films, { key: seq++, Name: "", Url: "", Kind: "cms" }]);
                touch();
              }}
            >
              新增片源
            </Button>
          }
        >
          {films.map((f, i) => (
            <div key={f.key} className="u6-chrow is-film">
              <b className="hh-mono">{String(i + 1).padStart(2, "0")}</b>
              <Input aria-label="片源名称" maxLength={160} placeholder="片源名称" value={f.Name} onChange={(e) => (setFilms(films.map((x) => (x.key === f.key ? { ...x, Name: e.target.value } : x))), touch())} />
              <Input aria-label="接口地址" type="url" placeholder="https://…" value={f.Url} onChange={(e) => (setFilms(films.map((x) => (x.key === f.key ? { ...x, Url: e.target.value } : x))), touch())} />
              <Select
                aria-label="接口格式"
                value={f.Kind}
                onChange={(v) => (setFilms(films.map((x) => (x.key === f.key ? { ...x, Kind: v } : x))), touch())}
                options={[
                  { value: "cms", label: "JSON" },
                  { value: "cms-xml", label: "XML" },
                ]}
              />
              {tools(
                i,
                films.length,
                (d) => {
                  setFilms(move(films, i, d));
                  touch();
                },
                () => {
                  setFilms(films.filter((x) => x.key !== f.key));
                  touch();
                },
              )}
            </div>
          ))}
        </Card>
      </div>
      <Card padding="sm" className="u6-savebar">
        <span role="status" className="hh-muted">
          {summary}
        </span>
        <Button variant="ghost" icon={<RotateCcw />} disabled={!dirty || busy} onClick={load}>
          撤销修改
        </Button>
        <Button variant="primary" icon={<Save />} disabled={!music || !dirty} loading={busy} onClick={save}>
          保存渠道
        </Button>
      </Card>
      {confirmNode}
    </>
  );
}
