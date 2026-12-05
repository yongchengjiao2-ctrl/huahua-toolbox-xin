import { useCallback, useEffect, useMemo, useState } from "react";
import {
  CheckCircle2,
  FolderOpen,
  ImageOff,
  Plus,
  RefreshCw,
  ShieldCheck,
  Trash2,
  Upload,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg, qs, readFileAsDataUrl } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import {
  Alert,
  Badge,
  Button,
  Checkbox,
  Dialog,
  Dropzone,
  EmptyState,
  ErrorState,
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  SearchInput,
  Segmented,
  Select,
  Table,
  toast,
  useFilePicker,
} from "@/ui";
import {
  ASSET_CATEGORIES,
  useScriptStore,
  type AssetCard,
  type AssetCategoryLabel,
  type AssetMatchRow,
  type AssetUploadResultItem,
} from "./scriptStore";
import s from "./script.module.css";

const IMAGE_ACCEPT = ".png,.jpg,.jpeg,.webp,.gif,.bmp";

export default function AssetUpload({ tool }: ToolPageProps) {
  const meta = useScriptStore((st) => st.meta);
  const loadMeta = useScriptStore((st) => st.loadMeta);
  const selectedProjectId = useScriptStore((st) => st.selectedProjectId);
  const setSelectedProjectId = useScriptStore((st) => st.setSelectedProjectId);
  const category = useScriptStore((st) => st.assetCategory);
  const setCategory = useScriptStore((st) => st.setAssetCategory);

  const [resolvedProjectId, setResolvedProjectId] = useState("");
  const [cards, setCards] = useState<AssetCard[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);

  const [cardSearch, setCardSearch] = useState("");
  const [newCardName, setNewCardName] = useState("");
  const [creating, setCreating] = useState(false);

  const [stagedFiles, setStagedFiles] = useState<File[]>([]);
  const [matchPreview, setMatchPreview] = useState<AssetMatchRow[]>([]);
  const [manualOverrides, setManualOverrides] = useState<Record<string, number>>({});
  const [matching, setMatching] = useState(false);
  const [skipExisting, setSkipExisting] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [lastResults, setLastResults] = useState<AssetUploadResultItem[] | null>(null);

  const [previewCard, setPreviewCard] = useState<AssetCard | null>(null);

  const loadAssets = useCallback(
    async (pid: string, cat: AssetCategoryLabel) => {
      setLoading(true);
      setError(null);
      try {
        const res = await api.get<{ projectId: string; cards: AssetCard[] }>(
          `/api/v1/831/assets${qs({ projectId: pid, category: cat })}`
        );
        const finalPid = res.projectId || pid || "proj_default";
        setResolvedProjectId(finalPid);
        setCards(res.cards || []);
      } catch (e) {
        setError(e);
      } finally {
        setLoading(false);
      }
    },
    []
  );

  useEffect(() => {
    loadMeta();
  }, [loadMeta]);

  useEffect(() => {
    loadAssets(selectedProjectId, category);
  }, [selectedProjectId, category, loadAssets]);

  const effectiveProjectId = selectedProjectId || resolvedProjectId;

  const filteredCards = useMemo(() => {
    const q = cardSearch.trim().toLowerCase();
    if (!q) return cards;
    return cards.filter((c) => c.name.toLowerCase().includes(q));
  }, [cards, cardSearch]);

  const runMatch = useCallback(
    async (files: File[], pid: string, cat: AssetCategoryLabel) => {
      if (!files.length) return;
      setStagedFiles(files);
      setManualOverrides({});
      setLastResults(null);
      setMatching(true);
      try {
        const res = await api.post<{ plan: AssetMatchRow[] }>("/api/v1/831/assets/match", {
          projectId: pid,
          category: cat,
          files: files.map((f) => ({
            name: f.name,
            relativePath: (f as File & { webkitRelativePath?: string }).webkitRelativePath || "",
          })),
        });
        setMatchPreview(res.plan || []);
        const autoCnt = (res.plan || []).filter((r) => r.status === "auto_matched").length;
        toast.info(`已分析 ${files.length} 个文件，自动高置信度匹配 ${autoCnt} 项资产`);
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
      toast.warning("请选择 PNG / JPG / WEBP / GIF / BMP 格式的图片文件");
      return;
    }
    runMatch(valid, effectiveProjectId, category);
  };

  const [pickFiles, filePickerNode] = useFilePicker(handleFilesSelected, {
    accept: IMAGE_ACCEPT,
    multiple: true,
  });

  const handleCreateCard = async () => {
    const name = newCardName.trim();
    if (!name) {
      toast.warning("请输入目标资产卡名称");
      return;
    }
    setCreating(true);
    try {
      await api.post("/api/v1/831/assets", {
        projectId: effectiveProjectId,
        category,
        name,
      });
      setNewCardName("");
      toast.success(`已新增资产槽位卡：${name}`);
      await loadAssets(effectiveProjectId, category);
      if (stagedFiles.length) {
        runMatch(stagedFiles, effectiveProjectId, category);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCreating(false);
    }
  };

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
    if (!stagedFiles.length) return;
    setUploading(true);
    try {
      const queue: Array<{
        cardId: string;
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
          queue.push({
            cardId,
            cardName: row.card.name,
            category: row.card.category,
            fileName: f.name,
            base64,
            skipExisting,
          });
        }
      }
      if (!queue.length) {
        toast.warning("没有已匹配的目标资产项，请在列表中手动选择候选文件");
        return;
      }
      const res = await api.post<{ results: AssetUploadResultItem[]; cards: AssetCard[] }>("/api/v1/831/assets/upload", {
        projectId: effectiveProjectId,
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
        toast.warning(`上传完成：新绑定 ${okCnt} 项、去重跳过 ${alreadyCnt} 项、失败 ${failCnt} 项`);
      } else {
        toast.success(`批量上传核验完成：成功绑定 ${okCnt + alreadyCnt} 项资产${alreadyCnt ? `（其中 ${alreadyCnt} 项哈希去重）` : ""}`);
      }
      await loadAssets(effectiveProjectId, category);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setUploading(false);
    }
  };

  const projectOptions = (meta?.projects || []).map((p) => ({
    value: p.id,
    label: p.title,
  }));

  const uploadedCount = cards.filter((c) => c.hasImage).length;

  return (
    <Page className={s.cq}>
      {filePickerNode}
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="按命名相似度自动将本地图片匹配到项目资产槽位，支持手动改选与内容去重校验"
        badge={
          <Badge tone="info" icon={<ShieldCheck />}>
            已绑定 {uploadedCount} / {cards.length}
          </Badge>
        }
        actions={
          <Button icon={<RefreshCw />} onClick={() => loadAssets(effectiveProjectId, category)}>
            刷新资产卡
          </Button>
        }
      />

      <div className="hh-col hh-gap-4">
        <Panel>
          <div className={s.actionRow}>
            <div className={s.actionGroup}>
              {projectOptions.length > 0 && (
                <Select
                  size="sm"
                  value={effectiveProjectId}
                  onChange={(e) => {
                    setSelectedProjectId(e.target.value);
                    setStagedFiles([]);
                    setMatchPreview([]);
                    setManualOverrides({});
                    setLastResults(null);
                  }}
                  options={projectOptions}
                  style={{ minWidth: 200 }}
                />
              )}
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
            </div>

            <div className={s.actionGroup}>
              <Input
                size="sm"
                value={newCardName}
                onChange={(e) => setNewCardName(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") handleCreateCard();
                }}
                placeholder="新增资产卡名称（如 陈平安）"
                style={{ width: 200 }}
              />
              <Button size="sm" icon={<Plus />} loading={creating} onClick={handleCreateCard}>
                新建槽位卡
              </Button>
            </div>
          </div>
          <div className="hh-xs hh-subtle" style={{ marginTop: 8 }}>
            自动清洗 <code>角色_ / 原图 / 高清 / 副本</code> 等前后缀，按 ≥70% 编辑距离自动匹配，上传时自动做内容哈希（SHA-256）防重与文件头校验。
          </div>
        </Panel>

        {loading && cards.length === 0 ? (
          <Panel>
            <LoadingBlock rows={5} />
          </Panel>
        ) : error ? (
          <ErrorState error={error} onRetry={() => loadAssets(effectiveProjectId, category)} />
        ) : (
          <div className={s.splitAsset}>
            <Panel
              title={`目标资产卡 · ${category}`}
              subtitle={`${cards.length} 项`}
              actions={
                cards.length > 6 ? (
                  <SearchInput
                    size="sm"
                    value={cardSearch}
                    onChange={setCardSearch}
                    placeholder="过滤资产名…"
                    style={{ width: 140 }}
                  />
                ) : undefined
              }
            >
              {filteredCards.length === 0 ? (
                <EmptyState
                  compact
                  title="当前分类还没有资产槽位"
                  description="在上方输入名称点击「新建槽位卡」添加"
                />
              ) : (
                <div className={s.assetGrid}>
                  {filteredCards.map((c) => (
                    <div
                      key={c.id}
                      className={s.assetCard}
                      style={{ cursor: c.imageUrl ? "pointer" : "default" }}
                      onClick={() => c.imageUrl && setPreviewCard(c)}
                    >
                      <div className={s.assetThumb}>
                        {c.imageUrl ? (
                          <img src={authMediaUrl(c.imageUrl)} alt={c.name} loading="lazy" />
                        ) : (
                          <span className="hh-col hh-subtle hh-xs" style={{ alignItems: "center", gap: 4 }}>
                            <ImageOff size={18} />
                            待上传立绘
                          </span>
                        )}
                      </div>
                      <div className={s.assetName} title={c.name}>
                        {c.name}
                      </div>
                      <div className={s.assetFoot}>
                        <Badge tone={c.hasImage ? "success" : "warning"} dot>
                          {c.hasImage ? "已上传" : "待绑定"}
                        </Badge>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </Panel>

            <Panel
              title="批量匹配与上传队列"
              subtitle={stagedFiles.length ? `已选 ${stagedFiles.length} 个文件 · 待上传 ${selectedUploadCount} 项` : "支持拖拽多张图片"}
              actions={
                <div className={s.actionGroup}>
                  <Button size="sm" icon={<FolderOpen />} onClick={pickFiles}>
                    选择图片
                  </Button>
                  {stagedFiles.length > 0 && (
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
                      清空
                    </Button>
                  )}
                </div>
              }
              footer={
                <div className={s.actionRow} style={{ width: "100%" }}>
                  <Checkbox
                    label="跳过已有图片的资产卡"
                    checked={skipExisting}
                    onChange={setSkipExisting}
                  />
                  <Button
                    variant="primary"
                    icon={<Upload />}
                    disabled={!selectedUploadCount || matching}
                    loading={uploading}
                    onClick={handleBatchUpload}
                  >
                    确认批量上传并校验 ({selectedUploadCount})
                  </Button>
                </div>
              }
            >
              <div className="hh-col hh-gap-3">
                <Dropzone
                  accept={IMAGE_ACCEPT}
                  multiple
                  onFiles={handleFilesSelected}
                  title="点击选择或拖拽多张资产图片到这里"
                  hint="例如「角色_陈平安_高清.png」，支持 PNG / JPG / WEBP / GIF / BMP（单张 ≤10MB）"
                />

                {lastResults && lastResults.length > 0 && (
                  <Alert
                    tone={lastResults.some((r) => r.state === "failed") ? "warning" : "success"}
                    title="最近一次批量上传核验结果"
                    icon={<CheckCircle2 />}
                  >
                    <div className="hh-col hh-gap-1" style={{ marginTop: 4 }}>
                      {lastResults.map((r, idx) => (
                        <div key={`${r.cardId}-${idx}`} className="hh-between hh-small">
                          <span>
                            <span className="hh-strong">{r.cardName}</span> ← {r.fileName}
                          </span>
                          <Badge
                            tone={
                              r.state === "success"
                                ? "success"
                                : r.state === "already" || r.state === "skipped"
                                  ? "info"
                                  : "danger"
                            }
                          >
                            {r.state === "success"
                              ? "已绑定"
                              : r.state === "already"
                                ? "哈希去重跳过"
                                : r.state === "skipped"
                                  ? "已跳过"
                                  : r.reason || "失败"}
                          </Badge>
                        </div>
                      ))}
                    </div>
                  </Alert>
                )}

                {matching ? (
                  <LoadingBlock rows={4} label="正在计算文件名相似度…" />
                ) : matchPreview.length > 0 ? (
                  <Table<AssetMatchRow>
                    compact
                    data={matchPreview}
                    rowKey={(row) => row.card.id}
                    columns={[
                      {
                        key: "card",
                        title: "目标资产卡",
                        width: 130,
                        render: (row) => <span className="hh-strong">{row.card.name}</span>,
                      },
                      {
                        key: "status",
                        title: "匹配状态",
                        width: 150,
                        render: (row) => {
                          const topScore = row.candidates?.[0]?.score;
                          return (
                            <div className="hh-col" style={{ gap: 2 }}>
                              <Badge
                                tone={
                                  row.status === "auto_matched"
                                    ? "success"
                                    : row.status === "manual_review"
                                      ? "warning"
                                      : "neutral"
                                }
                                dot
                              >
                                {row.reason || row.status}
                              </Badge>
                              {typeof topScore === "number" && topScore > 0 && (
                                <span className={s.scorePill}>最高相似度 {Math.round(topScore * 100)}%</span>
                              )}
                            </div>
                          );
                        },
                      },
                      {
                        key: "file",
                        title: "候选本地文件（可手动改选）",
                        render: (row) => {
                          const cardId = row.card.id;
                          const chosenIdx =
                            manualOverrides[cardId] !== undefined
                              ? Number(manualOverrides[cardId])
                              : Number(row.selectedIndex);
                          const scoreMap = new Map<number, number>();
                          (row.candidates || []).forEach((cand) => scoreMap.set(cand.fileIndex, cand.score));
                          return (
                            <Select
                              size="sm"
                              value={String(chosenIdx)}
                              onChange={(e) =>
                                setManualOverrides((prev) => ({
                                  ...prev,
                                  [cardId]: Number(e.target.value),
                                }))
                              }
                              options={[
                                { value: "-1", label: "-- 不上传 --" },
                                ...stagedFiles.map((f, fIdx) => {
                                  const sc = scoreMap.get(fIdx);
                                  return {
                                    value: String(fIdx),
                                    label: sc != null ? `${f.name} (${Math.round(sc * 100)}%)` : f.name,
                                  };
                                }),
                              ]}
                            />
                          );
                        },
                      },
                    ]}
                  />
                ) : (
                  <EmptyState
                    compact
                    title="等待选择图片"
                    description="拖入本地资产图后将实时预览匹配度，确认无误再批量上传"
                  />
                )}
              </div>
            </Panel>
          </div>
        )}
      </div>

      <Dialog
        open={Boolean(previewCard)}
        onClose={() => setPreviewCard(null)}
        title={previewCard?.name || "资产预览"}
        description={previewCard?.markerId ? `内容指纹：${previewCard.markerId}` : undefined}
        size="md"
      >
        {previewCard?.imageUrl && (
          <div style={{ textAlign: "center" }}>
            <img
              src={authMediaUrl(previewCard.imageUrl)}
              alt={previewCard.name}
              style={{ maxWidth: "100%", maxHeight: 480, borderRadius: "var(--r-sm)", objectFit: "contain" }}
            />
          </div>
        )}
      </Dialog>
    </Page>
  );
}
