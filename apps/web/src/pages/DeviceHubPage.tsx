import {
  type AuthUser,
  type DeviceSnapshot,
  effectiveDevicePlatform,
  isHarmonyOSDevice,
} from "@aerotest/protocol";
import {
  AlertCircle,
  Cable,
  CheckCircle2,
  ClipboardSignature,
  Layers,
  Loader2,
  MonitorPlay,
  RefreshCw,
  Search,
  Server,
  Terminal,
  X,
} from "lucide-react";
import React, { useEffect, useMemo, useState } from "react";
import {
  DeviceCard,
  formatDeviceDisplayName,
} from "../components/DeviceCard";
import { IOSWDAModal } from "../components/IOSWDAModal";
import { createApproval } from "../lib/api";
import {
  type DevicePlatformFilter,
  type DeviceStateFilter,
  selectOrderedDevices,
  useDeviceStore,
} from "../stores/deviceStore";

export interface DeviceHubPageProps {
  currentUser: AuthUser | null;
  connectingSerial: string | null;
  connectError: string | null;
  approvalPromptDevice?: DeviceSnapshot | null;
  onClearApprovalPrompt?: () => void;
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
  { value: "harmonyos", label: "HarmonyOS" },
];

export const DeviceHubPage: React.FC<DeviceHubPageProps> = ({
  currentUser,
  connectingSerial,
  connectError,
  approvalPromptDevice,
  onClearApprovalPrompt,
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

  // Device Borrowing Approval Dialog State
  const [borrowModalDevice, setBorrowModalDevice] =
    useState<DeviceSnapshot | null>(null);
  const [borrowDuration, setBorrowDuration] = useState<number>(60);
  const [borrowReason, setBorrowReason] = useState<string>(
    "版本回归与真机远程联调测试"
  );
  const [submittingBorrow, setSubmittingBorrow] = useState(false);
  const [borrowErr, setBorrowErr] = useState<string | null>(null);
  const [borrowToast, setBorrowToast] = useState<string | null>(null);

  useEffect(() => {
    if (approvalPromptDevice) {
      setBorrowModalDevice(approvalPromptDevice);
      setBorrowErr(null);
    }
  }, [approvalPromptDevice]);

  const closeBorrowModal = () => {
    setBorrowModalDevice(null);
    setBorrowErr(null);
    onClearApprovalPrompt?.();
  };

  const handleSubmitBorrowRequest = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!borrowModalDevice || submittingBorrow) {
      return;
    }
    setSubmittingBorrow(true);
    setBorrowErr(null);
    try {
      const created = await createApproval({
        serial: borrowModalDevice.serial,
        durationMinutes: Math.max(5, borrowDuration || 30),
        reason: borrowReason.trim() || "远控真机调试申请",
      });
      const devLabel =
        borrowModalDevice.alias || formatDeviceDisplayName(borrowModalDevice);
      setBorrowToast(
        `已提交设备「${devLabel}」(${created.serial}) 借用申请（${created.durationMinutes} 分钟），待管理员审批后即可立即远控`
      );
      closeBorrowModal();
      onDismissError();
    } catch (err) {
      setBorrowErr(
        err instanceof Error ? err.message : "提交设备借用申请失败"
      );
    } finally {
      setSubmittingBorrow(false);
    }
  };

  const allDevices = useMemo(() => Object.values(devices), [devices]);

  const kpis = useMemo(() => {
    let idle = 0;
    let busy = 0;
    let offline = 0;
    let androidCount = 0;
    let iosCount = 0;
    let harmonyCount = 0;
    const onlineAgents = new Set<string>();

    for (const d of allDevices) {
      if (isHarmonyOSDevice(d)) {
        harmonyCount++;
      } else if (effectiveDevicePlatform(d) === "ios") {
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
      harmonyCount,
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
      case "harmonyos":
        return kpis.harmonyCount;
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

      {/* Borrow Request Confirmation Toast */}
      {borrowToast && (
        <div
          role="status"
          data-testid="borrow-approval-toast"
          className="mt-4 flex items-center justify-between gap-3 rounded-xl border border-emerald-500/35 bg-emerald-500/10 px-4 py-2.5 text-xs text-emerald-700 dark:text-emerald-300"
        >
          <div className="flex items-center gap-2">
            <CheckCircle2 className="h-4 w-4 shrink-0" />
            <span className="font-medium">{borrowToast}</span>
          </div>
          <button
            type="button"
            onClick={() => setBorrowToast(null)}
            aria-label="关闭借用申请提示"
            className="rounded p-1 hover:bg-emerald-500/15"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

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
            placeholder="搜索型号、备注名、序列号、Android/iOS/HarmonyOS 版本或占用人..."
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
            暂未发现已接入的 Android 真机（同时支持 iOS / HarmonyOS 鸿蒙真机）
          </h2>
          <p className="mt-1.5 max-w-lg text-xs leading-relaxed text-[var(--text-muted)]">
            请通过 USB 数据线将 Android、iPhone 或鸿蒙真机接入当前机器或远端 Agent 节点：Android 开启「USB 调试」并点击授权，iOS 点击「信任此电脑」，HarmonyOS NEXT 开启「HDC 调试」即可毫秒级自动上线。
          </p>
          <div className="mt-5 flex flex-wrap items-center justify-center gap-2 rounded-xl border border-subtle bg-canvas px-4 py-2.5 font-mono text-xs text-[var(--text-secondary)]">
            <Terminal className="h-4 w-4 text-blue-500" />
            <span>adb devices / hdc list targets</span>
            <span className="text-[var(--text-muted)]">
              # 确认设备连接就绪后将毫秒级自动上线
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
              onRequestBorrow={(d) => {
                setBorrowModalDevice(d);
                setBorrowErr(null);
              }}
            />
          ))}
        </section>
      )}
      <IOSWDAModal
        device={wdaModalDevice}
        onClose={() => setWdaModalDevice(null)}
        onConfigured={() => void loadDevices()}
      />

      {/* Device Borrowing Approval Request Modal */}
      {borrowModalDevice && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="申请借用真机审批"
          data-testid="borrow-approval-modal"
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4 backdrop-blur-sm"
        >
          <div className="w-full max-w-md overflow-hidden rounded-2xl border border-subtle bg-surface shadow-2xl">
            <div className="flex items-center justify-between border-b border-subtle bg-canvas/70 px-5 py-3.5">
              <div className="flex items-center gap-2.5">
                <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-blue-600/15 text-blue-600 dark:text-blue-400">
                  <ClipboardSignature className="h-4 w-4" />
                </div>
                <div>
                  <h3 className="text-sm font-semibold text-[var(--text-primary)]">
                    提交设备借用申请
                  </h3>
                  <p className="text-[11px] text-[var(--text-muted)]">
                    当前工作区已启用真机借用准入控制，审批通过后有效期内可直接远控
                  </p>
                </div>
              </div>
              <button
                type="button"
                onClick={closeBorrowModal}
                className="rounded-lg p-1 text-[var(--text-muted)] hover:bg-slate-500/15"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <form
              onSubmit={handleSubmitBorrowRequest}
              className="space-y-3.5 p-5 text-xs"
            >
              {borrowErr && (
                <div
                  role="alert"
                  className="flex items-center gap-2 rounded-xl border border-rose-500/35 bg-rose-500/10 px-3 py-2 text-rose-700 dark:text-rose-300"
                >
                  <AlertCircle className="h-4 w-4 shrink-0" />
                  <span>{borrowErr}</span>
                </div>
              )}

              <div className="rounded-xl border border-subtle bg-canvas/55 p-3">
                <div className="font-semibold text-[var(--text-primary)]">
                  {borrowModalDevice.alias ||
                    formatDeviceDisplayName(borrowModalDevice)}
                </div>
                <div className="mt-0.5 font-mono text-[11px] text-[var(--text-muted)]">
                  序列号: {borrowModalDevice.serial}
                </div>
              </div>

              <div>
                <label className="block font-medium text-[var(--text-secondary)]">
                  申请借用时长 (分钟)
                </label>
                <select
                  value={borrowDuration}
                  aria-label="申请借用时长"
                  data-testid="borrow-duration-select"
                  onChange={(e) =>
                    setBorrowDuration(
                      Number.parseInt(e.target.value || "60", 10) || 60
                    )
                  }
                  className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                >
                  <option value={30}>30 分钟</option>
                  <option value={60}>60 分钟 (1 小时)</option>
                  <option value={120}>120 分钟 (2 小时)</option>
                  <option value={240}>240 分钟 (半天)</option>
                  <option value={480}>480 分钟 (1 个工作日)</option>
                </select>
              </div>

              <div>
                <label className="block font-medium text-[var(--text-secondary)]">
                  借用事由说明
                </label>
                <textarea
                  rows={3}
                  value={borrowReason}
                  onChange={(e) => setBorrowReason(e.target.value)}
                  placeholder="说明测试任务、迭代分支或紧急线上问题排查用途..."
                  aria-label="借用事由说明"
                  data-testid="borrow-reason-input"
                  className="mt-1 w-full rounded-xl border border-subtle bg-canvas p-2.5 text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                />
              </div>

              <div className="flex items-center justify-end gap-2 pt-1">
                <button
                  type="button"
                  onClick={closeBorrowModal}
                  className="h-8 rounded-lg border border-subtle bg-canvas px-3 text-xs font-medium text-[var(--text-secondary)]"
                >
                  取消
                </button>
                <button
                  type="submit"
                  disabled={submittingBorrow}
                  data-testid="submit-borrow-approval-btn"
                  className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-blue-600 px-3.5 text-xs font-semibold text-white hover:bg-blue-500 disabled:opacity-50"
                >
                  {submittingBorrow && (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  )}
                  <span>提交借用审批</span>
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </main>
  );
};
