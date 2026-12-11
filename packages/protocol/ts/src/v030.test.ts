import { describe, expect, it } from "vitest";
import {
  DEFAULT_PROJECT_ID,
  type ExternalMCPConnector,
  type ExternalMCPTransport,
  type ExternalToolSummary,
  type HarnessEvent,
  type HarnessMessage,
  type HarnessPreset,
  type HarnessSession,
  type HarnessSessionStatus,
  type HarnessStep,
  type InstalledPluginRecord,
  type MCPOutboundProfile,
  type MCPProfileMode,
  type PluginHookEvent,
  type PluginHookSpec,
  type PluginKind,
  type PluginManifest,
  type PluginPresetSpec,
  type PluginToolSpec,
  type WorkspaceEntryMode,
  type WorkspaceInfo,
  normalizeMCPProfileMode,
  normalizeWorkspaceEntryMode,
} from "./index";

describe("v0.3.0 TypeScript protocol helpers & contracts", () => {
  it("normalizes workspace entry modes with workbench fallback", () => {
    expect(normalizeWorkspaceEntryMode()).toBe("workbench");
    expect(normalizeWorkspaceEntryMode(null)).toBe("workbench");
    expect(normalizeWorkspaceEntryMode("")).toBe("workbench");
    expect(normalizeWorkspaceEntryMode("   ")).toBe("workbench");
    expect(normalizeWorkspaceEntryMode("workbench")).toBe("workbench");
    expect(normalizeWorkspaceEntryMode("  WORKBENCH ")).toBe("workbench");
    expect(normalizeWorkspaceEntryMode("hub")).toBe("hub");
    expect(normalizeWorkspaceEntryMode("  HuB\t")).toBe("hub");
    expect(normalizeWorkspaceEntryMode("automation")).toBe("automation");
    expect(normalizeWorkspaceEntryMode("AUTOMATION")).toBe("automation");
    expect(normalizeWorkspaceEntryMode("extensions")).toBe("extensions");
    expect(normalizeWorkspaceEntryMode(" Extensions ")).toBe("extensions");
    expect(normalizeWorkspaceEntryMode("unknown_tab")).toBe("workbench");
  });

  it("normalizes outbound MCP profile modes with standard fallback", () => {
    expect(normalizeMCPProfileMode()).toBe("standard");
    expect(normalizeMCPProfileMode(null)).toBe("standard");
    expect(normalizeMCPProfileMode("")).toBe("standard");
    expect(normalizeMCPProfileMode("readonly")).toBe("readonly");
    expect(normalizeMCPProfileMode("  READONLY ")).toBe("readonly");
    expect(normalizeMCPProfileMode("standard")).toBe("standard");
    expect(normalizeMCPProfileMode("full")).toBe("full");
    expect(normalizeMCPProfileMode(" FuLl ")).toBe("full");
    expect(normalizeMCPProfileMode("custom")).toBe("custom");
    expect(normalizeMCPProfileMode("CUSTOM")).toBe("custom");
    expect(normalizeMCPProfileMode("legacy")).toBe("standard");
  });

  it("type-checks v0.3.0 WorkspaceInfo, MCP, Plugin, and Agentic Harness contracts", () => {
    const entryMode: WorkspaceEntryMode = "hub";
    const ws: WorkspaceInfo = {
      id: "default",
      name: "Default",
      plan: "enterprise",
      defaultEntryMode: entryMode,
      maxConcurrentRuns: 8,
      monthlyAiCredits: 1000,
      usedAiCredits: 10,
      usedDeviceMinutes: 5,
      createdAt: 1700000000000,
    };

    const mcpMode: MCPProfileMode = "custom";
    const profile: MCPOutboundProfile = {
      workspaceId: ws.id,
      mode: mcpMode,
      allowedTools: ["list_devices", "dump_ui"],
      exposePluginTools: true,
      updatedAt: 1700000100000,
    };

    const transport: ExternalMCPTransport = "http";
    const extTool: ExternalToolSummary = {
      name: "create_issue",
      description: "Create Jira issue",
      inputSchema: { type: "object" },
    };
    const connector: ExternalMCPConnector = {
      id: "conn_1",
      workspaceId: ws.id,
      name: "Jira Connector",
      description: "Inbound Jira MCP",
      enabled: true,
      transport,
      endpointUrl: "https://mcp.example.internal/sse",
      headers: { Authorization: "Bearer tok" },
      command: "npx",
      args: ["-y", "jira-mcp"],
      env: { JIRA_ENV: "prod" },
      timeoutMs: 10000,
      cachedTools: [extTool],
      lastSyncAt: 1700000105000,
      lastError: "",
      createdAt: 1700000100000,
      updatedAt: 1700000105000,
    };

    const kind: PluginKind = "script-runner";
    const hookEvent: PluginHookEvent = "onCrashDetected";
    const presetSpec: PluginPresetSpec = {
      id: "preset_1",
      title: "Smoke Walk",
      prompt: "Walk main tabs",
      category: "smoke",
      suggestedMaxSteps: 12,
    };
    const toolSpec: PluginToolSpec = {
      name: "collect_logs",
      description: "Collect logs",
      runtime: "python3",
      scriptPath: "scripts/collect.py",
    };
    const hookSpec: PluginHookSpec = {
      event: hookEvent,
      runtime: "bash",
      scriptPath: "hooks/crash.sh",
    };
    const manifest: PluginManifest = {
      id: "crash-collector",
      name: "Crash Collector",
      version: "0.3.0",
      author: "AeroTest",
      kind,
      description: "Crash diagnostics plugin",
      enabled: true,
      exposeToMcp: true,
      systemPromptSnippet: "Check logcat on crash.",
      presets: [presetSpec],
      tools: [toolSpec],
      hooks: [hookSpec],
    };
    const installed: InstalledPluginRecord = {
      workspaceId: ws.id,
      pluginId: manifest.id,
      source: "disk",
      dirPath: "plugins/crash-collector",
      enabled: true,
      manifest,
      installedAt: 1700000200000,
      updatedAt: 1700000200000,
    };

    const status: HarnessSessionStatus = "WAITING_HUMAN";
    const preset: HarnessPreset = {
      id: "preset_1",
      title: "Smoke Walk",
      prompt: "Walk main tabs",
      suggestedMaxSteps: 12,
      sourcePluginId: installed.pluginId,
    };
    const msg: HarnessMessage = {
      role: "user",
      content: "Continue after login",
      timestamp: 1700000300000,
    };
    const step: HarnessStep = {
      index: 1,
      phase: "act",
      thought: "Tap login",
      toolName: "tap_element",
      toolSource: "builtin",
      toolInput: { text: "Login" },
      toolOutput: "ok",
      status: "PASS",
      startedAt: 1700000301000,
      durationMs: 250,
    };
    const session: HarnessSession = {
      id: "hs_1",
      workspaceId: ws.id,
      projectId: DEFAULT_PROJECT_ID,
      primarySerial: "PIXEL_8",
      secondarySerials: ["IPHONE_15"],
      presetId: preset.id,
      goal: preset.prompt,
      status,
      waitReason: "2FA required",
      maxSteps: 15,
      currentStep: 1,
      plannerMode: "llm",
      messages: [msg],
      steps: [step],
      startedAt: 1700000300000,
      updatedAt: 1700000302000,
    };
    const ev: HarnessEvent = {
      seq: 1,
      type: "session.waiting_human",
      timestamp: 1700000302000,
      session,
      step,
      message: "Waiting for human",
    };

    expect(profile.mode).toBe("custom");
    expect(connector.cachedTools?.[0]?.name).toBe("create_issue");
    expect(installed.manifest.kind).toBe("script-runner");
    expect(ev.session?.status).toBe("WAITING_HUMAN");
  });
});
