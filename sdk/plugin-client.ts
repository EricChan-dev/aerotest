/**
 * AeroTest Open Ecosystem — Zero-Dependency TypeScript Client for 3rd-Pane Plugins
 * License: MIT
 *
 * Implements the `AeroTestPluginSDK` protocol over `window.parent.postMessage`
 * using the `aerotest-plugin-v1` channel.
 */

import type {
  AeroTestBoundsRect,
  AeroTestDeviceActionRequest,
  AeroTestDeviceActionResult,
  AeroTestDeviceContext,
  AeroTestHostInitPayload,
  AeroTestHostToPluginMessage,
  AeroTestPluginRPCMethod,
  AeroTestPluginRPCMethodMap,
  AeroTestPluginSDK,
  AeroTestPluginToHostMessage,
  AeroTestThemeMode,
  AeroTestUINode,
  AeroTestUISnapshot,
} from "./plugin-runtime";

const CHANNEL = "aerotest-plugin-v1" as const;

export interface CreatePluginClientOptions {
  /** Target parent origin for `postMessage`. Defaults to `"*"` for sandboxed `srcDoc` iframes. */
  readonly targetOrigin?: string;
  /** Default RPC timeout in milliseconds. Defaults to `15000`. */
  readonly rpcTimeoutMs?: number;
  /** Optional custom window reference (useful in unit tests). */
  readonly windowRef?: Window;
}

interface PendingRPC {
  readonly resolve: (value: unknown) => void;
  readonly reject: (reason: Error) => void;
  readonly timer: ReturnType<typeof setTimeout>;
}

/**
 * Creates a type-safe AeroTest 3rd-pane plugin SDK client.
 */
export function createAeroTestPluginClient(
  pluginId: string,
  options: CreatePluginClientOptions = {}
): AeroTestPluginSDK & { dispose(): void } {
  const targetOrigin = options.targetOrigin ?? "*";
  const rpcTimeoutMs = options.rpcTimeoutMs ?? 15_000;
  const win = options.windowRef ?? window;

  let seq = 0;
  let disposed = false;
  let initPayload: AeroTestHostInitPayload | null = null;
  let initResolve: ((payload: AeroTestHostInitPayload) => void) | null = null;
  let initPromise: Promise<AeroTestHostInitPayload> | null = null;

  const pending = new Map<string, PendingRPC>();
  const themeHandlers = new Set<(theme: AeroTestThemeMode) => void>();
  const deviceHandlers = new Set<(device: AeroTestDeviceContext | null) => void>();
  const nodeHandlers = new Set<
    (payload: { snapshotId: string; node: AeroTestUINode | null }) => void
  >();

  function postToHost(message: AeroTestPluginToHostMessage): void {
    if (disposed) {
      return;
    }
    win.parent?.postMessage(message, targetOrigin);
  }

  function handleMessage(event: MessageEvent<unknown>): void {
    if (disposed) {
      return;
    }
    const data = event.data as Partial<AeroTestHostToPluginMessage> | null;
    if (!data || data.channel !== CHANNEL || typeof data.type !== "string") {
      return;
    }

    switch (data.type) {
      case "aerotest:plugin:init": {
        if (data.payload) {
          initPayload = data.payload;
          if (initResolve) {
            const resolve = initResolve;
            initResolve = null;
            resolve(data.payload);
          }
        }
        break;
      }
      case "aerotest:plugin:theme-changed": {
        if (data.payload) {
          for (const handler of themeHandlers) {
            handler(data.payload.theme);
          }
        }
        break;
      }
      case "aerotest:plugin:device-changed": {
        if (data.payload) {
          for (const handler of deviceHandlers) {
            handler(data.payload.device);
          }
        }
        break;
      }
      case "aerotest:plugin:ui-node-selected": {
        if (data.payload) {
          for (const handler of nodeHandlers) {
            handler(data.payload);
          }
        }
        break;
      }
      case "aerotest:plugin:rpc-response": {
        const requestId = data.requestId;
        if (!requestId) {
          return;
        }
        const entry = pending.get(requestId);
        if (!entry) {
          return;
        }
        pending.delete(requestId);
        clearTimeout(entry.timer);
        if (data.ok) {
          entry.resolve(data.result);
        } else {
          const code = data.error?.code ?? "RPC_ERROR";
          const msg = data.error?.message ?? "AeroTest host rejected RPC call";
          entry.reject(new Error(`[${code}] ${msg}`));
        }
        break;
      }
    }
  }

  win.addEventListener("message", handleMessage);

  function ready(): Promise<AeroTestHostInitPayload> {
    if (initPayload) {
      return Promise.resolve(initPayload);
    }
    if (!initPromise) {
      initPromise = new Promise<AeroTestHostInitPayload>((resolve) => {
        initResolve = resolve;
      });
      postToHost({
        channel: CHANNEL,
        type: "aerotest:plugin:ready",
        payload: { pluginId, sdkVersion: "1.0" },
      });
    }
    return initPromise;
  }

  function call<M extends AeroTestPluginRPCMethod>(
    method: M,
    params: AeroTestPluginRPCMethodMap[M]["params"]
  ): Promise<AeroTestPluginRPCMethodMap[M]["result"]> {
    if (disposed) {
      return Promise.reject(new Error("AeroTest plugin client has been disposed"));
    }
    const requestId = `${pluginId}:${Date.now()}:${++seq}`;
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        pending.delete(requestId);
        reject(new Error(`RPC timeout after ${rpcTimeoutMs}ms for method "${method}"`));
      }, rpcTimeoutMs);

      pending.set(requestId, {
        resolve: resolve as (value: unknown) => void,
        reject,
        timer,
      });

      postToHost({
        channel: CHANNEL,
        type: "aerotest:plugin:rpc-request",
        requestId,
        method,
        params,
      });
    });
  }

  function getActiveDevice(): Promise<AeroTestDeviceContext | null> {
    return call("device.getActive", {});
  }

  function captureUITree(optionsArg?: {
    includeInvisible?: boolean;
  }): Promise<AeroTestUISnapshot> {
    return call("uiTree.capture", optionsArg ?? {});
  }

  function performAction(
    action: AeroTestDeviceActionRequest
  ): Promise<AeroTestDeviceActionResult> {
    return call("device.act", action);
  }

  function highlightBounds(bounds: AeroTestBoundsRect | null): void {
    postToHost({
      channel: CHANNEL,
      type: "aerotest:plugin:highlight-bounds",
      payload: { bounds },
    });
  }

  async function copyText(text: string): Promise<boolean> {
    const res = await call("clipboard.writeText", { text });
    return Boolean(res?.copied);
  }

  async function getStorage<T = unknown>(key: string): Promise<T | null> {
    const value = await call("storage.get", { key });
    return (value === undefined ? null : value) as T | null;
  }

  async function setStorage(key: string, value: unknown): Promise<void> {
    await call("storage.set", { key, value });
  }

  function onThemeChanged(handler: (theme: AeroTestThemeMode) => void): () => void {
    themeHandlers.add(handler);
    return () => themeHandlers.delete(handler);
  }

  function onDeviceChanged(
    handler: (device: AeroTestDeviceContext | null) => void
  ): () => void {
    deviceHandlers.add(handler);
    return () => deviceHandlers.delete(handler);
  }

  function onNodeSelected(
    handler: (payload: { snapshotId: string; node: AeroTestUINode | null }) => void
  ): () => void {
    nodeHandlers.add(handler);
    return () => nodeHandlers.delete(handler);
  }

  function dispose(): void {
    if (disposed) {
      return;
    }
    disposed = true;
    win.removeEventListener("message", handleMessage);
    for (const [, entry] of pending) {
      clearTimeout(entry.timer);
      entry.reject(new Error("AeroTest plugin client disposed"));
    }
    pending.clear();
    themeHandlers.clear();
    deviceHandlers.clear();
    nodeHandlers.clear();
  }

  return {
    ready,
    call,
    getActiveDevice,
    captureUITree,
    performAction,
    highlightBounds,
    copyText,
    getStorage,
    setStorage,
    onThemeChanged,
    onDeviceChanged,
    onNodeSelected,
    dispose,
  };
}
