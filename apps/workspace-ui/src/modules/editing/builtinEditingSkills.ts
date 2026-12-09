/**
 * 内置 4 大 GitHub 开源视频剪辑 Skills（源自 AIYOUMOVIE / zaddy99999/video-editing-skills）
 * 对应本地打包目录：tools/video-editing-skills/{auto-cut,captions,audio-polish,render-qc}/SKILL.md
 */

export type EditingSkillId = "auto-cut" | "captions" | "audio-polish" | "render-qc";

export interface BuiltinEditingSkill {
  id: EditingSkillId;
  slash: string;
  name: string;
  enName: string;
  badge: string;
  color: string;
  repoUrl: string;
  localPath: string;
  summary: string;
  quickPrompt: string;
  scripts: Array<{ file: string; desc: string }>;
  rules: string[];
}

export const BUILTIN_EDITING_SKILLS: BuiltinEditingSkill[] = [
  {
    id: "auto-cut",
    slash: "/auto-cut",
    name: "自动精切与黑场气口清理",
    enName: "auto-cut",
    badge: "GitHub Skill #1",
    color: "#3B82F6",
    repoUrl: "https://github.com/zaddy99999/video-editing-skills/tree/main/skills/auto-cut",
    localPath: "tools/video-editing-skills/auto-cut/SKILL.md",
    summary:
      "基于词级停顿与画面差分的帧级粗剪：自动切除废话气口、片头黑场与加载等待帧，切点严格避开人声词中。",
    quickPrompt:
      "使用 /auto-cut 扫描全部镜头，切除首尾黑场与超过 0.35s 的无效气口，把所有镜头按高燃短剧节奏紧凑拼接到 V1 主轨，并在切点添加 0.3s 顺滑叠化。",
    scripts: [
      { file: "scripts/find-cuts.mjs", desc: "结合画面场景变化与静音气口检测候选切点 cuts.json" },
      { file: "scripts/split.mjs", desc: "帧级精准重编码切分并输出片段封面与 manifest.json" },
      { file: "scripts/trim-lead.mjs", desc: "对比稳定参考帧，自动裁掉片头黑场与加载死帧" },
    ],
    rules: [
      "切点严禁落在词语发音中间，必须自动吸附到词间静音间隙",
      "首帧必须直接进入有效画面（opens-on-content），严禁首帧黑场",
      "尾帧不得卡在半截动作或半句台词上，保留 120ms 自然呼吸余量",
    ],
  },
  {
    id: "captions",
    slash: "/captions",
    name: "词级转写与逐词高光字幕",
    enName: "captions",
    badge: "GitHub Skill #2",
    color: "#F59E0B",
    repoUrl: "https://github.com/zaddy99999/video-editing-skills/tree/main/skills/captions",
    localPath: "tools/video-editing-skills/captions/SKILL.md",
    summary:
      "faster-whisper 词级时间戳转写，自动生成短剧爆款逐词高亮字幕（ASS/SRT）并对齐安全区落位 C1 字幕轨。",
    quickPrompt:
      "使用 /captions 为主轨对白自动生成短剧高光词级字幕铺满 C1 轨道，重点情绪词使用花花金高亮，并在开场 00:00 加入悬念钩子大标题。",
    scripts: [
      { file: "scripts/transcribe.py", desc: "faster-whisper word_timestamps=True 生成词级时间戳缓存" },
      { file: "scripts/make-captions.mjs", desc: "按短剧品牌样式包生成逐词高光 ASS 与双语 SRT" },
      { file: "scripts/snap-to-words.mjs", desc: "将全部剪辑切点自动对齐至最近的词间空白" },
      { file: "scripts/burn.mjs", desc: "libass 终混压制高清晰度描边字幕" },
    ],
    rules: [
      "单屏字幕不超过 14 字，严格避开底部交互遮挡区与顶部标题牌",
      "高光关键词采用主题强调色（#F5B841 / #38BDF8）逐词点亮",
      "字幕烧录永远作为视觉管线的最后一步，避免二次缩放模糊",
    ],
  },
  {
    id: "audio-polish",
    slash: "/audio-polish",
    name: "双通响度标准化与对白闪避",
    enName: "audio-polish",
    badge: "GitHub Skill #3",
    color: "#10B981",
    repoUrl: "https://github.com/zaddy99999/video-editing-skills/tree/main/skills/audio-polish",
    localPath: "tools/video-editing-skills/audio-polish/SKILL.md",
    summary:
      "EBU R128 双通 loudnorm 响度标准化（短视频 -14 LUFS / -1.5 dBTP），接缝 30ms 防爆音淡入淡出与 BGM 自动闪避。",
    quickPrompt:
      "使用 /audio-polish 将人声对白标准化到 -14 LUFS 短剧黄金响度，所有硬切接缝加 30ms 防爆音渐变，铺入悬疑卡点 BGM 并在人声段落自动压低 -11dB。",
    scripts: [
      { file: "scripts/loudnorm.mjs", desc: "FFmpeg 双通 EBU R128 测量与线性增益校准（严禁单通呼吸抽吸感）" },
      { file: "scripts/trim-silence.mjs", desc: "裁除首尾死寂并保留 0.15s 自然空气垫，接缝自动加 30ms 微渐变" },
      { file: "scripts/join.mjs", desc: "无爆音音频拼接与跨片段 xfade / acrossfade 交叉淡化" },
    ],
    rules: [
      "每一个硬切点默认注入 30ms 音频微淡入淡出，彻底消除非零采样点爆音",
      "必须在完成所有剪辑切分后再执行双通 loudnorm（切分会改变整体响度统计）",
      "短剧/TikTok 预设严格锁定 -14 LUFS 综合响度与 -1.5 dBTP 真峰值上限",
    ],
  },
  {
    id: "render-qc",
    slash: "/render-qc",
    name: "成片首尾帧联络表与播出质检",
    enName: "render-qc",
    badge: "GitHub Skill #4",
    color: "#A855F7",
    repoUrl: "https://github.com/zaddy99999/video-editing-skills/tree/main/skills/render-qc",
    localPath: "tools/video-editing-skills/render-qc/SKILL.md",
    summary:
      "交付前自动化质检门禁：核验分辨率、帧率、H.264/yuv420p、LUFS 响度、黑帧率与静默轨，生成首尾帧质检报告。",
    quickPrompt:
      "使用 /render-qc 对当前时间线执行全量交付质检：检查画幅帧率一致性、黑场首帧、字幕越界与音轨响度峰值，自动修复异常间隙并输出质检通过报告。",
    scripts: [
      { file: "scripts/verify-render.mjs", desc: "ffprobe + ffmpeg 全面扫描编码、黑帧比、冻结帧与真峰值" },
      { file: "scripts/proof-sheet.mjs", desc: "生成全片每个镜头首尾帧（firstlast）高清质检联络表 PNG" },
      { file: "scripts/approve.mjs", desc: "校验最新质检单与 SHA-256 签名后放行至成品发布目录" },
    ],
    rules: [
      "任何分辨率失配、首帧黑场、综合响度低于 -70 LUFS 静默均阻断放行并定位修复",
      "每次重新修改时间线或重渲染后必须重新生成质检快照",
      "最终导出前给出清晰通过项清单供创作者一键确认交付",
    ],
  },
];
