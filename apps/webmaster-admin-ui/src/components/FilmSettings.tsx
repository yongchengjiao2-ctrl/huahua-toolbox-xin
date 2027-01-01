/* 漫剧一键成片的上架与默认开关：存服务端，随 GET cut/dialog 的 film 下发给剪辑端。
 * 保存 PUT cut/admin/dialog {rev, film}，版本不一致时服务端返回 409，这里提示刷新，不覆盖别人的改动 */
import { useState } from "react";
import { Clapperboard, RefreshCw } from "lucide-react";
import { Button, Card, Chip, Switch, useToast } from "@hh/ui";
import { ApiError, request } from "@/api/client";
import { useConfirm } from "@/components/kit";
import { filmOptions, filmSwitches, type FilmOptions, type FilmSettings as Film } from "../../../../packages/dialog-skills";

const STEPS: [Exclude<keyof FilmOptions, "enabled">, string, string][] = [
  ["dedupe", "去重", "同一句话拍了几遍，只留一遍"],
  ["bilingual", "双语字幕", "关闭后只做中文字幕"],
  ["music", "音乐", "关闭后不加背景音乐"],
  ["sfx", "音效", "关闭后不加音效"],
  ["grade", "调色", "关闭后保留原片颜色"],
];

export function FilmSettings<T extends { rev: number; film?: Film }>({ rev, film, saved, reload }: { rev: number; film?: Film; saved: (next: T) => void; reload: () => void }) {
  const [draft, setDraft] = useState<Partial<FilmOptions>>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ text: string; stale: boolean }>();
  const [confirmNode, ask] = useConfirm();
  const toast = useToast();
  const live = filmOptions(film);
  const next = { ...live, ...draft };
  const dirty = filmSwitches.some((key) => next[key] !== live[key]);
  const set = (key: keyof FilmOptions, on: boolean) => {
    setError(undefined);
    setDraft((d) => ({ ...d, [key]: on }));
  };
  const save = async () => {
    if (busy || !dirty) return;
    if (live.enabled && !next.enabled && !(await ask({ title: "下架漫剧一键成片？", body: "保存后，剪辑端的技能列表不再显示它，直接发送指令也会被拒绝。用户已经生成的预览和草稿不受影响。", confirm: "确认下架", tone: "danger" }))) return;
    setBusy(true);
    setError(undefined);
    try {
      saved(await request<T>("/api/v1/cut/admin/dialog", { method: "PUT", json: { rev, film: { comic: next } } }));
      setDraft({});
      toast.show({ tone: "success", title: next.enabled ? "已保存，用户下次打开一键成片时生效" : "已下架漫剧一键成片" });
    } catch (e) {
      setError({ text: (e as Error).message, stale: e instanceof ApiError && e.status === 409 });
    } finally {
      setBusy(false);
    }
  };
  return (
    <Card
      padding="md"
      title="漫剧一键成片"
      icon={<Clapperboard />}
      actions={
        <>
          <Chip tone={live.enabled ? "success" : "neutral"} dot>
            {live.enabled ? "已上架" : "已下架"}
          </Chip>
          <Button variant="primary" loading={busy} disabled={!dirty} onClick={() => void save()}>
            保存设置
          </Button>
        </>
      }
    >
      <div className="film-settings">
        <Switch checked={next.enabled} disabled={busy} onChange={(on) => set("enabled", on)} label="在剪辑端上架" description="下架后剪辑端不显示，直接发指令也会被拒绝" />
        <fieldset disabled={busy || !next.enabled}>
          <legend>默认做哪些步骤</legend>
          {STEPS.map(([key, label, hint]) => (
            <Switch key={key} checked={next[key]} disabled={busy || !next.enabled} onChange={(on) => set(key, on)} label={label} description={hint} />
          ))}
        </fieldset>
        <p className="hh-muted">设置对 6.9.35 之后的剪辑端生效，更早的版本仍按全部开启处理。</p>
        {error && (
          <p role="alert" className="adm-error">
            {error.text}{" "}
            {error.stale && (
              <Button size="sm" variant="secondary" icon={<RefreshCw />} onClick={reload}>
                读取最新设置
              </Button>
            )}
          </p>
        )}
      </div>
      {confirmNode}
    </Card>
  );
}
