import { type TextareaHTMLAttributes, useLayoutEffect, useRef } from "react";

/** 跟着内容自动长高的文本框：不用手动拖。minRows / maxRows 限制高度（超过后出滚动条） */
export function AutoText({ minRows = 3, maxRows = 18, style, ...rest }: TextareaHTMLAttributes<HTMLTextAreaElement> & { minRows?: number; maxRows?: number }) {
  const ref = useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const cs = getComputedStyle(el);
    const n = (v: string) => parseFloat(v) || 0;
    const lh = n(cs.lineHeight) || 20;
    const pad = n(cs.paddingTop) + n(cs.paddingBottom);
    const bd = n(cs.borderTopWidth) + n(cs.borderBottomWidth);
    const box = cs.boxSizing === "border-box";
    el.style.height = "auto";
    const want = el.scrollHeight - pad; // 内容高度
    const content = Math.min(maxRows * lh, Math.max(minRows * lh, want));
    el.style.height = `${Math.ceil(box ? content + pad + bd : content)}px`;
    el.style.overflowY = want > content + 1 ? "auto" : "hidden";
  }, [rest.value, minRows, maxRows]);
  return <textarea ref={ref} rows={minRows} style={{ resize: "none", ...style }} {...rest} />;
}
