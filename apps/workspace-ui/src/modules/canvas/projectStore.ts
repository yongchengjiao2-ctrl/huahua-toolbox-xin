import { create } from "zustand";
import { api } from "@/core/api";

export interface ProjectMember {
  userId: string;
  username: string;
  displayName: string;
  role: "owner" | "editor" | "commenter" | "viewer" | string;
  addedAt?: string;
}

export interface ProjectEpisode {
  episodeNo: number;
  title: string;
  roomId: string;
  novelText?: string;
  originalText?: string;
  scriptText?: string;
  status: "draft" | "working" | "done" | string;
  updatedAt?: string;
}

export interface DramaProject {
  id: string;
  title: string;
  totalEpisodes: number;
  aspectRatio: string;
  ownerUserId: string;
  ownerName: string;
  members: Record<string, ProjectMember>;
  episodes: Record<string, ProjectEpisode>;
  createdAt?: string;
  updatedAt?: string;
}

interface CollabProjectStore {
  projects: DramaProject[];
  selectedProjectId: string;
  selectedEpisodeNo: number;
  activeEpisode: ProjectEpisode | null;
  activeRoomId: string;
  loading: boolean;
  opening: boolean;
  loadProjects: () => Promise<DramaProject[]>;
  selectProjectEpisode: (projectId: string, epNo: number) => void;
  createProject: (input: {
    title: string;
    totalEpisodes: number;
    aspectRatio: string;
    memberUsernames?: string[];
  }) => Promise<DramaProject>;
  upsertMember: (input: {
    projectId: string;
    username: string;
    role: string;
    remove?: boolean;
  }) => Promise<DramaProject>;
  openEpisode: (projectId: string, epNo: number, title?: string) => Promise<{
    project: DramaProject;
    episode: ProjectEpisode;
    roomId: string;
    role: string;
  }>;
  setActiveEpisode: (ep: ProjectEpisode | null) => void;
}

export const useCollabProjectStore = create<CollabProjectStore>((set, get) => ({
  projects: [],
  selectedProjectId: "",
  selectedEpisodeNo: 1,
  activeEpisode: null,
  activeRoomId: "",
  loading: false,
  opening: false,

  loadProjects: async () => {
    set({ loading: true });
    try {
      const res = await api.get<{ projects?: DramaProject[] }>("/api/v1/collab/projects", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      });
      const list = Array.isArray(res?.projects) ? res.projects : [];
      const curProjId = get().selectedProjectId;
      const picked = list.find((p) => p.id === curProjId) || list[0] || null;
      const epNo = get().selectedEpisodeNo || 1;
      const ep = picked?.episodes?.[String(epNo)] || null;
      set({
        projects: list,
        selectedProjectId: picked ? picked.id : "",
        activeEpisode: ep,
        activeRoomId: ep?.roomId || "",
      });
      return list;
    } catch {
      return get().projects;
    } finally {
      set({ loading: false });
    }
  },

  selectProjectEpisode: (projectId, epNo) => {
    const p = get().projects.find((item) => item.id === projectId);
    const ep = p?.episodes?.[String(epNo)] || null;
    set({
      selectedProjectId: projectId,
      selectedEpisodeNo: epNo > 0 ? epNo : 1,
      activeEpisode: ep,
      activeRoomId: ep?.roomId || "",
    });
  },

  createProject: async (input) => {
    const res = await api.post<{ project: DramaProject }>("/api/v1/collab/projects", input);
    const created = res.project;
    const list = [created, ...get().projects.filter((x) => x.id !== created.id)];
    const firstEp = created.episodes?.["1"] || null;
    set({
      projects: list,
      selectedProjectId: created.id,
      selectedEpisodeNo: 1,
      activeEpisode: firstEp,
      activeRoomId: firstEp?.roomId || "",
    });
    return created;
  },

  upsertMember: async (input) => {
    const res = await api.post<{ project: DramaProject }>("/api/v1/collab/projects/members", input);
    const updated = res.project;
    set({
      projects: get().projects.map((p) => (p.id === updated.id ? updated : p)),
    });
    return updated;
  },

  openEpisode: async (projectId, epNo, title) => {
    set({ opening: true });
    try {
      const res = await api.post<{
        project: DramaProject;
        episode: ProjectEpisode;
        roomId: string;
        role: string;
      }>("/api/v1/collab/projects/episodes/open", {
        projectId,
        episodeNo: epNo,
        title,
      });
      const updatedProj = res.project;
      const exists = get().projects.some((p) => p.id === updatedProj.id);
      const nextProjects = exists
        ? get().projects.map((p) => (p.id === updatedProj.id ? updatedProj : p))
        : [updatedProj, ...get().projects];
      set({
        projects: nextProjects,
        selectedProjectId: updatedProj.id,
        selectedEpisodeNo: res.episode.episodeNo,
        activeEpisode: res.episode,
        activeRoomId: res.roomId,
      });
      return res;
    } finally {
      set({ opening: false });
    }
  },

  setActiveEpisode: (ep) => {
    if (!ep) {
      set({ activeEpisode: null });
      return;
    }
    const pid = get().selectedProjectId;
    set({
      activeEpisode: ep,
      projects: get().projects.map((p) =>
        p.id === pid
          ? {
              ...p,
              episodes: {
                ...(p.episodes || {}),
                [String(ep.episodeNo)]: ep,
              },
            }
          : p
      ),
    });
  },
}));
