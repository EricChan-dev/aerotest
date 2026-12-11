import type {
  DeviceSnapshot,
  ExternalMCPConnector,
  HarnessEvent,
  HarnessPreset,
  HarnessSession,
  InstalledPluginRecord,
  MCPOutboundProfile,
} from "@aerotest/protocol";
import React, { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import { ExtensionsAndEnterprisePage } from "../features/extensions/ExtensionsAndEnterprisePage";
import { WorkbenchPage } from "../features/workbench/WorkbenchPage";
import * as api from "../lib/api";
import { useAuthStore } from "../stores/authStore";
import { useDeviceStore } from "../stores/deviceStore";
import {
  PREFERRED_NAV_STORAGE_KEY,
  resolveInitialNav,
  useNavigationStore,
} from "../stores/navigationStore";
import { useThemeStore } from "../stores/themeStore";
import { useWorkspaceStore } from "../stores/workspaceStore";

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
}

function setNativeSelectValue(el: HTMLSelectElement, value: string): void {
  const setter = Object.getOwnPropertyDescriptor(
    HTMLSelectElement.prototype,
    "value"
  )?.set;
  setter?.call(el, value);
  el.dispatchEvent(new Event("change", { bubbles: true }));
}

const DEVICE_A: DeviceSnapshot = {
  serial: "PIXEL-9-PRO-001",
  workspaceId: "default",
  agentId: "agent-local",
  alias: "主力测试机 Pixel 9",
  brand: "Google",
  model: "Pixel 9 Pro",
  androidVersion: "15",
  sdkInt: 35,
  abi: "arm64-v8a",
  width: 1280,
  height: 2856,
  battery: 88,
  state: "IDLE",
  lastOnlineAt: Date.now(),
};

const DEVICE_B: DeviceSnapshot = {
  serial: "XIAOMI-15-002",
  workspaceId: "default",
  agentId: "agent-local",
  alias: "对比副机 Xiaomi 15",
  brand: "Xiaomi",
  model: "Xiaomi 15",
  androidVersion: "15",
  sdkInt: 35,
  abi: "arm64-v8a",
  width: 1200,
  height: 2670,
  battery: 92,
  state: "IDLE",
  lastOnlineAt: Date.now(),
};

class FakeEventsWebSocket {
  readonly url: string;
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;

  constructor(url: string) {
    this.url = url;
  }
  send(): void {}
  close(): void {}
}

describe("AeroTest v0.3.0 Workbench, Extensions/MCP & 3-Tier Navigation", () => {
  let container: HTMLDivElement;
  let root: Root | null = null;
  const OriginalWebSocket = globalThis.WebSocket;

  beforeEach(() => {
    globalThis.WebSocket = FakeEventsWebSocket as unknown as typeof WebSocket;
    window.localStorage.removeItem(PREFERRED_NAV_STORAGE_KEY);
    window.localStorage.removeItem("aerotest_theme_v3");
    window.localStorage.removeItem("aerotest_workbench_split_px");
    useThemeStore.getState().setTheme("light");
    useWorkspaceStore.getState().reset();
    useDeviceStore.getState().reset();
    useNavigationStore.setState({
      activeView: "workbench",
      hasExplicitUserPreference: false,
      commandPaletteOpen: false,
    });
    useAuthStore.setState({
      mode: "loopback",
      setupRequired: false,
      authenticated: true,
      user: {
        id: "usr_1",
        name: "Local Dev",
        role: "admin",
        workspaceId: "default",
      },
      initialized: true,
      loading: false,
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
    container.remove();
    globalThis.WebSocket = OriginalWebSocket;
    vi.restoreAllMocks();
  });

  it("defaults to Paper Light theme and toggles to Dark Mode cleanly", () => {
    expect(useThemeStore.getState().theme).toBe("light");
    expect(document.documentElement.classList.contains("dark")).toBe(false);

    useThemeStore.getState().toggleTheme();
    expect(useThemeStore.getState().theme).toBe("dark");
    expect(document.documentElement.classList.contains("dark")).toBe(true);
    expect(window.localStorage.getItem("aerotest_theme_v3")).toBe("dark");
  });

  it("enforces 3-tier default entry routing (personal > workspace default > workbench fallback)", async () => {
    // Tier 3 fallback
    expect(resolveInitialNav(undefined)).toBe("workbench");

    // Tier 2: workspace defaultEntryMode: "hub" respected when no personal preference is saved
    expect(resolveInitialNav("hub")).toBe("hub");

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url.endsWith("/api/v1/auth/mode")) {
        return new Response(
          JSON.stringify({
            mode: "loopback",
            authenticated: true,
            user: {
              id: "local",
              name: "Local Dev",
              role: "admin",
              workspaceId: "ws_farm",
            },
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/ee/workspaces")) {
        return new Response(
          JSON.stringify({
            workspaces: [
              {
                id: "ws_farm",
                name: "真机云测空间",
                plan: "enterprise",
                defaultEntryMode: "hub",
                maxConcurrentRuns: 8,
                monthlyAiCredits: 5000,
                usedAiCredits: 0,
                usedDeviceMinutes: 0,
                createdAt: 0,
              },
            ],
            activeWorkspaceId: "ws_farm",
            role: "admin",
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/devices")) {
        return new Response(JSON.stringify({ devices: [DEVICE_A] }), {
          status: 200,
        });
      }
      if (url.endsWith("/api/v1/harness/presets")) {
        return new Response(JSON.stringify({ presets: [] }), { status: 200 });
      }
      if (url.endsWith("/api/v1/plugins")) {
        return new Response(
          JSON.stringify({ plugins: [], allowScriptPlugins: false }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/mcp/connectors")) {
        return new Response(
          JSON.stringify({ connectors: [], allowStdio: false }),
          { status: 200 }
        );
      }
      return new Response(JSON.stringify({}), { status: 200 });
    });

    await act(async () => {
      root = createRoot(container);
      root.render(<App />);
    });
    await flushAsync();

    // Workspace defaultEntryMode "hub" should be active
    expect(useNavigationStore.getState().activeView).toBe("hub");

    // Tier 1: personal preference overrides workspace default
    window.localStorage.setItem(PREFERRED_NAV_STORAGE_KEY, "extensions");
    expect(resolveInitialNav("hub")).toBe("extensions");
  });

  it("WorkbenchPage runs presets, receives live SSE steps, handles WAITING_HUMAN takeover, mid-run Steer, 2x2 Wall, and exports regression case", async () => {
    const mockPresets: HarnessPreset[] = [
      {
        id: "smoke-login",
        title: "核心登录冒烟巡检",
        description: "检查应用启动与登录页交互",
        prompt: "打开应用并验证登录流程",
        suggestedMaxSteps: 12,
      },
      {
        id: "pay-plugin-preset",
        title: "风控支付核验",
        description: "来自支付插件",
        prompt: "验证支付收银台金额",
        suggestedMaxSteps: 16,
        sourcePluginId: "payment-guard",
      },
    ];

    const initialSession: HarnessSession = {
      id: "hs_1001",
      workspaceId: "default",
      primarySerial: DEVICE_A.serial,
      presetId: "smoke-login",
      goal: "打开应用并验证登录流程",
      status: "RUNNING",
      maxSteps: 12,
      currentStep: 0,
      plannerMode: "llm",
      messages: [],
      steps: [],
      startedAt: Date.now(),
      updatedAt: Date.now(),
    };

    let emitSseEvent: ((ev: HarnessEvent) => void) | null = null;

    vi.spyOn(api, "listHarnessPresets").mockResolvedValue(mockPresets);
    vi.spyOn(api, "listHarnessSessions").mockResolvedValue([]);
    const startSpy = vi
      .spyOn(api, "startHarnessSession")
      .mockResolvedValue(initialSession);
    const subscribeSpy = vi
      .spyOn(api, "subscribeHarnessEvents")
      .mockImplementation((_id, handlers) => {
        emitSseEvent = handlers.onEvent;
        return vi.fn();
      });
    const steerSpy = vi
      .spyOn(api, "steerHarnessSession")
      .mockImplementation(async (_id, instruction) => ({
        ...initialSession,
        status: "RUNNING",
        currentStep: 1,
        messages: [
          { role: "steer", content: instruction, timestamp: Date.now() },
        ],
        steps: [
          {
            index: 1,
            phase: "act",
            thought: "点击登录按钮",
            toolName: "tap",
            toolSource: "device",
            status: "ok",
            startedAt: Date.now(),
            durationMs: 210,
          },
        ],
      }));
    const resumeSpy = vi
      .spyOn(api, "resumeHarnessSession")
      .mockResolvedValue({
        ...initialSession,
        status: "RUNNING",
        waitReason: undefined,
        currentStep: 2,
        steps: [
          {
            index: 1,
            phase: "act",
            thought: "点击登录按钮",
            toolName: "tap",
            toolSource: "device",
            status: "ok",
            startedAt: Date.now(),
            durationMs: 210,
          },
        ],
      });
    const exportSpy = vi
      .spyOn(api, "exportHarnessSessionToCase")
      .mockResolvedValue({
        testCase: {
          id: "tc_exported_1",
          workspaceId: "default",
          projectId: "proj_1",
          name: "AI固化-核心登录冒烟",
          description: "由 AI Workbench 导出",
          platform: "android",
          steps: [],
          createdAt: Date.now(),
          updatedAt: Date.now(),
        },
        session: {
          ...initialSession,
          status: "COMPLETED",
          exportedCaseId: "tc_exported_1",
          currentStep: 2,
          steps: [
            {
              index: 1,
              phase: "act",
              thought: "点击登录按钮",
              toolName: "tap",
              toolSource: "device",
              status: "ok",
              startedAt: Date.now(),
              durationMs: 210,
            },
          ],
        },
      });

    await act(async () => {
      root = createRoot(container);
      root.render(
        <WorkbenchPage
          devices={[DEVICE_A, DEVICE_B]}
          onOpenFullRemote={vi.fn()}
          onNavigateToHub={vi.fn()}
        />
      );
    });
    await flushAsync();

    // Presets render (including plugin badge)
    expect(container.textContent).toContain("核心登录冒烟巡检");
    expect(container.textContent).toContain("风控支付核验");
    expect(container.textContent).toContain("payment-guard");

    // Click preset and start session
    const presetBtn = container.querySelector(
      '[data-testid="harness-preset-smoke-login"]'
    ) as HTMLButtonElement;
    await act(async () => {
      presetBtn.click();
    });
    const startBtn = container.querySelector(
      '[data-testid="harness-start-submit"]'
    ) as HTMLButtonElement;
    await act(async () => {
      startBtn.click();
    });
    await flushAsync();

    expect(startSpy).toHaveBeenCalledWith(
      expect.objectContaining({
        primarySerial: DEVICE_A.serial,
        presetId: "smoke-login",
        goal: "打开应用并验证登录流程",
        maxSteps: 12,
      })
    );
    expect(subscribeSpy).toHaveBeenCalledWith("hs_1001", expect.any(Object));
    expect(emitSseEvent).not.toBeNull();

    // Emit SSE step update
    await act(async () => {
      emitSseEvent?.({
        seq: 1,
        type: "step.completed",
        timestamp: Date.now(),
        step: {
          index: 1,
          phase: "act",
          thought: "点击登录按钮",
          toolName: "tap",
          toolSource: "device",
          status: "ok",
          startedAt: Date.now(),
          durationMs: 210,
        },
      });
    });

    expect(container.textContent).toContain("点击登录按钮");
    expect(container.textContent).toContain("210ms");

    // Mid-run Steer
    const steerInput = container.querySelector(
      '[data-testid="harness-steer-input"]'
    ) as HTMLTextAreaElement;
    expect(steerInput).not.toBeNull();
    await act(async () => {
      setNativeInputValue(steerInput, "先跳过新手引导弹窗");
    });
    const steerBtn = container.querySelector(
      '[data-testid="harness-steer-submit"]'
    ) as HTMLButtonElement;
    await act(async () => {
      steerBtn.click();
    });
    await flushAsync();

    expect(steerSpy).toHaveBeenCalledWith("hs_1001", "先跳过新手引导弹窗", true);

    // Emit WAITING_HUMAN state -> amber banner appears -> resume button invokes resumeHarnessSession
    await act(async () => {
      emitSseEvent?.({
        seq: 2,
        type: "session.waiting_human",
        timestamp: Date.now(),
        session: {
          ...initialSession,
          status: "WAITING_HUMAN",
          waitReason: "检测到短信验证码，请人工输入后继续",
          currentStep: 1,
          steps: [
            {
              index: 1,
              phase: "act",
              thought: "点击登录按钮",
              toolName: "tap",
              toolSource: "device",
              status: "ok",
              startedAt: Date.now(),
              durationMs: 210,
            },
          ],
        },
      });
    });

    expect(
      container.querySelector('[data-testid="waiting-human-banner"]')
    ).not.toBeNull();
    expect(container.textContent).toContain("检测到短信验证码，请人工输入后继续");

    const resumeBtn = container.querySelector(
      '[data-testid="resume-human-takeover-btn"]'
    ) as HTMLButtonElement;
    await act(async () => {
      resumeBtn.click();
    });
    await flushAsync();
    expect(resumeSpy).toHaveBeenCalledWith("hs_1001");

    // Toggle 2x2 Multi-Device Wall
    const wallBtn = container.querySelector(
      '[data-testid="stage-mode-wall"]'
    ) as HTMLButtonElement;
    await act(async () => {
      wallBtn.click();
    });
    expect(
      container.querySelector('[data-testid="multi-device-wall-grid"]')
    ).not.toBeNull();
    expect(
      container.querySelector(`[data-testid="wall-tile-${DEVICE_A.serial}"]`)
    ).not.toBeNull();
    expect(
      container.querySelector(`[data-testid="wall-tile-${DEVICE_B.serial}"]`)
    ).not.toBeNull();

    // Export regression case
    const exportBtn = container.querySelector(
      '[data-testid="harness-export-case-btn"]'
    ) as HTMLButtonElement;
    expect(exportBtn).not.toBeNull();
    await act(async () => {
      exportBtn.click();
    });
    await flushAsync();

    expect(exportSpy).toHaveBeenCalledWith("hs_1001");
    expect(container.textContent).toContain("已固化用例: AI固化-核心登录冒烟");
  });

  it("ExtensionsAndEnterprisePage manages plugins, outbound/inbound MCP, and workspace defaultEntryMode", async () => {
    const pluginA: InstalledPluginRecord = {
      workspaceId: "default",
      pluginId: "feishu-alert",
      source: "store",
      enabled: true,
      manifest: {
        id: "feishu-alert",
        name: "飞书告警通知插件",
        version: "1.2.0",
        kind: "webhook-tool",
        description: "发送回归失败告警到飞书群",
        enabled: true,
        exposeToMcp: true,
        tools: [
          {
            name: "send_card",
            description: "发送飞书卡片",
          },
        ],
      },
      installedAt: Date.now(),
      updatedAt: Date.now(),
    };

    const newPlugin: InstalledPluginRecord = {
      workspaceId: "default",
      pluginId: "custom-smoke",
      source: "store",
      enabled: true,
      manifest: {
        id: "custom-smoke",
        name: "自定义冒烟插件",
        version: "0.1.0",
        kind: "preset-skill",
        enabled: true,
        exposeToMcp: false,
      },
      installedAt: Date.now(),
      updatedAt: Date.now(),
    };

    const initialProfile: MCPOutboundProfile = {
      workspaceId: "default",
      mode: "standard",
      exposePluginTools: true,
      updatedAt: Date.now(),
    };

    const createdConnector: ExternalMCPConnector = {
      id: "conn_jira_1",
      workspaceId: "default",
      name: "jira-mcp",
      enabled: true,
      transport: "http",
      endpointUrl: "https://jira-mcp.internal/rpc",
      timeoutMs: 15000,
      cachedTools: [],
      createdAt: Date.now(),
      updatedAt: Date.now(),
    };

    vi.spyOn(api, "listPlugins").mockResolvedValue({
      plugins: [pluginA],
      allowScriptPlugins: false,
    });
    const togglePluginSpy = vi
      .spyOn(api, "setPluginEnabled")
      .mockResolvedValue({ ...pluginA, enabled: false });
    const installPluginSpy = vi
      .spyOn(api, "installPluginManifest")
      .mockResolvedValue(newPlugin);

    vi.spyOn(api, "getMCPOutboundProfile").mockResolvedValue(initialProfile);
    const updateProfileSpy = vi
      .spyOn(api, "updateMCPOutboundProfile")
      .mockResolvedValue({
        ...initialProfile,
        mode: "readonly",
      });
    vi.spyOn(api, "listExternalMCPConnectors").mockResolvedValue({
      connectors: [],
      allowStdio: false,
    });
    const createConnSpy = vi
      .spyOn(api, "createExternalMCPConnector")
      .mockResolvedValue(createdConnector);
    const syncConnSpy = vi
      .spyOn(api, "syncExternalMCPConnector")
      .mockResolvedValue({
        ...createdConnector,
        cachedTools: [
          { name: "create_issue", description: "Create Jira issue" },
        ],
      });

    const updatePrefsSpy = vi
      .spyOn(api, "updateWorkspacePreferences")
      .mockResolvedValue({
        id: "default",
        name: "默认工作区",
        plan: "community",
        defaultEntryMode: "hub",
        maxConcurrentRuns: 4,
        monthlyAiCredits: 1000,
        usedAiCredits: 0,
        usedDeviceMinutes: 0,
        createdAt: 0,
      });

    // Silence EnterpriseCloudPage background fetches when switching to enterprise tab
    vi.spyOn(api, "listWorkspaces").mockResolvedValue({
      workspaces: useWorkspaceStore.getState().workspaces,
      activeWorkspaceId: "default",
      role: "admin",
    });
    vi.spyOn(api, "listWorkspaceMembers").mockResolvedValue([]);
    vi.spyOn(api, "listApprovals").mockResolvedValue({
      approvals: [],
      requireBorrowApproval: false,
    });
    vi.spyOn(api, "getSSOConfig").mockResolvedValue({
      workspaceId: "default",
      enabled: false,
      protocol: "oidc",
      issuerUrl: "",
      clientId: "",
      hasClientSecret: false,
      allowedDomains: [],
      defaultRole: "qa_engineer",
      updatedAt: 0,
    });
    vi.spyOn(api, "getWatermarkPolicy").mockResolvedValue({
      workspaceId: "default",
      enabled: false,
      showUsername: true,
      showIp: false,
      showTimestamp: true,
      customText: "",
      opacity: 0.12,
    });
    vi.spyOn(api, "listAuditLogs").mockResolvedValue([]);
    vi.spyOn(api, "getBillingUsage").mockResolvedValue({
      id: "default",
      workspaceId: "default",
      name: "默认工作区",
      plan: "community",
      maxConcurrentRuns: 4,
      monthlyAiCredits: 1000,
      usedAiCredits: 0,
      remainingAiCredits: 1000,
      usedDeviceMinutes: 0,
      usedDeviceSeconds: 0,
      requireBorrowApproval: false,
      createdAt: 0,
    });

    await act(async () => {
      root = createRoot(container);
      root.render(
        <ExtensionsAndEnterprisePage
          currentUser={{
            id: "usr_1",
            name: "Admin",
            role: "admin",
            workspaceId: "default",
          }}
        />
      );
    });
    await flushAsync();

    // 1. Plugin Registry Tab: list, toggle, install
    expect(container.textContent).toContain("飞书告警通知插件");
    expect(container.textContent).toContain("脚本插件已禁用（多租户安全模式）");

    const toggleBtn = container.querySelector(
      '[data-testid="plugin-toggle-feishu-alert"]'
    ) as HTMLButtonElement;
    await act(async () => {
      toggleBtn.click();
    });
    await flushAsync();
    expect(togglePluginSpy).toHaveBeenCalledWith("feishu-alert", false);

    const openImportBtn = container.querySelector(
      '[data-testid="plugins-toggle-import-btn"]'
    ) as HTMLButtonElement;
    await act(async () => {
      openImportBtn.click();
    });
    const manifestArea = container.querySelector(
      '[data-testid="plugin-manifest-textarea"]'
    ) as HTMLTextAreaElement;
    await act(async () => {
      setNativeInputValue(manifestArea, "id: custom-smoke\nname: 自定义冒烟插件");
    });
    const installBtn = container.querySelector(
      '[data-testid="plugin-install-submit-btn"]'
    ) as HTMLButtonElement;
    await act(async () => {
      installBtn.click();
    });
    await flushAsync();
    expect(installPluginSpy).toHaveBeenCalled();
    expect(container.textContent).toContain("自定义冒烟插件");

    // 2. Bidirectional MCP Tab: outbound profile save + inbound connector create & sync
    const mcpTabBtn = container.querySelector(
      '[data-testid="extensions-tab-mcp"]'
    ) as HTMLButtonElement;
    await act(async () => {
      mcpTabBtn.click();
    });
    await flushAsync();

    const readonlyBtn = container.querySelector(
      '[data-testid="mcp-profile-mode-readonly"]'
    ) as HTMLButtonElement;
    await act(async () => {
      readonlyBtn.click();
    });
    const saveProfileBtn = container.querySelector(
      '[data-testid="mcp-save-profile-btn"]'
    ) as HTMLButtonElement;
    await act(async () => {
      saveProfileBtn.click();
    });
    await flushAsync();
    expect(updateProfileSpy).toHaveBeenCalledWith(
      expect.objectContaining({ mode: "readonly" })
    );

    const addConnBtn = container.querySelector(
      '[data-testid="mcp-add-connector-btn"]'
    ) as HTMLButtonElement;
    await act(async () => {
      addConnBtn.click();
    });
    const nameInput = container.querySelector(
      '[data-testid="mcp-connector-name-input"]'
    ) as HTMLInputElement;
    const endpointInput = container.querySelector(
      '[data-testid="mcp-connector-endpoint-input"]'
    ) as HTMLInputElement;
    await act(async () => {
      setNativeInputValue(nameInput, "jira-mcp");
      setNativeInputValue(endpointInput, "https://jira-mcp.internal/rpc");
    });
    const submitConnBtn = container.querySelector(
      '[data-testid="mcp-connector-submit-btn"]'
    ) as HTMLButtonElement;
    await act(async () => {
      submitConnBtn.click();
    });
    await flushAsync();
    expect(createConnSpy).toHaveBeenCalledWith(
      expect.objectContaining({
        name: "jira-mcp",
        transport: "http",
        endpointUrl: "https://jira-mcp.internal/rpc",
      })
    );

    const syncBtn = container.querySelector(
      '[data-testid="mcp-sync-btn-conn_jira_1"]'
    ) as HTMLButtonElement;
    await act(async () => {
      syncBtn.click();
    });
    await flushAsync();
    expect(syncConnSpy).toHaveBeenCalledWith("conn_jira_1");
    expect(container.textContent).toContain("ext_jira_mcp__create_issue");

    // 3. Enterprise Tab: Workspace defaultEntryMode save
    const eeTabBtn = container.querySelector(
      '[data-testid="extensions-tab-enterprise"]'
    ) as HTMLButtonElement;
    await act(async () => {
      eeTabBtn.click();
    });
    await flushAsync();

    const entrySelect = container.querySelector(
      '[data-testid="workspace-default-entry-select"]'
    ) as HTMLSelectElement;
    await act(async () => {
      setNativeSelectValue(entrySelect, "hub");
    });
    const saveEntryBtn = container.querySelector(
      '[data-testid="workspace-save-entry-btn"]'
    ) as HTMLButtonElement;
    await act(async () => {
      saveEntryBtn.click();
    });
    await flushAsync();

    expect(updatePrefsSpy).toHaveBeenCalledWith("default", {
      defaultEntryMode: "hub",
    });
    expect(
      useWorkspaceStore.getState().workspaces.find((w) => w.id === "default")
        ?.defaultEntryMode
    ).toBe("hub");
    expect(container.textContent).toContain("已保存组织默认首屏视图：hub");
  });
});
