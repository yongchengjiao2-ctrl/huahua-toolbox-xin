import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { CalendarDays, ChevronLeft, ChevronRight } from "lucide-react";
import { cx } from "../lib";
import { Popover } from "./Menu";

/** 日期一律用 "YYYY-MM-DD" 字符串，按本地时区解释 */
export interface DateRangeValue {
  start: string;
  end: string;
}

export interface DatePreset {
  label: string;
  range: () => DateRangeValue;
}

const pad = (n: number) => String(n).padStart(2, "0");
export function toISODate(d: Date): string {
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}
function parse(s: string): Date {
  const [y, m, d] = s.split("-").map(Number);
  return new Date(y, m - 1, d);
}
function addDays(s: string, n: number): string {
  const d = parse(s);
  d.setDate(d.getDate() + n);
  return toISODate(d);
}

/** 显示格式：2026/12/16 – 12/22；跨年时两端都带年份 */
export function formatRange(v: DateRangeValue): string {
  const a = v.start.replace(/-/g, "/");
  if (v.start === v.end) return a;
  const sameYear = v.start.slice(0, 4) === v.end.slice(0, 4);
  return `${a} – ${sameYear ? v.end.slice(5).replace("-", "/") : v.end.replace(/-/g, "/")}`;
}

export function defaultPresets(today = toISODate(new Date())): DatePreset[] {
  const t = parse(today);
  return [
    { label: "今天", range: () => ({ start: today, end: today }) },
    { label: "昨天", range: () => ({ start: addDays(today, -1), end: addDays(today, -1) }) },
    { label: "近 7 天", range: () => ({ start: addDays(today, -6), end: today }) },
    { label: "近 30 天", range: () => ({ start: addDays(today, -29), end: today }) },
    { label: "本月", range: () => ({ start: toISODate(new Date(t.getFullYear(), t.getMonth(), 1)), end: today }) },
    {
      label: "上月",
      range: () => ({
        start: toISODate(new Date(t.getFullYear(), t.getMonth() - 1, 1)),
        end: toISODate(new Date(t.getFullYear(), t.getMonth(), 0)),
      }),
    },
  ];
}

const WEEK = ["一", "二", "三", "四", "五", "六", "日"];

function monthCells(year: number, month: number): Array<string | null> {
  const first = new Date(year, month, 1);
  const lead = (first.getDay() + 6) % 7; // 周一开头
  const days = new Date(year, month + 1, 0).getDate();
  const cells: Array<string | null> = Array(lead).fill(null);
  for (let d = 1; d <= days; d++) cells.push(`${year}-${pad(month + 1)}-${pad(d)}`);
  while (cells.length % 7) cells.push(null);
  return cells;
}

export interface DateRangeCalendarProps {
  value?: DateRangeValue | null;
  onChange: (v: DateRangeValue) => void;
  presets?: DatePreset[];
  /** 最早 / 最晚可选日期 */
  min?: string;
  max?: string;
  /** 首屏左侧月份，"YYYY-MM"；默认为所选开始日期所在月 */
  initialMonth?: string;
  today?: string;
  /** 打开后把焦点放到日期格上（弹出时用） */
  autoFocus?: boolean;
  className?: string;
}

/** 双月日历面板：点两次选范围，方向键移动日期，回车选择 */
export function DateRangeCalendar({ value, onChange, presets, min, max, initialMonth, today = toISODate(new Date()), autoFocus, className }: DateRangeCalendarProps) {
  const base = initialMonth ? parse(`${initialMonth}-01`) : parse(value?.end ?? today);
  const [view, setView] = useState(() => {
    const d = initialMonth ? base : new Date(base.getFullYear(), base.getMonth() - 1, 1);
    return { y: d.getFullYear(), m: d.getMonth() };
  });
  const [anchor, setAnchor] = useState<string | null>(null);
  const [hover, setHover] = useState<string | null>(null);
  const [focus, setFocus] = useState<string>(value?.end ?? today);
  const grid = useRef<HTMLDivElement>(null);
  const kbd = useRef(!!autoFocus);
  const list = presets ?? defaultPresets(today);

  const disabled = (d: string) => (min != null && d < min) || (max != null && d > max);
  const lo = anchor ? (hover && hover < anchor ? hover : anchor) : value?.start;
  const hi = anchor ? (hover && hover > anchor ? hover : anchor) : value?.end;

  const pick = (d: string) => {
    if (disabled(d)) return;
    if (!anchor) {
      setAnchor(d);
      return;
    }
    const r = d < anchor ? { start: d, end: anchor } : { start: anchor, end: d };
    setAnchor(null);
    setHover(null);
    onChange(r);
  };

  useEffect(() => {
    if (!kbd.current) return;
    // 弹出时浮层先隐藏再定位，等下一帧可见后再聚焦
    const id = requestAnimationFrame(() => grid.current?.querySelector<HTMLButtonElement>(`[data-date="${focus}"]`)?.focus({ preventScroll: true }));
    return () => cancelAnimationFrame(id);
  }, [focus, view]);

  const moveFocus = (n: number) => {
    const next = addDays(focus, n);
    const nd = parse(next);
    const leftStart = new Date(view.y, view.m, 1);
    const rightEnd = new Date(view.y, view.m + 2, 0);
    if (nd < leftStart) setView({ y: nd.getFullYear(), m: nd.getMonth() });
    else if (nd > rightEnd) {
      const v = new Date(nd.getFullYear(), nd.getMonth() - 1, 1);
      setView({ y: v.getFullYear(), m: v.getMonth() });
    }
    setFocus(next);
    if (anchor) setHover(next);
  };
  const onKey = (e: KeyboardEvent) => {
    const map: Record<string, number> = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7 };
    if (e.key in map) {
      e.preventDefault();
      kbd.current = true;
      moveFocus(map[e.key]);
    } else if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      pick(focus);
    }
  };
  const shift = (n: number) => {
    const d = new Date(view.y, view.m + n, 1);
    setView({ y: d.getFullYear(), m: d.getMonth() });
  };

  const months = [0, 1].map((k) => {
    const d = new Date(view.y, view.m + k, 1);
    return { y: d.getFullYear(), m: d.getMonth() };
  });

  return (
    <div className={cx("hh-cal", className)}>
      <div className="hh-cal__presets" role="group" aria-label="快捷范围">
        {list.map((p) => {
          const r = p.range();
          const on = value && r.start === value.start && r.end === value.end;
          return (
            <button key={p.label} type="button" className={cx("hh-cal__preset", on && "is-on")} aria-pressed={!!on} onClick={() => onChange(r)}>
              {p.label}
            </button>
          );
        })}
      </div>
      <div className="hh-cal__main">
        <div className="hh-cal__months" ref={grid} onKeyDown={onKey}>
          {months.map(({ y, m }, k) => (
            <div key={`${y}-${m}`} className="hh-cal__month">
              <div className="hh-cal__mhead">
                {k === 0 ? (
                  <button type="button" className="hh-cal__nav" aria-label="上个月" onClick={() => shift(-1)}>
                    <ChevronLeft />
                  </button>
                ) : (
                  <span className="hh-cal__nav-sp" />
                )}
                <b>
                  {y} 年 {m + 1} 月
                </b>
                {k === 1 ? (
                  <button type="button" className="hh-cal__nav" aria-label="下个月" onClick={() => shift(1)}>
                    <ChevronRight />
                  </button>
                ) : (
                  <span className="hh-cal__nav-sp" />
                )}
              </div>
              <div className="hh-cal__grid" role="grid" aria-label={`${y} 年 ${m + 1} 月`}>
                {WEEK.map((w) => (
                  <span key={w} className="hh-cal__wd" role="columnheader">
                    {w}
                  </span>
                ))}
                {monthCells(y, m).map((d, i) =>
                  d ? (
                    <button
                      key={d}
                      type="button"
                      role="gridcell"
                      data-date={d}
                      tabIndex={d === focus ? 0 : -1}
                      disabled={disabled(d)}
                      aria-selected={!!(lo && hi && d >= lo && d <= hi)}
                      aria-label={d}
                      className={cx(
                        "hh-cal__day",
                        lo && hi && d > lo && d < hi && "is-in",
                        (d === lo || d === hi) && "is-edge",
                        d === today && "is-today",
                      )}
                      onClick={() => {
                        setFocus(d);
                        pick(d);
                      }}
                      onPointerEnter={() => anchor && setHover(d)}
                    >
                      {Number(d.slice(8))}
                    </button>
                  ) : (
                    <span key={`e${i}`} />
                  ),
                )}
              </div>
            </div>
          ))}
        </div>
        <div className="hh-cal__foot">{anchor ? `已选开始 ${anchor.replace(/-/g, "/")}，再选结束日期` : value ? `已选 ${formatRange(value)}` : "点两次选择开始和结束日期"}</div>
      </div>
    </div>
  );
}

export interface DateRangeProps extends Omit<DateRangeCalendarProps, "onChange" | "className"> {
  onChange?: (v: DateRangeValue) => void;
  placeholder?: string;
  size?: "sm" | "md" | "lg";
  open?: boolean;
  inline?: boolean;
  className?: string;
  "aria-label"?: string;
}

/** 日期范围选择：不用浏览器原生 mm/dd/yyyy */
export function DateRange({ value, onChange, placeholder = "选择日期范围", size = "md", open: openProp, inline, className, ...rest }: DateRangeProps) {
  const [openInner, setOpen] = useState(false);
  const open = openProp ?? openInner;
  const btn = useRef<HTMLButtonElement>(null);
  return (
    <span className={cx("hh-select-anchor", className)}>
      <button
        ref={btn}
        type="button"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={rest["aria-label"]}
        className={cx("hh-select", "hh-daterange", `hh-input--${size}`, !value && "is-placeholder")}
        onClick={() => setOpen(!open)}
      >
        <CalendarDays aria-hidden />
        <span className="hh-select__value hh-mono-num">{value ? formatRange(value) : placeholder}</span>
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={btn} inline={inline} role="dialog">
        <DateRangeCalendar
          {...rest}
          autoFocus
          value={value}
          onChange={(v) => {
            onChange?.(v);
            setOpen(false);
            btn.current?.focus();
          }}
        />
      </Popover>
    </span>
  );
}
