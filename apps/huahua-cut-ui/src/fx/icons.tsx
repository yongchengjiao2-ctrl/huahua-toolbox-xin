import {
  Activity, AudioWaveform, Bot, Captions, Ear, Eraser, Gauge, Heading, Image, Languages, LayoutGrid, Mic, Music, Palette,
  PenLine, Scan, Scissors, Smartphone, Sparkles, TextSearch, UserRound, Wand2, ZoomIn, type LucideIcon,
} from "lucide-react";

const MAP: Record<string, LucideIcon> = {
  bot: Bot, "pen-line": PenLine, heading: Heading, mic: Mic, music: Music, "audio-waveform": AudioWaveform, gauge: Gauge, ear: Ear,
  captions: Captions, "text-search": TextSearch, languages: Languages, scissors: Scissors, sparkles: Sparkles, activity: Activity,
  "layout-grid": LayoutGrid, wand: Wand2, smartphone: Smartphone, "zoom-in": ZoomIn, palette: Palette, scan: Scan, "user-round": UserRound,
  eraser: Eraser, image: Image,
};

export function CapIcon({ name, size = 16 }: { name: string; size?: number }) {
  const I = MAP[name] || Sparkles;
  return <I size={size} />;
}
