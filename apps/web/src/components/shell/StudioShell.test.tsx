import type { DeviceSnapshot, HarnessPreset } from "@aerotest/protocol";
import React, { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  PREFERRED_NAV_STORAGE_KEY,
  resolveInitialNav,
  useNavigationStore,
} from "../../stores/navigationStore";
import {
  readInitialTheme,
  THEME_STORAGE_KEY,
  useThemeStore,
} from "../../stores/themeStore";
import { StudioShell } from "./StudioShell";

(
  globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mockDevices: DeviceSnapshot[] = [
  {
    serial: "PIXEL-9-PRO-001",
    workspaceId: "default",
    agentId: "local-embedded",
    alias: "测试主力机",
    platform: "android",
    connectionType: "usb",
    brand: "Google",
    model: "Pixel 9 Pro",
    androidVersion: "15",
    sdkInt: 35,
    abi: "arm64-v8a",
    width: 1080,
    height: 2400,
    battery: 92,
    state: "IDLE",
    lastOnlineAt: Date.now(),
  },
  {
    serial: "OFFLINE-DEV-002",
    workspaceId: "default",
    agentId: "local-embedded",
    alias: "",
    platform: "android",
    connectionType: "usb",
    brand: "Generic",
    model: "Old Phone",
    androidVersion: "11",
    sdkInt: 30,
    abi: "arm64-v8a",
    width: 1080,
    height: 1920,
    battery: 0,
    state: "OFFLINE",
    lastOnlineAt: Date.now() - 60_000,
  },
];

const mockPresets: HarnessPreset[] = [
  {
    id: "preset_smoke",
    title: "新包安装冒烟",
    description: "安装最新安装包并执行核心登录链路检查",
    prompt: "安装应用并完成登录冒烟",
    category: "smoke",
    suggestedMaxSteps: 12,
  },
];

function setNativeInputValue(input: HTMLInputElement, value: string): void {
  const valueSetter = Object.getOwnPropertyDescriptor(
    window.HTMLInputElement.prototype,
    "value"
  )?.set;
  valueSetter?.call(input, value);
  input.dispatchEvent(new Event("input", { bubbles: true }));
}

describe("Precision Studio Theme, NavigationStore & StudioShell", () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    window.localStorage.clear();
    document.documentElement.classList.remove("dark");
    useThemeStore.setState({ theme: "light" });
    useNavigationStore.setState({
      activeView: "workbench",
      hasExplicitUserPreference: false,
      commandPaletteOpen: false,
    });
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
  });

  afterEach(async () => {
    await act(async () => {
      root.unmount();
    });
    container.remove();
    vi.restoreAllMocks();
  });

  it("defaults to Paper Light theme even when OS prefers-color-scheme is dark", () => {
    const matchMediaSpy = vi.fn().mockImplementation((query: string) => ({
      matches: query === "(prefers-color-scheme: dark)",
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    }));
    vi.stubGlobal("matchMedia", matchMediaSpy);

    window.localStorage.removeItem(THEME_STORAGE_KEY);
    expect(readInitialTheme()).toBe("light");
    expect(useThemeStore.getState().theme).toBe("light");
    expect(document.documentElement.classList.contains("dark")).toBe(false);

    // Explicit dark preference is respected when persisted
    useThemeStore.getState().setTheme("dark");
    expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe("dark");
    expect(readInitialTheme()).toBe("dark");
    expect(document.documentElement.classList.contains("dark")).toBe(true);
  });

  it("resolves 3-tier entry mode: personal preference > workspace default > workbench", () => {
    // Tier 3: fallback to workbench when nothing is set
    expect(resolveInitialNav()).toBe("workbench");
    expect(resolveInitialNav("")).toBe("workbench");

    // Tier 2: workspace defaultEntryMode applies when no personal preference exists
    expect(resolveInitialNav("hub")).toBe("hub");
    useNavigationStore.getState().syncWithWorkspaceDefault("hub");
    expect(useNavigationStore.getState().activeView).toBe("hub");

    // Tier 1: personal preference overrides workspace defaultEntryMode
    useNavigationStore.getState().selectView("automation", true);
    expect(window.localStorage.getItem(PREFERRED_NAV_STORAGE_KEY)).toBe(
      "automation"
    );
    expect(resolveInitialNav("hub")).toBe("automation");

    // Subsequent workspace sync must NOT override explicit user preference
    useNavigationStore.getState().syncWithWorkspaceDefault("extensions");
    expect(useNavigationStore.getState().activeView).toBe("automation");

    // Clearing user preference falls back to workspace default
    useNavigationStore.getState().clearUserPreference("extensions");
    expect(window.localStorage.getItem(PREFERRED_NAV_STORAGE_KEY)).toBeNull();
    expect(useNavigationStore.getState().activeView).toBe("extensions");
  });

  it("opens CommandPalette on ⌘K, filters items, and dispatches view/device/preset actions", async () => {
    const onSelectView = vi.fn();
    const onSelectDevice = vi.fn();
    const onRunPreset = vi.fn();

    await act(async () => {
      root.render(
        <StudioShell
          version="v0.3.0"
          authMode="loopback"
          authenticated={false}
          user={null}
          wsConnected={true}
          devices={mockDevices}
          presets={mockPresets}
          onSelectView={onSelectView}
          onSelectDevice={onSelectDevice}
          onRunPreset={onRunPreset}
        >
          <div data-testid="shell-body">Main Stage</div>
        </StudioShell>
      );
    });

    expect(container.querySelector('[data-testid="studio-shell"]')).not.toBeNull();
    expect(container.textContent).toContain("在线真机 1 台");
    expect(
      container.querySelector('[data-testid="command-palette-backdrop"]')
    ).toBeNull();

    // Open CommandPalette with Cmd+K
    await act(async () => {
      window.dispatchEvent(
        new KeyboardEvent("keydown", { key: "k", metaKey: true, bubbles: true })
      );
    });

    const input1 = container.querySelector<HTMLInputElement>(
      '[data-testid="command-palette-input"]'
    );
    expect(input1).not.toBeNull();

    // Filter to Hub view and dispatch via Enter
    await act(async () => {
      setNativeInputValue(input1!, "设备矩阵");
    });
    await act(async () => {
      input1!.dispatchEvent(
        new KeyboardEvent("keydown", { key: "Enter", bubbles: true })
      );
    });
    expect(onSelectView).toHaveBeenCalledWith("hub");
    expect(useNavigationStore.getState().activeView).toBe("hub");
    expect(
      container.querySelector('[data-testid="command-palette-backdrop"]')
    ).toBeNull();

    // Re-open with Ctrl+K, filter to online device and click
    await act(async () => {
      window.dispatchEvent(
        new KeyboardEvent("keydown", { key: "k", ctrlKey: true, bubbles: true })
      );
    });
    const input2 = container.querySelector<HTMLInputElement>(
      '[data-testid="command-palette-input"]'
    );
    expect(input2).not.toBeNull();
    await act(async () => {
      setNativeInputValue(input2!, "测试主力机");
    });
    const devBtn = container.querySelector<HTMLButtonElement>(
      '[data-testid="cmd-item-dev-PIXEL-9-PRO-001"]'
    );
    expect(devBtn).not.toBeNull();
    await act(async () => {
      devBtn!.click();
    });
    expect(onSelectDevice).toHaveBeenCalledWith(mockDevices[0]);

    // Re-open via TopContextBar trigger button, filter to preset and run via Enter
    const cmdkTrigger = container.querySelector<HTMLButtonElement>(
      '[data-testid="topbar-cmdk-trigger"]'
    );
    expect(cmdkTrigger).not.toBeNull();
    await act(async () => {
      cmdkTrigger!.click();
    });
    const input3 = container.querySelector<HTMLInputElement>(
      '[data-testid="command-palette-input"]'
    );
    expect(input3).not.toBeNull();
    await act(async () => {
      setNativeInputValue(input3!, "新包安装冒烟");
    });
    await act(async () => {
      input3!.dispatchEvent(
        new KeyboardEvent("keydown", { key: "Enter", bubbles: true })
      );
    });
    expect(onRunPreset).toHaveBeenCalledWith(mockPresets[0]);
  });
});
