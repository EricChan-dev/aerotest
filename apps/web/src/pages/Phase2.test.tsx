import {
  decodeFrame,
  encodeFrame,
  encodeJpegFrame,
  FrameType,
  type ScreenMeta,
  type UIHierarchyResult,
} from "@aerotest/protocol";
import React, { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import { RemoteSessionController } from "../features/remote/sessionController";
import { createVideoDecoderEngine } from "../features/remote/videoDecoder";
import { setAccessToken, setCachedAuthMode } from "../lib/api";
import { useAuthStore } from "../stores/authStore";
import { useDeviceStore } from "../stores/deviceStore";

(
  globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

class FakePhase2WebSocket {
  static instances: FakePhase2WebSocket[] = [];

  readonly url: string;
  binaryType: BinaryType = "blob";
  readyState = 0;
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;
  readonly sentFrames: Uint8Array[] = [];

  constructor(url: string) {
    this.url = url;
    FakePhase2WebSocket.instances.push(this);
  }

  send(data: unknown): void {
    if (ArrayBuffer.isView(data)) {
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

  emitBinary(frame: Uint8Array): void {
    const ab = frame.buffer.slice(
      frame.byteOffset,
      frame.byteOffset + frame.byteLength
    );
    this.onmessage?.({ data: ab } as MessageEvent);
  }
}

function encodeTestScreenMeta(meta: ScreenMeta): Uint8Array {
  const pl = new Uint8Array(8);
  const view = new DataView(pl.buffer);
  view.setUint16(0, meta.codedWidth, false);
  view.setUint16(2, meta.codedHeight, false);
  view.setUint16(4, meta.physicalWidth, false);
  view.setUint16(6, meta.physicalHeight, false);
  return encodeFrame(FrameType.ScreenMeta, meta.rotation, 100, pl);
}

async function flushUi(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await new Promise((r) => setTimeout(r, 10));
  });
}

function dispatchPointer(
  target: HTMLElement,
  type: string,
  clientX: number,
  clientY: number
): void {
  const ev = new Event(type, { bubbles: true, cancelable: true });
  Object.assign(ev, {
    pointerId: 1,
    clientX,
    clientY,
    button: 0,
    buttons: type === "pointerup" ? 0 : 1,
    pointerType: "mouse",
    pressure: type === "pointerup" ? 0 : 0.5,
  });
  target.dispatchEvent(ev);
}

function setNativeInputValue(
  el: HTMLInputElement | HTMLTextAreaElement,
  value: string
): void {
  const proto =
    el instanceof HTMLTextAreaElement
      ? HTMLTextAreaElement.prototype
      : HTMLInputElement.prototype;
  const setter = Object.getOwnPropertyDescriptor(proto, "value")?.set;
  setter?.call(el, value);
  el.dispatchEvent(new Event("input", { bubbles: true }));
  el.dispatchEvent(new Event("change", { bubbles: true }));
}

describe("Phase 2 React 19 Frontend Capabilities", () => {
  let container: HTMLDivElement;
  let root: Root | null = null;
  const OriginalWebSocket = globalThis.WebSocket;
  const originalCreateImageBitmap = (
    globalThis as typeof globalThis & {
      createImageBitmap?: typeof createImageBitmap;
    }
  ).createImageBitmap;

  const qinAndroidDevice = {
    serial: "Qin2Pro1911000823",
    workspaceId: "default",
    agentId: "local-agent",
    alias: "支付主力安卓机",
    platform: "android" as const,
    connectionType: "usb" as const,
    brand: "Qin",
    model: "Qin 2 Pro",
    androidVersion: "9",
    sdkInt: 28,
    abi: "arm64-v8a",
    width: 576,
    height: 1440,
    battery: 92,
    state: "IDLE" as const,
    lastOnlineAt: Date.now(),
  };

  const iphoneIOSDevice = {
    serial: "0c1de807f3dfbb41d84756357b0fd96129326790",
    workspaceId: "default",
    agentId: "local-agent",
    alias: "iOS 回归真机",
    platform: "ios" as const,
    connectionType: "usb" as const,
    brand: "Apple",
    model: "iPhone 6s",
    androidVersion: "15.8.7",
    sdkInt: 15,
    abi: "arm64",
    width: 750,
    height: 1334,
    battery: 88,
    state: "IDLE" as const,
    lastOnlineAt: Date.now(),
  };

  beforeEach(() => {
    FakePhase2WebSocket.instances = [];
    globalThis.WebSocket = FakePhase2WebSocket as unknown as typeof WebSocket;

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
    (
      globalThis as typeof globalThis & {
        createImageBitmap?: typeof createImageBitmap;
      }
    ).createImageBitmap = originalCreateImageBitmap;
    vi.restoreAllMocks();
  });

  it("renders 0x07 FrameVideoJPEG via createImageBitmap and unconditionally closes every ImageBitmap (zero memory leak)", async () => {
    let closedBitmaps = 0;
    let drawnBitmaps = 0;

    (
      globalThis as typeof globalThis & {
        createImageBitmap?: (blob: Blob) => Promise<ImageBitmap>;
      }
    ).createImageBitmap = vi.fn(async () => {
      return {
        width: 750,
        height: 1334,
        close: () => {
          closedBitmaps++;
        },
      } as unknown as ImageBitmap;
    });

    const canvas = document.createElement("canvas");
    const video = document.createElement("video");
    const fakeCtx = {
      drawImage: vi.fn(() => {
        drawnBitmaps++;
      }),
    } as unknown as CanvasRenderingContext2D;
    vi.spyOn(canvas, "getContext").mockReturnValue(fakeCtx);

    const renderedSizes: Array<[number, number]> = [];
    const decoder = createVideoDecoderEngine({
      canvas,
      video,
      forceJMuxer: true,
      onFrameRendered: (w, h) => renderedSizes.push([w, h]),
    });

    let latestEngineName = decoder.engineName;
    let streamWs: FakePhase2WebSocket | null = null;

    const ctrl = new RemoteSessionController({
      sessionId: "ses_ios_jpeg",
      serial: iphoneIOSDevice.serial,
      decoder,
      buildWsUrl: async (p) => `ws://127.0.0.1:8080${p}`,
      createWebSocket: (url) => {
        streamWs = new FakePhase2WebSocket(url);
        return streamWs;
      },
      releaseSessionFn: async () => ({}),
      onStats: (st) => {
        latestEngineName = st.engineName;
      },
    });

    await ctrl.connect();
    streamWs!.emitOpen();
    streamWs!.emitBinary(
      encodeJpegFrame(1000, new Uint8Array([0xff, 0xd8, 0x01, 0xff, 0xd9]))
    );
    await flushUi();

    expect(latestEngineName).toBe("MJPEG Canvas");
    expect(canvas.width).toBe(750);
    expect(canvas.height).toBe(1334);
    expect(drawnBitmaps).toBe(1);
    expect(closedBitmaps).toBe(1);
    expect(renderedSizes).toEqual([[750, 1334]]);

    ctrl.dispose(false);
  });

  it("filters dual-platform Device Hub (Qin 2 Pro Android + iPhone iOS) and opens iOS WDA modal & Updater/Diagnostics modal", async () => {
    let checkedUpdatesCount = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input.toString();
      const method = init?.method ?? "GET";

      if (url.endsWith("/api/v1/auth/mode")) {
        return new Response(
          JSON.stringify({
            mode: "loopback",
            authenticated: true,
            user: {
              id: "local",
              name: "Local Admin",
              role: "admin",
              workspaceId: "default",
            },
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/devices")) {
        return new Response(
          JSON.stringify({ devices: [qinAndroidDevice, iphoneIOSDevice] }),
          { status: 200 }
        );
      }
      if (url.includes("/ios/wda")) {
        return new Response(
          JSON.stringify({
            serial: iphoneIOSDevice.serial,
            wdaUrl: "http://127.0.0.1:8100",
            mjpegPort: 9100,
            reachable: true,
            sessionId: "wda_live_01",
          }),
          { status: 200 }
        );
      }
      if (url.includes("/ios/ddi")) {
        return new Response(
          JSON.stringify({
            serial: iphoneIOSDevice.serial,
            productVersion: "15.8.7",
            ready: true,
            source: "xcode_device_support",
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/system/update/status")) {
        return new Response(
          JSON.stringify({
            state: "idle",
            progressPct: 0,
            updatedAt: Date.now(),
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/system/update/check") && method === "POST") {
        checkedUpdatesCount++;
        return new Response(
          JSON.stringify({
            items: [
              {
                component: "agent",
                version: "0.2.0",
                downloadUrl: "https://updates.aerotest.dev/agent-0.2.0.tar.gz",
                sha256: "a".repeat(64),
                releaseNotes: "iOS 17+ CoreDevice 性能优化",
              },
            ],
            status: {
              state: "idle",
              progressPct: 100,
              message: "发现 1 个可用热更包",
              updatedAt: Date.now(),
            },
          }),
          { status: 200 }
        );
      }
      return new Response("{}", { status: 200 });
    });

    root = createRoot(container);
    await act(async () => {
      root?.render(<App />);
    });
    await flushUi();

    // Switch to Device Hub via ActivityRail
    const hubNavBtn0 = container.querySelector(
      '[data-testid="rail-nav-hub"]'
    ) as HTMLButtonElement;
    await act(async () => {
      hubNavBtn0.click();
    });
    await flushUi();

    // Both Qin 2 Pro (Android) and iPhone 6s (iOS) appear initially
    expect(container.textContent).toContain("Qin 2 Pro");
    expect(container.textContent).toContain("iPhone 6s");

    // Filter to Android only
    const androidFilterBtn = container.querySelector(
      '[data-testid="platform-filter-android"]'
    ) as HTMLButtonElement;
    await act(async () => {
      androidFilterBtn.click();
    });
    expect(container.textContent).toContain("Qin 2 Pro");
    expect(container.textContent).not.toContain("iPhone 6s");

    // Filter to iOS only
    const iosFilterBtn = container.querySelector(
      '[data-testid="platform-filter-ios"]'
    ) as HTMLButtonElement;
    await act(async () => {
      iosFilterBtn.click();
    });
    expect(container.textContent).toContain("iPhone 6s");
    expect(container.textContent).not.toContain("Qin 2 Pro");

    // Open WDA Config modal on iOS card
    const wdaBtn = container.querySelector(
      `[data-testid="wda-config-btn-${iphoneIOSDevice.serial}"]`
    ) as HTMLButtonElement;
    expect(wdaBtn).not.toBeNull();
    await act(async () => {
      wdaBtn.click();
    });
    await flushUi();
    expect(
      container.querySelector('[data-testid="ios-wda-modal"]')?.textContent
    ).toContain("WebDriverAgent 在线可达");

    // Close WDA modal and open Hot Updater & Diagnostics modal
    const closeWdaBtn = container.querySelector(
      '[aria-label="关闭 WDA 配置弹窗"]'
    ) as HTMLButtonElement;
    await act(async () => {
      closeWdaBtn.click();
    });

    const openUpdaterBtn = container.querySelector(
      '[data-testid="rail-open-updater-diag"]'
    ) as HTMLButtonElement;
    await act(async () => {
      openUpdaterBtn.click();
    });
    await flushUi();

    const modal = container.querySelector(
      '[data-testid="updater-diag-modal"]'
    ) as HTMLElement;
    expect(modal).not.toBeNull();

    // Verify redacted diagnostics link points to /api/v1/diagnostics/bundle.zip
    const diagLink = modal.querySelector(
      '[data-testid="diagnostics-direct-link"]'
    ) as HTMLAnchorElement;
    expect(diagLink.getAttribute("href")).toBe("/api/v1/diagnostics/bundle.zip");

    // Trigger hot update check
    const checkBtn = modal.querySelector(
      '[data-testid="check-updates-btn"]'
    ) as HTMLButtonElement;
    await act(async () => {
      checkBtn.click();
    });
    await flushUi();

    expect(checkedUpdatesCount).toBe(1);
    expect(modal.textContent).toContain("v0.2.0");
    expect(modal.textContent).toContain("iOS 17+ CoreDevice 性能优化");
  });

  it("enforces 12px jitter deadzone in Recorder (5px micro-move records tap, NOT swipe) with non-blocking semantic binding and saves recorded TestCase", async () => {
    const sampleHierarchy: UIHierarchyResult = {
      serial: qinAndroidDevice.serial,
      windowTitle: "com.aerotest.pay/.CheckoutActivity",
      width: 576,
      height: 1440,
      dumpSource: "uiautomator",
      capturedAt: Date.now(),
      root: {
        id: "0",
        index: 0,
        className: "android.widget.FrameLayout",
        packageName: "com.aerotest.pay",
        resourceId: "",
        text: "",
        contentDesc: "",
        checkable: false,
        checked: false,
        clickable: false,
        enabled: true,
        focusable: false,
        scrollable: false,
        selected: false,
        bounds: { left: 0, top: 0, right: 576, bottom: 1440 },
        locators: {
          xpath: "/android.widget.FrameLayout[1]",
          semanticFingerprint: "FrameLayout",
        },
        children: [
          {
            id: "0.0",
            index: 0,
            className: "android.widget.Button",
            packageName: "com.aerotest.pay",
            resourceId: "com.aerotest.pay:id/btn_confirm_pay",
            text: "确认支付",
            contentDesc: "确认支付按钮",
            checkable: false,
            checked: false,
            clickable: true,
            enabled: true,
            focusable: true,
            scrollable: false,
            selected: false,
            bounds: { left: 40, top: 500, right: 536, bottom: 620 },
            locators: {
              byId: "com.aerotest.pay:id/btn_confirm_pay",
              byText: "确认支付",
              xpath: "//android.widget.Button[@resource-id='com.aerotest.pay:id/btn_confirm_pay']",
              semanticFingerprint: "Button#btn_confirm_pay(确认支付)",
            },
          },
        ],
      },
    };

    let savedCaseBody: Record<string, unknown> | null = null;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input.toString();
      const method = init?.method ?? "GET";

      if (url.endsWith("/api/v1/auth/mode")) {
        return new Response(
          JSON.stringify({
            mode: "loopback",
            authenticated: true,
            user: {
              id: "local",
              name: "Local Admin",
              role: "admin",
              workspaceId: "default",
            },
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/devices")) {
        return new Response(
          JSON.stringify({ devices: [qinAndroidDevice, iphoneIOSDevice] }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/sessions") && method === "POST") {
        return new Response(
          JSON.stringify({
            sessionId: "ses_rec_test",
            leaseId: "lease_rec_1",
            device: qinAndroidDevice,
            quality: { maxSize: 720, bitRate: 3_000_000, maxFps: 60 },
            qualityPreset: "hd",
          }),
          { status: 201 }
        );
      }
      if (url.includes("/ui-hierarchy")) {
        return new Response(JSON.stringify(sampleHierarchy), { status: 200 });
      }
      if (url.endsWith("/api/v1/projects")) {
        return new Response(JSON.stringify({ projects: [] }), { status: 200 });
      }
      if (url.endsWith("/api/v1/test-cases") && method === "POST") {
        savedCaseBody = JSON.parse(String(init?.body || "{}")) as Record<
          string,
          unknown
        >;
        return new Response(
          JSON.stringify({
            id: "tc_recorded_1",
            workspaceId: "default",
            projectId: "proj_default",
            ...savedCaseBody,
            createdAt: Date.now(),
            updatedAt: Date.now(),
          }),
          { status: 201 }
        );
      }
      return new Response("{}", { status: 200 });
    });

    root = createRoot(container);
    await act(async () => {
      root?.render(<App />);
    });
    await flushUi();

    // Switch to Device Hub via ActivityRail, then start remote session on Qin 2 Pro
    const hubNavBtn = container.querySelector(
      '[data-testid="rail-nav-hub"]'
    ) as HTMLButtonElement;
    await act(async () => {
      hubNavBtn.click();
    });
    await flushUi();

    const connectBtns = Array.from(
      container.querySelectorAll("button")
    ).filter((b) => b.textContent?.includes("立即远控"));
    await act(async () => {
      connectBtns[0]!.click();
    });
    await flushUi();

    const streamWs = FakePhase2WebSocket.instances.find((ws) =>
      ws.url.includes("/api/v1/sessions/ses_rec_test/stream")
    );
    expect(streamWs).toBeDefined();
    await act(async () => {
      streamWs!.emitOpen();
      streamWs!.emitBinary(
        encodeTestScreenMeta({
          rotation: 0,
          codedWidth: 576,
          codedHeight: 1440,
          physicalWidth: 576,
          physicalHeight: 1440,
        })
      );
    });
    await flushUi();

    // Click HUD quick record button -> opens Recorder tab and warms background UI hierarchy
    const hudRecBtn = container.querySelector(
      '[data-testid="hud-record-btn"]'
    ) as HTMLButtonElement;
    await act(async () => {
      hudRecBtn.click();
    });
    await flushUi();

    // Configure touch surface bounding rect to 1:1 576x1440 so clientX/clientY map directly to device pixels
    const touchSurface = container.querySelector(
      '[role="application"]'
    ) as HTMLElement;
    expect(touchSurface).not.toBeNull();
    touchSurface.getBoundingClientRect = () =>
      ({
        left: 0,
        top: 0,
        width: 576,
        height: 1440,
        right: 576,
        bottom: 1440,
        x: 0,
        y: 0,
        toJSON: () => ({}),
      }) as DOMRect;

    const framesBeforeTouch = streamWs!.sentFrames.length;

    // Perform pointer Down at (200, 560) -> Move/Up at (203, 564) -> hypot(3, 4) = 5px < 12px deadzone!
    await act(async () => {
      dispatchPointer(touchSurface, "pointerdown", 200, 560);
      dispatchPointer(touchSurface, "pointermove", 203, 564);
      dispatchPointer(touchSurface, "pointerup", 203, 564);
    });
    await flushUi();

    // Verify zero-delay binary TouchEvent frames were sent immediately over WebSocket
    const newSentFrames = streamWs!.sentFrames.slice(framesBeforeTouch);
    expect(
      newSentFrames.some(
        (f) => decodeFrame(f).header.type === FrameType.TouchEvent
      )
    ).toBe(true);

    // Verify 5px jitter movement recorded a `tap` step (NOT `swipe`!) bound to `com.aerotest.pay:id/btn_confirm_pay`
    const step0TypeSelect = container.querySelector(
      '[aria-label="步骤 1 类型"]'
    ) as HTMLSelectElement;
    expect(step0TypeSelect).not.toBeNull();
    expect(step0TypeSelect.value).toBe("tap");

    const step0SelectorInput = container.querySelector(
      '[aria-label="步骤 1 定位符"]'
    ) as HTMLInputElement;
    expect(step0SelectorInput.value).toBe(
      "com.aerotest.pay:id/btn_confirm_pay"
    );

    // Save recorded steps as TestCase
    const nameInput = container.querySelector(
      '[data-testid="recorder-case-name-input"]'
    ) as HTMLInputElement;
    await act(async () => {
      setNativeInputValue(nameInput, "收银台12px防抖录制用例");
    });

    const saveBtn = container.querySelector(
      '[data-testid="recorder-save-case-btn"]'
    ) as HTMLButtonElement;
    await act(async () => {
      saveBtn.click();
    });
    await flushUi();

    expect(savedCaseBody).not.toBeNull();
    expect(savedCaseBody!["projectId"]).toBe("proj_default");
    expect(savedCaseBody!["name"]).toBe("收银台12px防抖录制用例");
    const savedSteps = savedCaseBody!["steps"] as Array<{
      type: string;
      strategy: string;
      selector: string;
    }>;
    expect(savedSteps).toHaveLength(1);
    expect(savedSteps[0]).toMatchObject({
      type: "tap",
      strategy: "id",
      selector: "com.aerotest.pay:id/btn_confirm_pay",
    });
  });

  it("creates & executes a TestCase in AutomationPage and renders TestRun step timeline with HEALED badge & AI summary", async () => {
    const storedCases: Array<Record<string, unknown>> = [];
    const mockCompletedRun = {
      id: "run_phase2_01",
      workspaceId: "default",
      projectId: "proj_default",
      caseId: "tc_auto_01",
      caseName: "跨端订单提交流程",
      deviceSerial: qinAndroidDevice.serial,
      deviceModel: "Qin 2 Pro",
      status: "PASSED",
      totalSteps: 2,
      passedSteps: 1,
      failedSteps: 0,
      healedSteps: 1,
      aiSummary: "步骤 #2 原定位符失效后通过文本语义指纹「提交订单」自动自愈通过。",
      startedAt: 1000,
      finishedAt: 3400,
      steps: [
        {
          stepId: "s1",
          order: 1,
          name: "点击去结算",
          type: "tap",
          status: "PASS",
          matchedBy: "id",
          durationMs: 142,
        },
        {
          stepId: "s2",
          order: 2,
          name: "点击提交订单",
          type: "tap",
          status: "HEALED",
          matchedBy: "text",
          healingReason: "Resource-ID 变更，降级命中唯一文本节点「提交订单」",
          durationMs: 268,
        },
      ],
    };
    const storedRuns: Array<typeof mockCompletedRun> = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input.toString();
      const method = init?.method ?? "GET";

      if (url.endsWith("/api/v1/auth/mode")) {
        return new Response(
          JSON.stringify({
            mode: "loopback",
            authenticated: true,
            user: {
              id: "local",
              name: "Local Admin",
              role: "admin",
              workspaceId: "default",
            },
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/devices")) {
        return new Response(JSON.stringify({ devices: [qinAndroidDevice] }), {
          status: 200,
        });
      }
      if (url.endsWith("/api/v1/projects")) {
        return new Response(JSON.stringify({ projects: [] }), { status: 200 });
      }
      if (url.includes("/api/v1/elements")) {
        return new Response(JSON.stringify({ elements: [] }), { status: 200 });
      }
      if (url.includes("/api/v1/test-cases") && method === "GET") {
        return new Response(JSON.stringify({ testCases: storedCases }), {
          status: 200,
        });
      }
      if (url.endsWith("/api/v1/test-cases") && method === "POST") {
        const body = JSON.parse(String(init?.body || "{}")) as Record<
          string,
          unknown
        >;
        const created = {
          id: "tc_auto_01",
          workspaceId: "default",
          projectId: "proj_default",
          ...body,
          createdAt: Date.now(),
          updatedAt: Date.now(),
        };
        storedCases.push(created);
        return new Response(JSON.stringify(created), { status: 201 });
      }
      if (url.endsWith("/api/v1/test-cases/tc_auto_01/run") && method === "POST") {
        storedRuns.push(mockCompletedRun);
        return new Response(JSON.stringify({ runs: [mockCompletedRun] }), {
          status: 201,
        });
      }
      if (url.includes("/api/v1/test-runs/run_phase2_01")) {
        return new Response(JSON.stringify(mockCompletedRun), { status: 200 });
      }
      if (url.includes("/api/v1/test-runs")) {
        return new Response(JSON.stringify({ runs: storedRuns }), {
          status: 200,
        });
      }
      return new Response("{}", { status: 200 });
    });

    root = createRoot(container);
    await act(async () => {
      root?.render(<App />);
    });
    await flushUi();

    // Navigate to ActivityRail 「测试工程与套件」 tab
    const navAutoBtn = container.querySelector(
      '[data-testid="rail-nav-automation"]'
    ) as HTMLButtonElement;
    expect(navAutoBtn).not.toBeNull();
    await act(async () => {
      navAutoBtn.click();
    });
    await flushUi();

    // Fill Case Name & Step 1 Selector and click Save
    const caseNameInput = container.querySelector(
      '[data-testid="case-editor-name-input"]'
    ) as HTMLInputElement;
    const selectorInput = container.querySelector(
      '[data-testid="step-selector-input-0"]'
    ) as HTMLInputElement;
    await act(async () => {
      setNativeInputValue(caseNameInput, "跨端订单提交流程");
      setNativeInputValue(selectorInput, "com.aerotest.shop:id/btn_checkout");
    });

    const saveCaseBtn = container.querySelector(
      '[data-testid="save-case-btn"]'
    ) as HTMLButtonElement;
    await act(async () => {
      saveCaseBtn.click();
    });
    await flushUi();

    expect(storedCases).toHaveLength(1);

    // Open multi-device matrix run modal and confirm launch
    const openRunModalBtn = container.querySelector(
      '[data-testid="editor-run-matrix-btn"]'
    ) as HTMLButtonElement;
    expect(openRunModalBtn).not.toBeNull();
    await act(async () => {
      openRunModalBtn.click();
    });
    await flushUi();

    const confirmLaunchBtn = container.querySelector(
      '[data-testid="confirm-launch-run-btn"]'
    ) as HTMLButtonElement;
    expect(confirmLaunchBtn).not.toBeNull();
    await act(async () => {
      confirmLaunchBtn.click();
    });
    await flushUi();

    // Automatically navigated to Execution Reports sub-view showing PASSED run, step timeline & AI summary
    expect(
      container.querySelector('[data-testid="selected-run-status-badge"]')
        ?.textContent
    ).toBe("PASSED");
    expect(
      container.querySelector('[data-testid="run-ai-summary-card"]')
        ?.textContent
    ).toContain("自动自愈通过");
    expect(
      container.querySelector('[data-testid="run-step-row-1"]')?.textContent
    ).toContain("142 ms");
    expect(
      container.querySelector('[data-testid="run-step-row-2"]')?.textContent
    ).toContain("HEALED");
  });

  it("inspects WebView targets with JS evaluation and dispatches 1-to-N semantic sync clicks across followers", async () => {
    let dispatchedSyncBody: Record<string, unknown> | null = null;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input.toString();
      const method = init?.method ?? "GET";

      if (url.endsWith("/api/v1/auth/mode")) {
        return new Response(
          JSON.stringify({
            mode: "loopback",
            authenticated: true,
            user: {
              id: "local",
              name: "Local Admin",
              role: "admin",
              workspaceId: "default",
            },
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/devices")) {
        return new Response(
          JSON.stringify({ devices: [qinAndroidDevice, iphoneIOSDevice] }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/sessions") && method === "POST") {
        return new Response(
          JSON.stringify({
            sessionId: "ses_wv_sync",
            leaseId: "lease_wv_1",
            device: qinAndroidDevice,
            quality: { maxSize: 720, bitRate: 3_000_000, maxFps: 60 },
            qualityPreset: "hd",
          }),
          { status: 201 }
        );
      }
      if (url.includes("/webviews/eval") && method === "POST") {
        return new Response(
          JSON.stringify({
            result: "AeroShop 收银台 H5",
            type: "string",
            isError: false,
          }),
          { status: 200 }
        );
      }
      if (url.includes("/webviews")) {
        return new Response(
          JSON.stringify({
            targets: [
              {
                id: "PAGE_H5_1",
                socketName: "webview_devtools_remote_8812",
                packageName: "com.aerotest.shop",
                type: "page",
                title: "AeroShop Checkout",
                url: "https://shop.aerotest.local/checkout",
                inspectable: true,
              },
            ],
          }),
          { status: 200 }
        );
      }
      if (url.includes("/ui-hierarchy")) {
        return new Response(
          JSON.stringify({
            serial: qinAndroidDevice.serial,
            width: 576,
            height: 1440,
            dumpSource: "uiautomator",
            capturedAt: Date.now(),
            root: {
              id: "0",
              index: 0,
              className: "FrameLayout",
              packageName: "com.aerotest.shop",
              resourceId: "com.aerotest.shop:id/btn_buy",
              text: "立即购买",
              contentDesc: "",
              checkable: false,
              checked: false,
              clickable: true,
              enabled: true,
              focusable: true,
              scrollable: false,
              selected: false,
              bounds: { left: 0, top: 0, right: 576, bottom: 1440 },
              locators: {
                byId: "com.aerotest.shop:id/btn_buy",
                xpath: "//FrameLayout[1]",
                semanticFingerprint: "FrameLayout#btn_buy(立即购买)",
              },
            },
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/sync-groups") && method === "POST") {
        return new Response(
          JSON.stringify({
            id: "sync_grp_1",
            workspaceId: "default",
            ownerUserId: "local",
            masterSerial: qinAndroidDevice.serial,
            followerSerials: [iphoneIOSDevice.serial],
            coordinateFallback: true,
            createdAt: Date.now(),
          }),
          { status: 201 }
        );
      }
      if (url.endsWith("/api/v1/sync-groups/sync_grp_1/dispatch") && method === "POST") {
        dispatchedSyncBody = JSON.parse(String(init?.body || "{}")) as Record<
          string,
          unknown
        >;
        return new Response(
          JSON.stringify({
            outcomes: [
              {
                serial: iphoneIOSDevice.serial,
                ok: true,
                matchedBy: "resourceIdTail",
                clickedX: 375,
                clickedY: 667,
                latencyMs: 38,
              },
            ],
          }),
          { status: 200 }
        );
      }
      return new Response("{}", { status: 200 });
    });

    root = createRoot(container);
    await act(async () => {
      root?.render(<App />);
    });
    await flushUi();

    // Switch to Device Hub via ActivityRail, then enter Remote Studio
    const hubNavBtn2 = container.querySelector(
      '[data-testid="rail-nav-hub"]'
    ) as HTMLButtonElement;
    await act(async () => {
      hubNavBtn2.click();
    });
    await flushUi();

    const connectBtns = Array.from(
      container.querySelectorAll("button")
    ).filter((b) => b.textContent?.includes("立即远控"));
    await act(async () => {
      connectBtns[0]!.click();
    });
    await flushUi();

    const streamWs = FakePhase2WebSocket.instances.find((ws) =>
      ws.url.includes("/api/v1/sessions/ses_wv_sync/stream")
    );
    await act(async () => {
      streamWs!.emitOpen();
      streamWs!.emitBinary(
        encodeTestScreenMeta({
          rotation: 0,
          codedWidth: 576,
          codedHeight: 1440,
          physicalWidth: 576,
          physicalHeight: 1440,
        })
      );
    });
    await flushUi();

    // 1. Switch to WebView tab -> verify discovered target & JS evaluation
    const wvTabBtn = Array.from(container.querySelectorAll("button")).find(
      (b) => b.textContent?.trim() === "WebView"
    ) as HTMLButtonElement;
    await act(async () => {
      wvTabBtn.click();
    });
    await flushUi();

    expect(container.textContent).toContain("AeroShop Checkout");
    const runJsBtn = Array.from(container.querySelectorAll("button")).find(
      (b) => b.textContent?.trim() === "页面标题"
    ) as HTMLButtonElement;
    await act(async () => {
      runJsBtn.click();
    });
    await flushUi();
    expect(container.textContent).toContain("AeroShop 收银台 H5");

    // 2. Switch to 1控N同步 tab -> select iPhone 6s follower -> start sync -> tap screen -> verify `#id 精准命中`
    const syncTabBtn = Array.from(container.querySelectorAll("button")).find(
      (b) => b.textContent?.trim() === "1控N同步"
    ) as HTMLButtonElement;
    await act(async () => {
      syncTabBtn.click();
    });
    await flushUi();

    const followerCheckbox = Array.from(
      container.querySelectorAll('input[type="checkbox"]')
    ).find((cb) =>
      cb.closest("label")?.textContent?.includes(iphoneIOSDevice.serial)
    ) as HTMLInputElement;
    expect(followerCheckbox).toBeDefined();
    await act(async () => {
      followerCheckbox.click();
    });

    const startSyncBtn = container.querySelector(
      '[data-testid="start-sync-group-btn"]'
    ) as HTMLButtonElement;
    await act(async () => {
      startSyncBtn.click();
    });
    await flushUi();

    const touchSurface = container.querySelector(
      '[role="application"]'
    ) as HTMLElement;
    touchSurface.getBoundingClientRect = () =>
      ({
        left: 0,
        top: 0,
        width: 576,
        height: 1440,
        right: 576,
        bottom: 1440,
        x: 0,
        y: 0,
        toJSON: () => ({}),
      }) as DOMRect;

    await act(async () => {
      dispatchPointer(touchSurface, "pointerdown", 288, 720);
      dispatchPointer(touchSurface, "pointerup", 288, 720);
    });
    await flushUi();

    expect(dispatchedSyncBody).not.toBeNull();
    expect(dispatchedSyncBody!["action"]).toBe("tap");
    expect(container.textContent).toContain("#id 精准命中");
    expect(container.textContent).toContain("38ms");
  });
});
