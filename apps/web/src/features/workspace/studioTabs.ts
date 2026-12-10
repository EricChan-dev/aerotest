import type { DeviceSnapshot, ScreenMeta } from "@aerotest/protocol";
import type { ReactNode } from "react";
import type { RemoteSessionController } from "../remote/sessionController";

export type StudioTabId =
  | "control"
  | "apps"
  | "inspector"
  | "logcat"
  | (string & {});

export interface StudioTabContext {
  device: DeviceSnapshot;
  sessionId: string;
  screenMeta: ScreenMeta | null;
  controller: RemoteSessionController | null;
}

export interface StudioTabDescriptor {
  id: StudioTabId;
  label: string;
  badge?: string;
  disabled?: boolean;
  render?: (ctx: StudioTabContext) => ReactNode;
}

/**
 * Default extensible workspace tabs for Remote Studio.
 * M2 (Apps / UI Inspector / Logcat & Shell) and Phase 2/3 automation plugins
 * can register custom `render` implementations directly into this registry.
 */
export const DEFAULT_STUDIO_EXTENSION_SLOTS: StudioTabDescriptor[] = [
  { id: "control", label: "远控面板" },
  { id: "apps", label: "应用管理", badge: "M2", disabled: true },
  { id: "inspector", label: "UI 检视", badge: "M2", disabled: true },
  { id: "logcat", label: "Logcat", badge: "M2", disabled: true },
];
