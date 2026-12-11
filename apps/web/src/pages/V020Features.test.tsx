import {
  decodeFrame,
  DEFAULT_PROJECT_ID,
  DeviceCommandType,
  encodeJpegFrame,
  FrameType,
} from "@aerotest/protocol";
import React, { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppsPanel } from "../components/AppsPanel";
import { BottomDebugDock } from "../components/BottomDebugDock";
import {
  setAccessToken,
  setActiveWorkspaceId,
  setCachedAuthMode,
  WORKSPACE_HEADER_NAME,
} from "../lib/api";
import { safeCopyText } from "../lib/clipboard";
import { useDeviceStore } from "../stores/deviceStore";
import { useWorkspaceStore } from "../stores/workspaceStore";
import { AutomationPage } from "./AutomationPage";
import { DeviceHubPage } from "./DeviceHubPage";
import { RemoteStudioPage } from "./RemoteStudioPage";

(
  globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

class FakeV020WebSocket {
  static instances: FakeV020WebSocket[] = [];

  readonly url: string;
  binaryType: BinaryType = "blob";
  readyState = 0;
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;
  readonly sentFrames: Uint8Array[] = [];
  readonly sentStrings: string[] = [];

  constructor(url: string) {
    this.url = url;
    FakeV020WebSocket.instances.push(this);
  }

  send(data: unknown): void {
    if (typeof data === "string") {
      this.sentStrings.push(data);
    } else if (ArrayBuffer.isView(data)) {
      this.sentFrames.push(
        new Uint8Array(data.buffer, data.byteOffset, data.byteLength).slice()
      );
    } else if (data instanceof ArrayBuffer) {
      this.sentFrames.push(new Uint8Array(data).slice());
    }
  }

  close(): void {
    this.readyState = 3;
  }

  emitOpen(): void {
    this.readyState = 1;
    this.onopen?.(new Event("open"));
  }
}

async function flushUi(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await new Promise((r) => setTimeout(r, 15));
  });
}

function setNativeValue(
  el: HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement,
  value: string
): void {
  const proto =
    el instanceof HTMLTextAreaElement
      ? HTMLTextAreaElement.prototype
      : el instanceof HTMLSelectElement
        ? HTMLSelectElement.prototype
        : HTMLInputElement.prototype;
  const setter = Object.getOwnPropertyDescriptor(proto, "value")?.set;
  setter?.call(el, value);
  el.dispatchEvent(new Event("input", { bubbles: true }));
  el.dispatchEvent(new Event("change", { bubbles: true }));
}

describe("AeroTest v0.2.0 Web Studio Full Capabilities", () => {
  let container: HTMLDivElement;
  let root: Root | null = null;
  const OriginalWebSocket = globalThis.WebSocket;
  const OriginalXHR = globalThis.XMLHttpRequest;

  const mate70HarmonyNext = {
    serial: "HM_NEXT_MATE70_001",
    workspaceId: "default",
    agentId: "local-agent",
    alias: "纯血鸿蒙主力机",
    platform: "harmonyos" as const,
    connectionType: "usb" as const,
    brand: "HUAWEI",
    model: "Mate 70 Pro",
    androidVersion: "",
    osVersion: "HarmonyOS NEXT 5.0.0",
    sdkInt: 12,
    abi: "arm64-v8a",
    width: 1260,
    height: 2720,
    battery: 96,
    state: "IDLE" as const,
    lastOnlineAt: Date.now(),
  };

  const mate60HarmonyDual = {
    serial: "HM_DUAL_MATE60_002",
    workspaceId: "default",
    agentId: "local-agent",
    alias: "鸿蒙4.2兼容机",
    platform: "android" as const,
    connectionType: "usb" as const,
    brand: "HUAWEI",
    model: "Mate 60",
    androidVersion: "12",
    osVersion: "HarmonyOS 4.2.0",
    sdkInt: 31,
    abi: "arm64-v8a",
    width: 1216,
    height: 2688,
    battery: 85,
    touchFallback: true,
    state: "IDLE" as const,
    lastOnlineAt: Date.now(),
  };

  const pixelAndroid = {
    serial: "PIXEL_8_ANDROID_003",
    workspaceId: "default",
    agentId: "local-agent",
    alias: "原生安卓基准机",
    platform: "android" as const,
    connectionType: "usb" as const,
    brand: "Google",
    model: "Pixel 8",
    androidVersion: "14",
    osVersion: "Android 14",
    sdkInt: 34,
    abi: "arm64-v8a",
    width: 1080,
    height: 2400,
    battery: 90,
    state: "IDLE" as const,
    lastOnlineAt: Date.now(),
  };

  const iphoneIOS = {
    serial: "IPHONE_15_IOS_004",
    workspaceId: "default",
    agentId: "local-agent",
    alias: "iOS 回归机",
    platform: "ios" as const,
    connectionType: "usb" as const,
    brand: "Apple",
    model: "iPhone 15",
    androidVersion: "17.5",
    osVersion: "iOS 17.5",
    sdkInt: 17,
    abi: "arm64",
    width: 1179,
    height: 2556,
    battery: 82,
    state: "IDLE" as const,
    lastOnlineAt: Date.now(),
  };

  const adminUser = {
    id: "u_admin",
    name: "QA Lead",
    role: "super_admin",
    workspaceId: "default",
  };

  beforeEach(() => {
    FakeV020WebSocket.instances = [];
    globalThis.WebSocket = FakeV020WebSocket as unknown as typeof WebSocket;

    setAccessToken(null);
    setCachedAuthMode("loopback");
    setActiveWorkspaceId("default", false);
    window.localStorage?.removeItem("aerotest.studioRightPanelWidth");
    useDeviceStore.getState().reset();
    useWorkspaceStore.getState().reset();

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
    window.localStorage?.removeItem("aerotest.studioRightPanelWidth");
    useDeviceStore.getState().reset();
    useWorkspaceStore.getState().reset();
    container.remove();
    globalThis.WebSocket = OriginalWebSocket;
    globalThis.XMLHttpRequest = OriginalXHR;
    vi.restoreAllMocks();
  });

  it("safeCopyText falls back to offscreen textarea + execCommand('copy') when Secure Context Clipboard API throws", async () => {
    Object.defineProperty(navigator, "clipboard", {
      value: {
        writeText: vi.fn(async () => {
          throw new DOMException("Insecure HTTP LAN context", "NotAllowedError");
        }),
      },
      configurable: true,
    });
    const execCmdSpy = vi.fn(() => true);
    Object.defineProperty(document, "execCommand", {
      value: execCmdSpy,
      configurable: true,
      writable: true,
    });

    const ok = await safeCopyText("http://192.168.1.20:18080");
    expect(ok).toBe(true);
    expect(execCmdSpy).toHaveBeenCalledWith("copy");
  });

  it("renders HarmonyOS NEXT & HarmonyOS badges, filters tri-platform DeviceHubPage, and adapts AppsPanel (.hap) & BottomDebugDock (Hilog / HDC Shell)", async () => {
    useDeviceStore.setState({
      devices: {
        [mate70HarmonyNext.serial]: mate70HarmonyNext,
        [mate60HarmonyDual.serial]: mate60HarmonyDual,
        [pixelAndroid.serial]: pixelAndroid,
        [iphoneIOS.serial]: iphoneIOS,
      },
    });

    root = createRoot(container);
    await act(async () => {
      root?.render(
        <DeviceHubPage
          currentUser={adminUser}
          connectingSerial={null}
          connectError={null}
          onDismissError={() => {}}
          onStartRemote={() => {}}
        />
      );
    });
    await flushUi();

    expect(
      container.querySelector(
        `[data-testid="platform-badge-${mate70HarmonyNext.serial}"]`
      )?.textContent
    ).toContain("HarmonyOS NEXT");
    expect(
      container.querySelector(
        `[data-testid="platform-badge-${mate60HarmonyDual.serial}"]`
      )?.textContent
    ).toContain("HarmonyOS");
    expect(container.textContent).toContain("HarmonyOS NEXT 5.0.0");
    expect(container.textContent).toContain("HarmonyOS 4.2.0");

    // Click HarmonyOS filter tab -> displays Mate 70 Pro & Mate 60, hides Pixel 8 & iPhone 15
    const harmonyFilterBtn = container.querySelector(
      '[data-testid="platform-filter-harmonyos"]'
    ) as HTMLButtonElement;
    expect(harmonyFilterBtn).not.toBeNull();
    expect(harmonyFilterBtn.textContent).toContain("2");

    await act(async () => {
      harmonyFilterBtn.click();
    });
    expect(container.textContent).toContain("Mate 70 Pro");
    expect(container.textContent).toContain("Mate 60");
    expect(container.textContent).not.toContain("Pixel 8");
    expect(container.textContent).not.toContain("iPhone 15");

    // Verify AppsPanel in harmonyos mode (.hap/.hsp) + BottomDebugDock (Hilog & HDC Shell)
    const xhrUrls: string[] = [];
    class FakeHapXHR {
      withCredentials = false;
      status = 200;
      statusText = "OK";
      responseText = '{"ok":true,"fileName":"entry-default.hap"}';
      upload: { onprogress: ((ev: ProgressEvent) => void) | null } = {
        onprogress: null,
      };
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      onabort: (() => void) | null = null;
      open(method: string, url: string): void {
        xhrUrls.push(`${method} ${url}`);
      }
      setRequestHeader(): void {}
      send(): void {
        this.upload.onprogress?.({
          lengthComputable: true,
          loaded: 100,
          total: 100,
        } as ProgressEvent);
        this.onload?.();
      }
    }
    globalThis.XMLHttpRequest = FakeHapXHR as unknown as typeof XMLHttpRequest;
    vi.spyOn(globalThis, "fetch").mockImplementation(
      async () => new Response(JSON.stringify({ apps: [] }), { status: 200 })
    );

    await act(async () => {
      root?.render(
        <div>
          <AppsPanel serial={mate70HarmonyNext.serial} platform="harmonyos" />
          <BottomDebugDock
            serial={mate70HarmonyNext.serial}
            platform="harmonyos"
          />
        </div>
      );
    });
    await flushUi();

    expect(container.textContent).toContain(
      "拖拽或选择 .hap / .hsp 鸿蒙应用包安装"
    );
    expect(container.textContent).toContain("Hilog 实时日志");
    expect(container.textContent).toContain("HDC Shell 终端");

    const fileInput = container.querySelector(
      'input[type="file"]'
    ) as HTMLInputElement;
    expect(fileInput.accept).toBe(".hap,.hsp");

    const hapFile = new File(["hap-binary"], "entry-default.hap");
    await act(async () => {
      Object.defineProperty(fileInput, "files", {
        value: [hapFile],
        configurable: true,
      });
      fileInput.dispatchEvent(new Event("change", { bubbles: true }));
    });
    await flushUi();

    expect(xhrUrls).toContain(
      `POST /api/v1/devices/${mate70HarmonyNext.serial}/apps/install`
    );
    expect(container.textContent).toContain("安装成功：entry-default.hap");

    // Expand HDC Shell tab and verify HarmonyOS quick chips
    const hdcShellTab = Array.from(container.querySelectorAll("button")).find(
      (b) => b.textContent?.includes("HDC Shell 终端")
    )!;
    await act(async () => {
      hdcShellTab.click();
    });
    await flushUi();

    expect(container.textContent).toContain("bm dump -a");
    expect(container.textContent).toContain("aa dump -a");
    expect(container.textContent).toContain("param get const.ohos.fullname");
    expect(container.textContent).toContain("hidumper -s 3302");
  });

  it("supports RemoteStudioPage drag-and-drop file push, audio toggle, Ctrl+R rotate, volume +/-, screenshot download, sidebar collapse, and touchFallback banner", async () => {
    vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => {});
    vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(() => {});
    vi.spyOn(globalThis, "fetch").mockImplementation(
      async () => new Response(JSON.stringify({ ok: true }), { status: 200 })
    );

    const xhrCalls: string[] = [];
    class FakeFilePushXHR {
      withCredentials = false;
      status = 200;
      statusText = "OK";
      responseText =
        '{"ok":true,"fileName":"test-data.json","remotePath":"/sdcard/Download/test-data.json","sizeBytes":128}';
      upload: { onprogress: ((ev: ProgressEvent) => void) | null } = {
        onprogress: null,
      };
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      onabort: (() => void) | null = null;
      open(method: string, url: string): void {
        xhrCalls.push(`${method} ${url}`);
        if (url.endsWith("/apps/install")) {
          this.responseText = '{"ok":true,"fileName":"demo.apk"}';
        }
      }
      setRequestHeader(): void {}
      send(): void {
        this.upload.onprogress?.({
          lengthComputable: true,
          loaded: 80,
          total: 100,
        } as ProgressEvent);
        this.onload?.();
      }
    }
    globalThis.XMLHttpRequest =
      FakeFilePushXHR as unknown as typeof XMLHttpRequest;

    // Stub canvas.toBlob so decoder.capturePngBlob() produces a non-null PNG Blob
    vi.spyOn(HTMLCanvasElement.prototype, "toBlob").mockImplementation((cb) => {
      cb(new Blob(["png-data"], { type: "image/png" }));
    });
    let downloadedFileName = "";
    Object.defineProperty(URL, "createObjectURL", {
      value: vi.fn(() => "blob:v020-shot"),
      configurable: true,
      writable: true,
    });
    Object.defineProperty(URL, "revokeObjectURL", {
      value: vi.fn(),
      configurable: true,
      writable: true,
    });
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(
      function (this: HTMLAnchorElement) {
        downloadedFileName = this.download;
      }
    );

    const sessionResp = {
      sessionId: "ses_v020_studio",
      leaseId: "lease_v020",
      device: { ...mate60HarmonyDual, state: "BUSY" as const },
      quality: { maxSize: 720, bitRate: 3_000_000, maxFps: 60 },
      qualityPreset: "hd" as const,
    };

    root = createRoot(container);
    await act(async () => {
      root?.render(
        <RemoteStudioPage
          activeSession={sessionResp}
          currentUser={adminUser}
          onExit={() => {}}
        />
      );
    });
    await flushUi();

    const streamWs = FakeV020WebSocket.instances[0]!;
    await act(async () => {
      streamWs.emitOpen();
      const jpegFrame = encodeJpegFrame(
        1000,
        new Uint8Array([0xff, 0xd8, 0x01, 0xff, 0xd9])
      );
      const ab = jpegFrame.buffer.slice(
        jpegFrame.byteOffset,
        jpegFrame.byteOffset + jpegFrame.byteLength
      );
      streamWs.onmessage?.({ data: ab } as MessageEvent);
    });
    await flushUi();

    // 1. Verify touchFallback amber compatibility banner is shown and dismissible
    const fallbackBanner = container.querySelector(
      '[data-testid="touch-fallback-banner"]'
    );
    expect(fallbackBanner?.textContent).toContain(
      "已自动启用 ADB Shell 触控兼容通道"
    );
    const closeBannerBtn = container.querySelector(
      'button[aria-label="关闭触控兼容提示"]'
    ) as HTMLButtonElement;
    await act(async () => {
      closeBannerBtn.click();
    });
    expect(
      container.querySelector('[data-testid="touch-fallback-banner"]')
    ).toBeNull();

    // 2. Drag-and-drop arbitrary file onto phone stage -> shows overlay, calls POST /files, shows remotePath
    const stageEl = container.querySelector(
      '[data-testid="remote-phone-stage"]'
    ) as HTMLDivElement;
    await act(async () => {
      stageEl.dispatchEvent(
        new Event("dragenter", { bubbles: true, cancelable: true })
      );
    });
    expect(
      container.querySelector('[data-testid="stage-file-drop-overlay"]')
        ?.textContent
    ).toContain("释放文件以安装应用 (.apk/.hap/.ipa) 或直传真机下载目录");

    const dropEv = new Event("drop", {
      bubbles: true,
      cancelable: true,
    }) as Event & { dataTransfer: { files: File[] } };
    dropEv.dataTransfer = {
      files: [new File(["{}"], "test-data.json", { type: "application/json" })],
    };
    await act(async () => {
      stageEl.dispatchEvent(dropEv);
    });
    await flushUi();

    expect(xhrCalls).toContain(
      `POST /api/v1/devices/${mate60HarmonyDual.serial}/files`
    );
    expect(
      container.querySelector('[data-testid="studio-file-transfer-banner"]')
        ?.textContent
    ).toContain("/sdcard/Download/test-data.json");

    // 3. Toolbar Audio toggle, Volume +/-, Rotate button & Ctrl+R shortcut, Screenshot & Sidebar toggle
    const audioBtn = container.querySelector(
      '[data-testid="hud-audio-toggle-btn"]'
    ) as HTMLButtonElement;
    expect(audioBtn.textContent).toContain("声音");
    await act(async () => {
      audioBtn.click();
    });
    expect(audioBtn.textContent).toContain("静音");

    const beforeCmdCount = streamWs.sentFrames.length;
    (
      container.querySelector(
        '[data-testid="hud-volume-up-btn"]'
      ) as HTMLButtonElement
    ).click();
    (
      container.querySelector(
        '[data-testid="hud-volume-down-btn"]'
      ) as HTMLButtonElement
    ).click();
    (
      container.querySelector(
        '[data-testid="hud-rotate-btn"]'
      ) as HTMLButtonElement
    ).click();

    // Global Ctrl+R shortcut outside inputs triggers Rotate
    window.dispatchEvent(
      new KeyboardEvent("keydown", {
        key: "r",
        ctrlKey: true,
        bubbles: true,
        cancelable: true,
      })
    );

    const emittedCmds = streamWs.sentFrames
      .slice(beforeCmdCount)
      .map((f) => decodeFrame(f).header);
    expect(emittedCmds.map((h) => [h.type, h.flags])).toEqual([
      [FrameType.DeviceCommand, DeviceCommandType.VolumeUp],
      [FrameType.DeviceCommand, DeviceCommandType.VolumeDown],
      [FrameType.DeviceCommand, DeviceCommandType.Rotate],
      [FrameType.DeviceCommand, DeviceCommandType.Rotate],
    ]);

    // Screenshot button downloads aerotest-<serial>-<ts>.png
    const shotBtn = container.querySelector(
      '[data-testid="hud-screenshot-btn"]'
    ) as HTMLButtonElement;
    await act(async () => {
      shotBtn.click();
    });
    await flushUi();
    expect(downloadedFileName).toMatch(
      new RegExp(`^aerotest-${mate60HarmonyDual.serial}-\\d+\\.png$`)
    );

    // Collapse & re-expand right sidebar for small 1280x720 screens
    const toggleSidebarBtn = container.querySelector(
      '[data-testid="hud-toggle-sidebar-btn"]'
    ) as HTMLButtonElement;
    expect(toggleSidebarBtn.textContent).toContain("收起侧栏");
    expect(
      container.querySelector('[data-testid="studio-right-panel"]')
    ).not.toBeNull();
    await act(async () => {
      toggleSidebarBtn.click();
    });
    expect(toggleSidebarBtn.textContent).toContain("展开侧栏");
    expect(
      container.querySelector('[data-testid="studio-right-panel"]')
    ).toBeNull();
  });

  it("orchestrates AutomationPage Test Suites, CI Webhook copy/regen, extractText/ifExistsTap/includeCase steps, Suite HTML matrix report, and YAML export/import", async () => {
    setAccessToken("jwt_v020_enterprise");
    setActiveWorkspaceId("ws_harmony_qa", false);
    useWorkspaceStore.setState({ workspaceId: "ws_harmony_qa" });

    const clipboardSpy = vi.fn(async () => {});
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText: clipboardSpy },
      configurable: true,
    });
    let blobSeq = 0;
    const createObjUrlSpy = vi.fn(() => `blob:v020-object-url-${++blobSeq}`);
    const revokeObjUrlSpy = vi.fn();
    Object.defineProperty(URL, "createObjectURL", {
      value: createObjUrlSpy,
      configurable: true,
      writable: true,
    });
    Object.defineProperty(URL, "revokeObjectURL", {
      value: revokeObjUrlSpy,
      configurable: true,
      writable: true,
    });
    const fakeOpenedTab = { opener: window as unknown } as Window;
    const windowOpenSpy = vi
      .spyOn(window, "open")
      .mockImplementation(() => fakeOpenedTab);
    const anchorClickSpy = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});

    useDeviceStore.setState({
      devices: {
        [mate70HarmonyNext.serial]: mate70HarmonyNext,
        [pixelAndroid.serial]: pixelAndroid,
      },
    });

    const apiLog: string[] = [];
    const captured: {
      casePayload: Record<string, unknown> | null;
      updatedCustomCasePayload: Record<string, unknown> | null;
      updatedSuiteTokenPayload: Record<string, unknown> | null;
      projectPayload: Record<string, unknown> | null;
      reportAuthHeader: string | null;
      reportWorkspaceHeader: string | null;
    } = {
      casePayload: null,
      updatedCustomCasePayload: null,
      updatedSuiteTokenPayload: null,
      projectPayload: null,
      reportAuthHeader: null,
      reportWorkspaceHeader: null,
    };

    const loginSetupCase = {
      id: "tc_setup_login",
      workspaceId: "ws_harmony_qa",
      projectId: DEFAULT_PROJECT_ID,
      name: "公共前置登录",
      description: "公共子用例",
      platform: "harmonyos",
      folder: "核心链路/登录",
      priority: "P0",
      tags: ["冒烟", "三端通用"],
      steps: [
        {
          id: "s1",
          order: 1,
          name: "点击登录",
          type: "tap" as const,
          strategy: "text" as const,
          selector: "登录",
        },
      ],
      createdAt: 1000,
      updatedAt: 1000,
    };

    const customProjectCase = {
      id: "tc_custom_pay",
      workspaceId: "ws_harmony_qa",
      projectId: "proj_custom_pay",
      name: "支付专享回归用例",
      description: "归属独立支付项目",
      platform: "harmonyos",
      folder: "支付中心",
      priority: "P1",
      tags: ["支付"],
      steps: [
        {
          id: "sp1",
          order: 1,
          name: "点击去支付",
          type: "tap" as const,
          strategy: "text" as const,
          selector: "去支付",
        },
      ],
      createdAt: 1100,
      updatedAt: 1100,
    };

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input.toString();
      const method = init?.method ?? "GET";
      const reqHeaders = new Headers(init?.headers);
      apiLog.push(`${method} ${url}`);

      if (url.endsWith("/api/v1/projects")) {
        return new Response(
          JSON.stringify({
            projects: [
              {
                id: DEFAULT_PROJECT_ID,
                workspaceId: "ws_harmony_qa",
                name: "默认测试项目",
                description: "核心三端工程",
                variables: { APP_PKG: "com.aerotest.shop" },
                popupWatchers: [],
                createdAt: 1000,
              },
              {
                id: "proj_custom_pay",
                workspaceId: "ws_harmony_qa",
                name: "支付核心项目",
                description: "独立收银台工程",
                variables: {},
                popupWatchers: [],
                createdAt: 1050,
              },
            ],
          }),
          { status: 200 }
        );
      }
      if (url.includes("/api/v1/test-cases") && method === "GET") {
        return new Response(
          JSON.stringify({ testCases: [loginSetupCase, customProjectCase] }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/test-cases/tc_custom_pay") && method === "PUT") {
        captured.updatedCustomCasePayload = JSON.parse(
          String(init?.body || "{}")
        );
        return new Response(
          JSON.stringify({
            ...customProjectCase,
            ...captured.updatedCustomCasePayload,
            updatedAt: 1500,
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/test-cases/tc_setup_login/clone") && method === "POST") {
        return new Response(
          JSON.stringify({
            ...loginSetupCase,
            id: "tc_setup_login_copy",
            name: "公共前置登录 (副本)",
          }),
          { status: 201 }
        );
      }
      if (url.endsWith("/api/v1/test-cases") && method === "POST") {
        captured.casePayload = JSON.parse(String(init?.body || "{}"));
        return new Response(
          JSON.stringify({
            id: "tc_order_extract",
            workspaceId: "ws_harmony_qa",
            projectId: DEFAULT_PROJECT_ID,
            ...captured.casePayload,
            createdAt: 2000,
            updatedAt: 2000,
          }),
          { status: 201 }
        );
      }
      if (url.includes("/api/v1/elements")) {
        return new Response(JSON.stringify({ elements: [] }), { status: 200 });
      }
      if (url.includes("/api/v1/test-runs")) {
        const sampleRun = {
          id: "run_v020_01",
          workspaceId: "ws_harmony_qa",
          projectId: DEFAULT_PROJECT_ID,
          caseId: "tc_order_extract",
          caseName: "鸿蒙下单提取订单号",
          deviceSerial: mate70HarmonyNext.serial,
          deviceModel: "HUAWEI Mate 70 Pro",
          status: "PASSED",
          totalSteps: 2,
          passedSteps: 2,
          failedSteps: 0,
          healedSteps: 0,
          steps: [
            {
              stepId: "st_1",
              order: 1,
              name: "提取订单号",
              type: "extractText",
              status: "PASS",
              matchedBy: "id",
              extractedVar: "orderId",
              extractedValue: "202612119901",
              dismissedPopups: ["允许"],
              durationMs: 142,
            },
          ],
          startedAt: 1000,
          finishedAt: 2200,
        };
        if (url.includes("/api/v1/test-runs/run_v020_01")) {
          return new Response(JSON.stringify(sampleRun), { status: 200 });
        }
        return new Response(JSON.stringify({ runs: [sampleRun] }), {
          status: 200,
        });
      }
      if (url.includes("/api/v1/automation/suites") && method === "GET") {
        return new Response(JSON.stringify({ suites: [] }), { status: 200 });
      }
      if (url.endsWith("/api/v1/automation/suites") && method === "POST") {
        const body = JSON.parse(String(init?.body || "{}"));
        return new Response(
          JSON.stringify({
            id: "suite_smoke_01",
            workspaceId: "ws_harmony_qa",
            projectId: "proj_custom_pay",
            name: body.name,
            description: body.description || "",
            setupCaseId: body.setupCaseId,
            caseIds: body.caseIds || [],
            teardownCaseId: body.teardownCaseId,
            webhookToken: "whk_initial_token_123",
            createdAt: 2000,
            updatedAt: 2000,
          }),
          { status: 201 }
        );
      }
      if (
        url.includes("/api/v1/automation/suites/suite_smoke_01?regenerateToken=true") &&
        method === "PUT"
      ) {
        captured.updatedSuiteTokenPayload = JSON.parse(
          String(init?.body || "{}")
        );
        return new Response(
          JSON.stringify({
            id: "suite_smoke_01",
            workspaceId: "ws_harmony_qa",
            projectId:
              (captured.updatedSuiteTokenPayload?.projectId as string) ||
              "proj_custom_pay",
            name: "三端核心交易冒烟套件",
            description: "",
            setupCaseId: "tc_setup_login",
            caseIds: ["tc_setup_login"],
            webhookToken: "whk_rotated_token_999",
            createdAt: 2000,
            updatedAt: 3000,
          }),
          { status: 200 }
        );
      }
      if (
        url.endsWith("/api/v1/automation/suites/suite_smoke_01/run") &&
        method === "POST"
      ) {
        return new Response(
          JSON.stringify({
            id: "srun_matrix_01",
            workspaceId: "ws_harmony_qa",
            projectId: "proj_custom_pay",
            suiteId: "suite_smoke_01",
            suiteName: "三端核心交易冒烟套件",
            triggerSource: "manual",
            deviceSerials: [mate70HarmonyNext.serial, pixelAndroid.serial],
            status: "PASSED",
            totalRuns: 2,
            passedRuns: 2,
            failedRuns: 0,
            healedSteps: 1,
            runIds: ["run_v020_01"],
            startedAt: 1000,
            finishedAt: 4500,
          }),
          { status: 201 }
        );
      }
      if (
        url.includes(
          "/api/v1/automation/suite-runs/srun_matrix_01/report.html"
        ) &&
        method === "GET"
      ) {
        captured.reportAuthHeader = reqHeaders.get("Authorization");
        captured.reportWorkspaceHeader = reqHeaders.get(WORKSPACE_HEADER_NAME);
        return new Response(
          "<!doctype html><html><body><h1>Suite Matrix Report</h1></body></html>",
          {
            status: 200,
            headers: { "Content-Type": "text/html; charset=utf-8" },
          }
        );
      }
      if (url.includes("/api/v1/automation/suite-runs")) {
        return new Response(
          JSON.stringify({
            suiteRuns: [
              {
                id: "srun_matrix_01",
                workspaceId: "ws_harmony_qa",
                projectId: "proj_custom_pay",
                suiteId: "suite_smoke_01",
                suiteName: "三端核心交易冒烟套件",
                triggerSource: "manual",
                deviceSerials: [mate70HarmonyNext.serial, pixelAndroid.serial],
                status: "PASSED",
                totalRuns: 2,
                passedRuns: 2,
                failedRuns: 0,
                healedSteps: 1,
                runIds: ["run_v020_01"],
                startedAt: 1000,
                finishedAt: 4500,
              },
            ],
          }),
          { status: 200 }
        );
      }
      if (
        url.endsWith(`/api/v1/automation/projects/${DEFAULT_PROJECT_ID}`) &&
        method === "PUT"
      ) {
        captured.projectPayload = JSON.parse(String(init?.body || "{}"));
        return new Response(
          JSON.stringify({
            id: DEFAULT_PROJECT_ID,
            workspaceId: "ws_harmony_qa",
            ...captured.projectPayload,
            createdAt: 1000,
            updatedAt: 4000,
          }),
          { status: 200 }
        );
      }
      if (
        url.includes(
          `/api/v1/automation/projects/${DEFAULT_PROJECT_ID}/export?format=yaml`
        )
      ) {
        return new Response(
          "version: v0.2.0\nproject:\n  name: 默认测试项目\n",
          {
            status: 200,
          }
        );
      }
      if (
        url.endsWith("/api/v1/automation/projects/import") &&
        method === "POST"
      ) {
        return new Response(
          JSON.stringify({
            version: "v0.2.0",
            exportedAt: 5000,
            project: {
              id: "proj_imported_01",
              workspaceId: "ws_harmony_qa",
              name: "Git 导入回归工程",
              description: "",
              createdAt: 5000,
            },
            elements: [],
            cases: [loginSetupCase],
            suites: [],
          }),
          { status: 201 }
        );
      }
      return new Response("{}", { status: 200 });
    });

    root = createRoot(container);
    await act(async () => {
      root?.render(<AutomationPage currentUser={adminUser} />);
    });
    await flushUi();

    // Verify top project filter has no duplicate "default" option and resolves seeded "proj_default"
    const projFilterSelect = container.querySelector(
      'select[aria-label="项目筛选"]'
    ) as HTMLSelectElement;
    const projOptionValues = Array.from(projFilterSelect.options).map(
      (o) => o.value
    );
    expect(projOptionValues).toEqual(["", "proj_default", "proj_custom_pay"]);

    // Verify editing an existing non-default project TestCase while filter is "" preserves its original projectId!
    const customCaseItem = Array.from(
      container.querySelectorAll("div, button, span")
    ).find((el) => el.textContent === "支付专享回归用例") as HTMLElement;
    expect(customCaseItem).toBeDefined();
    await act(async () => {
      customCaseItem.click();
    });
    await flushUi();
    await act(async () => {
      (
        container.querySelector(
          '[data-testid="save-case-btn"]'
        ) as HTMLButtonElement
      ).click();
    });
    await flushUi();
    expect(captured.updatedCustomCasePayload?.projectId).toBe(
      "proj_custom_pay"
    );

    // 1. Clone existing case
    const cloneBtn = container.querySelector(
      '[data-testid="clone-case-btn-tc_setup_login"]'
    ) as HTMLButtonElement;
    await act(async () => {
      cloneBtn.click();
    });
    await flushUi();
    expect(container.textContent).toContain("公共前置登录 (副本)");

    // 2. Create a new HarmonyOS P0 case using extractText, ifExistsTap, and includeCase steps
    (
      container.querySelector('[data-testid="new-case-btn"]') as HTMLButtonElement
    ).click();
    await flushUi();

    setNativeValue(
      container.querySelector(
        '[data-testid="case-editor-name-input"]'
      ) as HTMLInputElement,
      "鸿蒙下单提取订单号"
    );
    setNativeValue(
      container.querySelector(
        '[data-testid="case-editor-platform-select"]'
      ) as HTMLSelectElement,
      "harmonyos"
    );
    setNativeValue(
      container.querySelector(
        '[data-testid="case-editor-priority-select"]'
      ) as HTMLSelectElement,
      "P0"
    );
    setNativeValue(
      container.querySelector(
        '[data-testid="case-editor-folder-input"]'
      ) as HTMLInputElement,
      "交易中心/收银台"
    );

    // Step 1 -> extractText
    setNativeValue(
      container.querySelector(
        '[data-testid="step-type-select-0"]'
      ) as HTMLSelectElement,
      "extractText"
    );
    await flushUi();
    setNativeValue(
      container.querySelector(
        '[data-testid="step-selector-input-0"]'
      ) as HTMLInputElement,
      "tv_order_no"
    );
    setNativeValue(
      container.querySelector(
        '[data-testid="step-saveas-input-0"]'
      ) as HTMLInputElement,
      "orderId"
    );
    setNativeValue(
      container.querySelector(
        '[data-testid="step-pattern-input-0"]'
      ) as HTMLInputElement,
      "(\\d+)"
    );

    // Add Step 2 -> includeCase
    const addStepBtn = container.querySelector(
      '[data-testid="add-case-step-btn"]'
    ) as HTMLButtonElement;
    await act(async () => {
      addStepBtn.click();
    });
    setNativeValue(
      container.querySelector(
        '[data-testid="step-type-select-1"]'
      ) as HTMLSelectElement,
      "includeCase"
    );
    await flushUi();
    setNativeValue(
      container.querySelector(
        '[data-testid="step-refcase-select-1"]'
      ) as HTMLSelectElement,
      "tc_setup_login"
    );

    await act(async () => {
      (
        container.querySelector(
          '[data-testid="save-case-btn"]'
        ) as HTMLButtonElement
      ).click();
    });
    await flushUi();

    expect(captured.casePayload?.projectId).toBe(DEFAULT_PROJECT_ID);
    expect(captured.casePayload?.platform).toBe("harmonyos");
    expect(captured.casePayload?.priority).toBe("P0");
    expect(captured.casePayload?.folder).toBe("交易中心/收银台");
    const savedSteps = captured.casePayload?.steps as Array<
      Record<string, unknown>
    >;
    expect(savedSteps[0]?.type).toBe("extractText");
    expect(savedSteps[0]?.saveAs).toBe("orderId");
    expect(savedSteps[1]?.type).toBe("includeCase");
    expect(savedSteps[1]?.refCaseId).toBe("tc_setup_login");

    // 3. Switch to Suites Tab -> Create Suite -> Copy CI Webhook -> Regenerate Token -> Execute Matrix Suite
    await act(async () => {
      (
        container.querySelector(
          '[data-testid="automation-tab-suites"]'
        ) as HTMLButtonElement
      ).click();
    });
    await flushUi();

    setNativeValue(
      container.querySelector(
        '[data-testid="suite-name-input"]'
      ) as HTMLInputElement,
      "三端核心交易冒烟套件"
    );
    setNativeValue(
      container.querySelector(
        '[data-testid="suite-setup-select"]'
      ) as HTMLSelectElement,
      "tc_setup_login"
    );
    setNativeValue(
      container.querySelector(
        '[data-testid="suite-add-case-select"]'
      ) as HTMLSelectElement,
      "tc_setup_login"
    );
    await act(async () => {
      (
        container.querySelector(
          '[data-testid="suite-add-case-btn"]'
        ) as HTMLButtonElement
      ).click();
    });
    await act(async () => {
      (
        container.querySelector(
          '[data-testid="save-suite-btn"]'
        ) as HTMLButtonElement
      ).click();
    });
    await flushUi();

    expect(
      container.querySelector('[data-testid="suite-webhook-curl"]')?.textContent
    ).toContain(
      "/api/v1/webhooks/suites/suite_smoke_01/trigger?token=whk_initial_token_123"
    );

    await act(async () => {
      (
        container.querySelector(
          '[data-testid="copy-suite-webhook-btn"]'
        ) as HTMLButtonElement
      ).click();
    });
    await flushUi();
    expect(clipboardSpy).toHaveBeenCalledWith(
      expect.stringContaining("whk_initial_token_123")
    );

    await act(async () => {
      (
        container.querySelector(
          '[data-testid="regen-suite-token-btn"]'
        ) as HTMLButtonElement
      ).click();
    });
    await flushUi();
    // Preserves suite's non-default projectId ("proj_custom_pay") when top filter is ""!
    expect(captured.updatedSuiteTokenPayload?.projectId).toBe(
      "proj_custom_pay"
    );
    expect(
      container.querySelector('[data-testid="suite-webhook-curl"]')?.textContent
    ).toContain("whk_rotated_token_999");

    // Launch Suite across online Android + HarmonyOS devices
    await act(async () => {
      (
        container.querySelector(
          '[data-testid="editor-run-suite-btn"]'
        ) as HTMLButtonElement
      ).click();
    });
    await flushUi();
    await act(async () => {
      (
        container.querySelector(
          '[data-testid="confirm-launch-run-btn"]'
        ) as HTMLButtonElement
      ).click();
    });
    await flushUi();

    // 4. Verify Runs Tab renders Suite Matrix HTML Report link (with workspaceId) & authenticated click fetch -> Blob open + URL revoke
    const htmlLink = container.querySelector(
      '[data-testid="suite-report-html-link-srun_matrix_01"]'
    ) as HTMLAnchorElement;
    expect(htmlLink).not.toBeNull();
    expect(htmlLink.getAttribute("href")).toBe(
      "/api/v1/automation/suite-runs/srun_matrix_01/report.html?workspaceId=ws_harmony_qa"
    );
    await act(async () => {
      htmlLink.dispatchEvent(
        new MouseEvent("click", { bubbles: true, cancelable: true })
      );
    });
    await flushUi();
    expect(captured.reportAuthHeader).toBe("Bearer jwt_v020_enterprise");
    expect(captured.reportWorkspaceHeader).toBe("ws_harmony_qa");
    expect(windowOpenSpy).toHaveBeenCalledWith(
      "blob:v020-object-url-1",
      "_blank"
    );
    expect(fakeOpenedTab.opener).toBeNull();
    // Must NOT trigger duplicate fallback download or premature <60s revoke while new tab loads!
    expect(anchorClickSpy).not.toHaveBeenCalled();
    expect(revokeObjUrlSpy).not.toHaveBeenCalledWith("blob:v020-object-url-1");

    // Opening a second time revokes the previous blob URL cleanly before creating the new one
    await act(async () => {
      htmlLink.dispatchEvent(
        new MouseEvent("click", { bubbles: true, cancelable: true })
      );
    });
    await flushUi();
    expect(revokeObjUrlSpy).toHaveBeenCalledWith("blob:v020-object-url-1");
    expect(windowOpenSpy).toHaveBeenLastCalledWith(
      "blob:v020-object-url-2",
      "_blank"
    );

    expect(
      container.querySelector('[data-testid="step-extracted-var-1"]')
        ?.textContent
    ).toContain("${orderId}=202612119901");
    expect(
      container.querySelector('[data-testid="step-dismissed-popups-1"]')
        ?.textContent
    ).toContain("已消弹窗: 允许");

    // 5. Open Project Settings & YAML Import/Export Modal -> defaults to "proj_default" and hides delete button
    await act(async () => {
      (
        container.querySelector(
          '[data-testid="open-project-settings-btn"]'
        ) as HTMLButtonElement
      ).click();
    });
    await flushUi();

    const modalEl = container.querySelector(
      '[data-testid="project-settings-yaml-modal"]'
    ) as HTMLElement;
    expect(modalEl.textContent).not.toContain("删除此项目");

    await act(async () => {
      (
        container.querySelector(
          '[data-testid="load-recommended-watchers-btn"]'
        ) as HTMLButtonElement
      ).click();
    });
    await act(async () => {
      (
        container.querySelector(
          '[data-testid="save-project-settings-btn"]'
        ) as HTMLButtonElement
      ).click();
    });
    await flushUi();

    const savedWatchers = captured.projectPayload?.popupWatchers as Array<{
      matchText: string;
    }>;
    expect(savedWatchers.map((w) => w.matchText)).toEqual(
      expect.arrayContaining(["允许", "始终允许", "跳过", "我知道了", "Allow", "Skip"])
    );

    // Export YAML -> populates textarea, then Import YAML Bundle
    await act(async () => {
      (
        container.querySelector(
          '[data-testid="export-project-yaml-btn"]'
        ) as HTMLButtonElement
      ).click();
    });
    await flushUi();
    expect(
      (
        container.querySelector(
          '[data-testid="import-bundle-textarea"]'
        ) as HTMLTextAreaElement
      ).value
    ).toContain("version: v0.2.0");

    await act(async () => {
      (
        container.querySelector(
          '[data-testid="confirm-import-bundle-btn"]'
        ) as HTMLButtonElement
      ).click();
    });
    await flushUi();

    expect(apiLog).toContain("POST /api/v1/automation/projects/import");
    expect(container.textContent).toContain("Git 导入回归工程");

    // Unmounting AutomationPage revokes any active report blob URL cleanly
    await act(async () => {
      root?.unmount();
    });
    root = null;
    expect(revokeObjUrlSpy).toHaveBeenCalledWith("blob:v020-object-url-2");
  });

  it("renders DeviceCard live screen preview refresh with zero-leak ObjectURL cleanup, batteryTempC, high_temp & prolonged_full_charge health alerts, and MCP humanTakeoverReason callout", async () => {
    setAccessToken("jwt_preview_tok");
    setActiveWorkspaceId("ws_fintech_lab", false);

    let previewUrlCounter = 0;
    const createUrlSpy = vi.fn(
      () => `blob:device-preview-${++previewUrlCounter}`
    );
    const revokeUrlSpy = vi.fn();
    Object.defineProperty(URL, "createObjectURL", {
      value: createUrlSpy,
      configurable: true,
      writable: true,
    });
    Object.defineProperty(URL, "revokeObjectURL", {
      value: revokeUrlSpy,
      configurable: true,
      writable: true,
    });

    const previewFetchLog: Array<{
      url: string;
      auth: string | null;
      ws: string | null;
    }> = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input.toString();
      const hdrs = new Headers(init?.headers);
      previewFetchLog.push({
        url,
        auth: hdrs.get("Authorization"),
        ws: hdrs.get(WORKSPACE_HEADER_NAME),
      });
      if (url.includes("/preview")) {
        return new Response(new Blob(["jpeg-thumb-bytes"], { type: "image/jpeg" }), {
          status: 200,
          headers: { "Content-Type": "image/jpeg" },
        });
      }
      return new Response("{}", { status: 200 });
    });

    const hotTakeoverPhone = {
      ...mate70HarmonyNext,
      battery: 98,
      batteryTempC: 44.3,
      healthAlert: "high_temp" as const,
      humanTakeoverReason: "请协助输入尼日利亚实体卡短信 OTP 验证码",
    };

    const fullChargeSwellingPhone = {
      ...pixelAndroid,
      battery: 100,
      batteryTempC: 35.8,
      healthAlert: "prolonged_full_charge" as const,
    };

    useDeviceStore.setState({
      devices: {
        [hotTakeoverPhone.serial]: hotTakeoverPhone,
        [fullChargeSwellingPhone.serial]: fullChargeSwellingPhone,
      },
    });

    const onStartRemoteSpy = vi.fn();
    root = createRoot(container);
    await act(async () => {
      root?.render(
        <DeviceHubPage
          currentUser={adminUser}
          connectingSerial={null}
          connectError={null}
          onDismissError={() => {}}
          onStartRemote={onStartRemoteSpy}
        />
      );
    });
    await flushUi();

    // Without IntersectionObserver in default jsdom, no unsolicited preview fetches fire on mount
    expect(previewFetchLog).toHaveLength(0);

    // 1. Verify battery temperature, high_temp alert, prolonged_full_charge alert, and AI MCP takeover banner
    expect(container.textContent).toContain("98%");
    expect(container.textContent).toContain("44.3°C");
    expect(container.textContent).toContain("100%");
    expect(container.textContent).toContain("35.8°C");

    expect(
      container.querySelector(
        `[data-testid="health-alert-${hotTakeoverPhone.serial}"]`
      )?.textContent
    ).toContain("🔥 电池高温告警 (44.3°C) · 请检查散热或断电");

    expect(
      container.querySelector(
        `[data-testid="health-alert-${fullChargeSwellingPhone.serial}"]`
      )?.textContent
    ).toContain("⚠️ 连续满电 >72h · 建议放电防锂电池鼓包");

    expect(
      container.querySelector(
        `[data-testid="mcp-takeover-alert-${hotTakeoverPhone.serial}"]`
      )?.textContent
    ).toContain(
      "🤖 AI 请求人工热接管：请协助输入尼日利亚实体卡短信 OTP 验证码"
    );

    // 2. Verify miniature screen preview placeholder & manual refresh button (?refresh=1)
    const previewBox = container.querySelector(
      `[data-testid="device-preview-box-${hotTakeoverPhone.serial}"]`
    ) as HTMLDivElement;
    expect(previewBox).not.toBeNull();
    expect(previewBox.textContent).toContain("点击抓取实时画面");

    const refreshPreviewBtn = container.querySelector(
      `[data-testid="refresh-preview-btn-${hotTakeoverPhone.serial}"]`
    ) as HTMLButtonElement;
    expect(refreshPreviewBtn).not.toBeNull();

    await act(async () => {
      refreshPreviewBtn.click();
    });
    await flushUi();

    expect(previewFetchLog).toHaveLength(1);
    expect(previewFetchLog[0]).toEqual({
      url: `/api/v1/devices/${hotTakeoverPhone.serial}/preview?refresh=1`,
      auth: "Bearer jwt_preview_tok",
      ws: "ws_fintech_lab",
    });

    const previewImg = container.querySelector(
      `[data-testid="device-preview-img-${hotTakeoverPhone.serial}"]`
    ) as HTMLImageElement;
    expect(previewImg).not.toBeNull();
    expect(previewImg.getAttribute("src")).toBe("blob:device-preview-1");

    // Refreshing a second time revokes previous ObjectURL before binding the new one
    await act(async () => {
      refreshPreviewBtn.click();
    });
    await flushUi();
    expect(revokeUrlSpy).toHaveBeenCalledWith("blob:device-preview-1");
    expect(previewImg.getAttribute("src")).toBe("blob:device-preview-2");

    // Clicking the loaded preview box on an IDLE device connects directly
    await act(async () => {
      previewBox.click();
    });
    expect(onStartRemoteSpy).toHaveBeenCalledWith(hotTakeoverPhone, false);

    // Unmounting revokes the active preview ObjectURL cleanly
    await act(async () => {
      root?.unmount();
    });
    root = null;
    expect(revokeUrlSpy).toHaveBeenCalledWith("blob:device-preview-2");
  });

  it("supports ControlPanel drag-to-resize & double-click reset, ergonomic finger cursor vs UI Inspector crosshair, touch ripple/swipe trail overlay, FLAG_SECURE & MCP banners, and instant DeviceDock popover tooltips", async () => {
    vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => {});
    vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(() => {});
    vi.spyOn(HTMLCanvasElement.prototype, "toBlob").mockImplementation((cb) => {
      cb(new Blob(["\x89PNG\r\n\x1a\nframe"], { type: "image/png" }));
    });

    const studioRequests: string[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input.toString();
      const method = init?.method ?? "GET";
      studioRequests.push(`${method} ${url}`);
      return new Response(JSON.stringify({ ok: true }), { status: 200 });
    });

    const secureTakeoverDevice = {
      ...pixelAndroid,
      state: "BUSY" as const,
      flagSecure: true,
      humanTakeoverReason: "请协助完成银行 App 3D 活体刷脸认证",
    };

    const sessionResp = {
      sessionId: "ses_ux_polish_7b",
      leaseId: "lease_ux_7b",
      device: secureTakeoverDevice,
      quality: { maxSize: 720, bitRate: 3_000_000, maxFps: 60 },
      qualityPreset: "hd" as const,
    };

    const onExitSpy = vi.fn();
    root = createRoot(container);
    await act(async () => {
      root?.render(
        <RemoteStudioPage
          activeSession={sessionResp}
          currentUser={adminUser}
          onExit={onExitSpy}
        />
      );
    });
    await flushUi();

    const streamWs = FakeV020WebSocket.instances[0]!;
    await act(async () => {
      streamWs.emitOpen();
      const jpegFrame = encodeJpegFrame(
        1000,
        new Uint8Array([0xff, 0xd8, 0x01, 0xff, 0xd9])
      );
      streamWs.onmessage?.({
        data: jpegFrame.buffer.slice(
          jpegFrame.byteOffset,
          jpegFrame.byteOffset + jpegFrame.byteLength
        ),
      } as MessageEvent);
    });
    await flushUi();

    // 1. Verify FLAG_SECURE advisory banner & MCP takeover banner
    const flagSecureBanner = container.querySelector(
      '[data-testid="flag-secure-banner"]'
    );
    expect(flagSecureBanner?.textContent).toContain(
      "检测到当前窗口启用了系统防截屏保护 (FLAG_SECURE)"
    );
    expect(flagSecureBanner?.textContent).toContain(
      "开启 AeroTest 动态盲水印保护"
    );
    await act(async () => {
      (
        container.querySelector(
          'button[aria-label="关闭防截屏保护提示"]'
        ) as HTMLButtonElement
      ).click();
    });
    expect(
      container.querySelector('[data-testid="flag-secure-banner"]')
    ).toBeNull();

    expect(
      container.querySelector('[data-testid="studio-mcp-takeover-banner"]')
        ?.textContent
    ).toContain(
      "🤖 AI Agent 正在请求人工协助：请协助完成银行 App 3D 活体刷脸认证"
    );

    // 2. Verify DeviceDock instant glassmorphic popover tooltips for all 11 hardware buttons (no overflow-hidden clipping)
    const dockAside = container.querySelector(
      '[data-testid="studio-hardware-dock"]'
    ) as HTMLElement;
    expect(dockAside).not.toBeNull();
    expect(dockAside.className).not.toContain("overflow-hidden");

    const expectedDockTooltips: Array<[string, string, string]> = [
      ["power", "电源锁屏键", "KEYCODE_POWER"],
      ["wake", "唤醒点亮屏幕", "恢复物理显示"],
      ["screen-mirror", "熄屏镜像", "关闭真机物理背光，省电防窥继续远控"],
      ["volume-up", "音量 +", "调高真机系统媒体与通话音量"],
      ["volume-down", "音量 -", "调低真机系统媒体与通话音量"],
      ["rotate", "旋转屏幕方向", "⌘/Ctrl+R"],
      ["notifications", "展开系统通知栏", "下拉查看推送消息"],
      ["screenshot", "高清无损截图", "PNG"],
      ["back", "返回上一级", "Esc"],
      ["home", "返回桌面主页", "Home"],
      ["recent-apps", "最近运行任务", "多任务"],
    ];
    for (const [id, titleText, subText] of expectedDockTooltips) {
      const tipEl = container.querySelector(
        `[data-testid="dock-tooltip-${id}"]`
      );
      expect(tipEl).not.toBeNull();
      expect(tipEl?.textContent).toContain(titleText);
      expect(tipEl?.textContent).toContain(subText);
    }

    // 3. Verify ControlPanel drag-to-resize splitter & double-click smart default reset
    const rightPanel = container.querySelector(
      '[data-testid="studio-right-panel"]'
    ) as HTMLElement;
    const resizer = container.querySelector(
      '[data-testid="studio-panel-resizer"]'
    ) as HTMLElement;
    expect(rightPanel.style.width).toBe("340px");

    await act(async () => {
      resizer.dispatchEvent(
        new MouseEvent("mousedown", {
          clientX: 900,
          button: 0,
          bubbles: true,
          cancelable: true,
        })
      );
      window.dispatchEvent(
        new MouseEvent("mousemove", { clientX: 740, bubbles: true })
      );
      window.dispatchEvent(new MouseEvent("mouseup", { bubbles: true }));
    });
    expect(rightPanel.style.width).toBe("500px");
    expect(
      window.localStorage.getItem("aerotest.studioRightPanelWidth")
    ).toBe("500");

    // Double-click resets custom width back to smart default (340px on control tab)
    await act(async () => {
      resizer.dispatchEvent(new MouseEvent("dblclick", { bubbles: true }));
    });
    expect(rightPanel.style.width).toBe("340px");
    expect(
      window.localStorage.getItem("aerotest.studioRightPanelWidth")
    ).toBeNull();

    // 4. Verify ergonomic finger cursor in normal mode, live touch contact + directional swipe trail + ripple, and cursor-crosshair ONLY in UI Inspector pick mode
    const touchSurface = container.querySelector(
      '[data-testid="remote-touch-surface"]'
    ) as HTMLElement;
    expect(touchSurface.className).not.toContain("cursor-crosshair");
    expect(touchSurface.getAttribute("data-cursor-mode")).toBe("finger-hover");
    expect(
      container.querySelector('[data-testid="touch-gesture-feedback-overlay"]')
    ).not.toBeNull();

    // Press down & drag > 12px -> pressed finger cursor + contact circle + directional swipe trail SVG
    await act(async () => {
      touchSurface.dispatchEvent(
        new MouseEvent("mousedown", {
          clientX: 80,
          clientY: 120,
          button: 0,
          bubbles: true,
        })
      );
    });
    expect(touchSurface.getAttribute("data-cursor-mode")).toBe(
      "finger-pressed"
    );
    expect(
      container.querySelector('[data-testid="touch-contact-indicator"]')
    ).not.toBeNull();

    await act(async () => {
      touchSurface.dispatchEvent(
        new MouseEvent("mousemove", {
          clientX: 80,
          clientY: 280,
          bubbles: true,
        })
      );
    });
    expect(
      container.querySelector('[data-testid="touch-swipe-trail"]')
    ).not.toBeNull();

    await act(async () => {
      window.dispatchEvent(
        new MouseEvent("mouseup", {
          clientX: 80,
          clientY: 280,
          bubbles: true,
        })
      );
    });
    expect(touchSurface.getAttribute("data-cursor-mode")).toBe("finger-hover");
    expect(
      container.querySelector('[data-testid="touch-tap-ripple"]')
    ).not.toBeNull();

    // Switch right panel to "UI 检视" -> cursor becomes cursor-crosshair ONLY while pickMode is active
    const inspectorTabBtn = Array.from(
      rightPanel.querySelectorAll("button")
    ).find((b) => b.textContent?.includes("UI 检视")) as HTMLButtonElement;
    await act(async () => {
      inspectorTabBtn.click();
    });
    await flushUi();
    expect(rightPanel.style.width).toBe("440px");
    expect(touchSurface.className).toContain("cursor-crosshair");
    expect(touchSurface.getAttribute("data-cursor-mode")).toBe("crosshair");

    // Re-render without flagSecure and trigger explicit exit -> uploads canvas preview thumbnail to POST /preview
    useDeviceStore.setState({
      devices: {
        [pixelAndroid.serial]: {
          ...pixelAndroid,
          state: "BUSY",
          flagSecure: false,
        },
      },
    });
    await flushUi();

    const exitBtn = Array.from(container.querySelectorAll("button")).find((b) =>
      b.textContent?.includes("退出远控")
    ) as HTMLButtonElement;
    await act(async () => {
      exitBtn.click();
    });
    await flushUi();

    expect(studioRequests).toContain(
      `POST /api/v1/devices/${pixelAndroid.serial}/preview`
    );
    expect(onExitSpy).toHaveBeenCalledTimes(1);
  });
});
