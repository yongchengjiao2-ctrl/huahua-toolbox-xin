/* 本地试验：AE-02 起可检查任意 Skill（变量、长度、工具、模型）；漫剧字幕排版试验照搬旧版 skill-lab.js。都不调用模型、不扣费 */
import { useEffect, useMemo, useState } from "react";
import { ClipboardCheck, FlaskConical, Play, RotateCcw } from "lucide-react";
import { Button, Card, Chip, Select, Textarea } from "@hh/ui";
import "@/engines/skill-data.js";
import "@/pages/agents/agents.css";
import type { FeatureItem } from "@/engines/host";
import { request } from "@/api/client";
import { LegacySkillNotice } from "@/components/LegacySkillNotice";
import { CheckList } from "@/pages/agents/Checks";
import { checkSkill, loadCatalog, type Check, type SkillRecord } from "@/pages/agents/data";

const SAMPLE = {
  "manju-single": "等一下，我有话要说。\n别回头，快走！",
  "manju-bilingual": "等一下，我有话要说。 | Wait, I need to tell you something.\n别回头，快走！ | Keep going. Don’t look back!",
};
const SOUNDS = ["本机音效库", "洛雪音乐", "画面分析"];

export function SkillLab() {
  return (
    <>
      <LegacySkillNotice />
      <AnySkill />
      <MangaLab />
    </>
  );
}

function AnySkill() {
  // 功能目录只用来显示中文功能名，读不到也不影响检查
  const [features, setFeatures] = useState<FeatureItem[]>([]);
  const [skills, setSkills] = useState<SkillRecord[] | null>(null);
  const [feature, setFeature] = useState("cut.agent");
  const [id, setId] = useState("");
  const [items, setItems] = useState<Check[] | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    request<{ items: FeatureItem[] }>("/api/v1/webmaster/features", { query: { appId: "cut" } }).then(
      (r) => setFeatures(r.items),
      () => undefined,
    );
    loadCatalog().then(
      (r) => setSkills(r.skills),
      (e) => setError((e as Error).message),
    );
  }, []);
  const of = (s: SkillRecord) => s.featureId || "cut.copywrite";
  const groups = [...new Set((skills || []).map(of))];
  const own = (skills || []).filter((s) => of(s) === feature);
  const current = own.some((s) => s.id === id) ? id : own[0]?.id || "";
  const reset = () => {
    setItems(null);
    setError("");
  };
  const run = async () => {
    setBusy(true);
    reset();
    try {
      setItems(await checkSkill(current));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const bad = items?.filter((c) => c.level === "fail").length || 0;
  return (
    <Card padding="md" title="检查 Skill" icon={<ClipboardCheck />} subtitle="检查变量、长度、工具、模型和价格是否齐全。只看已保存的草稿，不调用模型。" actions={<Chip tone="success">零扣费</Chip>}>
      <div className="u6-form2">
        <label className="u6-field">
          <span>功能</span>
          <Select
            value={feature}
            onChange={(v) => {
              setFeature(v);
              reset();
            }}
            options={groups.map((g) => ({ value: g, label: features.find((f) => f.featureId === g)?.name || "其他功能" }))}
          />
        </label>
        <label className="u6-field">
          <span>Skill</span>
          <Select
            value={current}
            onChange={(v) => {
              setId(v);
              reset();
            }}
            placeholder="这个功能还没有 Skill"
            options={own.map((s) => ({ value: s.id, label: s.name }))}
          />
        </label>
      </div>
      <div className="u6-row">
        <Button variant="primary" icon={<Play />} loading={busy} disabled={!current} onClick={run}>
          开始检查
        </Button>
        <span role="status" className={error || bad ? "adm-error" : "hh-muted"}>
          {error || (items ? (bad ? `有 ${bad} 项要处理` : "没有必须处理的问题") : "")}
        </span>
      </div>
      {items && (
        <div className="u6-mt">
          <CheckList items={items} />
        </div>
      )}
    </Card>
  );
}

function MangaLab() {
  const [preset, setPreset] = useState<"manju-single" | "manju-bilingual">("manju-single");
  const [sound, setSound] = useState(SOUNDS[0]);
  const [sample, setSample] = useState(SAMPLE["manju-single"]);
  const [result, setResult] = useState<{ ok: boolean; summary: string; rows: string[][] } | null>(null);
  const source = useMemo(() => window.cutSkillText?.[preset] || "", [preset]);
  const bilingual = preset === "manju-bilingual";
  const reset = (p = preset) => {
    setResult(null);
    setSample(SAMPLE[p]);
  };
  const run = () => {
    const checks: [string, boolean][] = [
      ["名称", source.includes("name: " + preset + "\n")],
      ["字幕规则", bilingual ? /中文在上英文在下/.test(source) : /一条字幕轨/.test(source)],
      ["首次剧本", source.includes("剧本")],
      ["镜头分割", source.includes("rc.quickcut") && source.includes("clipIds")],
      ["声音来源", source.includes(["design_sound", "open_lx_search", "报价"][SOUNDS.indexOf(sound)])],
      ["手动导出", /手动导出/.test(source)],
    ];
    const errors = checks.filter(([, ok]) => !ok).map(([n]) => "规则缺失 · " + n);
    const rows = sample.trim().split(/\r?\n/).map((l) => l.split(/[|｜]/).map((t) => t.trim()));
    rows.forEach((parts, i) => {
      if (parts.length !== (bilingual ? 2 : 1) || parts.some((t) => !t)) errors.push("第 " + (i + 1) + " 行请填写" + (bilingual ? "中文 | 英文" : "单句台词"));
      else if (bilingual && (!/\p{Script=Han}/u.test(parts[0]) || !/[a-z]/i.test(parts[1]))) errors.push("第 " + (i + 1) + " 行需中文在前、英文在后");
    });
    if (errors.length) return setResult({ ok: false, summary: "未通过 · " + errors.slice(0, 4).join("。"), rows: [] });
    setResult({ ok: true, summary: `通过 ${checks.length} 项规则检查 · ${sound} · ${rows.length} 句 · ${bilingual ? "中文在上，英文在下" : "单行字幕"}`, rows });
  };
  return (
    <Card padding="md" title="漫剧字幕排版试验" icon={<FlaskConical />} subtitle="检查内置规则并预览字幕排版。样例只在当前浏览器处理，不会调用模型、变更草稿或下发规则。" actions={<Chip tone="success">零扣费</Chip>}>
      <div className="u6-form2">
        <label className="u6-field">
          <span>内置方案</span>
          <Select
            value={preset}
            onChange={(v) => {
              setPreset(v as typeof preset);
              reset(v as typeof preset);
            }}
            options={[
              { value: "manju-single", label: "单行字幕" },
              { value: "manju-bilingual", label: "中英双语" },
            ]}
          />
        </label>
        <label className="u6-field">
          <span>声音来源</span>
          <Select
            value={sound}
            onChange={(v) => {
              setSound(v);
              setResult(null);
            }}
            options={SOUNDS.map((s) => ({ value: s, label: s }))}
          />
        </label>
        <label className="u6-field is-wide">
          <span>测试台词（每行一句，双语用 | 分隔中文和英文）</span>
          <Textarea
            rows={3}
            maxLength={1800}
            value={sample}
            onChange={(e) => {
              setSample(e.target.value);
              setResult(null);
            }}
          />
        </label>
      </div>
      <div className="u6-row">
        <Button variant="secondary" icon={<Play />} onClick={run}>
          运行测试
        </Button>
        <Button variant="ghost" icon={<RotateCcw />} onClick={() => reset()}>
          还原示例
        </Button>
        <span role="status" className={result && !result.ok ? "adm-error" : "hh-muted"}>
          {result ? result.summary : "修改后请重新运行测试。"}
        </span>
      </div>
      {result?.ok && (
        <div className="u6-subs">
          {result.rows.map((r, i) => (
            <div key={i} className="u6-subcard">
              {r.join("\n")}
            </div>
          ))}
        </div>
      )}
      <details className="u6-fold">
        <summary>查看内置 Skill 全文</summary>
        <pre className="u6-pre">{source}</pre>
      </details>
    </Card>
  );
}
