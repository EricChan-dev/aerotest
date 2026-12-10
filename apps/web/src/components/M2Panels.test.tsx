import type { UIHierarchyResult } from "@aerotest/protocol";
import React, { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { setAccessToken, setCachedAuthMode } from "../lib/api";
import { RemoteStudioPage } from "../pages/RemoteStudioPage";
import { AppsPanel } from "./AppsPanel";
import {
  BottomDebugDock,
  MAX_LOGCAT_LINES,
  parseLogcatLine,
} from "./BottomDebugDock";
import {
  hitTestUINode,
  InspectorOverlay,
  mapBoundsToStage,
} from "./InspectorOverlay";
import { UIInspectorPanel } from "./UIInspectorPanel";

(
  globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

class MockStreamWebSocket {
  static instances: MockStreamWebSocket[] = [];

  readonly url: string;
  binaryType: BinaryType = "blob";
  readyState = 0;
  sentPayloads: (string | ArrayBufferLike | Blob | ArrayBufferView)[] = [];
  closeCalls = 0;

  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;

  constructor(url: string) {
    this.url = url;
    MockStreamWebSocket.instances.push(this);
  }

  send(data: string | ArrayBufferLike | Blob | ArrayBufferView): void {
    this.sentPayloads.push(data);
  }

  close(): void {
    this.closeCalls += 1;
    this.readyState = 3;
  }

  emitOpen(): void {
    this.readyState = 1;
    this.onopen?.(new Event("open"));
  }

  emitBinary(bytes: Uint8Array): void {
    const copy = new Uint8Array(bytes.byteLength);
    copy.set(bytes);
    this.onmessage?.({ data: copy.buffer } as MessageEvent);
  }
}

async function flushAsync(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await new Promise((r) => setTimeout(r, 0));
  });
}

const SAMPLE_HIERARCHY: UIHierarchyResult = {
  serial: "Qin2Pro1911000823",
  windowTitle: "com.aerotest.demo/.LoginActivity",
  width: 576,
  height: 1440,
  dumpSource: "uiautomator",
  capturedAt: 1700000000000,
  root: {
    id: "0",
    index: 0,
    className: "android.widget.FrameLayout",
    packageName: "com.aerotest.demo",
    resourceId: "android:id/content",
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
      byId: "android:id/content",
      xpath: "//android.widget.FrameLayout[@resource-id='android:id/content']",
      semanticFingerprint: "FrameLayout#content",
    },
    children: [
      {
        id: "0.0",
        index: 0,
        className: "android.widget.LinearLayout",
        packageName: "com.aerotest.demo",
        resourceId: "com.aerotest.demo:id/login_card",
        text: "",
        contentDesc: "",
        checkable: false,
        checked: false,
        clickable: false,
        enabled: true,
        focusable: false,
        scrollable: false,
        selected: false,
        bounds: { left: 36, top: 300, right: 540, bottom: 900 },
        locators: {
          byId: "com.aerotest.demo:id/login_card",
          xpath: "//*[@resource-id='com.aerotest.demo:id/login_card']",
          semanticFingerprint: "LinearLayout#login_card",
        },
        children: [
          {
            id: "0.0.1",
            index: 1,
            className: "android.widget.Button",
            packageName: "com.aerotest.demo",
            resourceId: "com.aerotest.demo:id/btn_submit",
            text: "立即登录",
            contentDesc: "登录提交按钮",
            checkable: false,
            checked: false,
            clickable: true,
            enabled: true,
            focusable: true,
            scrollable: false,
            selected: false,
            bounds: { left: 72, top: 640, right: 504, bottom: 736 },
            locators: {
              byId: "com.aerotest.demo:id/btn_submit",
              byAccessibilityId: "登录提交按钮",
              byText: "立即登录",
              xpath:
                "//android.widget.Button[@resource-id='com.aerotest.demo:id/btn_submit']",
              semanticFingerprint: "Button#btn_submit[立即登录]",
            },
            children: [
              // Identical-bounds decorative ripple overlay must NOT shadow clickable parent Button
              {
                id: "0.0.1.0",
                index: 0,
                className: "android.view.View",
                packageName: "com.aerotest.demo",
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
                bounds: { left: 72, top: 640, right: 504, bottom: 736 },
                locators: {
                  xpath: "//android.view.View[1]",
                  semanticFingerprint: "View",
                },
              },
            ],
          },
        ],
      },
    ],
  },
};

describe("M2 Studio Panels: AppsPanel, UIInspector + Overlay, BottomDebugDock", () => {
  let container: HTMLDivElement;
  let root: Root | null = null;
  const OriginalWebSocket = globalThis.WebSocket;
  const OriginalXHR = globalThis.XMLHttpRequest;

  beforeEach(() => {
    MockStreamWebSocket.instances = [];
    globalThis.WebSocket = MockStreamWebSocket as unknown as typeof WebSocket;
    setAccessToken(null);
    setCachedAuthMode("loopback");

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
    container.remove();
    globalThis.WebSocket = OriginalWebSocket;
    globalThis.XMLHttpRequest = OriginalXHR;
    vi.restoreAllMocks();
  });

  it("AppsPanel lists apps, launches/stops/uninstalls packages, and uploads APK with progress", async () => {
    const calls: string[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input.toString();
      const method = init?.method ?? "GET";
      calls.push(`${method} ${url}`);

      if (url.includes("/apps?includeSystem=false")) {
        return new Response(
          JSON.stringify({
            apps: [
              {
                packageName: "com.aerotest.pay",
                versionName: "2.4.0",
                isSystem: false,
                isRunning: true,
              },
            ],
          }),
          { status: 200 }
        );
      }
      if (url.includes("/apps?includeSystem=true")) {
        return new Response(
          JSON.stringify({
            apps: [
              {
                packageName: "com.aerotest.pay",
                versionName: "2.4.0",
                isSystem: false,
                isRunning: true,
              },
              {
                packageName: "com.android.settings",
                isSystem: true,
                isRunning: false,
              },
            ],
          }),
          { status: 200 }
        );
      }
      return new Response(JSON.stringify({ ok: true }), { status: 200 });
    });

    let triggerFinishInstall: (() => void) | null = null;
    class ControlledXHR {
      withCredentials = false;
      status = 200;
      statusText = "OK";
      responseText = '{"ok":true,"fileName":"app-release.apk"}';
      upload: { onprogress: ((ev: ProgressEvent) => void) | null } = {
        onprogress: null,
      };
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      onabort: (() => void) | null = null;

      open(method: string, url: string): void {
        calls.push(`XHR ${method} ${url}`);
      }
      setRequestHeader(): void {}
      send(): void {
        this.upload.onprogress?.({
          lengthComputable: true,
          loaded: 65,
          total: 100,
        } as ProgressEvent);
        triggerFinishInstall = () => this.onload?.();
      }
    }
    globalThis.XMLHttpRequest = ControlledXHR as unknown as typeof XMLHttpRequest;

    await act(async () => {
      root = createRoot(container);
      root.render(<AppsPanel serial="Qin2Pro1911000823" />);
    });
    await flushAsync();

    expect(container.textContent).toContain("com.aerotest.pay");
    expect(container.textContent).toContain("运行中");
    expect(container.textContent).toContain("v2.4.0");

    // Toggle includeSystem checkbox -> system app appears with disabled uninstall button
    const sysCheckbox = container.querySelector(
      'input[type="checkbox"]'
    ) as HTMLInputElement;
    await act(async () => {
      sysCheckbox.click();
    });
    await flushAsync();

    expect(container.textContent).toContain("com.android.settings");
    const sysUninstallBtn = container.querySelector(
      'button[aria-label="卸载 com.android.settings"]'
    ) as HTMLButtonElement;
    expect(sysUninstallBtn.disabled).toBe(true);

    // Launch com.android.settings
    const launchBtn = container.querySelector(
      'button[aria-label="启动 com.android.settings"]'
    ) as HTMLButtonElement;
    await act(async () => {
      launchBtn.click();
    });
    await flushAsync();
    expect(calls).toContain(
      "POST /api/v1/devices/Qin2Pro1911000823/apps/com.android.settings/launch"
    );

    // Upload APK and verify live 65% progress bar before completion
    const fileInput = container.querySelector(
      'input[type="file"]'
    ) as HTMLInputElement;
    const apkFile = new File(["fake-apk"], "app-release.apk", {
      type: "application/vnd.android.package-archive",
    });

    await act(async () => {
      Object.defineProperty(fileInput, "files", {
        value: [apkFile],
        configurable: true,
      });
      fileInput.dispatchEvent(new Event("change", { bubbles: true }));
    });

    expect(container.textContent).toContain("app-release.apk");
    expect(container.textContent).toContain("65%");

    await act(async () => {
      triggerFinishInstall?.();
    });
    await flushAsync();

    expect(container.textContent).toContain("安装成功：app-release.apk");
    expect(calls).toContain(
      "XHR POST /api/v1/devices/Qin2Pro1911000823/apps/install"
    );

    // Two-step uninstall on user app com.aerotest.pay
    const userUninstallBtn = container.querySelector(
      'button[aria-label="卸载 com.aerotest.pay"]'
    ) as HTMLButtonElement;
    await act(async () => {
      userUninstallBtn.click();
    });
    const confirmBtn = Array.from(container.querySelectorAll("button")).find(
      (b) => b.textContent === "确认卸载"
    )!;
    expect(confirmBtn).toBeDefined();
    await act(async () => {
      confirmBtn.click();
    });
    await flushAsync();

    expect(calls).toContain(
      "DELETE /api/v1/devices/Qin2Pro1911000823/apps/com.aerotest.pay"
    );
  });

  it("InspectorOverlay + UIInspectorPanel hit-tests screen coordinates and copies Unique XPath", async () => {
    // 1. Unit verify coordinate mapping (576x1440 -> 288x720 stage = 0.5x scale)
    const mapped = mapBoundsToStage(
      { left: 72, top: 640, right: 504, bottom: 736 },
      576,
      1440,
      288,
      720
    );
    expect(mapped).toEqual({ left: 36, top: 320, width: 216, height: 48 });

    // Hit-test inside button bounds [72..504, 640..736] must return clickable Button (id="0.0.1"),
    // NOT the empty decorative ripple View child with identical bounds!
    const hit = hitTestUINode(SAMPLE_HIERARCHY.root, 200, 680);
    expect(hit?.id).toBe("0.0.1");
    expect(hit?.resourceId).toBe("com.aerotest.demo:id/btn_submit");

    // 2. Render linked InspectorOverlay + UIInspectorPanel harness
    const writeTextSpy = vi.fn(async () => {});
    Object.defineProperty(window, "isSecureContext", {
      value: true,
      configurable: true,
    });
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText: writeTextSpy },
      configurable: true,
    });

    const Harness: React.FC = () => {
      const [hoveredId, setHoveredId] = React.useState<string | null>(null);
      const [selectedId, setSelectedId] = React.useState<string | null>("0");
      const [pickMode, setPickMode] = React.useState(true);
      return (
        <div>
          <div style={{ position: "relative", width: 288, height: 720 }}>
            <InspectorOverlay
              hierarchy={SAMPLE_HIERARCHY}
              stageWidth={288}
              stageHeight={720}
              pickMode={pickMode}
              hoveredNodeId={hoveredId}
              selectedNodeId={selectedId}
              onHoverNode={setHoveredId}
              onSelectNode={setSelectedId}
            />
          </div>
          <UIInspectorPanel
            hierarchy={SAMPLE_HIERARCHY}
            loading={false}
            error={null}
            pickMode={pickMode}
            hoveredNodeId={hoveredId}
            selectedNodeId={selectedId}
            onCapture={() => {}}
            onTogglePickMode={setPickMode}
            onHoverNode={setHoveredId}
            onSelectNode={setSelectedId}
          />
        </div>
      );
    };

    await act(async () => {
      root = createRoot(container);
      root.render(<Harness />);
    });

    expect(container.textContent).toContain("UIA2");
    expect(container.textContent).toContain("4 节点");

    const overlayEl = container.querySelector(
      '[data-testid="ui-inspector-overlay"]'
    ) as HTMLDivElement;
    vi.spyOn(overlayEl, "getBoundingClientRect").mockReturnValue({
      left: 0,
      top: 0,
      width: 288,
      height: 720,
      right: 288,
      bottom: 720,
      x: 0,
      y: 0,
      toJSON: () => ({}),
    });

    // Hover at stage (100, 340) -> maps to device (200, 680) -> hits Button#btn_submit
    await act(async () => {
      overlayEl.dispatchEvent(
        new MouseEvent("mousemove", {
          bubbles: true,
          clientX: 100,
          clientY: 340,
        })
      );
    });
    expect(
      container.querySelector('[data-testid="inspector-hover-box"]')
    ).not.toBeNull();

    // Click at stage (100, 340) -> locks selectedNodeId to "0.0.1"
    await act(async () => {
      overlayEl.dispatchEvent(
        new MouseEvent("click", {
          bubbles: true,
          clientX: 100,
          clientY: 340,
        })
      );
    });

    const selectedTag = container.querySelector(
      '[data-testid="inspector-selected-tag"]'
    );
    expect(selectedTag?.textContent).toContain("Button · 432×96");
    expect(container.textContent).toContain(
      "//android.widget.Button[@resource-id='com.aerotest.demo:id/btn_submit']"
    );

    // Click one-click copy button for Unique XPath
    const copyXpathBtn = container.querySelector(
      'button[aria-label="复制 Unique XPath"]'
    ) as HTMLButtonElement;
    await act(async () => {
      copyXpathBtn.click();
    });
    await flushAsync();

    expect(writeTextSpy).toHaveBeenCalledWith(
      "//android.widget.Button[@resource-id='com.aerotest.demo:id/btn_submit']"
    );
    expect(copyXpathBtn.textContent).toContain("已复制");
  });

  it("BottomDebugDock streams split UTF-8 Logcat chunks capped at 2000 lines, drives ADB Shell history, and closes WS on unmount", async () => {
    expect(
      parseLogcatLine(
        "12-10 23:00:01.123  1000  2000 E AndroidRuntime: Crash",
        1
      ).level
    ).toBe("E");
    expect(
      parseLogcatLine("12-10 23:00:01.124  1000  2000 W System.err: Warn", 2)
        .level
    ).toBe("W");

    vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(JSON.stringify({ ok: true }), { status: 200 })
    );

    await act(async () => {
      root = createRoot(container);
      root.render(<BottomDebugDock serial="Qin2Pro1911000823" />);
    });
    await flushAsync();

    // Strictly lazy: zero WebSockets while dock is collapsed!
    expect(MockStreamWebSocket.instances).toHaveLength(0);

    // Click "实时 Logcat" tab -> expands dock and opens /logcat WS
    const logcatTabBtn = Array.from(container.querySelectorAll("button")).find(
      (b) => b.textContent?.includes("实时 Logcat")
    )!;
    await act(async () => {
      logcatTabBtn.click();
    });
    await flushAsync();

    expect(MockStreamWebSocket.instances).toHaveLength(1);
    const logcatWs = MockStreamWebSocket.instances[0]!;
    expect(logcatWs.url).toContain("/api/v1/devices/Qin2Pro1911000823/logcat");
    expect(logcatWs.binaryType).toBe("arraybuffer");

    // Stream a line containing multi-byte UTF-8 ("支付成功") split right inside a 3-byte UTF-8 rune!
    const enc = new TextEncoder();
    const fullBytes = enc.encode(
      "12-10 23:10:00.001  1234  5678 E PayEngine: 支付成功订单\n"
    );
    const splitAt = fullBytes.length - 7; // right inside multi-byte UTF-8 sequence

    await act(async () => {
      logcatWs.emitOpen();
      logcatWs.emitBinary(fullBytes.slice(0, splitAt));
      logcatWs.emitBinary(fullBytes.slice(splitAt));
    });

    expect(container.textContent).toContain("PayEngine: 支付成功订单");

    // Push 2050 lines and verify ring buffer caps strictly at MAX_LOGCAT_LINES (2000)
    const bulkLines = Array.from(
      { length: 2050 },
      (_, idx) => `12-10 23:10:01.000  111  222 I BulkTag: line-${idx}`
    ).join("\n");
    await act(async () => {
      logcatWs.emitBinary(enc.encode(`${bulkLines}\n`));
    });

    const viewport = container.querySelector(
      '[data-testid="logcat-scroll-viewport"]'
    )!;
    expect(viewport.children.length).toBe(MAX_LOGCAT_LINES);
    expect(viewport.textContent).not.toContain("PayEngine: 支付成功订单");
    expect(viewport.textContent).toContain("line-2049");

    // Switch to "ADB Shell 终端" -> lazily opens /shell WS
    const shellTabBtn = Array.from(container.querySelectorAll("button")).find(
      (b) => b.textContent?.includes("ADB Shell 终端")
    )!;
    await act(async () => {
      shellTabBtn.click();
    });
    await flushAsync();

    expect(MockStreamWebSocket.instances).toHaveLength(2);
    const shellWs = MockStreamWebSocket.instances[1]!;
    expect(shellWs.url).toContain("/api/v1/devices/Qin2Pro1911000823/shell");
    expect(shellWs.binaryType).toBe("arraybuffer");

    await act(async () => {
      shellWs.emitOpen();
    });

    // Click shortcut chip "wm size"
    const wmChip = Array.from(container.querySelectorAll("button")).find(
      (b) => b.textContent === "wm size"
    )!;
    await act(async () => {
      wmChip.click();
    });
    expect(shellWs.sentPayloads).toContain("wm size\n");

    await act(async () => {
      shellWs.emitBinary(enc.encode("Physical size: 576x1440\n"));
    });
    expect(
      container.querySelector('[data-testid="shell-terminal-output"]')
        ?.textContent
    ).toContain("Physical size: 576x1440");

    // Verify ArrowUp recalls command history & Enter sends command + "\n"
    const shellInput = container.querySelector(
      'input[aria-label="ADB Shell 命令输入框"]'
    ) as HTMLInputElement;

    await act(async () => {
      shellInput.dispatchEvent(
        new KeyboardEvent("keydown", { key: "ArrowUp", bubbles: true })
      );
    });
    expect(shellInput.value).toBe("wm size");

    await act(async () => {
      shellInput.dispatchEvent(
        new KeyboardEvent("keydown", { key: "Enter", bubbles: true })
      );
    });
    expect(shellWs.sentPayloads).toEqual(["wm size\n", "wm size\n"]);

    // Unmount -> BOTH WebSockets must close cleanly!
    await act(async () => {
      root?.unmount();
      root = null;
    });
    expect(logcatWs.closeCalls).toBe(1);
    expect(shellWs.closeCalls).toBe(1);
  });

  it("RemoteStudioPage integrates 3 right-panel tabs, wider 440px UI Inspector, BottomDebugDock, and stable session effect", async () => {
    vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => {});
    vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(() => {});

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url.includes("/ui-hierarchy")) {
        return new Response(JSON.stringify(SAMPLE_HIERARCHY), { status: 200 });
      }
      if (url.includes("/apps")) {
        return new Response(JSON.stringify({ apps: [] }), { status: 200 });
      }
      return new Response(JSON.stringify({ ok: true }), { status: 200 });
    });

    const baseDevice = {
      serial: "Qin2Pro1911000823",
      workspaceId: "default",
      agentId: "agent-local",
      alias: "主力测试机",
      brand: "Qin",
      model: "Qin 2 Pro",
      androidVersion: "9",
      sdkInt: 28,
      abi: "arm64-v8a",
      width: 576,
      height: 1440,
      battery: 95,
      state: "BUSY" as const,
      lastOnlineAt: Date.now(),
    };

    const sessionResp = {
      sessionId: "ses_studio_m2",
      leaseId: "lse_1",
      device: baseDevice,
      quality: { maxSize: 720, bitRate: 3_000_000, maxFps: 60 },
      qualityPreset: "hd" as const,
    };

    await act(async () => {
      root = createRoot(container);
      root.render(
        <RemoteStudioPage activeSession={sessionResp} onExit={() => {}} />
      );
    });
    await flushAsync();

    // Only 1 stream WS opened (BottomDebugDock is collapsed so zero debug WSs)
    expect(MockStreamWebSocket.instances).toHaveLength(1);
    expect(MockStreamWebSocket.instances[0]!.url).toContain(
      "/api/v1/sessions/ses_studio_m2/stream"
    );

    // Re-render with a fresh device object reference (same sessionId & qualityPreset)
    // -> must NOT create a second session stream WebSocket!
    await act(async () => {
      root?.render(
        <RemoteStudioPage
          activeSession={{
            ...sessionResp,
            device: { ...baseDevice, battery: 94 },
          }}
          onExit={() => {}}
        />
      );
    });
    await flushAsync();
    expect(MockStreamWebSocket.instances).toHaveLength(1);

    // Verify all 3 right-panel tabs + BottomDebugDock tabs are rendered
    expect(container.textContent).toContain("远控面板");
    expect(container.textContent).toContain("应用管理");
    expect(container.textContent).toContain("UI 检视");
    expect(container.textContent).toContain("实时 Logcat");
    expect(container.textContent).toContain("ADB Shell 终端");

    // Switch to "UI 检视" tab -> right panel widens to w-[440px] and InspectorOverlay mounts
    const rightPanelEl = container.querySelector(
      '[data-testid="studio-right-panel"]'
    )!;
    expect(rightPanelEl.className).toContain("w-80");

    const inspectorTabBtn = Array.from(
      rightPanelEl.querySelectorAll("button")
    ).find((b) => b.textContent?.includes("UI 检视")) as HTMLButtonElement;
    expect(inspectorTabBtn.disabled).toBe(false);

    await act(async () => {
      inspectorTabBtn.click();
    });
    await flushAsync();

    expect(rightPanelEl.className).toContain("w-[440px]");
    expect(
      container.querySelector('[data-testid="ui-inspector-overlay"]')
    ).not.toBeNull();

    // Click "抓取当前控件树" inside RemoteStudioPage
    const captureBtn = Array.from(
      rightPanelEl.querySelectorAll("button")
    ).find((b) => b.textContent?.includes("抓取当前控件树"))!;
    await act(async () => {
      captureBtn.click();
    });
    await flushAsync();

    expect(container.textContent).toContain("btn_submit");
    expect(container.textContent).toContain("立即登录");
  });
});
