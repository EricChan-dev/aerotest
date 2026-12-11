import type {
  ExternalMCPConnector,
  ExternalMCPTransport,
  MCPOutboundProfile,
  MCPProfileMode,
} from "@aerotest/protocol";
import {
  AlertCircle,
  Check,
  CheckCircle2,
  Copy,
  Loader2,
  Plug,
  Plus,
  RefreshCw,
  Save,
  Trash2,
  X,
} from "lucide-react";
import React, { useCallback, useEffect, useState } from "react";
import {
  createExternalMCPConnector,
  deleteExternalMCPConnector,
  getMCPOutboundProfile,
  listExternalMCPConnectors,
  syncExternalMCPConnector,
  updateExternalMCPConnector,
  updateMCPOutboundProfile,
} from "../../lib/api";
import { copyTextToHostClipboard } from "../../lib/clipboard";
import { useWorkspaceStore } from "../../stores/workspaceStore";

export interface MCPConnectorsTabProps {
  onConnectorsChanged?: (count: number) => void;
}

const PROFILE_MODES: Array<{
  mode: MCPProfileMode;
  label: string;
  desc: string;
}> = [
  { mode: "readonly", label: "只读排障 (readonly)", desc: "仅暴露设备查询、截屏与日志读取" },
  { mode: "standard", label: "标准自动化 (standard)", desc: "支持 UI 点击、输入、应用管理与回归执行" },
  { mode: "full", label: "全权限含 Shell (full)", desc: "包含 ADB Shell 与全部高危控制能力" },
  { mode: "custom", label: "自定义白名单 (custom)", desc: "按工具名称精确放行" },
];

const MCP_SNIPPET = JSON.stringify(
  {
    mcpServers: {
      aerotest_stdio: {
        command: "aerotest-server",
        args: ["mcp"],
      },
      aerotest_http: {
        url: "http://127.0.0.1:8080/api/v1/mcp",
      },
    },
  },
  null,
  2
);

function slugifyConnectorName(name: string): string {
  const s = name
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "_")
    .replace(/^_+|_+$/g, "");
  return s || "mcp";
}

export const MCPConnectorsTab: React.FC<MCPConnectorsTabProps> = ({
  onConnectorsChanged,
}) => {
  const workspaceId = useWorkspaceStore((s) => s.workspaceId);

  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  // Outbound profile state
  const [profileMode, setProfileMode] = useState<MCPProfileMode>("standard");
  const [exposePluginTools, setExposePluginTools] = useState(true);
  const [allowedToolsText, setAllowedToolsText] = useState("");
  const [savingProfile, setSavingProfile] = useState(false);
  const [copiedSnippet, setCopiedSnippet] = useState(false);

  // Inbound connectors state
  const [connectors, setConnectors] = useState<ExternalMCPConnector[]>([]);
  const [allowStdio, setAllowStdio] = useState(false);
  const [formOpen, setFormOpen] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);

  const [nameDraft, setNameDraft] = useState("");
  const [descDraft, setDescDraft] = useState("");
  const [transportDraft, setTransportDraft] =
    useState<ExternalMCPTransport>("http");
  const [endpointDraft, setEndpointDraft] = useState("");
  const [commandDraft, setCommandDraft] = useState("");
  const [argsDraft, setArgsDraft] = useState("");
  const [headersDraft, setHeadersDraft] = useState("");
  const [timeoutDraft, setTimeoutDraft] = useState("15000");
  const [savingConnector, setSavingConnector] = useState(false);
  const [busyConnectorId, setBusyConnectorId] = useState<string | null>(null);

  const loadAll = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [profile, connResp] = await Promise.all([
        getMCPOutboundProfile(),
        listExternalMCPConnectors(),
      ]);
      setProfileMode(profile.mode || "standard");
      setExposePluginTools(Boolean(profile.exposePluginTools));
      setAllowedToolsText((profile.allowedTools ?? []).join(", "));
      setConnectors(connResp.connectors);
      setAllowStdio(connResp.allowStdio);
      onConnectorsChanged?.(connResp.connectors.filter((c) => c.enabled).length);
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载 MCP 网关配置失败");
    } finally {
      setLoading(false);
    }
  }, [onConnectorsChanged]);

  useEffect(() => {
    void loadAll();
  }, [workspaceId, loadAll]);

  const handleSaveProfile = async () => {
    setSavingProfile(true);
    setError(null);
    setNotice(null);
    try {
      const allowedTools = allowedToolsText
        .split(",")
        .map((t) => t.trim())
        .filter(Boolean);
      const payload: Partial<MCPOutboundProfile> = {
        mode: profileMode,
        exposePluginTools,
        allowedTools: profileMode === "custom" ? allowedTools : undefined,
      };
      const updated = await updateMCPOutboundProfile(payload);
      setProfileMode(updated.mode);
      setExposePluginTools(updated.exposePluginTools);
      setAllowedToolsText((updated.allowedTools ?? []).join(", "));
      setNotice(`已保存出站 MCP Profile：${updated.mode}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存 MCP Profile 失败");
    } finally {
      setSavingProfile(false);
    }
  };

  const resetForm = () => {
    setEditingId(null);
    setNameDraft("");
    setDescDraft("");
    setTransportDraft("http");
    setEndpointDraft("");
    setCommandDraft("");
    setArgsDraft("");
    setHeadersDraft("");
    setTimeoutDraft("15000");
  };

  const openEditConnector = (c: ExternalMCPConnector) => {
    setEditingId(c.id);
    setNameDraft(c.name);
    setDescDraft(c.description || "");
    setTransportDraft(c.transport);
    setEndpointDraft(c.endpointUrl || "");
    setCommandDraft(c.command || "");
    setArgsDraft((c.args ?? []).join(" "));
    setHeadersDraft(
      c.headers && Object.keys(c.headers).length > 0
        ? JSON.stringify(c.headers, null, 2)
        : ""
    );
    setTimeoutDraft(String(c.timeoutMs || 15000));
    setFormOpen(true);
  };

  const handleSaveConnector = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!nameDraft.trim()) {
      setError("请填写外部 MCP 连接器名称");
      return;
    }
    let parsedHeaders: Record<string, string> | undefined;
    if (transportDraft === "http" && headersDraft.trim()) {
      try {
        const rawParsed: unknown = JSON.parse(headersDraft.trim());
        if (
          rawParsed === null ||
          typeof rawParsed !== "object" ||
          Array.isArray(rawParsed)
        ) {
          setError("请求头 Headers 需为键值对 JSON 对象（如 {\"Authorization\": \"Bearer ...\"}）");
          return;
        }
        const coerced: Record<string, string> = {};
        for (const [k, v] of Object.entries(
          rawParsed as Record<string, unknown>
        )) {
          if (typeof v !== "string") {
            setError(`请求头 Headers 中键 "${k}" 的值必须为字符串`);
            return;
          }
          coerced[k] = v;
        }
        parsedHeaders = coerced;
      } catch {
        setError("请求头 Headers 需为合法 JSON 对象");
        return;
      }
    }

    const editingConnector = editingId
      ? connectors.find((c) => c.id === editingId)
      : undefined;

    const input: Partial<ExternalMCPConnector> = {
      name: nameDraft.trim(),
      description: descDraft.trim() || undefined,
      transport: transportDraft,
      endpointUrl:
        transportDraft === "http" ? endpointDraft.trim() : undefined,
      command: transportDraft === "stdio" ? commandDraft.trim() : undefined,
      args:
        transportDraft === "stdio" && argsDraft.trim()
          ? argsDraft.trim().split(/\s+/)
          : undefined,
      headers: transportDraft === "http" ? parsedHeaders : undefined,
      timeoutMs: Math.max(1000, Number.parseInt(timeoutDraft, 10) || 15000),
      enabled: editingConnector ? editingConnector.enabled : true,
    };

    setSavingConnector(true);
    setError(null);
    setNotice(null);
    try {
      if (editingId) {
        const updated = await updateExternalMCPConnector(editingId, input);
        setConnectors((prev) => {
          const next = prev.map((c) => (c.id === updated.id ? updated : c));
          onConnectorsChanged?.(next.filter((c) => c.enabled).length);
          return next;
        });
        setNotice(`已更新外部 MCP 连接器：${updated.name}`);
      } else {
        const created = await createExternalMCPConnector(input);
        setConnectors((prev) => {
          const next = [created, ...prev];
          onConnectorsChanged?.(next.filter((c) => c.enabled).length);
          return next;
        });
        setNotice(`已添加外部 MCP 连接器：${created.name}`);
      }
      resetForm();
      setFormOpen(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存外部 MCP 连接器失败");
    } finally {
      setSavingConnector(false);
    }
  };

  const handleSyncConnector = async (id: string) => {
    setBusyConnectorId(id);
    setError(null);
    setNotice(null);
    try {
      const synced = await syncExternalMCPConnector(id);
      setConnectors((prev) =>
        prev.map((c) => (c.id === synced.id ? synced : c))
      );
      setNotice(
        `同步完成：发现 ${synced.cachedTools?.length ?? 0} 个外部 MCP 工具`
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : "同步外部 MCP 工具失败");
    } finally {
      setBusyConnectorId(null);
    }
  };

  const handleToggleConnector = async (c: ExternalMCPConnector) => {
    setBusyConnectorId(c.id);
    setError(null);
    try {
      const updated = await updateExternalMCPConnector(c.id, {
        ...c,
        enabled: !c.enabled,
      });
      setConnectors((prev) => {
        const next = prev.map((item) =>
          item.id === updated.id ? updated : item
        );
        onConnectorsChanged?.(next.filter((x) => x.enabled).length);
        return next;
      });
    } catch (err) {
      setError(err instanceof Error ? err.message : "切换连接器状态失败");
    } finally {
      setBusyConnectorId(null);
    }
  };

  const handleDeleteConnector = async (id: string) => {
    setBusyConnectorId(id);
    setError(null);
    setNotice(null);
    try {
      await deleteExternalMCPConnector(id);
      setConnectors((prev) => {
        const next = prev.filter((c) => c.id !== id);
        onConnectorsChanged?.(next.filter((x) => x.enabled).length);
        return next;
      });
      setNotice("已删除外部 MCP 连接器");
    } catch (err) {
      setError(err instanceof Error ? err.message : "删除外部 MCP 连接器失败");
    } finally {
      setBusyConnectorId(null);
    }
  };

  const handleCopySnippet = async () => {
    await copyTextToHostClipboard(MCP_SNIPPET);
    setCopiedSnippet(true);
    window.setTimeout(() => setCopiedSnippet(false), 1800);
  };

  if (loading) {
    return (
      <div className="flex items-center gap-2 py-8 text-xs text-[var(--text-muted)]">
        <Loader2 className="h-4 w-4 animate-spin" />
        <span>正在加载双向 MCP 网关配置...</span>
      </div>
    );
  }

  return (
    <div data-testid="mcp-connectors-tab" className="space-y-6">
      {error && (
        <div className="flex items-center justify-between gap-2 rounded-md border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-700 dark:text-rose-300">
          <span className="flex items-center gap-1.5">
            <AlertCircle className="h-3.5 w-3.5 shrink-0" />
            {error}
          </span>
          <button type="button" onClick={() => setError(null)} aria-label="关闭错误">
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
          <button type="button" onClick={() => setNotice(null)} aria-label="关闭提示">
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {/* Outbound MCP Profile Section */}
      <section className="rounded-md border border-subtle bg-surface p-4">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-subtle pb-3">
          <div>
            <h2 className="text-sm font-semibold text-[var(--text-primary)]">
              出站 MCP Server 权限策略 (Outbound Profile)
            </h2>
            <p className="mt-0.5 text-xs text-[var(--text-muted)]">
              控制 Cursor、Claude Code 等外部 AI 客户端连接 AeroTest 时可调用的工具边界。
            </p>
          </div>
          <button
            type="button"
            disabled={savingProfile}
            data-testid="mcp-save-profile-btn"
            onClick={() => void handleSaveProfile()}
            className="studio-ink-btn inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium disabled:opacity-50"
          >
            {savingProfile ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <Save className="h-3.5 w-3.5" />
            )}
            <span>保存 Profile</span>
          </button>
        </div>

        <div className="mt-3 grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-4">
          {PROFILE_MODES.map((item) => {
            const active = profileMode === item.mode;
            return (
              <button
                key={item.mode}
                type="button"
                data-testid={`mcp-profile-mode-${item.mode}`}
                onClick={() => setProfileMode(item.mode)}
                className={`rounded-md border p-2.5 text-left transition-colors ${
                  active
                    ? "border-strong bg-elevated text-[var(--text-primary)]"
                    : "border-subtle bg-canvas text-[var(--text-secondary)] hover:border-strong"
                }`}
              >
                <div className="text-xs font-semibold">{item.label}</div>
                <p className="mt-1 text-[11px] text-[var(--text-muted)]">
                  {item.desc}
                </p>
              </button>
            );
          })}
        </div>

        <div className="mt-3 space-y-2.5">
          <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-[var(--text-primary)]">
            <input
              type="checkbox"
              data-testid="mcp-expose-plugins-checkbox"
              checked={exposePluginTools}
              onChange={(e) => setExposePluginTools(e.target.checked)}
              className="rounded border-strong"
            />
            <span>向外部 MCP 暴露已启用的插件工具 (exposePluginTools)</span>
          </label>

          {profileMode === "custom" && (
            <div>
              <label className="mb-1 block text-[11px] font-medium text-[var(--text-secondary)]">
                自定义允许工具白名单（逗号分隔）
              </label>
              <input
                type="text"
                data-testid="mcp-allowed-tools-input"
                value={allowedToolsText}
                onChange={(e) => setAllowedToolsText(e.target.value)}
                placeholder="list_devices, take_screenshot, tap"
                className="w-full rounded-md border border-subtle bg-canvas px-2.5 py-1.5 font-mono text-xs text-[var(--text-primary)] focus:border-strong focus:outline-none"
              />
            </div>
          )}

          {/* Client Config Snippet */}
          <div className="rounded-md border border-subtle bg-canvas p-2.5">
            <div className="mb-1.5 flex items-center justify-between text-[11px]">
              <span className="font-mono text-[var(--text-muted)]">
                MCP 客户端配置片段 (stdio: aerotest-server mcp · HTTP: /api/v1/mcp)
              </span>
              <button
                type="button"
                onClick={() => void handleCopySnippet()}
                className="inline-flex items-center gap-1 rounded border border-subtle bg-surface px-2 py-0.5 text-[11px] text-[var(--text-secondary)] hover:border-strong hover:text-[var(--text-primary)]"
              >
                {copiedSnippet ? (
                  <>
                    <Check className="h-3 w-3 text-[var(--status-online)]" />
                    <span>已复制</span>
                  </>
                ) : (
                  <>
                    <Copy className="h-3 w-3" />
                    <span>复制配置</span>
                  </>
                )}
              </button>
            </div>
            <pre className="overflow-x-auto font-mono text-[11px] text-[var(--text-secondary)]">
              {MCP_SNIPPET}
            </pre>
          </div>
        </div>
      </section>

      {/* Inbound External MCP Connectors Section */}
      <section className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-subtle pb-2.5">
          <div>
            <h2 className="text-sm font-semibold text-[var(--text-primary)]">
              入站外部 MCP 连接器 (Inbound Connectors)
            </h2>
            <p className="mt-0.5 text-xs text-[var(--text-muted)]">
              接入 Jira、GitHub、数据库或业务测试数据 MCP Server，供 AI Workbench Agent 自动发现与调用。
            </p>
          </div>

          <button
            type="button"
            data-testid="mcp-add-connector-btn"
            onClick={() => {
              if (formOpen && !editingId) {
                setFormOpen(false);
              } else {
                resetForm();
                setFormOpen(true);
              }
            }}
            className="studio-ink-btn inline-flex items-center gap-1.5 rounded-md px-2.5 py-1.5 text-xs font-medium transition-opacity"
          >
            <Plus className="h-3.5 w-3.5" />
            <span>添加外部 MCP 连接器</span>
          </button>
        </div>

        {formOpen && (
          <form
            onSubmit={(e) => void handleSaveConnector(e)}
            data-testid="mcp-connector-form"
            className="space-y-3 rounded-md border border-strong bg-surface p-3.5"
          >
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label className="mb-1 block text-[11px] font-medium text-[var(--text-secondary)]">
                  连接器名称 *
                </label>
                <input
                  type="text"
                  required
                  data-testid="mcp-connector-name-input"
                  value={nameDraft}
                  onChange={(e) => setNameDraft(e.target.value)}
                  placeholder="例如：jira-mcp"
                  className="w-full rounded border border-subtle bg-canvas px-2.5 py-1.5 text-xs text-[var(--text-primary)] focus:border-strong focus:outline-none"
                />
              </div>

              <div>
                <label className="mb-1 block text-[11px] font-medium text-[var(--text-secondary)]">
                  传输协议 (Transport)
                </label>
                <select
                  aria-label="MCP 传输协议"
                  value={transportDraft}
                  onChange={(e) =>
                    setTransportDraft(e.target.value as ExternalMCPTransport)
                  }
                  className="w-full rounded border border-subtle bg-canvas px-2.5 py-1.5 text-xs text-[var(--text-primary)] focus:border-strong focus:outline-none"
                >
                  <option value="http">HTTP (Streamable JSON-RPC)</option>
                  {allowStdio && <option value="stdio">STDIO (本机子进程)</option>}
                </select>
              </div>

              {transportDraft === "http" ? (
                <div className="sm:col-span-2">
                  <label className="mb-1 block text-[11px] font-medium text-[var(--text-secondary)]">
                    Endpoint URL *
                  </label>
                  <input
                    type="text"
                    required
                    data-testid="mcp-connector-endpoint-input"
                    value={endpointDraft}
                    onChange={(e) => setEndpointDraft(e.target.value)}
                    placeholder="https://mcp.example.com/rpc"
                    className="w-full rounded border border-subtle bg-canvas px-2.5 py-1.5 font-mono text-xs text-[var(--text-primary)] focus:border-strong focus:outline-none"
                  />
                </div>
              ) : (
                <>
                  <div>
                    <label className="mb-1 block text-[11px] font-medium text-[var(--text-secondary)]">
                      Command *
                    </label>
                    <input
                      type="text"
                      required
                      value={commandDraft}
                      onChange={(e) => setCommandDraft(e.target.value)}
                      placeholder="npx"
                      className="w-full rounded border border-subtle bg-canvas px-2.5 py-1.5 font-mono text-xs text-[var(--text-primary)] focus:border-strong focus:outline-none"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-[11px] font-medium text-[var(--text-secondary)]">
                      Args (空格分隔)
                    </label>
                    <input
                      type="text"
                      value={argsDraft}
                      onChange={(e) => setArgsDraft(e.target.value)}
                      placeholder="-y @modelcontextprotocol/server-filesystem /tmp"
                      className="w-full rounded border border-subtle bg-canvas px-2.5 py-1.5 font-mono text-xs text-[var(--text-primary)] focus:border-strong focus:outline-none"
                    />
                  </div>
                </>
              )}

              <div>
                <label className="mb-1 block text-[11px] font-medium text-[var(--text-secondary)]">
                  描述
                </label>
                <input
                  type="text"
                  value={descDraft}
                  onChange={(e) => setDescDraft(e.target.value)}
                  placeholder="用途说明（可选）"
                  className="w-full rounded border border-subtle bg-canvas px-2.5 py-1.5 text-xs text-[var(--text-primary)] focus:border-strong focus:outline-none"
                />
              </div>

              <div>
                <label className="mb-1 block text-[11px] font-medium text-[var(--text-secondary)]">
                  超时时间 (ms)
                </label>
                <input
                  type="number"
                  min={1000}
                  max={120000}
                  value={timeoutDraft}
                  onChange={(e) => setTimeoutDraft(e.target.value)}
                  className="w-full rounded border border-subtle bg-canvas px-2.5 py-1.5 font-mono text-xs text-[var(--text-primary)] focus:border-strong focus:outline-none"
                />
              </div>

              {transportDraft === "http" && (
                <div className="sm:col-span-2">
                  <label className="mb-1 block text-[11px] font-medium text-[var(--text-secondary)]">
                    自定义 Headers (可选 JSON)
                  </label>
                  <input
                    type="text"
                    value={headersDraft}
                    onChange={(e) => setHeadersDraft(e.target.value)}
                    placeholder='{"Authorization": "Bearer ..."}'
                    className="w-full rounded border border-subtle bg-canvas px-2.5 py-1.5 font-mono text-xs text-[var(--text-primary)] focus:border-strong focus:outline-none"
                  />
                </div>
              )}
            </div>

            <div className="flex items-center justify-end gap-2">
              <button
                type="button"
                onClick={() => {
                  resetForm();
                  setFormOpen(false);
                }}
                className="rounded-md border border-subtle bg-canvas px-3 py-1.5 text-xs text-[var(--text-secondary)] hover:border-strong"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={savingConnector}
                data-testid="mcp-connector-submit-btn"
                className="studio-ink-btn inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium disabled:opacity-50"
              >
                {savingConnector && (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                )}
                <span>{editingId ? "保存修改" : "创建连接器"}</span>
              </button>
            </div>
          </form>
        )}

        {connectors.length === 0 ? (
          <div className="rounded-md border border-subtle bg-surface px-4 py-8 text-center">
            <Plug className="mx-auto h-6 w-6 text-[var(--text-muted)] opacity-60" />
            <p className="mt-2 text-xs font-medium text-[var(--text-primary)]">
              尚未配置外部 MCP 连接器
            </p>
            <p className="mt-1 text-[11px] text-[var(--text-muted)]">
              点击上方按钮接入第三方 MCP Server，同步后工具将自动注入 AI 工作台。
            </p>
          </div>
        ) : (
          <div className="divide-y divide-[var(--border-subtle)] rounded-md border border-subtle bg-surface">
            {connectors.map((c) => {
              const isBusy = busyConnectorId === c.id;
              const slug = slugifyConnectorName(c.name);
              const tools = c.cachedTools ?? [];

              return (
                <div
                  key={c.id}
                  data-testid={`mcp-connector-row-${c.id}`}
                  className="px-3.5 py-3"
                >
                  <div className="flex flex-wrap items-start justify-between gap-3">
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span
                          className={`h-2 w-2 rounded-full ${
                            c.enabled
                              ? c.lastError
                                ? "bg-[var(--status-warn)]"
                                : "bg-[var(--status-online)]"
                              : "bg-[var(--text-muted)]"
                          }`}
                        />
                        <span className="text-xs font-semibold text-[var(--text-primary)]">
                          {c.name}
                        </span>
                        <span className="rounded border border-subtle bg-elevated px-1.5 py-[1px] font-mono text-[10px] uppercase text-[var(--text-muted)]">
                          {c.transport}
                        </span>
                        <span className="truncate font-mono text-[11px] text-[var(--text-secondary)]">
                          {c.transport === "http"
                            ? c.endpointUrl
                            : `${c.command ?? ""} ${(c.args ?? []).join(" ")}`.trim()}
                        </span>
                      </div>

                      {c.description && (
                        <p className="mt-1 text-xs text-[var(--text-secondary)]">
                          {c.description}
                        </p>
                      )}

                      {c.lastError && (
                        <p className="mt-1 flex items-center gap-1 text-[11px] text-amber-700 dark:text-amber-300">
                          <AlertCircle className="h-3 w-3 shrink-0" />
                          <span>{c.lastError}</span>
                        </p>
                      )}

                      {tools.length > 0 && (
                        <div className="mt-2 flex flex-wrap gap-1.5">
                          {tools.map((tool) => (
                            <span
                              key={tool.name}
                              title={tool.description}
                              className="rounded border border-subtle bg-canvas px-1.5 py-0.5 font-mono text-[10px] text-[var(--text-secondary)]"
                            >
                              ext_{slug}__{tool.name}
                            </span>
                          ))}
                        </div>
                      )}
                    </div>

                    <div className="flex shrink-0 items-center gap-1.5">
                      <button
                        type="button"
                        disabled={isBusy}
                        data-testid={`mcp-sync-btn-${c.id}`}
                        onClick={() => void handleSyncConnector(c.id)}
                        className="inline-flex items-center gap-1 rounded border border-subtle bg-canvas px-2 py-1 text-[11px] font-medium text-[var(--text-secondary)] hover:border-strong hover:text-[var(--text-primary)] disabled:opacity-50"
                      >
                        {isBusy ? (
                          <Loader2 className="h-3 w-3 animate-spin" />
                        ) : (
                          <RefreshCw className="h-3 w-3" />
                        )}
                        <span>同步工具</span>
                      </button>

                      <button
                        type="button"
                        onClick={() => openEditConnector(c)}
                        className="rounded border border-subtle bg-canvas px-2 py-1 text-[11px] text-[var(--text-secondary)] hover:border-strong hover:text-[var(--text-primary)]"
                      >
                        编辑
                      </button>

                      <button
                        type="button"
                        disabled={isBusy}
                        onClick={() => void handleToggleConnector(c)}
                        className={`rounded border px-2 py-1 text-[11px] font-medium disabled:opacity-50 ${
                          c.enabled
                            ? "border-strong bg-elevated text-[var(--text-primary)]"
                            : "border-subtle bg-canvas text-[var(--text-muted)]"
                        }`}
                      >
                        {c.enabled ? "已启用" : "已禁用"}
                      </button>

                      <button
                        type="button"
                        disabled={isBusy}
                        data-testid={`mcp-delete-btn-${c.id}`}
                        onClick={() => void handleDeleteConnector(c.id)}
                        aria-label={`删除 ${c.name}`}
                        className="inline-flex items-center gap-1 rounded border border-subtle bg-canvas px-2 py-1 text-[11px] text-[var(--status-danger)] hover:border-rose-500/40 hover:bg-rose-500/10 disabled:opacity-50"
                      >
                        <Trash2 className="h-3 w-3" />
                      </button>
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </section>
    </div>
  );
};
