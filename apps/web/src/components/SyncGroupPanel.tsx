import type {
  AuthUser,
  DeviceSnapshot,
  FollowerMatchedBy,
  FollowerSyncOutcome,
  SyncGroup,
} from "@aerotest/protocol";
import {
  AlertCircle,
  Loader2,
  Play,
  RadioTower,
  Square,
} from "lucide-react";
import React, { useMemo, useState } from "react";
import { createSyncGroup, deleteSyncGroup } from "../lib/api";
import { useDeviceStore } from "../stores/deviceStore";
import { formatDeviceDisplayName } from "./DeviceCard";

export interface SyncActionLogEntry {
  id: number;
  actionSummary: string;
  outcomes: FollowerSyncOutcome[];
  ts: number;
}

export interface SyncGroupPanelProps {
  masterDevice: DeviceSnapshot;
  currentUser: AuthUser | null;
  activeGroup: SyncGroup | null;
  recentLogs: SyncActionLogEntry[];
  onGroupChange: (group: SyncGroup | null) => void;
}

export function formatFollowerMatchedBadge(matchedBy: FollowerMatchedBy, ok: boolean): {
  label: string;
  className: string;
} {
  if (!ok || matchedBy === "notFound") {
    return {
      label: "未找到控件",
      className:
        "border-rose-500/35 bg-rose-500/15 text-rose-700 dark:text-rose-300",
    };
  }
  switch (matchedBy) {
    case "resourceId":
    case "resourceIdTail":
      return {
        label: "#id 精准命中",
        className:
          "border-emerald-500/35 bg-emerald-500/15 text-emerald-700 dark:text-emerald-300",
      };
    case "text":
    case "contentDesc":
    case "semantic":
      return {
        label: "文本语义命中",
        className:
          "border-blue-500/35 bg-blue-500/15 text-blue-700 dark:text-blue-300",
      };
    case "coordinateFallback":
      return {
        label: "坐标兜底",
        className:
          "border-amber-500/35 bg-amber-500/15 text-amber-700 dark:text-amber-300",
      };
    case "directAction":
    default:
      return {
        label: "直接同步",
        className:
          "border-indigo-500/35 bg-indigo-500/15 text-indigo-700 dark:text-indigo-300",
      };
  }
}

export const SyncGroupPanel: React.FC<SyncGroupPanelProps> = ({
  masterDevice,
  currentUser,
  activeGroup,
  recentLogs,
  onGroupChange,
}) => {
  const devicesMap = useDeviceStore((s) => s.devices);
  const [selectedSerials, setSelectedSerials] = useState<string[]>(
    activeGroup?.followerSerials ?? []
  );
  const [coordinateFallback, setCoordinateFallback] = useState<boolean>(
    activeGroup?.coordinateFallback ?? true
  );
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const isAdmin = currentUser?.role?.toLowerCase() === "admin";

  const candidateFollowers = useMemo(() => {
    return Object.values(devicesMap).filter((d) => {
      if (d.serial === masterDevice.serial || d.state === "OFFLINE") {
        return false;
      }
      if (d.state === "IDLE") {
        return true;
      }
      if (isAdmin) {
        return true;
      }
      return Boolean(
        currentUser?.id && d.lease?.ownerUserId === currentUser.id
      );
    });
  }, [devicesMap, masterDevice.serial, isAdmin, currentUser?.id]);

  const toggleFollower = (serial: string) => {
    if (activeGroup) {
      return;
    }
    setSelectedSerials((prev) =>
      prev.includes(serial)
        ? prev.filter((s) => s !== serial)
        : [...prev, serial]
    );
  };

  const handleStartSync = async () => {
    if (selectedSerials.length === 0 || busy) {
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const created = await createSyncGroup({
        masterSerial: masterDevice.serial,
        followerSerials: selectedSerials,
        coordinateFallback,
      });
      onGroupChange(created);
    } catch (err) {
      setError(err instanceof Error ? err.message : "创建 1 控 N 同步组失败");
    } finally {
      setBusy(false);
    }
  };

  const handleStopSync = async () => {
    if (!activeGroup || busy) {
      return;
    }
    setBusy(true);
    setError(null);
    try {
      await deleteSyncGroup(activeGroup.id);
    } catch {
      // Clear local state even if group already expired on server
    } finally {
      onGroupChange(null);
      setBusy(false);
    }
  };

  return (
    <div className="flex h-full min-h-0 flex-col gap-3">
      {/* Header & Active Toggle */}
      <div className="space-y-2.5 rounded-xl border border-subtle bg-canvas/50 p-3">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <RadioTower
              className={`h-4 w-4 ${
                activeGroup
                  ? "animate-pulse text-emerald-500"
                  : "text-blue-500"
              }`}
            />
            <span className="text-xs font-semibold text-[var(--text-primary)]">
              语义级 1 控 N 多真机同步
            </span>
          </div>
          {activeGroup && (
            <span className="rounded-full bg-emerald-500/15 px-2 py-0.5 font-mono text-[10px] font-semibold text-emerald-700 dark:text-emerald-300">
              同步中 · {activeGroup.followerSerials.length} 台从机
            </span>
          )}
        </div>

        <p className="text-[11px] leading-relaxed text-[var(--text-muted)]">
          打破传统固定分辨率坐标广播：在主机点击控件时，从机自动按{" "}
          <code className="font-mono">#id → 文本语义 → 坐标兜底</code>{" "}
          跨异构屏幕尺寸与跨 Android/iOS 智能对齐点击。
        </p>

        <label className="flex cursor-pointer items-center gap-2 pt-0.5 text-xs text-[var(--text-secondary)] select-none">
          <input
            type="checkbox"
            disabled={Boolean(activeGroup)}
            checked={
              activeGroup ? activeGroup.coordinateFallback : coordinateFallback
            }
            onChange={(e) => setCoordinateFallback(e.target.checked)}
            className="h-3.5 w-3.5 rounded border-subtle text-blue-600 focus:ring-blue-500"
          />
          <span>无匹配控件时允许坐标比例兜底</span>
        </label>

        {activeGroup ? (
          <button
            type="button"
            disabled={busy}
            onClick={() => void handleStopSync()}
            data-testid="stop-sync-group-btn"
            className="flex h-8 w-full items-center justify-center gap-1.5 rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 text-xs font-semibold text-rose-700 hover:bg-rose-600 hover:text-white dark:text-rose-300 dark:hover:bg-rose-600 dark:hover:text-white disabled:opacity-50"
          >
            {busy ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <Square className="h-3.5 w-3.5" />
            )}
            <span>停止 1 控 N 同步</span>
          </button>
        ) : (
          <button
            type="button"
            disabled={busy || selectedSerials.length === 0}
            onClick={() => void handleStartSync()}
            data-testid="start-sync-group-btn"
            className="flex h-8 w-full items-center justify-center gap-1.5 rounded-lg bg-blue-600 px-3 text-xs font-semibold text-white hover:bg-blue-500 disabled:cursor-not-allowed disabled:opacity-50"
          >
            {busy ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <Play className="h-3.5 w-3.5" />
            )}
            <span>
              启动同步 ({selectedSerials.length} 台从机)
            </span>
          </button>
        )}
      </div>

      {error && (
        <div
          role="alert"
          className="flex items-center gap-1.5 rounded-lg border border-rose-500/35 bg-rose-500/10 px-2.5 py-1.5 text-[11px] text-rose-700 dark:text-rose-300"
        >
          <AlertCircle className="h-3.5 w-3.5 shrink-0" />
          <span className="break-all">{error}</span>
        </div>
      )}

      {/* Follower Device Selector */}
      <div className="space-y-1.5">
        <div className="flex items-center justify-between text-[11px] font-medium text-[var(--text-secondary)]">
          <span>选择同步从机 (Followers)</span>
          <span>共 {candidateFollowers.length} 台可用</span>
        </div>

        {candidateFollowers.length === 0 ? (
          <div className="rounded-xl border border-dashed border-subtle bg-canvas/35 px-3 py-5 text-center text-xs text-[var(--text-muted)]">
            当前暂无其他空闲在线真机可作为同步从机
          </div>
        ) : (
          <div className="max-h-40 space-y-1.5 overflow-y-auto pr-0.5">
            {candidateFollowers.map((dev) => {
              const checked = activeGroup
                ? activeGroup.followerSerials.includes(dev.serial)
                : selectedSerials.includes(dev.serial);
              const isIOS = dev.platform === "ios";
              return (
                <label
                  key={dev.serial}
                  className={`flex cursor-pointer items-center justify-between gap-2 rounded-xl border p-2.5 text-xs transition-colors ${
                    checked
                      ? "border-blue-500 bg-blue-500/10"
                      : "border-subtle bg-canvas/45 hover:border-blue-500/40"
                  }`}
                >
                  <div className="flex min-w-0 items-center gap-2">
                    <input
                      type="checkbox"
                      disabled={Boolean(activeGroup)}
                      checked={checked}
                      onChange={() => toggleFollower(dev.serial)}
                      className="h-3.5 w-3.5 rounded border-subtle text-blue-600"
                    />
                    <div className="min-w-0">
                      <div className="flex items-center gap-1.5">
                        <span className="truncate font-semibold text-[var(--text-primary)]">
                          {dev.alias || formatDeviceDisplayName(dev)}
                        </span>
                        <span className="rounded bg-slate-500/15 px-1 py-0.2 font-mono text-[10px]">
                          {isIOS ? "iOS" : "Android"}
                        </span>
                      </div>
                      <div className="truncate font-mono text-[10px] text-[var(--text-muted)]">
                        {dev.serial} · {dev.width}×{dev.height}
                      </div>
                    </div>
                  </div>
                </label>
              );
            })}
          </div>
        )}
      </div>

      {/* Live Per-Follower Outcome Telemetry Stream */}
      <div className="flex min-h-0 flex-1 flex-col gap-1.5">
        <span className="text-[11px] font-medium text-[var(--text-secondary)]">
          实时语义对齐命中回执
        </span>
        <div className="min-h-[120px] flex-1 space-y-2 overflow-y-auto rounded-xl border border-subtle bg-canvas/40 p-2.5">
          {recentLogs.length === 0 ? (
            <div className="py-6 text-center text-xs text-[var(--text-muted)]">
              {activeGroup
                ? "请在左侧主机屏幕执行点击/滑动/输入，从机命中策略与耗时将实时显示"
                : "启动同步组后，在此实时观测每台从机的控件命中方式与延迟"}
            </div>
          ) : (
            recentLogs.map((entry) => (
              <div
                key={entry.id}
                className="space-y-1.5 rounded-lg border border-subtle bg-surface p-2 text-[11px]"
              >
                <div className="flex items-center justify-between font-medium text-[var(--text-primary)]">
                  <span className="truncate">{entry.actionSummary}</span>
                  <span className="shrink-0 font-mono text-[10px] text-[var(--text-muted)]">
                    {new Date(entry.ts).toLocaleTimeString("zh-CN", {
                      hour12: false,
                    })}
                  </span>
                </div>
                <div className="space-y-1">
                  {entry.outcomes.map((out) => {
                    const badge = formatFollowerMatchedBadge(
                      out.matchedBy,
                      out.ok
                    );
                    const dev = devicesMap[out.serial];
                    return (
                      <div
                        key={out.serial}
                        className="flex items-center justify-between gap-1.5"
                      >
                        <span className="min-w-0 flex-1 truncate font-mono text-[10px] text-[var(--text-secondary)]">
                          {dev ? formatDeviceDisplayName(dev) : out.serial}
                        </span>
                        <span
                          className={`shrink-0 rounded-full border px-2 py-0.5 text-[10px] font-semibold ${badge.className}`}
                        >
                          {badge.label}
                        </span>
                        <span className="shrink-0 font-mono text-[10px] text-[var(--text-muted)] tabular-nums">
                          {out.latencyMs}ms
                        </span>
                      </div>
                    );
                  })}
                </div>
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  );
};
