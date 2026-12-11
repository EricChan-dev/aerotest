import type {
  DeviceSnapshot,
  HarnessEvent,
  HarnessPreset,
  HarnessSession,
  HarnessSessionStatus,
} from "@aerotest/protocol";
import { Layers, Smartphone } from "lucide-react";
import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { formatDeviceDisplayName } from "../../components/DeviceCard";
import {
  cancelHarnessSession,
  exportHarnessSessionToCase,
  listHarnessPresets,
  listHarnessSessions,
  pauseHarnessSession,
  resumeHarnessSession,
  startHarnessSession,
  steerHarnessSession,
  subscribeHarnessEvents,
} from "../../lib/api";
import { useWorkspaceStore } from "../../stores/workspaceStore";
import { HarnessTimeline } from "./HarnessTimeline";
import { LiveDeviceStage } from "./LiveDeviceStage";

export interface WorkbenchPageProps {
  devices: DeviceSnapshot[];
  focusedSerial?: string | null;
  pendingPreset?: HarnessPreset | null;
  onConsumePendingPreset?: () => void;
  onPresetsLoaded?: (presets: HarnessPreset[]) => void;
  onActiveSessionChange?: (session: HarnessSession | null) => void;
  onOpenFullRemote: (device: DeviceSnapshot) => void;
  onNavigateToHub: () => void;
}

const SPLIT_STORAGE_KEY = "aerotest_workbench_split_px";
const MIN_SPLIT_PX = 340;
const MAX_SPLIT_PX = 680;
const DEFAULT_SPLIT_PX = 430;

const NON_TERMINAL_STATUSES: ReadonlySet<HarnessSessionStatus> = new Set([
  "PENDING",
  "RUNNING",
  "PAUSED",
  "WAITING_HUMAN",
]);

function readInitialSplitWidth(): number {
  if (typeof window === "undefined") {
    return DEFAULT_SPLIT_PX;
  }
  try {
    const raw = window.localStorage?.getItem(SPLIT_STORAGE_KEY);
    if (raw) {
      const parsed = Number.parseInt(raw, 10);
      if (Number.isFinite(parsed)) {
        return Math.min(MAX_SPLIT_PX, Math.max(MIN_SPLIT_PX, parsed));
      }
    }
  } catch {
    // Ignore storage restrictions
  }
  return DEFAULT_SPLIT_PX;
}

function mergeHarnessEvent(
  prev: HarnessSession | null,
  ev: HarnessEvent
): HarnessSession | null {
  if (ev.session) {
    if (ev.step) {
      const existingSteps = ev.session.steps ?? prev?.steps ?? [];
      const idx = existingSteps.findIndex((s) => s.index === ev.step!.index);
      const nextSteps =
        idx >= 0
          ? existingSteps.map((s, i) => (i === idx ? ev.step! : s))
          : [...existingSteps, ev.step];
      return {
        ...ev.session,
        steps: nextSteps,
      };
    }
    return ev.session;
  }
  if (!prev) {
    return prev;
  }
  if (ev.step) {
    const existingSteps = prev.steps ?? [];
    const idx = existingSteps.findIndex((s) => s.index === ev.step!.index);
    const nextSteps =
      idx >= 0
        ? existingSteps.map((s, i) => (i === idx ? ev.step! : s))
        : [...existingSteps, ev.step];
    return {
      ...prev,
      currentStep: Math.max(prev.currentStep, ev.step.index),
      steps: nextSteps,
      updatedAt: ev.timestamp || Date.now(),
    };
  }
  return prev;
}

export const WorkbenchPage: React.FC<WorkbenchPageProps> = ({
  devices,
  focusedSerial,
  pendingPreset,
  onConsumePendingPreset,
  onPresetsLoaded,
  onActiveSessionChange,
  onOpenFullRemote,
  onNavigateToHub,
}) => {
  const workspaceId = useWorkspaceStore((s) => s.workspaceId);

  const [splitWidth, setSplitWidth] = useState<number>(readInitialSplitWidth);
  const splitWidthRef = useRef<number>(splitWidth);
  splitWidthRef.current = splitWidth;
  const draggingRef = useRef(false);

  const [presets, setPresets] = useState<HarnessPreset[]>([]);
  const [sessions, setSessions] = useState<HarnessSession[]>([]);
  const [activeSession, setActiveSession] = useState<HarnessSession | null>(
    null
  );
  const activeSessionRef = useRef<HarnessSession | null>(activeSession);
  activeSessionRef.current = activeSession;
  const [selectedPresetId, setSelectedPresetId] = useState<string | null>(null);
  const [goalDraft, setGoalDraft] = useState("");
  const [maxSteps, setMaxSteps] = useState<number>(15);

  const [primarySerial, setPrimarySerial] = useState<string>("");
  const [secondarySerials, setSecondarySerials] = useState<string[]>([]);
  const [stageMode, setStageMode] = useState<"single" | "wall">("single");

  const [submitting, setSubmitting] = useState(false);
  const [actionBusy, setActionBusy] = useState(false);
  const [exportingCase, setExportingCase] = useState(false);
  const [exportedCaseMessage, setExportedCaseMessage] = useState<string | null>(
    null
  );
  const [error, setError] = useState<string | null>(null);

  const onlineDevices = useMemo(
    () => devices.filter((d) => d.state !== "OFFLINE"),
    [devices]
  );

  // Keep primarySerial valid and synchronized with focusedSerial from CommandPalette
  useEffect(() => {
    if (
      focusedSerial &&
      onlineDevices.some((d) => d.serial === focusedSerial)
    ) {
      setPrimarySerial(focusedSerial);
      setSecondarySerials((prev) => prev.filter((s) => s !== focusedSerial));
      return;
    }
    if (
      (!primarySerial ||
        !onlineDevices.some((d) => d.serial === primarySerial)) &&
      onlineDevices.length > 0
    ) {
      setPrimarySerial(onlineDevices[0]!.serial);
    }
  }, [focusedSerial, onlineDevices, primarySerial]);

  const primaryDevice = useMemo(
    () =>
      onlineDevices.find((d) => d.serial === primarySerial) ??
      onlineDevices[0] ??
      null,
    [onlineDevices, primarySerial]
  );

  // Load presets & recent sessions on mount / workspace change
  useEffect(() => {
    let cancelled = false;
    setError(null);
    setExportedCaseMessage(null);

    void Promise.allSettled([
      listHarnessPresets(),
      listHarnessSessions(20),
    ]).then(([presetsRes, sessionsRes]) => {
      if (cancelled) {
        return;
      }
      if (presetsRes.status === "fulfilled") {
        setPresets(presetsRes.value);
        onPresetsLoaded?.(presetsRes.value);
      }
      if (sessionsRes.status === "fulfilled") {
        const list = sessionsRes.value;
        setSessions(list);
        const running = list.find((s) => NON_TERMINAL_STATUSES.has(s.status));
        setActiveSession((curr) => {
          if (curr && list.some((s) => s.id === curr.id)) {
            return list.find((s) => s.id === curr.id) ?? curr;
          }
          return running ?? null;
        });
      }
    });

    return () => {
      cancelled = true;
    };
  }, [workspaceId, onPresetsLoaded]);

  // Notify parent (StudioShell StatusBar) when activeSession changes
  useEffect(() => {
    onActiveSessionChange?.(activeSession);
  }, [activeSession, onActiveSessionChange]);

  // Subscribe to SSE live events for active non-terminal session
  const activeSessionId = activeSession?.id ?? null;
  const activeSessionStatus = activeSession?.status;
  const shouldSubscribe = Boolean(
    activeSessionId &&
      activeSessionStatus &&
      NON_TERMINAL_STATUSES.has(activeSessionStatus)
  );

  useEffect(() => {
    if (!activeSessionId || !shouldSubscribe) {
      return;
    }
    const unsubscribe = subscribeHarnessEvents(activeSessionId, {
      onEvent: (ev) => {
        const next = mergeHarnessEvent(activeSessionRef.current, ev);
        if (!next) {
          return;
        }
        activeSessionRef.current = next;
        setActiveSession(next);
        setSessions((list) => {
          const exists = list.some((item) => item.id === next.id);
          return exists
            ? list.map((item) => (item.id === next.id ? next : item))
            : [next, ...list];
        });
      },
      onError: () => {
        // Transient SSE disconnect; user can still inspect or refresh
      },
    });
    return () => {
      unsubscribe();
    };
  }, [activeSessionId, shouldSubscribe]);

  // Consume preset triggered from StudioShell ⌘K Command Palette
  useEffect(() => {
    if (!pendingPreset) {
      return;
    }
    setSelectedPresetId(pendingPreset.id);
    setGoalDraft(pendingPreset.prompt);
    if (pendingPreset.suggestedMaxSteps > 0) {
      setMaxSteps(pendingPreset.suggestedMaxSteps);
    }
    setActiveSession(null);
    setExportedCaseMessage(null);
    onConsumePendingPreset?.();
  }, [pendingPreset, onConsumePendingPreset]);

  // Split pane drag handlers (registered once using splitWidthRef)
  useEffect(() => {
    const handleMouseMove = (e: MouseEvent) => {
      if (!draggingRef.current) {
        return;
      }
      // Subtract 44px ActivityRail width
      const next = Math.min(
        MAX_SPLIT_PX,
        Math.max(MIN_SPLIT_PX, e.clientX - 44)
      );
      splitWidthRef.current = next;
      setSplitWidth(next);
    };
    const handleMouseUp = () => {
      if (!draggingRef.current) {
        return;
      }
      draggingRef.current = false;
      try {
        window.localStorage?.setItem(
          SPLIT_STORAGE_KEY,
          String(splitWidthRef.current)
        );
      } catch {
        // Ignore storage restrictions
      }
    };

    window.addEventListener("mousemove", handleMouseMove);
    window.addEventListener("mouseup", handleMouseUp);
    return () => {
      window.removeEventListener("mousemove", handleMouseMove);
      window.removeEventListener("mouseup", handleMouseUp);
    };
  }, []);

  const upsertSession = useCallback((session: HarnessSession) => {
    setActiveSession(session);
    setSessions((prev) => {
      const exists = prev.some((item) => item.id === session.id);
      return exists
        ? prev.map((item) => (item.id === session.id ? session : item))
        : [session, ...prev];
    });
  }, []);

  const handleSelectPreset = useCallback((preset: HarnessPreset) => {
    setSelectedPresetId(preset.id);
    setGoalDraft(preset.prompt);
    if (preset.suggestedMaxSteps > 0) {
      setMaxSteps(preset.suggestedMaxSteps);
    }
  }, []);

  const handleStartSession = useCallback(async () => {
    if (!primaryDevice) {
      setError("请先连接至少一台在线真机");
      return;
    }
    const goal = goalDraft.trim();
    if (!goal) {
      return;
    }
    setSubmitting(true);
    setError(null);
    setExportedCaseMessage(null);
    try {
      const created = await startHarnessSession({
        primarySerial: primaryDevice.serial,
        secondarySerials:
          secondarySerials.length > 0 ? secondarySerials : undefined,
        presetId: selectedPresetId ?? undefined,
        goal,
        maxSteps: Math.max(1, Math.min(100, maxSteps || 15)),
      });
      upsertSession(created);
      setGoalDraft("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "启动 AI Harness 会话失败");
    } finally {
      setSubmitting(false);
    }
  }, [
    primaryDevice,
    goalDraft,
    secondarySerials,
    selectedPresetId,
    maxSteps,
    upsertSession,
  ]);

  const handleSteer = useCallback(
    async (instruction: string) => {
      if (!activeSession) {
        return;
      }
      setActionBusy(true);
      setError(null);
      try {
        const updated = await steerHarnessSession(
          activeSession.id,
          instruction,
          true
        );
        upsertSession(updated);
      } catch (err) {
        setError(err instanceof Error ? err.message : "发送纠偏指令失败");
      } finally {
        setActionBusy(false);
      }
    },
    [activeSession, upsertSession]
  );

  const handlePause = useCallback(async () => {
    if (!activeSession) return;
    setActionBusy(true);
    setError(null);
    try {
      const updated = await pauseHarnessSession(activeSession.id);
      upsertSession(updated);
    } catch (err) {
      setError(err instanceof Error ? err.message : "暂停会话失败");
    } finally {
      setActionBusy(false);
    }
  }, [activeSession, upsertSession]);

  const handleResume = useCallback(async () => {
    if (!activeSession) return;
    setActionBusy(true);
    setError(null);
    try {
      const updated = await resumeHarnessSession(activeSession.id);
      upsertSession(updated);
    } catch (err) {
      setError(err instanceof Error ? err.message : "继续执行会话失败");
    } finally {
      setActionBusy(false);
    }
  }, [activeSession, upsertSession]);

  const handleCancel = useCallback(async () => {
    if (!activeSession) return;
    setActionBusy(true);
    setError(null);
    try {
      const updated = await cancelHarnessSession(activeSession.id);
      upsertSession(updated);
    } catch (err) {
      setError(err instanceof Error ? err.message : "终止会话失败");
    } finally {
      setActionBusy(false);
    }
  }, [activeSession, upsertSession]);

  const handleExportCase = useCallback(async () => {
    if (!activeSession) return;
    setExportingCase(true);
    setError(null);
    try {
      const { testCase, session } = await exportHarnessSessionToCase(
        activeSession.id
      );
      upsertSession(session);
      setExportedCaseMessage(`已固化用例: ${testCase.name}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "固化回归用例失败");
    } finally {
      setExportingCase(false);
    }
  }, [activeSession, upsertSession]);

  const handleToggleSecondary = useCallback(
    (serial: string) => {
      if (serial === primaryDevice?.serial) {
        return;
      }
      setSecondarySerials((prev) =>
        prev.includes(serial)
          ? prev.filter((s) => s !== serial)
          : [...prev, serial]
      );
    },
    [primaryDevice?.serial]
  );

  const handleSelectPrimary = useCallback((serial: string) => {
    setPrimarySerial(serial);
    setSecondarySerials((prev) => prev.filter((s) => s !== serial));
  }, []);

  const handleQuickSteerKey = useCallback(
    (keyName: "HOME" | "BACK") => {
      if (activeSession && NON_TERMINAL_STATUSES.has(activeSession.status)) {
        void handleSteer(
          keyName === "HOME"
            ? "请按 Home 键回到桌面"
            : "请按返回键回到上一页"
        );
      } else if (primaryDevice) {
        onOpenFullRemote(primaryDevice);
      }
    },
    [activeSession, handleSteer, primaryDevice, onOpenFullRemote]
  );

  return (
    <div
      data-testid="workbench-page"
      className="flex h-full w-full overflow-hidden bg-canvas"
    >
      {/* Left Pane: Device Target Bar + Harness Timeline */}
      <div
        style={{ width: `${splitWidth}px` }}
        className="flex h-full shrink-0 flex-col overflow-hidden bg-surface"
      >
        {/* Compact Device Target Bar */}
        <div className="flex items-center gap-2 border-b border-subtle bg-canvas px-3 py-2 text-xs">
          <Smartphone className="h-3.5 w-3.5 shrink-0 text-[var(--text-muted)]" />
          <select
            aria-label="选择主控目标设备"
            data-testid="workbench-primary-device-select"
            value={primaryDevice?.serial ?? ""}
            onChange={(e) => handleSelectPrimary(e.target.value)}
            disabled={onlineDevices.length === 0}
            className="min-w-0 flex-1 truncate rounded border border-subtle bg-surface px-2 py-1 text-xs font-medium text-[var(--text-primary)] focus:border-strong focus:outline-none disabled:opacity-50"
          >
            {onlineDevices.length === 0 ? (
              <option value="">暂无在线真机</option>
            ) : (
              onlineDevices.map((d) => (
                <option key={d.serial} value={d.serial}>
                  {d.alias || formatDeviceDisplayName(d)} ({d.serial})
                </option>
              ))
            )}
          </select>

          {secondarySerials.length > 0 && (
            <button
              type="button"
              onClick={() => setStageMode("wall")}
              title="查看 2×2 多机实时墙"
              className="inline-flex shrink-0 items-center gap-1 rounded border border-subtle bg-elevated px-1.5 py-0.5 font-mono text-[10px] font-medium text-[var(--text-secondary)]"
            >
              <Layers className="h-2.5 w-2.5" />
              <span>+{secondarySerials.length} 副机</span>
            </button>
          )}

          <label className="flex shrink-0 items-center gap-1 text-[11px] text-[var(--text-muted)]">
            <span>步数</span>
            <input
              type="number"
              min={1}
              max={100}
              aria-label="最大执行步数"
              data-testid="workbench-max-steps-input"
              value={maxSteps}
              onChange={(e) => {
                const v = Number.parseInt(e.target.value, 10);
                if (Number.isFinite(v)) {
                  setMaxSteps(Math.max(1, Math.min(100, v)));
                }
              }}
              className="w-12 rounded border border-subtle bg-surface px-1.5 py-0.5 text-center font-mono text-[11px] text-[var(--text-primary)] focus:border-strong focus:outline-none"
            />
          </label>
        </div>

        {/* Harness Timeline */}
        <div className="min-h-0 flex-1 overflow-hidden">
          <HarnessTimeline
            sessions={sessions}
            activeSession={activeSession}
            presets={presets}
            selectedPresetId={selectedPresetId}
            goalDraft={goalDraft}
            submitting={submitting}
            actionBusy={actionBusy}
            exportingCase={exportingCase}
            exportedCaseMessage={exportedCaseMessage}
            error={error}
            hasPrimaryDevice={Boolean(primaryDevice)}
            onSelectSession={(id) => {
              const found = sessions.find((s) => s.id === id) ?? null;
              setActiveSession(found);
              setExportedCaseMessage(null);
              setError(null);
            }}
            onNewSession={() => {
              setActiveSession(null);
              setExportedCaseMessage(null);
              setError(null);
            }}
            onSelectPreset={handleSelectPreset}
            onGoalDraftChange={setGoalDraft}
            onStartSession={() => void handleStartSession()}
            onSteer={(text) => void handleSteer(text)}
            onPause={() => void handlePause()}
            onResume={() => void handleResume()}
            onCancel={() => void handleCancel()}
            onExportCase={() => void handleExportCase()}
            onDismissError={() => setError(null)}
          />
        </div>
      </div>

      {/* 1px Frameless Resize Handle */}
      <div
        role="separator"
        aria-orientation="vertical"
        aria-label="调整工作台左右分栏宽度"
        onMouseDown={() => {
          draggingRef.current = true;
        }}
        className="w-px shrink-0 cursor-col-resize bg-[var(--border-subtle)] transition-colors hover:w-[2px] hover:bg-[var(--border-strong)]"
      />

      {/* Right Pane: Live Device Stage */}
      <LiveDeviceStage
        devices={devices}
        primaryDevice={primaryDevice}
        secondarySerials={secondarySerials}
        activeSession={activeSession}
        stageMode={stageMode}
        resumingHuman={actionBusy}
        onStageModeChange={setStageMode}
        onSelectPrimarySerial={handleSelectPrimary}
        onToggleSecondarySerial={handleToggleSecondary}
        onOpenFullRemote={onOpenFullRemote}
        onNavigateToHub={onNavigateToHub}
        onResumeHumanTakeover={() => void handleResume()}
        onQuickSteerKey={handleQuickSteerKey}
      />
    </div>
  );
};
