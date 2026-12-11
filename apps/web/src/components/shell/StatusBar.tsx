import type { HarnessSession } from "@aerotest/protocol";
import { Cpu, Sparkles, Wrench } from "lucide-react";
import React from "react";
import type { SidecarStatus } from "../../types/desktop";

export interface StatusBarProps {
  version?: string;
  wsConnected: boolean;
  onlineDeviceCount: number;
  mcpConnectorCount?: number;
  enabledPluginCount?: number;
  activeHarnessSession?: HarnessSession | null;
  hasDesktopBridge?: boolean;
  desktopStatus?: SidecarStatus | null;
  onOpenDesktopModal?: () => void;
  onOpenUpdaterDiag?: () => void;
  onJumpToWorkbench?: () => void;
}

export const StatusBar: React.FC<StatusBarProps> = ({
  version = "v0.3.0",
  wsConnected,
  onlineDeviceCount,
  mcpConnectorCount = 0,
  enabledPluginCount = 0,
  activeHarnessSession,
  hasDesktopBridge = false,
  desktopStatus = null,
  onOpenDesktopModal,
  onOpenUpdaterDiag,
  onJumpToWorkbench,
}) => {
  const isHarnessActive =
    activeHarnessSession &&
    (activeHarnessSession.status === "RUNNING" ||
      activeHarnessSession.status === "WAITING_HUMAN" ||
      activeHarnessSession.status === "PAUSED" ||
      activeHarnessSession.status === "PENDING");

  const desktopLabel =
    desktopStatus?.state === "error"
      ? "桌面引擎异常"
      : desktopStatus?.state === "starting" ||
          desktopStatus?.state === "stopping"
        ? "桌面引擎切换中"
        : "桌面引擎就绪";

  return (
    <footer
      aria-label="底部状态栏"
      className="flex h-[24px] shrink-0 items-center justify-between border-t border-subtle bg-canvas px-3 font-mono text-[11px] text-[var(--text-muted)] select-none"
    >
      {/* Left Telemetry Strip */}
      <div className="flex min-w-0 items-center gap-3">
        <span
          className="inline-flex items-center gap-1.5 text-[var(--text-secondary)]"
          title={
            wsConnected
              ? "实时事件总线已连接 (/api/v1/events)"
              : "正在重连实时事件总线..."
          }
        >
          <span
            className="h-1.5 w-1.5 rounded-full"
            style={{
              backgroundColor: wsConnected
                ? "var(--status-online)"
                : "var(--status-warn)",
            }}
          />
          <span>{wsConnected ? "实时同步" : "连接中"}</span>
        </span>

        {hasDesktopBridge && onOpenDesktopModal && (
          <button
            type="button"
            data-testid="statusbar-desktop-engine-btn"
            onClick={onOpenDesktopModal}
            className="inline-flex items-center gap-1 rounded px-1 text-[var(--text-secondary)] transition-colors hover:bg-elevated hover:text-[var(--text-primary)]"
          >
            <Cpu className="h-3 w-3" />
            <span>{desktopLabel}</span>
          </button>
        )}

        <span className="truncate">在线真机 {onlineDeviceCount} 台</span>

        <span className="hidden truncate sm:inline">
          MCP {mcpConnectorCount} · 插件 {enabledPluginCount}
        </span>
      </div>

      {/* Right Telemetry & Utility Strip */}
      <div className="flex items-center gap-3">
        {isHarnessActive && onJumpToWorkbench && (
          <button
            type="button"
            data-testid="statusbar-harness-pill"
            onClick={onJumpToWorkbench}
            className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[var(--text-primary)] transition-colors hover:bg-elevated"
            title={`当前运行中的 Harness 任务：${activeHarnessSession.goal}`}
          >
            <span
              className="h-1.5 w-1.5 rounded-full"
              style={{
                backgroundColor:
                  activeHarnessSession.status === "WAITING_HUMAN"
                    ? "var(--status-warn)"
                    : "var(--brand-primary)",
              }}
            />
            <Sparkles className="h-2.5 w-2.5" />
            <span className="max-w-[140px] truncate">
              Harness {activeHarnessSession.currentStep}/{activeHarnessSession.maxSteps}
            </span>
          </button>
        )}

        {onOpenUpdaterDiag && (
          <button
            type="button"
            data-testid="statusbar-updater-diag-btn"
            onClick={onOpenUpdaterDiag}
            className="inline-flex items-center gap-1 rounded px-1 text-[var(--text-secondary)] transition-colors hover:bg-elevated hover:text-[var(--text-primary)]"
          >
            <Wrench className="h-2.5 w-2.5" />
            <span>热更新与诊断</span>
          </button>
        )}

        <span className="text-[var(--text-muted)]">{version}</span>
      </div>
    </footer>
  );
};
