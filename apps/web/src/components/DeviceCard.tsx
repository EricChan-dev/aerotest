import {
  type AuthUser,
  type DeviceSnapshot,
  effectiveDevicePlatform,
  isHarmonyOSDevice,
} from "@aerotest/protocol";
import {
  Battery,
  BatteryCharging,
  BatteryLow,
  BatteryMedium,
  Cable,
  Camera,
  Check,
  ClipboardSignature,
  Copy,
  Cpu,
  Loader2,
  MonitorPlay,
  Pencil,
  RefreshCw,
  Settings2,
  ShieldAlert,
  Smartphone,
  Wifi,
} from "lucide-react";
import React, { useCallback, useEffect, useRef, useState } from "react";
import { fetchDevicePreviewBlob } from "../lib/api";
import { safeCopyText } from "../lib/clipboard";

export interface DeviceCardProps {
  device: DeviceSnapshot;
  currentUser: AuthUser | null;
  connecting?: boolean;
  onConnect: (device: DeviceSnapshot, takeover: boolean) => void;
  onRenameAlias: (serial: string, alias: string) => Promise<unknown>;
  onConfigureWDA?: (device: DeviceSnapshot) => void;
  onRequestBorrow?: (device: DeviceSnapshot) => void;
}

export function formatDeviceDisplayName(device: DeviceSnapshot): string {
  const brand = (device.brand || "").trim();
  const model = (device.model || "").trim();
  if (!brand && !model) {
    return device.serial;
  }
  if (!brand) {
    return model;
  }
  if (!model) {
    return brand;
  }
  if (model.toLowerCase().startsWith(brand.toLowerCase())) {
    return model;
  }
  return `${brand} ${model}`;
}

export const DeviceCard: React.FC<DeviceCardProps> = ({
  device,
  currentUser,
  connecting = false,
  onConnect,
  onRenameAlias,
  onConfigureWDA,
  onRequestBorrow,
}) => {
  const [editingAlias, setEditingAlias] = useState(false);
  const [aliasDraft, setAliasDraft] = useState(device.alias || "");
  const [savingAlias, setSavingAlias] = useState(false);
  const [copiedSerial, setCopiedSerial] = useState(false);
  const [previewUrl, setPreviewUrl] = useState<string | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);
  const [previewCapturedAt, setPreviewCapturedAt] = useState<number | null>(
    null
  );

  const inputRef = useRef<HTMLInputElement | null>(null);
  const skipBlurSaveRef = useRef(false);
  const previewBoxRef = useRef<HTMLDivElement | null>(null);
  const previewObjectUrlRef = useRef<string | null>(null);
  const autoFetchedSerialRef = useRef<string | null>(null);
  const currentSerialRef = useRef(device.serial);
  currentSerialRef.current = device.serial;
  const mountedRef = useRef(true);

  const replacePreviewObjectUrl = useCallback((nextUrl: string | null) => {
    const prev = previewObjectUrlRef.current;
    if (
      prev &&
      prev !== nextUrl &&
      typeof URL !== "undefined" &&
      typeof URL.revokeObjectURL === "function"
    ) {
      URL.revokeObjectURL(prev);
    }
    previewObjectUrlRef.current = nextUrl;
    setPreviewUrl(nextUrl);
  }, []);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      const activeUrl = previewObjectUrlRef.current;
      previewObjectUrlRef.current = null;
      if (
        activeUrl &&
        typeof URL !== "undefined" &&
        typeof URL.revokeObjectURL === "function"
      ) {
        URL.revokeObjectURL(activeUrl);
      }
    };
  }, []);

  useEffect(() => {
    autoFetchedSerialRef.current = null;
    setPreviewCapturedAt(null);
    replacePreviewObjectUrl(null);
  }, [device.serial, replacePreviewObjectUrl]);

  const loadPreview = useCallback(
    async (refresh: boolean) => {
      const targetSerial = device.serial;
      if (!targetSerial || device.state === "OFFLINE") {
        return;
      }
      setPreviewLoading(true);
      try {
        const blob = await fetchDevicePreviewBlob(targetSerial, refresh);
        if (!mountedRef.current || currentSerialRef.current !== targetSerial) {
          return;
        }
        if (
          blob &&
          typeof URL !== "undefined" &&
          typeof URL.createObjectURL === "function"
        ) {
          const objUrl = URL.createObjectURL(blob);
          replacePreviewObjectUrl(objUrl);
          setPreviewCapturedAt(Date.now());
        }
      } finally {
        if (mountedRef.current && currentSerialRef.current === targetSerial) {
          setPreviewLoading(false);
        }
      }
    },
    [device.serial, device.state, replacePreviewObjectUrl]
  );

  useEffect(() => {
    if (
      device.state === "OFFLINE" ||
      typeof IntersectionObserver !== "function" ||
      autoFetchedSerialRef.current === device.serial
    ) {
      return;
    }
    const el = previewBoxRef.current;
    if (!el) {
      return;
    }
    const observer = new IntersectionObserver(
      (entries) => {
        if (
          entries.some(
            (entry) => entry.isIntersecting || entry.intersectionRatio > 0
          )
        ) {
          autoFetchedSerialRef.current = device.serial;
          observer.disconnect();
          void loadPreview(false);
        }
      },
      { rootMargin: "80px" }
    );
    observer.observe(el);
    return () => observer.disconnect();
  }, [device.serial, device.state, loadPreview]);

  useEffect(() => {
    if (!editingAlias) {
      setAliasDraft(device.alias || "");
    }
  }, [device.alias, editingAlias]);

  useEffect(() => {
    if (editingAlias) {
      inputRef.current?.focus();
      inputRef.current?.select();
    }
  }, [editingAlias]);

  const hardwareName = formatDeviceDisplayName(device);
  const platform = effectiveDevicePlatform(device);
  const isIOS = platform === "ios";
  const isHarmonyNext = platform === "harmonyos";
  const isHarmony = isHarmonyOSDevice(device);
  const isWifi = device.connectionType === "wifi";
  const isIdle = device.state === "IDLE";
  const isBusy = device.state === "BUSY";
  const isOffline = device.state === "OFFLINE";

  const roleLower = currentUser?.role?.toLowerCase() ?? "";
  const isAdmin =
    roleLower === "admin" ||
    roleLower === "super_admin" ||
    roleLower === "workspace_admin";
  const isSameOwner =
    Boolean(currentUser?.id) &&
    currentUser?.id === device.lease?.ownerUserId;
  const canTakeover = isBusy && (isAdmin || isSameOwner);

  const commitAlias = async () => {
    if (skipBlurSaveRef.current) {
      skipBlurSaveRef.current = false;
      return;
    }
    const trimmed = aliasDraft.trim();
    const current = (device.alias || "").trim();
    setEditingAlias(false);
    if (trimmed === current) {
      return;
    }
    setSavingAlias(true);
    try {
      await onRenameAlias(device.serial, trimmed);
    } catch {
      setAliasDraft(device.alias || "");
    } finally {
      setSavingAlias(false);
    }
  };

  const handleAliasKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") {
      e.preventDefault();
      void commitAlias();
    } else if (e.key === "Escape") {
      e.preventDefault();
      skipBlurSaveRef.current = true;
      setAliasDraft(device.alias || "");
      setEditingAlias(false);
    }
  };

  const handleCopySerial = async () => {
    const ok = await safeCopyText(device.serial);
    if (ok) {
      setCopiedSerial(true);
      setTimeout(() => setCopiedSerial(false), 1500);
    }
  };

  const renderBattery = () => {
    const pct = device.battery;
    if (pct <= 0 || isOffline) {
      return (
        <span className="inline-flex items-center gap-1 text-[var(--text-muted)] tabular-nums">
          <Battery className="h-3.5 w-3.5" />
          --%
        </span>
      );
    }
    const tempC =
      typeof device.batteryTempC === "number" && device.batteryTempC > 0
        ? device.batteryTempC
        : null;
    const tempBadge =
      tempC !== null ? (
        <>
          <span className="text-[var(--text-muted)]">·</span>
          <span
            className={
              tempC >= 42
                ? "font-semibold text-rose-600 dark:text-rose-400"
                : "text-[var(--text-secondary)]"
            }
          >
            {tempC.toFixed(1)}°C
          </span>
        </>
      ) : null;

    if (pct >= 65) {
      return (
        <span className="inline-flex flex-wrap items-center gap-1 text-emerald-600 dark:text-emerald-400 tabular-nums">
          <BatteryCharging className="h-3.5 w-3.5 shrink-0" />
          <span>{pct}%</span>
          {tempBadge}
        </span>
      );
    }
    if (pct >= 25) {
      return (
        <span className="inline-flex flex-wrap items-center gap-1 text-amber-600 dark:text-amber-400 tabular-nums">
          <BatteryMedium className="h-3.5 w-3.5 shrink-0" />
          <span>{pct}%</span>
          {tempBadge}
        </span>
      );
    }
    return (
      <span className="inline-flex flex-wrap items-center gap-1 text-rose-600 dark:text-rose-400 tabular-nums">
        <BatteryLow className="h-3.5 w-3.5 shrink-0" />
        <span>{pct}%</span>
        {tempBadge}
      </span>
    );
  };

  const takeoverReason = device.humanTakeoverReason?.trim() || "";
  const resolutionLabel =
    device.width > 0 && device.height > 0
      ? `${device.width}×${device.height}`
      : "576×1440";

  const handlePreviewViewportClick = () => {
    if (isOffline) {
      return;
    }
    if (previewUrl && isIdle && !connecting) {
      onConnect(device, false);
      return;
    }
    if (!previewLoading) {
      void loadPreview(true);
    }
  };

  return (
    <article
      className={`group relative flex flex-col justify-between rounded-xl border bg-surface p-4 shadow-sm transition-all ${
        isOffline
          ? "border-subtle opacity-75"
          : takeoverReason
            ? "border-violet-500/55 ring-1 ring-cyan-500/30 hover:border-violet-500/80"
            : device.healthAlert === "high_temp"
              ? "border-rose-500/50 hover:border-rose-500/75"
              : isBusy
                ? "border-amber-500/35 hover:border-amber-500/60"
                : "border-subtle hover:border-blue-500/45 hover:shadow-md"
      }`}
    >
      {/* Top Row: Model & Alias + Live State Badge */}
      <div>
        <div className="flex items-start justify-between gap-2.5">
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="truncate text-[15px] font-semibold tracking-tight text-[var(--text-primary)]">
                {hardwareName}
              </span>
              <span
                data-testid={`platform-badge-${device.serial}`}
                className={`shrink-0 rounded px-1.5 py-0.5 font-mono text-[10px] font-semibold tracking-wide ${
                  isHarmonyNext
                    ? "border border-cyan-500/40 bg-cyan-500/15 text-cyan-700 ring-1 ring-amber-400/35 dark:text-cyan-300"
                    : isHarmony
                      ? "border border-amber-500/40 bg-amber-500/15 text-amber-700 ring-1 ring-cyan-400/35 dark:text-amber-300"
                      : isIOS
                        ? "bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900"
                        : "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300"
                }`}
              >
                {isHarmonyNext
                  ? "◎ HarmonyOS NEXT"
                  : isHarmony
                    ? "◎ HarmonyOS"
                    : isIOS
                      ? " iOS"
                      : "Android"}
              </span>
              <span
                className={`inline-flex shrink-0 items-center gap-0.5 rounded px-1.5 py-0.5 font-mono text-[10px] font-medium ${
                  isWifi
                    ? "bg-indigo-500/15 text-indigo-700 dark:text-indigo-300"
                    : "bg-slate-500/10 text-[var(--text-secondary)]"
                }`}
              >
                {isWifi ? (
                  <>
                    <Wifi className="h-2.5 w-2.5" />
                    <span>Wi-Fi</span>
                  </>
                ) : (
                  <>
                    <Cable className="h-2.5 w-2.5" />
                    <span>USB</span>
                  </>
                )}
              </span>
            </div>

            {/* Inline Editable Alias */}
            <div className="mt-1 flex min-h-[24px] items-center gap-1.5">
              {editingAlias ? (
                <input
                  ref={inputRef}
                  type="text"
                  value={aliasDraft}
                  onChange={(e) => setAliasDraft(e.target.value)}
                  onBlur={() => void commitAlias()}
                  onKeyDown={handleAliasKeyDown}
                  placeholder="输入设备备注名 (回车保存)..."
                  aria-label={`编辑设备 ${device.serial} 备注名`}
                  className="w-full rounded border border-blue-500 bg-canvas px-2 py-0.5 text-xs font-medium text-[var(--text-primary)] outline-none ring-2 ring-blue-500/20"
                />
              ) : (
                <button
                  type="button"
                  onClick={() => setEditingAlias(true)}
                  disabled={savingAlias}
                  title="点击修改设备备注名"
                  className="inline-flex max-w-full items-center gap-1.5 rounded px-1 -ml-1 py-0.5 text-xs transition-colors hover:bg-slate-500/10"
                >
                  <span
                    className={`truncate ${
                      device.alias
                        ? "font-medium text-blue-600 dark:text-blue-400"
                        : "text-[var(--text-muted)]"
                    }`}
                  >
                    {savingAlias
                      ? "保存中..."
                      : device.alias || "添加设备备注"}
                  </span>
                  <Pencil className="h-3 w-3 shrink-0 text-[var(--text-muted)] opacity-75 group-hover:opacity-100" />
                </button>
              )}
            </div>
          </div>

          {/* Live State Pill */}
          <div className="shrink-0">
            {isIdle && (
              <span className="inline-flex items-center gap-1.5 rounded-full border border-emerald-500/25 bg-emerald-500/10 px-2.5 py-0.5 text-xs font-semibold text-emerald-700 dark:text-emerald-300">
                <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />
                空闲
              </span>
            )}
            {isBusy && (
              <span className="inline-flex items-center gap-1.5 rounded-full border border-amber-500/30 bg-amber-500/10 px-2.5 py-0.5 text-xs font-semibold text-amber-700 dark:text-amber-300">
                <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-amber-500" />
                使用中 · {device.lease?.ownerName || "成员"}
              </span>
            )}
            {isOffline && (
              <span className="inline-flex items-center gap-1.5 rounded-full border border-slate-500/25 bg-slate-500/10 px-2.5 py-0.5 text-xs font-medium text-[var(--text-muted)]">
                <span className="h-1.5 w-1.5 rounded-full bg-slate-400" />
                离线
              </span>
            )}
          </div>
        </div>

        {/* Monospace Serial Bar */}
        <div className="mt-2.5 flex items-center justify-between rounded-lg border border-subtle bg-canvas/70 px-2.5 py-1.5">
          <div className="flex min-w-0 items-center gap-1.5">
            <Smartphone className="h-3.5 w-3.5 shrink-0 text-[var(--text-muted)]" />
            <code className="truncate font-mono text-xs text-[var(--text-secondary)]">
              {device.serial}
            </code>
          </div>
          <button
            type="button"
            onClick={() => void handleCopySerial()}
            title="复制序列号"
            aria-label={`复制序列号 ${device.serial}`}
            className="ml-2 inline-flex h-5 w-5 shrink-0 items-center justify-center rounded text-[var(--text-muted)] transition-colors hover:bg-slate-500/15 hover:text-[var(--text-primary)]"
          >
            {copiedSerial ? (
              <Check className="h-3 w-3 text-emerald-500" />
            ) : (
              <Copy className="h-3 w-3" />
            )}
          </button>
        </div>

        {/* AI MCP Human-Takeover Callout Banner */}
        {takeoverReason && (
          <div
            role="status"
            data-testid={`mcp-takeover-alert-${device.serial}`}
            className="mt-2.5 flex items-start gap-2 rounded-lg border border-violet-500/45 bg-gradient-to-r from-violet-500/15 via-indigo-500/15 to-cyan-500/15 px-2.5 py-2 text-xs font-medium text-violet-800 shadow-sm dark:text-cyan-200"
          >
            <span className="mt-0.5 h-2 w-2 shrink-0 animate-pulse rounded-full bg-cyan-400 ring-2 ring-violet-500/50" />
            <span className="leading-snug">
              🤖 AI 请求人工热接管：{takeoverReason}
            </span>
          </div>
        )}

        {/* Battery Thermal & Anti-Swelling Health Watchdog Alerts */}
        {device.healthAlert === "high_temp" && (
          <div
            role="alert"
            data-testid={`health-alert-${device.serial}`}
            className="mt-2 flex items-center gap-1.5 rounded-lg border border-rose-500/40 bg-rose-500/12 px-2.5 py-1.5 text-[11px] font-semibold text-rose-700 dark:text-rose-300"
          >
            <span>
              🔥 电池高温告警 ({(device.batteryTempC ?? 42).toFixed(1)}°C) · 请检查散热或断电
            </span>
          </div>
        )}

        {device.healthAlert === "prolonged_full_charge" && (
          <div
            role="status"
            data-testid={`health-alert-${device.serial}`}
            className="mt-2 flex items-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/12 px-2.5 py-1.5 text-[11px] font-semibold text-amber-700 dark:text-amber-300"
          >
            <span>⚠️ 连续满电 &gt;72h · 建议放电防锂电池鼓包</span>
          </div>
        )}

        {/* Phone Screen Live Thumbnail Viewport */}
        <div
          ref={previewBoxRef}
          data-testid={`device-preview-box-${device.serial}`}
          onClick={handlePreviewViewportClick}
          className={`relative mt-2.5 flex h-44 w-full items-center justify-center overflow-hidden rounded-xl border bg-slate-950 px-3 py-2.5 select-none ${
            isOffline
              ? "border-slate-800/70 opacity-75"
              : isIdle && previewUrl
                ? "cursor-pointer border-slate-800/90 hover:border-blue-500/60"
                : "cursor-pointer border-slate-800/90 hover:border-slate-700"
          }`}
        >
          {/* Subtle Studio Ambient Backlight */}
          <div
            aria-hidden="true"
            className="pointer-events-none absolute inset-0 bg-[radial-gradient(circle_at_50%_35%,rgba(37,99,235,0.14),transparent_72%)]"
          />

          {/* Miniature Hardware Phone Bezel */}
          <div className="relative flex h-full w-[96px] flex-col items-center overflow-hidden rounded-[14px] border-2 border-slate-800 bg-slate-900/95 shadow-[0_8px_24px_rgba(0,0,0,0.65)]">
            {/* Top Speaker / Dynamic Pill Notch */}
            <div
              aria-hidden="true"
              className="mt-1 mb-0.5 h-1 w-7 shrink-0 rounded-full bg-slate-800"
            />
            <div className="relative flex min-h-0 w-full flex-1 items-center justify-center overflow-hidden rounded-b-[11px] bg-black">
              {previewUrl ? (
                <img
                  src={previewUrl}
                  alt={`${hardwareName} 实时屏幕预览`}
                  data-testid={`device-preview-img-${device.serial}`}
                  className={`h-full w-full object-contain ${
                    isOffline ? "opacity-40 grayscale" : ""
                  }`}
                />
              ) : isOffline ? (
                <div className="flex flex-col items-center justify-center gap-1 px-1.5 text-center text-[10px] text-slate-500">
                  <Smartphone className="h-4 w-4 opacity-50" />
                  <span>设备已熄屏离线</span>
                </div>
              ) : (
                <div className="flex flex-col items-center justify-center gap-1 px-1.5 text-center">
                  {previewLoading ? (
                    <Loader2 className="h-4 w-4 animate-spin text-blue-400" />
                  ) : (
                    <Camera className="h-4 w-4 text-slate-400 transition-colors group-hover:text-blue-400" />
                  )}
                  <span className="font-mono text-[9px] text-slate-400 tabular-nums">
                    {resolutionLabel}
                  </span>
                  <span className="text-[9px] font-medium leading-tight text-blue-400/90">
                    {previewLoading ? "抓取画面中..." : "点击抓取实时画面"}
                  </span>
                </div>
              )}
            </div>
          </div>

          {/* Captured Timestamp Subtle Pill */}
          {previewCapturedAt && (
            <span className="pointer-events-none absolute bottom-2 left-2.5 rounded-md border border-slate-800/90 bg-slate-900/85 px-1.5 py-0.5 font-mono text-[10px] text-slate-300 backdrop-blur-sm tabular-nums">
              {new Date(previewCapturedAt).toLocaleTimeString("zh-CN", {
                hour12: false,
              })}
            </span>
          )}

          {/* Top-Right Crisp Refresh Preview Overlay Button */}
          {!isOffline && (
            <button
              type="button"
              disabled={previewLoading}
              data-testid={`refresh-preview-btn-${device.serial}`}
              title="刷新真机屏幕预览"
              aria-label={`刷新设备 ${device.serial} 屏幕预览`}
              onClick={(e) => {
                e.stopPropagation();
                void loadPreview(true);
              }}
              className="absolute right-2 top-2 z-10 inline-flex h-7 w-7 items-center justify-center rounded-lg border border-slate-700/80 bg-slate-900/85 text-slate-200 shadow-md backdrop-blur-sm transition-all hover:border-blue-500/60 hover:bg-blue-600 hover:text-white disabled:cursor-wait disabled:opacity-60"
            >
              <RefreshCw
                className={`h-3.5 w-3.5 ${previewLoading ? "animate-spin" : ""}`}
              />
            </button>
          )}
        </div>

        {/* High-Density Hardware Specs Grid */}
        <div className="mt-3 grid grid-cols-2 gap-2 text-xs">
          <div className="rounded-lg border border-subtle/70 bg-canvas/40 px-2.5 py-1.5">
            <div className="text-[11px] text-[var(--text-muted)]">系统版本</div>
            <div className="mt-0.5 truncate font-medium text-[var(--text-primary)] tabular-nums">
              {device.osVersion?.trim() ? (
                <>
                  {device.osVersion.trim()}
                  {!isHarmonyNext && !isIOS && device.sdkInt > 0 && (
                    <>
                      {" "}
                      <span className="text-[var(--text-muted)]">·</span> API{" "}
                      {device.sdkInt}
                    </>
                  )}
                </>
              ) : isHarmonyNext ? (
                <>HarmonyOS NEXT {device.androidVersion || "5.0"}</>
              ) : isIOS ? (
                <>iOS {device.androidVersion || "--"}</>
              ) : (
                <>
                  Android {device.androidVersion || "--"}{" "}
                  <span className="text-[var(--text-muted)]">·</span> API{" "}
                  {device.sdkInt || "--"}
                </>
              )}
            </div>
          </div>

          <div className="rounded-lg border border-subtle/70 bg-canvas/40 px-2.5 py-1.5">
            <div className="text-[11px] text-[var(--text-muted)]">物理分辨率</div>
            <div className="mt-0.5 font-mono font-medium text-[var(--text-primary)] tabular-nums">
              {device.width > 0 && device.height > 0
                ? `${device.width}×${device.height}`
                : "--"}
            </div>
          </div>

          <div className="rounded-lg border border-subtle/70 bg-canvas/40 px-2.5 py-1.5">
            <div className="text-[11px] text-[var(--text-muted)]">实时电量</div>
            <div className="mt-0.5 font-medium">{renderBattery()}</div>
          </div>

          <div className="rounded-lg border border-subtle/70 bg-canvas/40 px-2.5 py-1.5">
            <div className="text-[11px] text-[var(--text-muted)]">架构 / 节点</div>
            <div className="mt-0.5 flex items-center gap-1 truncate font-mono text-[11px] font-medium text-[var(--text-secondary)]">
              <Cpu className="h-3 w-3 shrink-0 text-[var(--text-muted)]" />
              <span className="truncate">{device.abi || "arm64-v8a"}</span>
            </div>
          </div>
        </div>
      </div>

      {/* Bottom Action Button */}
      <div className="mt-4 flex items-center gap-2 pt-1">
        <div className="min-w-0 flex-1">
          {isIdle && (
            <button
              type="button"
              disabled={connecting}
              onClick={() => onConnect(device, false)}
              className="flex h-9 w-full items-center justify-center gap-1.5 rounded-lg bg-blue-600 px-3 text-xs font-semibold text-white shadow-sm shadow-blue-600/20 transition-all hover:bg-blue-500 active:scale-[0.99] disabled:cursor-wait disabled:opacity-60"
            >
              <MonitorPlay className="h-3.5 w-3.5" />
              <span>{connecting ? "正在建立远控流..." : "立即远控"}</span>
            </button>
          )}

          {isBusy && canTakeover && (
            <button
              type="button"
              disabled={connecting}
              onClick={() => onConnect(device, true)}
              className="flex h-9 w-full items-center justify-center gap-1.5 rounded-lg border border-amber-500/45 bg-amber-500/10 px-3 text-xs font-semibold text-amber-700 transition-all hover:bg-amber-500/20 dark:text-amber-300 disabled:cursor-wait disabled:opacity-60"
            >
              <ShieldAlert className="h-3.5 w-3.5" />
              <span>{connecting ? "正在接管会话..." : "强制接管"}</span>
            </button>
          )}

          {isBusy && !canTakeover && (
            <button
              type="button"
              disabled
              className="flex h-9 w-full cursor-not-allowed items-center justify-center gap-1.5 rounded-lg border border-subtle bg-canvas px-3 text-xs font-medium text-[var(--text-muted)]"
            >
              <span>占用中 ({device.lease?.ownerName || "其他成员"})</span>
            </button>
          )}

          {isOffline && (
            <button
              type="button"
              disabled
              className="flex h-9 w-full cursor-not-allowed items-center justify-center gap-1.5 rounded-lg border border-subtle bg-canvas px-3 text-xs font-medium text-[var(--text-muted)]"
            >
              <span>设备离线</span>
            </button>
          )}
        </div>

        {!isOffline && onRequestBorrow && (
          <button
            type="button"
            onClick={() => onRequestBorrow(device)}
            title="提交设备借用审批申请"
            data-testid={`borrow-request-btn-${device.serial}`}
            className="inline-flex h-9 shrink-0 items-center gap-1 rounded-lg border border-subtle bg-canvas px-2.5 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:border-blue-500/40 hover:text-blue-600 dark:hover:text-blue-400"
          >
            <ClipboardSignature className="h-3.5 w-3.5" />
            <span>申请借用</span>
          </button>
        )}

        {isIOS && !isOffline && onConfigureWDA && (
          <button
            type="button"
            onClick={() => onConfigureWDA(device)}
            title="配置 iOS WebDriverAgent (WDA) 与 DDI 驱动镜像"
            data-testid={`wda-config-btn-${device.serial}`}
            className="inline-flex h-9 shrink-0 items-center gap-1 rounded-lg border border-subtle bg-canvas px-2.5 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:border-blue-500/40 hover:text-blue-600 dark:hover:text-blue-400"
          >
            <Settings2 className="h-3.5 w-3.5" />
            <span>WDA 配置</span>
          </button>
        )}
      </div>
    </article>
  );
};
