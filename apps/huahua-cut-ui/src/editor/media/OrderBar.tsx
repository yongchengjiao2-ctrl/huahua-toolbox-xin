// 素材栏右上的「视图」「排序」两个按钮。
import { ArrowDownWideNarrow, Check, LayoutGrid, LayoutList, Grid3x3 } from "lucide-react";
import { type ReactNode, useRef, useState } from "react";
import { Popover } from "@hh/ui";
import { SORTS } from "@/lib/mediaOrder";
import { MenuKeys } from "../ContextMenu";
import { useOrder, VIEWS } from "./order";

const ICONS = { big: <LayoutGrid />, small: <Grid3x3 />, list: <LayoutList /> };

function Drop({ label, title, icon, children }: { label: string; title: string; icon: ReactNode; children: ReactNode }) {
  const [open, setOpen] = useState(false), anchor = useRef<HTMLButtonElement>(null);
  return (
    <>
      <button type="button" ref={anchor} className={`ic${open ? " on" : ""}`} title={title} aria-label={title} aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen(!open)}>{icon}</button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} placement="bottom-end" className="menu-pop ord-pop">
        <MenuKeys label={label} onPick={() => setOpen(false)}>{children}</MenuKeys>
      </Popover>
    </>
  );
}
const Row = ({ on, name, icon, run }: { on: boolean; name: string; icon?: ReactNode; run: () => void }) => (
  <button type="button" role="menuitemradio" aria-checked={on} className={on ? "on" : ""} onClick={run}><span className="ord-tick">{on && <Check />}</span>{icon}{name}</button>
);

export function OrderBar() {
  const { view, sort, setView, setSort } = useOrder(), now = SORTS.find((s) => s.id === sort.key)!;
  return (
    <div className="ord">
      <Drop label="视图" title={`视图：${VIEWS.find((v) => v.id === view)!.name}`} icon={ICONS[view]}>
        {VIEWS.map((v) => <Row key={v.id} on={view === v.id} name={v.name} icon={ICONS[v.id]} run={() => setView(v.id)} />)}
      </Drop>
      <Drop label="排序" title={`排序：${now.name}，${now.ways[+sort.desc]}`} icon={<ArrowDownWideNarrow />}>
        {SORTS.map((s) => <Row key={s.id} on={sort.key === s.id} name={s.name} run={() => setSort({ ...sort, key: s.id })} />)}
        <hr />
        {[true, false].map((desc) => <Row key={String(desc)} on={sort.desc === desc} name={now.ways[+desc]} run={() => setSort({ ...sort, desc })} />)}
      </Drop>
    </div>
  );
}
