import React, { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type {
  AerotestDesktopBridge,
  DesktopConfig,
  SidecarLogEntry,
  SidecarStatus,
} from "../types/desktop";
import { HeaderBar } from "./HeaderBar";

(
  globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

async function flushAsync(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await new Promise((r) => setTimeout(r, 0));
  });
}

describe("HeaderBar + DesktopHostModal integration", () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
    delete window.aerotestDesktop;
  });

  afterEach(async () => {
    await act(async () => {
      root.unmount();
    });
    container.remove();
    delete window.aerotestDesktop;
  });

  it("hides the desktop engine pill in standard web browser mode", async () => {
    await act(async () => {
      root.render(
        <HeaderBar
          authMode="loopback"
          authenticated={true}
          user={null}
          wsConnected={true}
        />
      );
    });
    await flushAsync();

    expect(
      container.querySelector('[data-testid="desktop-engine-pill"]')
    ).toBeNull();
  });

  it("renders '桌面引擎 · 已就绪' pill when window.aerotestDesktop is injected, switches modes, and filters live sidecar logs", async () => {
    let currentConfig: DesktopConfig = {
      mode: "local",
      localPort: 18080,
      remoteServerUrl: "http://127.0.0.1:8080",
      agentToken: "",
      nodeName: "Mac-Studio-QA",
    };

    let currentStatus: SidecarStatus = {
      state: "running",
      mode: "local",
      pid: 42420,
      activePort: 18080,
      targetWebUrl: "http://127.0.0.1:18080",
      lanUrls: [],
      binaryPath: "/Applications/AeroTest.app/Contents/Resources/bin/aerotest-server",
      startedAt: Date.now(),
      lastError: null,
      logFilePath: "/Users/qa/Library/Application Support/AeroTest/logs/sidecar.log",
    };

    let logListener: ((entry: SidecarLogEntry) => void) | null = null;
    const initialLogs: SidecarLogEntry[] = [
      {
        seq: 1,
        ts: 1765363200000,
        stream: "stdout",
        text: "level=INFO msg=\"aerotest-server listening\" addr=127.0.0.1:18080",
      },
      {
        seq: 2,
        ts: 1765363201000,
        stream: "system",
        text: "Sidecar ready in [local] mode",
      },
    ];

    const updateConfigAndRestart = vi.fn(
      async (partial: Partial<DesktopConfig>): Promise<SidecarStatus> => {
        currentConfig = { ...currentConfig, ...partial };
        currentStatus = {
          ...currentStatus,
          mode: currentConfig.mode,
          activePort:
            currentConfig.mode === "cluster_agent"
              ? null
              : currentConfig.localPort,
          targetWebUrl:
            currentConfig.mode === "cluster_agent"
              ? currentConfig.remoteServerUrl
              : `http://127.0.0.1:${currentConfig.localPort}`,
          lanUrls:
            currentConfig.mode === "lan_share"
              ? [`http://192.168.1.88:${currentConfig.localPort}`]
              : [],
        };
        return currentStatus;
      }
    );
    const restartSidecar = vi.fn(async () => currentStatus);

    const mockBridge: AerotestDesktopBridge = {
      isDesktop: true,
      platform: "darwin",
      getStatus: vi.fn(async () => currentStatus),
      getConfig: vi.fn(async () => currentConfig),
      updateConfigAndRestart,
      restartSidecar,
      getLogs: vi.fn(async () => initialLogs),
      clearLogs: vi.fn(async () => undefined),
      onStatusChange: () => () => undefined,
      onLogLine: (cb) => {
        logListener = cb;
        return () => {
          logListener = null;
        };
      },
    };
    window.aerotestDesktop = mockBridge;

    await act(async () => {
      root.render(
        <HeaderBar
          authMode="loopback"
          authenticated={true}
          user={null}
          wsConnected={true}
        />
      );
    });
    await flushAsync();

    const pill = container.querySelector(
      '[data-testid="desktop-engine-pill"]'
    ) as HTMLButtonElement | null;
    expect(pill).not.toBeNull();
    expect(pill?.textContent).toContain("桌面引擎 · 已就绪");

    // Open modal
    await act(async () => {
      pill?.click();
    });
    await flushAsync();

    const modal = document.querySelector('[data-testid="desktop-host-modal"]');
    expect(modal).not.toBeNull();
    expect(modal?.textContent).toContain("PID 42420");
    expect(modal?.textContent).toContain("aerotest-server listening");

    // Stream a new live log line and filter by keyword
    await act(async () => {
      logListener?.({
        seq: 3,
        ts: 1765363202000,
        stream: "stderr",
        text: "usb_device_attached serial=Qin2Pro1911000823",
      });
    });

    const filterInput = document.querySelector(
      '[data-testid="desktop-log-filter"]'
    ) as HTMLInputElement;
    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(
        window.HTMLInputElement.prototype,
        "value"
      )?.set;
      setter?.call(filterInput, "Qin2Pro");
      filterInput.dispatchEvent(new Event("input", { bubbles: true }));
      filterInput.dispatchEvent(new Event("change", { bubbles: true }));
    });

    const viewport = document.querySelector(
      '[data-testid="desktop-log-viewport"]'
    );
    expect(viewport?.textContent).toContain("Qin2Pro1911000823");
    expect(viewport?.textContent).not.toContain("aerotest-server listening");

    // Switch to cluster_agent mode and apply hot restart
    const clusterBtn = document.querySelector(
      '[data-testid="desktop-mode-cluster_agent"]'
    ) as HTMLButtonElement;
    await act(async () => {
      clusterBtn.click();
    });

    const serverInput = document.querySelector(
      '[data-testid="desktop-input-server-url"]'
    ) as HTMLInputElement;
    const tokenInput = document.querySelector(
      '[data-testid="desktop-input-agent-token"]'
    ) as HTMLInputElement;

    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(
        window.HTMLInputElement.prototype,
        "value"
      )?.set;
      setter?.call(serverInput, "http://10.0.10.20:8080");
      serverInput.dispatchEvent(new Event("input", { bubbles: true }));
      setter?.call(tokenInput, "secret-corp-token");
      tokenInput.dispatchEvent(new Event("input", { bubbles: true }));
    });

    const applyBtn = document.querySelector(
      '[data-testid="desktop-btn-apply"]'
    ) as HTMLButtonElement;
    await act(async () => {
      applyBtn.click();
    });
    await flushAsync();

    expect(updateConfigAndRestart).toHaveBeenCalledWith({
      mode: "cluster_agent",
      localPort: 18080,
      remoteServerUrl: "http://10.0.10.20:8080",
      agentToken: "secret-corp-token",
      nodeName: "Mac-Studio-QA",
    });

    const restartBtn = document.querySelector(
      '[data-testid="desktop-btn-restart"]'
    ) as HTMLButtonElement;
    await act(async () => {
      restartBtn.click();
    });
    await flushAsync();
    expect(restartSidecar).toHaveBeenCalledTimes(1);
  });
});
