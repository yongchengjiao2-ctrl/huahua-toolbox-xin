/* 本地试验：照搬旧版 skill-lab.js（只在浏览器里检查内置 Skill 规则与字幕排版，不调用模型、不扣费） */
import { useMemo, useState } from "react";
import { FlaskConical, Play, RotateCcw } from "lucide-react";
import { Button, Card, Chip, Select, Textarea } from "@hh/ui";
import "@/engines/skill-data.js";

const SAMPLE = {
  "manju-single": "等一下，我有话要说。\n别回头，快走！",
  "manju-bilingual": "等一下，我有话要说。 | Wait, I need to tell you something.\n别回头，快走！ | Keep going. Don’t look back!",
};
const SOUNDS = ["本机音效库", "洛雪音乐", "画面分析"];

export function SkillLab() {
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
    <Card padding="md" title="漫剧剪辑 · 本地试验" icon={<FlaskConical />} subtitle="检查内置规则并预览字幕排版。样例只在当前浏览器处理，不会调用模型、变更草稿或下发规则。" actions={<Chip tone="success">零扣费</Chip>}>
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
        <Button variant="primary" icon={<Play />} onClick={run}>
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
