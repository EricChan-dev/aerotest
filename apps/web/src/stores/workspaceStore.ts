import { create } from "zustand";
import * as api from "../lib/api";

export interface WorkspaceStoreState {
  workspaceId: string;
  workspaces: api.WorkspaceRecordView[];
  role: string;
  loading: boolean;

  setWorkspaceId: (workspaceId: string, persist?: boolean) => void;
  loadWorkspaces: () => Promise<void>;
  upsertLocalWorkspace: (ws: api.WorkspaceRecordView) => void;
  reset: () => void;
}

const DEFAULT_FALLBACK_WORKSPACE: api.WorkspaceRecordView = {
  id: "default",
  name: "默认工作区",
  plan: "community",
  defaultEntryMode: "workbench",
  maxConcurrentRuns: 4,
  monthlyAiCredits: 1000,
  usedAiCredits: 0,
  usedDeviceMinutes: 0,
  createdAt: 0,
};

export const useWorkspaceStore = create<WorkspaceStoreState>((set, get) => ({
  workspaceId: api.getActiveWorkspaceId(),
  workspaces: [DEFAULT_FALLBACK_WORKSPACE],
  role: "admin",
  loading: false,

  setWorkspaceId: (workspaceId: string, persist = true) => {
    const normalized =
      workspaceId && workspaceId.trim().length > 0
        ? workspaceId.trim()
        : "default";
    api.setActiveWorkspaceId(normalized, persist);
    set({ workspaceId: normalized });
  },

  loadWorkspaces: async () => {
    set({ loading: true });
    const applyWorkspacesResponse = (resp: api.ListWorkspacesResponse) => {
      const list =
        resp.workspaces.length > 0
          ? resp.workspaces
          : [DEFAULT_FALLBACK_WORKSPACE];
      const current = get().workspaceId;
      const validId = list.some((w) => w.id === current)
        ? current
        : resp.activeWorkspaceId || list[0]!.id;
      api.setActiveWorkspaceId(validId, true);
      set({
        workspaces: list,
        workspaceId: validId,
        role: resp.role || get().role,
        loading: false,
      });
    };

    try {
      const resp = await api.listWorkspaces();
      applyWorkspacesResponse(resp);
    } catch (err) {
      const status = err instanceof api.ApiError ? err.status : 0;
      const currentWs = get().workspaceId || api.getActiveWorkspaceId();
      if (currentWs !== "default" && (status === 403 || status === 404)) {
        api.setActiveWorkspaceId("default", true);
        set({ workspaceId: "default" });
        try {
          const retryResp = await api.listWorkspaces();
          applyWorkspacesResponse(retryResp);
          return;
        } catch {
          // Fall through to clear loading state
        }
      }
      set({ loading: false });
    }
  },

  upsertLocalWorkspace: (ws: api.WorkspaceRecordView) => {
    set((state) => {
      const exists = state.workspaces.some((item) => item.id === ws.id);
      return {
        workspaces: exists
          ? state.workspaces.map((item) => (item.id === ws.id ? ws : item))
          : [...state.workspaces, ws],
      };
    });
  },

  reset: () => {
    api.setActiveWorkspaceId("default", true);
    set({
      workspaceId: "default",
      workspaces: [DEFAULT_FALLBACK_WORKSPACE],
      role: "admin",
      loading: false,
    });
  },
}));
