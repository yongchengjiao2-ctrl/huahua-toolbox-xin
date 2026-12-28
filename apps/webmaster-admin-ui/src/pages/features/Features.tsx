/* 功能与剪辑方案：功能管理（含编辑器、旧配置、Skill 排行）· 提示词偏好 · 应用登记 · 本地试验 */
import { useCallback, useEffect, useRef, useState } from "react";
import { useToast } from "@hh/ui";
import { request, session } from "@/api/client";
import { CutLockBanner, useCutLock } from "@/components/CutLock";
import { PageHeader } from "@/components/PageHeader";
import { NoAccess, SubTabs, useSubTab } from "@/components/kit";
import { EditorDialogs, engineState, useFeatureEditor, type FeatureItem } from "@/engines/host";
import { canSee } from "@/access";
import { isSoundFeature } from "@/lib/sound";
import { useAuth } from "@/store/auth";
import { useApp } from "@/store/app";
import { Applications } from "./Applications";
import { FeatureList } from "./FeatureList";
import { Prompts } from "./Prompts";
import { SkillLab } from "./SkillLab";

const TABS = [
  { value: "models", label: "功能管理" },
  { value: "prompts", label: "提示词偏好" },
  { value: "apps", label: "应用登记" },
  { value: "lab", label: "本地试验" },
];

export function FeaturesPage() {
  const t = useSubTab("features", TABS);
  const role = useAuth((s) => s.role);
  const goSub = useApp((s) => s.goSub);
  const go = useApp((s) => s.go);
  const toast = useToast();
  const [items, setItems] = useState<FeatureItem[] | null>(null);
  const [error, setError] = useState("");
  const [closed, setClosed] = useState(0);
  const lock = useCutLock();
  const view = t.current === "apps" ? "applications" : "features";
  // 编辑器读 state.tab 判断「跳到应用页 / AI 设置」；随分栏更新
  const state = useRef(engineState(role, view, () => session.token));
  state.current.tab = view;

  const reload = useCallback(async () => {
    setItems(null);
    setError("");
    try {
      const data = await request<{ items: FeatureItem[] }>("/api/v1/webmaster/features", { query: { appId: "cut" } });
      setItems(data.items);
      return data.items;
    } catch (e) {
      setError((e as Error).message);
      return null;
    }
  }, []);

  const openEditor = useFeatureEditor({
    state: state.current,
    lock,
    saved: (list) => setItems(list),
    jump: (tab, id) => {
      const sub = tab === "applications" ? "apps" : "models";
      goSub("features", sub, id ? ["edit", id] : undefined);
    },
    onClose: () => setClosed((n) => n + 1),
  });
  const open = useCallback(
    (item: FeatureItem, detail?: { routeId?: string; channelId?: string; modelId?: string; skillId?: string }) => {
      // 声音设计的单价、模型和开关只在它自己的页面改，不进功能编辑器（包括带功能编号的旧地址）
      if (!isSoundFeature(item)) openEditor(item, detail);
      else if (canSee(role, "sound")) go("sound");
      else toast.show({ tone: "info", title: `「${item.name}」在声音设计页管理`, description: "只有站长能打开" });
    },
    [openEditor, role, go, toast],
  );

  // 地址 #/features/models/edit/<featureId>/<routeId>/<channelId>/<modelId>/<skillId>：打开对应编辑器（旧版 ?tab=features&featureId=&routeId=）
  const [editArgs] = [t.args[0] === "edit" ? t.args.slice(1) : null];
  const pending = useRef<string[] | null>(null);
  useEffect(() => {
    if (editArgs) pending.current = editArgs;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [editArgs?.join("/")]);
  useEffect(() => {
    const a = pending.current;
    if (!a || !items) return;
    pending.current = null;
    t.replaceArgs([]);
    const item = items.find((f) => f.featureId === a[0]);
    if (!item) {
      toast.show({ tone: "warning", title: "未找到功能，请刷新草稿" });
      return;
    }
    if (!(document.getElementById("featureDialog") as HTMLDialogElement | null)?.open) open(item, { routeId: a[1], channelId: a[2], modelId: a[3], skillId: a[4] });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [items, editArgs?.join("/")]);

  const label = TABS.find((x) => x.value === t.current)!.label;
  return (
    <div className="adm-page">
      <PageHeader title="功能与剪辑方案" subtitle="功能目录、模型与 Skill、提示词、应用登记" actions={<SubTabs label="功能分栏" tabs={t.visible} value={t.current} onChange={(v) => t.set(v)} />} />
      {t.allowed && t.current === "apps" ? (
        <CutLockBanner>其他云端 AI 已关闭，剪辑功能的配置只能查看；应用登记照常修改。</CutLockBanner>
      ) : (
        t.allowed && t.current !== "lab" && <CutLockBanner />
      )}
      {!t.allowed ? (
        <NoAccess page="features" sub={t.current} label={label} />
      ) : t.current === "prompts" ? (
        <Prompts args={t.args} />
      ) : t.current === "lab" ? (
        <SkillLab />
      ) : t.current === "apps" ? (
        <>
          <FeatureList view="applications" items={items} error={error} reload={reload} open={open} closedTick={closed} />
          <Applications />
        </>
      ) : (
        <FeatureList view="features" items={items} error={error} reload={reload} open={open} closedTick={closed} />
      )}
      <EditorDialogs />
    </div>
  );
}
