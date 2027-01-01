import { useRef, useState } from "react";
import { filmSkills, basicSkills, filmListed, type DialogFees, type FilmSettings } from "../../../../packages/dialog-skills";
import { ListFilter, ArrowUpLeft, X, Sparkles, ChevronRight } from "lucide-react";
import { Popover } from "@hh/ui";

const groups = [
  ["常用", "帮我自动剪辑视频", "去掉无用镜头，加快节奏", "按导入顺序自动排片", "智能分割镜头，分离音频", "分离音频，画面缩放设置为106", "字幕去标点，保留纯中文", "从本地库添加背景音乐和音效", "自动调色，轻度美颜"],
  ["字幕", "字幕去标点", "把已有中文字幕改成中英双语字幕", "字幕去标点，保留纯英文", "保留双语，字幕去标点", "全部字幕居中", "字幕统一位置", "字幕字号42，字间距5，行间距1.2", "字幕改成金字", "字幕颜色黄色，字幕描边黑色", "把字幕里的“原词”替换成“新词”", "添加文字“开场”", "听写原文字幕", "生成中英双语字幕"],
  ["画面", "画面缩放106%，位置X 10，位置Y -5", "水平翻转", "右转90度", "不透明度80%", "左右各裁5%", "背景模糊50%", "混合模式正片叠底", "重置画面"],
  ["声音", "检查本地音效库", "让AI从本地库选择背景音乐和音效", "用本地音乐音效库添加背景音乐和音效", "添加一首悬疑的背景音乐", "添加3条转场音效", "分离音频", "分离原声，原声音量统一为-8dB", "音量-6dB，淡入0.2秒，淡出0.4秒", "降噪，人声增强", "变声机器人", "取消变声"],
  ["调色", "自动调色", "美颜38%，锐化15", "曝光+10，对比度15，饱和度-5", "色温8，色调-5，暗角10", "高光-10，阴影10", "胶片滤镜70%", "清透滤镜", "重置调色"],
  ["特效", "添加马赛克特效30%", "添加光晕特效", "添加抖动特效", "添加圆形蒙版，羽化25", "矩形蒙版，蒙版圆角15", "取消蒙版", "添加叠化转场0.4秒", "删除选中的转场", "清除特效"],
  ["速度", "整体变速1.5倍，补齐空隙", "变速1.25倍，保留位置", "补齐主轨空隙", "开启主轨联动", "关闭主轨联动", "曲线变速英雄时刻", "曲线变速蒙太奇", "倒放", "取消倒放", "在播放头定格2秒", "恢复原速"],
  ["动画", "入场动画渐显0.3秒，出场动画渐隐0.2秒", "组合动画缓慢放大", "开头缩放关键帧100，结尾缩放关键帧125缓出", "播放头音量关键帧50", "清除画面关键帧", "清除动画"],
  ["画布", "画布比例9:16，帧率30", "画布比例16:9", "画布短边1080", "添加标记", "创建复合片段", "解散复合片段", "导出成片", "硬件加速导出成片"],
] as const;

export function DialogGuide({ insert, run, disabled, fees, film }: { fees?: DialogFees; film?: FilmSettings; insert: (value: string) => void; run: (name: string) => void; disabled: boolean }) {
  const [open, show] = useState(false);
  const [tab, select] = useState(0);
  const anchor = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  return <>
    <button ref={anchor} type="button" className="guide-toggle" aria-haspopup="dialog"
      aria-expanded={open} onClick={() => show(!open)}><ListFilter size={14} />指令示例</button>
    <Popover open={open} placement="top" anchor={anchor} onClose={() => show(false)} className="dialog-guide">
      <section role="dialog" aria-label="改片指令示例" onKeyDown={e => e.stopPropagation()}>
        <header><b>改片指令</b><button type="button" aria-label="关闭指令示例" onClick={() => show(false)}><X size={15} /></button></header>
        <div className="guide-categories" role="group" aria-label="改片类别">
          <button type="button" aria-pressed={tab === -1} className="guide-skill-tab" onClick={() => { select(-1); list.current?.scrollTo(0, 0); }}><Sparkles size={12} />Skill</button>
          {groups.map(([name], i) =>
          <button type="button" key={name} aria-pressed={i === tab} onClick={() => { select(i); list.current?.scrollTo(0, 0); }}>{name}</button>)}</div>
        {tab === -1 ? <div className="guide-items dialog-skill-list" ref={list}>
          {[...filmSkills.filter(skill => filmListed(skill.id, film)), ...basicSkills].map(skill =>
            <button type="button" key={skill.name} aria-label={skill.name} disabled={disabled}
                onClick={() => { show(false); run(skill.name); }}>
              <span><strong>{skill.name}</strong>
                {"id" in skill && !!fees?.[skill.id]?.pointsPerMinute && <small>{fees[skill.id].pointsPerMinute} 积分/分钟 · 本次免扣</small>}<small>{skill.detail}</small></span><ChevronRight size={15} />
            </button>)}
        </div> : <div className="guide-items" ref={list}>{groups[tab].slice(1).map(value =>
          <button key={value} type="button" onClick={() => {
            const root = anchor.current?.closest(".cut-dialog");
            insert(value); show(false);
            requestAnimationFrame(() => root?.querySelector<HTMLTextAreaElement>("textarea")?.focus());
          }}>{value}<ArrowUpLeft size={14} /></button>)}</div>}
        <small>{tab === -1 ? disabled ? "需导入视频并获得对话改片权限。" : "点击调用。一键成片先预览，导出需单独确认。" : "点击填入，发送前可改数值。多项操作用逗号分开。"}</small>
      </section>
    </Popover>
  </>;
}
