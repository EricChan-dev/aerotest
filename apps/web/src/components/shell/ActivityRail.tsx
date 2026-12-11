import type { AuthUser } from "@aerotest/protocol";
import {
  Bot,
  FlaskConical,
  LayoutGrid,
  LogOut,
  MonitorSmartphone,
  Puzzle,
  Sparkles,
  Wrench,
} from "lucide-react";
import React from "react";
import type { StudioNavView } from "../../stores/navigationStore";

export interface ActivityRailProps {
  activeView: StudioNavView;
  onSelectView: (view: StudioNavView) => void;
  authMode: "loopback" | "password" | null;
  authenticated: boolean;
  user: AuthUser | null;
  onOpenAIConfig: () => void;
  onOpenUpdaterDiag: () => void;
  onLogout?: () => void;
  onlineDeviceCount?: number;
}

interface RailNavItem {
  id: StudioNavView;
  label: string;
  shortcut: string;
  icon: React.FC<{ className?: string }>;
}

const RAIL_NAV_ITEMS: RailNavItem[] = [
  {
    id: "workbench",
    label: "AI 工作台",
    shortcut: "⌘1",
    icon: Sparkles,
  },
  {
    id: "hub",
    label: "设备矩阵",
    shortcut: "⌘2",
    icon: LayoutGrid,
  },
  {
    id: "remote",
    label: "远控精调台",
    shortcut: "⌘3",
    icon: MonitorSmartphone,
  },
  {
    id: "automation",
    label: "测试工程与套件",
    shortcut: "⌘4",
    icon: FlaskConical,
  },
  {
    id: "extensions",
    label: "插件、MCP 与空间设置",
    shortcut: "⌘5",
    icon: Puzzle,
  },
];

export const ActivityRail: React.FC<ActivityRailProps> = ({
  activeView,
  onSelectView,
  authMode,
  authenticated,
  user,
  onOpenAIConfig,
  onOpenUpdaterDiag,
  onLogout,
  onlineDeviceCount = 0,
}) => {
  const userInitial = (user?.name || "A").trim().charAt(0).toUpperCase() || "A";

  return (
    <aside
      aria-label="主活动导航栏"
      className="relative z-30 flex w-[44px] shrink-0 flex-col items-center justify-between border-r border-subtle bg-canvas py-2 select-none"
    >
      {/* Top: Monochrome Geometric Brand Mark + 5 Primary Views */}
      <div className="flex flex-col items-center gap-2">
        <button
          type="button"
          onClick={() => onSelectView("workbench")}
          title="AeroTest Precision Studio"
          aria-label="AeroTest 首页"
          className="flex h-7 w-7 items-center justify-center rounded-md border border-subtle bg-surface text-[var(--text-primary)] transition-colors hover:border-strong"
        >
          <svg
            className="h-3.5 w-3.5"
            viewBox="0 0 16 16"
            fill="none"
            aria-hidden="true"
          >
            <path
              d="M8 1.75L14 13H11.2L8 6.85L4.8 13H2L8 1.75Z"
              fill="currentColor"
            />
            <rect x="6.5" y="10.75" width="3" height="2.25" fill="currentColor" />
          </svg>
        </button>

        <div className="h-px w-5 bg-[var(--border-subtle)]" />

        <nav aria-label="视图切换" className="flex flex-col items-center gap-1">
          {RAIL_NAV_ITEMS.map((item) => {
            const Icon = item.icon;
            const isActive = activeView === item.id;
            const tooltipSuffix =
              item.id === "hub" && onlineDeviceCount > 0
                ? ` (${onlineDeviceCount})`
                : "";

            return (
              <div key={item.id} className="group relative flex items-center">
                {isActive && (
                  <span
                    aria-hidden="true"
                    className="absolute -left-[6px] h-5 w-[2px] rounded-r bg-brand"
                  />
                )}
                <button
                  type="button"
                  data-testid={`rail-nav-${item.id}`}
                  aria-label={`${item.label} (${item.shortcut})`}
                  aria-current={isActive ? "page" : undefined}
                  onClick={() => onSelectView(item.id)}
                  className={`flex h-8 w-8 items-center justify-center rounded-md transition-colors duration-75 ${
                    isActive
                      ? "bg-elevated text-[var(--text-primary)]"
                      : "text-[var(--text-muted)] hover:bg-elevated/70 hover:text-[var(--text-primary)]"
                  }`}
                >
                  <Icon className="h-4 w-4 stroke-[1.8]" />
                </button>
                <div
                  role="tooltip"
                  className="pointer-events-none absolute left-[42px] z-50 flex items-center gap-2 whitespace-nowrap rounded border border-strong bg-surface px-2 py-1 text-[11px] font-medium text-[var(--text-primary)] opacity-0 shadow-sm transition-opacity duration-75 group-hover:opacity-100"
                >
                  <span>
                    {item.label}
                    {tooltipSuffix}
                  </span>
                  <kbd className="font-mono text-[10px] text-[var(--text-muted)]">
                    {item.shortcut}
                  </kbd>
                </div>
              </div>
            );
          })}
        </nav>
      </div>

      {/* Bottom: AI Model Config, Diagnostics/Updater, User Avatar & Logout */}
      <div className="flex flex-col items-center gap-1.5">
        {authenticated && (
          <>
            <div className="group relative flex items-center">
              <button
                type="button"
                data-testid="rail-open-ai-config"
                aria-label="AI 模型配置"
                onClick={onOpenAIConfig}
                className="flex h-8 w-8 items-center justify-center rounded-md text-[var(--text-muted)] transition-colors duration-75 hover:bg-elevated hover:text-[var(--text-primary)]"
              >
                <Bot className="h-4 w-4 stroke-[1.8]" />
              </button>
              <div
                role="tooltip"
                className="pointer-events-none absolute left-[42px] z-50 whitespace-nowrap rounded border border-strong bg-surface px-2 py-1 text-[11px] font-medium text-[var(--text-primary)] opacity-0 shadow-sm transition-opacity duration-75 group-hover:opacity-100"
              >
                AI 模型配置
              </div>
            </div>

            <div className="group relative flex items-center">
              <button
                type="button"
                data-testid="rail-open-updater-diag"
                aria-label="热更新与诊断"
                onClick={onOpenUpdaterDiag}
                className="flex h-8 w-8 items-center justify-center rounded-md text-[var(--text-muted)] transition-colors duration-75 hover:bg-elevated hover:text-[var(--text-primary)]"
              >
                <Wrench className="h-4 w-4 stroke-[1.8]" />
              </button>
              <div
                role="tooltip"
                className="pointer-events-none absolute left-[42px] z-50 whitespace-nowrap rounded border border-strong bg-surface px-2 py-1 text-[11px] font-medium text-[var(--text-primary)] opacity-0 shadow-sm transition-opacity duration-75 group-hover:opacity-100"
              >
                热更新与诊断
              </div>
            </div>
          </>
        )}

        {authenticated && authMode === "password" && user && (
          <>
            <div className="h-px w-5 bg-[var(--border-subtle)]" />
            <div className="group relative flex items-center">
              <div
                title={`${user.name} (${user.role})`}
                className="flex h-7 w-7 items-center justify-center rounded-full border border-strong bg-elevated font-mono text-[11px] font-semibold text-[var(--text-primary)]"
              >
                {userInitial}
              </div>
              <div
                role="tooltip"
                className="pointer-events-none absolute left-[42px] z-50 whitespace-nowrap rounded border border-strong bg-surface px-2 py-1 text-[11px] text-[var(--text-primary)] opacity-0 shadow-sm transition-opacity duration-75 group-hover:opacity-100"
              >
                <span className="font-medium">{user.name}</span>
                <span className="ml-1.5 font-mono text-[10px] uppercase text-[var(--text-muted)]">
                  {user.role}
                </span>
              </div>
            </div>

            {onLogout && (
              <div className="group relative flex items-center">
                <button
                  type="button"
                  data-testid="rail-logout-btn"
                  aria-label="退出登录"
                  onClick={onLogout}
                  className="flex h-8 w-8 items-center justify-center rounded-md text-[var(--text-muted)] transition-colors duration-75 hover:bg-rose-500/10 hover:text-[var(--status-danger)]"
                >
                  <LogOut className="h-3.5 w-3.5 stroke-[1.8]" />
                </button>
                <div
                  role="tooltip"
                  className="pointer-events-none absolute left-[42px] z-50 whitespace-nowrap rounded border border-strong bg-surface px-2 py-1 text-[11px] font-medium text-[var(--text-primary)] opacity-0 shadow-sm transition-opacity duration-75 group-hover:opacity-100"
                >
                  退出登录
                </div>
              </div>
            )}
          </>
        )}
      </div>
    </aside>
  );
};
