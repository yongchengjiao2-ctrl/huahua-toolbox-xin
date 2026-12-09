import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { CheckCircle2, FolderSearch, Layers, Library, Lock, LockOpen, Search, Sliders, Split, WandSparkles } from "lucide-react";
import { useSessionState } from "@/modules/create/shared";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import { navigate } from "@/core/router";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  Field,
  FormGrid,
  Input,
  Page,
  PageHeader,
  Panel,
  PathPicker,
  SearchInput,
  Select,
  Switch,
  Table,
  Tag,
  confirm,
} from "@/ui";
import { useEditStore } from "./editStore";
import { RATIO_OPTIONS, fmtUsToSec } from "./editTypes";
import { BatchLayout, StepLabel } from "./BatchLayout";
import { useEditingRuntime } from "./SandboxBar";
import { SandboxPathInput } from "./SandboxPathInput";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";

const BATCH_RATIO_OPTIONS = [{ value: "", label: "保持原画幅" }, ...RATIO_OPTIONS];

export default function JianyingBatch({ tool }: ToolPageProps) {
  useEditingRuntime();

  const drafts = useEditStore((st) => st.batchDrafts);
  const lastResult = useEditStore((st) => st.batchLastResult);
  const patchStore = useEditStore((st) => st.patch);
  const task = useEditTask();

  const [draftsRoot, setDraftsRoot] = useSessionState("jybatch:draftsRoot", "drafts");
  const [detectedRoots, setDetectedRoots] = useState<string[]>([]);
  const [oldPrefix, setOldPrefix] = useState("");
  const [newMediaDir, setNewMediaDir] = useState("media");
  const [scalePct, setScalePct] = useState("105");
  const [gainDb, setGainDb] = useState("8");
  const [fontSize, setFontSize] = useState("9");
  const [targetRatio, setTargetRatio] = useState("");
  const [createBackup, setCreateBackup] = useState(true);
  const [cleanSubtitles, setCleanSubtitles] = useState(true);
  const [query, setQuery] = useState("");
  const [codecInfo, setCodecInfo] = useState<any>(null);
  const initScanDoneRef = useRef(false);

  const scanDrafts = useCallback(
    async (silent = false, overrideRoot?: string) => {
      const root = (overrideRoot !== undefined ? overrideRoot : draftsRoot).trim() || "drafts";
      const res = await task.run(
        "scan",
        "扫描草稿目录",
        () => api<{ drafts: any[] }>(`/api/v1/editing/jianying-batch/scan?draftsRoot=${encodeURIComponent(root)}`),
        silent ? {} : { success: (r) => `已扫描到 ${(r.drafts || []).length} 份剪映草稿` }
      );
      if (res) {
        patchStore({ batchDrafts: res.drafts || [] });
      }
    },
    [draftsRoot, task, patchStore]
  );

  useEffect(() => {
    let cancelled = false;
    api<{ env?: any; jianyingDrafts?: string; jianyingDraftRoots?: string[] }>("/api/v1/editing/tools/env")
      .then((res) => {
        if (cancelled) return;
        const env = res?.env || res || {};
        if (env?.draftSplit?.codec) setCodecInfo(env.draftSplit.codec);

        const primary = String(env?.jianyingDrafts || "").trim();
        const extraRoots: string[] = Array.isArray(env?.jianyingDraftRoots)
          ? env.jianyingDraftRoots.map((x: unknown) => String(x || "").trim()).filter(Boolean)
          : [];
        const uniqueRoots = Array.from(new Set([primary, ...extraRoots].filter(Boolean)));
        if (uniqueRoots.length > 0) setDetectedRoots(uniqueRoots);

        const bestRoot = primary || uniqueRoots[0] || "";
        if (bestRoot) {
          setDraftsRoot((prev) => {
            const next = !prev || prev === "drafts" ? bestRoot : prev;
            if (!initScanDoneRef.current) {
              initScanDoneRef.current = true;
              void scanDrafts(true, next);
            }
            return next;
          });
        } else if (!initScanDoneRef.current && drafts === null) {
          initScanDoneRef.current = true;
          void scanDrafts(true, "drafts");
        }
      })
      .catch(() => {
        if (!cancelled && !initScanDoneRef.current && drafts === null) {
          initScanDoneRef.current = true;
          void scanDrafts(true, "drafts");
        }
      });
    return () => {
      cancelled = true;
    };
  }, [drafts, scanDrafts]);

  const applyBatch = async () => {
    if (!createBackup) {
      const ok = await confirm({
        title: "未开启修改前备份，确认继续？",
        message: "关闭安全备份后将直接覆盖原草稿文件，建议保持开启自动备份。",
        confirmText: "继续执行",
        danger: true,
      });
      if (!ok) return;
    }

    const root = draftsRoot.trim() || "drafts";
    const res = await task.run(
      "apply",
      "批量处理剪映草稿",
      () =>
        api<{ result: any }>("/api/v1/editing/jianying-batch/apply", {
          method: "POST",
          body: {
            draftsRoot: root,
            createBackup,
            cleanSubtitles,
            relocateOldPrefix: oldPrefix.trim(),
            relocateNewDir: newMediaDir.trim(),
            uniformScalePct: Number(scalePct || 105),
            voiceGainDb: Number(gainDb || 8),
            unifiedFontSize: Number(fontSize || 9),
            targetRatio,
            allowWhileRunning: false,
          },
        }),
      {
        success: (r) =>
          `批处理完成：更新 ${r.result?.processedCount ?? 0} 份草稿，重定位素材 ${r.result?.relocatedCount ?? 0} 处，清洗字幕 ${r.result?.cleanedSubtitles ?? 0} 条`,
      }
    );
    if (res?.result) {
      patchStore({ batchLastResult: res.result });
      await scanDrafts(true);
    }
  };

  const list = drafts || [];
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return list;
    return list.filter((d) => String(d.draftName || "").toLowerCase().includes(q) || String(d.draftPath || "").toLowerCase().includes(q));
  }, [list, query]);

  return (
    <Page width="full">
      <PageHeader
        icon={<tool.Icon />}
        title="剪映小工具 · 批量体检与一键改写"
        description="剪映小工具套件（可持续扩展）：100% 无损 Raw JSON 批量体检与改写剪映草稿（完整保留特效/滤镜/动画/贴纸/关键帧），支持 jy-draftc.exe 加密草稿透明读写"
        badge={
          <div className="hh-row hh-gap-1">
            <Badge tone="accent">剪映小工具套件</Badge>
            <Badge tone={codecInfo?.canCrypto ? "success" : "info"}>
              {codecInfo?.canCrypto ? "无损 Raw JSON + jy-draftc.exe 就绪" : "100% 无损 Raw JSON 引擎"}
            </Badge>
          </div>
        }
        actions={
          <div className="hh-row hh-row-wrap hh-gap-2">
            <Button size="sm" variant="soft" icon={<Library size={13} />} onClick={() => navigate("jianying-draft-library")}>
              草稿共享库
            </Button>
            <Button size="sm" variant="ghost" icon={<Split size={13} />} onClick={() => navigate("series-workflow")}>
              草稿直接分集
            </Button>
          </div>
        }
      />

      {/* Item 26: 一眼看懂剪映批处理能做什么（三胶囊通俗可视化说明） */}
      <div className={s.batchExplainGrid}>
        <div className={s.batchExplainPill}>
          <span className={s.batchExplainTitle}>① 批量统一多套草稿字幕样式</span>
          <span className={s.batchExplainDesc}>
            几十集剪映草稿不用逐个点开：一键把所有草稿的字幕字号调成一致，并自动清理句尾标点、修正小数点读音。
          </span>
        </div>
        <div className={s.batchExplainPill}>
          <span className={s.batchExplainTitle}>② 批量静音原片或统一音量</span>
          <span className={s.batchExplainDesc}>
            统一提升全剧配音人声响度（或调低/静音原片环境声），避免上一集声音太轻、下一集突然炸麦。
          </span>
        </div>
        <div className={s.batchExplainPill}>
          <span className={s.batchExplainTitle}>③ 批量检查缺失素材与规范参数</span>
          <span className={s.batchExplainDesc}>
            换电脑或移动素材后一键体检哪些草稿丢了素材并批量重新链回，同时统一画幅比例与画面微缩放防黑边，特效关键帧 0 丢失。
          </span>
        </div>
      </div>

      <div className={s.suiteStrip}>
        <div className="hh-row hh-gap-2" style={{ alignItems: "center" }}>
          <Layers size={15} style={{ color: "var(--accent-text)" }} />
          <span className="hh-strong hh-small">剪映小工具扩展套件</span>
          <Badge tone="accent">当前：批量体检与改写</Badge>
          <Badge>草稿共享库与跨机搬家</Badge>
          <Badge>草稿无损分集</Badge>
        </div>
        <span className="hh-xs hh-muted">面向剪映 6.0.1 / 加密草稿的统一工具矩阵，后续新增剪映效率插件将持续汇聚于此</span>
      </div>

      <BatchLayout
        paramsWidth={360}
        params={
          <Panel title="批处理规则配置" icon={<Sliders />}>
            <div className={s.formStack}>
              <StepLabel n={1}>草稿目录</StepLabel>
              <Field label="剪映草稿根目录">
                <div className="hh-col hh-gap-2">
                  <PathPicker
                    mode="folder"
                    value={draftsRoot}
                    onChange={(v) => {
                      setDraftsRoot(v);
                      if (v.trim()) void scanDrafts(false, v);
                    }}
                    title="浏览选择剪映草稿根目录"
                    placeholder="点击浏览选择剪映草稿目录"
                  />
                  {detectedRoots.length > 0 && (
                    <div className="hh-row-wrap hh-gap-1">
                      {detectedRoots.map((rt) => (
                        <Tag
                          key={rt}
                          active={draftsRoot === rt}
                          onClick={() => {
                            setDraftsRoot(rt);
                            void scanDrafts(false, rt);
                          }}
                        >
                          {/CapCut/i.test(rt) ? "CapCut草稿库" : "剪映专业版草稿库"}
                        </Tag>
                      ))}
                    </div>
                  )}
                  <Button size="sm" block icon={<Search />} loading={task.isBusy("scan")} onClick={() => scanDrafts(false)}>
                    扫描体检草稿
                  </Button>
                </div>
              </Field>

              <StepLabel n={2}>素材重定位与统调参数</StepLabel>
              <Field label="缺失素材旧路径前缀" hint="可选，批量替换失效磁盘前缀">
                <Input value={oldPrefix} onChange={(e) => setOldPrefix(e.target.value)} placeholder="例如 E:/旧盘素材" />
              </Field>
              <Field label="批量重定位新素材夹">
                <SandboxPathInput mode="folder" value={newMediaDir} onChange={setNewMediaDir} title="选择新素材目录" />
              </Field>
              <FormGrid cols={2}>
                <Field label="统一画面缩放 (%)">
                  <Input type="number" value={scalePct} onChange={(e) => setScalePct(e.target.value)} />
                </Field>
                <Field label="原声增益 (dB)">
                  <Input type="number" value={gainDb} onChange={(e) => setGainDb(e.target.value)} />
                </Field>
              </FormGrid>
              <FormGrid cols={2}>
                <Field label="统一字幕字号">
                  <Input type="number" value={fontSize} onChange={(e) => setFontSize(e.target.value)} />
                </Field>
                <Field label="批量目标画幅">
                  <Select value={targetRatio} options={BATCH_RATIO_OPTIONS} onChange={(e) => setTargetRatio(e.target.value)} />
                </Field>
              </FormGrid>
              <Switch label="修改前自动生成安全备份" checked={createBackup} onChange={setCreateBackup} />
              <Switch label="批量字幕去标点及小数点转「点/point」" checked={cleanSubtitles} onChange={setCleanSubtitles} />

              <StepLabel n={3}>执行批处理</StepLabel>
              <Button variant="primary" block icon={<WandSparkles />} loading={task.isBusy("apply")} onClick={applyBatch}>
                一键批量执行处理
              </Button>
            </div>
          </Panel>
        }
        results={
          <>
            <TaskStatusPanel task={task} />
            {lastResult && (
              <Alert tone="success" title="最近一次无损批处理已完成（特效/滤镜/动画/贴纸/关键帧零丢失）" icon={<CheckCircle2 />}>
                更新 <strong>{lastResult.processedCount ?? 0}</strong> 份草稿 · 重定位素材 <strong>{lastResult.relocatedCount ?? 0}</strong> 处 · 清洗字幕{" "}
                <strong>{lastResult.cleanedSubtitles ?? 0}</strong> 条
                {lastResult.encryptedCount ? (
                  <>
                    {" "}· 加密草稿加解密 <strong>{lastResult.encryptedCount}</strong> 份
                  </>
                ) : null}
              </Alert>
            )}

            <Panel
              title="草稿扫描体检列表"
              icon={<FolderSearch />}
              subtitle={`共 ${list.length} 份`}
              actions={<SearchInput size="sm" style={{ width: 200 }} value={query} onChange={setQuery} placeholder="筛选草稿名…" />}
              flush
            >
              {list.length === 0 && !task.isBusy("scan") ? (
                <EmptyState
                  cat
                  title="未扫描到剪映草稿"
                  description="请在左侧「剪映草稿根目录」选择本机 JianyingPro Drafts 目录并点击「扫描体检草稿」。"
                  action={
                    <Button icon={<Search />} onClick={() => scanDrafts(false)}>
                      重新扫描
                    </Button>
                  }
                />
              ) : (
                <Table
                  flush
                  compact
                  loading={task.isBusy("scan")}
                  data={filtered}
                  rowKey={(d: any, i) => d.draftPath || `${d.draftName}-${i}`}
                  empty="没有匹配的草稿"
                  columns={[
                    {
                      key: "name",
                      title: "草稿名称",
                      sortValue: (d: any) => d.draftName || "",
                      render: (d: any) => (
                        <div className={s.pathCell}>
                          <div className="hh-row hh-gap-1" style={{ alignItems: "center" }}>
                            <span className="hh-strong">{d.draftName}</span>
                            {d.encrypted && <Badge tone="warning">加密草稿</Badge>}
                          </div>
                          <span className={s.pathSub}>{d.draftPath}</span>
                        </div>
                      ),
                    },
                    {
                      key: "ratio",
                      title: "画幅 / 分辨率",
                      width: 145,
                      render: (d: any) => (
                        <span className="hh-mono">
                          {d.ratio} ({d.width}×{d.height})
                        </span>
                      ),
                    },
                    {
                      key: "dur",
                      title: "时长",
                      width: 82,
                      numeric: true,
                      sortValue: (d: any) => Number(d.durationUs || 0),
                      render: (d: any) => <span className="hh-mono">{fmtUsToSec(d.durationUs)}</span>,
                    },
                    {
                      key: "seg",
                      title: "视 / 音 / 字",
                      width: 96,
                      numeric: true,
                      render: (d: any) => (
                        <span className="hh-mono">
                          {d.videoSegments}/{d.audioSegments}/{d.subtitleSegments}
                        </span>
                      ),
                    },
                    {
                      key: "missing",
                      title: "素材状态",
                      width: 96,
                      render: (d: any) =>
                        d.missingInUseCount > 0 ? <Badge tone="danger">缺 {d.missingInUseCount} 项</Badge> : <Badge tone="success">完整</Badge>,
                    },
                    {
                      key: "lock",
                      title: "锁状态",
                      width: 100,
                      render: (d: any) =>
                        d.locked ? (
                          <Badge tone="danger" icon={<Lock />}>
                            已锁定
                          </Badge>
                        ) : (
                          <Badge tone="success" icon={<LockOpen />}>
                            可读写
                          </Badge>
                        ),
                    },
                  ]}
                />
              )}
            </Panel>
          </>
        }
      />
    </Page>
  );
}
