import { useEffect, useState } from "react";
import { BookOpen, ExternalLink, Flame, Loader2, Sparkles, Zap } from "lucide-react";
import { api } from "@/core/api";
import { openExternalUrl } from "@/core/desktop";
import { Badge, Button, Sheet } from "@/ui";
import { fmtMetricNum } from "@/modules/workspace/shared";
import d from "./DramaDetailSheet.module.css";

/** 热榜里一行剧的已知信息（列表数据），详情页再补充真实采集的数据、简介与爆点。 */
export interface DramaDetailInput {
  title: string;
  originalTitle?: string;
  market: "domestic" | "overseas";
  theme?: string;
  tags?: string[];
  platform?: string;
  region?: string;
  episodes?: number;
  avgEpisodeSec?: number;
  heatText?: string;
  viewsText?: string;
  engagementRate?: number;
  coverUrl?: string;
  sourceUrl?: string;
  detailUrl?: string;
  hook3s?: string;
  directUrl: string;
}

interface DramaProfile {
  synopsis: string;
  synopsisSource?: string;
  tags?: string[];
  hooks: { label: string; detail: string }[];
  coverUrl?: string;
  episodes?: number;
  favorites?: number;
  likes?: number;
  heatText?: string;
  rating?: number;
  rankLabel?: string;
}

export function DramaDetailSheet({ drama, onClose }: { drama: DramaDetailInput | null; onClose: () => void }) {
  const [profile, setProfile] = useState<DramaProfile | null>(null);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    if (!drama) return;
    let alive = true;
    setProfile(null);
    setLoading(true);
    const q = new URLSearchParams({
      title: drama.market === "overseas" ? drama.originalTitle || drama.title : drama.title,
      market: drama.market,
      theme: [drama.theme, ...(drama.tags || [])].filter(Boolean).join(" "),
      sourceUrl: drama.detailUrl || drama.sourceUrl || "",
    });
    api
      .get<{ profile?: DramaProfile }>(`/api/v1/drama-intel/profile?${q.toString()}`, { skipLicensePrompt: true })
      .then((res) => alive && setProfile(res?.profile || null))
      .catch(() => alive && setProfile(null))
      .finally(() => alive && setLoading(false));
    return () => {
      alive = false;
    };
  }, [drama]);

  if (!drama) return null;
  const tags = Array.from(new Set([drama.theme, ...(drama.tags || []), ...(profile?.tags || [])].filter(Boolean))) as string[];
  const cover = profile?.coverUrl || drama.coverUrl;
  const stats: { label: string; value: string }[] = [];
  const push = (label: string, value?: string | number | null) => {
    if (value === undefined || value === null || value === "" || value === 0) return;
    stats.push({ label, value: String(value) });
  };
  push("实时热度", profile?.heatText || drama.heatText);
  push("累计收藏", profile?.favorites ? fmtMetricNum(profile.favorites) : "");
  push("点赞", profile?.likes ? fmtMetricNum(profile.likes) : "");
  push("评分", profile?.rating ? profile.rating.toFixed(1) : "");
  push("话题播放", drama.viewsText);
  push("互动率", drama.engagementRate ? `${drama.engagementRate.toFixed(1)}%` : "");
  push("集数", profile?.episodes || drama.episodes ? `${profile?.episodes || drama.episodes} 集` : "");
  push("单集时长", drama.avgEpisodeSec ? `约 ${drama.avgEpisodeSec} 秒` : "");
  push("播出", drama.platform || drama.region);
  push("榜单", profile?.rankLabel);

  const hooks = profile?.hooks || [];

  return (
    <Sheet
      open
      onClose={onClose}
      width={520}
      title={drama.title}
      footer={
        <Button variant="primary" icon={<ExternalLink size={14} />} onClick={() => openExternalUrl(drama.directUrl)}>
          直达原剧
        </Button>
      }
    >
      <div className={d.root}>
        <div className={d.head}>
          {cover ? <img className={d.cover} src={cover} alt="" referrerPolicy="no-referrer" /> : null}
          <div className={d.headText}>
            <div className={d.title}>{drama.title}</div>
            {drama.originalTitle && drama.originalTitle !== drama.title && <div className={d.orig}>{drama.originalTitle}</div>}
            <div className={d.tags}>
              {tags.slice(0, 6).map((t) => (
                <Badge key={t} tone="neutral">
                  {t}
                </Badge>
              ))}
            </div>
          </div>
        </div>

        <section className={d.section}>
          <h3>
            <Flame size={14} />
            剧集数据
            {loading && <Loader2 size={13} className="hh-spin" />}
          </h3>
          <div className={d.stats}>
            {stats.map((s) => (
              <div key={s.label} className={d.stat}>
                <span>{s.label}</span>
                <b>{s.value}</b>
              </div>
            ))}
          </div>
        </section>

        <section className={d.section}>
          <h3>
            <BookOpen size={14} />
            讲了一个什么故事
          </h3>
          {loading ? (
            <p className={d.muted}>正在读取剧情简介…</p>
          ) : profile?.synopsis ? (
            <>
              <p className={d.synopsis}>{profile.synopsis}</p>
              {profile.synopsisSource && <p className={d.src}>简介来自 {profile.synopsisSource}</p>}
            </>
          ) : (
            <p className={d.muted}>播出平台没有公开这部剧的简介，可以点「直达原剧」看正片。</p>
          )}
        </section>

        <section className={d.section}>
          <h3>
            <Zap size={14} />
            核心爆点
          </h3>
          {drama.hook3s && (
            <div className={d.hook3}>
              <span>黄金 3 秒</span>
              {drama.hook3s}
            </div>
          )}
          {hooks.length > 0 ? (
            <ul className={d.hooks}>
              {hooks.map((h) => (
                <li key={h.label}>
                  <b>
                    <Sparkles size={12} />
                    {h.label}
                  </b>
                  <span>{h.detail}</span>
                </li>
              ))}
            </ul>
          ) : (
            !loading && <p className={d.muted}>题材信息不足，暂时拆不出爆点。</p>
          )}
        </section>
      </div>
    </Sheet>
  );
}
