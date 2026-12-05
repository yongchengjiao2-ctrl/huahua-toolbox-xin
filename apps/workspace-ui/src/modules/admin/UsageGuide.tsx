import { useRef, useState } from "react";
import {
  BookOpen,
  Cloud,
  Copy,
  ExternalLink,
  HardDrive,
  Printer,
  RefreshCw,
  ShieldCheck,
  Sparkles,
} from "lucide-react";
import { resolveClientMachineId } from "@/core/conn";
import { copyText } from "@/core/format";
import { navigate } from "@/core/router";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import type { ToolPageProps } from "@/registry/tools";
import {
  Badge,
  Button,
  Dialog,
  Page,
  PageHeader,
  Panel,
  Tabs,
  toast,
} from "@/ui";
import s from "./admin.module.css";

const GUIDE_URL = "/assets/usage-guide/index.html";

export default function UsageGuide({ tool }: ToolPageProps) {
  const license = useSession((st) => st.license);
  const openLogin = useUi((st) => st.openLogin);
  const openLicense = useUi((st) => st.openLicense);

  const iframeRef = useRef<HTMLIFrameElement | null>(null);
  const [tab, setTab] = useState<"embedded" | "quickstart">("embedded");
  const [frameKey, setFrameKey] = useState(0);
  const [previewImg, setPreviewImg] = useState<{ src: string; title: string } | null>(null);

  const machineId = (license && license.machineId) || resolveClientMachineId();

  const handleOpenExternal = () => {
    window.open(GUIDE_URL, "_blank", "noopener,noreferrer");
  };

  const handlePrint = () => {
    if (tab === "embedded" && iframeRef.current?.contentWindow) {
      try {
        iframeRef.current.contentWindow.focus();
        iframeRef.current.contentWindow.print();
        return;
      } catch {
        /* fallback to outer window print */
      }
    }
    window.print();
  };

  const handleCopyMachineId = async () => {
    await copyText(machineId);
    toast.success("已复制本机硬件机器码");
  };

  return (
    <Page width="flush">
      <div className={s.guidePage}>
        <PageHeader
          icon={<tool.Icon />}
          title={tool.name}
          description="离线内置的新电脑安装与开箱上手指南：账号激活、云端联机、剪辑草稿、NAS 交接与排障"
          badge={<Badge tone="success">100% 离线内置</Badge>}
          actions={
            <>
              {tab === "embedded" && (
                <Button icon={<RefreshCw />} onClick={() => setFrameKey((k) => k + 1)}>
                  重新加载
                </Button>
              )}
              <Button icon={<ExternalLink />} onClick={handleOpenExternal}>
                新窗口打开完整图文
              </Button>
              <Button variant="primary" icon={<Printer />} onClick={handlePrint}>
                打印手册
              </Button>
            </>
          }
        />

        <Tabs
          value={tab}
          onChange={setTab}
          items={[
            { value: "embedded", label: "完整离线图文手册", icon: <BookOpen /> },
            { value: "quickstart", label: "快速上手双步图解", icon: <Sparkles /> },
          ]}
        />

        {tab === "embedded" ? (
          <div className={s.guideFrameWrap}>
            <iframe
              key={frameKey}
              ref={iframeRef}
              src={GUIDE_URL}
              title="花花新电脑使用教程"
              className={s.guideIframe}
            />
          </div>
        ) : (
          <div className={s.guideScrollArea}>
            <div className={s.guideStepsGrid}>
            <Panel
              title="第一步：获取本机机器码与登录云端协作"
              subtitle="首次使用建议先确认设备授权与连接模式"
              icon={<Cloud />}
              footer={
                <div className="hh-row-wrap">
                  <Button size="sm" icon={<Copy />} onClick={handleCopyMachineId}>
                    复制本机码 ({machineId.slice(0, 12)}…)
                  </Button>
                  <Button size="sm" icon={<ShieldCheck />} onClick={() => openLicense()}>
                    设备授权
                  </Button>
                  <Button size="sm" variant="primary" onClick={() => openLogin()}>
                    登录 / 切换连接
                  </Button>
                </div>
              }
            >
              <ol className={s.stepList}>
                <li>
                  点击下方或右上角账户菜单中的本机硬件机器码（<code>{machineId}</code>）一键复制，发给管理员绑定或直接输入激活码激活。
                </li>
                <li>
                  在「登录 / 切换连接」中填入团队云端服务器地址并登录账号，自动同步外观偏好、离线租约与群聊通讯录。
                </li>
                <li>
                  在无内网环境或在家办公时，可使用本机离线微内核模式继续完成剪辑、混剪、文案与个人备忘。
                </li>
              </ol>
              <img
                src="/assets/usage-guide/login.png"
                alt="登录与激活示意"
                className={s.guidePreviewImg}
                onClick={() => setPreviewImg({ src: "/assets/usage-guide/login.png", title: "登录与设备激活示意" })}
              />
            </Panel>

            <Panel
              title="第二步：多窗口工作台、即时聊天与 NAS 交接"
              subtitle="五大极简分类 + 可自由拖动窗口 + 独立任务栏窗口"
              icon={<HardDrive />}
              footer={
                <div className="hh-row-wrap">
                  <Button size="sm" onClick={() => navigate("nas-files")}>
                    打开 NAS 共享文件
                  </Button>
                  <Button size="sm" onClick={() => navigate("team-chat")}>
                    打开即时聊天
                  </Button>
                  <Button size="sm" onClick={() => setTab("embedded")}>
                    阅读完整图文教程
                  </Button>
                </div>
              }
            >
              <ol className={s.stepList}>
                <li>
                  左侧栏按五大分类收纳全部工具，点击卡片在工作区以自由拖动、缩放、贴边分屏的窗口打开；按下 <code>Ctrl+K</code> 随时全局直达。
                </li>
                <li>
                  按下 <code>Ctrl+J</code> 打开全局消息抽屉，或一键唤起独立任务栏聊天窗口，剪辑与审片协作互不干扰。
                </li>
                <li>
                  在「NAS 共享文件」与「智能混剪」间快速交接素材与成片，完整排障步骤请切换至「完整离线图文手册」查阅。
                </li>
              </ol>
              <img
                src="/assets/usage-guide/workspace.png"
                alt="工作台总览示意"
                className={s.guidePreviewImg}
                onClick={() => setPreviewImg({ src: "/assets/usage-guide/workspace.png", title: "工作台总览示意" })}
              />
            </Panel>
            </div>
          </div>
        )}
      </div>

      <Dialog
        open={Boolean(previewImg)}
        onClose={() => setPreviewImg(null)}
        title={previewImg?.title || "示意预览"}
        size="xl"
      >
        {previewImg && <img src={previewImg.src} alt={previewImg.title} className={s.lightboxImg} />}
      </Dialog>
    </Page>
  );
}
