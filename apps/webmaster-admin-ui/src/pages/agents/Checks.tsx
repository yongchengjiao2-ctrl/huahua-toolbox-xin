/* 检查一个 Skill：变量、长度、工具、模型、价格。服务器只读配置，不调用模型 */
import { useEffect, useState } from "react";
import { Button, Chip, Dialog } from "@hh/ui";
import { checkSkill, type Check } from "./data";

const LEVEL = { ok: { label: "通过", tone: "success" }, warn: { label: "请留意", tone: "warning" }, fail: { label: "要处理", tone: "danger" } } as const;

export function CheckList({ items }: { items: Check[] }) {
  return (
    <ul className="ag-checks">
      {items.map((c) => (
        <li key={c.key}>
          <span>
            <Chip size="sm" tone={LEVEL[c.level].tone}>
              {LEVEL[c.level].label}
            </Chip>
          </span>
          <b>{c.label}</b>
          <span>{c.detail}</span>
        </li>
      ))}
    </ul>
  );
}

export function useCheck(id: string) {
  const [items, setItems] = useState<Check[] | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    if (!id) return;
    let off = false;
    setItems(null);
    setError("");
    checkSkill(id).then(
      (v) => !off && setItems(v),
      (e) => !off && setError((e as Error).message),
    );
    return () => {
      off = true;
    };
  }, [id]);
  return { items, error };
}

export function CheckDialog({ id, name, close }: { id: string; name: string; close: () => void }) {
  const { items, error } = useCheck(id);
  return (
    <Dialog
      open
      onClose={close}
      title={`检查「${name}」`}
      description="检查已保存的草稿。不调用模型，不扣费。"
      width={620}
      footer={
        <Button variant="secondary" onClick={close}>
          关闭
        </Button>
      }
    >
      {error ? <p className="adm-error">{error}</p> : items ? <CheckList items={items} /> : <p className="hh-muted">正在检查…</p>}
    </Dialog>
  );
}
