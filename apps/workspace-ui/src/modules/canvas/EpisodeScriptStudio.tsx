import { useEffect, useState } from "react";
import { ArrowRight, BookOpen, CheckCircle2, FileText, Save, Sparkles, Wand2, Zap } from "lucide-react";
import { api, errMsg, qs } from "@/core/api";
import { navigate } from "@/core/router";
import { useScriptStore } from "@/modules/script/scriptStore";
import { Badge, Button, Panel, Segmented, Select, Textarea, toast } from "@/ui";
import { useCollabProjectStore, type ProjectEpisode } from "./projectStore";
import type { YingceMeta } from "./types";

interface EpisodeScriptStudioProps {
  yingceMeta: YingceMeta;
  onPushedToCanvas: (roomId?: string, roomState?: any) => void;
}

export function EpisodeScriptStudio({ yingceMeta, onPushedToCanvas }: EpisodeScriptStudioProps) {
  const {
    projects,
    selectedProjectId,
    selectedEpisodeNo,
    activeEpisode,
    setActiveEpisode,
  } = useCollabProjectStore();

  const currentProject = projects.find((p) => p.id === selectedProjectId) || projects[0] || null;
  const projectId = currentProject?.id || "";
  const epNo = selectedEpisodeNo > 0 ? selectedEpisodeNo : 1;

  const [sourceTab, setSourceTab] = useState<"novel" | "original">("novel");
  const [novelText, setNovelText] = useState("");
  const [originalText, setOriginalText] = useState("");
  const [scriptText, setScriptText] = useState("");
  const [epStatus, setEpStatus] = useState<"draft" | "working" | "done">("working");
  const [channelId, setChannelId] = useState("");
  const [selectedModel, setSelectedModel] = useState("");
  const [loading, setLoading] = useState(false);
  const [busyMode, setBusyMode] = useState<"" | "save" | "adapt_original" | "adapt_script" | "push_canvas">("");

  const textChannels = (yingceMeta.channels || []).filter((c) => c.enabled !== false);

  // 拉取当前项目当前集剧本数据
  useEffect(() => {
    if (!projectId) return;
    let cancelled = false;
    setLoading(true);
    api<{ episode?: ProjectEpisode }>(
      `/api/v1/collab/projects/episodes/script${qs({ projectId, episodeNo: String(epNo) })}`,
      { skipAuthPrompt: true }
    )
      .then((res) => {
        if (cancelled) return;
        const ep = res?.episode || activeEpisode;
        if (ep) {
          setNovelText(ep.novelText || "");
          setOriginalText(ep.originalText || "");
          setScriptText(ep.scriptText || "");
          setEpStatus((ep.status as any) || "working");
          setActiveEpisode(ep);
        }
      })
      .catch(() => {
        if (cancelled || !activeEpisode) return;
        setNovelText(activeEpisode.novelText || "");
        setOriginalText(activeEpisode.originalText || "");
        setScriptText(activeEpisode.scriptText || "");
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [projectId, epNo]);

  const runAction = async (mode: "save" | "adapt_original" | "adapt_script" | "push_canvas") => {
    if (!projectId) {
      toast.warning("请先选择或创建漫剧项目");
      return;
    }
    setBusyMode(mode);
    try {
      const res = await api<{
        episode?: ProjectEpisode;
        generatedText?: string;
        usedModel?: string;
        usedRealChannel?: boolean;
        imported?: { state?: any; State?: any };
      }>("/api/v1/collab/projects/episodes/script", {
        method: "POST",
        body: {
          projectId,
          episodeNo: epNo,
          mode,
          novelText,
          originalText,
          scriptText,
          status: epStatus,
          channelId: channelId || undefined,
          selectedModel: selectedModel || undefined,
        },
      });
      if (res?.episode) {
        setActiveEpisode(res.episode);
        setNovelText(res.episode.novelText ?? novelText);
        setOriginalText(res.episode.originalText ?? originalText);
        setScriptText(res.episode.scriptText ?? scriptText);
      }
      if (mode === "adapt_original") {
        setSourceTab("original");
        toast.success(res.usedRealChannel ? `AI 小说改原创完成 (${res.usedModel || ""})` : "已生成原创故事大纲");
      } else if (mode === "adapt_script") {
        toast.success(res.usedRealChannel ? `AI 改编剧本完成 (${res.usedModel || ""})` : "已改编标准分场剧本");
      } else if (mode === "save") {
        toast.success("分集剧本已保存");
      } else if (mode === "push_canvas") {
        toast.success("已推送分场与角色/分镜节点到本集画布");
        onPushedToCanvas(res.episode?.roomId, res.imported?.state || res.imported?.State);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyMode("");
    }
  };

  const handleSendTo831 = () => {
    const title = currentProject ? `${currentProject.title}-第${epNo}集` : `第${epNo}集`;
    const body = (scriptText || originalText || novelText).trim();
    if (!body) {
      toast.warning("当前集剧本内容为空");
      return;
    }
    useScriptStore.getState().setAddDraft({ title, body });
    navigate("831-add-script");
  };

  return (
    <div
      style={{
        flex: 1,
        minHeight: 0,
        overflow: "auto",
        padding: 14,
        display: "flex",
        flexDirection: "column",
        gap: 12,
        background: "var(--bg)",
      }}
    >
      {/* 顶部工具条 */}
      <div
        style={{
          display: "flex",
          alignItems: "center",
          justifyContent: "space-between",
          gap: 10,
          flexWrap: "wrap",
          padding: "8px 12px",
          borderRadius: "var(--r-md)",
          border: "1px solid var(--border)",
          background: "var(--surface)",
        }}
      >
        <div style={{ display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
          <Badge tone="accent">
            {currentProject ? `《${currentProject.title}》 · 第${String(epNo).padStart(2, "0")}集` : `第${epNo}集`}
          </Badge>
          <Select
            size="sm"
            value={channelId}
            onChange={(e) => {
              const cid = e.target.value;
              setChannelId(cid);
              const ch = textChannels.find((c) => c.id === cid);
              if (ch?.defaultModel) setSelectedModel(ch.defaultModel);
            }}
            style={{ width: 170 }}
            options={[
              { value: "", label: "模型渠道：自动/离线" },
              ...textChannels.map((c) => ({ value: c.id, label: c.name })),
            ]}
          />
          <Select
            size="sm"
            value={epStatus}
            onChange={(e) => setEpStatus(e.target.value as any)}
            style={{ width: 100 }}
            options={[
              { value: "draft", label: "草稿" },
              { value: "working", label: "制作中" },
              { value: "done", label: "已定稿" },
            ]}
          />
        </div>

        <div style={{ display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
          <Button
            size="sm"
            variant="secondary"
            icon={<Sparkles size={13} />}
            loading={busyMode === "adapt_original"}
            onClick={() => runAction("adapt_original")}
          >
            小说改原创
          </Button>
          <Button
            size="sm"
            variant="secondary"
            icon={<Wand2 size={13} />}
            loading={busyMode === "adapt_script"}
            onClick={() => runAction("adapt_script")}
          >
            小说改剧本
          </Button>
          <Button
            size="sm"
            icon={<Save size={13} />}
            loading={busyMode === "save"}
            onClick={() => runAction("save")}
          >
            保存草稿
          </Button>
          <Button
            size="sm"
            variant="primary"
            icon={<ArrowRight size={13} />}
            loading={busyMode === "push_canvas"}
            onClick={() => runAction("push_canvas")}
          >
            推送到本集画布
          </Button>
          <Button size="sm" variant="secondary" icon={<Zap size={13} />} onClick={handleSendTo831}>
            送入 831
          </Button>
        </div>
      </div>

      {/* 双栏对照编辑区 */}
      <div
        style={{
          flex: 1,
          minHeight: 420,
          display: "grid",
          gridTemplateColumns: "minmax(0, 1fr) minmax(0, 1.15fr)",
          gap: 12,
        }}
      >
        <Panel
          title={sourceTab === "novel" ? "原著小说输入" : "小说改原创故事稿"}
          icon={<BookOpen size={14} />}
          actions={
            <Segmented
              value={sourceTab}
              onChange={setSourceTab}
              items={[
                { value: "novel", label: "小说原文" },
                { value: "original", label: "原创故事" },
              ]}
            />
          }
          bodyStyle={{ display: "flex", flexDirection: "column", height: "100%" }}
        >
          {sourceTab === "novel" ? (
            <Textarea
              value={novelText}
              onChange={(e) => setNovelText(e.target.value)}
              placeholder="粘贴本集对应的小说章节原文，支持一键「小说改原创」或直接「小说改剧本」..."
              style={{ flex: 1, minHeight: 360, resize: "vertical", lineHeight: 1.7 }}
              disabled={loading}
            />
          ) : (
            <Textarea
              value={originalText}
              onChange={(e) => setOriginalText(e.target.value)}
              placeholder="点击顶部「小说改原创」自动重写并提炼原创人设与冲突，也可在此手动精修..."
              style={{ flex: 1, minHeight: 360, resize: "vertical", lineHeight: 1.7 }}
              disabled={loading}
            />
          )}
        </Panel>

        <Panel
          title="分集标准剧本"
          icon={<FileText size={14} />}
          actions={
            <Badge tone="success">
              <CheckCircle2 size={11} style={{ marginRight: 4 }} />
              按【第X场】自动拆入画布
            </Badge>
          }
          bodyStyle={{ display: "flex", flexDirection: "column", height: "100%" }}
        >
          <Textarea
            value={scriptText}
            onChange={(e) => setScriptText(e.target.value)}
            placeholder={"建议格式：\n【第1场】雪夜·古刹（夜·内景）\n人物：陆沉舟\n陆沉舟（低声）：风雪已至。\n\n推送到画布时将自动按场次拆解剧本与分镜节点。"}
            style={{ flex: 1, minHeight: 360, resize: "vertical", lineHeight: 1.7 }}
            disabled={loading}
          />
        </Panel>
      </div>
    </div>
  );
}
