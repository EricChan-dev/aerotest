import type { DeviceSnapshot } from "@aerotest/protocol";
import { Loader2 } from "lucide-react";
import React, { useCallback, useEffect, useState } from "react";
import { formatDeviceDisplayName } from "./components/DeviceCard";
import { HeaderBar, type TopWorkspaceNav } from "./components/HeaderBar";
import {
  ApiError,
  type CreateSessionResponse,
  createSession,
} from "./lib/api";
import { AuthPage } from "./pages/AuthPage";
import { AutomationPage } from "./pages/AutomationPage";
import { DeviceHubPage } from "./pages/DeviceHubPage";
import { EnterpriseCloudPage } from "./pages/EnterpriseCloudPage";
import { RemoteStudioPage } from "./pages/RemoteStudioPage";
import { useAuthStore } from "./stores/authStore";
import { useDeviceStore } from "./stores/deviceStore";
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

  const { wsConnected, loadDevices, connectEvents, disconnect, reset } =
    useDeviceStore();
  const activeWorkspaceId = useWorkspaceStore((s) => s.workspaceId);

  const [activeSession, setActiveSession] =
    useState<CreateSessionResponse | null>(null);
  const [activeNav, setActiveNav] = useState<TopWorkspaceNav>("hub");
  const [connectingSerial, setConnectingSerial] = useState<string | null>(null);
  const [connectError, setConnectError] = useState<string | null>(null);
  const [approvalPromptDevice, setApprovalPromptDevice] =
    useState<DeviceSnapshot | null>(null);

  useEffect(() => {
    void initialize();
  }, [initialize]);

  useEffect(() => {
    if (!authenticated) {
      setActiveSession(null);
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

  const handleStartRemote = useCallback(
    async (device: DeviceSnapshot, takeover: boolean) => {
      setConnectingSerial(device.serial);
      setConnectError(null);
      try {
        const created = await createSession({
          serial: device.serial,
          qualityPreset: "hd",
          takeover,
        });
        setActiveSession(created);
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
    [loadDevices]
  );

  const handleExitRemote = useCallback(() => {
    setActiveSession(null);
    void loadDevices();
  }, [loadDevices]);

  const handleLogout = useCallback(async () => {
    setActiveSession(null);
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

  return (
    <div className="min-h-screen bg-canvas text-[var(--text-primary)]">
      <HeaderBar
        version="v0.1.0"
        authMode={mode}
        authenticated={authenticated}
        user={user}
        wsConnected={wsConnected}
        activeDeviceLabel={activeDeviceLabel}
        activeNav={activeNav}
        onNavigate={setActiveNav}
        onBackToHub={activeSession ? handleExitRemote : undefined}
        onLogout={mode === "password" ? () => void handleLogout() : undefined}
      />

      {!initialized && authLoading ? (
        <div className="flex h-[calc(100vh-3.5rem)] flex-col items-center justify-center gap-3">
          <Loader2 className="h-6 w-6 animate-spin text-blue-500" />
          <span className="text-xs font-medium text-[var(--text-muted)]">
            正在初始化 AeroTest 工作台...
          </span>
        </div>
      ) : !authenticated ? (
        <AuthPage />
      ) : activeSession ? (
        <RemoteStudioPage
          activeSession={activeSession}
          currentUser={user}
          onExit={handleExitRemote}
        />
      ) : activeNav === "automation" ? (
        <AutomationPage currentUser={user} />
      ) : activeNav === "enterprise" ? (
        <EnterpriseCloudPage currentUser={user} />
      ) : (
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
      )}
    </div>
  );
};

export default App;
