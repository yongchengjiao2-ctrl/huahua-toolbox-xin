import { useEffect, useId, useState, type FormEvent } from "react";
import { AlertTriangle, Pencil, Plus } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { Alert, Badge, Button, Dialog, Field, FormGrid, Input, Textarea, toast } from "@/ui";
import {
  API_PREFIX,
  buildDurationPreview,
  DEFAULT_LANGUAGE_SUGGESTIONS,
  DEFAULT_PLATFORM_SUGGESTIONS,
  DEFAULT_REGION_SUGGESTIONS,
  DEFAULT_THEME_SUGGESTIONS,
  mergeSuggestions,
  normalizeSubThemes,
  todayIso,
  type Analytics,
  type DramaItem,
} from "../lib";
import s from "../overseas.module.css";

interface Props {
  open: boolean;
  item: DramaItem | null;
  filterOptions?: Analytics["filterOptions"];
  onClose: () => void;
  onSaved: () => void;
}

interface FormState {
  title: string;
  originalTitle: string;
  platform: string;
  theme: string;
  rank: string;
  heatScore: string;
  viewsEst: string;
  episodes: string;
  avgEpisodeSec: string;
  paywallEpisode: string;
  region: string;
  language: string;
  subThemes: string;
  releaseDate: string;
  rankDate: string;
  notes: string;
}

function initForm(it: DramaItem | null): FormState {
  const today = todayIso();
  return {
    title: it?.title || "",
    originalTitle: it?.originalTitle || "",
    platform: it?.platform || "",
    theme: it?.theme || "",
    rank: it?.rank != null ? String(it.rank) : "1",
    heatScore: it?.heatScore != null ? String(it.heatScore) : "90",
    viewsEst: it?.viewsEst != null && it.viewsEst !== 0 && it.viewsEst !== "0" ? String(it.viewsEst) : "",
    episodes: it?.episodes != null ? String(it.episodes) : "75",
    avgEpisodeSec: it?.avgEpisodeSec != null ? String(it.avgEpisodeSec) : "90",
    paywallEpisode: it?.paywallEpisode != null ? String(it.paywallEpisode) : "10",
    region: it?.region || "北美",
    language: it?.language || "英语",
    subThemes: normalizeSubThemes(it?.subThemes).join(", "),
    releaseDate: it?.releaseDate || today,
    rankDate: it?.rankDate || today,
    notes: it?.notes || "",
  };
}

export function DramaEditDialog({ open, item, filterOptions, onClose, onSaved }: Props) {
  const isEdit = Boolean(item?.id);
  const [form, setForm] = useState<FormState>(() => initForm(item));
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");

  const formId = useId();
  const platListId = useId();
  const themeListId = useId();
  const regionListId = useId();
  const langListId = useId();

  useEffect(() => {
    if (open) {
      setForm(initForm(item));
      setError("");
      setSubmitting(false);
    }
  }, [open, item]);

  const setField = <K extends keyof FormState>(k: K, v: FormState[K]) => {
    setForm((prev) => ({ ...prev, [k]: v }));
  };

  const opts = filterOptions || {};
  const platformList = mergeSuggestions(opts.platforms, DEFAULT_PLATFORM_SUGGESTIONS);
  const themeList = mergeSuggestions(opts.themes, DEFAULT_THEME_SUGGESTIONS);
  const regionList = mergeSuggestions(opts.regions, DEFAULT_REGION_SUGGESTIONS);
  const langList = mergeSuggestions(opts.languages, DEFAULT_LANGUAGE_SUGGESTIONS);

  const preview = buildDurationPreview(form.episodes, form.avgEpisodeSec, form.paywallEpisode);

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (submitting) return;

    const title = form.title.trim();
    const originalTitle = form.originalTitle.trim();
    const platform = form.platform.trim();
    const theme = form.theme.trim();
    const region = form.region.trim();
    const language = form.language.trim();
    const viewsEst = form.viewsEst.trim();
    const releaseDate = form.releaseDate.trim();
    const rankDate = form.rankDate.trim() || todayIso();
    const notes = form.notes.trim();
    const subThemes = normalizeSubThemes(form.subThemes);

    const rankRaw = form.rank.trim();
    const heatRaw = form.heatScore.trim();
    const epRaw = form.episodes.trim();
    const secRaw = form.avgEpisodeSec.trim();
    const pwRaw = form.paywallEpisode.trim();

    const rank = rankRaw === "" ? NaN : Number(rankRaw);
    const heatScore = heatRaw === "" ? 0 : Number(heatRaw);
    const episodes = epRaw === "" ? NaN : Number(epRaw);
    const avgEpisodeSec = secRaw === "" ? NaN : Number(secRaw);
    const paywallEpisode = pwRaw === "" ? 0 : Number(pwRaw);

    if (!title) return setError("请填写剧名");
    if (!platform) return setError("请填写或选择海外平台");
    if (!theme) return setError("请填写或选择核心爆款主题");
    if (!Number.isInteger(rank) || rank < 1) return setError("榜单排名必须为大于等于 1 的整数");
    if (!Number.isFinite(heatScore) || heatScore < 0 || heatScore > 100) return setError("热度指数需在 0 至 100 之间");
    if (!Number.isInteger(episodes) || episodes < 1 || episodes > 500) return setError("总集数必须为 1 至 500 之间的整数");
    if (!Number.isInteger(avgEpisodeSec) || avgEpisodeSec < 10 || avgEpisodeSec > 3600) {
      return setError("单集平均时长必须在 10 至 3600 秒之间");
    }
    if (!Number.isInteger(paywallEpisode) || paywallEpisode < 0 || paywallEpisode > episodes) {
      return setError("付费卡点集数必须在 0 至总集数之间");
    }

    const totalDurationMin = Math.round(((episodes * avgEpisodeSec) / 60) * 10) / 10;
    const payload = {
      id: item?.id ? String(item.id) : "",
      title,
      originalTitle,
      platform,
      region,
      language,
      rank,
      heatScore,
      viewsEst,
      episodes,
      paywallEpisode,
      avgEpisodeSec,
      totalDurationMin,
      theme,
      subThemes,
      releaseDate,
      rankDate,
      notes,
    };

    setSubmitting(true);
    setError("");
    try {
      await api.post(`${API_PREFIX}/items`, payload);
      toast.success(isEdit ? `已更新上榜剧目「${title}」` : `已录入上榜剧目「${title}」`);
      onSaved();
      onClose();
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <Dialog
      open={open}
      onClose={onClose}
      dismissible={!submitting}
      size="lg"
      icon={isEdit ? <Pencil /> : <Plus />}
      title={isEdit ? "编辑海外上榜剧目" : "录入海外上榜剧目"}
      description="填写平台、题材、集数与时长参数，保存后自动重算四维榜单指标"
      footer={
        <>
          <Button disabled={submitting} onClick={onClose}>
            取消
          </Button>
          <Button type="submit" form={formId} variant="primary" loading={submitting}>
            {isEdit ? "保存修改" : "确认录入榜单"}
          </Button>
        </>
      }
    >
      <form id={formId} className={s.formStack} onSubmit={handleSubmit} noValidate>
        {error && <Alert tone="danger">{error}</Alert>}

        <FormGrid cols={2} className={s.modalGrid2}>
          <Field label="中文 / 主剧名" required>
            <Input
              value={form.title}
              placeholder="例如：亿万狼王的秘密新娘"
              autoFocus
              onChange={(e) => setField("title", e.target.value)}
            />
          </Field>

          <Field label="英文 / 原版剧名">
            <Input
              value={form.originalTitle}
              placeholder="例如：The Alpha's Secret Bride"
              onChange={(e) => setField("originalTitle", e.target.value)}
            />
          </Field>

          <Field label="海外平台" required>
            <Input
              list={platListId}
              value={form.platform}
              placeholder="如 ReelShort / DramaBox"
              onChange={(e) => setField("platform", e.target.value)}
            />
            <datalist id={platListId}>
              {platformList.map((v) => (
                <option key={v} value={v} />
              ))}
            </datalist>
          </Field>

          <Field label="核心爆款主题" required>
            <Input
              list={themeListId}
              value={form.theme}
              placeholder="如 狼人 Werewolf / 霸总 Billionaire CEO"
              onChange={(e) => setField("theme", e.target.value)}
            />
            <datalist id={themeListId}>
              {themeList.map((v) => (
                <option key={v} value={v} />
              ))}
            </datalist>
          </Field>
        </FormGrid>

        <FormGrid cols={3} className={s.modalGrid3}>
          <Field label="榜单排名" required>
            <Input
              mono
              type="number"
              min={1}
              max={9999}
              value={form.rank}
              onChange={(e) => setField("rank", e.target.value)}
            />
          </Field>

          <Field label="热度指数 (0-100)">
            <Input
              mono
              type="number"
              min={0}
              max={100}
              step={0.1}
              value={form.heatScore}
              onChange={(e) => setField("heatScore", e.target.value)}
            />
          </Field>

          <Field label="预估播放量">
            <Input
              mono
              value={form.viewsEst}
              placeholder="如 32.5M / 1800万"
              onChange={(e) => setField("viewsEst", e.target.value)}
            />
          </Field>

          <Field label="总集数（集）" required>
            <Input
              mono
              type="number"
              min={1}
              max={500}
              value={form.episodes}
              onChange={(e) => setField("episodes", e.target.value)}
            />
          </Field>

          <Field label="单集平均时长（秒）" required>
            <Input
              mono
              type="number"
              min={10}
              max={3600}
              value={form.avgEpisodeSec}
              onChange={(e) => setField("avgEpisodeSec", e.target.value)}
            />
          </Field>

          <Field label="付费卡点（第几集）">
            <Input
              mono
              type="number"
              min={0}
              max={500}
              value={form.paywallEpisode}
              onChange={(e) => setField("paywallEpisode", e.target.value)}
            />
          </Field>
        </FormGrid>

        <div className={s.durationPreview}>
          <div className={s.durationPreviewMain}>
            <span>预计整剧总时长：</span>
            <strong>{preview.totalText} 分钟</strong>
            <span className="hh-small hh-muted">（约 {preview.hoursText}）</span>
          </div>
          <div className={s.durationPreviewSub}>
            <span>{preview.subText}</span>
            {preview.paywallOverflow && (
              <Badge tone="warning" icon={<AlertTriangle />}>
                卡点大于总集数
              </Badge>
            )}
          </div>
        </div>

        <FormGrid cols={3} className={s.modalGrid3}>
          <Field label="发行地区">
            <Input
              list={regionListId}
              value={form.region}
              placeholder="北美 / 欧美 / 东南亚"
              onChange={(e) => setField("region", e.target.value)}
            />
            <datalist id={regionListId}>
              {regionList.map((v) => (
                <option key={v} value={v} />
              ))}
            </datalist>
          </Field>

          <Field label="主要语种">
            <Input
              list={langListId}
              value={form.language}
              placeholder="英语 / 日语 / 韩语"
              onChange={(e) => setField("language", e.target.value)}
            />
            <datalist id={langListId}>
              {langList.map((v) => (
                <option key={v} value={v} />
              ))}
            </datalist>
          </Field>

          <Field label="细分标签（逗号分隔）">
            <Input
              value={form.subThemes}
              placeholder="先婚后爱, 马甲, 强强"
              onChange={(e) => setField("subThemes", e.target.value)}
            />
          </Field>
        </FormGrid>

        <FormGrid cols={2} className={s.modalGrid2}>
          <Field label="上线日期">
            <Input mono type="date" value={form.releaseDate} onChange={(e) => setField("releaseDate", e.target.value)} />
          </Field>

          <Field label="榜单统计日期">
            <Input mono type="date" value={form.rankDate} onChange={(e) => setField("rankDate", e.target.value)} />
          </Field>

          <Field label="爆款拆解 / 选品备注" className="hh-span-2">
            <Textarea
              rows={3}
              value={form.notes}
              placeholder="记录开篇钩子、付费转化特征、投流素材卖点或本土化亮点…"
              onChange={(e) => setField("notes", e.target.value)}
            />
          </Field>
        </FormGrid>
      </form>
    </Dialog>
  );
}
