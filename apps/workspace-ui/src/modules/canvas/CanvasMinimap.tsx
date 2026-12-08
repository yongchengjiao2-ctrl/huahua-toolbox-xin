import { useCallback, useEffect, useMemo, useRef } from "react";
import {
  DEFAULT_NODE_H,
  NODE_W,
  type CanvasComment,
  type CanvasNode,
  type Peer,
  type StageSize,
  type View,
} from "./types";
import s from "./canvas.module.css";

interface CanvasMinimapProps {
  nodes: CanvasNode[];
  comments: CanvasComment[];
  peers: Peer[];
  selectedNodeIds: Set<string>;
  view: View;
  stageSize: StageSize;
  onNavigate: (worldX: number, worldY: number) => void;
}

export function CanvasMinimap({
  nodes,
  comments,
  peers,
  selectedNodeIds,
  view,
  stageSize,
  onNavigate,
}: CanvasMinimapProps) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const draggingRef = useRef(false);

  const worldBounds = useMemo(() => {
    let maxX = 2000;
    let maxY = 1400;
    for (const n of nodes) {
      if (n.x + NODE_W + 320 > maxX) maxX = n.x + NODE_W + 320;
      if (n.y + DEFAULT_NODE_H + 320 > maxY) maxY = n.y + DEFAULT_NODE_H + 320;
    }
    return { w: maxX, h: maxY };
  }, [nodes]);

  useEffect(() => {
    const cvs = canvasRef.current;
    if (!cvs) return;
    const dpr = Math.min(2, window.devicePixelRatio || 1);
    const rect = cvs.getBoundingClientRect();
    const cssW = Math.max(120, Math.round(rect.width || 168));
    const cssH = Math.max(76, Math.round(rect.height || 108));
    if (cvs.width !== cssW * dpr || cvs.height !== cssH * dpr) {
      cvs.width = cssW * dpr;
      cvs.height = cssH * dpr;
    }
    const ctx = cvs.getContext("2d");
    if (!ctx) return;

    ctx.save();
    ctx.scale(dpr, dpr);
    ctx.clearRect(0, 0, cssW, cssH);
    ctx.fillStyle = "#F8F5EE";
    ctx.fillRect(0, 0, cssW, cssH);

    const sx = cssW / worldBounds.w;
    const sy = cssH / worldBounds.h;

    for (const n of nodes) {
      const sel = selectedNodeIds.has(n.id);
      ctx.fillStyle = sel ? "#D97706" : "#A89E8E";
      ctx.globalAlpha = sel ? 0.96 : 0.62;
      ctx.fillRect(
        n.x * sx,
        n.y * sy,
        Math.max(8, NODE_W * sx),
        Math.max(5, (DEFAULT_NODE_H - 20) * sy)
      );
    }

    ctx.globalAlpha = 0.9;
    for (const c of comments) {
      if (c.resolved) continue;
      ctx.fillStyle = c.color || "#D97706";
      ctx.beginPath();
      ctx.arc(c.x * sx, c.y * sy, 2.3, 0, Math.PI * 2);
      ctx.fill();
    }

    ctx.globalAlpha = 1;
    for (const p of peers) {
      ctx.fillStyle = p.color || "#2563EB";
      ctx.beginPath();
      ctx.arc(p.cursorX * sx, p.cursorY * sy, 3, 0, Math.PI * 2);
      ctx.fill();
    }

    const vx = (-view.x / view.zoom) * sx;
    const vy = (-view.y / view.zoom) * sy;
    const vw = (stageSize.width / view.zoom) * sx;
    const vh = (stageSize.height / view.zoom) * sy;
    ctx.strokeStyle = "#C26A1B";
    ctx.lineWidth = 1.5;
    ctx.strokeRect(vx, vy, vw, vh);
    ctx.restore();
  }, [nodes, comments, peers, selectedNodeIds, view, stageSize, worldBounds]);

  const jumpAtClient = useCallback(
    (clientX: number, clientY: number) => {
      const cvs = canvasRef.current;
      if (!cvs) return;
      const rect = cvs.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) return;
      const rx = Math.max(0, Math.min(1, (clientX - rect.left) / rect.width));
      const ry = Math.max(0, Math.min(1, (clientY - rect.top) / rect.height));
      onNavigate(rx * worldBounds.w, ry * worldBounds.h);
    },
    [onNavigate, worldBounds]
  );

  const onMouseDown = useCallback(
    (e: React.MouseEvent<HTMLDivElement>) => {
      if (e.button !== 0) return;
      e.stopPropagation();
      draggingRef.current = true;
      jumpAtClient(e.clientX, e.clientY);

      const onMove = (me: MouseEvent) => {
        if (!draggingRef.current) return;
        jumpAtClient(me.clientX, me.clientY);
      };
      const onUp = () => {
        draggingRef.current = false;
        window.removeEventListener("mousemove", onMove);
        window.removeEventListener("mouseup", onUp);
      };
      window.addEventListener("mousemove", onMove);
      window.addEventListener("mouseup", onUp);
    },
    [jumpAtClient]
  );

  return (
    <div
      className={s.minimapWrap}
      data-canvas-ui="1"
      title="点击或拖拽小地图快速跳转视角"
      onMouseDown={onMouseDown}
    >
      <canvas ref={canvasRef} className={s.minimapCanvas} />
    </div>
  );
}
