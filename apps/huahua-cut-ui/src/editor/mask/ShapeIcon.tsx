/** 形状小图：白色是露出来的部分 */
export function ShapeIcon({ shape }: { shape: string }) {
  return (
    <svg className="mask-ico" viewBox="0 0 24 24" aria-hidden>
      {shape === "linear" && <><path d="M2 4h20v8H2z" /><path className="ln" d="M2 12h20" /></>}
      {shape === "mirror" && <><path d="M2 8h20v8H2z" /><path className="ln" d="M2 8h20M2 16h20" /></>}
      {shape === "circle" && <circle cx="12" cy="12" r="8" />}
      {shape === "rect" && <rect x="3" y="6" width="18" height="12" />}
      {shape === "heart" && <path d="M12 20.5 4.9 13.4a5 5 0 0 1 7.1-7.1 5 5 0 0 1 7.1 7.1z" />}
      {shape === "star" && <path d="M12 3.2 14.1 9.7h6.8l-5.5 4 2.1 6.5-5.5-4-5.5 4 2.1-6.5-5.5-4h6.8z" />}
    </svg>
  );
}
