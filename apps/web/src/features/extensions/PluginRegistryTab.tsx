import type { InstalledPluginRecord } from "@aerotest/protocol";
import {
  AlertCircle,
  CheckCircle2,
  FolderSync,
  Loader2,
  Play,
  Plus,
  Puzzle,
  ShieldAlert,
  ShieldCheck,
  Trash2,
  X,
} from "lucide-react";
import React, { useCallback, useEffect, useState } from "react";
import {
  installPluginManifest,
  listPlugins,
  reloadDiskPlugins,
  setPluginEnabled,
  testPluginTool,
  uninstallPlugin,
} from "../../lib/api";
import { useWorkspaceStore } from "../../stores/workspaceStore";

export interface PluginRegistryTabProps {
  onPluginsChanged?: (enabledCount: number) => void;
}

const SAMPLE_MANIFEST_YAML = `id: checkout-smoke-skill
name: 支付闭环巡检技能
version: 1.0.0
author: QA Team
kind: preset-skill
description: 自动校验购物车与支付确认页核心元素
enabled: true
exposeToMcp: true
presets:
  - id: checkout-flow
    title: 支付主流程冒烟
    description: 打开应用验证购物车与下单确认页
    prompt: 打开应用进入购物车，核对商品总价并进入结算确认页（遇到真实付款暂停交由人工确认）
    suggestedMaxSteps: 18
`;

export const PluginRegistryTab: React.FC<PluginRegistryTabProps> = ({
  onPluginsChanged,
}) => {
  const workspaceId = useWorkspaceStore((s) => s.workspaceId);

  const [plugins, setPlugins] = useState<InstalledPluginRecord[]>([]);
  const [allowScriptPlugins, setAllowScriptPlugins] = useState(false);
  const [loading, setLoading] = useState(true);
  const [reloading, setReloading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const [importOpen, setImportOpen] = useState(false);
  const [manifestDraft, setManifestDraft] = useState("");
  const [installing, setInstalling] = useState(false);

  const [busyPluginId, setBusyPluginId] = useState<string | null>(null);

  // Inline tool tester state
  const [testingPluginId, setTestingPluginId] = useState<string | null>(null);
  const [testingToolName, setTestingToolName] = useState<string>("");
  const [testingArgsJson, setTestingArgsJson] = useState<string>("{}");
  const [testingBusy, setTestingBusy] = useState(false);
  const [testingOutput, setTestingOutput] = useState<string | null>(null);

  const notifyCount = useCallback(
    (list: InstalledPluginRecord[]) => {
      onPluginsChanged?.(list.filter((p) => p.enabled).length);
    },
    [onPluginsChanged]
  );

  const fetchPlugins = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const resp = await listPlugins();
      setPlugins(resp.plugins);
      setAllowScriptPlugins(resp.allowScriptPlugins);
      notifyCount(resp.plugins);
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载插件列表失败");
    } finally {
      setLoading(false);
    }
  }, [notifyCount]);

  useEffect(() => {
    void fetchPlugins();
  }, [workspaceId, fetchPlugins]);

  const handleReloadDisk = async () => {
    setReloading(true);
    setError(null);
    setNotice(null);
    try {
      const resp = await reloadDiskPlugins();
      setPlugins(resp.plugins);
      setAllowScriptPlugins(resp.allowScriptPlugins);
      notifyCount(resp.plugins);
      setNotice(`已热重载 plugins/ 目录，当前共 ${resp.plugins.length} 个插件`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "热重载本地插件目录失败");
    } finally {
      setReloading(false);
    }
  };

  const handleInstallManifest = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = manifestDraft.trim();
    if (!trimmed) {
      setError("请输入插件 Manifest (JSON 或 YAML)");
      return;
    }
    setInstalling(true);
    setError(null);
    setNotice(null);
    try {
      const installed = await installPluginManifest(trimmed);
      setPlugins((prev) => {
        const exists = prev.some((p) => p.pluginId === installed.pluginId);
        const next = exists
          ? prev.map((p) =>
              p.pluginId === installed.pluginId ? installed : p
            )
          : [installed, ...prev];
        notifyCount(next);
        return next;
      });
      setManifestDraft("");
      setImportOpen(false);
      setNotice(`已安装插件：${installed.manifest.name} (${installed.pluginId})`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "安装插件失败");
    } finally {
      setInstalling(false);
    }
  };

  const handleToggleEnabled = async (plugin: InstalledPluginRecord) => {
    setBusyPluginId(plugin.pluginId);
    setError(null);
    try {
      const updated = await setPluginEnabled(plugin.pluginId, !plugin.enabled);
      setPlugins((prev) => {
        const next = prev.map((p) =>
          p.pluginId === updated.pluginId ? updated : p
        );
        notifyCount(next);
        return next;
      });
    } catch (err) {
      setError(err instanceof Error ? err.message : "更新插件启停状态失败");
    } finally {
      setBusyPluginId(null);
    }
  };

  const handleUninstall = async (pluginId: string) => {
    setBusyPluginId(pluginId);
    setError(null);
    setNotice(null);
    try {
      await uninstallPlugin(pluginId);
      setPlugins((prev) => {
        const next = prev.filter((p) => p.pluginId !== pluginId);
        notifyCount(next);
        return next;
      });
      setNotice(`已卸载插件：${pluginId}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "卸载插件失败");
    } finally {
      setBusyPluginId(null);
    }
  };

  const openToolTester = (plugin: InstalledPluginRecord) => {
    const firstTool = plugin.manifest.tools?.[0]?.name ?? "";
    if (testingPluginId === plugin.pluginId) {
      setTestingPluginId(null);
      setTestingOutput(null);
      return;
    }
    setTestingPluginId(plugin.pluginId);
    setTestingToolName(firstTool);
    setTestingArgsJson("{}");
    setTestingOutput(null);
  };

  const handleRunTestTool = async (pluginId: string) => {
    if (!testingToolName) {
      return;
    }
    setTestingBusy(true);
    setError(null);
    setTestingOutput(null);
    try {
      const parsed = JSON.parse(testingArgsJson || "{}") as Record<
        string,
        unknown
      >;
      const resp = await testPluginTool(pluginId, testingToolName, parsed);
      setTestingOutput(resp.output || "(无输出)");
    } catch (err) {
      setError(err instanceof Error ? err.message : "试运行插件工具失败");
    } finally {
      setTestingBusy(false);
    }
  };

  return (
    <div data-testid="plugin-registry-tab" className="space-y-4">
      {/* Header Bar */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-subtle pb-3">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="text-sm font-semibold text-[var(--text-primary)]">
            热插拔插件中心
          </h2>
          <span className="rounded border border-subtle bg-elevated px-1.5 py-0.5 font-mono text-[11px] text-[var(--text-secondary)]">
            {plugins.length} 个插件
          </span>
          {allowScriptPlugins ? (
            <span className="inline-flex items-center gap-1 rounded border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:text-emerald-300">
              <ShieldCheck className="h-3 w-3" />
              本机脚本插件已开启
            </span>
          ) : (
            <span className="inline-flex items-center gap-1 rounded border border-amber-500/30 bg-amber-500/10 px-2 py-0.5 text-[11px] font-medium text-amber-700 dark:text-amber-300">
              <ShieldAlert className="h-3 w-3" />
              脚本插件已禁用（多租户安全模式）
            </span>
          )}
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            disabled={reloading}
            data-testid="plugins-reload-disk-btn"
            onClick={() => void handleReloadDisk()}
            className="inline-flex items-center gap-1.5 rounded-md border border-subtle bg-surface px-2.5 py-1.5 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:border-strong hover:text-[var(--text-primary)] disabled:opacity-50"
          >
            {reloading ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <FolderSync className="h-3.5 w-3.5" />
            )}
            <span>热重载 plugins/</span>
          </button>

          <button
            type="button"
            data-testid="plugins-toggle-import-btn"
            onClick={() => setImportOpen((v) => !v)}
            className="studio-ink-btn inline-flex items-center gap-1.5 rounded-md px-2.5 py-1.5 text-xs font-medium transition-opacity"
          >
            <Plus className="h-3.5 w-3.5" />
            <span>导入插件 (JSON/YAML)</span>
          </button>
        </div>
      </div>

      {/* Feedback Banners */}
      {error && (
        <div className="flex items-center justify-between gap-2 rounded-md border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-700 dark:text-rose-300">
          <span className="flex items-center gap-1.5">
            <AlertCircle className="h-3.5 w-3.5 shrink-0" />
            {error}
          </span>
          <button
            type="button"
            onClick={() => setError(null)}
            aria-label="关闭错误"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {notice && (
        <div className="flex items-center justify-between gap-2 rounded-md border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-700 dark:text-emerald-300">
          <span className="flex items-center gap-1.5">
            <CheckCircle2 className="h-3.5 w-3.5 shrink-0" />
            {notice}
          </span>
          <button
            type="button"
            onClick={() => setNotice(null)}
            aria-label="关闭提示"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {/* Import Manifest Drawer */}
      {importOpen && (
        <form
          onSubmit={(e) => void handleInstallManifest(e)}
          data-testid="plugin-import-drawer"
          className="space-y-2.5 rounded-md border border-strong bg-surface p-3"
        >
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-semibold text-[var(--text-primary)]">
              粘贴插件 Manifest (YAML / JSON)
            </span>
            <button
              type="button"
              data-testid="plugin-fill-sample-btn"
              onClick={() => setManifestDraft(SAMPLE_MANIFEST_YAML)}
              className="rounded border border-subtle bg-canvas px-2 py-0.5 text-[11px] text-[var(--text-secondary)] hover:border-strong hover:text-[var(--text-primary)]"
            >
              填入示例 YAML 模板
            </button>
          </div>
          <textarea
            rows={8}
            data-testid="plugin-manifest-textarea"
            value={manifestDraft}
            onChange={(e) => setManifestDraft(e.target.value)}
            placeholder="粘贴 plugin.yaml 或 JSON 清单..."
            className="w-full rounded-md border border-subtle bg-canvas p-2.5 font-mono text-xs text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:border-strong focus:outline-none"
          />
          <div className="flex items-center justify-end gap-2">
            <button
              type="button"
              onClick={() => setImportOpen(false)}
              className="rounded-md border border-subtle bg-canvas px-3 py-1.5 text-xs text-[var(--text-secondary)] hover:border-strong"
            >
              取消
            </button>
            <button
              type="submit"
              disabled={installing}
              data-testid="plugin-install-submit-btn"
              className="studio-ink-btn inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium disabled:opacity-50"
            >
              {installing && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
              <span>安装插件</span>
            </button>
          </div>
        </form>
      )}

      {/* Plugin List */}
      {loading ? (
        <div className="flex items-center gap-2 py-8 text-xs text-[var(--text-muted)]">
          <Loader2 className="h-4 w-4 animate-spin" />
          <span>正在加载插件清单...</span>
        </div>
      ) : plugins.length === 0 ? (
        <div className="rounded-md border border-subtle bg-surface px-4 py-8 text-center">
          <Puzzle className="mx-auto h-6 w-6 text-[var(--text-muted)] opacity-60" />
          <p className="mt-2 text-xs font-medium text-[var(--text-primary)]">
            当前工作区尚未安装插件
          </p>
          <p className="mt-1 text-[11px] text-[var(--text-muted)]">
            可将插件放入本地 <code className="font-mono">plugins/</code> 目录并点击热重载，或直接导入 YAML/JSON 清单。
          </p>
        </div>
      ) : (
        <div className="divide-y divide-[var(--border-subtle)] rounded-md border border-subtle bg-surface">
          {plugins.map((plugin) => {
            const m = plugin.manifest;
            const presetsCount = m.presets?.length ?? 0;
            const toolsCount = m.tools?.length ?? 0;
            const hooksCount = m.hooks?.length ?? 0;
            const isBusy = busyPluginId === plugin.pluginId;
            const isTesting = testingPluginId === plugin.pluginId;

            return (
              <div
                key={plugin.pluginId}
                data-testid={`plugin-row-${plugin.pluginId}`}
                className="px-3.5 py-3"
              >
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span
                        className={`h-2 w-2 rounded-full ${
                          plugin.enabled
                            ? "bg-[var(--status-online)]"
                            : "bg-[var(--text-muted)]"
                        }`}
                      />
                      <span className="text-xs font-semibold text-[var(--text-primary)]">
                        {m.name}
                      </span>
                      <span className="font-mono text-[11px] text-[var(--text-muted)]">
                        v{m.version}
                      </span>
                      <span className="rounded border border-subtle bg-canvas px-1.5 py-[1px] font-mono text-[10px] text-[var(--text-secondary)]">
                        {plugin.pluginId}
                      </span>
                      <span className="rounded border border-subtle bg-elevated px-1.5 py-[1px] font-mono text-[10px] text-[var(--text-muted)]">
                        {plugin.source}
                      </span>
                      <span className="rounded border border-subtle bg-elevated px-1.5 py-[1px] font-mono text-[10px] text-[var(--text-secondary)]">
                        {m.kind}
                      </span>
                    </div>

                    {m.description && (
                      <p className="mt-1 text-xs text-[var(--text-secondary)]">
                        {m.description}
                      </p>
                    )}

                    <div className="mt-1.5 flex flex-wrap items-center gap-3 font-mono text-[10px] text-[var(--text-muted)]">
                      <span>presets: {presetsCount}</span>
                      <span>tools: {toolsCount}</span>
                      <span>hooks: {hooksCount}</span>
                      {m.exposeToMcp && <span>MCP: exposed</span>}
                    </div>
                  </div>

                  <div className="flex shrink-0 items-center gap-2">
                    {toolsCount > 0 && (
                      <button
                        type="button"
                        data-testid={`plugin-test-tool-btn-${plugin.pluginId}`}
                        onClick={() => openToolTester(plugin)}
                        className="inline-flex items-center gap-1 rounded border border-subtle bg-canvas px-2 py-1 text-[11px] font-medium text-[var(--text-secondary)] hover:border-strong hover:text-[var(--text-primary)]"
                      >
                        <Play className="h-3 w-3" />
                        <span>试运行工具</span>
                      </button>
                    )}

                    <button
                      type="button"
                      disabled={isBusy}
                      data-testid={`plugin-toggle-${plugin.pluginId}`}
                      onClick={() => void handleToggleEnabled(plugin)}
                      className={`rounded border px-2.5 py-1 text-[11px] font-medium transition-colors disabled:opacity-50 ${
                        plugin.enabled
                          ? "border-strong bg-elevated text-[var(--text-primary)]"
                          : "border-subtle bg-canvas text-[var(--text-muted)] hover:border-strong hover:text-[var(--text-primary)]"
                      }`}
                    >
                      {plugin.enabled ? "已启用" : "已禁用"}
                    </button>

                    {plugin.source === "store" && (
                      <button
                        type="button"
                        disabled={isBusy}
                        data-testid={`plugin-uninstall-${plugin.pluginId}`}
                        onClick={() => void handleUninstall(plugin.pluginId)}
                        className="inline-flex items-center gap-1 rounded border border-subtle bg-canvas px-2 py-1 text-[11px] text-[var(--status-danger)] hover:border-rose-500/40 hover:bg-rose-500/10 disabled:opacity-50"
                      >
                        <Trash2 className="h-3 w-3" />
                        <span>卸载</span>
                      </button>
                    )}
                  </div>
                </div>

                {/* Inline Tool Tester */}
                {isTesting && m.tools && m.tools.length > 0 && (
                  <div className="mt-3 space-y-2 rounded-md border border-subtle bg-canvas p-2.5">
                    <div className="flex flex-wrap items-center gap-2">
                      <select
                        aria-label="选择要试运行的插件工具"
                        value={testingToolName}
                        onChange={(e) => setTestingToolName(e.target.value)}
                        className="rounded border border-subtle bg-surface px-2 py-1 font-mono text-xs text-[var(--text-primary)] focus:border-strong focus:outline-none"
                      >
                        {m.tools.map((tool) => (
                          <option key={tool.name} value={tool.name}>
                            {tool.name}
                          </option>
                        ))}
                      </select>
                      <input
                        type="text"
                        value={testingArgsJson}
                        onChange={(e) => setTestingArgsJson(e.target.value)}
                        placeholder='{"key": "value"}'
                        className="min-w-[180px] flex-1 rounded border border-subtle bg-surface px-2 py-1 font-mono text-xs text-[var(--text-primary)] focus:border-strong focus:outline-none"
                      />
                      <button
                        type="button"
                        disabled={testingBusy}
                        onClick={() => void handleRunTestTool(plugin.pluginId)}
                        className="studio-ink-btn inline-flex items-center gap-1 rounded px-2.5 py-1 text-[11px] font-medium disabled:opacity-50"
                      >
                        {testingBusy ? (
                          <Loader2 className="h-3 w-3 animate-spin" />
                        ) : (
                          <Play className="h-3 w-3" />
                        )}
                        <span>执行</span>
                      </button>
                    </div>
                    {testingOutput !== null && (
                      <pre className="max-h-40 overflow-auto whitespace-pre-wrap rounded border border-subtle bg-surface p-2 font-mono text-[11px] text-[var(--text-secondary)]">
                        {testingOutput}
                      </pre>
                    )}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
};
