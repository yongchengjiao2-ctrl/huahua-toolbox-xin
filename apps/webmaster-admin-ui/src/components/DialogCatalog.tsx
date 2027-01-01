import { useCallback, useEffect, useState } from "react";
import { ArrowRight, Copy, RefreshCw, Sparkles } from "lucide-react";
import { Button, Card, Chip, useToast } from "@hh/ui";
import { dialogSkills } from "../../../../packages/dialog-skills";
import { request } from "@/api/client";
import { canSee } from "@/access";
import { useAuth } from "@/store/auth";
import { useApp } from "@/store/app";
import { SkillPricing } from "./SkillPricing";
import { FilmSettings } from "./FilmSettings";
import type { DialogFees, FilmSettings as Film } from "../../../../packages/dialog-skills";
import "./dialog-catalog.css";

type Config = { rev: number; fees?: DialogFees; film?: Film; ready: boolean; mode: string; model?: string; message?: string };

// The historical Agent drafts have no bearing on native dialog commands.
// Only the site owner is authorized to fetch the live runtime and model.
export function DialogCatalog({ skills = false }: { skills?: boolean }) {
  const role = useAuth(s => s.role);
  const owner = role === "super";
  const go = useApp(s => s.go);
  const toast = useToast();
  const [state, set] = useState<Config>();
  const [error, setError] = useState("");
  const [tick, refresh] = useState(0);
  useEffect(() => {
    if (!owner) return;
    const ctrl = new AbortController();
    setError("");
    set(undefined);
    void request<Config>("/api/v1/cut/admin/dialog", { signal: ctrl.signal })
      .then(value => { if (!ctrl.signal.aborted) set(value); })
      .catch(() => { if (!ctrl.signal.aborted) setError("无法读取改片状态，请刷新后重试"); });
    return () => ctrl.abort();
  }, [owner, tick]);
  const copy = useCallback(async (command: string) => {
    try {
      await navigator.clipboard.writeText(command);
      toast.show({ tone: "success", title: "已复制指令，在花花剪辑的对话中发送即可" });
    } catch { toast.show({ tone: "warning", title: "复制失败，请选中指令名称后复制" }); }
  }, [toast]);
  const availability = state?.ready ? state.mode === "test" ? "管理员测试" : "已开启" :
    state?.message || error || (owner ? "正在读取…" : "由站长控制开放范围");
  const features = [
    { name: "对话改片", source: "后台共享文本模型", detail: "在花花剪辑右上角打开对话，直接输入要求或选择技能" },
    { name: "自动剪辑视频", source: "本机剪辑与可选翻译", detail: "依次设置片型、分镜、节奏、原声、字幕、调色和配乐，先看方案再应用" },
    { name: "智能分割镜头", source: "本机镜头检测", detail: "在时间线工具栏选择智能分割，或用对话识别镜头" },
    { name: "检查本地音效库", source: "本机音乐与音效", detail: "检查绑定、可用目录和曲目，音频文件留在使用者的电脑上" },
    { name: "导出成片", source: "本机渲染", detail: "在对话中确认导出，或使用右上角的导出按钮" },
  ];
  return <>
    <Card padding="md" title="花花剪辑 · 对话改片" icon={<Sparkles />}
      actions={<Chip tone={state?.ready ? "success" : error ? "warning" : "neutral"} dot>{availability}</Chip>}>
      <div className="dialog-catalog-summary">
        <div>
          <strong>{state?.model ? `共享文本模型 · ${state.model}` : "共享文本模型"}</strong>
          <p className="hh-muted">对话统一检查使用权限。剪辑操作在本机执行，字幕翻译经同意后使用共享模型。无需为每项技能单独绑定模型。</p>
          <p className="hh-muted">对话改片不扣用户积分。调用模型会消耗渠道额度。</p>
        </div>
        {owner && <div className="dialog-catalog-actions">
          <Button variant="secondary" onClick={() => go("runtime")}>开放范围</Button>
          <Button variant="secondary" onClick={() => go("channels")}>共享模型</Button>
          <Button variant="ghost" icon={<RefreshCw />} onClick={() => refresh(v => v + 1)}>刷新</Button>
        </div>}
      </div>
    </Card>
    {/* 两张卡各按自己的内容重建：保存其中一张，不清掉另一张没保存的改动 */}
    {skills && owner && state && <>
      <FilmSettings<Config> key={"film" + JSON.stringify(state.film)} film={state.film} rev={state.rev} saved={set} reload={() => refresh(n => n + 1)} />
      <SkillPricing key={"fees" + JSON.stringify(state.fees)} fees={state.fees} rev={state.rev} saved={next => set(next as Config)} />
    </>}
    <Card padding="md" title={skills ? "内置技能" : "剪辑入口与指令"}
      actions={!skills && canSee(role, "agents") ? <Button variant="secondary" icon={<ArrowRight />} onClick={() => go("agents")}>查看技能</Button> : undefined}>
      <p className="hh-muted">{skills ? "在花花剪辑打开「对话改片 → 指令示例 → Skill」点击调用，也可以直接发送下方名称。技能随客户端更新。" : "请在花花剪辑客户端使用以下操作。自动剪辑和一键成片会先展示预览，导出单独确认。"}</p>
      <div className="dialog-catalog-list">{(skills ? dialogSkills : features).map(row =>
        <div className="dialog-catalog-row" key={row.name}>
          <div><strong>{row.name}</strong><p className="hh-muted">{row.detail}</p></div>
          <span>{row.source}</span>
          {row.name !== "对话改片" && <Button variant="secondary" icon={<Copy />} aria-label={`复制指令 ${row.name}`} onClick={() => void copy(row.name)}>复制指令</Button>}
        </div>)}</div>
      {skills && <p className="hh-muted dialog-catalog-legacy">以前在「发布更新」和配置发布中心发布的 Skill，当前版本的剪辑端不使用。</p>}
    </Card>
  </>;
}
