import { useCallback, useEffect, useState } from "react";
import { createPortal } from "react-dom";
import {
  ArrowLeft,
  ArrowRight,
  BarChart3,
  BookOpen,
  CheckCircle2,
  Clapperboard,
  Download,
  MousePointerClick,
  Puzzle,
  Scissors,
  Sparkles,
  X,
} from "lucide-react";
import { api } from "@/core/api";
import { effectiveUserId } from "@/core/conn";
import { clsx } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { useSession } from "@/core/session";
import { Button, HuahuaCat, toast } from "@/ui";
import { openSpaceDirect, showDesk } from "./deskStore";
import { goSpace, useMac } from "./mac/macStore";
import { useSplashStore } from "./SplashIntro";
import type { SpaceId } from "@/registry/tools";
import { HuahuaCanvasIcon } from "@/registry/huahuaCanvasIcon";

export const ONBOARDING_SEEN_KEY = "huahua_onboarding_v694_interactive";
export const OPEN_ONBOARDING_EVENT = "huahua:open-onboarding";

/** 引导按账号只出现一次：本机按账号记一份，同时写入账号偏好（换电脑 / 重装后也不再弹出） */
function seenKeyForUser() {
  return `${ONBOARDING_SEEN_KEY}:${effectiveUserId()}`;
}

function hasSeenLocally() {
  try {
    return window.localStorage.getItem(seenKeyForUser()) === "1" || window.localStorage.getItem(ONBOARDING_SEEN_KEY) === "1";
  } catch {
    return false;
  }
}

async function hasSeenOnAccount(): Promise<boolean> {
  try {
    const res = await api("/api/v1/studio/user-preferences", { skipAuthPrompt: true, skipLicensePrompt: true });
    return Boolean(res && res.preferences && res.preferences.onboardingDone);
  } catch {
    return false;
  }
}

function rememberSeen() {
  try {
    window.localStorage.setItem(seenKeyForUser(), "1");
  } catch {
    /* ignore */
  }
  api("/api/v1/studio/user-preferences", {
    method: "POST",
    skipAuthPrompt: true,
    skipLicensePrompt: true,
    body: { onboardingDone: true },
  }).catch(() => undefined);
}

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

/**
 * 严格按左侧导航栏从上到下的真实顺序排列：
 * 01 前期选片 → 02 数据汇总 → 03 花花画布 → 04 花花剪辑（封面/粗剪/配音/去字幕）→ 05 后期成片 → 06 资产与 Skill → 07 831 工具箱
 */
const TOUR_STEPS: InteractiveTourStep[] = [
  {
    num: "01",
    tag: "STEP 1 · 选片入库",
    targetSelector: '[data-tour-id="tour-nav-preselect"]',
    spaceId: "preselect",
    targetName: "前期选片",
    clickPrompt: "点击左侧高亮的「前期选片」",
    title: "第一步：点击打开「前期选片」",
    summary:
      "选平台、贴链接、扫描剧集，勾选集数下载。",
    highlights: [
      "支持抖音、红果短剧、TikTok、哔哩哔哩、YouTube、小红书等",
      "不确定平台时用「智能识别」",
    ],
    icon: Download,
    accent: "#D97706",
  },
  {
    num: "02",
    tag: "STEP 2 · 热榜与数据",
    targetSelector: '[data-tour-id="tour-nav-data"]',
    spaceId: "data",
    targetName: "数据汇总",
    clickPrompt: "点击左侧高亮的「数据汇总」",
    title: "第二步：点击打开「数据汇总」",
    summary:
      "短剧热榜、剧集数据日报、剧集台账、今日任务和个人备忘录。",
    highlights: [
      "剧查查热榜看海外短剧数据，可直达原剧",
      "剧集数据日报跟踪收藏、热度和预约",
    ],
    icon: BarChart3,
    accent: "#2F7CC0",
  },
  {
    num: "03",
    tag: "STEP 3 · 无限画布创作",
    targetSelector: '[data-tour-id="tour-nav-create"]',
    spaceId: "create",
    targetName: "花花画布",
    clickPrompt: "点击左侧高亮的「花花画布」",
    title: "第三步：点击打开「花花画布」",
    summary:
      "无限节点 AI 画布：分镜、生图生视频、短剧流水线和画布 Agent，用花花账号直接进入。",
    highlights: [
      "画布会在独立窗口打开，再点一次可回到原来的画布",
      "模型由站长统一配置，生成前可查看所需积分",
    ],
    icon: HuahuaCanvasIcon,
    accent: "#C96A2B",
  },
  {
    num: "04",
    tag: "STEP 4 · 文案·粗剪·配音·去字幕",
    targetSelector: '[data-tour-id="tour-nav-aiedit"]',
    spaceId: "aiedit",
    targetName: "花花剪辑",
    clickPrompt: "点击左侧高亮的「花花剪辑」",
    title: "第四步：点击打开「花花剪辑」工具组",
    summary:
      "文案处理、剧集粗剪、TTS 配音、音乐音效库、去字幕和黑边检测。",
    highlights: [
      "剧集粗剪直接生成剪映草稿",
      "缺少的运行组件可在「设置 → 运行库」一键下载",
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
    clickPrompt: "点击左侧高亮的「后期成片」",
    title: "第五步：点击打开「后期成片」",
    summary:
      "智能分集、封面生成、智能混剪、审片交付、首帧替换、视频重命名和剪映草稿库。",
    highlights: [
      "智能分集按步骤确认，导出分集视频",
      "审片交付可逐帧打点批注",
    ],
    icon: Clapperboard,
    accent: "#149B6E",
  },
  {
    num: "06",
    tag: "STEP 6 · 资产与实战 Skills",
    targetSelector: '[data-tour-id="tour-nav-skills"]',
    spaceId: "skills",
    targetName: "资产与 Skill",
    clickPrompt: "点击左侧高亮的「资产与 Skill」",
    title: "第六步：点击打开「资产与 Skill」",
    summary:
      "短剧和漫剧的实战 Skill、拉片解析、提示词与 BGM。",
    highlights: [
      "按分类浏览，打开即可查看和复制",
      "可以上传自己的 Skill",
    ],
    icon: Puzzle,
    accent: "#C96A2B",
  },
  {
    num: "07",
    tag: "STEP 7 · 831 工具箱",
    targetSelector: '[data-tour-id="tour-nav-script"]',
    spaceId: "script",
    targetName: "831 工具箱",
    clickPrompt: "最后一步：点击左侧高亮的「831 工具箱」",
    title: "第七步：点击打开「831 工具箱」",
    summary:
      "内嵌 831 网页工作台，右侧是配套工具。",
    highlights: [
      "更多用法见「设置与生态 → 使用教程」",
      "按 Ctrl+J 打开好友聊天",
    ],
    icon: BookOpen,
    accent: "#B45309",
  },
];

function clamp(n: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, n));
}

function setBodyTourActive(active: boolean) {
  if (typeof document === "undefined" || !document.body?.dataset) return;
  if (active) {
    document.body.dataset.tourActive = "1";
  } else {
    delete document.body.dataset.tourActive;
  }
  if (typeof window !== "undefined") {
    window.dispatchEvent(new Event("huahua:tour-state"));
  }
}

export function OnboardingTour() {
  const [open, setOpen] = useState(false);
  const [stepIdx, setStepIdx] = useState(0);
  const [hole, setHole] = useState<SpotlightRect | null>(null);
  const shellStyle = useMac((s) => s.shellStyle);
  const phase = useSession((s) => s.phase);
  const splashActive = useSplashStore((s) => s.active);

  const navigateForSpace = useCallback(
    (spaceId: SpaceId | "home") => {
      if (spaceId === "home") {
        showDesk("home");
      } else if (shellStyle === "mac") {
        goSpace(spaceId);
      } else {
        openSpaceDirect(spaceId);
      }
    },
    [shellStyle]
  );

  const prepareWorkspaceForTour = useCallback(() => {
    setBodyTourActive(true);
    if (usePrefs.getState().compactSidebar) {
      usePrefs.getState().setCompactSidebar(false);
    }
    showDesk("home");
    setStepIdx(0);
    setOpen(true);
  }, []);

  const markSeenAndClose = useCallback((completed = false) => {
    rememberSeen();
    setBodyTourActive(false);
    setOpen(false);
    if (completed) {
      toast.success("🎉 实操引导全部完成！现在可以畅享花花工具箱了");
    }
  }, []);

  useEffect(() => {
    setBodyTourActive(open && !splashActive);
    return () => {
      setBodyTourActive(false);
    };
  }, [open, splashActive]);

  // 严禁在星点开机动画（SplashIntro）播放期间抢跑弹出引导，必须等待进入主工作台且开屏动画完全结束后再启动
  useEffect(() => {
    if (phase !== "ready" || splashActive) return;
    let timer = 0;
    let cancelled = false;
    if (!open && !hasSeenLocally()) {
      void hasSeenOnAccount().then((seenOnAccount) => {
        if (cancelled) return;
        if (seenOnAccount) {
          rememberSeen();
          return;
        }
        timer = window.setTimeout(() => {
          if (useSplashStore.getState().active || useSession.getState().phase !== "ready") return;
          prepareWorkspaceForTour();
        }, 380);
      });
    }
    return () => {
      cancelled = true;
      if (timer) window.clearTimeout(timer);
    };
  }, [phase, splashActive, open, prepareWorkspaceForTour]);

  useEffect(() => {
    const handleOpen = () => {
      if (useSplashStore.getState().active) {
        useSplashStore.getState().closeSplash();
      }
      prepareWorkspaceForTour();
    };
    window.addEventListener(OPEN_ONBOARDING_EVENT, handleOpen);
    return () => {
      window.removeEventListener(OPEN_ONBOARDING_EVENT, handleOpen);
    };
  }, [prepareWorkspaceForTour]);

  const totalSteps = TOUR_STEPS.length;
  const totalLabel = String(totalSteps).padStart(2, "0");
  const step = TOUR_STEPS[stepIdx] || TOUR_STEPS[0];
  const isFirst = stepIdx === 0;
  const isLast = stepIdx === totalSteps - 1;

  // 实时追踪目标按钮位置 + 使用全局捕获阶段（capture=true）精准捕获用户对高亮按钮或内部图标/文字的真实点击
  useEffect(() => {
    if (!open || splashActive) return;

    let rafId = 0;
    let advanceTimer = 0;
    let advancedForStep = false;
    let scrolledIntoView = false;

    const advanceToNext = () => {
      if (advancedForStep) return;
      advancedForStep = true;
      advanceTimer = window.setTimeout(() => {
        if (stepIdx >= totalSteps - 1) {
          markSeenAndClose(true);
        } else {
          setStepIdx((prev) => Math.min(totalSteps - 1, prev + 1));
        }
      }, 150);
    };

    const onWindowClickCapture = (e: MouseEvent) => {
      const target = e.target as Element | null;
      if (!target || typeof target.closest !== "function") return;
      const matched = target.closest(step.targetSelector);
      if (matched) {
        advanceToNext();
      }
    };

    const updateRect = () => {
      const el = document.querySelector(step.targetSelector) as HTMLElement | null;
      if (el) {
        if (!scrolledIntoView) {
          scrolledIntoView = true;
          try {
            el.scrollIntoView({ block: "nearest", inline: "nearest" });
          } catch {
            /* ignore */
          }
        }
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

    window.addEventListener("click", onWindowClickCapture, true);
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
      window.removeEventListener("click", onWindowClickCapture, true);
      window.removeEventListener("keydown", onKey);
    };
  }, [open, splashActive, step.targetSelector, stepIdx, totalSteps, markSeenAndClose]);

  const handleJumpToStep = (targetIdx: number) => {
    const clampedIdx = clamp(targetIdx, 0, totalSteps - 1);
    setStepIdx(clampedIdx);
    if (clampedIdx === 0) {
      navigateForSpace("home");
    } else {
      const prevStep = TOUR_STEPS[clampedIdx - 1];
      if (prevStep) navigateForSpace(prevStep.spaceId);
    }
  };

  const handleSimulateClickAndNext = () => {
    const el = document.querySelector(step.targetSelector) as HTMLElement | null;
    if (el) {
      el.click();
      return;
    }
    navigateForSpace(step.spaceId);
    if (isLast) {
      markSeenAndClose(true);
    } else {
      setStepIdx((i) => Math.min(totalSteps - 1, i + 1));
    }
  };

  if (!open || splashActive || phase !== "ready") return null;

  const StepIcon = step.icon;
  const vw = typeof window !== "undefined" ? window.innerWidth : 1280;
  const vh = typeof window !== "undefined" ? window.innerHeight : 800;

  const holeRight = hole ? hole.left + hole.width : 0;
  const holeBottom = hole ? hole.top + hole.height : 0;

  // 教练卡片与点击指引气泡分栏排布，彻底杜绝气泡与卡片重叠遮挡
  const cardWidth = Math.min(392, vw - 32);
  const cardEstHeight = 368;
  const pillSlotWidth = 198;
  const showSidePill = Boolean(hole && holeRight + pillSlotWidth + cardWidth + 24 <= vw);

  const cardLeft = hole
    ? showSidePill
      ? holeRight + pillSlotWidth + 12
      : holeRight + 20 + cardWidth <= vw - 16
        ? holeRight + 20
        : clamp(hole.left - cardWidth - 20, 16, vw - cardWidth - 16)
    : Math.round((vw - cardWidth) / 2);

  const cardTop = hole
    ? clamp(hole.top - 28, 18, Math.max(18, vh - cardEstHeight - 18))
    : Math.round(Math.max(24, (vh - cardEstHeight) / 2));

  const pillTop = hole
    ? showSidePill
      ? clamp(hole.top + Math.round(hole.height / 2) - 14, 12, vh - 40)
      : hole.top >= 46
        ? hole.top - 36
        : clamp(holeBottom + 8, 12, vh - 40)
    : 12;
  const pillLeft = hole
    ? showSidePill
      ? holeRight + 10
      : clamp(hole.left, 12, vw - 200)
    : 12;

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

          {/* 3. 动态点击指引气泡（与右侧卡片严格分栏无重叠） */}
          <div
            className="hh-spot-pointer-pill"
            style={{
              top: pillTop,
              left: pillLeft,
            }}
            aria-hidden="true"
          >
            <span>{showSidePill ? `👈 点击「${step.targetName}」` : `👇 点击「${step.targetName}」`}</span>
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
          width: cardWidth,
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
                  {step.num} / {totalLabel} · {step.tag}
                </span>
              </div>
              <div className="hh-tour-brand-hint" style={{ fontSize: 13 }}>
                花花实操引导 · 按侧栏顺序点击解锁下一步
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
              onClick={() => handleJumpToStep(idx)}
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
            onClick={() => handleJumpToStep(stepIdx - 1)}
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
