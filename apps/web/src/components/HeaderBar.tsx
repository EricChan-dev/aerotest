import type { AuthUser } from "@aerotest/protocol";
import {
  Building2,
  ChevronLeft,
  Cpu,
  FlaskConical,
  LayoutGrid,
  LogOut,
  Moon,
  Radio,
  ShieldCheck,
  Smartphone,
  Sparkles,
  Sun,
} from "lucide-react";
import React, { useEffect, useState } from "react";
import { useThemeStore } from "../stores/themeStore";
import { useWorkspaceStore } from "../stores/workspaceStore";
import type { SidecarStatus } from "../types/desktop";
import { DesktopHostModal } from "./DesktopHostModal";
import { UpdaterDiagModal } from "./UpdaterDiagModal";

export type TopWorkspaceNav = "hub" | "automation" | "enterprise";

export interface HeaderBarProps {
  version?: string;
  authMode: "loopback" | "password" | null;
  authenticated: boolean;
  user: AuthUser | null;
  wsConnected: boolean;
  activeDeviceLabel?: string | null;
  activeNav?: TopWorkspaceNav;
  onNavigate?: (nav: TopWorkspaceNav) => void;
  onBackToHub?: () => void;
  onLogout?: () => void;
}

export const HeaderBar: React.FC<HeaderBarProps> = ({
  version = "v0.1.0",
  authMode,
  authenticated,
  user,
  wsConnected,
  activeDeviceLabel,
  activeNav = "hub",
  onNavigate,
  onBackToHub,
  onLogout,
}) => {
  const { theme, toggleTheme } = useThemeStore();
  const {
    workspaceId,
    workspaces,
    setWorkspaceId,
    loadWorkspaces,
  } = useWorkspaceStore();
  const desktopBridge =
    typeof window !== "undefined" && window.aerotestDesktop?.isDesktop
      ? window.aerotestDesktop
      : null;

  const [desktopStatus, setDesktopStatus] = useState<SidecarStatus | null>(
    null
  );
  const [desktopModalOpen, setDesktopModalOpen] = useState<boolean>(false);
  const [updaterModalOpen, setUpdaterModalOpen] = useState<boolean>(false);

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

  const desktopPillLabel =
    desktopStatus?.state === "error"
      ? "桌面引擎 · 异常"
      : desktopStatus?.state === "starting" ||
          desktopStatus?.state === "stopping"
        ? "桌面引擎 · 切换中"
        : "桌面引擎 · 已就绪";

  return (
    <>
    <header className="sticky top-0 z-30 h-14 w-full bg-chrome backdrop-blur-md border-b border-subtle select-none">
      <div className="mx-auto flex h-full max-w-[1920px] items-center justify-between px-5">
        {/* Left: Brand Mark + Version + Breadcrumb */}
        <div className="flex items-center gap-3">
          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-gradient-to-br from-blue-600 to-indigo-600 text-white shadow-sm shadow-blue-600/20">
              <Smartphone className="h-4 w-4 stroke-[2.2]" />
            </div>
            <div className="flex items-baseline gap-2">
              <span className="text-[15px] font-semibold tracking-tight text-[var(--text-primary)]">
                AeroTest
              </span>
              <span className="hidden text-xs font-medium text-[var(--text-muted)] sm:inline">
                真机云测工作台
              </span>
            </div>
            <span className="rounded-md border border-subtle bg-surface/80 px-1.5 py-0.5 font-mono text-[11px] font-medium text-[var(--text-secondary)] tabular-nums">
              {version}
            </span>
          </div>

          {authenticated && !activeDeviceLabel && onNavigate && (
            <nav
              aria-label="主工作区导航"
              className="ml-2 inline-flex items-center rounded-lg border border-subtle bg-canvas/80 p-0.5"
            >
              <button
                type="button"
                data-testid="nav-tab-hub"
                onClick={() => onNavigate("hub")}
                className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1 text-xs font-semibold transition-all ${
                  activeNav === "hub"
                    ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                    : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                }`}
              >
                <LayoutGrid className="h-3.5 w-3.5" />
                <span>设备中心</span>
              </button>
              <button
                type="button"
                data-testid="nav-tab-automation"
                onClick={() => onNavigate("automation")}
                className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1 text-xs font-semibold transition-all ${
                  activeNav === "automation"
                    ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                    : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                }`}
              >
                <FlaskConical className="h-3.5 w-3.5" />
                <span>自动化与报告</span>
              </button>
              <button
                type="button"
                data-testid="nav-tab-enterprise"
                onClick={() => onNavigate("enterprise")}
                className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1 text-xs font-semibold transition-all ${
                  activeNav === "enterprise"
                    ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                    : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                }`}
              >
                <Building2 className="h-3.5 w-3.5" />
                <span>企业与云管理</span>
              </button>
            </nav>
          )}

          {activeDeviceLabel && (
            <div className="flex items-center gap-2 pl-2 before:mr-1 before:h-4 before:w-px before:bg-[var(--border-subtle)]">
              {onBackToHub && (
                <button
                  type="button"
                  onClick={onBackToHub}
                  className="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:bg-slate-500/10 hover:text-[var(--text-primary)]"
                >
                  <ChevronLeft className="h-3.5 w-3.5" />
                  设备矩阵
                </button>
              )}
              <span className="text-xs text-[var(--text-muted)]">/</span>
              <span className="max-w-[260px] truncate text-xs font-semibold text-[var(--text-primary)]">
                {activeDeviceLabel}
              </span>
            </div>
          )}
        </div>

        {/* Right: Desktop Host Pill + Live Bus Status + Theme Switch + User Session */}
        <div className="flex items-center gap-2.5">
          {desktopBridge && (
            <button
              type="button"
              data-testid="desktop-engine-pill"
              onClick={() => setDesktopModalOpen(true)}
              title="点击打开 AeroTest 桌面双角色宿主与 Sidecar 日志控制台"
              className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium transition-colors ${
                desktopStatus?.state === "error"
                  ? "border-rose-500/35 bg-rose-500/10 text-rose-700 hover:bg-rose-500/20 dark:text-rose-300"
                  : desktopStatus?.state === "starting" ||
                      desktopStatus?.state === "stopping"
                    ? "border-amber-500/35 bg-amber-500/10 text-amber-700 hover:bg-amber-500/20 dark:text-amber-300"
                    : "border-blue-500/30 bg-blue-500/10 text-blue-700 hover:bg-blue-500/20 dark:text-blue-300"
              }`}
            >
              <span
                className={`h-2 w-2 rounded-full ${
                  desktopStatus?.state === "error"
                    ? "bg-rose-500"
                    : desktopStatus?.state === "starting" ||
                        desktopStatus?.state === "stopping"
                      ? "bg-amber-500"
                      : "bg-emerald-500"
                }`}
              />
              <Cpu className="h-3.5 w-3.5" />
              <span>{desktopPillLabel}</span>
            </button>
          )}

          {authenticated && !activeDeviceLabel && (
            <div className="hidden items-center gap-1.5 rounded-lg border border-subtle bg-surface/80 px-2 py-1 text-xs sm:flex">
              <Building2 className="h-3.5 w-3.5 text-blue-500" />
              <select
                value={workspaceId}
                aria-label="切换当前工作区"
                data-testid="header-workspace-select"
                onChange={(e) => setWorkspaceId(e.target.value)}
                className="max-w-[150px] truncate bg-transparent text-xs font-medium text-[var(--text-primary)] focus:outline-none"
              >
                {workspaces.map((ws) => (
                  <option key={ws.id} value={ws.id}>
                    {ws.name} ({ws.id})
                  </option>
                ))}
              </select>
            </div>
          )}

          {authenticated && (
            <div
              className="flex items-center gap-2 rounded-full border border-subtle bg-surface/70 px-2.5 py-1 text-xs"
              title={
                wsConnected
                  ? "实时事件总线已连接 (/api/v1/events)"
                  : "正在连接实时事件总线..."
              }
            >
              <span className="relative flex h-2 w-2">
                {wsConnected && (
                  <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-emerald-400 opacity-75" />
                )}
                <span
                  className={`relative inline-flex h-2 w-2 rounded-full ${
                    wsConnected ? "bg-emerald-500" : "bg-amber-500"
                  }`}
                />
              </span>
              <Radio className="h-3 w-3 text-[var(--text-muted)]" />
              <span className="font-medium text-[var(--text-secondary)]">
                {wsConnected ? "实时同步" : "总线同步中"}
              </span>
            </div>
          )}

          {authenticated && authMode === "loopback" && (
            <div
              className="hidden items-center gap-1.5 rounded-full border border-emerald-500/25 bg-emerald-500/10 px-2.5 py-1 text-xs font-medium text-emerald-700 dark:text-emerald-300 md:flex"
              title="本机环回免密直连模式"
            >
              <ShieldCheck className="h-3.5 w-3.5" />
              <span>本机直连</span>
            </div>
          )}

          {authenticated && (
            <button
              type="button"
              data-testid="open-updater-diag-btn"
              onClick={() => setUpdaterModalOpen(true)}
              title="打开系统热更新与一键脱敏诊断中心"
              className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-subtle bg-surface px-2.5 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:border-blue-500/40 hover:text-blue-600 dark:hover:text-blue-400"
            >
              <Sparkles className="h-3.5 w-3.5 text-blue-500" />
              <span className="hidden sm:inline">热更新与诊断</span>
            </button>
          )}

          <button
            type="button"
            onClick={toggleTheme}
            aria-label="切换明暗主题"
            title={theme === "dark" ? "切换至浅色主题" : "切换至深色主题"}
            className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-subtle bg-surface text-[var(--text-secondary)] transition-colors hover:border-blue-500/40 hover:text-[var(--text-primary)]"
          >
            {theme === "dark" ? (
              <Sun className="h-4 w-4 text-amber-400" />
            ) : (
              <Moon className="h-4 w-4 text-slate-700" />
            )}
          </button>

          {authenticated && authMode === "password" && user && (
            <div className="flex items-center gap-2 pl-1">
              <div className="flex items-center gap-1.5 rounded-lg border border-subtle bg-surface px-2.5 py-1 text-xs">
                <span className="font-semibold text-[var(--text-primary)]">
                  {user.name}
                </span>
                <span className="rounded bg-blue-500/10 px-1.5 py-0.5 font-mono text-[10px] font-semibold uppercase text-blue-600 dark:text-blue-400">
                  {user.role}
                </span>
              </div>
              {onLogout && (
                <button
                  type="button"
                  onClick={onLogout}
                  title="退出登录"
                  aria-label="退出登录"
                  className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-subtle bg-surface px-2.5 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:border-rose-500/40 hover:bg-rose-500/10 hover:text-rose-600 dark:hover:text-rose-400"
                >
                  <LogOut className="h-3.5 w-3.5" />
                  <span className="hidden sm:inline">退出</span>
                </button>
              )}
            </div>
          )}
        </div>
      </div>
    </header>
    {desktopBridge && (
      <DesktopHostModal
        open={desktopModalOpen}
        onClose={() => setDesktopModalOpen(false)}
        bridge={desktopBridge}
        initialStatus={desktopStatus}
      />
    )}
    {authenticated && (
      <UpdaterDiagModal
        open={updaterModalOpen}
        onClose={() => setUpdaterModalOpen(false)}
      />
    )}
    </>
  );
};
