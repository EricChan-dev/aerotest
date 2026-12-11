import type { AppPackageInfo } from "@aerotest/protocol";
import {
  AlertCircle,
  CheckCircle2,
  Loader2,
  Package,
  Play,
  RefreshCw,
  Search,
  Square,
  Trash2,
  Upload,
  X,
} from "lucide-react";
import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  installDeviceApp,
  launchApp,
  listApps,
  stopApp,
  uninstallApp,
} from "../lib/api";

export interface AppsPanelProps {
  serial: string;
  platform?: string;
  disabled?: boolean;
}

interface PlatformPackageSpec {
  accept: string;
  validExts: readonly string[];
  dropLabel: string;
  dropSubLabel: string;
  invalidMsg: string;
  uploadingMsg: string;
  installingMsg: string;
}

function getPlatformPackageSpec(platform?: string): PlatformPackageSpec {
  const norm = (platform || "android").trim().toLowerCase();
  if (norm === "harmonyos") {
    return {
      accept: ".hap,.hsp",
      validExts: [".hap", ".hsp"],
      dropLabel: "拖拽或选择 .hap / .hsp 鸿蒙应用包安装",
      dropSubLabel: "支持 bm install 推送安装，最大 512 MiB",
      invalidMsg: "请选择 .hap 或 .hsp 格式的鸿蒙应用安装包",
      uploadingMsg: "正在流式上传鸿蒙应用包至控制面...",
      installingMsg: "正在推送至真机并执行 bm install...",
    };
  }
  if (norm === "ios") {
    return {
      accept: ".ipa",
      validExts: [".ipa"],
      dropLabel: "拖拽或选择 .ipa 应用包安装",
      dropSubLabel: "支持 iOS 真机应用包推送安装，最大 512 MiB",
      invalidMsg: "请选择 .ipa 格式的 iOS 应用安装包",
      uploadingMsg: "正在流式上传 .ipa 至控制面...",
      installingMsg: "正在推送至 iOS 真机安装...",
    };
  }
  return {
    accept: ".apk,application/vnd.android.package-archive",
    validExts: [".apk"],
    dropLabel: "拖拽或选择 .apk 安装",
    dropSubLabel: "支持覆盖安装 (-r)，最大 512 MiB",
    invalidMsg: "请选择 .apk 格式的 Android 安装包",
    uploadingMsg: "正在流式上传 APK 至控制面...",
    installingMsg: "正在推送至真机并执行 pm install -r...",
  };
}

interface ToastFeedback {
  tone: "success" | "error";
  message: string;
}

export const AppsPanel: React.FC<AppsPanelProps> = ({
  serial,
  platform = "android",
  disabled = false,
}) => {
  const pkgSpec = useMemo(() => getPlatformPackageSpec(platform), [platform]);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const toastTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const [apps, setApps] = useState<AppPackageInfo[]>([]);
  const [loading, setLoading] = useState(false);
  const [includeSystem, setIncludeSystem] = useState(false);
  const [searchQuery, setSearchQuery] = useState("");
  const [dragActive, setDragActive] = useState(false);

  const [installState, setInstallState] = useState<{
    fileName: string;
    progress: number;
  } | null>(null);

  const [pendingPkgAction, setPendingPkgAction] = useState<string | null>(null);
  const [confirmUninstallPkg, setConfirmUninstallPkg] = useState<string | null>(
    null
  );
  const [feedback, setFeedback] = useState<ToastFeedback | null>(null);

  const showToast = useCallback((tone: "success" | "error", message: string) => {
    if (toastTimerRef.current) {
      clearTimeout(toastTimerRef.current);
    }
    setFeedback({ tone, message });
    toastTimerRef.current = setTimeout(() => {
      setFeedback(null);
      toastTimerRef.current = null;
    }, 4200);
  }, []);

  useEffect(() => {
    return () => {
      if (toastTimerRef.current) {
        clearTimeout(toastTimerRef.current);
      }
    };
  }, []);

  const refreshApps = useCallback(
    async (silent = false) => {
      if (!serial) {
        return;
      }
      if (!silent) {
        setLoading(true);
      }
      try {
        const list = await listApps(serial, includeSystem);
        setApps(list);
      } catch (err) {
        const msg =
          err instanceof Error ? err.message : "获取设备应用列表失败";
        showToast("error", msg);
      } finally {
        if (!silent) {
          setLoading(false);
        }
      }
    },
    [serial, includeSystem, showToast]
  );

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setConfirmUninstallPkg(null);

    listApps(serial, includeSystem)
      .then((list) => {
        if (!cancelled) {
          setApps(list);
        }
      })
      .catch((err) => {
        if (!cancelled) {
          const msg =
            err instanceof Error ? err.message : "获取设备应用列表失败";
          showToast("error", msg);
        }
      })
      .finally(() => {
        if (!cancelled) {
          setLoading(false);
        }
      });

    return () => {
      cancelled = true;
    };
  }, [serial, includeSystem, showToast]);

  const handleInstallFile = async (file: File | null | undefined) => {
    if (!file || disabled || installState !== null) {
      return;
    }
    const lowerName = file.name.toLowerCase();
    if (!pkgSpec.validExts.some((ext) => lowerName.endsWith(ext))) {
      showToast("error", pkgSpec.invalidMsg);
      return;
    }

    setInstallState({ fileName: file.name, progress: 0 });
    try {
      await installDeviceApp(serial, file, (pct) => {
        setInstallState((prev) =>
          prev ? { ...prev, progress: pct } : { fileName: file.name, progress: pct }
        );
      });
      showToast("success", `安装成功：${file.name}`);
      await refreshApps(true);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "应用包安装失败";
      showToast("error", `安装失败：${msg}`);
    } finally {
      setInstallState(null);
      if (fileInputRef.current) {
        fileInputRef.current.value = "";
      }
    }
  };

  const handleLaunch = async (pkg: string) => {
    if (disabled || pendingPkgAction) {
      return;
    }
    setPendingPkgAction(pkg);
    setConfirmUninstallPkg(null);
    try {
      await launchApp(serial, pkg);
      setApps((prev) =>
        prev.map((item) =>
          item.packageName === pkg ? { ...item, isRunning: true } : item
        )
      );
      showToast("success", `已启动 ${pkg}`);
      void refreshApps(true);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "启动应用失败";
      showToast("error", msg);
    } finally {
      setPendingPkgAction(null);
    }
  };

  const handleStop = async (pkg: string) => {
    if (disabled || pendingPkgAction) {
      return;
    }
    setPendingPkgAction(pkg);
    setConfirmUninstallPkg(null);
    try {
      await stopApp(serial, pkg);
      setApps((prev) =>
        prev.map((item) =>
          item.packageName === pkg ? { ...item, isRunning: false } : item
        )
      );
      showToast("success", `已强制停止 ${pkg}`);
      void refreshApps(true);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "停止应用失败";
      showToast("error", msg);
    } finally {
      setPendingPkgAction(null);
    }
  };

  const handleUninstall = async (pkg: string) => {
    if (disabled || pendingPkgAction) {
      return;
    }
    setPendingPkgAction(pkg);
    try {
      await uninstallApp(serial, pkg);
      setApps((prev) => prev.filter((item) => item.packageName !== pkg));
      setConfirmUninstallPkg(null);
      showToast("success", `已卸载 ${pkg}`);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "卸载应用失败";
      showToast("error", msg);
    } finally {
      setPendingPkgAction(null);
    }
  };

  const filteredApps = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    const matched = q
      ? apps.filter((a) => a.packageName.toLowerCase().includes(q))
      : apps;
    return [...matched].sort((a, b) => {
      if (a.isRunning !== b.isRunning) {
        return a.isRunning ? -1 : 1;
      }
      return a.packageName.localeCompare(b.packageName);
    });
  }, [apps, searchQuery]);

  return (
    <div className="flex h-full min-h-0 flex-col gap-3">
      {/* 1. Drag-and-Drop / Click-to-Select APK Installer Card */}
      <div
        onDragOver={(e) => {
          e.preventDefault();
          if (!disabled && !installState) {
            setDragActive(true);
          }
        }}
        onDragLeave={() => setDragActive(false)}
        onDrop={(e) => {
          e.preventDefault();
          setDragActive(false);
          const dropped = e.dataTransfer?.files?.[0];
          void handleInstallFile(dropped);
        }}
        onClick={() => {
          if (!disabled && !installState) {
            fileInputRef.current?.click();
          }
        }}
        role="button"
        tabIndex={0}
        aria-label="上传并安装 APK"
        onKeyDown={(e) => {
          if ((e.key === "Enter" || e.key === " ") && !disabled && !installState) {
            e.preventDefault();
            fileInputRef.current?.click();
          }
        }}
        className={`relative cursor-pointer rounded-xl border border-dashed p-3 transition-colors ${
          dragActive
            ? "border-blue-500 bg-blue-500/10"
            : "border-subtle bg-canvas/55 hover:border-blue-500/50 hover:bg-canvas"
        } ${disabled || installState ? "pointer-events-none opacity-75" : ""}`}
      >
        <input
          ref={fileInputRef}
          type="file"
          accept={pkgSpec.accept}
          aria-label="选择应用安装包"
          className="hidden"
          onChange={(e) => {
            const selected = e.target.files?.[0];
            void handleInstallFile(selected);
          }}
        />

        {installState ? (
          <div className="space-y-2">
            <div className="flex items-center justify-between gap-2 text-xs">
              <div className="flex min-w-0 items-center gap-1.5 font-medium text-[var(--text-primary)]">
                <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-blue-500" />
                <span className="truncate">{installState.fileName}</span>
              </div>
              <span className="shrink-0 font-mono text-[11px] font-semibold text-blue-600 dark:text-blue-400 tabular-nums">
                {installState.progress}%
              </span>
            </div>
            <div
              role="progressbar"
              aria-valuenow={installState.progress}
              aria-valuemin={0}
              aria-valuemax={100}
              className="h-1.5 w-full overflow-hidden rounded-full bg-slate-200 dark:bg-slate-800"
            >
              <div
                className="h-full rounded-full bg-blue-600 transition-all duration-150"
                style={{ width: `${installState.progress}%` }}
              />
            </div>
            <p className="text-[11px] text-[var(--text-muted)]">
              {installState.progress < 98
                ? pkgSpec.uploadingMsg
                : pkgSpec.installingMsg}
            </p>
          </div>
        ) : (
          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-blue-500/10 text-blue-600 dark:text-blue-400">
              <Upload className="h-4 w-4" />
            </div>
            <div className="min-w-0 flex-1">
              <div className="text-xs font-semibold text-[var(--text-primary)]">
                {pkgSpec.dropLabel}
              </div>
              <div className="truncate text-[11px] text-[var(--text-muted)]">
                {pkgSpec.dropSubLabel}
              </div>
            </div>
          </div>
        )}
      </div>

      {/* Toast Feedback Banner */}
      {feedback && (
        <div
          role="status"
          className={`flex items-center justify-between gap-2 rounded-lg border px-2.5 py-1.5 text-[11px] ${
            feedback.tone === "success"
              ? "border-emerald-500/35 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300"
              : "border-rose-500/35 bg-rose-500/10 text-rose-700 dark:text-rose-300"
          }`}
        >
          <div className="flex min-w-0 items-center gap-1.5">
            {feedback.tone === "success" ? (
              <CheckCircle2 className="h-3.5 w-3.5 shrink-0" />
            ) : (
              <AlertCircle className="h-3.5 w-3.5 shrink-0" />
            )}
            <span className="truncate font-medium">{feedback.message}</span>
          </div>
          <button
            type="button"
            aria-label="关闭提示"
            onClick={() => setFeedback(null)}
            className="shrink-0 opacity-70 hover:opacity-100"
          >
            <X className="h-3 w-3" />
          </button>
        </div>
      )}

      {/* 2. Search & Filter Controls */}
      <div className="space-y-2">
        <div className="relative flex items-center">
          <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-[var(--text-muted)]" />
          <input
            type="text"
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="按包名过滤 (如 com.android)..."
            aria-label="按包名搜索应用"
            className="h-8 w-full rounded-lg border border-subtle bg-canvas/70 pl-8 pr-7 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:border-blue-500 focus:bg-surface focus:outline-none"
          />
          {searchQuery && (
            <button
              type="button"
              aria-label="清除搜索"
              onClick={() => setSearchQuery("")}
              className="absolute right-2 text-[var(--text-muted)] hover:text-[var(--text-primary)]"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          )}
        </div>

        <div className="flex items-center justify-between gap-2 text-xs">
          <label className="inline-flex cursor-pointer items-center gap-1.5 text-[11px] text-[var(--text-secondary)] select-none">
            <input
              type="checkbox"
              checked={includeSystem}
              onChange={(e) => setIncludeSystem(e.target.checked)}
              className="h-3.5 w-3.5 rounded border-subtle text-blue-600 focus:ring-blue-500"
            />
            <span>显示系统应用</span>
          </label>

          <div className="flex items-center gap-2">
            <span className="font-mono text-[10px] text-[var(--text-muted)] tabular-nums">
              {filteredApps.length} 项
            </span>
            <button
              type="button"
              disabled={loading || disabled}
              onClick={() => void refreshApps(false)}
              aria-label="刷新应用列表"
              className="inline-flex items-center gap-1 rounded-md border border-subtle bg-canvas px-2 py-1 text-[11px] font-medium text-[var(--text-secondary)] transition-colors hover:border-blue-500/40 hover:text-[var(--text-primary)] disabled:cursor-not-allowed disabled:opacity-50"
            >
              <RefreshCw
                className={`h-3 w-3 ${loading ? "animate-spin text-blue-500" : ""}`}
              />
              <span>刷新</span>
            </button>
          </div>
        </div>
      </div>

      {/* 3. High-Density Package List */}
      <div className="min-h-0 flex-1 overflow-y-auto rounded-xl border border-subtle bg-canvas/40 divide-y divide-[var(--border-subtle)]">
        {loading && apps.length === 0 ? (
          <div className="flex flex-col items-center justify-center gap-2 py-10 text-xs text-[var(--text-muted)]">
            <Loader2 className="h-5 w-5 animate-spin text-blue-500" />
            <span>正在读取设备安装包列表...</span>
          </div>
        ) : filteredApps.length === 0 ? (
          <div className="flex flex-col items-center justify-center gap-1.5 px-4 py-10 text-center text-xs text-[var(--text-muted)]">
            <Package className="h-5 w-5 opacity-60" />
            <span>
              {searchQuery.trim()
                ? "未找到匹配的包名"
                : includeSystem
                  ? "未读取到已安装应用"
                  : "暂无第三方应用，可勾选「显示系统应用」"}
            </span>
          </div>
        ) : (
          filteredApps.map((app) => {
            const isBusy = pendingPkgAction === app.packageName;
            const isConfirming = confirmUninstallPkg === app.packageName;

            return (
              <div
                key={app.packageName}
                className="flex items-center justify-between gap-2 px-2.5 py-2 transition-colors hover:bg-surface/80"
              >
                <div className="min-w-0 flex-1">
                  <div
                    title={app.packageName}
                    className="truncate font-mono text-[11px] font-medium text-[var(--text-primary)]"
                  >
                    {app.packageName}
                  </div>
                  <div className="mt-0.5 flex flex-wrap items-center gap-1">
                    {app.isRunning && (
                      <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 px-1.5 py-0.2 text-[10px] font-semibold text-emerald-600 dark:text-emerald-400">
                        <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />
                        运行中
                      </span>
                    )}
                    {app.isSystem && (
                      <span className="rounded bg-slate-500/15 px-1.5 py-0.2 text-[10px] font-medium text-[var(--text-muted)]">
                        系统
                      </span>
                    )}
                    {app.versionName && (
                      <span className="font-mono text-[10px] text-[var(--text-muted)]">
                        v{app.versionName}
                      </span>
                    )}
                  </div>
                </div>

                {isConfirming ? (
                  <div className="flex shrink-0 items-center gap-1">
                    <button
                      type="button"
                      disabled={isBusy}
                      onClick={() => void handleUninstall(app.packageName)}
                      className="rounded-md bg-rose-600 px-2 py-1 text-[10px] font-semibold text-white hover:bg-rose-500 disabled:opacity-50"
                    >
                      确认卸载
                    </button>
                    <button
                      type="button"
                      disabled={isBusy}
                      onClick={() => setConfirmUninstallPkg(null)}
                      className="rounded-md border border-subtle bg-surface px-1.5 py-1 text-[10px] text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                    >
                      取消
                    </button>
                  </div>
                ) : (
                  <div className="flex shrink-0 items-center gap-1">
                    <button
                      type="button"
                      disabled={disabled || isBusy}
                      onClick={() => void handleLaunch(app.packageName)}
                      title="启动应用"
                      aria-label={`启动 ${app.packageName}`}
                      className="flex h-7 w-7 items-center justify-center rounded-md border border-subtle bg-surface text-emerald-600 transition-colors hover:border-emerald-500/50 hover:bg-emerald-500/10 dark:text-emerald-400 disabled:cursor-not-allowed disabled:opacity-45"
                    >
                      <Play className="h-3.5 w-3.5" />
                    </button>
                    <button
                      type="button"
                      disabled={disabled || isBusy}
                      onClick={() => void handleStop(app.packageName)}
                      title="强制停止"
                      aria-label={`强停 ${app.packageName}`}
                      className="flex h-7 w-7 items-center justify-center rounded-md border border-subtle bg-surface text-amber-600 transition-colors hover:border-amber-500/50 hover:bg-amber-500/10 dark:text-amber-400 disabled:cursor-not-allowed disabled:opacity-45"
                    >
                      <Square className="h-3 w-3" />
                    </button>
                    <button
                      type="button"
                      disabled={disabled || isBusy || app.isSystem}
                      onClick={() => setConfirmUninstallPkg(app.packageName)}
                      title={
                        app.isSystem ? "系统应用不可卸载" : "卸载应用"
                      }
                      aria-label={`卸载 ${app.packageName}`}
                      className="flex h-7 w-7 items-center justify-center rounded-md border border-subtle bg-surface text-rose-600 transition-colors hover:border-rose-500/50 hover:bg-rose-500/10 dark:text-rose-400 disabled:cursor-not-allowed disabled:opacity-35"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                )}
              </div>
            );
          })
        )}
      </div>
    </div>
  );
};
