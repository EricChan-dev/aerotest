import {
  type DeviceSnapshot,
  effectiveDevicePlatform,
  type HarnessSession,
} from "@aerotest/protocol";
import {
  AlertTriangle,
  ArrowLeft,
  Battery,
  Check,
  CheckCircle2,
  Grid2x2,
  Home,
  LayoutGrid,
  Loader2,
  MonitorSmartphone,
  RefreshCw,
  Smartphone,
  Thermometer,
} from "lucide-react";
import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { formatDeviceDisplayName } from "../../components/DeviceCard";
import { fetchDevicePreviewBlob } from "../../lib/api";

export interface LiveDeviceStageProps {
  devices: DeviceSnapshot[];
  primaryDevice: DeviceSnapshot | null;
  secondarySerials: string[];
  activeSession: HarnessSession | null;
  stageMode: "single" | "wall";
  resumingHuman?: boolean;
  onStageModeChange: (mode: "single" | "wall") => void;
  onSelectPrimarySerial: (serial: string) => void;
  onToggleSecondarySerial: (serial: string) => void;
  onOpenFullRemote: (device: DeviceSnapshot) => void;
  onNavigateToHub: () => void;
  onResumeHumanTakeover: () => void;
  onQuickSteerKey?: (keyName: "HOME" | "BACK") => void;
}

function safeRevokeObjectUrl(url: string | undefined): void {
  if (
    url &&
    typeof URL !== "undefined" &&
    typeof URL.revokeObjectURL === "function"
  ) {
    URL.revokeObjectURL(url);
  }
}

function formatPlatformLabel(device: DeviceSnapshot): string {
  const p = effectiveDevicePlatform(device);
  if (p === "ios") return "iOS";
  if (p === "harmonyos") return "HarmonyOS";
  return "Android";
}

function formatTempC(device: DeviceSnapshot): string | null {
  const maybeTemp = (device as DeviceSnapshot & { temperatureC?: number })
    .temperatureC;
  if (typeof maybeTemp === "number" && Number.isFinite(maybeTemp) && maybeTemp > 0) {
    return `${maybeTemp.toFixed(1)}°C`;
  }
  return null;
}

export const LiveDeviceStage: React.FC<LiveDeviceStageProps> = ({
  devices,
  primaryDevice,
  secondarySerials,
  activeSession,
  stageMode,
  resumingHuman = false,
  onStageModeChange,
  onSelectPrimarySerial,
  onToggleSecondarySerial,
  onOpenFullRemote,
  onNavigateToHub,
  onResumeHumanTakeover,
  onQuickSteerKey,
}) => {
  const [previewNonce, setPreviewNonce] = useState<number>(() => Date.now());
  const [previewUrls, setPreviewUrls] = useState<Record<string, string>>({});
  const previewUrlsRef = useRef<Map<string, string>>(new Map());

  const onlineDevices = useMemo(
    () => devices.filter((d) => d.state !== "OFFLINE"),
    [devices]
  );
  const wallDevices = useMemo(() => onlineDevices.slice(0, 4), [onlineDevices]);
  const isRunning = activeSession?.status === "RUNNING";
  const isWaitingHuman = activeSession?.status === "WAITING_HUMAN";

  const visibleSerialsKey = useMemo(() => {
    if (stageMode === "single") {
      return primaryDevice ? primaryDevice.serial : "";
    }
    return wallDevices.map((d) => d.serial).join(",");
  }, [stageMode, primaryDevice, wallDevices]);

  const setSerialPreviewUrl = useCallback(
    (serial: string, nextUrl: string | null) => {
      const prevUrl = previewUrlsRef.current.get(serial);
      if (prevUrl && prevUrl !== nextUrl) {
        safeRevokeObjectUrl(prevUrl);
      }
      if (nextUrl) {
        previewUrlsRef.current.set(serial, nextUrl);
        setPreviewUrls((prev) => ({ ...prev, [serial]: nextUrl }));
      } else {
        previewUrlsRef.current.delete(serial);
        setPreviewUrls((prev) => {
          if (!(serial in prev)) {
            return prev;
          }
          const copy = { ...prev };
          delete copy[serial];
          return copy;
        });
      }
    },
    []
  );

  // Revoke all active ObjectURLs on unmount
  useEffect(() => {
    const mapRef = previewUrlsRef;
    return () => {
      for (const url of mapRef.current.values()) {
        safeRevokeObjectUrl(url);
      }
      mapRef.current.clear();
    };
  }, []);

  // Fetch authorized preview blobs for visible devices & revoke stale URLs
  useEffect(() => {
    const visibleSerials = visibleSerialsKey
      ? visibleSerialsKey.split(",").filter(Boolean)
      : [];
    const visibleSet = new Set(visibleSerials);

    // Revoke URLs for devices no longer visible
    for (const [serial, url] of Array.from(previewUrlsRef.current.entries())) {
      if (!visibleSet.has(serial)) {
        safeRevokeObjectUrl(url);
        previewUrlsRef.current.delete(serial);
        setPreviewUrls((prev) => {
          if (!(serial in prev)) {
            return prev;
          }
          const copy = { ...prev };
          delete copy[serial];
          return copy;
        });
      }
    }

    if (visibleSerials.length === 0) {
      return;
    }

    let cancelled = false;
    void Promise.all(
      visibleSerials.map(async (serial) => {
        const blob = await fetchDevicePreviewBlob(serial, true);
        if (cancelled) {
          return;
        }
        if (
          blob &&
          typeof URL !== "undefined" &&
          typeof URL.createObjectURL === "function"
        ) {
          const objUrl = URL.createObjectURL(blob);
          if (cancelled) {
            safeRevokeObjectUrl(objUrl);
            return;
          }
          setSerialPreviewUrl(serial, objUrl);
        }
      })
    );

    return () => {
      cancelled = true;
    };
  }, [visibleSerialsKey, previewNonce, setSerialPreviewUrl]);

  useEffect(() => {
    if (!isRunning) {
      return;
    }
    const timer = window.setInterval(() => {
      setPreviewNonce(Date.now());
    }, 2000);
    return () => window.clearInterval(timer);
  }, [isRunning]);

  const handleManualRefresh = () => {
    setPreviewNonce(Date.now());
  };

  return (
    <section
      data-testid="live-device-stage"
      className="studio-dot-stage relative flex h-full min-w-0 flex-1 flex-col overflow-hidden"
    >
      {/* Floating Top Stage Bar */}
      <div className="z-10 flex flex-wrap items-center justify-between gap-2 border-b border-subtle bg-chrome px-3 py-2 backdrop-blur-sm">
        {/* Segmented Mode Toggle */}
        <div
          role="tablist"
          aria-label="设备舞台模式"
          className="inline-flex rounded-md border border-subtle bg-elevated p-0.5 text-[11px]"
        >
          <button
            type="button"
            role="tab"
            aria-selected={stageMode === "single"}
            data-testid="stage-mode-single"
            onClick={() => onStageModeChange("single")}
            className={`inline-flex items-center gap-1 rounded px-2 py-1 font-medium transition-colors ${
              stageMode === "single"
                ? "bg-surface text-[var(--text-primary)] shadow-sm"
                : "text-[var(--text-muted)] hover:text-[var(--text-primary)]"
            }`}
          >
            <Smartphone className="h-3 w-3" />
            <span>单机交互</span>
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={stageMode === "wall"}
            data-testid="stage-mode-wall"
            onClick={() => onStageModeChange("wall")}
            className={`inline-flex items-center gap-1 rounded px-2 py-1 font-medium transition-colors ${
              stageMode === "wall"
                ? "bg-surface text-[var(--text-primary)] shadow-sm"
                : "text-[var(--text-muted)] hover:text-[var(--text-primary)]"
            }`}
          >
            <Grid2x2 className="h-3 w-3" />
            <span>2×2 多机实时墙</span>
          </button>
        </div>

        {/* Active Device Telemetry Pill & 60fps Remote Button */}
        <div className="flex flex-wrap items-center gap-2">
          {primaryDevice && (
            <div className="flex items-center gap-2 rounded-md border border-subtle bg-surface px-2.5 py-1 text-[11px]">
              <span className="h-1.5 w-1.5 rounded-full bg-[var(--status-online)]" />
              <span className="font-mono text-[10px] uppercase text-[var(--text-muted)]">
                {formatPlatformLabel(primaryDevice)}
              </span>
              <span className="max-w-[160px] truncate font-medium text-[var(--text-primary)]">
                {primaryDevice.alias || formatDeviceDisplayName(primaryDevice)}
              </span>
              {primaryDevice.width > 0 && primaryDevice.height > 0 && (
                <span className="hidden font-mono text-[10px] text-[var(--text-muted)] sm:inline">
                  {primaryDevice.width}×{primaryDevice.height}
                </span>
              )}
              {primaryDevice.battery >= 0 && (
                <span className="hidden items-center gap-0.5 font-mono text-[10px] text-[var(--text-muted)] md:inline-flex">
                  <Battery className="h-3 w-3" />
                  {primaryDevice.battery}%
                </span>
              )}
              {formatTempC(primaryDevice) && (
                <span className="hidden items-center gap-0.5 font-mono text-[10px] text-[var(--text-muted)] lg:inline-flex">
                  <Thermometer className="h-3 w-3" />
                  {formatTempC(primaryDevice)}
                </span>
              )}
            </div>
          )}

          {primaryDevice && (
            <button
              type="button"
              data-testid="stage-open-full-remote"
              onClick={() => onOpenFullRemote(primaryDevice)}
              className="studio-ink-btn inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-[11px] font-medium transition-opacity"
            >
              <MonitorSmartphone className="h-3.5 w-3.5" />
              <span>进入 60fps 远控精调台 (⌘3)</span>
            </button>
          )}
        </div>
      </div>

      {/* WAITING_HUMAN Amber Takeover Banner */}
      {isWaitingHuman && (
        <div
          data-testid="waiting-human-banner"
          className="z-10 flex flex-wrap items-center justify-between gap-2 border-b border-amber-500/40 bg-amber-500/10 px-4 py-2 text-xs text-amber-800 dark:text-amber-200"
        >
          <div className="flex min-w-0 items-center gap-2">
            <AlertTriangle className="h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
            <span className="font-medium">
              {activeSession?.waitReason ||
                "检测到人工验证或高危操作，请处理后交回 Agent"}
            </span>
          </div>
          <button
            type="button"
            disabled={resumingHuman}
            data-testid="resume-human-takeover-btn"
            onClick={onResumeHumanTakeover}
            className="inline-flex items-center gap-1.5 rounded-md border border-amber-600/40 bg-amber-600 px-3 py-1 text-[11px] font-semibold text-white transition-opacity hover:opacity-90 disabled:opacity-50"
          >
            {resumingHuman ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <CheckCircle2 className="h-3.5 w-3.5" />
            )}
            <span>已完成人工操作，交回 Agent 继续</span>
          </button>
        </div>
      )}

      {/* Stage Canvas Content */}
      <div className="min-h-0 flex-1 overflow-auto p-4">
        {onlineDevices.length === 0 ? (
          <div className="flex h-full flex-col items-center justify-center text-center">
            <div className="max-w-sm rounded-lg border border-subtle bg-surface px-6 py-6">
              <div className="mx-auto mb-3 flex h-10 w-10 items-center justify-center rounded-md border border-subtle bg-elevated text-[var(--text-secondary)]">
                <Smartphone className="h-5 w-5" />
              </div>
              <h3 className="text-sm font-semibold text-[var(--text-primary)]">
                暂无在线真机接入
              </h3>
              <p className="mt-1.5 text-xs leading-relaxed text-[var(--text-muted)]">
                请通过 USB 连接 Android / iOS / HarmonyOS 真机并确认{" "}
                <code className="rounded border border-subtle bg-elevated px-1 py-0.5 font-mono text-[11px]">
                  adb devices
                </code>{" "}
                可见，或前往设备矩阵检查节点状态。
              </p>
              <button
                type="button"
                data-testid="stage-empty-go-hub"
                onClick={onNavigateToHub}
                className="studio-ink-btn mt-4 inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium transition-opacity"
              >
                <LayoutGrid className="h-3.5 w-3.5" />
                <span>打开设备矩阵 (⌘2)</span>
              </button>
            </div>
          </div>
        ) : stageMode === "single" && primaryDevice ? (
          <div className="flex h-full items-center justify-center gap-3">
            {/* Minimalist Precision Device Frame */}
            <div className="relative flex h-full max-h-[680px] w-full max-w-[340px] flex-col overflow-hidden rounded-[22px] border border-strong bg-surface p-2 shadow-sm">
              <div className="mb-1.5 flex items-center justify-between px-2 text-[10px] font-mono text-[var(--text-muted)]">
                <span className="truncate">{primaryDevice.serial}</span>
                <span>{isRunning ? "LIVE · 2s" : "SNAPSHOT"}</span>
              </div>
              <div className="relative flex min-h-0 flex-1 items-center justify-center overflow-hidden rounded-[14px] border border-subtle bg-canvas">
                {previewUrls[primaryDevice.serial] ? (
                  <img
                    src={previewUrls[primaryDevice.serial]}
                    alt={`${formatDeviceDisplayName(primaryDevice)} 实时画面`}
                    onError={() =>
                      setSerialPreviewUrl(primaryDevice.serial, null)
                    }
                    className="h-full w-full object-contain"
                  />
                ) : (
                  <div className="flex flex-col items-center justify-center gap-2 p-4 text-center text-[11px] text-[var(--text-muted)]">
                    <Smartphone className="h-6 w-6 opacity-50" />
                    <span>实时预览等待首帧</span>
                    <button
                      type="button"
                      onClick={handleManualRefresh}
                      className="rounded border border-subtle bg-surface px-2 py-1 text-[11px] text-[var(--text-secondary)] hover:border-strong hover:text-[var(--text-primary)]"
                    >
                      重新拉取画面
                    </button>
                  </div>
                )}
              </div>
            </div>

            {/* Vertical Minimal Hardware Rail */}
            <div className="flex flex-col items-center gap-1.5 rounded-lg border border-subtle bg-surface p-1.5 shadow-sm">
              <button
                type="button"
                title="Home 键"
                aria-label="Home 键"
                onClick={() => onQuickSteerKey?.("HOME")}
                className="flex h-8 w-8 items-center justify-center rounded-md text-[var(--text-secondary)] transition-colors hover:bg-elevated hover:text-[var(--text-primary)]"
              >
                <Home className="h-4 w-4" />
              </button>
              <button
                type="button"
                title="返回键 (Back)"
                aria-label="返回键"
                onClick={() => onQuickSteerKey?.("BACK")}
                className="flex h-8 w-8 items-center justify-center rounded-md text-[var(--text-secondary)] transition-colors hover:bg-elevated hover:text-[var(--text-primary)]"
              >
                <ArrowLeft className="h-4 w-4" />
              </button>
              <div className="h-px w-5 bg-[var(--border-subtle)]" />
              <button
                type="button"
                title="刷新画面"
                aria-label="刷新画面"
                data-testid="stage-refresh-preview"
                onClick={handleManualRefresh}
                className="flex h-8 w-8 items-center justify-center rounded-md text-[var(--text-secondary)] transition-colors hover:bg-elevated hover:text-[var(--text-primary)]"
              >
                <RefreshCw className="h-4 w-4" />
              </button>
              <button
                type="button"
                title="全功能远控精控 (⌘3)"
                aria-label="全功能远控精控"
                onClick={() => onOpenFullRemote(primaryDevice)}
                className="flex h-8 w-8 items-center justify-center rounded-md text-[var(--text-secondary)] transition-colors hover:bg-elevated hover:text-[var(--text-primary)]"
              >
                <MonitorSmartphone className="h-4 w-4" />
              </button>
            </div>
          </div>
        ) : (
          /* 2×2 Multi-Device Live Wall */
          <div
            data-testid="multi-device-wall-grid"
            className="mx-auto grid h-full max-w-4xl grid-cols-1 gap-3 sm:grid-cols-2"
          >
            {wallDevices.map((dev) => {
              const isPrimary = primaryDevice?.serial === dev.serial;
              const isSecondary = secondarySerials.includes(dev.serial);
              const tempLabel = formatTempC(dev);
              return (
                <div
                  key={dev.serial}
                  data-testid={`wall-tile-${dev.serial}`}
                  className={`flex flex-col overflow-hidden rounded-lg border bg-surface transition-colors ${
                    isPrimary ? "border-strong ring-1 ring-[var(--border-strong)]" : "border-subtle"
                  }`}
                >
                  <div className="flex items-center justify-between gap-2 border-b border-subtle px-2.5 py-1.5 text-[11px]">
                    <button
                      type="button"
                      onClick={() => onSelectPrimarySerial(dev.serial)}
                      className="flex min-w-0 flex-1 items-center gap-1.5 text-left"
                    >
                      <span
                        className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                          dev.state === "IDLE"
                            ? "bg-[var(--status-online)]"
                            : "bg-[var(--status-warn)]"
                        }`}
                      />
                      <span className="truncate font-medium text-[var(--text-primary)]">
                        {dev.alias || formatDeviceDisplayName(dev)}
                      </span>
                      <span className="shrink-0 rounded border border-subtle bg-elevated px-1 font-mono text-[9px] uppercase text-[var(--text-muted)]">
                        {formatPlatformLabel(dev)}
                      </span>
                    </button>

                    <div className="flex shrink-0 items-center gap-1.5">
                      {tempLabel && (
                        <span className="font-mono text-[10px] text-[var(--text-muted)]">
                          {tempLabel}
                        </span>
                      )}
                      {isPrimary ? (
                        <span className="rounded bg-elevated px-1.5 py-0.5 font-mono text-[10px] font-semibold text-[var(--text-primary)]">
                          主机
                        </span>
                      ) : (
                        <button
                          type="button"
                          data-testid={`wall-toggle-secondary-${dev.serial}`}
                          onClick={() => onToggleSecondarySerial(dev.serial)}
                          className={`inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[10px] font-medium transition-colors ${
                            isSecondary
                              ? "border-strong bg-elevated text-[var(--text-primary)]"
                              : "border-subtle bg-canvas text-[var(--text-muted)] hover:border-strong hover:text-[var(--text-primary)]"
                          }`}
                        >
                          {isSecondary && <Check className="h-2.5 w-2.5" />}
                          <span>{isSecondary ? "已选副机" : "加入多机对比"}</span>
                        </button>
                      )}
                    </div>
                  </div>

                  <button
                    type="button"
                    onClick={() => onSelectPrimarySerial(dev.serial)}
                    className="relative flex min-h-[180px] flex-1 items-center justify-center overflow-hidden bg-canvas p-2"
                  >
                    {previewUrls[dev.serial] ? (
                      <img
                        src={previewUrls[dev.serial]}
                        alt={`${formatDeviceDisplayName(dev)} 预览`}
                        onError={() => setSerialPreviewUrl(dev.serial, null)}
                        className="max-h-[240px] w-full object-contain"
                      />
                    ) : (
                      <div className="flex flex-col items-center gap-1 text-[11px] text-[var(--text-muted)]">
                        <Smartphone className="h-5 w-5 opacity-50" />
                        <span className="font-mono text-[10px]">
                          {dev.serial}
                        </span>
                      </div>
                    )}
                  </button>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </section>
  );
};
