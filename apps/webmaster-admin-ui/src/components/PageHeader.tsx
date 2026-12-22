import { useRef, useState, type ReactNode } from "react";
import { AlertTriangle, Bell, CheckCircle2, Info, Menu as MenuIcon } from "lucide-react";
import { Badge, Button, IconButton, Popover } from "@hh/ui";
import { useApp } from "@/store/app";
import { legacyUrl } from "@/nav";

/** 旧版 maintenanceItems.targetTab → 旧版 hash（targetTab 本身就是旧版 tab 名） */
const SEVERITY = { urgent: AlertTriangle, warning: AlertTriangle, info: Info } as Record<string, typeof Info>;

/** 页头：标题、副标题、操作区（时间范围、导出），右侧固定通知按钮 */
export function PageHeader({ title, subtitle, actions }: { title: ReactNode; subtitle?: ReactNode; actions?: ReactNode }) {
  const { setNavOpen, dashboard } = useApp();
  const items = dashboard?.maintenanceItems || [];
  const [open, setOpen] = useState(false);
  const bell = useRef<HTMLButtonElement>(null);
  return (
    <header className="adm-head">
      <IconButton className="adm-head__menu" label="展开导航" icon={<MenuIcon />} onClick={() => setNavOpen(true)} />
      <div className="adm-head__title">
        <h1>{title}</h1>
        {subtitle && <div className="adm-head__sub">{subtitle}</div>}
      </div>
      <div className="adm-head__actions">
        {actions}
        <span className="adm-bell">
          <IconButton ref={bell} label={items.length ? `通知 · ${items.length} 条提醒` : "通知"} icon={<Bell />} variant="secondary" onClick={() => setOpen(!open)} aria-expanded={open} />
          {items.length > 0 && <Badge className="adm-bell__badge" count={items.length} tone="warning" />}
        </span>
        <Popover open={open} onClose={() => setOpen(false)} anchor={bell} placement="bottom-end" className="adm-notice" role="dialog">
          <div className="adm-notice__head">
            <b>系统提醒</b>
            <small>来自 /webmaster/dashboard · maintenanceItems</small>
          </div>
          {items.length === 0 ? (
            <div className="adm-notice__empty">
              <CheckCircle2 /> 当前没有需要处理的配置提醒
            </div>
          ) : (
            <ul className="adm-notice__list">
              {items.map((m) => {
                const Icon = SEVERITY[m.severity] || Info;
                return (
                  <li key={m.id} className={"is-" + m.severity}>
                    <Icon />
                    <div>
                      <b>
                        {m.title}
                        {m.metricBadge && <span className="adm-notice__metric">{m.metricBadge}</span>}
                      </b>
                      <p>{m.detail}</p>
                    </div>
                    {m.targetTab && (
                      <Button size="sm" variant="ghost" onClick={() => location.assign(legacyUrl(m.targetTab))}>
                        {m.actionLabel || "去处理"}（旧版）
                      </Button>
                    )}
                  </li>
                );
              })}
            </ul>
          )}
        </Popover>
      </div>
    </header>
  );
}
