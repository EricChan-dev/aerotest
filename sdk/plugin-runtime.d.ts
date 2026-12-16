/**
 * AeroTest Open Ecosystem — 3rd-Pane Sandboxed UI Plugin Runtime SDK
 * License: MIT
 *
 * Drop this declaration file into your plugin project (or reference it when prompting an AI coding agent)
 * to build type-safe 3rd-pane companion panels for AeroTest Studio in under 10 minutes.
 */

export type AeroTestThemeMode = "light" | "dark";

export type AeroTestDevicePlatform = "android" | "ios" | "harmonyos";

export type AeroTestDeviceState = "IDLE" | "BUSY" | "OFFLINE" | "DEGRADED";

/**
 * Fine-grained capability permissions declared in `plugin.json`.
 * Host enforces least-privilege access on every `postMessage` RPC call.
 */
export type AeroTestPluginPermission =
  | "device:read"
  | "ui-tree:read"
  | "screenshot:read"
  | "device:act"
  | "network:read"
  | "clipboard:write"
  | "storage:plugin";

export interface AeroTestPluginSlotConfig {
  /** Target mounting slot inside AeroTest Precision Studio. */
  readonly position: "third-pane";
  /** Short tab label displayed in the 3rd-pane switcher (keep <= 14 chars, no decorative emojis). */
  readonly title: string;
  /** Relative HTML entry file inside the plugin directory (e.g. `"index.html"`). */
  readonly entry: string;
  /** Optional preferred initial width ratio when the 3-pane workspace opens. */
  readonly defaultFlex?: number;
}

export interface AeroTestUIPluginManifest {
  readonly id: string;
  readonly name: string;
  readonly version: string;
  readonly author?: string;
  readonly description?: string;
  readonly kind: "ui-panel" | "preset-skill" | "hybrid";
  readonly enabled: boolean;
  readonly exposeToMcp?: boolean;
  readonly permissions: readonly AeroTestPluginPermission[];
  readonly ui?: AeroTestPluginSlotConfig;
}

export interface AeroTestBoundsRect {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

export interface AeroTestLocatorCandidate {
  readonly strategy: "resourceId" | "accessibilityId" | "text" | "xpath";
  readonly value: string;
  /** Exact match count in the active UI snapshot (`1` means uniquely addressable). */
  readonly matchCount: number;
}

export interface AeroTestUINode {
  /** Short deterministic handle for AI/CLI actions (e.g. `"#E1"`, `"#E14"`). */
  readonly refId: string;
  readonly className: string;
  readonly packageName?: string;
  readonly resourceId?: string;
  readonly accessibilityId?: string;
  readonly text?: string;
  readonly contentDesc?: string;
  readonly clickable: boolean;
  readonly editable: boolean;
  readonly enabled: boolean;
  readonly visible: boolean;
  readonly bounds: AeroTestBoundsRect;
  readonly locatorCandidates?: readonly AeroTestLocatorCandidate[];
  readonly children?: readonly AeroTestUINode[];
}

export interface AeroTestUISnapshot {
  /** Cryptographic hierarchy fingerprint guarding against mid-step popup mis-clicks. */
  readonly snapshotId: string;
  readonly serial: string;
  readonly platform: AeroTestDevicePlatform;
  readonly capturedAt: number;
  readonly screenWidth: number;
  readonly screenHeight: number;
  readonly activePackage?: string;
  readonly activeActivity?: string;
  readonly root: AeroTestUINode;
}

export interface AeroTestDeviceContext {
  readonly serial: string;
  readonly alias?: string;
  readonly platform: AeroTestDevicePlatform;
  readonly brand: string;
  readonly model: string;
  readonly osVersion: string;
  readonly width: number;
  readonly height: number;
  readonly state: AeroTestDeviceState;
  readonly readonly: boolean;
}

export interface AeroTestHostInitPayload {
  readonly hostVersion: string;
  readonly pluginId: string;
  readonly workspaceId: string;
  readonly theme: AeroTestThemeMode;
  readonly grantedPermissions: readonly AeroTestPluginPermission[];
  readonly activeDevice: AeroTestDeviceContext | null;
}

export type AeroTestDeviceActionRequest =
  | {
      readonly type: "tap";
      /** Prefer `refId` (e.g. `"#E3"`) + `snapshotId` over raw coordinates. */
      readonly refId?: string;
      readonly snapshotId?: string;
      readonly x?: number;
      readonly y?: number;
    }
  | {
      readonly type: "inputText";
      readonly refId?: string;
      readonly snapshotId?: string;
      readonly text: string;
      readonly clearFirst?: boolean;
    }
  | {
      readonly type: "keyEvent";
      readonly key: "HOME" | "BACK" | "ENTER" | "APP_SWITCH";
    };

export interface AeroTestDeviceActionResult {
  readonly ok: boolean;
  readonly staleSnapshot?: boolean;
  readonly latestSnapshotId?: string;
  readonly message?: string;
}

export interface AeroTestNetworkRecordSummary {
  readonly id: string;
  readonly method: string;
  readonly url: string;
  readonly status: number;
  readonly durationMs: number;
  readonly timestamp: number;
}

export type AeroTestPluginRPCMethodMap = {
  "device.getActive": {
    params: Record<string, never>;
    result: AeroTestDeviceContext | null;
  };
  "uiTree.capture": {
    params: { includeInvisible?: boolean };
    result: AeroTestUISnapshot;
  };
  "screenshot.capture": {
    params: { format?: "png" | "jpeg"; maxWidth?: number };
    result: { dataUrl: string; width: number; height: number; capturedAt: number };
  };
  "device.act": {
    params: AeroTestDeviceActionRequest;
    result: AeroTestDeviceActionResult;
  };
  "network.listRecent": {
    params: { limit?: number };
    result: readonly AeroTestNetworkRecordSummary[];
  };
  "clipboard.writeText": {
    params: { text: string };
    result: { copied: boolean };
  };
  "storage.get": {
    params: { key: string };
    result: unknown;
  };
  "storage.set": {
    params: { key: string; value: unknown };
    result: { saved: boolean };
  };
};

export type AeroTestPluginRPCMethod = keyof AeroTestPluginRPCMethodMap;

/** Messages dispatched from AeroTest Studio Host -> Sandboxed Plugin `iframe`. */
export type AeroTestHostToPluginMessage =
  | {
      readonly channel: "aerotest-plugin-v1";
      readonly type: "aerotest:plugin:init";
      readonly payload: AeroTestHostInitPayload;
    }
  | {
      readonly channel: "aerotest-plugin-v1";
      readonly type: "aerotest:plugin:theme-changed";
      readonly payload: { readonly theme: AeroTestThemeMode };
    }
  | {
      readonly channel: "aerotest-plugin-v1";
      readonly type: "aerotest:plugin:device-changed";
      readonly payload: { readonly device: AeroTestDeviceContext | null };
    }
  | {
      readonly channel: "aerotest-plugin-v1";
      readonly type: "aerotest:plugin:ui-node-selected";
      readonly payload: {
        readonly snapshotId: string;
        readonly node: AeroTestUINode | null;
      };
    }
  | {
      readonly channel: "aerotest-plugin-v1";
      readonly type: "aerotest:plugin:rpc-response";
      readonly requestId: string;
      readonly ok: boolean;
      readonly result?: unknown;
      readonly error?: { readonly code: string; readonly message: string };
    };

/** Messages dispatched from Sandboxed Plugin `iframe` -> AeroTest Studio Host. */
export type AeroTestPluginToHostMessage =
  | {
      readonly channel: "aerotest-plugin-v1";
      readonly type: "aerotest:plugin:ready";
      readonly payload: { readonly pluginId: string; readonly sdkVersion: "1.0" };
    }
  | {
      readonly channel: "aerotest-plugin-v1";
      readonly type: "aerotest:plugin:rpc-request";
      readonly requestId: string;
      readonly method: AeroTestPluginRPCMethod;
      readonly params: unknown;
    }
  | {
      readonly channel: "aerotest-plugin-v1";
      readonly type: "aerotest:plugin:highlight-bounds";
      readonly payload: { readonly bounds: AeroTestBoundsRect | null };
    };

/**
 * Convenience client SDK interface injected or instantiated inside 3rd-pane plugins.
 */
export interface AeroTestPluginSDK {
  ready(): Promise<AeroTestHostInitPayload>;
  call<M extends AeroTestPluginRPCMethod>(
    method: M,
    params: AeroTestPluginRPCMethodMap[M]["params"]
  ): Promise<AeroTestPluginRPCMethodMap[M]["result"]>;
  getActiveDevice(): Promise<AeroTestDeviceContext | null>;
  captureUITree(options?: { includeInvisible?: boolean }): Promise<AeroTestUISnapshot>;
  performAction(action: AeroTestDeviceActionRequest): Promise<AeroTestDeviceActionResult>;
  highlightBounds(bounds: AeroTestBoundsRect | null): void;
  copyText(text: string): Promise<boolean>;
  getStorage<T = unknown>(key: string): Promise<T | null>;
  setStorage(key: string, value: unknown): Promise<void>;
  onThemeChanged(handler: (theme: AeroTestThemeMode) => void): () => void;
  onDeviceChanged(
    handler: (device: AeroTestDeviceContext | null) => void
  ): () => void;
  onNodeSelected(
    handler: (payload: { snapshotId: string; node: AeroTestUINode | null }) => void
  ): () => void;
}

declare global {
  interface Window {
    AeroTestPlugin?: AeroTestPluginSDK;
  }
}
