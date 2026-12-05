import { useCallback, useEffect, useMemo, useState } from "react";
import {
  AudioLines,
  Download,
  FileAudio,
  Mic,
  Play,
  Plus,
  RefreshCw,
  Sparkles,
  Trash2,
  Upload,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import {
  Badge,
  Button,
  Checkbox,
  EmptyState,
  ErrorState,
  Field,
  IconButton,
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  Select,
  Table,
  Tabs,
  Textarea,
  toast,
  useFilePicker,
} from "@/ui";
import {
  Advanced,
  CreditHint,
  RunBar,
  chargeNote,
  refreshCredits,
  safeName,
  useSessionState,
} from "./shared";
import { WaveformPlayer, type WaveformTrack } from "./WaveformPlayer";
import s from "./create.module.css";

interface TTSVoiceProfile {
  id: string;
  name: string;
  styleTag: string;
  basePitchHz?: number;
  timbreBright?: number;
  isCustomClone?: boolean;
  refAudioName?: string;
}

interface TTSSynthesisRecord {
  id: string;
  character: string;
  voiceId: string;
  voiceName: string;
  emotion?: string;
  text: string;
  engineUsed?: string;
  durationSec: number;
  sampleRate?: number;
  audioUrl: string;
  waveformPeaks?: number[];
  createdAt?: string;
}

interface DialogueLineDraft {
  id: string;
  character: string;
  voiceId: string;
  emotion: string;
  speed: number;
  text: string;
}

interface Tts2Draft {
  role: string;
  voiceId: string;
  style: string;
  speed: string;
  lines: string;
}

const DEFAULT_TTS1_LINES: DialogueLineDraft[] = [
  {
    id: "line-1",
    character: "林风",
    voiceId: "",
    emotion: "冷峻果断",
    speed: 1.0,
    text: "门外风雪这么急，阁下还要藏头露尾吗？",
  },
  {
    id: "line-2",
    character: "沈青衣",
    voiceId: "",
    emotion: "清冷警惕",
    speed: 1.05,
    text: "林风小心，他的掌力带有玄冥寒毒！",
  },
];

const DEFAULT_TTS2_DRAFT: Tts2Draft = {
  role: "热血解说旁白",
  voiceId: "",
  style: "激昂燃向",
  speed: "1.15",
  lines:
    "三年之期已到，满城风雨皆为今日一剑！\n谁也没想到，那个守门少年竟是剑气长城最后的底牌！",
};

const TTS2_EMOTIONS = [
  { value: "激昂燃向", label: "激昂燃向" },
  { value: "悬疑压迫", label: "悬疑压迫" },
  { value: "温柔悲悯", label: "温柔悲悯" },
  { value: "爽文反转", label: "爽文反转" },
];

const TTS2_SPEEDS = [
  { value: "1.0", label: "1.0x 标准" },
  { value: "1.15", label: "1.15x 短剧快节奏" },
  { value: "1.25", label: "1.25x 推剧高能" },
];

export default function TtsStudio({ tool }: ToolPageProps) {
  const [activeTab, setActiveTab] = useSessionState<"tts1" | "tts2">("tts:tab", "tts1");
  const [lines1, setLines1] = useSessionState<DialogueLineDraft[]>("tts:lines1", DEFAULT_TTS1_LINES);
  const [tts2, setTts2] = useSessionState<Tts2Draft>("tts:tts2", DEFAULT_TTS2_DRAFT);
  const [voxEndpoint, setVoxEndpoint] = useSessionState<string>("tts:voxEndpoint", "");
  const [byok, setByok] = useSessionState<boolean>("tts:byok", false);

  const [voices, setVoices] = useState<TTSVoiceProfile[]>([]);
  const [history, setHistory] = useState<TTSSynthesisRecord[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);

  // 音色克隆
  const [cloneName, setCloneName] = useState("");
  const [cloneTag, setCloneTag] = useState("参考音频克隆");
  const [cloneFile, setCloneFile] = useState<File | null>(null);
  const [cloning, setCloning] = useState(false);

  // 合成状态
  const [synthesizing, setSynthesizing] = useState(false);

  // 波形播放器状态
  const [activeId, setActiveId] = useState<string>("");
  const [playToken, setPlayToken] = useState(0);

  const [pickCloneFile, cloneFileInput] = useFilePicker(
    (files) => {
      if (files[0]) setCloneFile(files[0]);
    },
    { accept: ".wav,.mp3,.ogg,.m4a" }
  );

  const loadData = useCallback(async (opts: { silent?: boolean } = {}) => {
    if (!opts.silent) setLoading(true);
    setError(null);
    try {
      const res = await api.get<{ voices: TTSVoiceProfile[]; history: TTSSynthesisRecord[] }>("/api/v1/creation/tts/voices");
      const vList = res.voices || [];
      const hList = res.history || [];
      setVoices(vList);
      setHistory(hList);
      setActiveId((prev) => (prev && hList.some((h) => h.id === prev) ? prev : hList[0]?.id || ""));
      return { voices: vList, history: hList };
    } catch (e) {
      if (!opts.silent) setError(e);
      return null;
    } finally {
      if (!opts.silent) setLoading(false);
    }
  }, []);

  useEffect(() => {
    loadData();
  }, [loadData]);

  const defaultVoiceId = voices[0]?.id || "";

  const voiceOptions = useMemo(
    () =>
      voices.map((v) => ({
        value: v.id,
        label: `${v.name} (${v.styleTag})${v.isCustomClone ? " · 克隆" : ""}`,
      })),
    [voices]
  );

  const activeRecord = useMemo(
    () => history.find((h) => h.id === activeId) || history[0] || null,
    [history, activeId]
  );

  const activeTrack: WaveformTrack | null = useMemo(() => {
    if (!activeRecord) return null;
    return {
      id: activeRecord.id,
      title: `${activeRecord.character} · ${activeRecord.voiceName}`,
      subtitle: `${activeRecord.emotion ? `${activeRecord.emotion} · ` : ""}${activeRecord.text}`,
      streamUrl: activeRecord.audioUrl,
      peaks: activeRecord.waveformPeaks,
      durationSec: activeRecord.durationSec,
      downloadName: `${safeName(activeRecord.character, "tts")}_${activeRecord.id}.wav`,
    };
  }, [activeRecord]);

  const auditionRecord = (rec: TTSSynthesisRecord) => {
    setActiveId(rec.id);
    setPlayToken((t) => t + 1);
  };

  const handleCloneUpload = async () => {
    if (!cloneFile) {
      toast.warning("请先选择参考音频文件 (.wav / .mp3 / .ogg / .m4a)");
      return;
    }
    setCloning(true);
    try {
      const fd = new FormData();
      fd.append("name", cloneName.trim() || "自定义克隆音色");
      fd.append("styleTag", cloneTag.trim() || "参考音频克隆");
      fd.append("file", cloneFile);
      const res = await api.post<{ voice: TTSVoiceProfile }>("/api/v1/creation/tts/clone", fd);
      toast.success(`参考音色克隆入库成功：${res.voice?.name || cloneName.trim()}`);
      setCloneName("");
      setCloneFile(null);
      await loadData({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCloning(false);
    }
  };

  const handleTts1Synth = async () => {
    const payloadLines = lines1
      .filter((l) => l.text.trim() !== "")
      .map((l) => ({
        character: l.character.trim() || "角色",
        voiceId: l.voiceId || defaultVoiceId,
        emotion: l.emotion.trim(),
        speed: Number.isFinite(l.speed) && l.speed > 0 ? l.speed : 1.0,
        text: l.text.trim(),
      }));
    if (!payloadLines.length) {
      toast.warning("请至少填写一行非空台词");
      return;
    }
    setSynthesizing(true);
    try {
      const res = await api.post<{ items?: TTSSynthesisRecord[]; chargedPoints?: number; billingMode?: string }>(
        "/api/v1/creation/tts/synthesize",
        {
          voxCpmEndpoint: voxEndpoint.trim(),
          lines: payloadLines,
          byok,
        }
      );
      refreshCredits();
      const note = chargeNote(res);
      toast.success(`多角色 .wav 语音合成完成（${payloadLines.length} 条）${note ? ` · ${note}` : ""}`);
      const fresh = await loadData({ silent: true });
      const firstNew = res.items?.[0] || fresh?.history?.[0];
      if (firstNew) {
        setActiveId(firstNew.id);
        setPlayToken((t) => t + 1);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSynthesizing(false);
    }
  };

  const handleTts2Synth = async () => {
    const rawSpeed = Number(tts2.speed || 1.0);
    const speed = Number.isFinite(rawSpeed) && rawSpeed > 0 ? rawSpeed : 1.0;
    const role = tts2.role.trim() || "旁白";
    const voiceId = tts2.voiceId || defaultVoiceId;
    const emotion = tts2.style || "激昂燃向";
    const payloadLines = tts2.lines
      .split(/\r?\n/)
      .map((l) => l.trim())
      .filter(Boolean)
      .map((text) => ({ character: role, voiceId, emotion, speed, text }));

    if (!payloadLines.length) {
      toast.warning("请输入至少一行旁白或角色台词");
      return;
    }
    setSynthesizing(true);
    try {
      const res = await api.post<{ items?: TTSSynthesisRecord[]; chargedPoints?: number; billingMode?: string }>(
        "/api/v1/creation/tts/synthesize",
        {
          voxCpmEndpoint: voxEndpoint.trim(),
          lines: payloadLines,
          byok,
        }
      );
      refreshCredits();
      const note = chargeNote(res);
      toast.success(`TTS配音2 已按 ${speed}x 语速合成 ${payloadLines.length} 条高表现力语音${note ? ` · ${note}` : ""}`);
      const fresh = await loadData({ silent: true });
      const firstNew = res.items?.[0] || fresh?.history?.[0];
      if (firstNew) {
        setActiveId(firstNew.id);
        setPlayToken((t) => t + 1);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSynthesizing(false);
    }
  };

  const updateLine1 = (id: string, patch: Partial<DialogueLineDraft>) => {
    setLines1((prev) => prev.map((l) => (l.id === id ? { ...l, ...patch } : l)));
  };

  const addLine1 = () => {
    setLines1((prev) => [
      ...prev,
      {
        id: `line-${Date.now()}`,
        character: `角色${prev.length + 1}`,
        voiceId: defaultVoiceId,
        emotion: "自然陈述",
        speed: 1.0,
        text: "",
      },
    ]);
  };

  const removeLine1 = (id: string) => {
    setLines1((prev) => (prev.length <= 1 ? prev : prev.filter((l) => l.id !== id)));
  };

  return (
    <Page className={s.cq}>
      {cloneFileInput}
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="支持 TTS 配音 1（零样本音色克隆与多角色对话）与 TTS 配音 2（高表现力情感韵律与批量旁白）"
        badge={<Badge tone="accent">TTS 1 &amp; 2 双引擎</Badge>}
        actions={
          <Button icon={<RefreshCw />} onClick={() => loadData()}>
            刷新音色与记录
          </Button>
        }
      />

      {loading && voices.length === 0 ? (
        <Panel>
          <LoadingBlock rows={5} />
        </Panel>
      ) : error && voices.length === 0 ? (
        <ErrorState error={error} onRetry={() => loadData()} />
      ) : (
        <div className="hh-col hh-gap-4">
          <Tabs
            value={activeTab}
            onChange={setActiveTab}
            items={[
              { value: "tts1", label: "TTS 配音 1 · 零样本克隆与多角色对话", icon: <Mic size={14} /> },
              { value: "tts2", label: "TTS 配音 2 · 情感韵律预设与批量旁白", icon: <Sparkles size={14} /> },
            ]}
          />

          {activeTab === "tts1" ? (
            <div className="hh-col hh-gap-4">
              <Panel
                title="参考音频零样本克隆"
                icon={<Upload />}
                subtitle={`当前音色库共 ${voices.length} 款`}
              >
                <div className="hh-row-wrap">
                  <Input
                    size="sm"
                    value={cloneName}
                    onChange={(e) => setCloneName(e.target.value)}
                    placeholder="新音色名称（如 反派少主）"
                    style={{ width: 170 }}
                  />
                  <Input
                    size="sm"
                    value={cloneTag}
                    onChange={(e) => setCloneTag(e.target.value)}
                    placeholder="风格标签"
                    style={{ width: 150 }}
                  />
                  <Button size="sm" icon={<FileAudio />} onClick={pickCloneFile}>
                    {cloneFile ? cloneFile.name : "选择参考音频 (.wav/.mp3)"}
                  </Button>
                  <Button size="sm" variant="soft" icon={<Upload />} loading={cloning} onClick={handleCloneUpload}>
                    上传并克隆
                  </Button>
                </div>
              </Panel>

              <Panel
                title="多角色对话批量合成"
                icon={<Mic />}
                subtitle={`共 ${lines1.length} 条台词`}
                actions={
                  <Button size="sm" icon={<Plus />} onClick={addLine1}>
                    新增角色台词
                  </Button>
                }
                footer={
                  <RunBar hint={<CreditHint scene={tool.creditScene || "tts_synth"} />}>
                    <Button variant="primary" icon={<Mic />} loading={synthesizing} onClick={handleTts1Synth}>
                      批量合成多角色配音 (.wav)
                    </Button>
                  </RunBar>
                }
              >
                <div className={s.formCol}>
                  {lines1.map((ln) => (
                    <div key={ln.id} className={s.ttsLineRow}>
                      <Input
                        size="sm"
                        value={ln.character}
                        onChange={(e) => updateLine1(ln.id, { character: e.target.value })}
                        placeholder="角色名"
                      />
                      <Select
                        size="sm"
                        value={ln.voiceId || defaultVoiceId}
                        onChange={(e) => updateLine1(ln.id, { voiceId: e.target.value })}
                        options={voiceOptions}
                      />
                      <Input
                        size="sm"
                        value={ln.emotion}
                        onChange={(e) => updateLine1(ln.id, { emotion: e.target.value })}
                        placeholder="情绪描述"
                      />
                      <Input
                        size="sm"
                        type="number"
                        step="0.05"
                        min="0.6"
                        max="1.8"
                        value={ln.speed}
                        onChange={(e) => updateLine1(ln.id, { speed: Number(e.target.value || 1) })}
                        title="语速倍率"
                      />
                      <Input
                        size="sm"
                        className={s.ttsLineText}
                        value={ln.text}
                        onChange={(e) => updateLine1(ln.id, { text: e.target.value })}
                        placeholder="输入角色台词正文…"
                      />
                      <IconButton
                        label="删除该行"
                        size="sm"
                        disabled={lines1.length <= 1}
                        onClick={() => removeLine1(ln.id)}
                      >
                        <Trash2 />
                      </IconButton>
                    </div>
                  ))}

                  <Advanced title="高级选项：本机 VoxCPM 地址与凭据">
                    <Field label="本机 VoxCPM 服务地址（可选）" hint="留空时自动使用内置高保真谐波语音合成器">
                      <Input
                        value={voxEndpoint}
                        onChange={(e) => setVoxEndpoint(e.target.value)}
                        placeholder="例如：http://127.0.0.1:7860"
                      />
                    </Field>
                    <Checkbox label="本机自备凭据（BYOK 零扣分）" checked={byok} onChange={setByok} />
                  </Advanced>
                </div>
              </Panel>
            </div>
          ) : (
            <Panel
              title="TTS 配音 2 · 情感韵律与批量旁白引擎"
              icon={<Sparkles />}
              subtitle="按情绪预设与语速倍率快速批量产出解说/旁白 .wav"
              footer={
                <RunBar hint={<CreditHint scene={tool.creditScene || "tts_synth"} />}>
                  <Button variant="primary" icon={<Sparkles />} loading={synthesizing} onClick={handleTts2Synth}>
                    用 TTS配音2 合成高表现力语音
                  </Button>
                </RunBar>
              }
            >
              <div className={s.formCol}>
                <div className={s.formRow}>
                  <Field label="旁白 / 角色名">
                    <Input
                      value={tts2.role}
                      onChange={(e) => setTts2((p) => ({ ...p, role: e.target.value }))}
                      placeholder="例如：热血解说旁白"
                    />
                  </Field>
                  <Field label="高表现力音色">
                    <Select
                      value={tts2.voiceId || defaultVoiceId}
                      onChange={(e) => setTts2((p) => ({ ...p, voiceId: e.target.value }))}
                      options={voiceOptions}
                    />
                  </Field>
                  <Field label="情绪预设">
                    <Select
                      value={tts2.style}
                      onChange={(e) => setTts2((p) => ({ ...p, style: e.target.value }))}
                      options={TTS2_EMOTIONS}
                    />
                  </Field>
                  <Field label="语速倍率">
                    <Select
                      value={tts2.speed}
                      onChange={(e) => setTts2((p) => ({ ...p, speed: e.target.value }))}
                      options={TTS2_SPEEDS}
                    />
                  </Field>
                </div>

                <Field label="多段旁白台词" required hint="每行自动拆分为独立 .wav 配音条">
                  <Textarea
                    rows={5}
                    value={tts2.lines}
                    onChange={(e) => setTts2((p) => ({ ...p, lines: e.target.value }))}
                    placeholder="每行输入一条旁白或台词…"
                  />
                </Field>

                <Advanced title="高级选项：本机 VoxCPM 地址与凭据">
                  <Field label="本机 VoxCPM 服务地址（可选）">
                    <Input
                      value={voxEndpoint}
                      onChange={(e) => setVoxEndpoint(e.target.value)}
                      placeholder="留空使用内置高保真合成"
                    />
                  </Field>
                  <Checkbox label="本机自备凭据（BYOK 零扣分）" checked={byok} onChange={setByok} />
                </Advanced>
              </div>
            </Panel>
          )}

          <Panel title="Canvas 实时音频波形可视化试听器" icon={<AudioLines />}>
            <WaveformPlayer
              track={activeTrack}
              playToken={playToken}
              height={72}
              emptyLabel="合成或选择下方任意配音条目即可在 Canvas 波形中实时试听"
            />
          </Panel>

          <Panel
            title="已合成配音条目"
            subtitle={`共 ${history.length} 条 · 点击「波形试听」同步驱动上方波形包络`}
            flush
          >
            {history.length === 0 ? (
              <EmptyState
                cat
                compact
                title="还没有已合成的配音"
                description="点击上方「批量合成」即可生成真实可播放的 .wav 语音"
              />
            ) : (
              <Table<TTSSynthesisRecord>
                flush
                compact
                data={history}
                rowKey={(it) => it.id}
                selectedKey={activeRecord?.id}
                onRowClick={(it) => auditionRecord(it)}
                columns={[
                  {
                    key: "character",
                    title: "角色",
                    width: 110,
                    render: (it) => <span className="hh-strong">{it.character}</span>,
                  },
                  {
                    key: "voiceName",
                    title: "选用音色",
                    width: 150,
                    render: (it) => (
                      <div className="hh-col" style={{ gap: 2 }}>
                        <span>{it.voiceName}</span>
                        {it.emotion && <span className="hh-xs hh-subtle">{it.emotion}</span>}
                      </div>
                    ),
                  },
                  {
                    key: "durationSec",
                    title: "时长",
                    width: 80,
                    numeric: true,
                    sortValue: (it) => it.durationSec,
                    render: (it) => <span className={s.code}>{it.durationSec}s</span>,
                  },
                  {
                    key: "text",
                    title: "台词正文",
                    className: s.textCell,
                  },
                  {
                    key: "actions",
                    title: "操作",
                    width: 170,
                    render: (it) => (
                      <div
                        className="hh-row"
                        onClick={(e) => e.stopPropagation()}
                      >
                        <Button
                          size="sm"
                          variant={activeRecord?.id === it.id ? "primary" : "soft"}
                          icon={<Play />}
                          onClick={() => auditionRecord(it)}
                        >
                          试听
                        </Button>
                        <a
                          href={authMediaUrl(it.audioUrl)}
                          download={`${safeName(it.character, "tts")}_${it.id}.wav`}
                          className="hh-btn hh-btn--sm"
                        >
                          <Download size={13} />
                          <span>.wav</span>
                        </a>
                      </div>
                    ),
                  },
                ]}
              />
            )}
          </Panel>
        </div>
      )}
    </Page>
  );
}
