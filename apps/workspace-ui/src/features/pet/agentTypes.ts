export type BrainMode = "auto" | "yingce_channel" | "custom_llm" | "builtin_agent";

export type ASREngine = "auto" | "browser_stt" | "local_whisper" | "openai_whisper";

export type TTSEngine =
  | "auto"
  | "local_indextts2"
  | "local_voxcpm2"
  | "creation_voice"
  | "openai_tts"
  | "fish_audio"
  | "elevenlabs"
  | "browser_tts";

export type RealtimeEngine = "cascaded_realtime" | "openai_realtime";

export type RealtimeCallState = "idle" | "connecting" | "listening" | "thinking" | "speaking";

export interface PetVoiceConfig {
  asrEngine: ASREngine | string;
  asrBaseUrl?: string;
  asrModel?: string;
  asrLanguage?: string;
  ttsEngine: TTSEngine | string;
  ttsBaseUrl?: string;
  ttsModel?: string;
  ttsVoice?: string;
  ttsSpeed?: number;
  ttsRefAudio?: string;
  ttsEmotion?: string;
  autoSpeak: boolean;
}

export interface PetRealtimeVoiceConfig {
  engine: RealtimeEngine | string;
  realtimeUrl?: string;
  realtimeModel?: string;
  realtimeVoice?: string;
  wakeWordEnabled: boolean;
  wakeWords?: string[];
  bargeInEnabled: boolean;
  vadThreshold?: number;
  silenceDurationMs?: number;
}

export interface PetAgentConfigView {
  userId: string;
  personaName: string;
  personaStyle: string;
  customPrompt?: string;
  autoOpenTool: boolean;
  brainMode: BrainMode | string;
  yingceChannelId?: string;
  llmProvider?: string;
  llmBaseUrl?: string;
  llmModel?: string;
  hasLlmKey: boolean;
  maskedLlmKey?: string;
  hasAsrKey: boolean;
  maskedAsrKey?: string;
  hasTtsKey: boolean;
  maskedTtsKey?: string;
  hasRealtimeKey: boolean;
  maskedRealtimeKey?: string;
  voice: PetVoiceConfig;
  realtime: PetRealtimeVoiceConfig;
  activeBrainSummary: string;
  updatedAt?: string;
}

export interface PetVoiceCapabilities {
  ffmpegAvailable: boolean;
  sileroVadAvailable: boolean;
  localWhisperAvailable: boolean;
  localFunasrAvailable: boolean;
  indexTts2Running: boolean;
  indexTts2Endpoint: string;
  voxCpm2Running: boolean;
  voxCpm2Endpoint: string;
  clonedVoiceCount: number;
  cloudAsrConfigured: boolean;
  cloudTtsConfigured: boolean;
  realtimeConfigured: boolean;
  realtimeEngine: string;
  recommendedAsr: string;
  recommendedTts: string;
  notes?: string[];
}

export interface PetClientCommand {
  type: "open_tool" | "store_sync" | "pet_action" | "pet_bubble" | "set_theme" | "native_bridge" | string;
  toolId?: string;
  target?: string;
  action?: string;
  text?: string;
  params?: Record<string, any>;
  payload?: any;
}

export interface PetToolCall {
  id: string;
  name: string;
  arguments: Record<string, any>;
}

export interface PetToolExecutionOutput {
  ok: boolean;
  toolName: string;
  catalogToolId?: string;
  summary: string;
  data?: any;
  outputPaths?: string[];
  clientCommands?: PetClientCommand[];
  durationMs: number;
  error?: string;
}

export interface PetAgentToolSpec {
  name: string;
  title: string;
  category: "editing" | "script_831" | "creation_audio" | "workspace_studio" | "ecosystem_system" | string;
  catalogToolIds: string[];
  description: string;
  examplePrompts: string[];
  parameters: Record<string, any>;
}

export interface PetSpeechSynthesizeResult {
  ok: boolean;
  engine: string;
  mimeType: string;
  audioBase64?: string;
  audioDataUri?: string;
  audioUrl?: string;
  durationSec?: number;
  sampleRate?: number;
  fallbackWebSpeech?: boolean;
  text?: string;
}

export interface PetChatMessage {
  id: string;
  role: "user" | "assistant" | "system";
  content: string;
  source?: "text" | "voice" | "realtime" | string;
  activeBrain?: string;
  toolCalls?: PetToolCall[];
  toolResults?: PetToolExecutionOutput[];
  clientCommands?: PetClientCommand[];
  audioDataUri?: string;
  createdAt: string;
}

export interface PetChatSession {
  id: string;
  userId: string;
  title: string;
  messages: PetChatMessage[];
  createdAt: string;
  updatedAt: string;
}

export interface PetChatResponse {
  ok: boolean;
  sessionId: string;
  reply: string;
  activeBrain: string;
  fallbackReason?: string;
  petAction: string;
  toolResults?: PetToolExecutionOutput[];
  clientCommands?: PetClientCommand[];
  audio?: PetSpeechSynthesizeResult;
  latencyMs: number;
  message: PetChatMessage;
}

export interface PetStreamEvent {
  type:
    | "status"
    | "delta"
    | "tool_start"
    | "tool_done"
    | "client_command"
    | "pet_action"
    | "tts_chunk"
    | "done"
    | "error"
    | string;
  sessionId?: string;
  text?: string;
  activeBrain?: string;
  petAction?: string;
  toolCall?: PetToolCall;
  toolResult?: PetToolExecutionOutput;
  clientCommand?: PetClientCommand;
  audio?: PetSpeechSynthesizeResult;
  response?: PetChatResponse;
  error?: string;
}

export interface PetLLMTestResult {
  ok: boolean;
  mode: string;
  provider?: string;
  endpoint?: string;
  model?: string;
  sourceDesc?: string;
  latencyMs: number;
  toolCallSupported: boolean;
  replyPreview?: string;
  error?: string;
}

export interface PetDirEntry {
  name: string;
  path: string;
}

export interface PetBrowseDirsResult {
  ok: boolean;
  currentPath: string;
  parentPath?: string;
  quickRoots: PetDirEntry[];
  directories: PetDirEntry[];
  videoCount: number;
  audioCount: number;
  subtitleCount: number;
  scriptCount: number;
  sampleFiles?: string[];
}
