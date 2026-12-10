import { useCallback, useEffect, useState } from "react";
import { createPortal } from "react-dom";
import {
  ArrowLeft,
  ArrowRight,
  BarChart3,
  CheckCircle2,
  Clapperboard,
  Download,
  MousePointerClick,
  Scissors,
  Sparkles,
  Waypoints,
  X,
} from "lucide-react";
import { clsx } from "@/core/format";
import { Button, HuahuaCat, toast } from "@/ui";
import { openSpaceDirect } from "./deskStore";
import { goSpace } from "./mac/macStore";
import { useMac } from "./mac/macStore";
import type { SpaceId } from "@/registry/tools";

export const ONBOARDING_SEEN_KEY = "huahua_onboarding_v68_interactive";
export const OPEN_ONBOARDING_EVENT = "huahua:open-onboarding";

interface SpotlightRect {
  top: number;
  left: number;
  width: number;
  height: number;
}

interface InteractiveTourStep {
  num: string;
  tag: string;
  targetSelector: string;
  spaceId: SpaceId;
  targetName: string;
  clickPrompt: string;
  title: string;
  summary: string;
  highlights: string[];
  icon: React.ComponentType<{ size?: number; className?: string }>;
  accent: string;
}

const TOUR_STEPS: InteractiveTourStep[] = [
  {
    num: "01",
    tag: "STEP 1 · 选片入库",
    targetSelector: '[data-tour-id="tour-nav-preselect"]',
    spaceId: "preselect",
    targetName: "前期选片",
    clickPrompt: "请直接点击左侧高亮的「前期选片」按钮，实际进入选片工作台并解锁下一步",
    title: "第一步：点击打开「前期选片」",
    summary:
      "支持一键无水印批量解析下载 TikTok 与海外短剧剧集，桌面端自动内嵌最新本地下载器并按 01、02、03 编号归档。",
    highlights: [
      "自动加载并内嵌最新本地 TikTok 短剧下载器，无需切出工具箱",
      "剧集下载完成后可一键送入去字幕或花花剪辑二创",
    ],
    icon: Download,
    accent: "#D97706",
  },
  {
    num: "02",
    tag: "STEP 2 · 热榜与配乐",
    targetSelector: '[data-tour-id="tour-nav-data"]',
    spaceId: "data",
    targetName: "数据汇总",
    clickPrompt: "请直接点击左侧高亮的「数据汇总」按钮，查看 TikTok 短剧热榜与热门配乐",
    title: "第二步：点击打开「数据汇总」",
    summary:
      "每日聚合海外 TikTok 短剧榜单、TikTok 数据分析与热门短剧配乐榜；点击任意歌曲即刻联动洛雪单实例搜索播放。",
    highlights: [
      "海外 TikTok 日/周/月短剧热榜 + 国内爆火题材拆解",
      "热门配乐单击即刻联动洛雪音乐跳转搜索播放（底部提示 5 秒自动渐隐）",
    ],
    icon: BarChart3,
    accent: "#2F7CC0",
  },
  {
    num: "03",
    tag: "STEP 3 · 精选资产与实战 Skills",
    targetSelector: '[data-tour-id="tour-nav-skills"]',
    spaceId: "skills",
    targetName: "资产与 Skill",
    clickPrompt: "请直接点击左侧高亮的「资产与 Skill」按钮，体验内置的 1,019 部爆款拉片库、333 种动画提示词与实战 Skills",
    title: "第三步：点击打开「资产与 Skill」",
    summary:
      "内置 16+ 项短剧/漫剧实战创作 Skills、四路 Skills 78 镜真实成片横评、1,019 部爆款短剧与 AI 漫剧深度拉片解析库，以及 333 种可一键复用的动画视觉提示词。",
    highlights: [
      "离线内置 1,019 部短剧/漫剧深度拉片拆解与 333 种动画运镜提示词一键复制",
      "全流程短剧编剧/分镜/多模型视频提示词/兵器视觉导演 Skills 与四路成片测评",
    ],
    icon: Waypoints,
    accent: "#C96A2B",
  },
  {
    num: "04",
    tag: "STEP 4 · 封面·粗剪·配音·去字幕",
    targetSelector: '[data-tour-id="tour-nav-aiedit"]',
    spaceId: "aiedit",
    targetName: "花花剪辑",
    clickPrompt: "请直接点击左侧高亮的「花花剪辑」分类按钮，进入封面出图、FFmpeg+语音粗剪、双模型配音与去字幕",
    title: "第四步：点击打开剪辑创作工具组",
    summary:
      "首月全功能免费开放（无积分制）！内置 Photoshop 静默出图完自动关进程、FFmpeg+离线语音识别全屏粗剪、双模型 TTS 配音与原版花花去字幕（花花画布与花花剪辑主引擎正深度打磨中，敬请期待）。",
    highlights: [
      "所有工具导出目录保存一次永久记忆，重启软件无需重复选择",
      "首月全功能免费畅享，无任何积分扣费门槛",
    ],
    icon: Scissors,
    accent: "#E05263",
  },
  {
    num: "05",
    tag: "STEP 5 · 后期批量成片",
    targetSelector: '[data-tour-id="tour-nav-post"]',
    spaceId: "post",
    targetName: "后期成片",
    clickPrompt: "最后一步：请点击左侧高亮的「后期成片」按钮，立即完成全部实操引导！",
    title: "第五步：点击打开「后期成片」",
    summary:
      "覆盖智能分集、一屏批量混剪、首帧替换与 AI 积分初审 + 组内逐帧审片交付闭环，助你高效批量出片。",
    highlights: [
      "严格步骤智能分集、批量混剪与剪映批处理自动化",
      "成片交付前一键发起 AI 初审打点与团队逐帧批注返修",
    ],
    icon: Clapperboard,
    accent: "#149B6E",
  },
];

function clamp(n: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, n));
}

export function OnboardingTour() {
  const [open, setOpen] = useState(false);
  const [stepIdx, setStepIdx] = useState(0);
  const [hole, setHole] = useState<SpotlightRect | null>(null);
  const shellStyle = useMac((s) => s.shellStyle);

  const markSeenAndClose = useCallback((completed = false) => {
    try {
      window.localStorage.setItem(ONBOARDING_SEEN_KEY, "1");
    } catch {
      /* ignore */
    }
    if (typeof document !== "undefined" && document.body?.dataset) {
      delete document.body.dataset.tourActive;
    }
    setOpen(false);
    if (completed) {
      toast.success("🎉 实操引导完成！现在可以自由探索花花工具箱了");
    }
  }, []);

  useEffect(() => {
    if (typeof document === "undefined" || !document.body?.dataset) return;
    if (open) {
      document.body.dataset.tourActive = "1";
    } else {
      delete document.body.dataset.tourActive;
    }
    return () => {
      delete document.body.dataset.tourActive;
    };
  }, [open]);

  useEffect(() => {
    let timer = 0;
    try {
      if (window.localStorage.getItem(ONBOARDING_SEEN_KEY) !== "1") {
        timer = window.setTimeout(() => {
          setStepIdx(0);
          setOpen(true);
        }, 460);
      }
    } catch {
      /* ignore */
    }

    const handleOpen = () => {
      setStepIdx(0);
      setOpen(true);
    };
    window.addEventListener(OPEN_ONBOARDING_EVENT, handleOpen);
    return () => {
      if (timer) window.clearTimeout(timer);
      window.removeEventListener(OPEN_ONBOARDING_EVENT, handleOpen);
    };
  }, []);

  const step = TOUR_STEPS[stepIdx] || TOUR_STEPS[0];
  const isFirst = stepIdx === 0;
  const isLast = stepIdx === TOUR_STEPS.length - 1;

  // 实时追踪目标按钮位置 + 监听用户在真实界面按钮上的点击以自动进入下一步
  useEffect(() => {
    if (!open) return;

    let rafId = 0;
    let advanceTimer = 0;
    let currentEl: HTMLElement | null = null;
    let advancedForStep = false;

    const handleTargetClick = () => {
      if (advancedForStep) return;
      advancedForStep = true;
      advanceTimer = window.setTimeout(() => {
        if (stepIdx >= TOUR_STEPS.length - 1) {
          markSeenAndClose(true);
        } else {
          setStepIdx((prev) => Math.min(TOUR_STEPS.length - 1, prev + 1));
        }
      }, 180);
    };

    const bindElement = (el: HTMLElement | null) => {
      if (currentEl === el) return;
      if (currentEl) {
        currentEl.removeEventListener("click", handleTargetClick, false);
      }
      currentEl = el;
      if (currentEl) {
        try {
          currentEl.scrollIntoView({ block: "nearest", inline: "nearest" });
        } catch {
          /* ignore */
        }
        currentEl.addEventListener("click", handleTargetClick, false);
      }
    };

    const updateRect = () => {
      const el = document.querySelector(step.targetSelector) as HTMLElement | null;
      bindElement(el);
      if (el) {
        const r = el.getBoundingClientRect();
        if (r.width > 8 && r.height > 8) {
          const pad = 5;
          const next: SpotlightRect = {
            top: Math.max(4, Math.round(r.top - pad)),
            left: Math.max(4, Math.round(r.left - pad)),
            width: Math.round(r.width + pad * 2),
            height: Math.round(r.height + pad * 2),
          };
          setHole((prev) =>
            prev &&
            prev.top === next.top &&
            prev.left === next.left &&
            prev.width === next.width &&
            prev.height === next.height
              ? prev
              : next
          );
        } else {
          setHole(null);
        }
      } else {
        setHole(null);
      }
      rafId = window.requestAnimationFrame(updateRect);
    };

    rafId = window.requestAnimationFrame(updateRect);

    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        markSeenAndClose(false);
      }
    };
    window.addEventListener("keydown", onKey);

    return () => {
      window.cancelAnimationFrame(rafId);
      if (advanceTimer) window.clearTimeout(advanceTimer);
      if (currentEl) {
        currentEl.removeEventListener("click", handleTargetClick, false);
      }
      window.removeEventListener("keydown", onKey);
    };
  }, [open, step.targetSelector, stepIdx, markSeenAndClose]);

  const handleSimulateClickAndNext = () => {
    const el = document.querySelector(step.targetSelector) as HTMLElement | null;
    if (el) {
      el.click();
      return;
    }
    if (shellStyle === "mac") {
      goSpace(step.spaceId);
    } else {
      openSpaceDirect(step.spaceId);
    }
    if (isLast) {
      markSeenAndClose(true);
    } else {
      setStepIdx((i) => Math.min(TOUR_STEPS.length - 1, i + 1));
    }
  };

  if (!open) return null;

  const StepIcon = step.icon;
  const vw = typeof window !== "undefined" ? window.innerWidth : 1280;
  const vh = typeof window !== "undefined" ? window.innerHeight : 800;

  // 计算教练卡片与点击气泡位置（紧贴高亮按钮右侧，自动防越界）
  const cardWidth = Math.min(396, vw - 32);
  const cardEstHeight = 352;
  const cardLeft = hole
    ? hole.left + hole.width + 24 + cardWidth <= vw - 16
      ? hole.left + hole.width + 24
      : clamp(hole.left - cardWidth - 20, 16, vw - cardWidth - 16)
    : Math.round((vw - cardWidth) / 2);
  const cardTop = hole
    ? clamp(hole.top - 24, 18, Math.max(18, vh - cardEstHeight - 18))
    : Math.round(Math.max(24, (vh - cardEstHeight) / 2));

  const holeRight = hole ? hole.left + hole.width : 0;
  const holeBottom = hole ? hole.top + hole.height : 0;

  return createPortal(
    <div
      className="hh-spot-layer"
      role="dialog"
      aria-modal="false"
      aria-label="花花工具箱实操交互引导"
      style={{ ["--spot-accent" as any]: step.accent }}
    >
      {/* 1. 四块镂空遮罩：中间镂空区域零遮挡，鼠标真实点击直接穿透到原界面按钮 */}
      {hole ? (
        <>
          <div
            className="hh-spot-mask"
            style={{ top: 0, left: 0, width: vw, height: hole.top }}
          />
          <div
            className="hh-spot-mask"
            style={{ top: holeBottom, left: 0, width: vw, height: Math.max(0, vh - holeBottom) }}
          />
          <div
            className="hh-spot-mask"
            style={{ top: hole.top, left: 0, width: hole.left, height: hole.height }}
          />
          <div
            className="hh-spot-mask"
            style={{
              top: hole.top,
              left: holeRight,
              width: Math.max(0, vw - holeRight),
              height: hole.height,
            }}
          />

          {/* 2. 高亮镂空呼吸金框（pointer-events: none 不拦截真实点击） */}
          <div
            className="hh-spot-ring"
            style={{
              top: hole.top,
              left: hole.left,
              width: hole.width,
              height: hole.height,
            }}
            aria-hidden="true"
          />

          {/* 3. 动态点击指引气泡 */}
          <div
            className="hh-spot-pointer-pill"
            style={{
              top: clamp(hole.top + Math.round(hole.height / 2) - 14, 12, vh - 40),
              left: clamp(holeRight + 10, 12, vw - 190),
            }}
            aria-hidden="true"
          >
            <span>👈 点击「{step.targetName}」进入下一步</span>
          </div>
        </>
      ) : (
        <div className="hh-spot-mask" style={{ top: 0, left: 0, width: vw, height: vh }} />
      )}

      {/* 4. 悬浮实操引导卡片 */}
      <div
        className="hh-spot-card"
        style={{
          top: cardTop,
          left: cardLeft,
        }}
      >
        <div className="hh-spot-card__head">
          <div className="hh-spot-card__mascot">
            <div className="hh-tour-mascot-ring" style={{ width: 44, height: 44, borderRadius: 13 }}>
              <HuahuaCat size={38} />
            </div>
            <div style={{ minWidth: 0 }}>
              <div className="hh-tour-eyebrow">
                <span>
                  {step.num} / 05 · {step.tag}
                </span>
              </div>
              <div className="hh-tour-brand-hint" style={{ fontSize: 13 }}>
                花花实操引导 · 点击真实按钮解锁下一步
              </div>
            </div>
          </div>

          <button
            type="button"
            className="hh-tour-close"
            onClick={() => markSeenAndClose(false)}
            aria-label="跳过新手引导"
            title="跳过引导 (Esc)"
          >
            <span>跳过</span>
            <X size={13} />
          </button>
        </div>

        <div className="hh-spot-card__steps" role="tablist" aria-label="引导进度">
          {TOUR_STEPS.map((s, idx) => (
            <button
              key={s.num}
              type="button"
              role="tab"
              aria-selected={idx === stepIdx}
              title={`${s.num} ${s.targetName}`}
              className={clsx(
                "hh-spot-step-pill",
                idx === stepIdx && "hh-spot-step-pill--active",
                idx < stepIdx && "hh-spot-step-pill--done"
              )}
              onClick={() => setStepIdx(idx)}
            />
          ))}
        </div>

        <div className="hh-spot-card__body">
          <div className="hh-tour-title-row">
            <span className="hh-tour-step-icon" style={{ width: 34, height: 34, borderRadius: 10 }}>
              <StepIcon size={18} />
            </span>
            <h2 className="hh-tour-title" style={{ fontSize: 16.5, margin: 0 }}>
              {step.title}
            </h2>
          </div>

          <div className="hh-spot-action-hint">
            <MousePointerClick size={16} style={{ flexShrink: 0 }} />
            <span>{step.clickPrompt}</span>
          </div>

          <p className="hh-tour-summary" style={{ fontSize: 12.8, margin: 0 }}>
            {step.summary}
          </p>

          <ul className="hh-tour-list" style={{ padding: "10px 12px", gap: 7 }}>
            {step.highlights.map((line, i) => (
              <li key={i} className="hh-tour-list__item" style={{ fontSize: 12 }}>
                <CheckCircle2 size={14} className="hh-tour-list__icon" />
                <span>{line}</span>
              </li>
            ))}
          </ul>
        </div>

        <div className="hh-spot-card__foot">
          <Button
            size="sm"
            variant="ghost"
            icon={<ArrowLeft size={13} />}
            disabled={isFirst}
            onClick={() => setStepIdx((i) => Math.max(0, i - 1))}
          >
            上一步
          </Button>

          <Button
            size="sm"
            variant="soft"
            icon={isLast ? <Sparkles size={13} /> : undefined}
            iconRight={!isLast ? <ArrowRight size={13} /> : undefined}
            onClick={handleSimulateClickAndNext}
          >
            {isLast ? `点击「${step.targetName}」并完成` : `代我点击「${step.targetName}」`}
          </Button>
        </div>
      </div>
    </div>,
    document.body
  );
}
