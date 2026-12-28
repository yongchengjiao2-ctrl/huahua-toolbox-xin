// 五类声音，永远按这个顺序；完整音轨只由交付产生，不能选。
import { AudioLines, Footprints, Mic, Music, Wind, Zap, type LucideIcon } from "lucide-react";

export type Kind = "fx" | "foley" | "music" | "voice" | "ambience";
export type AnyKind = Kind | "full";
export const KINDS: Kind[] = ["fx", "foley", "music", "voice", "ambience"];
export const ORDER: AnyKind[] = ["full", ...KINDS];
export const KIND_NAMES: Record<AnyKind, string> = { full: "完整音轨", fx: "特殊音效", foley: "拟音", music: "音乐", voice: "人声", ambience: "环境声" };
export const KIND_ICONS: Record<AnyKind, LucideIcon> = { full: AudioLines, fx: Zap, foley: Footprints, music: Music, voice: Mic, ambience: Wind };
const LANE: Record<AnyKind, string> = { full: "full", fx: "sfx", foley: "foley", music: "music", voice: "voice", ambience: "ambience" };
export const kindColor = (k: AnyKind) => `var(--hh-lane-${LANE[k]})`;
export const isKind = (k: unknown): k is AnyKind => typeof k === "string" && Object.hasOwn(KIND_NAMES, k);
export const inOrder = <T extends AnyKind>(list: readonly T[]) => ORDER.filter((k): k is T => (list as readonly string[]).includes(k));
