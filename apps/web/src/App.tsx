import type {
  DeviceSnapshot,
  HarnessPreset,
  HarnessSession,
} from "@aerotest/protocol";
import { Loader2 } from "lucide-react";
import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { formatDeviceDisplayName } from "./components/DeviceCard";
import { StudioShell } from "./components/shell/StudioShell";
import { ExtensionsAndEnterprisePage } from "./features/extensions/ExtensionsAndEnterprisePage";
import { WorkbenchPage } from "./features/workbench/WorkbenchPage";
import {
  ApiError,
  type CreateSessionResponse,
  createSession,
  listExternalMCPConnectors,
  listHarnessPresets,
  listPlugins,
} from "./lib/api";
import { AuthPage } from "./pages/AuthPage";
import { AutomationPage } from "./pages/AutomationPage";
import { DeviceHubPage } from "./pages/DeviceHubPage";
import { RemoteStudioPage } from "./pages/RemoteStudioPage";
import { useAuthStore } from "./stores/authStore";
import { selectOrderedDevices, useDeviceStore } from "./stores/deviceStore";
import {
  type StudioNavView,
  useNavigationStore,
} from "./stores/navigationStore";
import { useWorkspaceStore } from "./stores/workspaceStore";

export const App: React.FC = () => {
  const {
    mode,
    authenticated,
    initialized,
    loading: authLoading,
    user,
    initialize,
    logout,
  } = useAuthStore();

  const {
    devices: devicesMap,
    wsConnected,
    loadDevices,
    connectEvents,
    disconnect,
    reset,
  } = useDeviceStore();

  const devices = useMemo(
    () => selectOrderedDevices(devicesMap, "", "ALL", "ALL"),
    [devicesMap]
  );

  const activeWorkspaceId = useWorkspaceStore((s) => s.workspaceId);
  const workspaces = useWorkspaceStore((s) => s.workspaces);
  const activeView = useNavigationStore((s) => s.activeView);
  const selectView = useNavigationStore((s) => s.selectView);
  const syncWithWorkspaceDefault = useNavigationStore(
    (s) => s.syncWithWorkspaceDefault
  );

  const [activeSession, setActiveSession] =
    useState<CreateSessionResponse | null>(null);
  const [connectingSerial, setConnectingSerial] = useState<string | null>(null);
  const [connectError, setConnectError] = useState<string | null>(null);
  const [approvalPromptDevice, setApprovalPromptDevice] =
    useState<DeviceSnapshot | null>(null);

  // Workbench & Shell cross-cutting state
  const [presets, setPresets] = useState<HarnessPreset[]>([]);
  const [pendingPreset, setPendingPreset] = useState<HarnessPreset | null>(
    null
  );
  const [focusedSerial, setFocusedSerial] = useState<string | null>(null);
  const [activeHarnessSession, setActiveHarnessSession] =
    useState<HarnessSession | null>(null);
  const [mcpConnectorCount, setMcpConnectorCount] = useState<number>(0);
  const [enabledPluginCount, setEnabledPluginCount] = useState<number>(0);

  const previousNonRemoteViewRef = useRef<StudioNavView>("workbench");

  useEffect(() => {
    if (activeView !== "remote") {
      previousNonRemoteViewRef.current = activeView;
    }
  }, [activeView]);

  useEffect(() => {
    void initialize();
  }, [initialize]);

  // Sync default entry view with workspace defaultEntryMode when no personal preference is saved
  useEffect(() => {
    if (!authenticated) {
      return;
    }
    const activeWs = workspaces.find((w) => w.id === activeWorkspaceId);
    if (activeWs?.defaultEntryMode) {
      syncWithWorkspaceDefault(activeWs.defaultEntryMode);
    }
  }, [
    authenticated,
    activeWorkspaceId,
    workspaces,
    syncWithWorkspaceDefault,
  ]);

  useEffect(() => {
    if (!authenticated) {
      setActiveSession(null);
      setActiveHarnessSession(null);
      disconnect();
      return;
    }
    void loadDevices();
    connectEvents();
    return () => {
      disconnect();
    };
  }, [
    authenticated,
    activeWorkspaceId,
    loadDevices,
    connectEvents,
    disconnect,
  ]);

  // Load summary telemetry for StatusBar & CommandPalette
  useEffect(() => {
    if (!authenticated) {
      return;
    }
    let cancelled = false;
    void Promise.allSettled([
      listHarnessPresets(),
      listPlugins(),
      listExternalMCPConnectors(),
    ]).then(([presetsRes, pluginsRes, mcpRes]) => {
      if (cancelled) {
        return;
      }
      if (presetsRes.status === "fulfilled") {
        setPresets(presetsRes.value);
      }
      if (pluginsRes.status === "fulfilled") {
        setEnabledPluginCount(
          pluginsRes.value.plugins.filter((p) => p.enabled).length
        );
      }
      if (mcpRes.status === "fulfilled") {
        setMcpConnectorCount(
          mcpRes.value.connectors.filter((c) => c.enabled).length
        );
      }
    });
    return () => {
      cancelled = true;
    };
  }, [authenticated, activeWorkspaceId]);

  const handleStartRemote = useCallback(
    async (device: DeviceSnapshot, takeover: boolean) => {
      setConnectingSerial(device.serial);
      setConnectError(null);
      setFocusedSerial(device.serial);
      try {
        const created = await createSession({
          serial: device.serial,
          qualityPreset: "hd",
          takeover,
        });
        setActiveSession(created);
        selectView("remote", false);
      } catch (err) {
        if (err instanceof ApiError && err.code === "APPROVAL_REQUIRED") {
          setApprovalPromptDevice(device);
          setConnectError(
            `设备 ${formatDeviceDisplayName(device)} 需完成借用审批后方可远控，请在弹窗中提交借用申请`
          );
        } else if (err instanceof ApiError && err.code === "DEVICE_BUSY") {
          setConnectError(
            `设备 ${formatDeviceDisplayName(device)} 正在被 ${
              err.ownerName || "其他成员"
            } 使用中`
          );
        } else if (err instanceof Error) {
          setConnectError(err.message);
        } else {
          setConnectError("启动远控会话失败，请检查设备 USB 连接状态");
        }
        void loadDevices();
      } finally {
        setConnectingSerial(null);
      }
    },
    [loadDevices, selectView]
  );

  const handleExitRemote = useCallback(() => {
    setActiveSession(null);
    const fallbackView =
      previousNonRemoteViewRef.current === "remote"
        ? "workbench"
        : previousNonRemoteViewRef.current;
    selectView(fallbackView, false);
    void loadDevices();
  }, [loadDevices, selectView]);

  const handleSelectView = useCallback(
    (view: StudioNavView) => {
      if (view === "remote" && !activeSession) {
        const idleDevices = devices.filter((d) => d.state === "IDLE");
        const target =
          idleDevices.find((d) => d.serial === focusedSerial) ??
          idleDevices[0] ??
          null;
        if (target) {
          void handleStartRemote(target, false);
        } else {
          setConnectError(
            "当前暂无空闲在线真机可进入远控精调台，请先在设备矩阵中检查设备状态"
          );
        }
      }
    },
    [activeSession, devices, focusedSerial, handleStartRemote]
  );

  const handleSelectDeviceFromPalette = useCallback(
    (device: DeviceSnapshot) => {
      setFocusedSerial(device.serial);
      selectView("workbench", true);
    },
    [selectView]
  );

  const handleRunPresetFromPalette = useCallback(
    (preset: HarnessPreset) => {
      setPendingPreset(preset);
      selectView("workbench", true);
    },
    [selectView]
  );

  const handleLogout = useCallback(async () => {
    setActiveSession(null);
    setActiveHarnessSession(null);
    reset();
    useWorkspaceStore.getState().reset();
    await logout();
  }, [logout, reset]);

  const activeDeviceLabel = activeSession
    ? `${
        activeSession.device.alias ||
        formatDeviceDisplayName(activeSession.device)
      } (${activeSession.device.serial})`
    : null;

  const renderMainContent = () => {
    if (!initialized && authLoading) {
      return (
        <div className="flex h-full flex-col items-center justify-center gap-3">
          <Loader2 className="h-6 w-6 animate-spin text-[var(--brand-primary)]" />
          <span className="text-xs font-medium text-[var(--text-muted)]">
            正在初始化 AeroTest Precision Studio...
          </span>
        </div>
      );
    }

    if (!authenticated) {
      return (
        <div className="h-full overflow-y-auto">
          <AuthPage />
        </div>
      );
    }

    if (activeView === "remote") {
      if (activeSession) {
        return (
          <div className="h-full overflow-hidden">
            <RemoteStudioPage
              activeSession={activeSession}
              currentUser={user}
              onExit={handleExitRemote}
            />
          </div>
        );
      }
      return (
        <div className="h-full overflow-y-auto">
          <DeviceHubPage
            currentUser={user}
            connectingSerial={connectingSerial}
            connectError={connectError}
            approvalPromptDevice={approvalPromptDevice}
            onClearApprovalPrompt={() => setApprovalPromptDevice(null)}
            onDismissError={() => setConnectError(null)}
            onStartRemote={(dev, takeover) =>
              void handleStartRemote(dev, takeover)
            }
          />
        </div>
      );
    }

    if (activeView === "hub") {
      return (
        <div className="h-full overflow-y-auto">
          <DeviceHubPage
            currentUser={user}
            connectingSerial={connectingSerial}
            connectError={connectError}
            approvalPromptDevice={approvalPromptDevice}
            onClearApprovalPrompt={() => setApprovalPromptDevice(null)}
            onDismissError={() => setConnectError(null)}
            onStartRemote={(dev, takeover) =>
              void handleStartRemote(dev, takeover)
            }
          />
        </div>
      );
    }

    if (activeView === "automation") {
      return (
        <div className="h-full overflow-y-auto">
          <AutomationPage currentUser={user} />
        </div>
      );
    }

    if (activeView === "extensions") {
      return (
        <ExtensionsAndEnterprisePage
          currentUser={user}
          onPluginsChanged={setEnabledPluginCount}
          onConnectorsChanged={setMcpConnectorCount}
        />
      );
    }

    return (
      <WorkbenchPage
        devices={devices}
        focusedSerial={focusedSerial}
        pendingPreset={pendingPreset}
        onConsumePendingPreset={() => setPendingPreset(null)}
        onPresetsLoaded={setPresets}
        onActiveSessionChange={setActiveHarnessSession}
        onOpenFullRemote={(dev) => void handleStartRemote(dev, false)}
        onNavigateToHub={() => selectView("hub", true)}
      />
    );
  };

  return (
    <StudioShell
      version="v0.3.0"
      authMode={mode}
      authenticated={authenticated}
      user={user}
      wsConnected={wsConnected}
      devices={devices}
      presets={presets}
      activeDeviceLabel={activeDeviceLabel}
      activeHarnessSession={activeHarnessSession}
      mcpConnectorCount={mcpConnectorCount}
      enabledPluginCount={enabledPluginCount}
      onSelectView={handleSelectView}
      onSelectDevice={handleSelectDeviceFromPalette}
      onRunPreset={handleRunPresetFromPalette}
      onBackFromRemote={activeSession ? handleExitRemote : undefined}
      onLogout={mode === "password" ? () => void handleLogout() : undefined}
    >
      {renderMainContent()}
    </StudioShell>
  );
};

export default App;
