import type { AuthUser, DeviceSnapshot } from "@aerotest/protocol";
import {
  AlertCircle,
  Cable,
  CheckCircle2,
  Layers,
  MonitorPlay,
  RefreshCw,
  Search,
  Server,
  Terminal,
  X,
} from "lucide-react";
import React, { useMemo, useState } from "react";
import { DeviceCard } from "../components/DeviceCard";
import { IOSWDAModal } from "../components/IOSWDAModal";
import {
  type DevicePlatformFilter,
  type DeviceStateFilter,
  getEffectivePlatform,
  selectOrderedDevices,
  useDeviceStore,
} from "../stores/deviceStore";

export interface DeviceHubPageProps {
  currentUser: AuthUser | null;
  connectingSerial: string | null;
  connectError: string | null;
  onDismissError: () => void;
  onStartRemote: (device: DeviceSnapshot, takeover: boolean) => void;
}

const FILTER_PILLS: Array<{ value: DeviceStateFilter; label: string }> = [
  { value: "ALL", label: "全部" },
  { value: "IDLE", label: "空闲可用" },
  { value: "BUSY", label: "远控占用" },
  { value: "OFFLINE", label: "已离线" },
];

const PLATFORM_PILLS: Array<{ value: DevicePlatformFilter; label: string }> = [
  { value: "ALL", label: "全部平台" },
  { value: "android", label: "Android" },
  { value: "ios", label: "iOS" },
];

export const DeviceHubPage: React.FC<DeviceHubPageProps> = ({
  currentUser,
  connectingSerial,
  connectError,
  onDismissError,
  onStartRemote,
}) => {
  const {
    devices,
    loading,
    searchQuery,
    stateFilter,
    platformFilter,
    loadDevices,
    renameAlias,
    setSearchQuery,
    setStateFilter,
    setPlatformFilter,
  } = useDeviceStore();

  const [wdaModalDevice, setWdaModalDevice] = useState<DeviceSnapshot | null>(
    null
  );

  const allDevices = useMemo(() => Object.values(devices), [devices]);

  const kpis = useMemo(() => {
    let idle = 0;
    let busy = 0;
    let offline = 0;
    let androidCount = 0;
    let iosCount = 0;
    const onlineAgents = new Set<string>();

    for (const d of allDevices) {
      if (getEffectivePlatform(d) === "ios") {
        iosCount++;
      } else {
        androidCount++;
      }
      if (d.state === "IDLE") {
        idle++;
        onlineAgents.add(d.agentId || "local-embedded");
      } else if (d.state === "BUSY") {
        busy++;
        onlineAgents.add(d.agentId || "local-embedded");
      } else {
        offline++;
      }
    }

    return {
      total: allDevices.length,
      idle,
      busy,
      offline,
      androidCount,
      iosCount,
      onlineNodes: onlineAgents.size,
    };
  }, [allDevices]);

  const filteredDevices = useMemo(
    () =>
      selectOrderedDevices(devices, searchQuery, stateFilter, platformFilter),
    [devices, searchQuery, stateFilter, platformFilter]
  );

  const countForPlatform = (p: DevicePlatformFilter): number => {
    switch (p) {
      case "ALL":
        return kpis.total;
      case "android":
        return kpis.androidCount;
      case "ios":
        return kpis.iosCount;
    }
  };

  const countForFilter = (f: DeviceStateFilter): number => {
    switch (f) {
      case "ALL":
        return kpis.total;
      case "IDLE":
        return kpis.idle;
      case "BUSY":
        return kpis.busy;
      case "OFFLINE":
        return kpis.offline;
    }
  };

  return (
    <main className="mx-auto max-w-[1920px] px-5 py-5">
      {/* Top KPI Summary Row */}
      <section
        aria-label="设备池核心指标"
        className="grid grid-cols-2 gap-3.5 lg:grid-cols-4"
      >
        <div className="flex items-center justify-between rounded-xl border border-subtle bg-surface px-4 py-3.5 shadow-sm">
          <div>
            <div className="text-xs font-medium text-[var(--text-muted)]">
              总设备
            </div>
            <div className="mt-1 font-mono text-2xl font-semibold tracking-tight text-[var(--text-primary)] tabular-nums">
              {kpis.total}
            </div>
          </div>
          <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-slate-500/10 text-[var(--text-secondary)]">
            <Layers className="h-5 w-5" />
          </div>
        </div>

        <div className="flex items-center justify-between rounded-xl border border-subtle bg-surface px-4 py-3.5 shadow-sm">
          <div>
            <div className="text-xs font-medium text-[var(--text-muted)]">
              空闲可用
            </div>
            <div className="mt-1 font-mono text-2xl font-semibold tracking-tight text-emerald-600 dark:text-emerald-400 tabular-nums">
              {kpis.idle}
            </div>
          </div>
          <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-emerald-500/10 text-emerald-600 dark:text-emerald-400">
            <CheckCircle2 className="h-5 w-5" />
          </div>
        </div>

        <div className="flex items-center justify-between rounded-xl border border-subtle bg-surface px-4 py-3.5 shadow-sm">
          <div>
            <div className="text-xs font-medium text-[var(--text-muted)]">
              远控占用
            </div>
            <div className="mt-1 font-mono text-2xl font-semibold tracking-tight text-amber-600 dark:text-amber-400 tabular-nums">
              {kpis.busy}
            </div>
          </div>
          <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-amber-500/10 text-amber-600 dark:text-amber-400">
            <MonitorPlay className="h-5 w-5" />
          </div>
        </div>

        <div className="flex items-center justify-between rounded-xl border border-subtle bg-surface px-4 py-3.5 shadow-sm">
          <div>
            <div className="text-xs font-medium text-[var(--text-muted)]">
              在线节点
            </div>
            <div className="mt-1 font-mono text-2xl font-semibold tracking-tight text-blue-600 dark:text-blue-400 tabular-nums">
              {kpis.onlineNodes}
            </div>
          </div>
          <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-blue-500/10 text-blue-600 dark:text-blue-400">
            <Server className="h-5 w-5" />
          </div>
        </div>
      </section>

      {/* Error Banner */}
      {connectError && (
        <div
          role="alert"
          className="mt-4 flex items-center justify-between gap-3 rounded-xl border border-rose-500/35 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-700 dark:text-rose-300"
        >
          <div className="flex items-center gap-2">
            <AlertCircle className="h-4 w-4 shrink-0" />
            <span className="font-medium">{connectError}</span>
          </div>
          <button
            type="button"
            onClick={onDismissError}
            aria-label="关闭错误提示"
            className="rounded p-1 hover:bg-rose-500/15"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {/* Search & Filter Toolbar */}
      <section className="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-subtle bg-surface px-3.5 py-2.5 shadow-sm">
        <div className="relative min-w-[260px] flex-1 max-w-md">
          <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-[var(--text-muted)]" />
          <input
            type="text"
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="搜索型号、备注名、序列号、Android/iOS 版本或占用人..."
            aria-label="搜索设备"
            className="h-8 w-full rounded-lg border border-subtle bg-canvas pl-9 pr-8 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:border-blue-500 focus:outline-none"
          />
          {searchQuery && (
            <button
              type="button"
              onClick={() => setSearchQuery("")}
              aria-label="清空搜索"
              className="absolute right-2 top-1/2 -translate-y-1/2 rounded p-0.5 text-[var(--text-muted)] hover:text-[var(--text-primary)]"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div
            className="inline-flex items-center rounded-lg border border-subtle bg-canvas p-0.5"
            role="group"
            aria-label="设备平台筛选"
          >
            {PLATFORM_PILLS.map((pill) => {
              const active = platformFilter === pill.value;
              return (
                <button
                  key={pill.value}
                  type="button"
                  data-testid={`platform-filter-${pill.value}`}
                  onClick={() => setPlatformFilter(pill.value)}
                  className={`inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium transition-all ${
                    active
                      ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                      : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                  }`}
                >
                  <span>{pill.label}</span>
                  <span className="rounded bg-slate-500/10 px-1.5 py-0.2 font-mono text-[10px] tabular-nums">
                    {countForPlatform(pill.value)}
                  </span>
                </button>
              );
            })}
          </div>

          <div
            className="inline-flex items-center rounded-lg border border-subtle bg-canvas p-0.5"
            role="group"
            aria-label="设备状态筛选"
          >
            {FILTER_PILLS.map((pill) => {
              const active = stateFilter === pill.value;
              return (
                <button
                  key={pill.value}
                  type="button"
                  onClick={() => setStateFilter(pill.value)}
                  className={`inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium transition-all ${
                    active
                      ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                      : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                  }`}
                >
                  <span>{pill.label}</span>
                  <span className="rounded bg-slate-500/10 px-1.5 py-0.2 font-mono text-[10px] tabular-nums">
                    {countForFilter(pill.value)}
                  </span>
                </button>
              );
            })}
          </div>

          <button
            type="button"
            onClick={() => void loadDevices()}
            disabled={loading}
            title="刷新设备列表"
            className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-subtle bg-canvas px-2.5 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:border-blue-500/40 hover:text-[var(--text-primary)]"
          >
            <RefreshCw
              className={`h-3.5 w-3.5 ${loading ? "animate-spin" : ""}`}
            />
            <span>刷新</span>
          </button>
        </div>
      </section>

      {/* Device Grid or Empty State */}
      {allDevices.length === 0 ? (
        <section className="mt-5 flex flex-col items-center justify-center rounded-2xl border border-dashed border-subtle bg-surface/70 px-6 py-16 text-center">
          <div className="flex h-14 w-14 items-center justify-center rounded-2xl bg-blue-600/10 text-blue-600 dark:bg-blue-500/15 dark:text-blue-400">
            <Cable className="h-7 w-7" />
          </div>
          <h2 className="mt-4 text-base font-semibold text-[var(--text-primary)]">
            暂未发现已接入的 Android 真机（同时支持 iOS 真机）
          </h2>
          <p className="mt-1.5 max-w-lg text-xs leading-relaxed text-[var(--text-muted)]">
            请通过 USB 数据线将 Android 或 iPhone 真机接入当前机器或远端 Agent 节点：Android 开启「USB 调试」并点击授权，iOS 点击「信任此电脑」即可免 iproxy 自动上线。
          </p>
          <div className="mt-5 flex items-center gap-2 rounded-xl border border-subtle bg-canvas px-4 py-2.5 font-mono text-xs text-[var(--text-secondary)]">
            <Terminal className="h-4 w-4 text-blue-500" />
            <span>adb devices</span>
            <span className="text-[var(--text-muted)]">
              # 确认设备状态显示为 device 后将毫秒级自动上线
            </span>
          </div>
        </section>
      ) : filteredDevices.length === 0 ? (
        <section className="mt-5 flex flex-col items-center justify-center rounded-2xl border border-subtle bg-surface/70 px-6 py-14 text-center">
          <p className="text-sm font-medium text-[var(--text-secondary)]">
            没有符合当前搜索或状态筛选的设备
          </p>
          <button
            type="button"
            onClick={() => {
              setSearchQuery("");
              setStateFilter("ALL");
              setPlatformFilter("ALL");
            }}
            className="mt-3 rounded-lg border border-subtle bg-surface px-3 py-1.5 text-xs font-medium text-blue-600 hover:border-blue-500/40 dark:text-blue-400"
          >
            重置筛选条件
          </button>
        </section>
      ) : (
        <section
          aria-label="真机矩阵卡片列表"
          className="mt-4 grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 2xl:grid-cols-5"
        >
          {filteredDevices.map((dev) => (
            <DeviceCard
              key={dev.serial}
              device={dev}
              currentUser={currentUser}
              connecting={connectingSerial === dev.serial}
              onConnect={onStartRemote}
              onRenameAlias={renameAlias}
              onConfigureWDA={(d) => setWdaModalDevice(d)}
            />
          ))}
        </section>
      )}
      <IOSWDAModal
        device={wdaModalDevice}
        onClose={() => setWdaModalDevice(null)}
        onConfigured={() => void loadDevices()}
      />
    </main>
  );
};
