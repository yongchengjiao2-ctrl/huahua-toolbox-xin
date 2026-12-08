import { api, saveBlob } from "@/core/api";
import { apiBase, useConn } from "@/core/conn";
import type {
  AssetCandidate,
  ConfirmedMaterial,
  CreationConversation,
  CreationMessage,
  DramaChapter,
  DramaProjectView,
  DramaShot,
  LinkedCanvasContextPayload,
  ProjectAsset,
  ProjectDetailPayload,
  ShotArtifact,
  ShotBoundAsset,
  ShotStage,
  StudioCanvasView,
  StudioTemplatesPayload,
  UnifiedHistoryItem,
  WorkshopJobResult,
} from "./studioTypes";

export const studioApi = {
  getTemplates() {
    return api.get<StudioTemplatesPayload>("/api/v1/yingce/studio/templates", {
      skipAuthPrompt: true,
      skipLicensePrompt: true,
    });
  },

  listProjects(params?: { status?: string; q?: string }) {
    const sp = new URLSearchParams();
    if (params?.status) sp.set("status", params.status);
    if (params?.q) sp.set("q", params.q);
    const qs = sp.toString();
    return api.get<{ ok: boolean; projects: DramaProjectView[] }>(
      `/api/v1/yingce/studio/projects${qs ? `?${qs}` : ""}`
    );
  },

  createProject(payload: {
    mode: "blank" | "one_liner" | "novel_text" | "video_teardown";
    name?: string;
    description?: string;
    oneLiner?: string;
    novelText?: string;
    teardownText?: string;
    episodeCount?: number;
    aspectRatio?: string;
    stylePresetId?: string;
    customStylePrompt?: string;
    defaultTextModel?: string;
    defaultImageModel?: string;
    defaultVideoModel?: string;
  }) {
    return api.post<{ ok: boolean; project: DramaProjectView }>("/api/v1/yingce/studio/projects", payload);
  },

  async importProjectZip(file: File): Promise<DramaProjectView> {
    const fd = new FormData();
    fd.append("file", file);
    const res = await api.post<{ ok: boolean; project: DramaProjectView }>(
      "/api/v1/yingce/studio/projects/import",
      fd
    );
    return res.project;
  },

  async exportProjectZip(projectId: string, fallbackName: string): Promise<void> {
    const conn = useConn.getState();
    const base = apiBase();
    const headers: Record<string, string> = {};
    if (conn.token) headers["Authorization"] = `Bearer ${conn.token}`;
    const resp = await fetch(`${base}/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/export`, {
      headers,
    });
    if (!resp.ok) {
      const txt = await resp.text();
      throw new Error(txt || `导出失败 (${resp.status})`);
    }
    const blob = await resp.blob();
    saveBlob(blob, `${fallbackName || projectId}.yingce.zip`);
  },

  getProjectDetail(projectId: string) {
    return api.get<ProjectDetailPayload>(`/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}`);
  },

  updateProject(
    projectId: string,
    payload: Partial<{
      name: string;
      description: string;
      aspectRatio: string;
      stylePresetId: string;
      customStylePrompt: string;
      coverUrl: string;
      defaultTextModel: string;
      defaultImageModel: string;
      defaultVideoModel: string;
      status: string;
    }>
  ) {
    return api.put<{ ok: boolean; project: DramaProjectView }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}`,
      payload
    );
  },

  deleteProject(projectId: string) {
    return api.del<{ ok: boolean }>(`/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}`);
  },

  upsertChapter(
    projectId: string,
    payload: {
      id?: string;
      title: string;
      summary?: string;
      sourceText?: string;
      screenplayText?: string;
      rhythmPlan?: string;
      shotTableRows?: string[][];
      shotTableWidths?: number[];
      position?: number;
    }
  ) {
    return api.post<{ ok: boolean; chapter: DramaChapter }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/chapters`,
      payload
    );
  },

  deleteChapter(projectId: string, chapterId: string) {
    return api.post<{ ok: boolean }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/chapters/delete`,
      { chapterId }
    );
  },

  restoreChapterBackup(projectId: string, chapterId: string) {
    return api.post<{ ok: boolean; chapter: DramaChapter }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/chapters/restore`,
      { chapterId }
    );
  },

  convertToScreenplay(projectId: string, chapterId: string, selectedModel?: string) {
    return api.post<{ ok: boolean; chapter: DramaChapter; task?: any }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/chapters/screenplay`,
      { chapterId, selectedModel }
    );
  },

  runWorkshop(
    projectId: string,
    payload: {
      chapterIds: string[];
      mode: string;
      adaptation: string;
      intensity: number;
      language: string;
      format: string;
      customTemplate?: string;
      totalChapters?: number;
      selectedModel?: string;
    }
  ) {
    return api.post<{ ok: boolean; results: WorkshopJobResult[]; task?: any }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/chapters/workshop`,
      payload
    );
  },

  applyWorkshopWriteback(projectId: string, targetField: "screenplayText" | "sourceText", results: WorkshopJobResult[]) {
    return api.post<{ ok: boolean; chapters: DramaChapter[] }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/chapters/workshop-apply`,
      { targetField, results }
    );
  },

  extractChapterAssets(projectId: string, chapterId: string, templateId: string, selectedModel?: string) {
    return api.post<{ ok: boolean; candidates: AssetCandidate[]; task?: any }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/chapters/extract-assets`,
      { chapterId, templateId, selectedModel }
    );
  },

  generateStoryboard(projectId: string, chapterId: string, replaceExisting = true, selectedModel?: string) {
    return api.post<{ ok: boolean; shots: DramaShot[]; task?: any }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/chapters/generate-storyboard`,
      { chapterId, replaceExisting, selectedModel }
    );
  },

  saveConfirmedMaterial(
    projectId: string,
    payload: {
      id?: string;
      type: string;
      title: string;
      content: string;
      enabled?: boolean;
      sourceConversationId?: string;
      sourceMessageId?: string;
    }
  ) {
    return api.post<{ ok: boolean; material: ConfirmedMaterial }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/materials`,
      payload
    );
  },

  deleteConfirmedMaterial(projectId: string, materialId: string) {
    return api.post<{ ok: boolean }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/materials/delete`,
      { materialId }
    );
  },

  reviewCandidate(
    projectId: string,
    payload: {
      candidateId: string;
      action: "confirm_new" | "merge_into" | "reject";
      mergeTargetAssetId?: string;
      nameOverride?: string;
      promptOverride?: string;
    }
  ) {
    return api.post<{ ok: boolean; asset?: ProjectAsset }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/candidates/review`,
      payload
    );
  },

  upsertProjectAsset(
    projectId: string,
    payload: Partial<ProjectAsset> & { name: string; category: string; prompt: string; activeVersion?: number }
  ) {
    return api.post<{ ok: boolean; asset: ProjectAsset }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/assets`,
      payload
    );
  },

  deleteProjectAsset(projectId: string, assetId: string) {
    return api.post<{ ok: boolean }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/assets/delete`,
      { assetId }
    );
  },

  generateAssetImage(projectId: string, assetId: string, selectedModel?: string, aspectRatio?: string) {
    return api.post<{ ok: boolean; asset: ProjectAsset; task?: any }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/assets/generate-image`,
      { assetId, selectedModel, aspectRatio }
    );
  },

  upsertShot(
    projectId: string,
    payload: {
      id?: string;
      chapterId: string;
      title: string;
      durationSec: number;
      aspectRatio?: string;
      cameraSize?: string;
      cameraAngle?: string;
      cameraMovement?: string;
      lighting?: string;
      actionNote?: string;
      dialogue?: string;
      soundEffect?: string;
      transitionNote?: string;
      script?: string;
      pureVideoPrompt?: string;
      selectedImageModel?: string;
      selectedVideoModel?: string;
      boundAssets?: ShotBoundAsset[];
    }
  ) {
    return api.post<{ ok: boolean; shot: DramaShot }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/shots`,
      payload
    );
  },

  deleteShot(projectId: string, shotId: string) {
    return api.post<{ ok: boolean }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/shots/delete`,
      { shotId }
    );
  },

  generateShotStage(
    projectId: string,
    payload: {
      shotId: string;
      stage: ShotStage;
      selectedModel?: string;
      resolution?: string;
      generateAudio?: boolean;
      extraPrompt?: string;
    }
  ) {
    return api.post<{ ok: boolean; shot: DramaShot; artifact: ShotArtifact; task?: any }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/shots/generate-stage`,
      payload
    );
  },

  selectShotArtifact(projectId: string, shotId: string, stage: ShotStage, artifactId: string) {
    return api.post<{ ok: boolean; shot: DramaShot }>(
      `/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/shots/select-artifact`,
      { shotId, stage, artifactId }
    );
  },

  sendShotToCanvas(
    projectId: string,
    payload: {
      shotId: string;
      targetCanvasId?: string;
      newCanvasName?: string;
    }
  ) {
    return api.post<{
      ok: boolean;
      result: {
        canvasId: string;
        canvasName: string;
        primaryNodeId: string;
        focusedNodeIds: string[];
      };
    }>(`/api/v1/yingce/studio/projects/${encodeURIComponent(projectId)}/shots/send-to-canvas`, payload);
  },

  listCanvases(params?: { scope?: "free" | "project" | "all"; projectId?: string; trashed?: boolean }) {
    const sp = new URLSearchParams();
    if (params?.scope) sp.set("scope", params.scope);
    if (params?.projectId) sp.set("projectId", params.projectId);
    if (params?.trashed) sp.set("trashed", "1");
    const qs = sp.toString();
    return api.get<{ ok: boolean; canvases: StudioCanvasView[] }>(
      `/api/v1/yingce/studio/canvases${qs ? `?${qs}` : ""}`
    );
  },

  createCanvas(payload: { name: string; projectId?: string; chapterId?: string }) {
    return api.post<{ ok: boolean; canvas: StudioCanvasView }>("/api/v1/yingce/studio/canvases", payload);
  },

  updateCanvas(
    roomId: string,
    payload: Partial<{
      name: string;
      projectId: string;
      chapterIds: string[];
      starred: boolean;
      trashed: boolean;
    }>
  ) {
    return api.put<{ ok: boolean }>("/api/v1/yingce/studio/canvases", { roomId, ...payload });
  },

  permanentDeleteCanvas(roomId: string) {
    return api.del<{ ok: boolean }>(`/api/v1/yingce/studio/canvases?roomId=${encodeURIComponent(roomId)}`);
  },

  getCanvasContext(roomId: string) {
    return api.get<LinkedCanvasContextPayload>(
      `/api/v1/yingce/studio/canvases/context?roomId=${encodeURIComponent(roomId)}`
    );
  },

  listConversations(projectId?: string) {
    const qs = projectId ? `?projectId=${encodeURIComponent(projectId)}` : "";
    return api.get<{ ok: boolean; conversations: CreationConversation[] }>(
      `/api/v1/yingce/studio/conversations${qs}`
    );
  },

  sendConversationMessage(payload: {
    conversationId?: string;
    projectId?: string;
    chapterId?: string;
    title?: string;
    prompt: string;
    modality: "text" | "image" | "video" | "audio";
    selectedModel?: string;
    aspectRatio?: string;
    durationSec?: number;
    skillIds?: string[];
    referenceChapterIds?: string[];
  }) {
    return api.post<{
      ok: boolean;
      conversation: CreationConversation;
      message: CreationMessage;
      task?: any;
    }>("/api/v1/yingce/studio/conversations", payload);
  },

  deleteConversation(conversationId: string) {
    return api.del<{ ok: boolean }>(
      `/api/v1/yingce/studio/conversations?conversationId=${encodeURIComponent(conversationId)}`
    );
  },

  saveMessageToChapter(payload: {
    projectId: string;
    mode: "create_single" | "append_existing" | "split_headings";
    targetChapterId?: string;
    chapterTitle?: string;
    content: string;
    targetField?: "sourceText" | "screenplayText";
  }) {
    return api.post<{ ok: boolean; chapters: DramaChapter[] }>(
      "/api/v1/yingce/studio/conversations/save-to-chapter",
      payload
    );
  },

  getActiveSkills() {
    return api.get<{ ok: boolean; skillIds: string[] }>("/api/v1/yingce/studio/active-skills");
  },

  setActiveSkills(skillIds: string[]) {
    return api.put<{ ok: boolean; skillIds: string[] }>("/api/v1/yingce/studio/active-skills", { skillIds });
  },

  listUnifiedHistory(params?: {
    modality?: string;
    sourceType?: string;
    projectId?: string;
    canvasId?: string;
    q?: string;
  }) {
    const sp = new URLSearchParams();
    if (params?.modality) sp.set("modality", params.modality);
    if (params?.sourceType) sp.set("sourceType", params.sourceType);
    if (params?.projectId) sp.set("projectId", params.projectId);
    if (params?.canvasId) sp.set("canvasId", params.canvasId);
    if (params?.q) sp.set("q", params.q);
    const qs = sp.toString();
    return api.get<{ ok: boolean; items: UnifiedHistoryItem[] }>(
      `/api/v1/yingce/studio/history${qs ? `?${qs}` : ""}`
    );
  },
};
