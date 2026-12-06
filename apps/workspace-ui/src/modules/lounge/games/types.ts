import { api } from "@/core/api";
import { useConn } from "@/core/conn";

export type EntTab = "hub" | "music" | "film" | "games";

export type ArcadeGameId =
  | "doudizhu"
  | "monopoly"
  | "tank"
  | "match3"
  | "tetris"
  | "g2048"
  | "snake"
  | "retro_ra2";

export type LeaderboardGameKey =
  | "doudizhu"
  | "board_monopoly"
  | "tank_battle"
  | "match3"
  | "tetris"
  | "huahua_2048"
  | "huahua_snake"
  | "fc_emulator";

export const GAME_TO_LEADERBOARD: Record<ArcadeGameId, LeaderboardGameKey> = {
  doudizhu: "doudizhu",
  monopoly: "board_monopoly",
  tank: "tank_battle",
  match3: "match3",
  tetris: "tetris",
  g2048: "huahua_2048",
  snake: "huahua_snake",
  retro_ra2: "fc_emulator",
};

export const LEADERBOARD_OPTIONS: Array<{ value: LeaderboardGameKey; label: string }> = [
  { value: "doudizhu", label: "三人斗地主榜" },
  { value: "board_monopoly", label: "大富翁资产榜" },
  { value: "tank_battle", label: "坦克大战榜" },
  { value: "match3", label: "消消乐高分榜" },
  { value: "tetris", label: "俄罗斯方块榜" },
  { value: "huahua_2048", label: "2048 排行榜" },
  { value: "huahua_snake", label: "贪吃蛇排行榜" },
  { value: "fc_emulator", label: "FC 复古卡带榜" },
];

export interface GameScoreEntry {
  id?: string;
  gameId?: string;
  userId?: string;
  displayName?: string;
  playerName?: string;
  score: number;
  maxTileOrLv?: number;
  createdAt?: string;
}

export type LeaderboardsMap = Record<string, GameScoreEntry[]>;

export interface DdzPlayer {
  userId: string;
  displayName: string;
  isBot?: boolean;
  ready?: boolean;
  hand?: number[];
  handCount: number;
  shots?: number;
  delta?: number;
  totalScore: number;
}

export interface DdzRoom {
  id: string;
  title: string;
  hostUserId?: string;
  phase: "waiting" | "bidding" | "playing" | "finished" | string;
  round?: number;
  revision?: number;
  turn: number;
  landlord: number;
  highBid: number;
  bidsCount?: number;
  multiplier: number;
  lastSeat: number;
  lastCards?: number[];
  lastPattern?: string;
  passes?: number;
  bottom?: number[];
  notice?: string;
  spring?: boolean;
  players?: DdzPlayer[];
}

export interface MonopolyTile {
  index: number;
  name: string;
  kind: "start" | "estate" | "chance" | "tax" | "rest" | string;
  colorGroup?: string;
  price: number;
  baseRent: number;
  currentRent?: number;
  ownerSeat: number;
  level: number;
}

export interface MonopolyPlayer {
  userId: string;
  displayName: string;
  isBot?: boolean;
  position: number;
  cash: number;
  netWorth: number;
  bankrupt?: boolean;
  color: string;
}

export interface MonopolyRoom {
  id: string;
  title: string;
  groupName?: string;
  hostUserId?: string;
  status?: string;
  started: boolean;
  finished: boolean;
  turn: number;
  roundCount: number;
  pendingAction?: "" | "buy" | "upgrade" | string;
  lastDice?: [number, number];
  lastMoveLog?: string;
  winnerUserId?: string;
  winnerName?: string;
  players?: MonopolyPlayer[];
  tiles?: MonopolyTile[];
}

export interface SandboxFile {
  name: string;
  displayPath: string;
  streamUrl: string;
  kind: string;
  sizeBytes?: number;
}

export interface FilmWatchProgress {
  videoKey: string;
  title: string;
  positionSec: number;
  durationSec: number;
  playbackRate: number;
  updatedAt?: string;
}

export interface LxMusicStatus {
  detected: boolean;
  exePath: string;
  dirPath: string;
  dataDir: string;
  dailyDir: string;
  sourceFile?: string;
  bootstrapDetected: boolean;
  sourcesJsonDetected: boolean;
  exeSizeBytes: number;
  running: boolean;
  pid?: number;
}

export interface LxMusicPlayResult {
  query: string;
  title: string;
  artist?: string;
  lxDetected: boolean;
  lxLaunched: boolean;
  handoffFile?: string;
  previewUrl?: string;
  artworkUrl?: string;
  matchedTrack?: string;
  matchedArtist?: string;
  message: string;
}

export interface DramaMusicMoodMeta {
  code?: string;
  name?: string;
  shortLabel?: string;
  description?: string;
  key?: string;
  label?: string;
  desc?: string;
}

export interface DramaMusicItem {
  id: string;
  rank: number;
  rankDelta?: number;
  rankDeltaLabel?: string;
  isNew?: boolean;
  title: string;
  artist: string;
  market?: string;
  language?: string;
  sourcePlatform?: string;
  moodCategory?: string;
  moodLabel?: string;
  plotScenes?: string[];
  dropHookHint?: string;
  bpm?: number;
  durationSec?: number;
  commercialSafe?: boolean;
  heatScore?: number;
  heatDisplay?: string;
  growthPct?: number;
  linkedDramas?: string[];
  sourceName?: string;
}

export interface DramaMusicResponse {
  ok?: boolean;
  total?: number;
  allTotal?: number;
  items?: DramaMusicItem[];
  moodStats?: Array<{
    moodCategory?: string;
    moodLabel?: string;
    totalCount?: number;
    mood?: string;
    label?: string;
    count?: number;
  }>;
  filterOptions?: {
    platforms?: string[];
    languages?: string[];
    moods?: DramaMusicMoodMeta[];
  };
}

export interface HuahuaFilmStatus {
  detected: boolean;
  exeDetected: boolean;
  toolsDetected: boolean;
  exePath: string;
  toolsDir: string;
  sourcesPath?: string;
  sourceCount: number;
  running: boolean;
  pid?: number;
  bossRestoreSupported: boolean;
  lastRestoreAt?: string;
}

export interface FcRomEntry {
  id: string;
  name: string;
  file: string;
  sizeBytes: number;
  prgKb: number;
  chrKb: number;
  validInes: boolean;
  compatible: boolean;
  romUrl: string;
}

export interface FcRomListResponse {
  detected: boolean;
  arcadeDir: string;
  jsnesReady: boolean;
  emulatorUrl: string;
  totalCount: number;
  compatibleCount: number;
  matchedCount: number;
  roms: FcRomEntry[];
}

export interface ArcadeGameEntry {
  id: string;
  category: string;
  icon: string;
  name: string;
  description: string;
  relPath: string;
  entryUrl: string;
  leaderboardKey?: string;
  scored: boolean;
  available: boolean;
}

export interface ArcadeCatalogResponse {
  detected: boolean;
  arcadeDir: string;
  totalFcRoms: number;
  compatibleFcRoms: number;
  tankReady: boolean;
  bridgeReady: boolean;
  fcEmulatorReady: boolean;
  republicReady: boolean;
  tankEntryUrl: string;
  fcEntryUrl: string;
  games: ArcadeGameEntry[];
}

export interface RepublicStatus {
  detected: boolean;
  arcadeDir: string;
  manifestPath?: string;
  repairScript?: string;
  repairScriptText?: string;
  build?: string;
  manifestFiles: number;
  installedExe?: string;
  installed: boolean;
}

export function currentPlayerDisplayName(fallback = "花花创作者"): string {
  const u = useConn.getState().user;
  return (u && (u.displayName || u.username)) || fallback;
}

/** 统一向服务端 GameScoreJournal 提交游戏分数并返回最新排行榜 */
export async function submitGameScore(
  gameId: LeaderboardGameKey,
  score: number,
  maxTileOrLv = 1
): Promise<LeaderboardsMap | null> {
  const rounded = Math.round(score);
  if (rounded <= 0) return null;
  const playerName = currentPlayerDisplayName();
  const res = await api<{ leaderboards?: LeaderboardsMap }>("/api/v1/ecosystem/games/score", {
    method: "POST",
    body: {
      gameId,
      game: gameId,
      displayName: playerName,
      playerName,
      score: rounded,
      maxTileOrLv: Number(maxTileOrLv || 1),
    },
  });
  return res?.leaderboards || null;
}

/** 向 Wave2 真实游戏战绩接口提交来自 bridge.js 运行时的真实得分（拒绝 0 分与随机假分） */
export async function submitVerifiedArcadeScore(params: {
  gameId: LeaderboardGameKey;
  score: number;
  level?: number;
  done?: boolean;
  sessionId?: string;
}): Promise<LeaderboardsMap | null> {
  const rounded = Math.round(params.score);
  if (rounded <= 0) return null;
  const playerName = currentPlayerDisplayName();
  try {
    const res = await api<{ leaderboards?: LeaderboardsMap }>("/api/v1/ecosystem/arcade/score", {
      method: "POST",
      body: {
        gameId: params.gameId,
        score: rounded,
        level: Number(params.level || 1),
        done: Boolean(params.done),
        sessionId: params.sessionId || "",
        source: "bridge",
        displayName: playerName,
      },
    });
    return res?.leaderboards || null;
  } catch {
    return submitGameScore(params.gameId, rounded, params.level || 1);
  }
}

/** 判断键盘事件是否发生在输入控件内 */
export function isEditableTarget(target: EventTarget | null): boolean {
  const el = target as HTMLElement | null;
  if (!el) return false;
  const tag = el.tagName || "";
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || el.isContentEditable;
}
