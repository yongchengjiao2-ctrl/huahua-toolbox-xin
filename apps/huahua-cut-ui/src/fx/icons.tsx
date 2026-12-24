import {
  Activity, AudioWaveform, Bot, Captions, Ear, Eraser, Eye, FileInput, FolderInput, Gauge, Heading, Image, Languages, Mic, Music, Palette,
  PenLine, Scan, ScanLine, Scissors, Share, Smartphone, Sparkles, TextSearch, UserRound, Wand2, ZoomIn, type LucideIcon,
} from "lucide-react";

/** 一种含义一个图标：导入 = 箭头进文件，导出 = 箭头出方框；箭头落到横线上的 Download 只表示从网上下载 */
export { FileInput as ImportIcon, FolderInput as ImportFolderIcon, Share as ExportIcon };

const MAP: Record<string, LucideIcon> = {
  bot: Bot, "pen-line": PenLine, heading: Heading, mic: Mic, music: Music, "audio-waveform": AudioWaveform, gauge: Gauge, ear: Ear,
  captions: Captions, "text-search": TextSearch, languages: Languages, scissors: Scissors, sparkles: Sparkles, activity: Activity,
  "layout-grid": ScanLine, eye: Eye, wand: Wand2, smartphone: Smartphone, "zoom-in": ZoomIn, palette: Palette, scan: Scan, "user-round": UserRound,
  eraser: Eraser, image: Image,
};

export function CapIcon({ name, size = 16 }: { name: string; size?: number }) {
  const I = MAP[name] || Sparkles;
  return <I size={size} />;
}
