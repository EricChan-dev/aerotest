import type {
  HarnessPreset,
  HarnessSession,
  HarnessSessionStatus,
  HarnessStep,
} from "@aerotest/protocol";
import {
  AlertCircle,
  BookmarkPlus,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Clock,
  Cpu,
  Loader2,
  Pause,
  Play,
  Plus,
  Send,
  Square,
  Terminal,
  Wrench,
  X,
} from "lucide-react";
import React, { useMemo, useState } from "react";
import { PresetStrip } from "./PresetStrip";

export interface HarnessTimelineProps {
  sessions: HarnessSession[];
  activeSession: HarnessSession | null;
  presets: HarnessPreset[];
  selectedPresetId: string | null;
  goalDraft: string;
  submitting: boolean;
  actionBusy: boolean;
  exportingCase: boolean;
  exportedCaseMessage: string | null;
  error: string | null;
  hasPrimaryDevice: boolean;
  onSelectSession: (sessionId: string) => void;
  onNewSession: () => void;
  onSelectPreset: (preset: HarnessPreset) => void;
  onGoalDraftChange: (value: string) => void;
  onStartSession: () => void;
  onSteer: (instruction: string) => void;
  onPause: () => void;
  onResume: () => void;
  onCancel: () => void;
  onExportCase: () => void;
  onDismissError: () => void;
}

const ACTIVE_STATUSES: ReadonlySet<HarnessSessionStatus> = new Set([
  "PENDING",
  "RUNNING",
  "PAUSED",
  "WAITING_HUMAN",
]);

function isSessionActive(status?: HarnessSessionStatus): boolean {
  return Boolean(status && ACTIVE_STATUSES.has(status));
}

function statusBadgeMeta(status: HarnessSessionStatus): {
  label: string;
  dotClass: string;
  pillClass: string;
} {
  switch (status) {
    case "RUNNING":
      return {
        label: "RUNNING",
        dotClass: "bg-[var(--status-online)] animate-pulse",
        pillClass:
          "border-[var(--border-strong)] bg-elevated text-[var(--text-primary)]",
      };
    case "WAITING_HUMAN":
      return {
        label: "WAITING_HUMAN",
        dotClass: "bg-[var(--status-warn)] animate-pulse",
        pillClass:
          "border-amber-500/40 bg-amber-500/10 text-amber-700 dark:text-amber-300",
      };
    case "PAUSED":
      return {
        label: "PAUSED",
        dotClass: "bg-[var(--status-warn)]",
        pillClass:
          "border-[var(--border-strong)] bg-elevated text-[var(--text-secondary)]",
      };
    case "COMPLETED":
      return {
        label: "COMPLETED",
        dotClass: "bg-[var(--status-online)]",
        pillClass:
          "border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300",
      };
    case "FAILED":
      return {
        label: "FAILED",
        dotClass: "bg-[var(--status-danger)]",
        pillClass:
          "border-rose-500/30 bg-rose-500/10 text-rose-700 dark:text-rose-300",
      };
    case "CANCELLED":
      return {
        label: "CANCELLED",
        dotClass: "bg-[var(--text-muted)]",
        pillClass:
          "border-subtle bg-elevated text-[var(--text-muted)]",
      };
    default:
      return {
        label: status || "PENDING",
        dotClass: "bg-[var(--text-muted)]",
        pillClass:
          "border-subtle bg-elevated text-[var(--text-secondary)]",
      };
  }
}

function stepStatusDot(status: string): string {
  const s = (status || "").toLowerCase();
  if (s === "ok" || s === "passed" || s === "completed" || s === "success") {
    return "bg-[var(--status-online)]";
  }
  if (s === "failed" || s === "error") {
    return "bg-[var(--status-danger)]";
  }
  if (s === "waiting_human" || s === "paused" || s === "warning") {
    return "bg-[var(--status-warn)]";
  }
  return "bg-[var(--brand-primary)]";
}

function toolSourceBadge(source?: string): {
  label: string;
  className: string;
} {
  const s = (source || "device").toLowerCase();
  if (s === "plugin") {
    return {
      label: "plugin",
      className:
        "border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300",
    };
  }
  if (s === "mcp" || s === "external_mcp") {
    return {
      label: "mcp",
      className:
        "border-blue-500/30 bg-blue-500/10 text-blue-700 dark:text-blue-300",
    };
  }
  return {
    label: "device",
    className: "border-subtle bg-elevated text-[var(--text-muted)]",
  };
}

function formatElapsed(startedAt: number, finishedAt?: number): string {
  if (!startedAt) {
    return "0s";
  }
  const end = finishedAt && finishedAt > startedAt ? finishedAt : Date.now();
  const sec = Math.max(0, Math.round((end - startedAt) / 1000));
  if (sec < 60) {
    return `${sec}s`;
  }
  const min = Math.floor(sec / 60);
  const rem = sec % 60;
  return `${min}m ${rem}s`;
}

function toScreenshotDataUrl(raw?: string): string | null {
  if (!raw || raw.trim().length === 0) {
    return null;
  }
  const trimmed = raw.trim();
  if (trimmed.startsWith("data:image/")) {
    return trimmed;
  }
  const mime = trimmed.startsWith("iVBOR") ? "image/png" : "image/jpeg";
  return `data:${mime};base64,${trimmed}`;
}

export const HarnessTimeline: React.FC<HarnessTimelineProps> = ({
  sessions,
  activeSession,
  presets,
  selectedPresetId,
  goalDraft,
  submitting,
  actionBusy,
  exportingCase,
  exportedCaseMessage,
  error,
  hasPrimaryDevice,
  onSelectSession,
  onNewSession,
  onSelectPreset,
  onGoalDraftChange,
  onStartSession,
  onSteer,
  onPause,
  onResume,
  onCancel,
  onExportCase,
  onDismissError,
}) => {
  const [expandedSteps, setExpandedSteps] = useState<Record<number, boolean>>(
    {}
  );
  const [steerDraft, setSteerDraft] = useState("");

  const sessionRunningOrPaused = isSessionActive(activeSession?.status);
  const steps = activeSession?.steps ?? [];
  const messages = activeSession?.messages ?? [];

  const plannerBadge = useMemo(() => {
    const mode = (activeSession?.plannerMode || "").toLowerCase();
    return mode.includes("llm") ? "LLM" : "Heuristic";
  }, [activeSession?.plannerMode]);

  const toggleStep = (index: number) => {
    setExpandedSteps((prev) => ({
      ...prev,
      [index]: !prev[index],
    }));
  };

  const handleComposerSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (sessionRunningOrPaused) {
      const text = steerDraft.trim();
      if (!text || actionBusy) {
        return;
      }
      onSteer(text);
      setSteerDraft("");
      return;
    }
    if (!goalDraft.trim() || submitting || !hasPrimaryDevice) {
      return;
    }
    onStartSession();
  };

  return (
    <div className="flex h-full min-h-0 flex-col bg-surface">
      {/* Session Switcher Header */}
      <div className="flex items-center justify-between gap-2 border-b border-subtle px-3 py-2">
        <div className="flex min-w-0 flex-1 items-center gap-1.5">
          <select
            aria-label="切换 Harness 会话"
            data-testid="harness-session-select"
            value={activeSession?.id ?? ""}
            onChange={(e) => {
              if (e.target.value) {
                onSelectSession(e.target.value);
              }
            }}
            className="min-w-0 flex-1 truncate rounded border border-subtle bg-canvas px-2 py-1 text-xs font-medium text-[var(--text-primary)] focus:border-strong focus:outline-none"
          >
            <option value="">
              {sessions.length > 0
                ? "选择历史会话或新建任务..."
                : "暂无历史会话"}
            </option>
            {sessions.map((s) => (
              <option key={s.id} value={s.id}>
                [{s.status}] {s.goal.slice(0, 36)} ({s.currentStep}/{s.maxSteps})
              </option>
            ))}
          </select>
        </div>

        <button
          type="button"
          data-testid="harness-new-session-btn"
          onClick={onNewSession}
          className="inline-flex shrink-0 items-center gap-1 rounded border border-subtle bg-canvas px-2 py-1 text-[11px] font-medium text-[var(--text-secondary)] transition-colors hover:border-strong hover:text-[var(--text-primary)]"
        >
          <Plus className="h-3 w-3" />
          <span>新建会话</span>
        </button>
      </div>

      {/* Active Session Telemetry & Live Controls */}
      {activeSession && (
        <div className="border-b border-subtle bg-canvas/60 px-3 py-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-1.5">
              {(() => {
                const meta = statusBadgeMeta(activeSession.status);
                return (
                  <span
                    data-testid="harness-status-pill"
                    className={`inline-flex items-center gap-1.5 rounded border px-1.5 py-0.5 font-mono text-[10px] font-semibold ${meta.pillClass}`}
                  >
                    <span
                      className={`h-1.5 w-1.5 rounded-full ${meta.dotClass}`}
                    />
                    {meta.label}
                  </span>
                );
              })()}
              <span
                data-testid="harness-step-counter"
                className="font-mono text-[11px] text-[var(--text-secondary)]"
              >
                Step {activeSession.currentStep} / {activeSession.maxSteps}
              </span>
              <span className="inline-flex items-center gap-1 rounded border border-subtle bg-surface px-1.5 py-0.5 font-mono text-[10px] text-[var(--text-muted)]">
                <Cpu className="h-2.5 w-2.5" />
                {plannerBadge}
              </span>
              <span className="inline-flex items-center gap-1 font-mono text-[10px] text-[var(--text-muted)]">
                <Clock className="h-2.5 w-2.5" />
                {formatElapsed(activeSession.startedAt, activeSession.finishedAt)}
              </span>
            </div>

            <div className="flex items-center gap-1.5">
              {activeSession.status === "RUNNING" && (
                <button
                  type="button"
                  disabled={actionBusy}
                  data-testid="harness-pause-btn"
                  onClick={onPause}
                  className="inline-flex items-center gap-1 rounded border border-subtle bg-surface px-2 py-0.5 text-[11px] font-medium text-[var(--text-secondary)] transition-colors hover:border-strong hover:text-[var(--text-primary)] disabled:opacity-50"
                >
                  <Pause className="h-3 w-3" />
                  <span>暂停</span>
                </button>
              )}

              {(activeSession.status === "PAUSED" ||
                activeSession.status === "WAITING_HUMAN") && (
                <button
                  type="button"
                  disabled={actionBusy}
                  data-testid="harness-resume-btn"
                  onClick={onResume}
                  className="studio-ink-btn inline-flex items-center gap-1 rounded px-2 py-0.5 text-[11px] font-medium transition-opacity disabled:opacity-50"
                >
                  <Play className="h-3 w-3" />
                  <span>继续执行</span>
                </button>
              )}

              {sessionRunningOrPaused && (
                <button
                  type="button"
                  disabled={actionBusy}
                  data-testid="harness-cancel-btn"
                  onClick={onCancel}
                  className="inline-flex items-center gap-1 rounded border border-subtle bg-surface px-2 py-0.5 text-[11px] font-medium text-[var(--status-danger)] transition-colors hover:border-rose-500/40 hover:bg-rose-500/10 disabled:opacity-50"
                >
                  <Square className="h-2.5 w-2.5" />
                  <span>终止</span>
                </button>
              )}

              {steps.length > 0 && (
                <button
                  type="button"
                  disabled={exportingCase}
                  data-testid="harness-export-case-btn"
                  onClick={onExportCase}
                  className="inline-flex items-center gap-1 rounded border border-subtle bg-surface px-2 py-0.5 text-[11px] font-medium text-[var(--text-primary)] transition-colors hover:border-strong hover:bg-elevated disabled:opacity-50"
                >
                  {exportingCase ? (
                    <Loader2 className="h-3 w-3 animate-spin" />
                  ) : (
                    <BookmarkPlus className="h-3 w-3" />
                  )}
                  <span>固化为回归用例</span>
                </button>
              )}
            </div>
          </div>

          <p className="mt-1.5 line-clamp-2 text-xs text-[var(--text-primary)]">
            {activeSession.goal}
          </p>

          {exportedCaseMessage && (
            <div
              data-testid="harness-exported-feedback"
              className="mt-1.5 flex items-center gap-1.5 rounded border border-emerald-500/30 bg-emerald-500/10 px-2 py-1 text-[11px] text-emerald-700 dark:text-emerald-300"
            >
              <CheckCircle2 className="h-3.5 w-3.5 shrink-0" />
              <span>{exportedCaseMessage}</span>
            </div>
          )}
        </div>
      )}

      {/* Inline Error Banner */}
      {error && (
        <div className="flex items-center justify-between gap-2 border-b border-rose-500/30 bg-rose-500/10 px-3 py-1.5 text-[11px] text-rose-700 dark:text-rose-300">
          <div className="flex min-w-0 items-center gap-1.5">
            <AlertCircle className="h-3.5 w-3.5 shrink-0" />
            <span className="truncate">{error}</span>
          </div>
          <button
            type="button"
            onClick={onDismissError}
            aria-label="关闭错误提示"
            className="shrink-0 rounded p-0.5 hover:bg-rose-500/20"
          >
            <X className="h-3 w-3" />
          </button>
        </div>
      )}

      {/* Main Scrollable Timeline Area */}
      <div className="min-h-0 flex-1 overflow-y-auto px-3 py-3">
        {!activeSession ? (
          <div className="space-y-3">
            <div className="space-y-1">
              <h2 className="text-xs font-semibold text-[var(--text-primary)]">
                AI Agent 探索与回归工作台
              </h2>
              <p className="text-[11px] leading-relaxed text-[var(--text-muted)]">
                选择下方测试预设，或直接输入自然语言目标。Agent 将在目标真机上自主感知、操作与验证，并支持实时纠偏（Steer）与一键固化为确定性回归用例。
              </p>
            </div>

            <PresetStrip
              presets={presets}
              selectedPresetId={selectedPresetId}
              disabled={submitting}
              onSelectPreset={onSelectPreset}
            />
          </div>
        ) : (
          <div className="space-y-2.5">
            {/* Conversation & Steer Messages */}
            {messages.length > 0 && (
              <div className="space-y-1.5">
                {messages.map((msg, idx) => {
                  const isSteer =
                    msg.role === "steer" || msg.role === "user";
                  return (
                    <div
                      key={`${msg.timestamp}-${idx}`}
                      className={`rounded-md border px-2.5 py-1.5 text-[11px] ${
                        isSteer
                          ? "border-strong bg-elevated text-[var(--text-primary)]"
                          : "border-subtle bg-canvas text-[var(--text-secondary)]"
                      }`}
                    >
                      <span className="mr-1.5 font-mono text-[10px] uppercase text-[var(--text-muted)]">
                        {msg.role}
                      </span>
                      <span>{msg.content}</span>
                    </div>
                  );
                })}
              </div>
            )}

            {/* Structured Step Timeline */}
            {steps.length === 0 ? (
              <div className="flex items-center gap-2 rounded-md border border-subtle bg-canvas px-3 py-3 text-xs text-[var(--text-muted)]">
                {activeSession.status === "RUNNING" ||
                activeSession.status === "PENDING" ? (
                  <>
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    <span>Agent 正在感知设备屏幕并规划下一步...</span>
                  </>
                ) : (
                  <span>该会话尚无执行步骤记录。</span>
                )}
              </div>
            ) : (
              <div
                data-testid="harness-steps-list"
                className="divide-y divide-[var(--border-subtle)] rounded-md border border-subtle bg-canvas"
              >
                {steps.map((step: HarnessStep) => {
                  const expanded = Boolean(expandedSteps[step.index]);
                  const src = toolSourceBadge(step.toolSource);
                  const screenshotSrc = toScreenshotDataUrl(
                    step.screenshotBase64
                  );
                  return (
                    <div
                      key={step.index}
                      data-testid={`harness-step-${step.index}`}
                      className="text-xs"
                    >
                      <button
                        type="button"
                        onClick={() => toggleStep(step.index)}
                        className="flex w-full items-start gap-2 px-2.5 py-2 text-left transition-colors hover:bg-elevated/60"
                      >
                        <span className="mt-0.5 text-[var(--text-muted)]">
                          {expanded ? (
                            <ChevronDown className="h-3 w-3" />
                          ) : (
                            <ChevronRight className="h-3 w-3" />
                          )}
                        </span>
                        <span className="mt-0.5 shrink-0 font-mono text-[10px] text-[var(--text-muted)]">
                          #{step.index}
                        </span>
                        <div className="min-w-0 flex-1">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <span className="rounded border border-subtle bg-surface px-1 py-[1px] font-mono text-[10px] uppercase text-[var(--text-secondary)]">
                              {step.phase || "act"}
                            </span>
                            {step.toolName && (
                              <span className="inline-flex items-center gap-1 font-mono text-[11px] font-medium text-[var(--text-primary)]">
                                <Wrench className="h-2.5 w-2.5 text-[var(--text-muted)]" />
                                {step.toolName}
                              </span>
                            )}
                            {step.toolName && (
                              <span
                                className={`rounded border px-1 py-[1px] font-mono text-[9px] uppercase ${src.className}`}
                              >
                                {src.label}
                              </span>
                            )}
                          </div>
                          {step.thought && (
                            <p className="mt-1 line-clamp-2 text-[11px] text-[var(--text-secondary)]">
                              {step.thought}
                            </p>
                          )}
                        </div>
                        <div className="flex shrink-0 items-center gap-1.5 pt-0.5">
                          <span
                            className={`h-1.5 w-1.5 rounded-full ${stepStatusDot(
                              step.status
                            )}`}
                          />
                          <span className="font-mono text-[10px] text-[var(--text-muted)]">
                            {step.durationMs}ms
                          </span>
                        </div>
                      </button>

                      {expanded && (
                        <div className="space-y-2 border-t border-subtle bg-surface px-3 py-2.5 text-[11px]">
                          {step.toolInput &&
                            Object.keys(step.toolInput).length > 0 && (
                              <div>
                                <div className="mb-1 flex items-center gap-1 font-mono text-[10px] text-[var(--text-muted)]">
                                  <Terminal className="h-2.5 w-2.5" />
                                  <span>toolInput</span>
                                </div>
                                <pre className="max-h-32 overflow-auto rounded border border-subtle bg-canvas p-2 font-mono text-[10px] text-[var(--text-primary)]">
                                  {JSON.stringify(step.toolInput, null, 2)}
                                </pre>
                              </div>
                            )}
                          {step.toolOutput && (
                            <div>
                              <div className="mb-1 font-mono text-[10px] text-[var(--text-muted)]">
                                toolOutput
                              </div>
                              <pre className="max-h-36 overflow-auto whitespace-pre-wrap rounded border border-subtle bg-canvas p-2 font-mono text-[10px] text-[var(--text-secondary)]">
                                {step.toolOutput}
                              </pre>
                            </div>
                          )}
                          {step.error && (
                            <div className="rounded border border-rose-500/30 bg-rose-500/10 p-2 font-mono text-[10px] text-rose-700 dark:text-rose-300">
                              {step.error}
                            </div>
                          )}
                          {screenshotSrc && (
                            <div>
                              <div className="mb-1 font-mono text-[10px] text-[var(--text-muted)]">
                                执行后截屏
                              </div>
                              <img
                                src={screenshotSrc}
                                alt={`Step #${step.index} screenshot`}
                                className="max-h-48 rounded border border-subtle object-contain"
                              />
                            </div>
                          )}
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            )}

            {activeSession.summary && (
              <div className="rounded-md border border-subtle bg-elevated/60 px-2.5 py-2 text-[11px] text-[var(--text-primary)]">
                <div className="mb-0.5 font-mono text-[10px] uppercase text-[var(--text-muted)]">
                  总结
                </div>
                <p className="whitespace-pre-wrap">{activeSession.summary}</p>
              </div>
            )}
          </div>
        )}
      </div>

      {/* Bottom Composer (Goal Starter or Live Steer) */}
      <form
        onSubmit={handleComposerSubmit}
        className="border-t border-subtle bg-canvas p-2.5"
      >
        {!sessionRunningOrPaused && activeSession && presets.length > 0 && (
          <div className="mb-2">
            <PresetStrip
              presets={presets}
              selectedPresetId={selectedPresetId}
              disabled={submitting}
              compact
              onSelectPreset={onSelectPreset}
            />
          </div>
        )}

        <div className="flex items-end gap-2">
          <textarea
            rows={2}
            data-testid={
              sessionRunningOrPaused
                ? "harness-steer-input"
                : "harness-goal-input"
            }
            value={sessionRunningOrPaused ? steerDraft : goalDraft}
            onChange={(e) =>
              sessionRunningOrPaused
                ? setSteerDraft(e.target.value)
                : onGoalDraftChange(e.target.value)
            }
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.shiftKey) {
                e.preventDefault();
                handleComposerSubmit(e);
              }
            }}
            placeholder={
              sessionRunningOrPaused
                ? "输入纠偏指令 (Steer)，实时引导 Agent 调整下一步..."
                : "输入自然语言测试目标，例如：打开设置检查网络并验证核心页面..."
            }
            className="min-h-[54px] flex-1 resize-none rounded-md border border-subtle bg-surface px-2.5 py-1.5 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:border-strong focus:outline-none"
          />
          <button
            type="submit"
            data-testid={
              sessionRunningOrPaused
                ? "harness-steer-submit"
                : "harness-start-submit"
            }
            disabled={
              sessionRunningOrPaused
                ? actionBusy || steerDraft.trim().length === 0
                : submitting ||
                  goalDraft.trim().length === 0 ||
                  !hasPrimaryDevice
            }
            className="studio-ink-btn inline-flex h-[34px] shrink-0 items-center gap-1.5 rounded-md px-3 text-xs font-medium transition-opacity disabled:cursor-not-allowed disabled:opacity-40"
          >
            {submitting || actionBusy ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <Send className="h-3.5 w-3.5" />
            )}
            <span>{sessionRunningOrPaused ? "纠偏" : "启动"}</span>
          </button>
        </div>
      </form>
    </div>
  );
};
