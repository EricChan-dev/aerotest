import { ChevronLeft, Moon, Search, Sun } from "lucide-react";
import React from "react";
import type { StudioNavView } from "../../stores/navigationStore";
import { useThemeStore } from "../../stores/themeStore";
import { useWorkspaceStore } from "../../stores/workspaceStore";

export interface TopContextBarProps {
  activeView: StudioNavView;
  authenticated: boolean;
  activeDeviceLabel?: string | null;
  onBackFromRemote?: () => void;
  onOpenCommandPalette: () => void;
}

const VIEW_TITLES: Record<StudioNavView, string> = {
  workbench: "AI 工作台",
  hub: "设备矩阵",
  remote: "远控精调台",
  automation: "测试工程与套件",
  extensions: "插件、MCP 与空间设置",
};

export const TopContextBar: React.FC<TopContextBarProps> = ({
  activeView,
  authenticated,
  activeDeviceLabel,
  onBackFromRemote,
  onOpenCommandPalette,
}) => {
  const { theme, toggleTheme } = useThemeStore();
  const { workspaceId, workspaces, setWorkspaceId } = useWorkspaceStore();

  const currentViewTitle = VIEW_TITLES[activeView] ?? "AI 工作台";

  return (
    <header className="flex h-[38px] shrink-0 items-center justify-between border-b border-subtle bg-chrome px-3 backdrop-blur-sm select-none">
      {/* Left: Minimalist Breadcrumb */}
      <div className="flex min-w-0 items-center gap-2 text-xs">
        <span className="font-semibold tracking-tight text-[var(--text-primary)]">
          AeroTest
        </span>
        <span className="text-[var(--text-muted)]">/</span>
        <span className="truncate font-medium text-[var(--text-secondary)]">
          {currentViewTitle}
        </span>

        {activeView === "remote" && activeDeviceLabel && (
          <>
            <span className="text-[var(--text-muted)]">/</span>
            <span className="max-w-[220px] truncate font-mono text-[11px] font-medium text-[var(--text-primary)]">
              {activeDeviceLabel}
            </span>
            {onBackFromRemote && (
              <button
                type="button"
                data-testid="topbar-back-remote"
                onClick={onBackFromRemote}
                className="ml-1 inline-flex items-center gap-0.5 rounded px-1.5 py-0.5 text-[11px] font-medium text-[var(--text-secondary)] transition-colors hover:bg-elevated hover:text-[var(--text-primary)]"
              >
                <ChevronLeft className="h-3 w-3" />
                <span>返回</span>
              </button>
            )}
          </>
        )}
      </div>

      {/* Right: Frameless Workspace Select + ⌘K Trigger + Theme Switch */}
      <div className="flex items-center gap-2">
        {authenticated && (
          <div className="hidden items-center sm:flex">
            <select
              value={workspaceId}
              aria-label="切换当前工作区"
              data-testid="topbar-workspace-select"
              onChange={(e) => setWorkspaceId(e.target.value)}
              className="max-w-[160px] cursor-pointer truncate rounded bg-transparent px-1.5 py-1 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:bg-elevated hover:text-[var(--text-primary)] focus:outline-none"
            >
              {workspaces.map((ws) => (
                <option
                  key={ws.id}
                  value={ws.id}
                  className="bg-surface text-[var(--text-primary)]"
                >
                  {ws.name}
                </option>
              ))}
            </select>
          </div>
        )}

        <button
          type="button"
          data-testid="topbar-cmdk-trigger"
          onClick={onOpenCommandPalette}
          aria-label="打开命令面板 (⌘K)"
          className="inline-flex h-[26px] items-center gap-3 rounded-md border border-subtle bg-elevated/70 px-2.5 text-[11px] text-[var(--text-muted)] transition-colors hover:border-strong hover:text-[var(--text-primary)]"
        >
          <span className="inline-flex items-center gap-1.5">
            <Search className="h-3 w-3" />
            <span className="hidden sm:inline">搜索设备、预设或命令...</span>
          </span>
          <kbd className="rounded border border-subtle bg-surface px-1 py-[1px] font-mono text-[10px] text-[var(--text-secondary)]">
            ⌘K
          </kbd>
        </button>

        <button
          type="button"
          data-testid="topbar-theme-toggle"
          onClick={toggleTheme}
          aria-label="切换明暗主题"
          title={theme === "dark" ? "切换至纸感浅色主题" : "切换至哑光深色主题"}
          className="inline-flex h-[26px] w-[26px] items-center justify-center rounded-md text-[var(--text-secondary)] transition-colors hover:bg-elevated hover:text-[var(--text-primary)]"
        >
          {theme === "dark" ? (
            <Sun className="h-3.5 w-3.5" />
          ) : (
            <Moon className="h-3.5 w-3.5" />
          )}
        </button>
      </div>
    </header>
  );
};
