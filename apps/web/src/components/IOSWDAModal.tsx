import type {
  DeviceSnapshot,
  IOSDDIStatus,
  IOSWDAStatus,
} from "@aerotest/protocol";
import {
  AlertCircle,
  CheckCircle2,
  HardDrive,
  Loader2,
  RefreshCw,
  RotateCcw,
  Settings2,
  X,
} from "lucide-react";
import React, { useCallback, useEffect, useState } from "react";
import { configureIOSWDA, getIOSDDIStatus } from "../lib/api";
import { formatDeviceDisplayName } from "./DeviceCard";

export interface IOSWDAModalProps {
  device: DeviceSnapshot | null;
  onClose: () => void;
  onConfigured?: () => void;
}

export const IOSWDAModal: React.FC<IOSWDAModalProps> = ({
  device,
  onClose,
  onConfigured,
}) => {
  const [wdaUrlInput, setWdaUrlInput] = useState("");
  const [mjpegPortInput, setMjpegPortInput] = useState("9100");
  const [wdaStatus, setWdaStatus] = useState<IOSWDAStatus | null>(null);
  const [ddiStatus, setDdiStatus] = useState<IOSDDIStatus | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const probeCurrent = useCallback(async (targetSerial: string) => {
    setLoading(true);
    setError(null);
    try {
      const [wda, ddi] = await Promise.all([
        configureIOSWDA(targetSerial).catch(() => null),
        getIOSDDIStatus(targetSerial).catch(() => null),
      ]);
      if (wda) {
        setWdaStatus(wda);
      }
      if (ddi) {
        setDdiStatus(ddi);
      }
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!device) {
      return;
    }
    setWdaUrlInput(device.wdaUrl || "");
    setMjpegPortInput("9100");
    setWdaStatus(null);
    setDdiStatus(null);
    setError(null);
    void probeCurrent(device.serial);
  }, [device, probeCurrent]);

  if (!device) {
    return null;
  }

  const handleSaveWDA = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    setError(null);
    try {
      const portNum = Number.parseInt(mjpegPortInput, 10);
      const st = await configureIOSWDA(device.serial, {
        wdaUrl: wdaUrlInput.trim(),
        mjpegPort: Number.isFinite(portNum) && portNum > 0 ? portNum : 9100,
      });
      setWdaStatus(st);
      onConfigured?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存 WDA 配置失败");
    } finally {
      setLoading(false);
    }
  };

  const handleClearToUSBMux = async () => {
    setLoading(true);
    setError(null);
    try {
      const st = await configureIOSWDA(device.serial, { wdaUrl: "" });
      setWdaUrlInput("");
      setWdaStatus(st);
      onConfigured?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "恢复自动 usbmuxd 直连失败");
    } finally {
      setLoading(false);
    }
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="iOS WDA 与驱动镜像配置"
      data-testid="ios-wda-modal"
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4 backdrop-blur-sm"
    >
      <div className="w-full max-w-lg overflow-hidden rounded-2xl border border-subtle bg-surface shadow-2xl">
        <div className="flex items-center justify-between border-b border-subtle bg-canvas/70 px-5 py-3.5">
          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900">
              <Settings2 className="h-4 w-4" />
            </div>
            <div>
              <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                iOS WDA 与 DDI 驱动配置
              </h2>
              <p className="font-mono text-[11px] text-[var(--text-muted)]">
                {formatDeviceDisplayName(device)} · {device.serial}
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭 WDA 配置弹窗"
            className="rounded-lg p-1.5 text-[var(--text-muted)] hover:bg-slate-500/15 hover:text-[var(--text-primary)]"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="space-y-4 p-5">
          {error && (
            <div
              role="alert"
              className="flex items-center gap-2 rounded-xl border border-rose-500/35 bg-rose-500/10 px-3.5 py-2 text-xs text-rose-700 dark:text-rose-300"
            >
              <AlertCircle className="h-4 w-4 shrink-0" />
              <span className="break-all">{error}</span>
            </div>
          )}

          {/* DDI Readiness Card */}
          <div className="rounded-xl border border-subtle bg-canvas/50 p-3.5 text-xs">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2 font-semibold text-[var(--text-primary)]">
                <HardDrive className="h-4 w-4 text-indigo-500" />
                <span>DeveloperDiskImage (iOS {device.androidVersion || "--"})</span>
              </div>
              {ddiStatus ? (
                <span
                  className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-semibold ${
                    ddiStatus.ready
                      ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300"
                      : "bg-amber-500/15 text-amber-700 dark:text-amber-300"
                  }`}
                >
                  {ddiStatus.ready ? (
                    <>
                      <CheckCircle2 className="h-3 w-3" />
                      <span>已就绪 ({ddiStatus.source || "local"})</span>
                    </>
                  ) : (
                    <span>待挂载 DDI</span>
                  )}
                </span>
              ) : (
                <span className="text-[11px] text-[var(--text-muted)]">
                  检测中...
                </span>
              )}
            </div>
            {ddiStatus?.message && (
              <p className="mt-1.5 break-all text-[11px] text-[var(--text-muted)]">
                {ddiStatus.message}
              </p>
            )}
          </div>

          {/* WDA Probe Status */}
          {wdaStatus && (
            <div
              className={`rounded-xl border p-3.5 text-xs ${
                wdaStatus.reachable
                  ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-800 dark:text-emerald-200"
                  : "border-amber-500/30 bg-amber-500/10 text-amber-800 dark:text-amber-200"
              }`}
            >
              <div className="flex items-center justify-between font-semibold">
                <span>
                  {wdaStatus.reachable
                    ? "WebDriverAgent 在线可达"
                    : "WebDriverAgent 暂未响应"}
                </span>
                <span className="font-mono text-[11px]">
                  {wdaStatus.wdaUrl} (MJPEG:{wdaStatus.mjpegPort})
                </span>
              </div>
              {wdaStatus.sessionId && (
                <div className="mt-1 font-mono text-[11px]">
                  Session: {wdaStatus.sessionId}
                </div>
              )}
              {wdaStatus.message && (
                <div className="mt-1 break-all text-[11px] opacity-90">
                  {wdaStatus.message}
                </div>
              )}
            </div>
          )}

          {/* WDA Override Form */}
          <form onSubmit={handleSaveWDA} className="space-y-3">
            <div>
              <label className="block text-xs font-medium text-[var(--text-secondary)]">
                自定义 WDA 地址 (留空则使用纯 Go usbmuxd 免 iproxy 自动直连)
              </label>
              <input
                type="text"
                value={wdaUrlInput}
                onChange={(e) => setWdaUrlInput(e.target.value)}
                placeholder="例如 http://127.0.0.1:8100 或 http://192.168.1.50:8100"
                aria-label="自定义 WDA URL"
                className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-3 font-mono text-xs text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:border-blue-500 focus:outline-none"
              />
            </div>

            <div>
              <label className="block text-xs font-medium text-[var(--text-secondary)]">
                MJPEG 视频流端口
              </label>
              <input
                type="number"
                min={1}
                max={65535}
                value={mjpegPortInput}
                onChange={(e) => setMjpegPortInput(e.target.value)}
                aria-label="MJPEG 端口"
                className="mt-1 h-8 w-36 rounded-lg border border-subtle bg-canvas px-3 font-mono text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
              />
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2 pt-2">
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  disabled={loading}
                  onClick={() => void probeCurrent(device.serial)}
                  className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-subtle bg-canvas px-3 text-xs font-medium text-[var(--text-secondary)] hover:border-blue-500/40 hover:text-[var(--text-primary)] disabled:opacity-50"
                >
                  <RefreshCw
                    className={`h-3.5 w-3.5 ${loading ? "animate-spin" : ""}`}
                  />
                  <span>探测连通性</span>
                </button>
                <button
                  type="button"
                  disabled={loading}
                  onClick={() => void handleClearToUSBMux()}
                  className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-subtle bg-canvas px-3 text-xs font-medium text-[var(--text-secondary)] hover:border-blue-500/40 hover:text-[var(--text-primary)] disabled:opacity-50"
                >
                  <RotateCcw className="h-3.5 w-3.5" />
                  <span>恢复自动 usbmuxd</span>
                </button>
              </div>

              <button
                type="submit"
                disabled={loading}
                className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-blue-600 px-3.5 text-xs font-semibold text-white hover:bg-blue-500 disabled:opacity-60"
              >
                {loading && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                <span>保存并探测 WDA</span>
              </button>
            </div>
          </form>
        </div>
      </div>
    </div>
  );
};
