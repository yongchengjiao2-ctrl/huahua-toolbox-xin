import {
  forwardRef,
  useEffect,
  useId,
  useRef,
  useState,
  type InputHTMLAttributes,
  type ReactNode,
  type SelectHTMLAttributes,
  type TextareaHTMLAttributes,
} from "react";
import { Check, Eye, EyeOff, Search, UploadCloud, X } from "lucide-react";
import { clsx } from "@/core/format";

/* ---------------------------------------------------------------- Input */
export interface InputProps extends Omit<InputHTMLAttributes<HTMLInputElement>, "size"> {
  size?: "sm" | "md" | "lg";
  invalid?: boolean;
  mono?: boolean;
  /** 左侧图标 */
  icon?: ReactNode;
  /** 右侧附加内容（按钮/单位） */
  suffix?: ReactNode;
}

export const Input = forwardRef<HTMLInputElement, InputProps>(function Input(
  { size = "md", invalid, mono, icon, suffix, className, style, ...rest },
  ref
) {
  const input = (
    <input
      ref={ref}
      className={clsx(
        "hh-input",
        size !== "md" && `hh-input--${size}`,
        invalid && "hh-input--invalid",
        mono && "hh-input--mono",
        !icon && !suffix && className
      )}
      style={!icon && !suffix ? style : suffix ? { paddingRight: 36 } : undefined}
      {...rest}
    />
  );
  if (!icon && !suffix) return input;
  return (
    <div className={clsx("hh-input-wrap", icon && "hh-input-wrap--icon", className)} style={style}>
      {icon && <span className="hh-input-wrap__icon">{icon}</span>}
      {input}
      {suffix && <span className="hh-input-wrap__suffix">{suffix}</span>}
    </div>
  );
});

/** 搜索框：支持输入法组合输入（组合期间不触发 onSearch） */
export function SearchInput({
  value,
  onChange,
  placeholder = "搜索…",
  size = "md",
  className,
  autoFocus,
  style,
}: {
  value: string;
  onChange: (v: string) => void;
  placeholder?: string;
  size?: "sm" | "md" | "lg";
  className?: string;
  autoFocus?: boolean;
  style?: React.CSSProperties;
}) {
  const [local, setLocal] = useState(value);
  const composing = useRef(false);
  useEffect(() => {
    if (!composing.current) setLocal(value);
  }, [value]);
  return (
    <Input
      data-hh-search="1"
      icon={<Search />}
      size={size}
      className={className}
      style={style}
      placeholder={placeholder}
      value={local}
      autoFocus={autoFocus}
      onChange={(e) => {
        setLocal(e.target.value);
        if (!composing.current) onChange(e.target.value);
      }}
      onCompositionStart={() => (composing.current = true)}
      onCompositionEnd={(e) => {
        composing.current = false;
        onChange((e.target as HTMLInputElement).value);
      }}
      suffix={
        local ? (
          <button
            className="hh-icon-btn hh-icon-btn--sm"
            aria-label="清空"
            onClick={() => {
              setLocal("");
              onChange("");
            }}
          >
            <X />
          </button>
        ) : undefined
      }
    />
  );
}

export const PasswordInput = forwardRef<HTMLInputElement, InputProps>(function PasswordInput(props, ref) {
  const [show, setShow] = useState(false);
  return (
    <Input
      ref={ref}
      {...props}
      type={show ? "text" : "password"}
      suffix={
        <button type="button" className="hh-icon-btn hh-icon-btn--sm" aria-label={show ? "隐藏密码" : "显示密码"} onClick={() => setShow((v) => !v)}>
          {show ? <EyeOff /> : <Eye />}
        </button>
      }
    />
  );
});

/* ---------------------------------------------------------------- Textarea */
export interface TextareaProps extends TextareaHTMLAttributes<HTMLTextAreaElement> {
  invalid?: boolean;
  mono?: boolean;
}
export const Textarea = forwardRef<HTMLTextAreaElement, TextareaProps>(function Textarea(
  { invalid, mono, className, ...rest },
  ref
) {
  return (
    <textarea
      ref={ref}
      className={clsx("hh-textarea", invalid && "hh-textarea--invalid", mono && "hh-input--mono", className)}
      {...rest}
    />
  );
});

/* ---------------------------------------------------------------- Select */
export interface SelectOption {
  value: string | number;
  label: ReactNode;
  disabled?: boolean;
}
export interface SelectProps extends Omit<SelectHTMLAttributes<HTMLSelectElement>, "size"> {
  size?: "sm" | "md";
  invalid?: boolean;
  options?: SelectOption[];
  placeholder?: string;
}
export const Select = forwardRef<HTMLSelectElement, SelectProps>(function Select(
  { size = "md", invalid, options, placeholder, className, children, ...rest },
  ref
) {
  return (
    <select
      ref={ref}
      className={clsx("hh-select", size === "sm" && "hh-select--sm", invalid && "hh-select--invalid", className)}
      {...rest}
    >
      {placeholder !== undefined && <option value="">{placeholder}</option>}
      {options?.map((o) => (
        <option key={String(o.value)} value={o.value} disabled={o.disabled}>
          {o.label as any}
        </option>
      ))}
      {children}
    </select>
  );
});

/* ---------------------------------------------------------------- Checkbox / Radio / Switch */
export interface CheckProps extends Omit<InputHTMLAttributes<HTMLInputElement>, "type" | "onChange"> {
  label?: ReactNode;
  checked?: boolean;
  onChange?: (checked: boolean, e: React.ChangeEvent<HTMLInputElement>) => void;
}
export function Checkbox({ label, checked, onChange, disabled, className, ...rest }: CheckProps) {
  return (
    <label className={clsx("hh-check", disabled && "hh-check--disabled", className)}>
      <input type="checkbox" checked={checked} disabled={disabled} onChange={(e) => onChange?.(e.target.checked, e)} {...rest} />
      <span className="hh-check__box">
        <Check strokeWidth={3} />
      </span>
      {label !== undefined && <span>{label}</span>}
    </label>
  );
}

export function Radio({ label, checked, onChange, disabled, className, ...rest }: CheckProps) {
  return (
    <label className={clsx("hh-check hh-check--radio", disabled && "hh-check--disabled", className)}>
      <input type="radio" checked={checked} disabled={disabled} onChange={(e) => onChange?.(e.target.checked, e)} {...rest} />
      <span className="hh-check__box" />
      {label !== undefined && <span>{label}</span>}
    </label>
  );
}

export function Switch({ label, checked, onChange, disabled, className, ...rest }: CheckProps) {
  return (
    <label className={clsx("hh-switch", disabled && "hh-check--disabled", className)}>
      <input type="checkbox" role="switch" checked={checked} disabled={disabled} onChange={(e) => onChange?.(e.target.checked, e)} {...rest} />
      <span className="hh-switch__track" />
      {label !== undefined && <span>{label}</span>}
    </label>
  );
}

/* ---------------------------------------------------------------- Field */
export interface FieldProps {
  label?: ReactNode;
  hint?: ReactNode;
  error?: ReactNode;
  required?: boolean;
  inline?: boolean;
  className?: string;
  style?: React.CSSProperties;
  children: ReactNode;
}
export function Field({ label, hint, error, required, inline, className, style, children }: FieldProps) {
  const id = useId();
  return (
    <div className={clsx("hh-field", inline && "hh-field--inline", className)} style={style}>
      {label && (
        <label className="hh-field__label" htmlFor={id}>
          {label}
          {required && <span className="hh-field__req">*</span>}
        </label>
      )}
      <div style={{ minWidth: 0, flex: inline ? 1 : undefined }}>{children}</div>
      {error ? <div className="hh-field__error">{error}</div> : hint ? <div className="hh-field__hint">{hint}</div> : null}
    </div>
  );
}

/** 两/三列表单栅格 */
export function FormGrid({ cols = 2, children, className }: { cols?: 2 | 3; children: ReactNode; className?: string }) {
  return <div className={clsx("hh-form-grid", cols === 3 && "hh-form-grid--3", className)}>{children}</div>;
}

/* ---------------------------------------------------------------- Dropzone / File picker */
export function Dropzone({
  onFiles,
  accept,
  multiple,
  title = "点击选择或拖拽文件到这里",
  hint,
  icon,
  disabled,
  className,
}: {
  onFiles: (files: File[]) => void;
  accept?: string;
  multiple?: boolean;
  title?: ReactNode;
  hint?: ReactNode;
  icon?: ReactNode;
  disabled?: boolean;
  className?: string;
}) {
  const ref = useRef<HTMLInputElement>(null);
  const [over, setOver] = useState(false);
  return (
    <div
      className={clsx("hh-dropzone", over && "hh-dropzone--over", className)}
      onClick={() => !disabled && ref.current?.click()}
      onDragOver={(e) => {
        e.preventDefault();
        setOver(true);
      }}
      onDragLeave={() => setOver(false)}
      onDrop={(e) => {
        e.preventDefault();
        setOver(false);
        if (disabled) return;
        const files = Array.from(e.dataTransfer.files || []);
        if (files.length) onFiles(multiple ? files : files.slice(0, 1));
      }}
      role="button"
      tabIndex={0}
    >
      {icon || <UploadCloud />}
      <div style={{ fontWeight: 600 }}>{title}</div>
      {hint && <div className="hh-small hh-subtle">{hint}</div>}
      <input
        ref={ref}
        type="file"
        hidden
        accept={accept}
        multiple={multiple}
        onChange={(e) => {
          const files = Array.from(e.target.files || []);
          if (files.length) onFiles(files);
          e.target.value = "";
        }}
      />
    </div>
  );
}

/** 隐藏的文件选择器：返回 [open, inputNode] */
export function useFilePicker(onFiles: (files: File[]) => void, opts: { accept?: string; multiple?: boolean } = {}) {
  const ref = useRef<HTMLInputElement>(null);
  const node = (
    <input
      ref={ref}
      type="file"
      hidden
      accept={opts.accept}
      multiple={opts.multiple}
      onChange={(e) => {
        const files = Array.from(e.target.files || []);
        if (files.length) onFiles(files);
        e.target.value = "";
      }}
    />
  );
  return [() => ref.current?.click(), node] as const;
}
