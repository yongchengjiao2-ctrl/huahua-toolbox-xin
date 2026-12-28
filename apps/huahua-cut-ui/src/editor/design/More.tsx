import { useEffect, useRef, useState } from "react";
import { ChevronDown } from "lucide-react";

/** 放在滚动区后面：下面还有看不见的内容时，在分界线上提示，点了往下滚；滚到底就收起 */
export function More() {
  const at = useRef<HTMLDivElement>(null), [more, setMore] = useState(false);
  useEffect(() => {
    const body = at.current?.previousElementSibling as HTMLElement | null;
    if (!body) return;
    const look = () => { const yes = body.scrollHeight - body.clientHeight - body.scrollTop > 12; body.toggleAttribute("data-more", yes); setMore(yes); };
    const size = new ResizeObserver(look), watch = () => { size.disconnect(); size.observe(body); for (const el of body.children) size.observe(el); look(); };
    const kids = new MutationObserver(watch);
    watch();
    kids.observe(body, { childList: true });
    body.addEventListener("scroll", look, { passive: true });
    return () => { size.disconnect(); kids.disconnect(); body.removeEventListener("scroll", look); };
  }, []);
  const down = () => { const body = at.current!.previousElementSibling!; body.scrollBy({ top: body.clientHeight * 0.8, behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" }); };
  return <div className="snd-more" ref={at}>{more && <button type="button" onClick={down}>往下还有<ChevronDown /></button>}</div>;
}
