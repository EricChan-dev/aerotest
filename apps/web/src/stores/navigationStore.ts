import {
  normalizeWorkspaceEntryMode,
  type WorkspaceEntryMode,
} from "@aerotest/protocol";
import { create } from "zustand";

export type StudioNavView =
  | "workbench"
  | "hub"
  | "remote"
  | "automation"
  | "extensions";

export const PREFERRED_NAV_STORAGE_KEY = "aerotest_preferred_nav_v3";

const VALID_ENTRY_MODES: ReadonlySet<string> = new Set([
  "workbench",
  "hub",
  "automation",
  "extensions",
]);

export function readSavedPreferredNav(): WorkspaceEntryMode | null {
  if (typeof window === "undefined") {
    return null;
  }
  try {
    const raw = window.localStorage?.getItem(PREFERRED_NAV_STORAGE_KEY)?.trim().toLowerCase();
    if (raw && VALID_ENTRY_MODES.has(raw)) {
      return raw as WorkspaceEntryMode;
    }
  } catch {
    // Ignore storage read restrictions
  }
  return null;
}

/**
 * 3-Tier Entry Mode Resolution:
 * 1. Saved personal preference in localStorage (`aerotest_preferred_nav_v3`)
 * 2. Workspace `defaultEntryMode`
 * 3. Built-in default `"workbench"`
 */
export function resolveInitialNav(
  workspaceDefaultEntryMode?: string
): WorkspaceEntryMode {
  const saved = readSavedPreferredNav();
  if (saved) {
    return saved;
  }
  if (workspaceDefaultEntryMode && workspaceDefaultEntryMode.trim().length > 0) {
    return normalizeWorkspaceEntryMode(workspaceDefaultEntryMode);
  }
  return "workbench";
}

export interface NavigationStoreState {
  activeView: StudioNavView;
  hasExplicitUserPreference: boolean;
  commandPaletteOpen: boolean;

  setCommandPaletteOpen: (open: boolean) => void;
  selectView: (view: StudioNavView, persist?: boolean) => void;
  syncWithWorkspaceDefault: (workspaceDefaultEntryMode?: string) => void;
  clearUserPreference: (workspaceDefaultEntryMode?: string) => void;
}

const initialSaved = readSavedPreferredNav();
const initialView: StudioNavView = initialSaved ?? "workbench";

export const useNavigationStore = create<NavigationStoreState>((set, get) => ({
  activeView: initialView,
  hasExplicitUserPreference: initialSaved !== null,
  commandPaletteOpen: false,

  setCommandPaletteOpen: (open: boolean) => {
    set({ commandPaletteOpen: open });
  },

  selectView: (view: StudioNavView, persist = true) => {
    if (persist && VALID_ENTRY_MODES.has(view)) {
      try {
        window.localStorage?.setItem(PREFERRED_NAV_STORAGE_KEY, view);
      } catch {
        // Ignore storage write restrictions
      }
      set({
        activeView: view,
        hasExplicitUserPreference: true,
      });
      return;
    }
    set({ activeView: view });
  },

  syncWithWorkspaceDefault: (workspaceDefaultEntryMode?: string) => {
    const saved = readSavedPreferredNav();
    if (saved || get().hasExplicitUserPreference) {
      return;
    }
    const resolved = resolveInitialNav(workspaceDefaultEntryMode);
    set({ activeView: resolved });
  },

  clearUserPreference: (workspaceDefaultEntryMode?: string) => {
    try {
      window.localStorage?.removeItem(PREFERRED_NAV_STORAGE_KEY);
    } catch {
      // Ignore storage write restrictions
    }
    const next =
      workspaceDefaultEntryMode && workspaceDefaultEntryMode.trim().length > 0
        ? normalizeWorkspaceEntryMode(workspaceDefaultEntryMode)
        : "workbench";
    set({
      hasExplicitUserPreference: false,
      activeView: next,
    });
  },
}));
