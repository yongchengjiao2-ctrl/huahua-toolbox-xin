import { useCallback, useEffect, useState } from "react";
import { createPortal } from "react-dom";
import {
  ArrowLeft,
  ArrowRight,
  ArrowUpRight,
  CheckCircle2,
  Globe,
  MonitorPlay,
  Scissors,
  Sparkles,
  Waypoints,
  X,
} from "lucide-react";
import { clsx } from "@/core/format";
import { navigate } from "@/core/router";
import { Button, HuahuaCat } from "@/ui";
import { showSettings } from "./deskStore";

export const ONBOARDING_SEEN_KEY = "huahua_onboarding_v64_seen";
export const OPEN_ONBOARDING_EVENT = "huahua:open-onboarding";

interface TourStep {
  num: string;
  tag: string;
  title: string;
  summary: string;
  highlights: string[];
  ctaLabel: string;
  icon: React.ComponentType<{ size?: number; className?: string }>;
  accent: string;
  onExperience: () => void;
}

const TOUR_STEPS: TourStep[] = [
  {
    num: "01",
    tag: "WARM STUDIO",
    title: "欢迎使用花花工具箱",
    summary:
      "全新锁定护眼暖白创作界面，告别压抑黑底与臃肿顶栏。支持个人独立模式与团队共享模式一键切换，左下角设置中心更内置「每日时薪计算器」与运行库管理。",
    highlights: [
      "默认锁定舒适暖白纸感界面（#FAF8F4），长时间分镜与审片清爽不刺眼",
      "右上角头像卡片一键切换「个人模式 / 团队共享空间」",
      "设置中心新增「每日时薪计算器」，实时跳动今日已赚金额并支持防窥隐藏",
    ],
    ctaLabel: "体验每日时薪计算器",
    icon: Sparkles,
    accent: "#D9822B",
    onExperience: () => showSettings("wage"),
  },
  {
    num: "02",
    tag: "HUAHUA CANVAS",
    title: "花花画布（原漫剧创作全面升级）",
    summary:
      "左侧点击「花花画布」直达无限节点自由画布，彻底取消顶部多余切换条。灵感快创、短剧分镜、生图生视频与 108+ 技能插件全部原生融为一体。",
    highlights: [
      "灵感快创 & 短剧分镜：一句话剧本拆解角色资产、连续镜头与动态视频",
      "108+ 技能与打戏提示词插件内嵌画布，一键合成节点工作流",
      "零二级顶栏遮挡，释放超过 110px 垂直画布创作空间",
    ],
    ctaLabel: "立即打开花花画布",
    icon: Waypoints,
    accent: "#C96A2B",
    onExperience: () => navigate("yingce-collab-canvas"),
  },
  {
    num: "03",
    tag: "HUAHUA EDIT & POST",
    title: "花花剪辑与后期成片",
    summary:
      "桌面端点击「花花剪辑」即刻弹出底部独立任务栏剪辑软件，绝不内置遮挡主窗口！配套封面生成、文案处理、双模型配音与后期批量成片工具一应俱全。",
    highlights: [
      "独立任务栏剪辑软件：自由在底部任务栏切换主工具箱与花花剪辑窗口",
      "剪辑板块内置：封面生成、文案处理、双模型自动开启 TTS 配音、去字幕、全网云端音效库",
      "后期成片内置：严格步骤智能分集、一屏智能混剪、首帧替换与剪映批处理后台小窗",
    ],
    ctaLabel: "体验花花剪辑工作流",
    icon: Scissors,
    accent: "#E05263",
    onExperience: () => navigate("huahua-edit"),
  },
  {
    num: "04",
    tag: "AI REVIEW & COLLAB",
    title: "AI 积分初审 & 组内联动审片",
    summary:
      "交付成片前可先调用 AI 积分初审自动排查黑边、字幕错漏与音画同步问题；审片主管在线逐帧查看画面并一键指派返修反馈给对应成员。",
    highlights: [
      "上传视频一键发起 AI 初审自动打点，提前拦截低级成片瑕疵",
      "审片主管在线帧级画面批注，精准定位时间码",
      "组内联动闭环：一键指派返修意见并实时追踪修改核验状态",
    ],
    ctaLabel: "进入审片交付工作台",
    icon: MonitorPlay,
    accent: "#149B6E",
    onExperience: () => navigate("review-workspace"),
  },
  {
    num: "05",
    tag: "RANKING & PET AI",
    title: "TikTok 短剧热榜、真实数据日报与桌宠 AI",
    summary:
      "每日掌握海外 TikTok 日/周/月短剧热榜与国内飙升题材拆解，无链接实采追踪剧集数据日报；听歌直连洛雪，右侧摇尾巴花花桌宠随时对话执行指令。",
    highlights: [
      "海外 TikTok 日榜/周榜/月榜短剧排行 + 国内爆火题材原因深度拆解",
      "无需链接输入剧名即可全网实采热度与播放日报，热榜配乐一键直连洛雪音乐",
      "右侧摇尾巴金渐层「花花」桌宠 AI 随时唤醒对话、检索工具并执行工作台指令",
    ],
    ctaLabel: "查看短剧热榜与选品",
    icon: Globe,
    accent: "#2F7CC0",
    onExperience: () => navigate("overseas-drama-ranking"),
  },
];

export function OnboardingTour() {
  const [open, setOpen] = useState(false);
  const [stepIdx, setStepIdx] = useState(0);

  const markSeenAndClose = useCallback(() => {
    try {
      window.localStorage.setItem(ONBOARDING_SEEN_KEY, "1");
    } catch {
      /* ignore */
    }
    setOpen(false);
  }, []);

  useEffect(() => {
    let timer = 0;
    try {
      if (window.localStorage.getItem(ONBOARDING_SEEN_KEY) !== "1") {
        timer = window.setTimeout(() => {
          setStepIdx(0);
          setOpen(true);
        }, 380);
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

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        markSeenAndClose();
      } else if (e.key === "ArrowRight") {
        e.preventDefault();
        setStepIdx((i) => Math.min(TOUR_STEPS.length - 1, i + 1));
      } else if (e.key === "ArrowLeft") {
        e.preventDefault();
        setStepIdx((i) => Math.max(0, i - 1));
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, markSeenAndClose]);

  if (!open) return null;

  const step = TOUR_STEPS[stepIdx] || TOUR_STEPS[0];
  const StepIcon = step.icon;
  const isFirst = stepIdx === 0;
  const isLast = stepIdx === TOUR_STEPS.length - 1;

  return createPortal(
    <div
      className="hh-overlay hh-tour-overlay"
      role="dialog"
      aria-modal="true"
      aria-label="花花工具箱新手功能引导"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) markSeenAndClose();
      }}
    >
      <div className="hh-tour-modal" style={{ ["--tour-accent" as any]: step.accent }}>
        {/* 顶部栏：小猫迎宾 + 步骤进度点 + 跳过 */}
        <div className="hh-tour-head">
          <div className="hh-tour-mascot-wrap">
            <div className="hh-tour-mascot-ring">
              <HuahuaCat size={54} />
            </div>
            <div>
              <div className="hh-tour-eyebrow">
                <span>STEP {step.num} / 05</span>
                <span className="hh-tour-eyebrow__sep">·</span>
                <span>{step.tag}</span>
              </div>
              <div className="hh-tour-brand-hint">花花创作工作室 · 五步快速上手</div>
            </div>
          </div>

          <button
            type="button"
            className="hh-tour-close"
            onClick={markSeenAndClose}
            aria-label="跳过新手引导"
            title="跳过引导 (Esc)"
          >
            <span>跳过引导</span>
            <X size={14} />
          </button>
        </div>

        {/* 步骤指示条 */}
        <div className="hh-tour-dots" role="tablist" aria-label="引导步骤">
          {TOUR_STEPS.map((s, idx) => (
            <button
              key={s.num}
              type="button"
              role="tab"
              aria-selected={idx === stepIdx}
              className={clsx("hh-tour-dot", idx === stepIdx && "hh-tour-dot--active", idx < stepIdx && "hh-tour-dot--done")}
              onClick={() => setStepIdx(idx)}
            >
              <span className="hh-tour-dot__num">{s.num}</span>
              <span className="hh-tour-dot__label">{s.title.split("（")[0]}</span>
            </button>
          ))}
        </div>

        {/* 核心内容区 */}
        <div className="hh-tour-body">
          <div className="hh-tour-title-row">
            <span className="hh-tour-step-icon">
              <StepIcon size={20} />
            </span>
            <h2 className="hh-tour-title">{step.title}</h2>
          </div>

          <p className="hh-tour-summary">{step.summary}</p>

          <ul className="hh-tour-list">
            {step.highlights.map((line, i) => (
              <li key={i} className="hh-tour-list__item">
                <CheckCircle2 size={15} className="hh-tour-list__icon" />
                <span>{line}</span>
              </li>
            ))}
          </ul>
        </div>

        {/* 底部操作条 */}
        <div className="hh-tour-foot">
          <Button
            size="sm"
            variant="soft"
            iconRight={<ArrowUpRight size={13} />}
            onClick={() => {
              markSeenAndClose();
              step.onExperience();
            }}
          >
            立即体验该功能（{step.ctaLabel}）
          </Button>

          <div className="hh-row hh-gap-2">
            <Button
              size="sm"
              variant="ghost"
              icon={<ArrowLeft size={14} />}
              disabled={isFirst}
              onClick={() => setStepIdx((i) => Math.max(0, i - 1))}
            >
              上一步
            </Button>
            {isLast ? (
              <Button
                size="sm"
                variant="primary"
                icon={<Sparkles size={14} />}
                onClick={markSeenAndClose}
              >
                完成引导，开始创作
              </Button>
            ) : (
              <Button
                size="sm"
                variant="primary"
                iconRight={<ArrowRight size={14} />}
                onClick={() => setStepIdx((i) => Math.min(TOUR_STEPS.length - 1, i + 1))}
              >
                下一步 ({stepIdx + 1}/5)
              </Button>
            )}
          </div>
        </div>
      </div>
    </div>,
    document.body
  );
}
