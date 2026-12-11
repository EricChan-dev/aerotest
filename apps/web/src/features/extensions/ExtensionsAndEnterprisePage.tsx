import {
  type AuthUser,
  normalizeWorkspaceEntryMode,
  type WorkspaceEntryMode,
} from "@aerotest/protocol";
import {
  AlertCircle,
  Building2,
  CheckCircle2,
  Loader2,
  Plug,
  Puzzle,
  Save,
} from "lucide-react";
import React, { useEffect, useState } from "react";
import { updateWorkspacePreferences } from "../../lib/api";
import { EnterpriseCloudPage } from "../../pages/EnterpriseCloudPage";
import { useWorkspaceStore } from "../../stores/workspaceStore";
import { MCPConnectorsTab } from "./MCPConnectorsTab";
import { PluginRegistryTab } from "./PluginRegistryTab";

export interface ExtensionsAndEnterprisePageProps {
  currentUser: AuthUser | null;
  onPluginsChanged?: (enabledCount: number) => void;
  onConnectorsChanged?: (count: number) => void;
}

type ExtensionsSubTab = "plugins" | "mcp" | "enterprise";

const ENTRY_MODE_OPTIONS: Array<{
  value: WorkspaceEntryMode;
  label: string;
}> = [
  { value: "workbench", label: "AI 工作台 (Workbench)" },
  { value: "hub", label: "设备矩阵 (Device Hub)" },
  { value: "automation", label: "测试工程与套件 (Automation)" },
  { value: "extensions", label: "插件、MCP 与空间设置 (Extensions)" },
];

export const ExtensionsAndEnterprisePage: React.FC<
  ExtensionsAndEnterprisePageProps
> = ({ currentUser, onPluginsChanged, onConnectorsChanged }) => {
  const [activeTab, setActiveTab] = useState<ExtensionsSubTab>("plugins");

  const workspaceId = useWorkspaceStore((s) => s.workspaceId);
  const workspaces = useWorkspaceStore((s) => s.workspaces);
  const activeWorkspace = workspaces.find((w) => w.id === workspaceId);

  const [entryModeDraft, setEntryModeDraft] = useState<WorkspaceEntryMode>(
    normalizeWorkspaceEntryMode(activeWorkspace?.defaultEntryMode)
  );
  const [savingEntryMode, setSavingEntryMode] = useState(false);
  const [entryModeFeedback, setEntryModeFeedback] = useState<string | null>(
    null
  );
  const [entryModeError, setEntryModeError] = useState<string | null>(null);

  useEffect(() => {
    setEntryModeDraft(
      normalizeWorkspaceEntryMode(activeWorkspace?.defaultEntryMode)
    );
  }, [workspaceId, activeWorkspace?.defaultEntryMode]);

  useEffect(() => {
    setEntryModeFeedback(null);
    setEntryModeError(null);
  }, [workspaceId]);

  const handleSaveDefaultEntryMode = async () => {
    setSavingEntryMode(true);
    setEntryModeFeedback(null);
    setEntryModeError(null);
    try {
      const updated = await updateWorkspacePreferences(workspaceId, {
        defaultEntryMode: entryModeDraft,
      });
      useWorkspaceStore.getState().upsertLocalWorkspace(updated);
      setEntryModeFeedback(
        `已保存组织默认首屏视图：${updated.defaultEntryMode || entryModeDraft}`
      );
    } catch (err) {
      setEntryModeError(
        err instanceof Error ? err.message : "保存组织默认首屏视图失败"
      );
    } finally {
      setSavingEntryMode(false);
    }
  };

  return (
    <div
      data-testid="extensions-enterprise-page"
      className="flex h-full flex-col overflow-hidden bg-canvas"
    >
      {/* Precision Studio Secondary Tab Bar */}
      <div className="flex shrink-0 items-center gap-1 border-b border-subtle bg-surface px-4 pt-2">
        <button
          type="button"
          data-testid="extensions-tab-plugins"
          onClick={() => setActiveTab("plugins")}
          className={`inline-flex items-center gap-1.5 border-b-2 px-3 py-2 text-xs font-medium transition-colors ${
            activeTab === "plugins"
              ? "border-[var(--text-primary)] text-[var(--text-primary)]"
              : "border-transparent text-[var(--text-muted)] hover:text-[var(--text-primary)]"
          }`}
        >
          <Puzzle className="h-3.5 w-3.5" />
          <span>热插拔插件中心</span>
        </button>

        <button
          type="button"
          data-testid="extensions-tab-mcp"
          onClick={() => setActiveTab("mcp")}
          className={`inline-flex items-center gap-1.5 border-b-2 px-3 py-2 text-xs font-medium transition-colors ${
            activeTab === "mcp"
              ? "border-[var(--text-primary)] text-[var(--text-primary)]"
              : "border-transparent text-[var(--text-muted)] hover:text-[var(--text-primary)]"
          }`}
        >
          <Plug className="h-3.5 w-3.5" />
          <span>双向 MCP 网关</span>
        </button>

        <button
          type="button"
          data-testid="extensions-tab-enterprise"
          onClick={() => setActiveTab("enterprise")}
          className={`inline-flex items-center gap-1.5 border-b-2 px-3 py-2 text-xs font-medium transition-colors ${
            activeTab === "enterprise"
              ? "border-[var(--text-primary)] text-[var(--text-primary)]"
              : "border-transparent text-[var(--text-muted)] hover:text-[var(--text-primary)]"
          }`}
        >
          <Building2 className="h-3.5 w-3.5" />
          <span>组织空间与集群管理</span>
        </button>
      </div>

      {/* Tab Content */}
      <div className="min-h-0 flex-1 overflow-y-auto">
        {activeTab === "plugins" && (
          <div className="mx-auto max-w-6xl p-4 sm:p-6">
            <PluginRegistryTab onPluginsChanged={onPluginsChanged} />
          </div>
        )}

        {activeTab === "mcp" && (
          <div className="mx-auto max-w-6xl p-4 sm:p-6">
            <MCPConnectorsTab onConnectorsChanged={onConnectorsChanged} />
          </div>
        )}

        {activeTab === "enterprise" && (
          <div className="space-y-4">
            {/* Workspace Default Entry Mode Preference Bar */}
            <div className="mx-auto max-w-7xl px-4 pt-4 sm:px-6">
              <div
                data-testid="workspace-entry-mode-card"
                className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-subtle bg-surface px-4 py-3"
              >
                <div>
                  <div className="text-xs font-semibold text-[var(--text-primary)]">
                    组织默认首屏视图（Default Entry Mode）
                  </div>
                  <p className="mt-0.5 text-[11px] text-[var(--text-muted)]">
                    成员首次进入工作区「{activeWorkspace?.name || workspaceId}」且未设置个人视图偏好时，将默认打开此视图。
                  </p>
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  <select
                    aria-label="组织默认首屏视图"
                    data-testid="workspace-default-entry-select"
                    value={entryModeDraft}
                    onChange={(e) =>
                      setEntryModeDraft(e.target.value as WorkspaceEntryMode)
                    }
                    className="rounded border border-subtle bg-canvas px-2.5 py-1.5 text-xs font-medium text-[var(--text-primary)] focus:border-strong focus:outline-none"
                  >
                    {ENTRY_MODE_OPTIONS.map((opt) => (
                      <option key={opt.value} value={opt.value}>
                        {opt.label}
                      </option>
                    ))}
                  </select>

                  <button
                    type="button"
                    disabled={savingEntryMode}
                    data-testid="workspace-save-entry-btn"
                    onClick={() => void handleSaveDefaultEntryMode()}
                    className="studio-ink-btn inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium disabled:opacity-50"
                  >
                    {savingEntryMode ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Save className="h-3.5 w-3.5" />
                    )}
                    <span>保存默认视图</span>
                  </button>
                </div>

                {entryModeFeedback && (
                  <div
                    data-testid="workspace-entry-feedback"
                    className="flex w-full items-center gap-1.5 text-[11px] text-emerald-700 dark:text-emerald-300"
                  >
                    <CheckCircle2 className="h-3.5 w-3.5 shrink-0" />
                    <span>{entryModeFeedback}</span>
                  </div>
                )}

                {entryModeError && (
                  <div className="flex w-full items-center gap-1.5 text-[11px] text-rose-700 dark:text-rose-300">
                    <AlertCircle className="h-3.5 w-3.5 shrink-0" />
                    <span>{entryModeError}</span>
                  </div>
                )}
              </div>
            </div>

            <EnterpriseCloudPage currentUser={currentUser} />
          </div>
        )}
      </div>
    </div>
  );
};
