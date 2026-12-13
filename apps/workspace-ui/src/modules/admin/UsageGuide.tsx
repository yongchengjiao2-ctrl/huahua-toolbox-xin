import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  ArrowRight,
  BarChart3,
  Clapperboard,
  Crown,
  Download,
  Gamepad2,
  LayoutGrid,
  LogIn,
  MessagesSquare,
  Printer,
  Puzzle,
  Scissors,
  Settings,
} from "lucide-react";
import { navigate } from "@/core/router";
import { useUi } from "@/core/ui-store";
import type { ToolPageProps } from "@/registry/tools";
import { Button, Page, PageHeader } from "@/ui";
import s from "./UsageGuide.module.css";

interface Item {
  name: string;
  /** 点击“打开”跳转的工具 ID */
  tool?: string;
  steps: ReactNode[];
}

interface Section {
  id: string;
  title: string;
  icon: React.ComponentType<{ size?: number }>;
  intro: string;
  items: Item[];
}

const K = ({ children }: { children: ReactNode }) => <kbd className={s.kbd}>{children}</kbd>;
const B = ({ children }: { children: ReactNode }) => <b className={s.btn}>{children}</b>;

const SECTIONS: Section[] = [
  {
    id: "start",
    title: "安装与登录",
    icon: LogIn,
    intro: "一个账号在官网和桌面端通用。",
    items: [
      {
        name: "安装",
        steps: [
          <>运行安装包，按提示完成安装。</>,
          <>剪辑类工具需要 FFmpeg 和语音识别组件。缺少时打开「设置 → 运行库」，点 <B>全部下载</B>。</>,
        ],
      },
      {
        name: "登录与注册",
        steps: [
          <>点 <B>使用 Google 登录</B>，在弹出的浏览器里选择 Google 账号，完成后回到工具箱即已登录。首次登录自动创建账号。</>,
          <>也可以输入邮箱或用户名和密码，点 <B>登录</B>。</>,
          <>没有账号点 <B>注册新账号</B>；以前用用户名注册的老账号，点 <B>老账号绑定邮箱</B>。</>,
          <>同一账号同一时间只能在一台电脑上登录。</>,
        ],
      },
    ],
  },
  {
    id: "desk",
    title: "工作台",
    icon: LayoutGrid,
    intro: "左侧栏是全部工具分类，底部程序坞放常用工具。",
    items: [
      {
        name: "找工具",
        steps: [
          <>左侧栏按分类排列：前期选片、数据汇总、花花剪辑、后期成片、资产与 Skill、休闲娱乐、831 工具箱。</>,
          <>按 <K>Ctrl</K> + <K>K</K> 搜索工具，按 <K>Ctrl</K> + <K>J</K> 打开好友聊天。</>,
        ],
      },
    ],
  },
  {
    id: "preselect",
    title: "前期选片",
    icon: Download,
    intro: "支持抖音、红果短剧、TikTok、哔哩哔哩、YouTube、小红书和其他网站。",
    items: [
      {
        name: "主流视频下载",
        tool: "tiktok-drama-downloader",
        steps: [
          <>选择平台，或保持「智能识别」。</>,
          <>粘贴剧集或视频链接，扫描出全部集数。</>,
          <>勾选要下载的集数，开始下载。</>,
        ],
      },
    ],
  },
  {
    id: "data",
    title: "数据汇总",
    icon: BarChart3,
    intro: "热榜、剧集数据和每天的工作记录。",
    items: [
      { name: "剧查查热榜", tool: "overseas-drama-ranking", steps: [<>查看海外短剧热榜和各剧数据。</>] },
      { name: "剧集数据日报", tool: "drama-metrics", steps: [<>添加要跟踪的剧，查看收藏、热度、预约和历史曲线。</>] },
      { name: "剧集台账", tool: "drama-registry", steps: [<>登记剧集进度、成员分工和交付状态。</>] },
      { name: "今日任务", tool: "daily-work", steps: [<>按上午、下午排当天的任务，做完勾选核对。</>] },
      { name: "个人备忘录", tool: "personal-memo", steps: [<>记文字、贴图片、看 PDF，内容自动保存。</>] },
    ],
  },
  {
    id: "edit",
    title: "花花剪辑",
    icon: Scissors,
    intro: "文案、粗剪、配音、音乐和画面处理。",
    items: [
      { name: "文案处理", tool: "copywriting", steps: [<>提取台词、清洗字幕，导出 Word 文档。</>] },
      {
        name: "剧集粗剪",
        tool: "drama-roughcut",
        steps: [
          <>先看页面顶部的环境检查，缺少 FFmpeg 或语音识别模型时按提示下载。</>,
          <>选择素材和台词，开始粗剪，生成 9:16 或 16:9 的剪映草稿。</>,
          <>在剪映里打开草稿继续精剪。</>,
        ],
      },
      { name: "TTS 配音", tool: "tts-studio", steps: [<>上传参考音色，输入文案，生成多角色配音并试听导出。</>] },
      { name: "音乐音效库", tool: "audio-library", steps: [<>按分类检索音乐和音效，点击即可试听。</>] },
      { name: "去字幕", tool: "subtitle-removal", steps: [<>选择视频，框出字幕区域，开始擦除。</>] },
      { name: "黑边检测", tool: "video-border-detector", steps: [<>批量扫描视频的黑帧和黑边，报告里列出问题时间点。</>] },
    ],
  },
  {
    id: "post",
    title: "后期成片",
    icon: Clapperboard,
    intro: "分集、封面、混剪、审片和交付整理。",
    items: [
      { name: "智能分集", tool: "series-workflow", steps: [<>选择成片，按步骤确认分集点和画幅，导出分集视频。</>] },
      { name: "封面生成", tool: "cover-generator", steps: [<>选择模板，批量生成剧集封面。</>] },
      { name: "智能混剪", tool: "smart-mix", steps: [<>导入多段素材，按设置自动混剪出片。</>] },
      { name: "审片交付", tool: "review-workspace", steps: [<>逐帧播放成片，打点写批注，跟踪返修状态。</>] },
      { name: "首帧替换", tool: "first-frame", steps: [<>批量替换视频首帧，封面按编号自动对应。</>] },
      { name: "视频重命名", tool: "video-sequence-rename", steps: [<>按集数顺序批量规范命名。</>] },
      { name: "剪映草稿库", tool: "jianying-draft-library", steps: [<>上传、还原剪映草稿，管理草稿版本。</>] },
    ],
  },
  {
    id: "skills",
    title: "资产与 Skill",
    icon: Puzzle,
    intro: "短剧和漫剧的实战 Skill、拉片解析、提示词与 BGM。",
    items: [{ name: "Skill 库", tool: "skill-hub", steps: [<>按分类浏览 Skill 和制作规范，可上传自己的 Skill，也可打包下载。</>] }],
  },
  {
    id: "chat",
    title: "好友聊天",
    icon: MessagesSquare,
    intro: "聊天记录只保存在你自己的电脑上。",
    items: [
      {
        name: "加好友",
        tool: "team-chat",
        steps: [
          <>打开聊天，切到 <B>好友</B>，输入对方的好友号（如 HH-XXXXXX）、用户名、手机号或昵称搜索。</>,
          <>在结果里点 <B>加好友</B>，对方在 <B>申请</B> 里同意后即成为好友。</>,
        ],
      },
      {
        name: "私聊与群聊",
        steps: [
          <>选中好友即可私聊，可以发文字、图片和语音。</>,
          <>点 <B>建群</B>，填写群名并勾选好友。群成员只能从自己的好友里拉。</>,
        ],
      },
      {
        name: "聊天记录",
        steps: [
          <>服务器只负责转发消息，不保存聊天内容。对方离线时，消息最多暂存 3 天，上线后送达。</>,
          <>在「设置 → 聊天记录」里查看占用空间、<B>更改位置</B> 或 <B>清除</B>。清除后无法找回。</>,
        ],
      },
    ],
  },
  {
    id: "lounge",
    title: "休闲娱乐与 831 工具箱",
    icon: Gamepad2,
    intro: "影视、音乐、小游戏、桌宠，以及 831 网页工作台。",
    items: [
      { name: "影音与单机游戏", tool: "entertainment-suite", steps: [<>花花影视、洛雪音乐和单机小游戏。</>] },
      { name: "花花桌宠", tool: "desktop-pet", steps: [<>透明置顶的桌面宠物，可以自由缩放。</>] },
      { name: "831 工具箱", tool: "831-episode-download", steps: [<>内嵌 831 网页工作台，右侧是配套工具。</>] },
    ],
  },
  {
    id: "member",
    title: "会员",
    icon: Crown,
    intro: "新账号首月免费。",
    items: [
      {
        name: "开通会员",
        tool: "membership-center",
        steps: [<>首月免费结束后，可选连续包月 ¥30 / 月或单月 ¥39，也可以单独购买积分包。</>],
      },
    ],
  },
  {
    id: "settings",
    title: "设置与帮助",
    icon: Settings,
    intro: "点右上角齿轮进入设置。",
    items: [
      {
        name: "设置",
        steps: [
          <>个人资料：头像、昵称和密码。</>,
          <>运行库：查看必备组件是否可用，缺少的一键下载。</>,
          <>聊天记录：存放位置和清除。</>,
        ],
      },
      { name: "遇到问题", tool: "bug-feedback", steps: [<>在「设置 → 客服与反馈」联系客服，或提交 Bug 反馈。</>] },
    ],
  },
];

export default function UsageGuide({ tool }: ToolPageProps) {
  const [active, setActive] = useState(SECTIONS[0].id);
  const bodyRef = useRef<HTMLDivElement | null>(null);
  const openLogin = useUi((st) => st.openLogin);

  useEffect(() => {
    const root = bodyRef.current;
    if (!root) return;
    const obs = new IntersectionObserver(
      (entries) => {
        const vis = entries.filter((e) => e.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top);
        if (vis[0]) setActive(vis[0].target.id.replace(/^guide-/, ""));
      },
      { root, rootMargin: "0px 0px -70% 0px" }
    );
    root.querySelectorAll("section[id^='guide-']").forEach((el) => obs.observe(el));
    return () => obs.disconnect();
  }, []);

  const jump = (id: string) => {
    setActive(id);
    document.getElementById(`guide-${id}`)?.scrollIntoView({ behavior: "smooth", block: "start" });
  };

  return (
    <Page width="flush">
      <div className={s.page}>
        <PageHeader
          icon={<tool.Icon />}
          title={tool.name}
          description="花花工具箱新版使用说明"
          actions={
            <Button icon={<Printer />} onClick={() => window.print()}>
              打印
            </Button>
          }
        />
        <div className={s.layout}>
          <nav className={s.toc} aria-label="目录">
            {SECTIONS.map((sec, i) => (
              <button
                key={sec.id}
                type="button"
                className={active === sec.id ? `${s.tocItem} ${s.tocActive}` : s.tocItem}
                onClick={() => jump(sec.id)}
              >
                <span className={s.tocNum}>{String(i + 1).padStart(2, "0")}</span>
                {sec.title}
              </button>
            ))}
          </nav>
          <div className={s.body} ref={bodyRef}>
            {SECTIONS.map((sec, i) => {
              const Icon = sec.icon;
              return (
                <section key={sec.id} id={`guide-${sec.id}`} className={s.section}>
                  <header className={s.secHead}>
                    <span className={s.secIcon}>
                      <Icon size={18} />
                    </span>
                    <div>
                      <h2 className={s.secTitle}>
                        <span className={s.secNum}>{String(i + 1).padStart(2, "0")}</span>
                        {sec.title}
                      </h2>
                      <p className={s.secIntro}>{sec.intro}</p>
                    </div>
                  </header>
                  {sec.items.map((it) => (
                    <div key={it.name} className={s.item}>
                      <div className={s.itemHead}>
                        <h3 className={s.itemTitle}>{it.name}</h3>
                        {it.tool && (
                          <button type="button" className={s.openBtn} onClick={() => navigate(it.tool!)}>
                            打开 <ArrowRight size={13} />
                          </button>
                        )}
                        {sec.id === "start" && it.name === "登录与注册" && (
                          <button type="button" className={s.openBtn} onClick={() => openLogin()}>
                            账号登录 <ArrowRight size={13} />
                          </button>
                        )}
                      </div>
                      <ol className={s.steps}>
                        {it.steps.map((st, k) => (
                          <li key={k}>{st}</li>
                        ))}
                      </ol>
                    </div>
                  ))}
                </section>
              );
            })}
          </div>
        </div>
      </div>
    </Page>
  );
}
