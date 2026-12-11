import type {
  AuthUser,
  DeviceSnapshot,
  HarnessPreset,
  HarnessSession,
} from "@aerotest/protocol";
import React, { useEffect, useState } from "react";
import {
  type StudioNavView,
  useNavigationStore,
} from "../../stores/navigationStore";
import { useWorkspaceStore } from "../../stores/workspaceStore";
import type { SidecarStatus } from "../../types/desktop";
import { AIConfigModal } from "../AIConfigModal";
import { DesktopHostModal } from "../DesktopHostModal";
import { UpdaterDiagModal } from "../UpdaterDiagModal";
import { ActivityRail } from "./ActivityRail";
import { CommandPalette } from "./CommandPalette";
import { StatusBar } from "./StatusBar";
import { TopContextBar } from "./TopContextBar";

export interface StudioShellProps {
  version?: string;
  authMode: "loopback" | "password" | null;
  authenticated: boolean;
  user: AuthUser | null;
  wsConnected: boolean;
  devices?: DeviceSnapshot[];
  presets?: HarnessPreset[];
  activeDeviceLabel?: string | null;
  activeHarnessSession?: HarnessSession | null;
  mcpConnectorCount?: number;
  enabledPluginCount?: number;
  onSelectView?: (view: StudioNavView) => void;
  onSelectDevice?: (device: DeviceSnapshot) => void;
  onRunPreset?: (preset: HarnessPreset) => void;
  onBackFromRemote?: () => void;
  onLogout?: () => void;
  children: React.ReactNode;
}

const SHORTCUT_VIEW_MAP: Record<string, StudioNavView> = {
  "1": "workbench",
  "2": "hub",
  "3": "remote",
  "4": "automation",
  "5": "extensions",
};

export const StudioShell: React.FC<StudioShellProps> = ({
  version = "v0.3.0",
  authMode,
  authenticated,
  user,
  wsConnected,
  devices = [],
  presets = [],
  activeDeviceLabel,
  activeHarnessSession,
  mcpConnectorCount = 0,
  enabledPluginCount = 0,
  onSelectView,
  onSelectDevice,
  onRunPreset,
  onBackFromRemote,
  onLogout,
  children,
}) => {
  const {
    activeView,
    commandPaletteOpen,
    setCommandPaletteOpen,
    selectView,
  } = useNavigationStore();
  const { loadWorkspaces } = useWorkspaceStore();

  const desktopBridge =
    typeof window !== "undefined" && window.aerotestDesktop?.isDesktop
      ? window.aerotestDesktop
      : null;

  const [desktopStatus, setDesktopStatus] = useState<SidecarStatus | null>(
    null
  );
  const [desktopModalOpen, setDesktopModalOpen] = useState(false);
  const [updaterModalOpen, setUpdaterModalOpen] = useState(false);
  const [aiConfigModalOpen, setAiConfigModalOpen] = useState(false);

  const handleSelectView = (view: StudioNavView) => {
    selectView(view, view !== "remote");
    onSelectView?.(view);
  };

  useEffect(() => {
    if (authenticated) {
      void loadWorkspaces();
    }
  }, [authenticated, loadWorkspaces]);

  useEffect(() => {
    if (!desktopBridge) {
      return;
    }
    let cancelled = false;
    void desktopBridge
      .getStatus()
      .then((st) => {
        if (!cancelled) {
          setDesktopStatus(st);
        }
      })
      .catch(() => undefined);

    const unsubStatus = desktopBridge.onStatusChange((st) => {
      if (!cancelled) {
        setDesktopStatus(st);
      }
    });
    const unsubOpen = desktopBridge.onOpenHostModal?.(() => {
      if (!cancelled) {
        setDesktopModalOpen(true);
      }
    });

    return () => {
      cancelled = true;
      unsubStatus();
      unsubOpen?.();
    };
  }, [desktopBridge]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const key = e.key.toLowerCase();
      if ((e.metaKey || e.ctrlKey) && key === "k") {
        e.preventDefault();
        setCommandPaletteOpen(!useNavigationStore.getState().commandPaletteOpen);
        return;
      }

      if ((e.metaKey || e.altKey) && !e.ctrlKey && !e.shiftKey) {
        const mapped = SHORTCUT_VIEW_MAP[e.key];
        if (mapped) {
          e.preventDefault();
          handleSelectView(mapped);
        }
      }
    };

    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [setCommandPaletteOpen, onSelectView]);

  const onlineDeviceCount = devices.filter((d) => d.state !== "OFFLINE").length;

  return (
    <div
      data-testid="studio-shell"
      className="flex h-screen w-screen overflow-hidden bg-canvas text-[var(--text-primary)]"
    >
      <ActivityRail
        activeView={activeView}
        onSelectView={handleSelectView}
        authMode={authMode}
        authenticated={authenticated}
        user={user}
        onlineDeviceCount={onlineDeviceCount}
        onOpenAIConfig={() => setAiConfigModalOpen(true)}
        onOpenUpdaterDiag={() => setUpdaterModalOpen(true)}
        onLogout={onLogout}
      />

      <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
        <TopContextBar
          activeView={activeView}
          authenticated={authenticated}
          activeDeviceLabel={activeDeviceLabel}
          onBackFromRemote={onBackFromRemote}
          onOpenCommandPalette={() => setCommandPaletteOpen(true)}
        />

        <main className="min-h-0 flex-1 overflow-hidden bg-canvas">
          {children}
        </main>

        <StatusBar
          version={version}
          wsConnected={wsConnected}
          onlineDeviceCount={onlineDeviceCount}
          mcpConnectorCount={mcpConnectorCount}
          enabledPluginCount={enabledPluginCount}
          activeHarnessSession={activeHarnessSession}
          hasDesktopBridge={Boolean(desktopBridge)}
          desktopStatus={desktopStatus}
          onOpenDesktopModal={() => setDesktopModalOpen(true)}
          onOpenUpdaterDiag={() => setUpdaterModalOpen(true)}
          onJumpToWorkbench={() => handleSelectView("workbench")}
        />
      </div>

      <CommandPalette
        open={commandPaletteOpen}
        onClose={() => setCommandPaletteOpen(false)}
        devices={devices}
        presets={presets}
        onSelectView={handleSelectView}
        onSelectDevice={onSelectDevice}
        onRunPreset={onRunPreset}
        onOpenAIConfig={() => setAiConfigModalOpen(true)}
        onOpenUpdaterDiag={() => setUpdaterModalOpen(true)}
      />

      {desktopBridge && (
        <DesktopHostModal
          open={desktopModalOpen}
          onClose={() => setDesktopModalOpen(false)}
          bridge={desktopBridge}
          initialStatus={desktopStatus}
        />
      )}

      {authenticated && (
        <>
          <UpdaterDiagModal
            open={updaterModalOpen}
            onClose={() => setUpdaterModalOpen(false)}
          />
          <AIConfigModal
            open={aiConfigModalOpen}
            onClose={() => setAiConfigModalOpen(false)}
          />
        </>
      )}
    </div>
  );
};
