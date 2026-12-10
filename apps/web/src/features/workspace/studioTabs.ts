import type { DeviceSnapshot, ScreenMeta } from "@aerotest/protocol";
import type { ReactNode } from "react";
import type { RemoteSessionController } from "../remote/sessionController";

export type StudioTabId =
  | "control"
  | "apps"
  | "inspector"
  | "webview"
  | "recorder"
  | "sync"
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
 * Default extensible workspace tabs for Remote Studio right-hand panel.
 * Live Logcat & ADB Shell live in the dedicated BottomDebugDock below the phone stage.
 * Phase 2/3 automation plugins can register additional custom `render` tabs into this registry.
 */
export const DEFAULT_STUDIO_EXTENSION_SLOTS: StudioTabDescriptor[] = [
  { id: "control", label: "远控面板" },
  { id: "apps", label: "应用管理" },
  { id: "inspector", label: "UI 检视" },
  { id: "webview", label: "WebView" },
  { id: "recorder", label: "录制器" },
  { id: "sync", label: "1控N同步" },
];
