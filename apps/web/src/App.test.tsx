import React, { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { setAccessToken, setCachedAuthMode } from "./lib/api";
import { copyTextToHostClipboard } from "./lib/clipboard";
import { useAuthStore } from "./stores/authStore";
import { useDeviceStore } from "./stores/deviceStore";
import { useThemeStore } from "./stores/themeStore";

(
  globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

class FakeEventsWebSocket {
  static instances: FakeEventsWebSocket[] = [];

  readonly url: string;
  binaryType: BinaryType = "blob";
  readyState = 0;
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;

  constructor(url: string) {
    this.url = url;
    FakeEventsWebSocket.instances.push(this);
  }

  send(): void {}

  close(): void {
    this.readyState = 3;
  }

  emitOpen(): void {
    this.readyState = 1;
    this.onopen?.(new Event("open"));
  }

  emitJson(payload: unknown): void {
    this.onmessage?.({ data: JSON.stringify(payload) } as MessageEvent);
  }
}

async function flushAsync(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await new Promise((r) => setTimeout(r, 0));
  });
}

describe("AeroTest React 19 Desktop Studio UI", () => {
  let container: HTMLDivElement;
  let root: Root | null = null;
  const OriginalWebSocket = globalThis.WebSocket;

  beforeEach(() => {
    FakeEventsWebSocket.instances = [];
    globalThis.WebSocket = FakeEventsWebSocket as unknown as typeof WebSocket;

    setAccessToken(null);
    setCachedAuthMode(null);
    useDeviceStore.getState().reset();
    useAuthStore.setState({
      mode: null,
      setupRequired: false,
      authenticated: false,
      user: null,
      initialized: false,
      loading: true,
      error: null,
    });

    container = document.createElement("div");
    document.body.appendChild(container);
  });

  afterEach(async () => {
    if (root) {
      await act(async () => {
        root?.unmount();
      });
      root = null;
    }
    useDeviceStore.getState().reset();
    container.remove();
    globalThis.WebSocket = OriginalWebSocket;
    vi.restoreAllMocks();
  });

  it("auto-enters DeviceHubPage in loopback mode and renders Qin 2 Pro card + live WS updates", async () => {
    const qinDevice = {
      serial: "Qin2Pro1911000823",
      workspaceId: "default",
      agentId: "agent-local",
      alias: "支付回归主力机",
      brand: "Qin",
      model: "Qin 2 Pro",
      androidVersion: "9",
      sdkInt: 28,
      abi: "arm64-v8a",
      width: 576,
      height: 1440,
      battery: 96,
      state: "IDLE" as const,
      lastOnlineAt: Date.now(),
    };

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url.endsWith("/api/v1/auth/mode")) {
        return new Response(
          JSON.stringify({
            mode: "loopback",
            authenticated: true,
            user: {
              id: "local",
              name: "Local Developer",
              role: "admin",
              workspaceId: "default",
            },
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/devices")) {
        return new Response(JSON.stringify({ devices: [qinDevice] }), {
          status: 200,
        });
      }
      return new Response(JSON.stringify({ error: "not found" }), {
        status: 404,
      });
    });

    await act(async () => {
      root = createRoot(container);
      root.render(
        <React.StrictMode>
          <App />
        </React.StrictMode>
      );
    });
    await flushAsync();

    expect(container.textContent).toContain("AeroTest");
    expect(container.textContent).toContain("v0.1.0");
    expect(container.textContent).toContain("本机直连");
    expect(container.textContent).toContain("Qin 2 Pro");
    expect(container.textContent).toContain("Qin2Pro1911000823");
    expect(container.textContent).toContain("支付回归主力机");
    expect(container.textContent).toContain("Android 9");
    expect(container.textContent).toContain("API 28");
    expect(container.textContent).toContain("576×1440");
    expect(container.textContent).toContain("立即远控");

    // Verify /api/v1/events real-time state update to BUSY
    const activeWs =
      FakeEventsWebSocket.instances[FakeEventsWebSocket.instances.length - 1];
    expect(activeWs).toBeDefined();
    expect(activeWs!.url).toContain("/api/v1/events");

    await act(async () => {
      activeWs!.emitOpen();
      activeWs!.emitJson({
        type: "device.updated",
        ts: Date.now(),
        device: {
          ...qinDevice,
          state: "BUSY",
          lease: {
            sessionId: "ses_1",
            leaseId: "lse_1",
            ownerUserId: "usr_alice",
            ownerName: "Alice",
            acquiredAt: Date.now(),
            lastActiveAt: Date.now(),
          },
        },
      });
    });

    expect(container.textContent).toContain("实时同步");
    expect(container.textContent).toContain("使用中 · Alice");
    // Admin user can force-takeover a busy device
    expect(container.textContent).toContain("强制接管");
  });

  it("renders initial admin setup in server setupRequired mode and transitions to DeviceHubPage on completion", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url.endsWith("/api/v1/auth/mode")) {
        return new Response(
          JSON.stringify({
            mode: "password",
            setupRequired: true,
            authenticated: false,
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/auth/setup") && init?.method === "POST") {
        return new Response(
          JSON.stringify({
            token: "jwt_admin_tok",
            user: {
              id: "usr_admin",
              name: "admin",
              role: "admin",
              workspaceId: "default",
            },
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/devices")) {
        return new Response(JSON.stringify({ devices: [] }), { status: 200 });
      }
      if (url.endsWith("/api/v1/auth/ws-ticket")) {
        return new Response(JSON.stringify({ ticket: "tkt_1" }), {
          status: 200,
        });
      }
      return new Response(JSON.stringify({ error: "not found" }), {
        status: 404,
      });
    });

    await act(async () => {
      root = createRoot(container);
      root.render(<App />);
    });
    await flushAsync();

    expect(container.textContent).toContain("初始化 AeroTest 管理员");
    expect(container.textContent).toContain("确认登录密码");
    expect(container.textContent).not.toContain("暂未发现已接入的 Android 真机");

    // Complete setup via store action & verify immediate transition to DeviceHubPage empty state
    await act(async () => {
      const ok = await useAuthStore
        .getState()
        .setupAdmin("admin", "AeroAdmin123!");
      expect(ok).toBe(true);
    });
    await flushAsync();

    expect(container.textContent).toContain("暂未发现已接入的 Android 真机");
    expect(container.textContent).toContain("adb devices");
  });

  it("supports theme persistence and non-HTTPS LAN clipboard execCommand fallback", async () => {
    useThemeStore.getState().setTheme("dark");
    expect(document.documentElement.classList.contains("dark")).toBe(true);
    expect(window.localStorage.getItem("aerotest_theme_v3")).toBe("dark");

    useThemeStore.getState().toggleTheme();
    expect(document.documentElement.classList.contains("dark")).toBe(false);
    expect(window.localStorage.getItem("aerotest_theme_v3")).toBe("light");

    // Simulate non-HTTPS LAN http://192.168.1.50:8080 where window.isSecureContext is false
    Object.defineProperty(window, "isSecureContext", {
      value: false,
      configurable: true,
    });
    const execCmdSpy = vi.fn(() => true);
    Object.defineProperty(document, "execCommand", {
      value: execCmdSpy,
      configurable: true,
    });

    const copied = await copyTextToHostClipboard("OTP-889900");
    expect(copied).toBe(true);
    expect(execCmdSpy).toHaveBeenCalledWith("copy");
  });
});
