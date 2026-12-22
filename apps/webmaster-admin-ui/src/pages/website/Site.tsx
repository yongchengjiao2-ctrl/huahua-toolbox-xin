/* 网站与版本：照搬旧版 app.js 第 5 节。一致性核对 version-status；网站配置 portal/admin/overview + site-config；
 * 发布新版本 site-admin/releases/upload（预览确认）；已发布版本 site-admin/releases。防刷设置移到「系统与审计 → 登录与注册」 */
import { useCallback, useEffect, useRef, useState } from "react";
import { CheckCircle2, Globe, PackagePlus, RefreshCw, Save, ShieldCheck, Upload } from "lucide-react";
import { Button, Card, Checkbox, Chip, Dialog, EmptyState, Input, Select, Table, Textarea, useToast, type Column } from "@hh/ui";
import { request } from "@/api/client";
import { KV } from "@/components/kit";
import { fmtTime } from "@/lib/format";
import { useAuth } from "@/store/auth";
import { useApp } from "@/store/app";

interface Version {
  Server: string;
  Client?: string;
  Website?: string;
  Update?: string;
  File: string;
  Bytes: number;
  SHA256?: string;
  Notes?: string;
  Mode?: string;
  Config: number;
  Plans: number;
  Pilot?: boolean;
  Legacy?: boolean;
  Issues: string[];
}
interface Release {
  id?: string;
  version: string;
  channel: string;
  fileName: string;
  sizeBytes: number;
  sha256?: string;
  downloadCount?: number;
  isActive?: boolean;
  publishedAt?: string;
}
export function fmtBytes(bytes: number) {
  const b = Number(bytes || 0);
  if (b <= 0) return "0 B";
  if (b >= 1024 * 1024) return (b / (1024 * 1024)).toFixed(2) + " MB";
  return Math.max(1, Math.round(b / 1024)) + " KB";
}

export function Site() {
  const role = useAuth((s) => s.role);
  const [releases, setReleases] = useState<Release[] | null>(null);
  const loadReleases = useCallback(async () => {
    const res = await request<{ items?: Release[]; releases?: Release[] }>("/api/v1/site-admin/releases").catch(() => ({ items: [] as Release[] }));
    setReleases(res.items || (res as { releases?: Release[] }).releases || []);
  }, []);
  useEffect(() => {
    loadReleases();
  }, [loadReleases]);
  return (
    <>
      <VersionCheck />
      <div className={role === "super" ? "u6-split" : ""}>
        {role === "super" && <SiteConfig />}
        <PublishRelease current={releases} onDone={loadReleases} />
      </div>
      <ReleaseTable rows={releases} />
    </>
  );
}

function VersionCheck() {
  const [v, setV] = useState<Version | null>(null);
  const [msg, setMsg] = useState("正在核对正式安装包和配置快照…");
  const check = useCallback(async () => {
    setMsg("正在核对正式安装包和配置快照…");
    try {
      setV(await request<Version>("/api/v1/webmaster/version-status"));
      setMsg("");
    } catch (e) {
      setV(null);
      setMsg("无法核对版本 · " + (e as Error).message);
    }
  }, []);
  useEffect(() => {
    check();
  }, [check]);
  return (
    <Card
      padding="md"
      title="正式版一致性核对"
      icon={<ShieldCheck />}
      subtitle="服务端、安装包和配置独立编号"
      actions={
        <Button size="sm" variant="secondary" icon={<RefreshCw />} onClick={check}>
          重新核对
        </Button>
      }
    >
      {!v ? (
        <p role="status" className={msg.startsWith("无法") ? "adm-error" : "hh-muted"}>
          {msg}
        </p>
      ) : (
        <div className="u6-version">
          <KV
            rows={[
              ["服务端构建", v.Server],
              ["客户端正式版", v.Client || "未发布"],
              ["剪辑配置", `#${v.Config} · ${v.Legacy ? "旧目录" : v.Plans + " 个方案"}${v.Pilot ? " · 灰度中" : ""}`],
              ["官网", v.Website || "不可用"],
              ["更新检查", v.Update || "不可用"],
              ["安装包", `${v.File} · ${v.Bytes} 字节`],
              ["SHA-256", <code key="sha">{v.SHA256 || "未知"}</code>],
              ["变更记录", v.Notes || "未填写"],
            ]}
          />
          <div className="u6-issues" role="status">
            {v.Issues?.length ? (
              v.Issues.map((i) => (
                <p key={i} className="u6-callout is-danger" role="alert">
                  {i}
                </p>
              ))
            ) : (
              <Chip tone="success" icon={<CheckCircle2 />}>
                清单一致
              </Chip>
            )}
            <p className="hh-muted">{v.Mode === "cdn_redirect" ? "CDN 仅核对清单，下载端校验文件。" : "本地托管文件按实际字节核对。"}</p>
          </div>
        </div>
      )}
    </Card>
  );
}

function SiteConfig() {
  const toast = useToast();
  const { loadBadges, goSub } = useApp();
  const [f, setF] = useState<Record<string, string | boolean> | null>(null);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    request<{ siteConfig?: Record<string, unknown> }>("/api/v1/portal/admin/overview")
      .then((ov) => {
        const sc = ov.siteConfig || {};
        setF({
          siteName: (sc.siteName as string) || "",
          regionTag: (sc.regionTag as string) || "",
          subtitle: (sc.subtitle as string) || "",
          downloadWinUrl: (sc.downloadWinUrl as string) || "",
          downloadMacUrl: (sc.downloadMacUrl as string) || "",
          allowFreeRegister: !!sc.allowFreeRegister,
        });
      })
      .catch((e) => setErr((e as Error).message));
  }, []);
  const save = async () => {
    if (!f) return;
    setBusy(true);
    try {
      await request("/api/v1/portal/admin/site-config", {
        method: "PUT",
        json: {
          siteName: String(f.siteName).trim(),
          regionTag: String(f.regionTag).trim(),
          subtitle: String(f.subtitle).trim(),
          downloadWinUrl: String(f.downloadWinUrl).trim(),
          downloadMacUrl: String(f.downloadMacUrl).trim(),
          allowFreeRegister: !!f.allowFreeRegister,
        },
      });
      toast.show({ tone: "success", title: "已保存" });
      loadBadges();
    } catch (e) {
      toast.show({ tone: "danger", title: "保存失败", description: (e as Error).message });
    } finally {
      setBusy(false);
    }
  };
  const input = (k: string, label: string, wide = false) => (
    <label className={"u6-field" + (wide ? " is-wide" : "")}>
      <span>{label}</span>
      <Input value={String(f![k])} onChange={(e) => setF({ ...f!, [k]: e.target.value })} />
    </label>
  );
  return (
    <Card
      padding="md"
      title="网站"
      icon={<Globe />}
      actions={
        <Button size="sm" variant="secondary" icon={<Save />} onClick={save} loading={busy} disabled={!f}>
          保存
        </Button>
      }
    >
      {err ? (
        <p className="adm-error">读取失败：{err}</p>
      ) : !f ? (
        <p className="hh-muted">正在读取…</p>
      ) : (
        <>
          <div className="u6-form2">
            {input("siteName", "网站名称")}
            {input("regionTag", "节点标签")}
            {input("subtitle", "副标题", true)}
            {input("downloadWinUrl", "Windows 下载地址")}
            {input("downloadMacUrl", "macOS 下载地址")}
          </div>
          <div className="u6-row">
            <Checkbox checked={!!f.allowFreeRegister} onChange={(v) => setF({ ...f, allowFreeRegister: v })} label="开放注册" />
            <Button size="sm" variant="ghost" onClick={() => goSub("website", "media")}>
              配置音乐与影视渠道
            </Button>
          </div>
        </>
      )}
    </Card>
  );
}

function PublishRelease({ current, onDone }: { current: Release[] | null; onDone: () => Promise<void> }) {
  const toast = useToast();
  const loadBadges = useApp((s) => s.loadBadges);
  const [version, setVersion] = useState("");
  const [channel, setChannel] = useState("stable");
  const [notes, setNotes] = useState("");
  const [mandatory, setMandatory] = useState(false);
  const [login, setLogin] = useState(false);
  const [file, setFile] = useState<File | null>(null);
  const [review, setReview] = useState<{ fd: FormData; valid: boolean; rows: [string, string][] } | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const fileRef = useRef<HTMLInputElement>(null);
  const open = () => {
    if (!file) return toast.show({ tone: "warning", title: "请选择安装包" });
    if (!version.trim()) return toast.show({ tone: "warning", title: "请填写版本号" });
    // FormData 字段与顺序与旧版 uploadReleasePackage 相同
    const fd = new FormData();
    fd.append("file", file, file.name);
    fd.append("version", version.trim());
    fd.append("channel", channel);
    fd.append("releaseNotes", notes.trim());
    fd.append("mandatory", String(mandatory));
    fd.append("requireLoginToDownload", String(login));
    const v = version.trim();
    const cur = current?.find((r) => r.isActive && r.channel === channel);
    // eslint-disable-next-line no-control-regex
    const valid = !/[\\/:*?"<>|\x00-\x1f]/.test(v) && !v.includes("..") && v !== "." && new TextEncoder().encode(v).length <= 64 && file.size > 0 && /[.](exe|zip|msi|dmg)$/i.test(file.name);
    setErr("");
    setReview({
      fd,
      valid,
      rows: [
        ["发布通道", channel === "stable" ? "正式版" : "测试版"],
        ["当前版本", cur?.version || "未记录"],
        ["新版本", v],
        ["安装包", file.name + " · " + fmtBytes(file.size)],
        ["强制更新", mandatory ? "是" : "否"],
        ["登录后下载", login ? "是" : "否"],
        ["更新说明", notes.trim() || "未填写"],
      ],
    });
  };
  const publish = async () => {
    if (!review?.valid) return;
    setBusy(true);
    try {
      await request("/api/v1/site-admin/releases/upload", { method: "POST", body: review.fd });
      setFile(null);
      if (fileRef.current) fileRef.current.value = "";
      setReview(null);
      toast.show({ tone: "success", title: "上传成功，新版本已生效" });
      await Promise.all([onDone(), loadBadges()]);
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Card
      padding="md"
      title="发布新版本"
      icon={<PackagePlus />}
      actions={
        <Button size="sm" variant="primary" icon={<Upload />} onClick={open}>
          发布预览
        </Button>
      }
    >
      <div className="u6-form2">
        <label className="u6-field">
          <span>版本号</span>
          <Input value={version} onChange={(e) => setVersion(e.target.value)} placeholder="如 6.9.8" />
        </label>
        <label className="u6-field">
          <span>通道</span>
          <Select
            value={channel}
            onChange={setChannel}
            options={[
              { value: "stable", label: "正式版" },
              { value: "beta", label: "测试版" },
            ]}
          />
        </label>
        <label className="u6-field is-wide">
          <span>安装包（.exe / .zip / .dmg / .msi）</span>
          <input ref={fileRef} type="file" className="u6-file" accept=".exe,.zip,.dmg,.msi" onChange={(e) => setFile(e.target.files?.[0] || null)} />
        </label>
        <label className="u6-field is-wide">
          <span>更新说明</span>
          <Textarea rows={2} value={notes} onChange={(e) => setNotes(e.target.value)} />
        </label>
      </div>
      <div className="u6-row">
        <Checkbox checked={mandatory} onChange={setMandatory} label="强制更新" />
        <Checkbox checked={login} onChange={setLogin} label="下载需登录" />
      </div>
      <Dialog
        open={!!review}
        onClose={() => !busy && setReview(null)}
        title="发布预览"
        description={review?.valid ? "确认后上传并立即生效，服务端将校验安装包。" : "请检查版本号及文件格式，安装包不能为空。"}
        width={520}
        footer={
          <>
            {err && <span className="adm-error u6-grow">{err}</span>}
            <Button variant="ghost" onClick={() => setReview(null)} disabled={busy}>
              {review?.valid ? "取消" : "返回修改"}
            </Button>
            {review?.valid && (
              <Button variant="primary" onClick={publish} loading={busy}>
                确认发布
              </Button>
            )}
          </>
        }
      >
        {review && <KV rows={review.rows} />}
      </Dialog>
    </Card>
  );
}

function ReleaseTable({ rows }: { rows: Release[] | null }) {
  const columns: Column<Release>[] = [
    {
      key: "v",
      title: "版本",
      render: (r) => (
        <>
          <b>v{r.version}</b> <Chip size="sm">{r.channel === "stable" ? "正式版" : r.channel === "beta" ? "测试版" : r.channel}</Chip>
        </>
      ),
    },
    { key: "file", title: "文件", render: (r) => `${r.fileName}（${fmtBytes(r.sizeBytes)}）` },
    { key: "sha", title: "SHA-256", mono: true, render: (r) => (r.sha256 ? <span title={r.sha256}>{r.sha256.slice(0, 16)}…</span> : "未计算") },
    { key: "dl", title: "下载", mono: true, render: (r) => r.downloadCount || 0 },
    { key: "at", title: "发布时间", muted: true, render: (r) => fmtTime(r.publishedAt) },
    {
      key: "st",
      title: "状态",
      render: (r) => (
        <Chip size="sm" dot tone={r.isActive ? "success" : "neutral"}>
          {r.isActive ? "线上生效" : "历史归档"}
        </Chip>
      ),
    },
  ];
  return (
    <Card padding="none" title="已发布版本">
      <Table
        columns={columns}
        rows={rows || []}
        rowKey={(r, i) => (r.id || r.version) + i}
        minWidth={760}
        loading={!rows}
        aria-label="已发布版本"
        empty={<EmptyState size="sm" icon={<PackagePlus />} title="还没有上传安装包" reason="在上方「发布新版本」选择安装包并预览确认，发布后客户端检查更新即可拿到。" actions={<span className="hh-muted">支持 .exe / .zip / .dmg / .msi</span>} />}
      />
    </Card>
  );
}
