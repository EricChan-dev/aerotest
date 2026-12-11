import {
  DEFAULT_PROJECT_ID,
  DEFAULT_PROJECT_NAME,
  type LocatorStrategy,
  type Project,
  type StepErrorPolicy,
  type StepType,
  type TestStep,
} from "@aerotest/protocol";
import {
  AlertCircle,
  ArrowDown,
  ArrowUp,
  CheckCircle2,
  CircleDot,
  Loader2,
  Pause,
  Play,
  Plus,
  Save,
  Square,
  Trash2,
} from "lucide-react";
import React, { useCallback, useEffect, useState } from "react";
import {
  clampNorm,
  LOCATOR_STRATEGY_OPTIONS,
  nextDraftStepId,
  normalizeStepOnTypeChange,
  normalizeStepsForSave,
  STEP_TYPE_OPTIONS,
} from "../features/automation/recorderEngine";
import { createProject, createTestCase, listProjects } from "../lib/api";

export type RecorderMode = "idle" | "recording" | "paused";

export interface RecorderDrawerProps {
  mode: RecorderMode;
  steps: TestStep[];
  platform: string;
  defaultCaseName?: string;
  onStart: () => void;
  onPause: () => void;
  onResume: () => void;
  onStop: () => void;
  onChangeSteps: (next: TestStep[]) => void;
}

export const RecorderDrawer: React.FC<RecorderDrawerProps> = ({
  mode,
  steps,
  platform,
  defaultCaseName = "",
  onStart,
  onPause,
  onResume,
  onStop,
  onChangeSteps,
}) => {
  const [projects, setProjects] = useState<Project[]>([]);
  const [projectId, setProjectId] = useState<string>(DEFAULT_PROJECT_ID);
  const [newProjectName, setNewProjectName] = useState("");
  const [creatingProject, setCreatingProject] = useState(false);

  const [caseName, setCaseName] = useState(defaultCaseName);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [savedNotice, setSavedNotice] = useState<string | null>(null);

  const loadProjectList = useCallback(async () => {
    try {
      const list = await listProjects();
      setProjects(list);
      if (list.length > 0) {
        const defaultResolved =
          list.find((p) => p.id === DEFAULT_PROJECT_ID || p.id === "default")
            ?.id ?? list[0]!.id;
        setProjectId((prev) =>
          list.some((p) => p.id === prev) ? prev : defaultResolved
        );
      }
    } catch {
      // Keep default project fallback
    }
  }, []);

  useEffect(() => {
    void loadProjectList();
  }, [loadProjectList]);

  const normalizeOrders = (list: TestStep[]): TestStep[] =>
    list.map((st, idx) => ({ ...st, order: idx + 1 }));

  const updateStep = (idx: number, patch: Partial<TestStep>) => {
    const next = steps.map((s, i) => (i === idx ? { ...s, ...patch } : s));
    onChangeSteps(next);
  };

  const deleteStep = (idx: number) => {
    onChangeSteps(normalizeOrders(steps.filter((_, i) => i !== idx)));
  };

  const moveStep = (idx: number, delta: -1 | 1) => {
    const targetIdx = idx + delta;
    if (targetIdx < 0 || targetIdx >= steps.length) {
      return;
    }
    const copy = [...steps];
    const [picked] = copy.splice(idx, 1);
    if (!picked) {
      return;
    }
    copy.splice(targetIdx, 0, picked);
    onChangeSteps(normalizeOrders(copy));
  };

  const handleAddManualStep = (type: StepType = "assertExists") => {
    const added: TestStep = {
      id: nextDraftStepId(),
      order: steps.length + 1,
      name:
        type === "waitMs"
          ? "等待 1000ms"
          : type === "assertExists"
            ? "断言控件存在"
            : "手动新增步骤",
      type,
      strategy: type === "waitMs" ? undefined : "id",
      selector: "",
      durationMs: type === "waitMs" ? 1000 : undefined,
      onError: "abort",
    };
    onChangeSteps([...steps, added]);
  };

  const handleCreateProject = async () => {
    const trimmed = newProjectName.trim();
    if (!trimmed || creatingProject) {
      return;
    }
    setCreatingProject(true);
    setError(null);
    try {
      const created = await createProject({ name: trimmed });
      setProjects((prev) => [...prev, created]);
      setProjectId(created.id);
      setNewProjectName("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "新建项目失败");
    } finally {
      setCreatingProject(false);
    }
  };

  const handleSaveAsTestCase = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmedName = caseName.trim();
    if (!trimmedName) {
      setError("请输入测试用例名称");
      return;
    }
    if (steps.length === 0) {
      setError("请至少录制或添加 1 个测试步骤");
      return;
    }
    setSaving(true);
    setError(null);
    setSavedNotice(null);
    try {
      const resolvedProjId =
        projectId ||
        projects.find((p) => p.id === DEFAULT_PROJECT_ID || p.id === "default")
          ?.id ||
        projects[0]?.id ||
        DEFAULT_PROJECT_ID;
      const saved = await createTestCase({
        projectId: resolvedProjId,
        name: trimmedName,
        description: `由远控工作台非阻塞语义录制生成 (${steps.length} 步)`,
        platform,
        steps: normalizeStepsForSave(steps),
      });
      if (mode !== "idle") {
        onStop();
      }
      setSavedNotice(`已保存用例「${saved.name}」(${saved.steps.length} 步)`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存测试用例失败");
    } finally {
      setSaving(false);
    }
  };

  const needsLocator = (t: StepType) =>
    t === "tap" ||
    t === "doubleTap" ||
    t === "longPress" ||
    t === "inputText" ||
    t === "clearText" ||
    t === "assertExists" ||
    t === "assertTextContains" ||
    t === "extractText" ||
    t === "ifExistsTap";

  const needsText = (t: StepType) =>
    t === "inputText" || t === "assertTextContains";

  const needsDuration = (t: StepType) =>
    t === "waitMs" || t === "longPress" || t === "swipe";

  const needsPackage = (t: StepType) =>
    t === "launchApp" || t === "stopApp";

  return (
    <div className="flex h-full min-h-0 flex-col gap-3">
      {/* 1. Recording Controls Card */}
      <div className="space-y-2.5 rounded-xl border border-subtle bg-canvas/50 p-3">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <span
              className={`h-2.5 w-2.5 rounded-full ${
                mode === "recording"
                  ? "animate-pulse bg-rose-500"
                  : mode === "paused"
                    ? "bg-amber-500"
                    : "bg-slate-400"
              }`}
            />
            <span className="text-xs font-semibold text-[var(--text-primary)]">
              {mode === "recording"
                ? "正在录制真机操作..."
                : mode === "paused"
                  ? "录制已暂停"
                  : "非阻塞语义录制器"}
            </span>
          </div>
          <span className="rounded bg-blue-500/10 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-blue-600 dark:text-blue-400">
            12px 防抖 · {steps.length} 步
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {mode === "idle" && (
            <button
              type="button"
              onClick={onStart}
              data-testid="recorder-start-btn"
              className="inline-flex h-8 flex-1 items-center justify-center gap-1.5 rounded-lg bg-rose-600 px-3 text-xs font-semibold text-white transition-colors hover:bg-rose-500"
            >
              <CircleDot className="h-3.5 w-3.5" />
              <span>开始录制</span>
            </button>
          )}

          {mode === "recording" && (
            <>
              <button
                type="button"
                onClick={onPause}
                data-testid="recorder-pause-btn"
                className="inline-flex h-8 flex-1 items-center justify-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 text-xs font-semibold text-amber-700 hover:bg-amber-500/20 dark:text-amber-300"
              >
                <Pause className="h-3.5 w-3.5" />
                <span>暂停</span>
              </button>
              <button
                type="button"
                onClick={onStop}
                data-testid="recorder-stop-btn"
                className="inline-flex h-8 flex-1 items-center justify-center gap-1.5 rounded-lg border border-subtle bg-surface px-3 text-xs font-semibold text-[var(--text-primary)] hover:border-rose-500/40"
              >
                <Square className="h-3.5 w-3.5 text-rose-500" />
                <span>停止</span>
              </button>
            </>
          )}

          {mode === "paused" && (
            <>
              <button
                type="button"
                onClick={onResume}
                data-testid="recorder-resume-btn"
                className="inline-flex h-8 flex-1 items-center justify-center gap-1.5 rounded-lg bg-blue-600 px-3 text-xs font-semibold text-white hover:bg-blue-500"
              >
                <Play className="h-3.5 w-3.5" />
                <span>继续录制</span>
              </button>
              <button
                type="button"
                onClick={onStop}
                data-testid="recorder-stop-btn"
                className="inline-flex h-8 flex-1 items-center justify-center gap-1.5 rounded-lg border border-subtle bg-surface px-3 text-xs font-semibold text-[var(--text-primary)]"
              >
                <Square className="h-3.5 w-3.5 text-rose-500" />
                <span>停止</span>
              </button>
            </>
          )}

          <button
            type="button"
            onClick={() => handleAddManualStep("assertExists")}
            title="插入断言或等待步骤"
            className="inline-flex h-8 items-center gap-1 rounded-lg border border-subtle bg-surface px-2.5 text-xs font-medium text-[var(--text-secondary)] hover:border-blue-500/40 hover:text-[var(--text-primary)]"
          >
            <Plus className="h-3.5 w-3.5" />
            <span>加步骤</span>
          </button>

          {steps.length > 0 && (
            <button
              type="button"
              onClick={() => onChangeSteps([])}
              title="清空草稿步骤"
              className="inline-flex h-8 items-center justify-center rounded-lg border border-subtle bg-surface px-2 text-[var(--text-muted)] hover:border-rose-500/40 hover:text-rose-500"
            >
              <Trash2 className="h-3.5 w-3.5" />
            </button>
          )}
        </div>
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

      {savedNotice && (
        <div className="flex items-center gap-1.5 rounded-lg border border-emerald-500/35 bg-emerald-500/10 px-2.5 py-1.5 text-[11px] font-medium text-emerald-700 dark:text-emerald-300">
          <CheckCircle2 className="h-3.5 w-3.5 shrink-0" />
          <span>{savedNotice}</span>
        </div>
      )}

      {/* 2. Draft Steps Editor */}
      <div
        data-testid="recorder-step-list"
        className="min-h-[160px] flex-1 space-y-2 overflow-y-auto pr-0.5"
      >
        {steps.length === 0 ? (
          <div className="flex h-full flex-col items-center justify-center gap-2 rounded-xl border border-dashed border-subtle bg-canvas/35 px-4 py-8 text-center">
            <CircleDot className="h-6 w-6 text-[var(--text-muted)] opacity-60" />
            <div className="text-xs font-medium text-[var(--text-secondary)]">
              点击「开始录制」并在左侧手机屏幕自然点击或滑动
            </div>
            <p className="text-[11px] leading-relaxed text-[var(--text-muted)]">
              内置 12px 像素手抖防误判死区（微移仍精准识别为单击），0ms 零延迟透传触控，同时异步绑定控件语义指纹。
            </p>
          </div>
        ) : (
          steps.map((step, idx) => (
            <div
              key={step.id}
              data-testid={`recorded-step-${idx}`}
              className="space-y-2 rounded-xl border border-subtle bg-canvas/45 p-2.5 text-xs"
            >
              <div className="flex items-center justify-between gap-1.5">
                <div className="flex min-w-0 flex-1 items-center gap-1.5">
                  <span className="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-blue-600/15 font-mono text-[10px] font-bold text-blue-600 dark:text-blue-400">
                    {idx + 1}
                  </span>
                  <input
                    type="text"
                    value={step.name}
                    onChange={(e) => updateStep(idx, { name: e.target.value })}
                    aria-label={`步骤 ${idx + 1} 名称`}
                    className="h-6 min-w-0 flex-1 rounded border border-transparent bg-transparent px-1 font-medium text-[var(--text-primary)] hover:border-subtle focus:border-blue-500 focus:bg-surface focus:outline-none"
                  />
                </div>
                <div className="flex shrink-0 items-center gap-0.5">
                  <button
                    type="button"
                    disabled={idx === 0}
                    onClick={() => moveStep(idx, -1)}
                    aria-label={`上移步骤 ${idx + 1}`}
                    className="rounded p-1 text-[var(--text-muted)] hover:bg-slate-500/10 hover:text-[var(--text-primary)] disabled:opacity-35"
                  >
                    <ArrowUp className="h-3 w-3" />
                  </button>
                  <button
                    type="button"
                    disabled={idx === steps.length - 1}
                    onClick={() => moveStep(idx, 1)}
                    aria-label={`下移步骤 ${idx + 1}`}
                    className="rounded p-1 text-[var(--text-muted)] hover:bg-slate-500/10 hover:text-[var(--text-primary)] disabled:opacity-35"
                  >
                    <ArrowDown className="h-3 w-3" />
                  </button>
                  <button
                    type="button"
                    onClick={() => deleteStep(idx)}
                    aria-label={`删除步骤 ${idx + 1}`}
                    className="rounded p-1 text-[var(--text-muted)] hover:bg-rose-500/10 hover:text-rose-500"
                  >
                    <Trash2 className="h-3 w-3" />
                  </button>
                </div>
              </div>

              <div className="grid grid-cols-2 gap-1.5">
                <select
                  value={step.type}
                  aria-label={`步骤 ${idx + 1} 类型`}
                  onChange={(e) => {
                    const normalized = normalizeStepOnTypeChange(
                      step,
                      e.target.value as StepType
                    );
                    onChangeSteps(
                      steps.map((s, i) => (i === idx ? normalized : s))
                    );
                  }}
                  className="h-7 rounded-lg border border-subtle bg-surface px-2 text-[11px] text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                >
                  {STEP_TYPE_OPTIONS.map((opt) => (
                    <option key={opt.value} value={opt.value}>
                      {opt.label}
                    </option>
                  ))}
                </select>

                <select
                  value={step.onError || "abort"}
                  aria-label={`步骤 ${idx + 1} 失败策略`}
                  onChange={(e) =>
                    updateStep(idx, {
                      onError: e.target.value as StepErrorPolicy,
                    })
                  }
                  className="h-7 rounded-lg border border-subtle bg-surface px-2 text-[11px] text-[var(--text-secondary)] focus:border-blue-500 focus:outline-none"
                >
                  <option value="abort">失败中止 (abort)</option>
                  <option value="continue">失败继续 (continue)</option>
                </select>
              </div>

              {step.type === "swipe" && (
                <div className="grid grid-cols-2 gap-1.5 font-mono text-[11px]">
                  <label className="flex items-center justify-between gap-1 rounded-lg border border-subtle bg-surface px-2 py-1">
                    <span className="text-[var(--text-muted)]">起X</span>
                    <input
                      type="number"
                      step="0.01"
                      min={0}
                      max={1}
                      value={step.target?.normX ?? 0.5}
                      aria-label={`步骤 ${idx + 1} 起点 normX`}
                      onChange={(e) => {
                        const nx = clampNorm(
                          Number.parseFloat(e.target.value || "0.5")
                        );
                        const ny = step.target?.normY ?? 0.75;
                        const ex = step.endNormX ?? 0.5;
                        const ey = step.endNormY ?? 0.25;
                        updateStep(idx, {
                          strategy: "coordinates",
                          target: { ...(step.target ?? {}), normX: nx, normY: ny },
                          selector: `${nx},${ny}->${ex},${ey}`,
                        });
                      }}
                      className="w-14 bg-transparent text-right text-[var(--text-primary)] focus:outline-none"
                    />
                  </label>
                  <label className="flex items-center justify-between gap-1 rounded-lg border border-subtle bg-surface px-2 py-1">
                    <span className="text-[var(--text-muted)]">起Y</span>
                    <input
                      type="number"
                      step="0.01"
                      min={0}
                      max={1}
                      value={step.target?.normY ?? 0.75}
                      aria-label={`步骤 ${idx + 1} 起点 normY`}
                      onChange={(e) => {
                        const nx = step.target?.normX ?? 0.5;
                        const ny = clampNorm(
                          Number.parseFloat(e.target.value || "0.75")
                        );
                        const ex = step.endNormX ?? 0.5;
                        const ey = step.endNormY ?? 0.25;
                        updateStep(idx, {
                          strategy: "coordinates",
                          target: { ...(step.target ?? {}), normX: nx, normY: ny },
                          selector: `${nx},${ny}->${ex},${ey}`,
                        });
                      }}
                      className="w-14 bg-transparent text-right text-[var(--text-primary)] focus:outline-none"
                    />
                  </label>
                  <label className="flex items-center justify-between gap-1 rounded-lg border border-subtle bg-surface px-2 py-1">
                    <span className="text-[var(--text-muted)]">终X</span>
                    <input
                      type="number"
                      step="0.01"
                      min={0}
                      max={1}
                      value={step.endNormX ?? 0.5}
                      aria-label={`步骤 ${idx + 1} 终点 endNormX`}
                      onChange={(e) => {
                        const nx = step.target?.normX ?? 0.5;
                        const ny = step.target?.normY ?? 0.75;
                        const ex = clampNorm(
                          Number.parseFloat(e.target.value || "0.5")
                        );
                        const ey = step.endNormY ?? 0.25;
                        updateStep(idx, {
                          strategy: "coordinates",
                          endNormX: ex,
                          selector: `${nx},${ny}->${ex},${ey}`,
                        });
                      }}
                      className="w-14 bg-transparent text-right text-[var(--text-primary)] focus:outline-none"
                    />
                  </label>
                  <label className="flex items-center justify-between gap-1 rounded-lg border border-subtle bg-surface px-2 py-1">
                    <span className="text-[var(--text-muted)]">终Y</span>
                    <input
                      type="number"
                      step="0.01"
                      min={0}
                      max={1}
                      value={step.endNormY ?? 0.25}
                      aria-label={`步骤 ${idx + 1} 终点 endNormY`}
                      onChange={(e) => {
                        const nx = step.target?.normX ?? 0.5;
                        const ny = step.target?.normY ?? 0.75;
                        const ex = step.endNormX ?? 0.5;
                        const ey = clampNorm(
                          Number.parseFloat(e.target.value || "0.25")
                        );
                        updateStep(idx, {
                          strategy: "coordinates",
                          endNormY: ey,
                          selector: `${nx},${ny}->${ex},${ey}`,
                        });
                      }}
                      className="w-14 bg-transparent text-right text-[var(--text-primary)] focus:outline-none"
                    />
                  </label>
                </div>
              )}

              {needsLocator(step.type) && (
                <div className="flex items-center gap-1.5">
                  <select
                    value={step.strategy || "id"}
                    aria-label={`步骤 ${idx + 1} 定位策略`}
                    onChange={(e) =>
                      updateStep(idx, {
                        strategy: e.target.value as LocatorStrategy,
                      })
                    }
                    className="h-7 w-28 shrink-0 rounded-lg border border-subtle bg-surface px-1.5 text-[11px] text-[var(--text-secondary)] focus:border-blue-500 focus:outline-none"
                  >
                    {LOCATOR_STRATEGY_OPTIONS.map((opt) => (
                      <option key={opt.value} value={opt.value}>
                        {opt.label}
                      </option>
                    ))}
                  </select>
                  <input
                    type="text"
                    value={step.selector || ""}
                    onChange={(e) =>
                      updateStep(idx, { selector: e.target.value })
                    }
                    placeholder="输入控件定位符..."
                    aria-label={`步骤 ${idx + 1} 定位符`}
                    className="h-7 min-w-0 flex-1 rounded-lg border border-subtle bg-surface px-2 font-mono text-[11px] text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                  />
                </div>
              )}

              {needsText(step.type) && (
                <input
                  type="text"
                  value={step.text || ""}
                  onChange={(e) => updateStep(idx, { text: e.target.value })}
                  placeholder={
                    step.type === "assertTextContains"
                      ? "输入期望包含的断言文本..."
                      : "输入注入文本内容..."
                  }
                  aria-label={`步骤 ${idx + 1} 文本参数`}
                  className="h-7 w-full rounded-lg border border-subtle bg-surface px-2 text-[11px] text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                />
              )}

              {step.type === "extractText" && (
                <div className="grid grid-cols-2 gap-1.5">
                  <input
                    type="text"
                    value={step.saveAs || ""}
                    onChange={(e) =>
                      updateStep(idx, { saveAs: e.target.value })
                    }
                    placeholder="保存变量名 (如 orderId)"
                    aria-label={`步骤 ${idx + 1} 保存变量名`}
                    className="h-7 rounded-lg border border-subtle bg-surface px-2 font-mono text-[11px] text-[var(--text-primary)]"
                  />
                  <input
                    type="text"
                    value={step.extractPattern || ""}
                    onChange={(e) =>
                      updateStep(idx, { extractPattern: e.target.value })
                    }
                    placeholder="可选正则，如 (\d+)"
                    aria-label={`步骤 ${idx + 1} 正则提取`}
                    className="h-7 rounded-lg border border-subtle bg-surface px-2 font-mono text-[11px] text-[var(--text-primary)]"
                  />
                </div>
              )}

              {step.type === "includeCase" && (
                <input
                  type="text"
                  value={step.refCaseId || ""}
                  onChange={(e) =>
                    updateStep(idx, { refCaseId: e.target.value })
                  }
                  placeholder="输入引用的公共子用例 ID (如 tc_login_01)"
                  aria-label={`步骤 ${idx + 1} 引用子用例 ID`}
                  className="h-7 w-full rounded-lg border border-subtle bg-surface px-2 font-mono text-[11px] text-[var(--text-primary)]"
                />
              )}

              {needsDuration(step.type) && (
                <div className="flex items-center gap-2">
                  <span className="text-[11px] text-[var(--text-muted)]">
                    时长 (ms):
                  </span>
                  <input
                    type="number"
                    min={50}
                    max={60000}
                    value={step.durationMs ?? 1000}
                    onChange={(e) =>
                      updateStep(idx, {
                        durationMs: Math.max(
                          50,
                          Number.parseInt(e.target.value || "1000", 10) || 1000
                        ),
                      })
                    }
                    className="h-7 w-28 rounded-lg border border-subtle bg-surface px-2 font-mono text-[11px] text-[var(--text-primary)]"
                  />
                </div>
              )}

              {step.type === "keyEvent" && (
                <div className="flex items-center gap-2">
                  <span className="text-[11px] text-[var(--text-muted)]">
                    KeyCode:
                  </span>
                  <input
                    type="number"
                    value={step.keyCode ?? 4}
                    onChange={(e) =>
                      updateStep(idx, {
                        keyCode: Number.parseInt(e.target.value || "4", 10) || 4,
                      })
                    }
                    className="h-7 w-24 rounded-lg border border-subtle bg-surface px-2 font-mono text-[11px] text-[var(--text-primary)]"
                  />
                </div>
              )}

              {needsPackage(step.type) && (
                <input
                  type="text"
                  value={step.packageName || ""}
                  onChange={(e) =>
                    updateStep(idx, { packageName: e.target.value })
                  }
                  placeholder="输入 Android 包名或 iOS Bundle ID..."
                  className="h-7 w-full rounded-lg border border-subtle bg-surface px-2 font-mono text-[11px] text-[var(--text-primary)]"
                />
              )}
            </div>
          ))
        )}
      </div>

      {/* 3. Save as TestCase Footer */}
      <form
        onSubmit={handleSaveAsTestCase}
        className="shrink-0 space-y-2 rounded-xl border border-subtle bg-canvas/55 p-3"
      >
        <div className="flex items-center gap-1.5">
          <select
            value={projectId}
            aria-label="选择目标项目"
            onChange={(e) => setProjectId(e.target.value)}
            className="h-7 flex-1 rounded-lg border border-subtle bg-surface px-2 text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
          >
            {projects.length === 0 ? (
              <option value={DEFAULT_PROJECT_ID}>
                {DEFAULT_PROJECT_NAME} ({DEFAULT_PROJECT_ID})
              </option>
            ) : (
              projects.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))
            )}
          </select>
          <input
            type="text"
            value={newProjectName}
            onChange={(e) => setNewProjectName(e.target.value)}
            placeholder="新项目名..."
            className="h-7 w-24 rounded-lg border border-subtle bg-surface px-2 text-[11px] text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
          />
          <button
            type="button"
            disabled={!newProjectName.trim() || creatingProject}
            onClick={() => void handleCreateProject()}
            className="inline-flex h-7 shrink-0 items-center rounded-lg border border-subtle bg-surface px-2 text-[11px] font-medium text-[var(--text-secondary)] hover:border-blue-500/40 disabled:opacity-45"
          >
            新建
          </button>
        </div>

        <input
          type="text"
          value={caseName}
          onChange={(e) => setCaseName(e.target.value)}
          placeholder="输入测试用例名称 (如：登录与下单主流程)..."
          aria-label="录制测试用例名称"
          data-testid="recorder-case-name-input"
          className="h-8 w-full rounded-lg border border-subtle bg-surface px-2.5 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:border-blue-500 focus:outline-none"
        />

        <button
          type="submit"
          disabled={saving || steps.length === 0}
          data-testid="recorder-save-case-btn"
          className="flex h-8 w-full items-center justify-center gap-1.5 rounded-lg bg-blue-600 px-3 text-xs font-semibold text-white transition-colors hover:bg-blue-500 disabled:cursor-not-allowed disabled:opacity-50"
        >
          {saving ? (
            <Loader2 className="h-3.5 w-3.5 animate-spin" />
          ) : (
            <Save className="h-3.5 w-3.5" />
          )}
          <span>保存为测试用例</span>
        </button>
      </form>
    </div>
  );
};
