import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  CheckCircle2,
  ClipboardList,
  Copy,
  Download,
  FolderOpen,
  FolderTree,
  ImageOff,
  RefreshCw,
  ShieldCheck,
  Trash2,
  Upload,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg, qs, readFileAsDataUrl } from "@/core/api";
import { copyText } from "@/core/format";
import {
  Alert,
  Badge,
  Button,
  Checkbox,
  Dialog,
  Dropzone,
  EmptyState,
  Field,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  SearchInput,
  Segmented,
  Select,
  StatCard,
  Table,
  Tabs,
  Textarea,
  toast,
  useFilePicker,
} from "@/ui";
import { Remote831Bar } from "./Remote831Bar";
import { Assistant831Nav } from "./Assistant831Nav";
import {
  ASSET_CATEGORIES,
  useScriptStore,
  type AssetCategoryLabel,
  type AssetMatchRow,
  type AssetProcessSummary,
  type RemoteAssetCard,
  type RemoteAssetUploadOutcome,
} from "./scriptStore";
import s from "./script.module.css";

const IMAGE_ACCEPT = ".png,.jpg,.jpeg,.webp,.gif,.bmp";
type AssetTab = "upload" | "process";

export default function AssetUpload({ tool }: ToolPageProps) {
  const session = useScriptStore((st) => st.remoteSession);
  const creationId = useScriptStore((st) => st.selectedCreationId);
  const category = useScriptStore((st) => st.assetCategory);
  const setCategory = useScriptStore((st) => st.setAssetCategory);

  const [activeTab, setActiveTab] = useState<AssetTab>("upload");

  // --- Tab 1: Remote Asset Scan & Append-Safe Upload ---
  const [cards, setCards] = useState<RemoteAssetCard[]>([]);
  const [loading, setLoading] = useState(false);
  const [cardSearch, setCardSearch] = useState("");
  const [stagedFiles, setStagedFiles] = useState<File[]>([]);
  const [matchPreview, setMatchPreview] = useState<AssetMatchRow[]>([]);
  const [manualOverrides, setManualOverrides] = useState<Record<string, number>>({});
  const [matching, setMatching] = useState(false);
  const [skipExisting, setSkipExisting] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [lastResults, setLastResults] = useState<RemoteAssetUploadOutcome[] | null>(null);
  const [previewCard, setPreviewCard] = useState<RemoteAssetCard | null>(null);

  const folderInputRef = useRef<HTMLInputElement | null>(null);

  // --- Tab 2: Asset Process Summary (/api/chapterMaterial/queryByCreationId) ---
  const [procStyle, setProcStyle] = useState("");
  const [procScriptRef, setProcScriptRef] = useState("");
  const [procWithPrompt, setProcWithPrompt] = useState(true);
  const [procLoading, setProcLoading] = useState(false);
  const [procSummary, setProcSummary] = useState<AssetProcessSummary | null>(null);

  const loadRemoteAssets = useCallback(async (cid: string, cat: AssetCategoryLabel) => {
    if (!cid) {
      setCards([]);
      return;
    }
    setLoading(true);
    try {
      const res = await api.get<{ cards: RemoteAssetCard[] }>(
        `/api/v1/831/remote/assets${qs({ creationId: cid, category: cat })}`
      );
      setCards(res.cards || []);
    } catch (e) {
      toast.error(errMsg(e));
      setCards([]);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (creationId && session?.connected && activeTab === "upload") {
      void loadRemoteAssets(creationId, category);
    }
  }, [creationId, session?.connected, category, activeTab, loadRemoteAssets]);

  const filteredCards = useMemo(() => {
    const q = cardSearch.trim().toLowerCase();
    if (!q) return cards;
    return cards.filter((c) => c.name.toLowerCase().includes(q));
  }, [cards, cardSearch]);

  const cardById = useMemo(() => {
    const m = new Map<string, RemoteAssetCard>();
    cards.forEach((c) => m.set(c.id, c));
    return m;
  }, [cards]);

  const runMatch = useCallback(
    async (files: File[], cid: string, cat: AssetCategoryLabel) => {
      if (!files.length) return;
      if (!cid) {
        toast.warning("请先在上方登录 831 并选择作品");
        return;
      }
      setStagedFiles(files);
      setManualOverrides({});
      setLastResults(null);
      setMatching(true);
      try {
        const res = await api.post<{ plan: AssetMatchRow[]; cards: RemoteAssetCard[] }>("/api/v1/831/remote/assets/match", {
          creationId: cid,
          category: cat,
          files: files.map((f) => ({
            name: f.name,
            relativePath: (f as File & { webkitRelativePath?: string }).webkitRelativePath || "",
          })),
        });
        if (res.cards) setCards(res.cards);
        setMatchPreview(res.plan || []);
        const autoCnt = (res.plan || []).filter((r) => r.status === "auto_matched").length;
        toast.success(`已分析 ${files.length} 个本地图片，自动匹配 ${autoCnt} 项 831 远端资产（≥70%）`);
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setMatching(false);
      }
    },
    []
  );

  const handleFilesSelected = (files: File[]) => {
    const valid = files.filter((f) => /\.(png|jpe?g|webp|gif|bmp)$/i.test(f.name));
    if (!valid.length) {
      toast.warning("请选择包含 PNG / JPG / WEBP / GIF / BMP 图片的文件或文件夹");
      return;
    }
    void runMatch(valid, creationId, category);
  };

  const [pickFiles, filePickerNode] = useFilePicker(handleFilesSelected, {
    accept: IMAGE_ACCEPT,
    multiple: true,
  });

  const selectedUploadCount = useMemo(() => {
    let count = 0;
    for (const row of matchPreview) {
      const cardId = row.card.id;
      const chosenIdx =
        manualOverrides[cardId] !== undefined ? Number(manualOverrides[cardId]) : Number(row.selectedIndex);
      if (chosenIdx >= 0 && stagedFiles[chosenIdx]) count++;
    }
    return count;
  }, [matchPreview, manualOverrides, stagedFiles]);

  const handleBatchUpload = async () => {
    if (!creationId) return toast.warning("请先选择 831 作品");
    if (!stagedFiles.length) return;
    setUploading(true);
    try {
      const queue: Array<{
        cardId: string;
        groupId: string;
        cardName: string;
        category: string;
        fileName: string;
        base64: string;
        skipExisting: boolean;
      }> = [];

      for (const row of matchPreview) {
        const cardId = row.card.id;
        const fIdx =
          manualOverrides[cardId] !== undefined ? Number(manualOverrides[cardId]) : Number(row.selectedIndex);
        if (fIdx >= 0 && stagedFiles[fIdx]) {
          const f = stagedFiles[fIdx];
          const base64 = await readFileAsDataUrl(f);
          const remoteCard = cardById.get(cardId);
          queue.push({
            cardId,
            groupId: remoteCard?.groupId || cardId,
            cardName: row.card.name,
            category: row.card.category,
            fileName: f.name,
            base64,
            skipExisting,
          });
        }
      }
      if (!queue.length) {
        toast.warning("没有已匹配的上传项，请在列表中手动选择候选图片");
        return;
      }

      const res = await api.post<{ results: RemoteAssetUploadOutcome[] }>("/api/v1/831/remote/assets/upload", {
        creationId,
        category,
        queue,
      });
      const results = res.results || [];
      setLastResults(results);
      setStagedFiles([]);
      setMatchPreview([]);
      setManualOverrides({});
      const okCnt = results.filter((r) => r.state === "success").length;
      const alreadyCnt = results.filter((r) => r.state === "already").length;
      const failCnt = results.filter((r) => r.state === "failed").length;
      if (failCnt > 0) {
        toast.warning(`上传完成：新追加 ${okCnt} 项、SHA-256 去重 ${alreadyCnt} 项、失败 ${failCnt} 项`);
      } else {
        toast.success(`追加上传并回读核验完成：成功 ${okCnt + alreadyCnt} 项（全部保留历史原图）`);
      }
      await loadRemoteAssets(creationId, category);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setUploading(false);
    }
  };

  const handleLoadProcessSummary = async () => {
    if (!creationId) return toast.warning("请先登录 831 并选择作品");
    setProcLoading(true);
    try {
      const res = await api.post<{ summary: AssetProcessSummary }>("/api/v1/831/remote/assets/process-summary", {
        creationId,
        style: procStyle,
        scriptRef: procScriptRef,
        withPrompt: procWithPrompt,
      });
      setProcSummary(res.summary || null);
      toast.success("已从 w2.831xz.com 读取主体与附加造型状态清单");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setProcLoading(false);
    }
  };

  const handleExportChecklistTxt = () => {
    if (!procSummary?.formattedText) return;
    const blob = new Blob(["\ufeff", procSummary.formattedText], { type: "text/plain;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `831资产处理清单_${procSummary.projectId}.txt`;
    a.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 10000);
    toast.success("资产清单 TXT 已导出");
  };

  const uploadedCount = cards.filter((c) => c.hasImage).length;

  return (
    <Page className={s.cq}>
      {filePickerNode}
      <input
        ref={folderInputRef}
        type="file"
        multiple
        style={{ display: "none" }}
        {...({ webkitdirectory: "", directory: "" } as Record<string, string>)}
        onChange={(e) => {
          const files = Array.from(e.target.files || []);
          e.target.value = "";
          if (files.length) handleFilesSelected(files);
        }}
      />

      <Assistant831Nav active="assets" />
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="整文件夹智能匹配追加上传，保留历史原图并导出缺失清单"
        badge={
          <Badge tone="success" icon={<ShieldCheck />}>
            已绑定 {uploadedCount} / {cards.length}
          </Badge>
        }
        actions={
          <Button icon={<RefreshCw />} loading={loading} onClick={() => creationId && loadRemoteAssets(creationId, category)}>
            刷新远端资产
          </Button>
        }
      />

      <Remote831Bar />

      <div className="hh-col hh-gap-4">
        <Tabs<AssetTab>
          value={activeTab}
          onChange={setActiveTab}
          items={[
            { value: "upload", label: "资产上传", icon: <Upload size={14} />, count: cards.length || undefined },
            { value: "process", label: "资产清单", icon: <ClipboardList size={14} /> },
          ]}
        />

        {activeTab === "upload" ? (
          <>
            <Panel>
              <div className={s.actionRow}>
                <Segmented<AssetCategoryLabel>
                  value={category}
                  onChange={(v) => {
                    setCategory(v);
                    setStagedFiles([]);
                    setMatchPreview([]);
                    setManualOverrides({});
                    setLastResults(null);
                  }}
                  items={ASSET_CATEGORIES.map((c) => ({ value: c, label: c }))}
                />
                <div className={s.actionGroup}>
                  <Button size="sm" variant="primary" icon={<FolderTree />} onClick={() => folderInputRef.current?.click()}>
                    选择整个资产文件夹
                  </Button>
                  <Button size="sm" icon={<FolderOpen />} onClick={pickFiles}>
                    多选图片文件
                  </Button>
                </div>
              </div>
              <div className="hh-xs hh-subtle" style={{ marginTop: 8 }}>
                上传前自动查询 <code>/api/chapterMaterial/getDetail</code> 获取全部已有原图，提交 <code>[...oldImgs, newImg]</code> 追加保存并回读核验，绝不覆盖清空原图！
              </div>
            </Panel>

            {loading && cards.length === 0 ? (
              <Panel>
                <LoadingBlock rows={5} label="正在从 w2.831xz.com 扫描远端资产与子造型…" />
              </Panel>
            ) : (
              <div className={s.splitAsset}>
                <Panel
                  title={`831 远端资产 · ${category}`}
                  subtitle={`${cards.length} 项（含附加造型）`}
                  actions={
                    cards.length > 6 ? (
                      <SearchInput size="sm" value={cardSearch} onChange={setCardSearch} placeholder="过滤资产名…" style={{ width: 140 }} />
                    ) : undefined
                  }
                >
                  {filteredCards.length === 0 ? (
                    <EmptyState
                      compact
                      title="暂无远端资产卡片"
                      description="请先在顶部连接 w2.831xz.com 并选择作品，然后点击「扫描 831 远端资产」"
                    />
                  ) : (
                    <div className={s.assetGrid}>
                      {filteredCards.map((c) => (
                        <div
                          key={c.id}
                          className={s.assetCard}
                          style={{ cursor: c.selectedImg ? "pointer" : "default" }}
                          onClick={() => c.selectedImg && setPreviewCard(c)}
                        >
                          <div className={s.assetThumb}>
                            {c.selectedImg ? (
                              <img src={c.selectedImg} alt={c.name} loading="lazy" />
                            ) : (
                              <span className="hh-col hh-subtle hh-xs" style={{ alignItems: "center", gap: 4 }}>
                                <ImageOff size={18} />
                                待生 / 待传
                              </span>
                            )}
                          </div>
                          <div className={s.assetName} title={c.name}>
                            {c.name}
                          </div>
                          <div className={s.assetFoot} style={{ gap: 4 }}>
                            <Badge tone={c.busy ? "info" : c.hasImage ? "success" : "warning"} dot>
                              {c.busy ? "生成中" : c.hasImage ? `${Math.max(1, c.imageCount)}张图` : "空槽位"}
                            </Badge>
                            {c.isStyle && <span className={s.assetImgCount}>造型</span>}
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </Panel>

                <Panel
                  title="本地文件匹配与追加上传队列"
                  subtitle={stagedFiles.length ? `已选 ${stagedFiles.length} 张 · 即将上传 ${selectedUploadCount} 项` : "支持选择整文件夹或拖拽图片"}
                  actions={
                    stagedFiles.length > 0 ? (
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Trash2 />}
                        onClick={() => {
                          setStagedFiles([]);
                          setMatchPreview([]);
                          setManualOverrides({});
                        }}
                      >
                        清空队列
                      </Button>
                    ) : undefined
                  }
                  footer={
                    <div className={s.actionRow} style={{ width: "100%" }}>
                      <Checkbox label="跳过已有图片的资产卡" checked={skipExisting} onChange={setSkipExisting} />
                      <Button
                        variant="primary"
                        icon={<Upload />}
                        disabled={!selectedUploadCount || matching}
                        loading={uploading}
                        onClick={handleBatchUpload}
                      >
                        真实追加上传至 831 ({selectedUploadCount})
                      </Button>
                    </div>
                  }
                >
                  <div className="hh-col hh-gap-3">
                    <Dropzone
                      accept={IMAGE_ACCEPT}
                      multiple
                      onFiles={handleFilesSelected}
                      title="拖拽多张图片到这里，或点击上方「选择整个资产文件夹」"
                      hint="支持 角色管理/场景管理/道具管理/生物管理 子目录自动分流，单张 ≤10MB"
                    />

                    {lastResults && lastResults.length > 0 && (
                      <Alert
                        tone={lastResults.some((r) => r.state === "failed") ? "warning" : "success"}
                        title="831 真实追加上传回读结果"
                        icon={<CheckCircle2 />}
                      >
                        <div className="hh-col hh-gap-1" style={{ marginTop: 4 }}>
                          {lastResults.map((r, idx) => (
                            <div key={`${r.cardId}-${idx}`} className="hh-between hh-small">
                              <span>
                                <span className="hh-strong">{r.cardName}</span> ← {r.fileName}
                              </span>
                              <Badge tone={r.state === "success" ? "success" : r.state === "failed" ? "danger" : "info"}>
                                {r.state === "success"
                                  ? `已追加（共${r.totalImageCount || 1}张）`
                                  : r.state === "already"
                                    ? "SHA-256去重跳过"
                                    : r.state === "skipped"
                                      ? "已有图跳过"
                                      : r.reason || "失败"}
                              </Badge>
                            </div>
                          ))}
                        </div>
                      </Alert>
                    )}

                    {matching ? (
                      <LoadingBlock rows={4} label="正在按 831 命名规则计算相似度…" />
                    ) : matchPreview.length > 0 ? (
                      <Table<AssetMatchRow>
                        compact
                        data={matchPreview}
                        rowKey={(row) => row.card.id}
                        columns={[
                          { key: "card", title: "远端资产卡", width: 130, render: (row) => <span className="hh-strong">{row.card.name}</span> },
                          {
                            key: "status",
                            title: "匹配状态",
                            width: 140,
                            render: (row) => (
                              <Badge tone={row.status === "auto_matched" ? "success" : row.status === "manual_review" ? "warning" : "neutral"} dot>
                                {row.status === "auto_matched"
                                  ? `自动 ${Math.round((row.candidates?.[0]?.score || 0) * 100)}%`
                                  : row.status === "manual_review"
                                    ? "待人工确认"
                                    : "未匹配"}
                              </Badge>
                            ),
                          },
                          {
                            key: "file",
                            title: "绑定本地文件",
                            render: (row) => {
                              const currentVal =
                                manualOverrides[row.card.id] !== undefined
                                  ? String(manualOverrides[row.card.id])
                                  : String(row.selectedIndex);
                              return (
                                <Select
                                  size="sm"
                                  value={currentVal}
                                  onChange={(e) =>
                                    setManualOverrides((prev) => ({ ...prev, [row.card.id]: Number(e.target.value) }))
                                  }
                                  options={[
                                    { value: "-1", label: "— 不上传此项 —" },
                                    ...stagedFiles.map((f, idx) => ({ value: String(idx), label: f.name })),
                                  ]}
                                />
                              );
                            },
                          },
                        ]}
                      />
                    ) : null}
                  </div>
                </Panel>
              </div>
            )}
          </>
        ) : (
          /* ==================== Tab 2: 资产处理清单导出 ==================== */
          <div className="hh-col hh-gap-4">
            <Panel
              title="831 资产处理清单读取（/api/chapterMaterial/queryByCreationId）"
              subtitle="只读统计当前作品全部人物/场景主体与附加造型，精准区分【已生图片】【生成中】【待生图片】"
              footer={
                <div className={s.actionRow} style={{ width: "100%" }}>
                  <Checkbox label="附加 AI 出图提示词指令前缀（仅要求为待生图片编提示词）" checked={procWithPrompt} onChange={setProcWithPrompt} />
                  <Button variant="primary" icon={<ClipboardList />} loading={procLoading} onClick={handleLoadProcessSummary}>
                    读取 831 资产状态并生成清单
                  </Button>
                </div>
              }
            >
              <div className={s.formGrid}>
                <Field label="画面风格说明（可选）">
                  <Textarea rows={3} value={procStyle} onChange={(e) => setProcStyle(e.target.value)} placeholder="例如：国漫厚涂电影级、冷色调武侠光影…" />
                </Field>
                <Field label="剧本参考摘要（可选）">
                  <Textarea rows={3} value={procScriptRef} onChange={(e) => setProcScriptRef(e.target.value)} placeholder="可选：粘贴供 AI 写生图提示词参考的剧情梗概" />
                </Field>
              </div>
            </Panel>

            {procSummary ? (
              <>
                <div className={s.statGrid}>
                  <StatCard label="人物（主体 + 造型）" value={`${procSummary.characters.parents} + ${procSummary.characters.styles}`} hint={`已生 ${procSummary.characters.ready} · 待生 ${procSummary.characters.missing}`} />
                  <StatCard label="场景（主体 + 造型）" value={`${procSummary.scenes.parents} + ${procSummary.scenes.styles}`} hint={`已生 ${procSummary.scenes.ready} · 待生 ${procSummary.scenes.missing}`} />
                  <StatCard label="待生图片合计" value={procSummary.characters.missing + procSummary.scenes.missing} unit="项" />
                  <StatCard label="生成中合计" value={procSummary.characters.pending + procSummary.scenes.pending} unit="项" />
                </div>

                <Panel
                  title="资产处理清单正文"
                  actions={
                    <div className={s.actionGroup}>
                      <Button
                        size="sm"
                        icon={<Copy />}
                        onClick={async () => {
                          const ok = await copyText(procSummary.formattedText);
                          if (ok) toast.success("资产处理清单已复制到剪贴板");
                        }}
                      >
                        一键复制
                      </Button>
                      <Button size="sm" variant="primary" icon={<Download />} onClick={handleExportChecklistTxt}>
                        导出 .txt 清单
                      </Button>
                    </div>
                  }
                >
                  <Textarea rows={14} readOnly value={procSummary.formattedText} style={{ lineHeight: 1.7 }} />
                </Panel>
              </>
            ) : (
              <Panel>
                <EmptyState cat title="等待读取 831 资产处理状态" description="点击上方「读取 831 资产状态并生成清单」，不会触发任何生成或扣费任务" />
              </Panel>
            )}
          </div>
        )}
      </div>

      <Dialog
        open={Boolean(previewCard)}
        onClose={() => setPreviewCard(null)}
        title={previewCard ? `${previewCard.name}（共 ${Math.max(1, previewCard.imageCount)} 张原图）` : ""}
        size="md"
        footer={<Button onClick={() => setPreviewCard(null)}>关闭</Button>}
      >
        {previewCard && (
          <div className="hh-col hh-gap-3">
            {previewCard.selectedImg && (
              <img
                src={previewCard.selectedImg}
                alt={previewCard.name}
                style={{ width: "100%", maxHeight: 380, objectFit: "contain", borderRadius: 8 }}
              />
            )}
            {(previewCard.imageUrls || []).length > 1 && (
              <div className="hh-row-wrap hh-gap-2">
                {previewCard.imageUrls!.map((u, idx) => (
                  <img
                    key={idx}
                    src={u}
                    alt={`${previewCard.name}-${idx + 1}`}
                    style={{ width: 72, height: 72, objectFit: "cover", borderRadius: 6, border: "1px solid var(--border)" }}
                  />
                ))}
              </div>
            )}
          </div>
        )}
      </Dialog>
    </Page>
  );
}
