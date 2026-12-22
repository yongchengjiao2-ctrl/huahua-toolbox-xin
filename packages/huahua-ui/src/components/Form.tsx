import {
  createContext,
  forwardRef,
  useContext,
  useId,
  useMemo,
  useRef,
  useState,
  type InputHTMLAttributes,
  type KeyboardEvent,
  type ReactNode,
  type TextareaHTMLAttributes,
} from "react";
import { Check, ChevronDown, Search, X } from "lucide-react";
import { cx, useControllable } from "../lib";
import { Popover } from "./Menu";

/* ------------------------------------------------------------------ Field */

interface FieldInfo {
  id: string;
  describedBy?: string;
  invalid: boolean;
}
const FieldCtx = createContext<FieldInfo | null>(null);

/** 表单控件读取所在 Field 的 id / 描述 / 错误态 */
export function useField() {
  return useContext(FieldCtx);
}

export interface FieldProps {
  label: ReactNode;
  /** 说明文字 */
  hint?: ReactNode;
  /** 错误信息：要写清原因和怎么改 */
  error?: ReactNode;
  required?: boolean;
  /** 标签右侧，如「选填」或字数 */
  extra?: ReactNode;
  /** 标签与控件横排 */
  inline?: boolean;
  children: ReactNode;
  className?: string;
}

export function Field({ label, hint, error, required, extra, inline, children, className }: FieldProps) {
  const id = useId();
  const hintId = hint ? `${id}-hint` : undefined;
  const errId = error ? `${id}-err` : undefined;
  const info = useMemo(() => ({ id, describedBy: [errId, hintId].filter(Boolean).join(" ") || undefined, invalid: !!error }), [id, errId, hintId, error]);
  return (
    <FieldCtx.Provider value={info}>
      <div className={cx("hh-field", inline && "hh-field--inline", error ? "is-invalid" : undefined, className)}>
        <div className="hh-field__top">
          <label className="hh-field__label" htmlFor={id}>
            {label}
            {required && <span className="hh-field__req" aria-hidden> *</span>}
          </label>
          {extra && <span className="hh-field__extra">{extra}</span>}
        </div>
        <div className="hh-field__control">{children}</div>
        {error ? (
          <div id={errId} className="hh-field__error" role="alert">
            {error}
          </div>
        ) : (
          hint && (
            <div id={hintId} className="hh-field__hint">
              {hint}
            </div>
          )
        )}
      </div>
    </FieldCtx.Provider>
  );
}

/* ------------------------------------------------------------------ Input */

export interface InputProps extends Omit<InputHTMLAttributes<HTMLInputElement>, "size" | "prefix"> {
  size?: "sm" | "md" | "lg";
  /** 前置图标或文字 */
  prefix?: ReactNode;
  /** 后置单位或按钮，如「积分」 */
  suffix?: ReactNode;
  invalid?: boolean;
  /** 等宽数字 */
  mono?: boolean;
}

export const Input = forwardRef<HTMLInputElement, InputProps>(function Input({ size = "md", prefix, suffix, invalid, mono, className, id, ...rest }, ref) {
  const f = useField();
  const bad = invalid ?? f?.invalid;
  return (
    <div className={cx("hh-input", `hh-input--${size}`, bad && "is-invalid", rest.disabled && "is-disabled", className)}>
      {prefix && <span className="hh-input__affix">{prefix}</span>}
      <input
        ref={ref}
        id={id ?? f?.id}
        aria-invalid={bad || undefined}
        aria-describedby={f?.describedBy}
        className={cx("hh-input__el", mono && "hh-mono")}
        {...rest}
      />
      {suffix && <span className="hh-input__affix hh-input__affix--end">{suffix}</span>}
    </div>
  );
});

export interface TextareaProps extends TextareaHTMLAttributes<HTMLTextAreaElement> {
  invalid?: boolean;
  /** 显示字数 / 上限 */
  showCount?: boolean;
}

export const Textarea = forwardRef<HTMLTextAreaElement, TextareaProps>(function Textarea({ invalid, showCount, className, id, maxLength, ...rest }, ref) {
  const f = useField();
  const bad = invalid ?? f?.invalid;
  const len = typeof rest.value === "string" ? rest.value.length : undefined;
  return (
    <div className={cx("hh-textarea", bad && "is-invalid", className)}>
      <textarea ref={ref} id={id ?? f?.id} aria-invalid={bad || undefined} aria-describedby={f?.describedBy} maxLength={maxLength} {...rest} />
      {showCount && len !== undefined && (
        <span className="hh-textarea__count hh-mono">
          {len}
          {maxLength ? ` / ${maxLength}` : ""}
        </span>
      )}
    </div>
  );
});

/* ------------------------------------------------------------------ SearchInput */

export interface SearchInputProps extends Omit<InputProps, "prefix" | "onChange" | "value"> {
  value?: string;
  defaultValue?: string;
  onChange?: (v: string) => void;
  /** 回车时触发 */
  onSearch?: (v: string) => void;
  /** 快捷键提示，如 "Ctrl K" */
  shortcut?: string;
}

export const SearchInput = forwardRef<HTMLInputElement, SearchInputProps>(function SearchInput(
  { value, defaultValue = "", onChange, onSearch, shortcut, placeholder = "搜索", className, ...rest },
  ref,
) {
  const [v, set] = useControllable(value, defaultValue, onChange);
  return (
    <Input
      ref={ref}
      type="search"
      role="searchbox"
      prefix={<Search aria-hidden />}
      placeholder={placeholder}
      value={v}
      onChange={(e) => set(e.target.value)}
      onKeyDown={(e) => {
        if (e.key === "Enter") onSearch?.(v);
        if (e.key === "Escape" && v) {
          e.stopPropagation();
          set("");
        }
      }}
      suffix={
        v ? (
          <button type="button" className="hh-input__clear" aria-label="清空搜索" onClick={() => set("")}>
            <X />
          </button>
        ) : shortcut ? (
          <kbd className="hh-kbd">{shortcut}</kbd>
        ) : undefined
      }
      className={cx("hh-search", className)}
      {...rest}
    />
  );
});

/* ------------------------------------------------------------------ Select */

export interface SelectOption<V extends string = string> {
  value: V;
  label: ReactNode;
  description?: ReactNode;
  icon?: ReactNode;
  disabled?: boolean;
}

export interface SelectProps<V extends string = string> {
  options: SelectOption<V>[];
  value?: V;
  defaultValue?: V;
  onChange?: (v: V) => void;
  placeholder?: string;
  size?: "sm" | "md" | "lg";
  icon?: ReactNode;
  disabled?: boolean;
  invalid?: boolean;
  /** 打开状态（受控，预览用） */
  open?: boolean;
  inline?: boolean;
  className?: string;
  "aria-label"?: string;
  id?: string;
}

/** 下拉选择：自绘列表，样式与令牌一致；方向键 / 回车 / Esc / 首字母跳转 */
export function Select<V extends string = string>({
  options,
  value,
  defaultValue,
  onChange,
  placeholder = "请选择",
  size = "md",
  icon,
  disabled,
  invalid,
  open: openProp,
  inline,
  className,
  id,
  ...aria
}: SelectProps<V>) {
  const f = useField();
  const [cur, set] = useControllable<V | undefined>(value, defaultValue, onChange as ((v: V | undefined) => void) | undefined);
  const [openInner, setOpen] = useState(false);
  const open = openProp ?? openInner;
  const [active, setActive] = useState(0);
  const btn = useRef<HTMLButtonElement>(null);
  const lid = useId();
  const selected = options.find((o) => o.value === cur);
  const enabled = (i: number) => !options[i]?.disabled;
  const step = (from: number, dir: number) => {
    for (let k = 1; k <= options.length; k++) {
      const j = (from + dir * k + options.length) % options.length;
      if (enabled(j)) return j;
    }
    return from;
  };
  const openList = () => {
    const i = Math.max(0, options.findIndex((o) => o.value === cur));
    setActive(enabled(i) ? i : step(i, 1));
    setOpen(true);
  };
  const choose = (i: number) => {
    if (!enabled(i)) return;
    set(options[i].value);
    setOpen(false);
    btn.current?.focus();
  };
  const onKey = (e: KeyboardEvent) => {
    if (!open) {
      if (["ArrowDown", "ArrowUp", "Enter", " "].includes(e.key)) {
        e.preventDefault();
        openList();
      }
      return;
    }
    if (e.key === "ArrowDown") (e.preventDefault(), setActive((a) => step(a, 1)));
    else if (e.key === "ArrowUp") (e.preventDefault(), setActive((a) => step(a, -1)));
    else if (e.key === "Home") (e.preventDefault(), setActive(step(-1, 1)));
    else if (e.key === "End") (e.preventDefault(), setActive(step(options.length, -1)));
    else if (e.key === "Enter" || e.key === " ") (e.preventDefault(), choose(active));
    else if (e.key === "Tab") setOpen(false);
    else if (e.key.length === 1) {
      const ch = e.key.toLowerCase();
      const j = options.findIndex((o, i) => i > active && enabled(i) && String(o.label).toLowerCase().startsWith(ch));
      const k = j >= 0 ? j : options.findIndex((o, i) => enabled(i) && String(o.label).toLowerCase().startsWith(ch));
      if (k >= 0) setActive(k);
    }
  };
  const bad = invalid ?? f?.invalid;
  return (
    <span className={cx("hh-select-anchor", className)}>
      <button
        ref={btn}
        id={id ?? f?.id}
        type="button"
        role="combobox"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={lid}
        aria-activedescendant={open ? `${lid}-${active}` : undefined}
        aria-invalid={bad || undefined}
        aria-describedby={f?.describedBy}
        aria-label={aria["aria-label"]}
        disabled={disabled}
        className={cx("hh-select", `hh-input--${size}`, bad && "is-invalid", !selected && "is-placeholder")}
        onClick={() => (open ? setOpen(false) : openList())}
        onKeyDown={onKey}
      >
        {icon}
        <span className="hh-select__value">{selected ? selected.label : placeholder}</span>
        <ChevronDown className="hh-select__chev" aria-hidden />
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={btn} inline={inline} matchWidth>
        <div id={lid} role="listbox" className="hh-menu hh-listbox">
          {options.map((o, i) => (
            <div
              key={o.value}
              id={`${lid}-${i}`}
              role="option"
              aria-selected={o.value === cur}
              aria-disabled={o.disabled || undefined}
              className={cx("hh-menu__item", i === active && "is-active", o.disabled && "is-disabled")}
              onPointerEnter={() => enabled(i) && setActive(i)}
              onClick={() => choose(i)}
            >
              <span className="hh-menu__icon">{o.value === cur ? <Check /> : o.icon}</span>
              <span className="hh-menu__label">
                {o.label}
                {o.description && <small>{o.description}</small>}
              </span>
            </div>
          ))}
        </div>
      </Popover>
    </span>
  );
}

/* ------------------------------------------------------------------ Switch / Checkbox */

export interface SwitchProps {
  checked?: boolean;
  defaultChecked?: boolean;
  onChange?: (v: boolean) => void;
  label?: ReactNode;
  description?: ReactNode;
  disabled?: boolean;
  size?: "sm" | "md";
  id?: string;
  "aria-label"?: string;
}

export function Switch({ checked, defaultChecked = false, onChange, label, description, disabled, size = "md", id, ...aria }: SwitchProps) {
  const f = useField();
  const [on, set] = useControllable(checked, defaultChecked, onChange);
  const sid = id ?? f?.id;
  const btn = (
    <button
      id={sid}
      type="button"
      role="switch"
      aria-checked={on}
      aria-label={aria["aria-label"]}
      disabled={disabled}
      className={cx("hh-switch", `hh-switch--${size}`, on && "is-on")}
      onClick={() => set(!on)}
    >
      <span className="hh-switch__thumb" />
    </button>
  );
  if (!label) return btn;
  return (
    <label className={cx("hh-check-row", disabled && "is-disabled")}>
      {btn}
      <span className="hh-check-row__text">
        <span>{label}</span>
        {description && <small>{description}</small>}
      </span>
    </label>
  );
}

export interface CheckboxProps {
  checked?: boolean;
  defaultChecked?: boolean;
  /** 半选（表头全选） */
  indeterminate?: boolean;
  onChange?: (v: boolean) => void;
  label?: ReactNode;
  description?: ReactNode;
  disabled?: boolean;
  id?: string;
  "aria-label"?: string;
}

export function Checkbox({ checked, defaultChecked = false, indeterminate, onChange, label, description, disabled, id, ...aria }: CheckboxProps) {
  const [on, set] = useControllable(checked, defaultChecked, onChange);
  return (
    <label className={cx("hh-check-row", disabled && "is-disabled")}>
      <span className={cx("hh-checkbox", on && "is-on", indeterminate && "is-mixed")}>
        <input
          id={id}
          type="checkbox"
          checked={on}
          disabled={disabled}
          aria-label={aria["aria-label"]}
          aria-checked={indeterminate ? "mixed" : on}
          ref={(el) => {
            if (el) el.indeterminate = !!indeterminate;
          }}
          onChange={(e) => set(e.target.checked)}
        />
        <span className="hh-checkbox__box" aria-hidden>
          {indeterminate ? <span className="hh-checkbox__dash" /> : on && <Check />}
        </span>
      </span>
      {label && (
        <span className="hh-check-row__text">
          <span>{label}</span>
          {description && <small>{description}</small>}
        </span>
      )}
    </label>
  );
}
