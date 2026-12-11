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
  Check,
  ClipboardSignature,
  Copy,
  Cpu,
  MonitorPlay,
  Pencil,
  Settings2,
  ShieldAlert,
  Smartphone,
  Wifi,
} from "lucide-react";
import React, { useEffect, useRef, useState } from "react";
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
  const inputRef = useRef<HTMLInputElement | null>(null);
  const skipBlurSaveRef = useRef(false);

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
    if (pct >= 65) {
      return (
        <span className="inline-flex items-center gap-1 text-emerald-600 dark:text-emerald-400 tabular-nums">
          <BatteryCharging className="h-3.5 w-3.5" />
          {pct}%
        </span>
      );
    }
    if (pct >= 25) {
      return (
        <span className="inline-flex items-center gap-1 text-amber-600 dark:text-amber-400 tabular-nums">
          <BatteryMedium className="h-3.5 w-3.5" />
          {pct}%
        </span>
      );
    }
    return (
      <span className="inline-flex items-center gap-1 text-rose-600 dark:text-rose-400 tabular-nums">
        <BatteryLow className="h-3.5 w-3.5" />
        {pct}%
      </span>
    );
  };

  return (
    <article
      className={`group relative flex flex-col justify-between rounded-xl border bg-surface p-4 shadow-sm transition-all ${
        isOffline
          ? "border-subtle opacity-75"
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
