import { useEffect, useId, useMemo, useRef, useState, type HTMLAttributes, type KeyboardEvent, type MouseEvent, type ReactNode } from "react";
import { CornerDownLeft, Search } from "lucide-react";
import { cx, useControllable, useEscape, useFocusTrap } from "../lib";
import { Portal } from "./Theme";
import { Badge, type Tone } from "./Chip";

/* ------------------------------------------------------------------ Logo / Avatar */

export interface LogoProps {
  size?: number;
  /** 产品名，如「花花站长后台」 */
  name?: ReactNode;
  /** 名称下的小字，如「正式运营 · v6.9.21」 */
  subtitle?: ReactNode;
  className?: string;
}

/** 小猫 logo（圆角方图）和大猫脸。图片随包打包，离线可用 */
export const LOGO_URL = new URL("../assets/huahua-logo-128.png", import.meta.url).href;
export const CAT_FACE_URL = new URL("../assets/huahua-face-cut-256.png", import.meta.url).href;

/** 品牌位：小猫图片，可带产品名 */
export function Logo({ size = 28, name, subtitle, className }: LogoProps) {
  const mark = (
    <img className="hh-logo__mark" src={LOGO_URL} alt={name ? "" : "花花"} width={size} height={size} draggable={false} style={{ width: size, height: size, borderRadius: Math.round(size * 0.27) }} />
  );
  if (!name) return <span className={cx("hh-logo", className)}>{mark}</span>;
  return (
    <span className={cx("hh-logo", className)}>
      {mark}
      <span className="hh-logo__text">
        <b>{name}</b>
        {subtitle && <small>{subtitle}</small>}
      </span>
    </span>
  );
}

/** 大猫脸：只用在首页空状态和新建向导 */
export function CatFace({ size = 96, className }: { size?: number; className?: string }) {
  return <img className={cx("hh-catface", className)} src={CAT_FACE_URL} alt="" width={size} height={size} draggable={false} />;
}

export interface AvatarProps {
  /** 显示名称，取第一个字作字标 */
  name: string;
  src?: string;
  size?: number;
  tone?: Tone;
  className?: string;
}

const avatarTones: Tone[] = ["accent", "info", "success", "warning"];

export function Avatar({ name, src, size = 30, tone, className }: AvatarProps) {
  const t = tone ?? avatarTones[[...name].reduce((a, c) => a + c.charCodeAt(0), 0) % avatarTones.length];
  const ch = [...name.trim()][0] ?? "?";
  return (
    <span className={cx("hh-avatar", `hh-tone--${t}`, className)} style={{ width: size, height: size, fontSize: Math.round(size * 0.42) }} title={name} aria-label={name} role="img">
      {src ? <img src={src} alt="" /> : ch.toUpperCase()}
    </span>
  );
}

/* ------------------------------------------------------------------ Sidebar / NavItem */

export interface SidebarProps extends HTMLAttributes<HTMLElement> {
  /** 顶部品牌区，一般放 <Logo name=… /> */
  brand?: ReactNode;
  /** 品牌下方，一般放全局搜索入口 */
  search?: ReactNode;
  /** 底部，一般放当前账号 */
  footer?: ReactNode;
  width?: number;
  "aria-label"?: string;
}

/** 侧边导航：上下方向键在导航项间移动 */
export function Sidebar({ brand, search, footer, width = 236, className, children, style, ...rest }: SidebarProps) {
  const onKey = (e: KeyboardEvent<HTMLElement>) => {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    const items = Array.from(e.currentTarget.querySelectorAll<HTMLElement>(".hh-nav-item:not([aria-disabled=true])"));
    const i = items.indexOf(document.activeElement as HTMLElement);
    if (i < 0) return;
    e.preventDefault();
    items[(i + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length]?.focus();
  };
  return (
    <aside className={cx("hh-sidebar", className)} style={{ width, ...style }} {...rest}>
      {brand && <div className="hh-sidebar__brand">{brand}</div>}
      {search && <div className="hh-sidebar__search">{search}</div>}
      <nav className="hh-sidebar__nav" aria-label={rest["aria-label"] ?? "主导航"} onKeyDown={onKey}>
        {children}
      </nav>
      {footer && <div className="hh-sidebar__foot">{footer}</div>}
    </aside>
  );
}

export function NavGroup({ title, children }: { title?: ReactNode; children: ReactNode }) {
  const id = useId();
  return (
    <div className="hh-nav-group" role="group" aria-labelledby={title ? id : undefined}>
      {title && (
        <div id={id} className="hh-nav-group__title">
          {title}
        </div>
      )}
      {children}
    </div>
  );
}

export interface NavItemProps {
  icon?: ReactNode;
  label: ReactNode;
  /** 角标：数字为待处理数量，字符串为短标（如「测试」） */
  badge?: number | string;
  badgeTone?: Tone;
  active?: boolean;
  href?: string;
  onClick?: (e: MouseEvent) => void;
  disabled?: boolean;
  /** 收起时只显示图标（剪辑左侧工具栏） */
  compact?: boolean;
}

export function NavItem({ icon, label, badge, badgeTone, active, href, onClick, disabled, compact }: NavItemProps) {
  const cls = cx("hh-nav-item", active && "is-active", compact && "is-compact");
  const body = (
    <>
      {icon && <span className="hh-nav-item__icon">{icon}</span>}
      <span className="hh-nav-item__label">{label}</span>
      {badge != null && badge !== 0 && (
        <Badge className="hh-nav-item__badge" count={badge} tone={badgeTone ?? (typeof badge === "string" ? "neutral" : "accent")} />
      )}
    </>
  );
  if (href && !disabled)
    return (
      <a className={cls} href={href} onClick={onClick} aria-current={active ? "page" : undefined}>
        {body}
      </a>
    );
  return (
    <button type="button" className={cls} onClick={onClick} disabled={disabled} aria-current={active ? "page" : undefined} aria-disabled={disabled || undefined}>
      {body}
    </button>
  );
}

/* ------------------------------------------------------------------ CommandPalette */

export interface CommandItem {
  key: string;
  label: ReactNode;
  /** 搜索用的纯文本（label 不是字符串时必填） */
  text?: string;
  /** 额外关键词：拼音首字母、编号等 */
  keywords?: string[];
  group?: string;
  icon?: ReactNode;
  /** 右侧补充，如「订单 · ¥99.00」 */
  hint?: ReactNode;
  shortcut?: string;
  onSelect?: () => void;
}

export interface CommandPaletteProps {
  items: CommandItem[];
  open?: boolean;
  defaultOpen?: boolean;
  onOpenChange?: (o: boolean) => void;
  /** 监听 Ctrl K / ⌘ K，默认开启 */
  hotkey?: boolean;
  placeholder?: string;
  /** 由调用方自行过滤（远程搜索用户、订单号时），此时把 query 交给 onQueryChange */
  filter?: boolean;
  query?: string;
  onQueryChange?: (q: string) => void;
  /** 没有结果时：要写清原因和下一步 */
  emptyHint?: ReactNode;
  /** false：就地渲染（预览页用） */
  portal?: boolean;
}

function textOf(it: CommandItem) {
  return [typeof it.label === "string" ? it.label : "", it.text ?? "", ...(it.keywords ?? [])].join(" ").toLowerCase();
}

/** 全局搜索 / 命令面板（Ctrl K）：方向键选择，回车执行，Esc 关闭 */
export function CommandPalette({
  items,
  open: openProp,
  defaultOpen = false,
  onOpenChange,
  hotkey = true,
  placeholder = "搜索用户、订单号、任务号或页面…",
  filter = true,
  query: queryProp,
  onQueryChange,
  emptyHint,
  portal = true,
}: CommandPaletteProps) {
  const [open, setOpen] = useControllable(openProp, defaultOpen, onOpenChange);
  const [q, setQ] = useControllable(queryProp, "", onQueryChange);
  const [active, setActive] = useState(0);
  const box = useRef<HTMLDivElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const lid = useId();

  useEffect(() => {
    if (!hotkey) return;
    const h = (e: globalThis.KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setOpen(!open);
      }
    };
    window.addEventListener("keydown", h);
    return () => window.removeEventListener("keydown", h);
  }, [hotkey, open, setOpen]);
  useEscape(open, () => setOpen(false));
  useFocusTrap(box, open && portal);

  const shown = useMemo(() => {
    const s = q.trim().toLowerCase();
    if (!filter || !s) return items;
    const terms = s.split(/\s+/);
    return items.filter((it) => {
      const t = textOf(it);
      return terms.every((w) => t.includes(w));
    });
  }, [items, q, filter]);
  useEffect(() => setActive(0), [q, items]);
  useEffect(() => {
    listRef.current?.querySelector(`#${CSS.escape(`${lid}-${active}`)}`)?.scrollIntoView({ block: "nearest" });
  }, [active, lid]);

  const run = (it?: CommandItem) => {
    if (!it) return;
    it.onSelect?.();
    setOpen(false);
    setQ("");
  };
  const onKey = (e: KeyboardEvent) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setActive((a) => (shown.length ? (a + 1) % shown.length : 0));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setActive((a) => (shown.length ? (a - 1 + shown.length) % shown.length : 0));
    } else if (e.key === "Enter") {
      e.preventDefault();
      run(shown[active]);
    }
  };
  if (!open) return null;

  const groups: Array<[string, Array<[CommandItem, number]>]> = [];
  shown.forEach((it, i) => {
    const g = it.group ?? "";
    const last = groups[groups.length - 1];
    if (last && last[0] === g) last[1].push([it, i]);
    else groups.push([g, [[it, i]]]);
  });

  const node = (
    <div className={cx("hh-layer", "hh-layer--palette", !portal && "is-inline")}>
      <div className="hh-layer__mask" onClick={() => setOpen(false)} aria-hidden />
      <div ref={box} className="hh-palette" role="dialog" aria-modal={portal || undefined} aria-label="全局搜索">
        <div className="hh-palette__input">
          <Search aria-hidden />
          <input
            autoFocus={portal}
            data-autofocus
            role="combobox"
            aria-expanded
            aria-controls={lid}
            aria-activedescendant={shown.length ? `${lid}-${active}` : undefined}
            placeholder={placeholder}
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={onKey}
          />
          <kbd className="hh-kbd">Esc</kbd>
        </div>
        <div ref={listRef} id={lid} role="listbox" className="hh-palette__list">
          {shown.length === 0 ? (
            <div className="hh-palette__empty">{emptyHint ?? `没有找到「${q}」。可以换成用户 ID、完整订单号（HH 开头）或任务号再试。`}</div>
          ) : (
            groups.map(([g, list]) => (
              <div key={g || "_"} role="group" aria-label={g || undefined}>
                {g && <div className="hh-palette__group">{g}</div>}
                {list.map(([it, i]) => (
                  <div
                    key={it.key}
                    id={`${lid}-${i}`}
                    role="option"
                    aria-selected={i === active}
                    className={cx("hh-palette__item", i === active && "is-active")}
                    onPointerMove={() => setActive(i)}
                    onClick={() => run(it)}
                  >
                    <span className="hh-palette__icon">{it.icon}</span>
                    <span className="hh-palette__label">{it.label}</span>
                    {it.hint && <span className="hh-palette__hint">{it.hint}</span>}
                    {it.shortcut && <kbd className="hh-kbd">{it.shortcut}</kbd>}
                    {i === active && <CornerDownLeft className="hh-palette__enter" aria-hidden />}
                  </div>
                ))}
              </div>
            ))
          )}
        </div>
        <div className="hh-palette__foot">
          <span>
            <kbd className="hh-kbd">↑</kbd>
            <kbd className="hh-kbd">↓</kbd> 选择
          </span>
          <span>
            <kbd className="hh-kbd">Enter</kbd> 打开
          </span>
          <span>
            <kbd className="hh-kbd">Ctrl K</kbd> 随时呼出
          </span>
        </div>
      </div>
    </div>
  );
  return portal ? <Portal>{node}</Portal> : node;
}
