import type {
  UpdateManifestItem,
  UpdateStatus,
} from "@aerotest/protocol";
import {
  AlertCircle,
  CheckCircle2,
  Download,
  FileArchive,
  Loader2,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  X,
} from "lucide-react";
import React, { useCallback, useEffect, useState } from "react";
import {
  applyUpdate,
  checkUpdates,
  downloadDiagnosticsBundle,
  getDiagnosticsBundleUrl,
  getUpdateStatus,
} from "../lib/api";

export interface UpdaterDiagModalProps {
  open: boolean;
  onClose: () => void;
}

const STATE_LABELS: Record<string, string> = {
  idle: "空闲就绪",
  checking: "正在检查更新源...",
  downloading: "正在流式下载组件...",
  verifying: "正在校验 SHA-256 签名...",
  ready: "热更新已就绪",
  failed: "更新异常",
};

export const UpdaterDiagModal: React.FC<UpdaterDiagModalProps> = ({
  open,
  onClose,
}) => {
  const [status, setStatus] = useState<UpdateStatus | null>(null);
  const [items, setItems] = useState<UpdateManifestItem[]>([]);
  const [checking, setChecking] = useState(false);
  const [applyingComponent, setApplyingComponent] = useState<string | null>(
    null
  );
  const [downloadingDiag, setDownloadingDiag] = useState(false);
  const [diagSuccess, setDiagSuccess] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [hasCheckedOnce, setHasCheckedOnce] = useState(false);

  const refreshStatus = useCallback(async () => {
    try {
      const st = await getUpdateStatus();
      setStatus(st);
    } catch {
      // Non-fatal initial status poll
    }
  }, []);

  useEffect(() => {
    if (!open) {
      return;
    }
    setError(null);
    setDiagSuccess(false);
    void refreshStatus();
  }, [open, refreshStatus]);

  // Poll live progress while updater is actively checking, applying, downloading or verifying
  const shouldPollStatus =
    open &&
    (applyingComponent !== null ||
      checking ||
      status?.state === "checking" ||
      status?.state === "downloading" ||
      status?.state === "verifying");

  useEffect(() => {
    if (!shouldPollStatus) {
      return;
    }
    const timer = setInterval(() => {
      void refreshStatus();
    }, 600);
    return () => clearInterval(timer);
  }, [shouldPollStatus, refreshStatus]);

  if (!open) {
    return null;
  }

  const handleCheckUpdates = async () => {
    setChecking(true);
    setError(null);
    try {
      const resp = await checkUpdates();
      setItems(resp.items);
      setStatus(resp.status);
      setHasCheckedOnce(true);
    } catch (err) {
      setError(err instanceof Error ? err.message : "检查热更新失败");
    } finally {
      setChecking(false);
    }
  };

  const handleApplyItem = async (item: UpdateManifestItem) => {
    setApplyingComponent(item.component);
    setError(null);
    try {
      const st = await applyUpdate({
        component: item.component,
        version: item.version,
        downloadUrl: item.downloadUrl,
        sha256: item.sha256,
      });
      setStatus(st);
    } catch (err) {
      setError(err instanceof Error ? err.message : "应用热更新失败");
      void refreshStatus();
    } finally {
      setApplyingComponent(null);
    }
  };

  const handleExportDiagnostics = async () => {
    setDownloadingDiag(true);
    setError(null);
    setDiagSuccess(false);
    try {
      await downloadDiagnosticsBundle();
      setDiagSuccess(true);
    } catch (err) {
      setError(err instanceof Error ? err.message : "导出脱敏诊断包失败");
    } finally {
      setDownloadingDiag(false);
    }
  };

  const pct = Math.min(100, Math.max(0, status?.progressPct ?? 0));
  const isBusyState =
    status?.state === "checking" ||
    status?.state === "downloading" ||
    status?.state === "verifying";

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="系统热更新与脱敏诊断中心"
      data-testid="updater-diag-modal"
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4 backdrop-blur-sm"
    >
      <div className="w-full max-w-xl overflow-hidden rounded-2xl border border-subtle bg-surface shadow-2xl">
        {/* Header */}
        <div className="flex items-center justify-between border-b border-subtle bg-canvas/70 px-5 py-3.5">
          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-blue-600/15 text-blue-600 dark:text-blue-400">
              <Sparkles className="h-4 w-4" />
            </div>
            <div>
              <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                系统热更新与脱敏诊断中心
              </h2>
              <p className="text-[11px] text-[var(--text-muted)]">
                SHA-256 签名热更校验 · 一键导出零敏感信息排障包
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭热更新与诊断弹窗"
            className="rounded-lg p-1.5 text-[var(--text-muted)] transition-colors hover:bg-slate-500/15 hover:text-[var(--text-primary)]"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="max-h-[76vh] space-y-4 overflow-y-auto p-5">
          {error && (
            <div
              role="alert"
              className="flex items-center gap-2 rounded-xl border border-rose-500/35 bg-rose-500/10 px-3.5 py-2.5 text-xs text-rose-700 dark:text-rose-300"
            >
              <AlertCircle className="h-4 w-4 shrink-0" />
              <span className="break-all">{error}</span>
            </div>
          )}

          {/* Section 1: SHA-256 Hot Updater */}
          <section className="space-y-3 rounded-xl border border-subtle bg-canvas/45 p-4">
            <div className="flex items-center justify-between gap-2">
              <div>
                <div className="flex items-center gap-2">
                  <span className="text-xs font-semibold text-[var(--text-primary)]">
                    组件热更新 (Web / Agent / Scrcpy)
                  </span>
                  {status && (
                    <span
                      className={`rounded-full px-2 py-0.5 font-mono text-[10px] font-semibold ${
                        status.state === "ready"
                          ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300"
                          : status.state === "failed"
                            ? "bg-rose-500/15 text-rose-700 dark:text-rose-300"
                            : isBusyState
                              ? "bg-blue-500/15 text-blue-700 dark:text-blue-300"
                              : "bg-slate-500/15 text-[var(--text-secondary)]"
                      }`}
                    >
                      {STATE_LABELS[status.state] ?? status.state}
                    </span>
                  )}
                </div>
                {status?.message && (
                  <p className="mt-1 text-[11px] text-[var(--text-muted)]">
                    {status.message}
                  </p>
                )}
              </div>

              <button
                type="button"
                disabled={checking || isBusyState}
                onClick={() => void handleCheckUpdates()}
                data-testid="check-updates-btn"
                className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg bg-blue-600 px-3 text-xs font-semibold text-white transition-colors hover:bg-blue-500 disabled:cursor-not-allowed disabled:opacity-60"
              >
                {checking ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <RefreshCw className="h-3.5 w-3.5" />
                )}
                <span>检查热更新</span>
              </button>
            </div>

            {/* Live Progress Bar */}
            {(isBusyState || pct > 0 || status?.state === "ready") && (
              <div className="space-y-1">
                <div className="flex items-center justify-between font-mono text-[11px] text-[var(--text-secondary)]">
                  <span>
                    {status?.component
                      ? `${status.component} ${status.version || ""}`
                      : "校验与同步进度"}
                  </span>
                  <span className="tabular-nums">{pct}%</span>
                </div>
                <div
                  role="progressbar"
                  aria-valuenow={pct}
                  aria-valuemin={0}
                  aria-valuemax={100}
                  className="h-2 w-full overflow-hidden rounded-full bg-slate-500/15"
                >
                  <div
                    style={{ width: `${pct}%` }}
                    className={`h-full rounded-full transition-all duration-200 ${
                      status?.state === "failed"
                        ? "bg-rose-500"
                        : status?.state === "ready"
                          ? "bg-emerald-500"
                          : "bg-blue-600"
                    }`}
                  />
                </div>
              </div>
            )}

            {/* Manifest Items List */}
            {items.length > 0 ? (
              <div className="space-y-2 pt-1">
                {items.map((item) => {
                  const isApplying = applyingComponent === item.component;
                  return (
                    <div
                      key={`${item.component}-${item.version}`}
                      className="flex items-center justify-between gap-3 rounded-xl border border-subtle bg-surface p-3"
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-2">
                          <span className="font-mono text-xs font-semibold text-[var(--text-primary)]">
                            {item.component}
                          </span>
                          <span className="rounded bg-blue-500/10 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-blue-600 dark:text-blue-400">
                            v{item.version}
                          </span>
                        </div>
                        {item.releaseNotes && (
                          <p className="mt-1 truncate text-[11px] text-[var(--text-secondary)]">
                            {item.releaseNotes}
                          </p>
                        )}
                        <div className="mt-1 truncate font-mono text-[10px] text-[var(--text-muted)]">
                          SHA-256: {item.sha256.slice(0, 16)}...
                        </div>
                      </div>
                      <button
                        type="button"
                        disabled={Boolean(applyingComponent) || isBusyState}
                        onClick={() => void handleApplyItem(item)}
                        className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg border border-blue-500/40 bg-blue-500/10 px-3 text-xs font-semibold text-blue-700 transition-colors hover:bg-blue-600 hover:text-white dark:text-blue-300 dark:hover:bg-blue-600 dark:hover:text-white disabled:cursor-not-allowed disabled:opacity-50"
                      >
                        {isApplying ? (
                          <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        ) : (
                          <Download className="h-3.5 w-3.5" />
                        )}
                        <span>立即热更新</span>
                      </button>
                    </div>
                  );
                })}
              </div>
            ) : (
              hasCheckedOnce && (
                <div className="flex items-center gap-2 rounded-lg border border-subtle bg-surface/70 px-3 py-2 text-xs text-[var(--text-secondary)]">
                  <CheckCircle2 className="h-4 w-4 text-emerald-500" />
                  <span>
                    {status?.message ||
                      "当前未检测到待安装的更新包，核心组件已处于就绪状态。"}
                  </span>
                </div>
              )
            )}
          </section>

          {/* Section 2: Redacted Diagnostics Bundle Export */}
          <section className="space-y-3 rounded-xl border border-subtle bg-canvas/45 p-4">
            <div className="flex items-start justify-between gap-3">
              <div className="space-y-1">
                <div className="flex items-center gap-2">
                  <FileArchive className="h-4 w-4 text-emerald-500" />
                  <span className="text-xs font-semibold text-[var(--text-primary)]">
                    一键导出脱敏诊断包 (.zip)
                  </span>
                </div>
                <p className="text-[11px] leading-relaxed text-[var(--text-muted)]">
                  自动打包运行时版本、在线真机矩阵快照、Agent 节点状态、近期自动化执行摘要与运行日志，并强制脱敏清洗所有{" "}
                  <code className="font-mono">Token / Secret / Cookie / Password</code>。
                </p>
              </div>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
              <a
                href={getDiagnosticsBundleUrl()}
                download
                onClick={(e) => {
                  e.preventDefault();
                  if (!downloadingDiag) {
                    void handleExportDiagnostics();
                  }
                }}
                data-testid="diagnostics-direct-link"
                className="inline-flex items-center gap-1.5 font-mono text-[11px] text-blue-600 underline-offset-2 hover:underline dark:text-blue-400"
              >
                <ShieldCheck className="h-3.5 w-3.5 text-emerald-500" />
                <span>{getDiagnosticsBundleUrl()}</span>
              </a>

              <button
                type="button"
                disabled={downloadingDiag}
                onClick={() => void handleExportDiagnostics()}
                data-testid="download-diagnostics-btn"
                className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-emerald-500/40 bg-emerald-500/10 px-3 text-xs font-semibold text-emerald-700 transition-colors hover:bg-emerald-600 hover:text-white dark:text-emerald-300 dark:hover:bg-emerald-600 dark:hover:text-white disabled:cursor-not-allowed disabled:opacity-60"
              >
                {downloadingDiag ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Download className="h-3.5 w-3.5" />
                )}
                <span>导出脱敏诊断包 (.zip)</span>
              </button>
            </div>

            {diagSuccess && (
              <div className="flex items-center gap-1.5 text-[11px] font-medium text-emerald-600 dark:text-emerald-400">
                <CheckCircle2 className="h-3.5 w-3.5" />
                <span>脱敏诊断包已生成并开始下载</span>
              </div>
            )}
          </section>
        </div>
      </div>
    </div>
  );
};
