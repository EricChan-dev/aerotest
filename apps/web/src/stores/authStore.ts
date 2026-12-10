import type { AuthUser } from "@aerotest/protocol";
import { create } from "zustand";
import * as api from "../lib/api";
import { useWorkspaceStore } from "./workspaceStore";

export interface AuthStoreState {
  mode: "loopback" | "password" | null;
  setupRequired: boolean;
  authenticated: boolean;
  user: AuthUser | null;
  initialized: boolean;
  loading: boolean;
  error: string | null;

  initialize: () => Promise<void>;
  setupAdmin: (username: string, password: string) => Promise<boolean>;
  login: (username: string, password: string) => Promise<boolean>;
  ssoLogin: (req: api.SSOLoginInput) => Promise<boolean>;
  logout: () => Promise<void>;
  clearError: () => void;
}

export const useAuthStore = create<AuthStoreState>((set) => ({
  mode: null,
  setupRequired: false,
  authenticated: false,
  user: null,
  initialized: false,
  loading: true,
  error: null,

  initialize: async () => {
    set({ loading: true, error: null });
    try {
      const status = await api.getAuthMode();
      if (status.authenticated && status.user?.workspaceId) {
        const curWs = useWorkspaceStore.getState().workspaceId;
        if (!curWs || curWs === "default") {
          useWorkspaceStore
            .getState()
            .setWorkspaceId(status.user.workspaceId, false);
        }
      }
      set({
        mode: status.mode,
        setupRequired: Boolean(status.setupRequired),
        authenticated: Boolean(status.authenticated),
        user: status.user ?? null,
        initialized: true,
        loading: false,
        error: null,
      });
    } catch (err) {
      const msg =
        err instanceof Error ? err.message : "无法连接 AeroTest 控制平面";
      set({
        initialized: true,
        loading: false,
        error: msg,
      });
    }
  },

  setupAdmin: async (username: string, password: string) => {
    set({ loading: true, error: null });
    try {
      const resp = await api.setupAdmin(username, password);
      if (resp.user?.workspaceId) {
        useWorkspaceStore.getState().setWorkspaceId(resp.user.workspaceId);
      }
      set({
        mode: "password",
        setupRequired: false,
        authenticated: true,
        user: resp.user,
        initialized: true,
        loading: false,
        error: null,
      });
      return true;
    } catch (err) {
      const msg =
        err instanceof Error ? err.message : "初始化管理员账号失败";
      set({ loading: false, error: msg });
      return false;
    }
  },

  login: async (username: string, password: string) => {
    set({ loading: true, error: null });
    try {
      const resp = await api.login(username, password);
      if (resp.user?.workspaceId) {
        useWorkspaceStore.getState().setWorkspaceId(resp.user.workspaceId);
      }
      set({
        mode: "password",
        setupRequired: false,
        authenticated: true,
        user: resp.user,
        initialized: true,
        loading: false,
        error: null,
      });
      return true;
    } catch (err) {
      const msg = err instanceof Error ? err.message : "登录失败，请检查账号密码";
      set({ loading: false, error: msg });
      return false;
    }
  },

  ssoLogin: async (req: api.SSOLoginInput) => {
    set({ loading: true, error: null });
    try {
      const resp = await api.ssoLogin(req);
      const wsId = resp.workspaceId || resp.user?.workspaceId || "default";
      useWorkspaceStore.getState().setWorkspaceId(wsId);
      set({
        mode: "password",
        setupRequired: false,
        authenticated: true,
        user: resp.user,
        initialized: true,
        loading: false,
        error: null,
      });
      return true;
    } catch (err) {
      const msg =
        err instanceof Error ? err.message : "企业 SSO 单点登录认证失败";
      set({ loading: false, error: msg });
      return false;
    }
  },

  logout: async () => {
    set({ loading: true, error: null });
    try {
      await api.logout();
    } catch {
      // Even if network logout fails, clear local authenticated session
    } finally {
      set({
        authenticated: false,
        user: null,
        loading: false,
        error: null,
      });
    }
  },

  clearError: () => set({ error: null }),
}));
