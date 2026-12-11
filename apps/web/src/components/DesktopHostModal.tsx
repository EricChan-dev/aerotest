import {
  AlertCircle,
  Check,
  Copy,
  Cpu,
  Globe,
  Laptop,
  Loader2,
  Network,
  RefreshCw,
  Search,
  Sparkles,
  Terminal,
  Trash2,
  X,
} from "lucide-react";
import React, { useEffect, useMemo, useRef, useState } from "react";
import { safeCopyText } from "../lib/clipboard";
import type {
  AerotestDesktopBridge,
  DesktopConfig,
  DesktopMode,
  SidecarLogEntry,
  SidecarStatus,
} from "../types/desktop";
import { AILogDiagnosisModal } from "./AILogDiagnosisModal";

export interface DesktopHostModalProps {
  open: boolean;
  onClose: () => void;
  bridge: AerotestDesktopBridge;
  initialStatus: SidecarStatus | null;
}

const MAX_UI_LOGS = 600;

function formatLogTime(ts: number): string {
  const d = new Date(ts);
  const pad = (n: number, len = 2) => String(n).padStart(len, "0");
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}.${pad(d.getMilliseconds(), 3)}`;
}

export const DesktopHostModal: React.FC<DesktopHostModalProps> = ({
  open,
  onClose,
  bridge,
  initialStatus,
}) => {
  const [status, setStatus] = useState<SidecarStatus | null>(initialStatus);
  const [mode, setMode] = useState<DesktopMode>("local");
  const [localPort, setLocalPort] = useState<string>("18080");
  const [remoteServerUrl, setRemoteServerUrl] = useState<string>(
    "http://127.0.0.1:8080"
  );
  const [agentToken, setAgentToken] = useState<string>("");
  const [nodeName, setNodeName] = useState<string>("");

  const [logs, setLogs] = useState<SidecarLogEntry[]>([]);
  const [keyword, setKeyword] = useState<string>("");
  const [busy, setBusy] = useState<boolean>(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const [aiDiagOpen, setAiDiagOpen] = useState<boolean>(false);
  const [diagLogsSnapshot, setDiagLogsSnapshot] = useState<string>("");

  const logViewportRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    setStatus(initialStatus);
  }, [initialStatus]);

  useEffect(() => {
    if (!open) {
      return;
    }
    let cancelled = false;
    setErrorMsg(null);

    void Promise.all([
      bridge.getConfig(),
      bridge.getStatus(),
      bridge.getLogs(),
    ])
      .then(([cfg, st, history]: [DesktopConfig, SidecarStatus, SidecarLogEntry[]]) => {
        if (cancelled) return;
        setMode(cfg.mode);
        setLocalPort(String(cfg.localPort || 18080));
        setRemoteServerUrl(cfg.remoteServerUrl || "http://127.0.0.1:8080");
        setAgentToken(cfg.agentToken || "");
        setNodeName(cfg.nodeName || "");
        setStatus(st);
        setLogs(history.slice(-MAX_UI_LOGS));
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setErrorMsg(err instanceof Error ? err.message : String(err));
      });

    const unsubStatus = bridge.onStatusChange((next) => {
      if (!cancelled) {
        setStatus(next);
      }
    });

    const unsubLog = bridge.onLogLine((entry) => {
      if (!cancelled) {
        setLogs((prev) => {
          const next = [...prev, entry];
          return next.length > MAX_UI_LOGS
            ? next.slice(next.length - MAX_UI_LOGS)
            : next;
        });
      }
    });

    return () => {
      cancelled = true;
      unsubStatus();
      unsubLog();
    };
  }, [open, bridge]);

  useEffect(() => {
    if (!open) return;
    const el = logViewportRef.current;
    if (el) {
      el.scrollTop = el.scrollHeight;
    }
  }, [logs, open]);

  const filteredLogs = useMemo(() => {
    const q = keyword.trim().toLowerCase();
    if (!q) return logs;
    return logs.filter(
      (item) =>
        item.text.toLowerCase().includes(q) ||
        item.stream.toLowerCase().includes(q)
    );
  }, [logs, keyword]);

  if (!open) {
    return null;
  }

  const markCopied = (key: string, text: string) => {
    void safeCopyText(text);
    setCopiedKey(key);
    window.setTimeout(() => {
      setCopiedKey((cur) => (cur === key ? null : cur));
    }, 1500);
  };

  const handleApplyAndRestart = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErrorMsg(null);
    try {
      const parsedPort = Number(localPort);
      const safePort =
        Number.isInteger(parsedPort) && parsedPort >= 0 && parsedPort <= 65535
          ? parsedPort
          : 18080;

      const nextStatus = await bridge.updateConfigAndRestart({
        mode,
        localPort: safePort,
        remoteServerUrl: remoteServerUrl.trim(),
        agentToken: agentToken.trim(),
        nodeName: nodeName.trim(),
      });
      setStatus(nextStatus);
    } catch (err) {
      setErrorMsg(
        err instanceof Error ? err.message : "切换运行模式并重启引擎失败"
      );
    } finally {
      setBusy(false);
    }
  };

  const handleRestartOnly = async () => {
    setBusy(true);
    setErrorMsg(null);
    try {
      const nextStatus = await bridge.restartSidecar();
      setStatus(nextStatus);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "重启引擎失败");
    } finally {
      setBusy(false);
    }
  };

  const handleClearLogs = async () => {
    await bridge.clearLogs();
    setLogs([]);
  };

  const handleCopyLogs = () => {
    const text = filteredLogs
      .map(
        (l) => `[${formatLogTime(l.ts)}] [${l.stream.toUpperCase()}] ${l.text}`
      )
      .join("\n");
    markCopied("all-logs", text);
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4 backdrop-blur-sm"
      role="dialog"
      aria-modal="true"
      aria-label="桌面引擎与节点控制台"
      data-testid="desktop-host-modal"
    >
      <div className="flex max-h-[90vh] w-full max-w-4xl flex-col overflow-hidden rounded-2xl border border-subtle bg-surface shadow-2xl">
        {/* Top Header */}
        <div className="flex items-center justify-between border-b border-subtle px-6 py-4">
          <div className="flex items-center gap-3">
            <div className="flex h-9 w-9 items-center justify-center rounded-xl bg-blue-600/10 text-blue-600 dark:bg-blue-500/15 dark:text-blue-400">
              <Cpu className="h-5 w-5" />
            </div>
            <div>
              <div className="flex items-center gap-2.5">
                <h2 className="text-base font-semibold text-[var(--text-primary)]">
                  AeroTest 桌面双角色宿主与日志控制台
                </h2>
                {status && (
                  <span
                    className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-[11px] font-semibold ${
                      status.state === "running"
                        ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300"
                        : status.state === "error"
                          ? "bg-rose-500/15 text-rose-700 dark:text-rose-300"
                          : "bg-amber-500/15 text-amber-700 dark:text-amber-300"
                    }`}
                  >
                    <span
                      className={`h-1.5 w-1.5 rounded-full ${
                        status.state === "running"
                          ? "bg-emerald-500"
                          : status.state === "error"
                            ? "bg-rose-500"
                            : "bg-amber-500"
                      }`}
                    />
                    {status.state === "running"
                      ? `运行中${status.pid ? ` · PID ${status.pid}` : ""}`
                      : status.state === "error"
                        ? "引擎异常"
                        : "切换中"}
                  </span>
                )}
              </div>
              <p className="text-xs text-[var(--text-muted)]">
                支持「个人本机免登自用」、「本机局域网密码共享」与「接入企业集中 Server 贡献真机节点」一键热切换
              </p>
            </div>
          </div>

          <button
            type="button"
            onClick={onClose}
            aria-label="关闭桌面控制台"
            className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-subtle text-[var(--text-secondary)] transition-colors hover:bg-slate-500/10 hover:text-[var(--text-primary)]"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* Body */}
        <div className="flex-1 space-y-5 overflow-y-auto px-6 py-5">
          {errorMsg && (
            <div className="flex items-start gap-2.5 rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-3 text-xs text-rose-700 dark:text-rose-300">
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
              <span>{errorMsg}</span>
            </div>
          )}

          {/* Role Selection Form */}
          <form onSubmit={(e) => void handleApplyAndRestart(e)} className="space-y-4">
            <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
              {/* Mode 1: local */}
              <button
                type="button"
                data-testid="desktop-mode-local"
                onClick={() => setMode("local")}
                className={`flex flex-col items-start rounded-xl border p-3.5 text-left transition-all ${
                  mode === "local"
                    ? "border-blue-500 bg-blue-500/10 ring-1 ring-blue-500/30"
                    : "border-subtle bg-canvas/60 hover:border-blue-500/40"
                }`}
              >
                <div className="mb-1.5 flex items-center gap-2">
                  <Laptop className="h-4 w-4 text-blue-500" />
                  <span className="text-xs font-semibold text-[var(--text-primary)]">
                    本地极速自用
                  </span>
                </div>
                <p className="text-[11px] leading-relaxed text-[var(--text-secondary)]">
                  监听 <code>127.0.0.1</code> 免密直连，内置 Server + Agent 零拷贝托管本机 USB 真机。
                </p>
              </button>

              {/* Mode 2: lan_share */}
              <button
                type="button"
                data-testid="desktop-mode-lan_share"
                onClick={() => setMode("lan_share")}
                className={`flex flex-col items-start rounded-xl border p-3.5 text-left transition-all ${
                  mode === "lan_share"
                    ? "border-blue-500 bg-blue-500/10 ring-1 ring-blue-500/30"
                    : "border-subtle bg-canvas/60 hover:border-blue-500/40"
                }`}
              >
                <div className="mb-1.5 flex items-center gap-2">
                  <Globe className="h-4 w-4 text-emerald-500" />
                  <span className="text-xs font-semibold text-[var(--text-primary)]">
                    局域网共享
                  </span>
                </div>
                <p className="text-[11px] leading-relaxed text-[var(--text-secondary)]">
                  监听 <code>0.0.0.0</code> 并自动开启账号密码鉴权，生成局域网链接供团队成员浏览器访问。
                </p>
              </button>

              {/* Mode 3: cluster_agent */}
              <button
                type="button"
                data-testid="desktop-mode-cluster_agent"
                onClick={() => setMode("cluster_agent")}
                className={`flex flex-col items-start rounded-xl border p-3.5 text-left transition-all ${
                  mode === "cluster_agent"
                    ? "border-blue-500 bg-blue-500/10 ring-1 ring-blue-500/30"
                    : "border-subtle bg-canvas/60 hover:border-blue-500/40"
                }`}
              >
                <div className="mb-1.5 flex items-center gap-2">
                  <Network className="h-4 w-4 text-indigo-500" />
                  <span className="text-xs font-semibold text-[var(--text-primary)]">
                    接入企业集中 Server
                  </span>
                </div>
                <p className="text-[11px] leading-relaxed text-[var(--text-secondary)]">
                  以 <code>aerotest-agent</code> 节点角色将本机挂载真机汇入公司集中 Server 设备池。
                </p>
              </button>
            </div>

            {/* Dynamic Parameters by Mode */}
            {mode === "local" || mode === "lan_share" ? (
              <div className="rounded-xl border border-subtle bg-canvas/50 p-4">
                <div className="flex flex-wrap items-end justify-between gap-4">
                  <label className="flex flex-col gap-1.5">
                    <span className="text-xs font-medium text-[var(--text-secondary)]">
                      本地服务监听端口（冲突时自动分配空闲端口）
                    </span>
                    <input
                      type="number"
                      min={1024}
                      max={65535}
                      value={localPort}
                      onChange={(e) => setLocalPort(e.target.value)}
                      className="h-9 w-44 rounded-lg border border-subtle bg-surface px-3 font-mono text-xs text-[var(--text-primary)] outline-none focus:border-blue-500"
                    />
                  </label>

                  {status?.activePort && (
                    <div className="text-xs text-[var(--text-muted)]">
                      当前生效地址：
                      <code className="ml-1 rounded bg-surface px-1.5 py-0.5 font-mono text-[var(--text-primary)]">
                        {status.targetWebUrl}
                      </code>
                    </div>
                  )}
                </div>

                {mode === "lan_share" && (
                  <div className="mt-3 border-t border-subtle pt-3">
                    <div className="mb-2 text-xs font-medium text-[var(--text-secondary)]">
                      本机局域网可访问链接（发给同网段同事即可在浏览器登录远控）：
                    </div>
                    {status && status.lanUrls.length > 0 ? (
                      <div className="flex flex-wrap gap-2">
                        {status.lanUrls.map((url) => (
                          <button
                            key={url}
                            type="button"
                            onClick={() => markCopied(url, url)}
                            className="inline-flex items-center gap-1.5 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-1 font-mono text-xs text-emerald-700 transition-colors hover:bg-emerald-500/20 dark:text-emerald-300"
                          >
                            <span>{url}</span>
                            {copiedKey === url ? (
                              <Check className="h-3.5 w-3.5" />
                            ) : (
                              <Copy className="h-3.5 w-3.5" />
                            )}
                          </button>
                        ))}
                      </div>
                    ) : (
                      <p className="text-xs text-[var(--text-muted)]">
                        点击下方「应用并热重启引擎」切换至局域网共享后，将在此显示本机 IPv4 访问地址。
                      </p>
                    )}
                  </div>
                )}
              </div>
            ) : (
              <div className="grid grid-cols-1 gap-3 rounded-xl border border-subtle bg-canvas/50 p-4 md:grid-cols-3">
                <label className="flex flex-col gap-1.5">
                  <span className="text-xs font-medium text-[var(--text-secondary)]">
                    集中 Server URL
                  </span>
                  <input
                    type="text"
                    required
                    placeholder="http://192.168.1.50:8080"
                    data-testid="desktop-input-server-url"
                    value={remoteServerUrl}
                    onChange={(e) => setRemoteServerUrl(e.target.value)}
                    className="h-9 rounded-lg border border-subtle bg-surface px-3 font-mono text-xs text-[var(--text-primary)] outline-none focus:border-blue-500"
                  />
                </label>

                <label className="flex flex-col gap-1.5">
                  <span className="text-xs font-medium text-[var(--text-secondary)]">
                    Agent Token
                  </span>
                  <input
                    type="password"
                    placeholder="AEROTEST_AGENT_TOKEN"
                    data-testid="desktop-input-agent-token"
                    value={agentToken}
                    onChange={(e) => setAgentToken(e.target.value)}
                    className="h-9 rounded-lg border border-subtle bg-surface px-3 font-mono text-xs text-[var(--text-primary)] outline-none focus:border-blue-500"
                  />
                </label>

                <label className="flex flex-col gap-1.5">
                  <span className="text-xs font-medium text-[var(--text-secondary)]">
                    本机节点名称
                  </span>
                  <input
                    type="text"
                    placeholder="QA-MacBook-Node"
                    data-testid="desktop-input-node-name"
                    value={nodeName}
                    onChange={(e) => setNodeName(e.target.value)}
                    className="h-9 rounded-lg border border-subtle bg-surface px-3 text-xs text-[var(--text-primary)] outline-none focus:border-blue-500"
                  />
                </label>
              </div>
            )}

            <div className="flex items-center justify-between gap-3">
              <span className="truncate font-mono text-[11px] text-[var(--text-muted)]">
                日志文件: {status?.logFilePath || "-"}
              </span>
              <div className="flex items-center gap-2.5">
                <button
                  type="button"
                  disabled={busy}
                  data-testid="desktop-btn-restart"
                  onClick={() => void handleRestartOnly()}
                  className="inline-flex h-9 items-center gap-1.5 rounded-lg border border-subtle bg-surface px-3.5 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:border-blue-500/40 hover:text-[var(--text-primary)] disabled:opacity-50"
                >
                  <RefreshCw
                    className={`h-3.5 w-3.5 ${busy ? "animate-spin" : ""}`}
                  />
                  重启引擎
                </button>
                <button
                  type="submit"
                  disabled={busy}
                  data-testid="desktop-btn-apply"
                  className="inline-flex h-9 items-center gap-1.5 rounded-lg bg-blue-600 px-4 text-xs font-semibold text-white shadow-sm transition-colors hover:bg-blue-500 disabled:opacity-50"
                >
                  {busy ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : null}
                  应用并热重启引擎
                </button>
              </div>
            </div>
          </form>

          {/* Live Sidecar Terminal Log Viewer */}
          <div className="overflow-hidden rounded-xl border border-slate-800 bg-slate-950 text-slate-200">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 bg-slate-900/90 px-3.5 py-2">
              <div className="flex items-center gap-2 text-xs font-medium text-slate-300">
                <Terminal className="h-3.5 w-3.5 text-emerald-400" />
                <span>Sidecar 实时运行日志</span>
                <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                  {filteredLogs.length} / {logs.length} 行 (上限 600)
                </span>
              </div>

              <div className="flex items-center gap-2">
                <div className="relative flex items-center">
                  <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-slate-500" />
                  <input
                    type="text"
                    value={keyword}
                    onChange={(e) => setKeyword(e.target.value)}
                    placeholder="过滤关键字..."
                    data-testid="desktop-log-filter"
                    className="h-7 w-44 rounded-md border border-slate-700 bg-slate-950 pl-8 pr-2.5 text-xs text-slate-200 placeholder-slate-500 outline-none focus:border-blue-500"
                  />
                </div>

                <button
                  type="button"
                  onClick={() => {
                    const snapshot = (
                      filteredLogs.length > 0 ? filteredLogs : logs
                    )
                      .slice(-180)
                      .map(
                        (l) =>
                          `[${formatLogTime(l.ts)}] [${l.stream.toUpperCase()}] ${l.text}`
                      )
                      .join("\n");
                    setDiagLogsSnapshot(snapshot);
                    setAiDiagOpen(true);
                  }}
                  data-testid="desktop-btn-ai-diagnose"
                  className="inline-flex h-7 items-center gap-1 rounded-md border border-indigo-500/45 bg-indigo-500/20 px-2.5 text-[11px] font-semibold text-indigo-200 transition-colors hover:bg-indigo-600 hover:text-white"
                >
                  <Sparkles className="h-3 w-3" />
                  <span>✨ AI 智能排障</span>
                </button>

                <button
                  type="button"
                  onClick={handleCopyLogs}
                  data-testid="desktop-btn-copy-logs"
                  className="inline-flex h-7 items-center gap-1 rounded-md border border-slate-700 bg-slate-800/80 px-2.5 text-[11px] font-medium text-slate-200 transition-colors hover:bg-slate-700"
                >
                  {copiedKey === "all-logs" ? (
                    <>
                      <Check className="h-3 w-3 text-emerald-400" />
                      已复制
                    </>
                  ) : (
                    <>
                      <Copy className="h-3 w-3" />
                      复制日志
                    </>
                  )}
                </button>

                <button
                  type="button"
                  onClick={() => void handleClearLogs()}
                  data-testid="desktop-btn-clear-logs"
                  className="inline-flex h-7 items-center gap-1 rounded-md border border-slate-700 bg-slate-800/80 px-2.5 text-[11px] font-medium text-slate-300 transition-colors hover:bg-slate-700"
                >
                  <Trash2 className="h-3 w-3" />
                  清空
                </button>
              </div>
            </div>

            <div
              ref={logViewportRef}
              data-testid="desktop-log-viewport"
              className="h-60 overflow-y-auto p-3 font-mono text-[11px] leading-relaxed"
            >
              {filteredLogs.length === 0 ? (
                <div className="flex h-full items-center justify-center text-xs text-slate-500">
                  {logs.length === 0
                    ? "暂无 Sidecar 输出日志"
                    : "没有匹配当前过滤关键字的日志"}
                </div>
              ) : (
                filteredLogs.map((entry) => (
                  <div
                    key={entry.seq}
                    className="flex gap-2 whitespace-pre-wrap break-all py-0.5 hover:bg-slate-900/60"
                  >
                    <span className="shrink-0 select-none text-slate-500">
                      {formatLogTime(entry.ts)}
                    </span>
                    <span
                      className={`shrink-0 select-none font-semibold ${
                        entry.stream === "stderr"
                          ? "text-amber-400"
                          : entry.stream === "system"
                            ? "text-sky-400"
                            : "text-emerald-400"
                      }`}
                    >
                      [{entry.stream.toUpperCase()}]
                    </span>
                    <span className="text-slate-200">{entry.text}</span>
                  </div>
                ))
              )}
            </div>
          </div>
        </div>
      </div>
      <AILogDiagnosisModal
        open={aiDiagOpen}
        onClose={() => setAiDiagOpen(false)}
        source="sidecar"
        deviceModel={nodeName || mode}
        title="桌面 Sidecar 引擎 AI 智能排障助手"
        logs={diagLogsSnapshot}
      />
    </div>
  );
};
