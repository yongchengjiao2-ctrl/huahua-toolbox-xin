/* 密钥、存储、测试账号弹窗。密钥输入框只在弹窗打开时存在，保存或关闭后清空；已保存的密钥不会回显。 */
import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { Users } from "lucide-react";
import { Avatar, Button, Checkbox, Dialog, EmptyState, Field, Input, SearchInput } from "@hh/ui";
import { isConflict, soundApi, type SoundConfig, type Tester } from "@/lib/sound";

interface FormProps {
  title: string;
  description: string;
  onClose: () => void;
  ready: boolean;
  submit: () => Promise<void>;
  children: ReactNode;
}
function FormDialog({ title, description, onClose, ready, submit, children }: FormProps) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const go = async (e: FormEvent) => {
    e.preventDefault();
    if (!ready || busy) return;
    setBusy(true);
    setError("");
    try {
      await submit();
      onClose();
    } catch (err) {
      // 版本冲突由页面顶部的提示处理
      if (isConflict(err)) onClose();
      else setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open
      onClose={() => !busy && onClose()}
      closeOnMask={false}
      width={460}
      title={title}
      description={description}
      footer={
        <>
          <Button variant="ghost" disabled={busy} onClick={onClose}>
            取消
          </Button>
          <Button type="submit" form="snd-form" variant="primary" loading={busy} disabled={!ready}>
            保存
          </Button>
        </>
      }
    >
      <form id="snd-form" className="adm-form" autoComplete="off" onSubmit={go}>
        {children}
        {error && (
          <p className="adm-error" role="alert">
            没有保存：{error}
          </p>
        )}
      </form>
    </Dialog>
  );
}

const secret = { type: "password", autoComplete: "new-password", spellCheck: false, maxLength: 512 } as const;
const KEEP = "已保存，不改就留空";

export function KeyDialog({ open, ...p }: { open: boolean; config: SoundConfig; onClose: () => void; onSave: (model: string, apiKey: string) => Promise<void> }) {
  return open ? <KeyForm {...p} /> : null;
}
function KeyForm({ config, onClose, onSave }: { config: SoundConfig; onClose: () => void; onSave: (model: string, apiKey: string) => Promise<void> }) {
  const [model, setModel] = useState(config.model);
  const [key, setKey] = useState("");
  const m = model.trim();
  const k = key.trim();
  return (
    <FormDialog
      title="Seed Audio 接口"
      description="保存后看不到原文，要换就填新的。"
      onClose={onClose}
      ready={!!m && (!!k || (config.hasKey && m !== config.model))}
      submit={() => onSave(m, k)}
    >
      <Field label="API 密钥" hint="火山方舟控制台 → API Key 管理 → 创建">
        <Input {...secret} value={key} placeholder={config.hasKey ? KEEP : ""} onChange={(e) => setKey(e.target.value)} />
      </Field>
      <Field label="模型编号" hint="在火山方舟的模型详情页复制，要先点开通">
        <Input value={model} maxLength={128} spellCheck={false} placeholder="doubao-seed-audio-…" onChange={(e) => setModel(e.target.value)} />
      </Field>
    </FormDialog>
  );
}

export function StorageDialog({ open, ...p }: { open: boolean; config: SoundConfig; onClose: () => void; onSave: (bucket: string, accessKey: string, secretKey: string) => Promise<void> }) {
  return open ? <StorageForm {...p} /> : null;
}
function StorageForm({ config, onClose, onSave }: { config: SoundConfig; onClose: () => void; onSave: (bucket: string, accessKey: string, secretKey: string) => Promise<void> }) {
  const [bucket, setBucket] = useState(config.storage.bucket);
  const [ak, setAk] = useState("");
  const [sk, setSk] = useState("");
  const b = bucket.trim();
  const has = config.storage.hasKey;
  const bad = !!b && !/^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$/.test(b);
  // 两个密钥是一对，要换就一起换
  const half = !ak.trim() !== !sk.trim();
  return (
    <FormDialog
      title="视频临时存放"
      description="只放选中片段的无声画面，15 分钟后删除。"
      onClose={onClose}
      ready={!!b && !bad && !half && (!!ak.trim() || (has && b !== config.storage.bucket))}
      submit={() => onSave(b, ak.trim(), sk.trim())}
    >
      <Field label="桶名" hint="火山引擎对象存储：地域选北京，权限选私有" error={bad && "只能用小写字母、数字和短横线，3–63 个字"}>
        <Input value={bucket} maxLength={63} spellCheck={false} onChange={(e) => setBucket(e.target.value)} />
      </Field>
      <Field label="访问密钥 Access Key ID" hint="火山引擎控制台右上角头像 → API 访问密钥">
        <Input {...secret} value={ak} placeholder={has ? KEEP : ""} onChange={(e) => setAk(e.target.value)} />
      </Field>
      <Field label="私有密钥 Secret Access Key" error={half && "两个密钥要一起填"}>
        <Input {...secret} value={sk} placeholder={has ? KEEP : ""} onChange={(e) => setSk(e.target.value)} />
      </Field>
    </FormDialog>
  );
}

export function TesterDialog({ open, ...p }: { open: boolean; selected: Tester[]; onClose: () => void; onSave: (v: Tester[]) => void }) {
  return open ? <TesterForm {...p} /> : null;
}
function TesterForm({ selected, onClose, onSave }: { selected: Tester[]; onClose: () => void; onSave: (v: Tester[]) => void }) {
  const [q, setQ] = useState("");
  const [sel, setSel] = useState(selected);
  const [found, setFound] = useState<Tester[] | null>(null);
  const [error, setError] = useState("");
  const term = q.trim();
  useEffect(() => {
    let live = true;
    setError("");
    const t = setTimeout(
      () =>
        soundApi.users(term).then(
          (r) => live && setFound(r),
          (e) => live && (setFound([]), setError((e as Error).message)),
        ),
      term ? 250 : 0,
    );
    return () => {
      live = false;
      clearTimeout(t);
    };
  }, [term]);
  // 没搜索时，已选的排在最前面
  const rows = term || !found ? found || [] : [...selected, ...found.filter((u) => !selected.some((s) => s.id === u.id))];
  const name = (u: Tester) => u.displayName || u.username || u.id;
  return (
    <Dialog
      open
      onClose={onClose}
      width={460}
      title="选测试账号"
      description="选好后还要点「保存并生效」。"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            取消
          </Button>
          <Button variant="primary" onClick={() => onSave(sel)}>
            选好了（{sel.length}）
          </Button>
        </>
      }
    >
      <SearchInput value={q} onChange={setQ} placeholder="账号、昵称或 ID" aria-label="搜索账号" />
      <div className="snd-userlist">
        {rows.map((u) => (
          <div key={u.id} className="snd-user">
            <Checkbox
              checked={sel.some((x) => x.id === u.id)}
              onChange={(on) => setSel(on ? [...sel, u] : sel.filter((x) => x.id !== u.id))}
              label={
                <span className="snd-user__who">
                  <Avatar name={name(u)} size={26} />
                  {name(u)}
                </span>
              }
            />
            <small>@{u.username}</small>
          </div>
        ))}
        {!rows.length &&
          (found ? (
            <EmptyState size="sm" icon={<Users />} title={error ? "账号读取失败" : "没有找到"} reason={error || "换个关键词试试。"} actions={null} />
          ) : (
            <p className="hh-muted">正在读取…</p>
          ))}
      </div>
    </Dialog>
  );
}
