import type {
  AIRunAnalysisResponse,
  AuthUser,
  LocatorStrategy,
  Project,
  SavedElement,
  StepErrorPolicy,
  StepType,
  TestCase,
  TestRun,
  TestStep,
} from "@aerotest/protocol";
import {
  AlertCircle,
  ArrowDown,
  ArrowUp,
  Bookmark,
  Bot,
  CheckCircle2,
  Clock,
  FileCheck2,
  FlaskConical,
  Image as ImageIcon,
  Loader2,
  Play,
  Plus,
  RefreshCw,
  Save,
  Settings2,
  Sparkles,
  Trash2,
  Wrench,
  X,
  XCircle,
} from "lucide-react";
import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { AIConfigModal } from "../components/AIConfigModal";
import { formatDeviceDisplayName } from "../components/DeviceCard";
import {
  clampNorm,
  LOCATOR_STRATEGY_OPTIONS,
  nextDraftStepId,
  normalizeStepOnTypeChange,
  normalizeStepsForSave,
  STEP_TYPE_OPTIONS,
} from "../features/automation/recorderEngine";
import {
  analyzeTestRunAI,
  createProject,
  createTestCase,
  deleteElement,
  deleteTestCase,
  generateAICase,
  getTestRun,
  listElements,
  listProjects,
  listTestCases,
  listTestRuns,
  runTestCase,
  saveElement,
  updateTestCase,
} from "../lib/api";
import { useDeviceStore } from "../stores/deviceStore";
import { useWorkspaceStore } from "../stores/workspaceStore";

export interface AutomationPageProps {
  currentUser: AuthUser | null;
}

type SubViewTab = "cases" | "elements" | "runs";

function createDefaultStep(order: number): TestStep {
  return {
    id: nextDraftStepId(),
    order,
    name: `步骤 ${order}`,
    type: "tap",
    strategy: "id",
    selector: "",
    onError: "abort",
  };
}

function formatScreenshotDataUri(b64: string): string {
  const trimmed = b64.trim();
  if (trimmed.startsWith("data:image/")) {
    return trimmed;
  }
  const mime = trimmed.startsWith("iVBOR") ? "image/png" : "image/jpeg";
  return `data:${mime};base64,${trimmed}`;
}

export const AutomationPage: React.FC<AutomationPageProps> = ({
  currentUser,
}) => {
  const devicesMap = useDeviceStore((s) => s.devices);
  const activeWorkspaceId = useWorkspaceStore((s) => s.workspaceId);

  const [subView, setSubView] = useState<SubViewTab>("cases");
  const [projects, setProjects] = useState<Project[]>([]);
  const [selectedProjectId, setSelectedProjectId] = useState<string>("");
  const [newProjName, setNewProjName] = useState("");
  const [creatingProj, setCreatingProj] = useState(false);

  const [cases, setCases] = useState<TestCase[]>([]);
  const [elements, setElements] = useState<SavedElement[]>([]);
  const [runs, setRuns] = useState<TestRun[]>([]);
  const [selectedRunDetail, setSelectedRunDetail] = useState<TestRun | null>(
    null
  );
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  // Case Editor State
  const [editingCaseId, setEditingCaseId] = useState<string | null>(null);
  const [caseName, setCaseName] = useState("新自动化用例");
  const [caseDesc, setCaseDesc] = useState("");
  const [casePlatform, setCasePlatform] = useState<string>("android");
  const [caseSteps, setCaseSteps] = useState<TestStep[]>(() => [
    createDefaultStep(1),
  ]);
  const [savingCase, setSavingCase] = useState(false);

  // Matrix Run Modal State
  const [runModalCase, setRunModalCase] = useState<TestCase | null>(null);
  const [selectedRunSerials, setSelectedRunSerials] = useState<string[]>([]);
  const [launchingRun, setLaunchingRun] = useState(false);

  // Element Library Form State
  const [elPlatformFilter, setElPlatformFilter] = useState<string>("ALL");
  const [elName, setElName] = useState("");
  const [elPlatform, setElPlatform] = useState("android");
  const [elStrategy, setElStrategy] = useState<LocatorStrategy>("id");
  const [elSelector, setElSelector] = useState("");
  const [elResourceId, setElResourceId] = useState("");
  const [elText, setElText] = useState("");
  const [savingElement, setSavingElement] = useState(false);

  // Lightbox Screenshot Viewer
  const [previewImageSrc, setPreviewImageSrc] = useState<string | null>(null);

  // Phase 3: AI Config, AI Case Generator & AI Run Root-Cause Analysis State
  const [aiConfigOpen, setAiConfigOpen] = useState(false);
  const [aiGenOpen, setAiGenOpen] = useState(false);
  const [aiGenName, setAiGenName] = useState("");
  const [aiGenPrompt, setAiGenPrompt] = useState("");
  const [aiGenPlatform, setAiGenPlatform] = useState<string>("android");
  const [aiGenSerial, setAiGenSerial] = useState<string>("");
  const [aiGenerating, setAiGenerating] = useState(false);
  const [lastAiEngineBadge, setLastAiEngineBadge] = useState<{
    engineUsed: string;
    notes: string;
  } | null>(null);

  const [analyzingRunId, setAnalyzingRunId] = useState<string | null>(null);
  const [aiRunAnalysisByRunId, setAiRunAnalysisByRunId] = useState<
    Record<string, AIRunAnalysisResponse>
  >({});

  const prevWorkspaceIdRef = useRef(activeWorkspaceId);
  const editingCaseIdRef = useRef<string | null>(null);
  editingCaseIdRef.current = editingCaseId;

  const resetEditorToBlank = useCallback(() => {
    setEditingCaseId(null);
    setCaseName("新自动化用例");
    setCaseDesc("");
    setCasePlatform("android");
    setCaseSteps([createDefaultStep(1)]);
    setLastAiEngineBadge(null);
  }, []);

  const loadAll = useCallback(
    async (projFilter: string, isCancelled?: () => boolean) => {
      setLoading(true);
      setError(null);
      try {
        const [projList, caseList, elList, runList] = await Promise.all([
          listProjects(),
          listTestCases(projFilter || undefined),
          listElements(projFilter || undefined),
          listTestRuns({ limit: 50 }),
        ]);
        if (isCancelled?.()) {
          return;
        }
        setProjects(projList);
        setCases(caseList);
        setElements(elList);
        setRuns(runList);

        if (
          editingCaseIdRef.current &&
          !caseList.some((c) => c.id === editingCaseIdRef.current)
        ) {
          resetEditorToBlank();
        }
        if (runList.length > 0) {
          setSelectedRunDetail((prev) => {
            if (!prev) {
              return runList[0] ?? null;
            }
            const updated = runList.find((r) => r.id === prev.id);
            return updated ?? runList[0] ?? null;
          });
        } else {
          setSelectedRunDetail(null);
        }
      } catch (err) {
        if (isCancelled?.()) {
          return;
        }
        setError(
          err instanceof Error ? err.message : "加载自动化测试数据失败"
        );
      } finally {
        if (!isCancelled?.()) {
          setLoading(false);
        }
      }
    },
    [resetEditorToBlank]
  );

  useEffect(() => {
    let cancelled = false;
    const workspaceChanged =
      prevWorkspaceIdRef.current !== activeWorkspaceId;
    let effectiveProjectId = selectedProjectId;

    if (workspaceChanged) {
      prevWorkspaceIdRef.current = activeWorkspaceId;
      effectiveProjectId = "";
      setSelectedProjectId("");
      setProjects([]);
      setCases([]);
      setElements([]);
      setRuns([]);
      setSelectedRunDetail(null);
      setAiRunAnalysisByRunId({});
      setAnalyzingRunId(null);
      setRunModalCase(null);
      setPreviewImageSrc(null);
      setNotice(null);
      setError(null);
      resetEditorToBlank();
    }

    void loadAll(effectiveProjectId, () => cancelled);
    return () => {
      cancelled = true;
    };
  }, [selectedProjectId, activeWorkspaceId, loadAll, resetEditorToBlank]);

  // Auto-select first existing case once loaded if editor is untouched
  const selectCaseIntoEditor = (tc: TestCase) => {
    setEditingCaseId(tc.id);
    setCaseName(tc.name);
    setCaseDesc(tc.description || "");
    setCasePlatform(tc.platform || "android");
    setCaseSteps(
      tc.steps && tc.steps.length > 0
        ? tc.steps.map((s, idx) => ({ ...s, order: idx + 1 }))
        : [createDefaultStep(1)]
    );
    setNotice(null);
  };

  const handleStartNewCase = () => {
    setEditingCaseId(null);
    setCaseName("");
    setCaseDesc("");
    setCasePlatform("android");
    setCaseSteps([createDefaultStep(1)]);
    setNotice(null);
  };

  // Live auto-refresh runs every 1.8s when any run is RUNNING or when on "runs" tab with active run
  const hasRunningRuns = useMemo(
    () =>
      runs.some((r) => r.status === "RUNNING") ||
      selectedRunDetail?.status === "RUNNING",
    [runs, selectedRunDetail]
  );

  useEffect(() => {
    if (!hasRunningRuns) {
      return;
    }
    let cancelled = false;
    const timer = setInterval(() => {
      void listTestRuns({ limit: 50 })
        .then((nextRuns) => {
          if (cancelled) {
            return;
          }
          setRuns(nextRuns);
          if (selectedRunDetail?.id) {
            void getTestRun(selectedRunDetail.id)
              .then((detail) => {
                if (!cancelled) {
                  setSelectedRunDetail(detail);
                }
              })
              .catch(() => undefined);
          }
        })
        .catch(() => undefined);
    }, 1800);
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  }, [hasRunningRuns, selectedRunDetail?.id, activeWorkspaceId]);

  const handleSelectRun = async (run: TestRun) => {
    setSelectedRunDetail(run);
    try {
      const fresh = await getTestRun(run.id);
      setSelectedRunDetail(fresh);
    } catch {
      // Keep summary snapshot
    }
  };

  const handleCreateProject = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = newProjName.trim();
    if (!trimmed || creatingProj) {
      return;
    }
    setCreatingProj(true);
    setError(null);
    try {
      const created = await createProject({ name: trimmed });
      setProjects((prev) => [...prev, created]);
      setSelectedProjectId(created.id);
      setNewProjName("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "创建项目失败");
    } finally {
      setCreatingProj(false);
    }
  };

  const normalizeStepOrders = (list: TestStep[]): TestStep[] =>
    list.map((s, idx) => ({ ...s, order: idx + 1 }));

  const updateEditorStep = (idx: number, patch: Partial<TestStep>) => {
    setCaseSteps((prev) =>
      prev.map((s, i) => (i === idx ? { ...s, ...patch } : s))
    );
  };

  const handlePickSavedElementForStep = (idx: number, elementId: string) => {
    if (!elementId) {
      updateEditorStep(idx, { elementId: undefined });
      return;
    }
    const el = elements.find((item) => item.id === elementId);
    if (!el) {
      return;
    }
    updateEditorStep(idx, {
      elementId: el.id,
      strategy: el.strategy,
      selector: el.selector,
      target: el.semantic,
      name: `${caseSteps[idx]?.type || "tap"} · ${el.name}`,
    });
  };

  const handleSaveCase = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = caseName.trim();
    if (!trimmed) {
      setError("请输入测试用例名称");
      return;
    }
    if (caseSteps.length === 0) {
      setError("请至少编排 1 个测试步骤");
      return;
    }
    setSavingCase(true);
    setError(null);
    setNotice(null);
    try {
      const payload = {
        projectId: selectedProjectId || "default",
        name: trimmed,
        description: caseDesc.trim(),
        platform: casePlatform,
        steps: normalizeStepsForSave(caseSteps),
      };
      const saved = editingCaseId
        ? await updateTestCase(editingCaseId, payload)
        : await createTestCase(payload);

      setEditingCaseId(saved.id);
      setCases((prev) => {
        const exists = prev.some((c) => c.id === saved.id);
        return exists
          ? prev.map((c) => (c.id === saved.id ? saved : c))
          : [saved, ...prev];
      });
      setNotice(`测试用例「${saved.name}」已保存`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存测试用例失败");
    } finally {
      setSavingCase(false);
    }
  };

  const handleDeleteCase = async (id: string) => {
    setError(null);
    try {
      await deleteTestCase(id);
      setCases((prev) => prev.filter((c) => c.id !== id));
      if (editingCaseId === id) {
        handleStartNewCase();
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "删除测试用例失败");
    }
  };

  const onlineRunnableDevices = useMemo(() => {
    const roleLower = currentUser?.role?.toLowerCase() ?? "";
    const isAdmin =
      roleLower === "admin" ||
      roleLower === "super_admin" ||
      roleLower === "workspace_admin";
    return Object.values(devicesMap).filter((d) => {
      if (d.state === "OFFLINE") {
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
  }, [devicesMap, currentUser]);

  const handleOpenAIGenerateModal = () => {
    setAiGenPlatform(casePlatform || "android");
    const firstDev = onlineRunnableDevices.find(
      (d) => (d.platform || "android") === (casePlatform || "android")
    );
    setAiGenSerial(firstDev ? firstDev.serial : "");
    setAiGenOpen(true);
  };

  const handleGenerateAICase = async (e: React.FormEvent) => {
    e.preventDefault();
    const prompt = aiGenPrompt.trim();
    if (!prompt || aiGenerating) {
      return;
    }
    setAiGenerating(true);
    setError(null);
    setNotice(null);
    try {
      const resp = await generateAICase({
        projectId: selectedProjectId || "default",
        name: aiGenName.trim() || undefined,
        prompt,
        platform: aiGenPlatform,
        serial: aiGenSerial || undefined,
      });
      const tc = resp.testCase;
      setCases((prev) => {
        const exists = prev.some((c) => c.id === tc.id);
        return exists
          ? prev.map((c) => (c.id === tc.id ? tc : c))
          : [tc, ...prev];
      });
      selectCaseIntoEditor(tc);
      setLastAiEngineBadge({
        engineUsed: resp.engineUsed,
        notes: resp.notes,
      });
      setAiGenOpen(false);
      setAiGenName("");
      setAiGenPrompt("");
      setSubView("cases");
      setNotice(
        `AI 已生成用例「${tc.name}」(${tc.steps.length} 步)${
          resp.notes ? ` · ${resp.notes}` : ""
        }`
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : "AI 智能生成用例失败");
    } finally {
      setAiGenerating(false);
    }
  };

  const handleAnalyzeRunAI = async (run: TestRun) => {
    if (!run || run.status === "RUNNING" || analyzingRunId === run.id) {
      return;
    }
    setAnalyzingRunId(run.id);
    setError(null);
    try {
      const analysis = await analyzeTestRunAI(run.id);
      setAiRunAnalysisByRunId((prev) => ({
        ...prev,
        [run.id]: analysis,
      }));
      const fresh = await getTestRun(run.id).catch(() => ({
        ...run,
        aiSummary: analysis.rootCause
          ? `${analysis.summary}｜根因：${analysis.rootCause}`
          : analysis.summary,
      }));
      setSelectedRunDetail(fresh);
      setRuns((prev) => prev.map((r) => (r.id === fresh.id ? fresh : r)));
    } catch (err) {
      setError(err instanceof Error ? err.message : "AI 根因诊断执行失败");
    } finally {
      setAnalyzingRunId(null);
    }
  };

  const openRunMatrixModal = (tc: TestCase) => {
    setRunModalCase(tc);
    const matching = onlineRunnableDevices
      .filter(
        (d) =>
          !tc.platform ||
          (d.platform || "android") === tc.platform
      )
      .map((d) => d.serial);
    setSelectedRunSerials(
      matching.length > 0
        ? [matching[0]!]
        : onlineRunnableDevices[0]
          ? [onlineRunnableDevices[0].serial]
          : []
    );
  };

  const handleLaunchMatrixRun = async () => {
    if (!runModalCase || selectedRunSerials.length === 0 || launchingRun) {
      return;
    }
    setLaunchingRun(true);
    setError(null);
    try {
      const launched = await runTestCase(runModalCase.id, selectedRunSerials);
      setRunModalCase(null);
      const allRuns = await listTestRuns({ limit: 50 });
      setRuns(allRuns);
      const firstRun = launched[0] ?? allRuns[0] ?? null;
      if (firstRun) {
        await handleSelectRun(firstRun);
      }
      setSubView("runs");
    } catch (err) {
      setError(err instanceof Error ? err.message : "启动真机自动化回放失败");
    } finally {
      setLaunchingRun(false);
    }
  };

  const handleSaveNewElement = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!elName.trim() || !elSelector.trim() || savingElement) {
      return;
    }
    setSavingElement(true);
    setError(null);
    try {
      const created = await saveElement({
        projectId: selectedProjectId || "default",
        name: elName.trim(),
        platform: elPlatform,
        strategy: elStrategy,
        selector: elSelector.trim(),
        semantic: {
          resourceId: elResourceId.trim() || undefined,
          text: elText.trim() || undefined,
        },
      });
      setElements((prev) => [
        created,
        ...prev.filter((item) => item.id !== created.id),
      ]);
      setElName("");
      setElSelector("");
      setElResourceId("");
      setElText("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存元素失败");
    } finally {
      setSavingElement(false);
    }
  };

  const handleDeleteSavedElement = async (id: string) => {
    try {
      await deleteElement(id);
      setElements((prev) => prev.filter((item) => item.id !== id));
    } catch (err) {
      setError(err instanceof Error ? err.message : "删除元素失败");
    }
  };

  const filteredElements = useMemo(
    () =>
      elements.filter(
        (el) => elPlatformFilter === "ALL" || el.platform === elPlatformFilter
      ),
    [elements, elPlatformFilter]
  );

  const needsLocator = (t: StepType) =>
    t === "tap" ||
    t === "doubleTap" ||
    t === "longPress" ||
    t === "inputText" ||
    t === "clearText" ||
    t === "assertExists" ||
    t === "assertTextContains";

  return (
    <main
      data-testid="automation-page"
      className="mx-auto max-w-[1920px] space-y-4 px-5 py-5"
    >
      {/* Top Workspace Sub-Navigation & Project Filter Bar */}
      <section className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-subtle bg-surface px-4 py-3 shadow-sm">
        <div className="flex flex-wrap items-center gap-3">
          <div
            role="tablist"
            aria-label="自动化中心子视图"
            className="inline-flex items-center rounded-lg border border-subtle bg-canvas p-0.5"
          >
            <button
              type="button"
              role="tab"
              aria-selected={subView === "cases"}
              data-testid="automation-tab-cases"
              onClick={() => setSubView("cases")}
              className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-semibold transition-all ${
                subView === "cases"
                  ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                  : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
              }`}
            >
              <FlaskConical className="h-3.5 w-3.5" />
              <span>测试用例与编排</span>
              <span className="rounded bg-slate-500/10 px-1.5 py-0.2 font-mono text-[10px]">
                {cases.length}
              </span>
            </button>

            <button
              type="button"
              role="tab"
              aria-selected={subView === "elements"}
              data-testid="automation-tab-elements"
              onClick={() => setSubView("elements")}
              className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-semibold transition-all ${
                subView === "elements"
                  ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                  : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
              }`}
            >
              <Bookmark className="h-3.5 w-3.5" />
              <span>元素库</span>
              <span className="rounded bg-slate-500/10 px-1.5 py-0.2 font-mono text-[10px]">
                {elements.length}
              </span>
            </button>

            <button
              type="button"
              role="tab"
              aria-selected={subView === "runs"}
              data-testid="automation-tab-runs"
              onClick={() => setSubView("runs")}
              className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-semibold transition-all ${
                subView === "runs"
                  ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                  : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
              }`}
            >
              <FileCheck2 className="h-3.5 w-3.5" />
              <span>测试报告</span>
              <span className="rounded bg-slate-500/10 px-1.5 py-0.2 font-mono text-[10px]">
                {runs.length}
              </span>
            </button>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <select
            value={selectedProjectId}
            aria-label="项目筛选"
            onChange={(e) => setSelectedProjectId(e.target.value)}
            className="h-8 rounded-lg border border-subtle bg-canvas px-2.5 text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
          >
            <option value="">全部项目</option>
            <option value="default">默认项目 (default)</option>
            {projects
              .filter((p) => p.id !== "default")
              .map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
          </select>

          <form onSubmit={handleCreateProject} className="flex items-center gap-1.5">
            <input
              type="text"
              value={newProjName}
              onChange={(e) => setNewProjName(e.target.value)}
              placeholder="新建项目名称..."
              className="h-8 w-36 rounded-lg border border-subtle bg-canvas px-2.5 text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
            />
            <button
              type="submit"
              disabled={!newProjName.trim() || creatingProj}
              className="inline-flex h-8 items-center gap-1 rounded-lg border border-subtle bg-canvas px-2.5 text-xs font-medium text-[var(--text-secondary)] hover:border-blue-500/40 hover:text-[var(--text-primary)] disabled:opacity-45"
            >
              <Plus className="h-3.5 w-3.5" />
              <span>新建项目</span>
            </button>
          </form>

          <button
            type="button"
            onClick={handleOpenAIGenerateModal}
            data-testid="open-ai-generate-btn"
            className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-indigo-600 px-3 text-xs font-semibold text-white shadow-sm transition-colors hover:bg-indigo-500"
          >
            <Sparkles className="h-3.5 w-3.5" />
            <span>AI 智能生成用例</span>
          </button>

          <button
            type="button"
            onClick={() => setAiConfigOpen(true)}
            data-testid="open-ai-config-btn"
            className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-indigo-500/35 bg-indigo-500/10 px-2.5 text-xs font-semibold text-indigo-700 transition-colors hover:bg-indigo-500/20 dark:text-indigo-300"
          >
            <Settings2 className="h-3.5 w-3.5" />
            <span>AI 配置</span>
          </button>

          <button
            type="button"
            disabled={loading}
            onClick={() => void loadAll(selectedProjectId)}
            className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-subtle bg-canvas px-2.5 text-xs font-medium text-[var(--text-secondary)] hover:border-blue-500/40 hover:text-[var(--text-primary)]"
          >
            <RefreshCw
              className={`h-3.5 w-3.5 ${loading ? "animate-spin" : ""}`}
            />
            <span>刷新</span>
          </button>
        </div>
      </section>

      {error && (
        <div
          role="alert"
          className="flex items-center justify-between gap-2 rounded-xl border border-rose-500/35 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-700 dark:text-rose-300"
        >
          <div className="flex items-center gap-2">
            <AlertCircle className="h-4 w-4 shrink-0" />
            <span>{error}</span>
          </div>
          <button
            type="button"
            onClick={() => setError(null)}
            className="rounded p-1 hover:bg-rose-500/15"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {notice && (
        <div className="flex items-center gap-2 rounded-xl border border-emerald-500/35 bg-emerald-500/10 px-4 py-2.5 text-xs font-medium text-emerald-700 dark:text-emerald-300">
          <CheckCircle2 className="h-4 w-4 shrink-0" />
          <span>{notice}</span>
        </div>
      )}

      {/* SUB-VIEW 1: Test Cases & Visual Step Orchestration */}
      {subView === "cases" && (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
          {/* Left: Cases Inventory */}
          <section className="space-y-3 rounded-xl border border-subtle bg-surface p-4 shadow-sm lg:col-span-4">
            <div className="flex items-center justify-between">
              <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                测试用例列表
              </h2>
              <button
                type="button"
                onClick={handleStartNewCase}
                data-testid="new-case-btn"
                className="inline-flex h-7 items-center gap-1 rounded-lg bg-blue-600 px-2.5 text-xs font-semibold text-white hover:bg-blue-500"
              >
                <Plus className="h-3.5 w-3.5" />
                <span>新建用例</span>
              </button>
            </div>

            {cases.length === 0 ? (
              <div className="rounded-xl border border-dashed border-subtle bg-canvas/40 px-4 py-10 text-center text-xs text-[var(--text-muted)]">
                当前暂无测试用例，可在右侧可视化编排创建，或在远控工作台开启「语义录制」一键生成。
              </div>
            ) : (
              <div className="space-y-2">
                {cases.map((tc) => {
                  const selected = editingCaseId === tc.id;
                  return (
                    <div
                      key={tc.id}
                      onClick={() => selectCaseIntoEditor(tc)}
                      className={`cursor-pointer rounded-xl border p-3 transition-colors ${
                        selected
                          ? "border-blue-500 bg-blue-500/10"
                          : "border-subtle bg-canvas/45 hover:border-blue-500/40"
                      }`}
                    >
                      <div className="flex items-start justify-between gap-2">
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-1.5">
                            <span className="truncate text-xs font-semibold text-[var(--text-primary)]">
                              {tc.name}
                            </span>
                            <span className="shrink-0 rounded bg-slate-500/15 px-1.5 py-0.5 font-mono text-[10px] uppercase">
                              {tc.platform || "android"}
                            </span>
                          </div>
                          {tc.description && (
                            <p className="mt-1 truncate text-[11px] text-[var(--text-muted)]">
                              {tc.description}
                            </p>
                          )}
                          <div className="mt-1.5 font-mono text-[10px] text-[var(--text-secondary)]">
                            {tc.steps?.length || 0} 个步骤 · 项目 {tc.projectId}
                          </div>
                        </div>

                        <div
                          className="flex shrink-0 items-center gap-1"
                          onClick={(e) => e.stopPropagation()}
                        >
                          <button
                            type="button"
                            onClick={() => openRunMatrixModal(tc)}
                            data-testid={`open-run-modal-${tc.id}`}
                            className="inline-flex h-7 items-center gap-1 rounded-lg bg-emerald-600 px-2.5 text-[11px] font-semibold text-white hover:bg-emerald-500"
                          >
                            <Play className="h-3 w-3" />
                            <span>执行</span>
                          </button>
                          <button
                            type="button"
                            aria-label={`删除用例 ${tc.name}`}
                            onClick={() => void handleDeleteCase(tc.id)}
                            className="inline-flex h-7 w-7 items-center justify-center rounded-lg border border-subtle bg-surface text-[var(--text-muted)] hover:border-rose-500/40 hover:text-rose-500"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </section>

          {/* Right: Visual Case & Step Builder */}
          <section className="rounded-xl border border-subtle bg-surface p-4 shadow-sm lg:col-span-8">
            <form onSubmit={handleSaveCase} className="space-y-4">
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-subtle pb-3">
                <div className="flex flex-wrap items-center gap-2">
                  <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                    {editingCaseId
                      ? `编辑用例 · ${caseName || editingCaseId}`
                      : "创建自动化测试用例"}
                  </h2>
                  {lastAiEngineBadge && (
                    <span
                      data-testid="ai-case-engine-badge"
                      title={lastAiEngineBadge.notes || undefined}
                      className="inline-flex items-center gap-1 rounded-full border border-indigo-500/35 bg-indigo-500/15 px-2.5 py-0.5 font-mono text-[10px] font-semibold text-indigo-700 dark:text-indigo-300"
                    >
                      <Bot className="h-3 w-3" />
                      <span>
                        {lastAiEngineBadge.engineUsed === "llm"
                          ? "LLM 大模型生成"
                          : "实时控件树智能合成"}
                      </span>
                    </span>
                  )}
                </div>
                <div className="flex items-center gap-2">
                  {editingCaseId && (
                    <button
                      type="button"
                      onClick={() => {
                        const found = cases.find((c) => c.id === editingCaseId);
                        if (found) {
                          openRunMatrixModal(found);
                        }
                      }}
                      data-testid="editor-run-matrix-btn"
                      className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-emerald-600 px-3 text-xs font-semibold text-white hover:bg-emerald-500"
                    >
                      <Play className="h-3.5 w-3.5" />
                      <span>选择真机执行（支持多机并发矩阵）</span>
                    </button>
                  )}
                  <button
                    type="submit"
                    disabled={savingCase}
                    data-testid="save-case-btn"
                    className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-blue-600 px-3.5 text-xs font-semibold text-white hover:bg-blue-500 disabled:opacity-50"
                  >
                    {savingCase ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Save className="h-3.5 w-3.5" />
                    )}
                    <span>保存用例</span>
                  </button>
                </div>
              </div>

              <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
                <div className="md:col-span-2">
                  <label className="block text-xs font-medium text-[var(--text-secondary)]">
                    用例名称
                  </label>
                  <input
                    type="text"
                    value={caseName}
                    onChange={(e) => setCaseName(e.target.value)}
                    placeholder="例如：支付收银台回归测试"
                    aria-label="用例名称"
                    data-testid="case-editor-name-input"
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-3 text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium text-[var(--text-secondary)]">
                    目标平台
                  </label>
                  <select
                    value={casePlatform}
                    aria-label="目标平台"
                    onChange={(e) => setCasePlatform(e.target.value)}
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                  >
                    <option value="android">Android</option>
                    <option value="ios">iOS (WDA)</option>
                  </select>
                </div>
              </div>

              <div>
                <label className="block text-xs font-medium text-[var(--text-secondary)]">
                  用例说明 (可选)
                </label>
                <input
                  type="text"
                  value={caseDesc}
                  onChange={(e) => setCaseDesc(e.target.value)}
                  placeholder="描述核心业务断言、前置条件或适用版本..."
                  className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-3 text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                />
              </div>

              {/* Step List Builder */}
              <div className="space-y-2.5">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-semibold text-[var(--text-primary)]">
                    步骤编排流 ({caseSteps.length} 步 · 支持全部 13 种动作与断言)
                  </span>
                  <button
                    type="button"
                    onClick={() =>
                      setCaseSteps((prev) => [
                        ...prev,
                        createDefaultStep(prev.length + 1),
                      ])
                    }
                    data-testid="add-case-step-btn"
                    className="inline-flex h-7 items-center gap-1 rounded-lg border border-subtle bg-canvas px-2.5 text-xs font-medium text-[var(--text-secondary)] hover:border-blue-500/40 hover:text-blue-600 dark:hover:text-blue-400"
                  >
                    <Plus className="h-3.5 w-3.5" />
                    <span>添加步骤</span>
                  </button>
                </div>

                <div className="space-y-2">
                  {caseSteps.map((step, idx) => (
                    <div
                      key={step.id}
                      className="space-y-2 rounded-xl border border-subtle bg-canvas/45 p-3 text-xs"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="flex min-w-[200px] flex-1 items-center gap-2">
                          <span className="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-blue-600/15 font-mono text-[10px] font-bold text-blue-600 dark:text-blue-400">
                            {idx + 1}
                          </span>
                          <input
                            type="text"
                            value={step.name}
                            onChange={(e) =>
                              updateEditorStep(idx, { name: e.target.value })
                            }
                            placeholder="步骤说明..."
                            className="h-7 flex-1 rounded-lg border border-subtle bg-surface px-2.5 text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                          />
                        </div>

                        <div className="flex items-center gap-1.5">
                          <select
                            value={step.type}
                            aria-label={`编排步骤 ${idx + 1} 类型`}
                            onChange={(e) => {
                              const nextType = e.target.value as StepType;
                              setCaseSteps((prev) =>
                                prev.map((s, i) =>
                                  i === idx
                                    ? normalizeStepOnTypeChange(s, nextType)
                                    : s
                                )
                              );
                            }}
                            className="h-7 rounded-lg border border-subtle bg-surface px-2 text-xs text-[var(--text-primary)]"
                          >
                            {STEP_TYPE_OPTIONS.map((opt) => (
                              <option key={opt.value} value={opt.value}>
                                {opt.label}
                              </option>
                            ))}
                          </select>

                          <select
                            value={step.onError || "abort"}
                            onChange={(e) =>
                              updateEditorStep(idx, {
                                onError: e.target.value as StepErrorPolicy,
                              })
                            }
                            className="h-7 rounded-lg border border-subtle bg-surface px-2 text-xs text-[var(--text-secondary)]"
                          >
                            <option value="abort">失败中止</option>
                            <option value="continue">失败继续</option>
                          </select>

                          <button
                            type="button"
                            disabled={idx === 0}
                            onClick={() => {
                              const copy = [...caseSteps];
                              const [picked] = copy.splice(idx, 1);
                              if (picked) {
                                copy.splice(idx - 1, 0, picked);
                                setCaseSteps(normalizeStepOrders(copy));
                              }
                            }}
                            className="rounded p-1 text-[var(--text-muted)] hover:bg-slate-500/10 disabled:opacity-30"
                          >
                            <ArrowUp className="h-3.5 w-3.5" />
                          </button>
                          <button
                            type="button"
                            disabled={idx === caseSteps.length - 1}
                            onClick={() => {
                              const copy = [...caseSteps];
                              const [picked] = copy.splice(idx, 1);
                              if (picked) {
                                copy.splice(idx + 1, 0, picked);
                                setCaseSteps(normalizeStepOrders(copy));
                              }
                            }}
                            className="rounded p-1 text-[var(--text-muted)] hover:bg-slate-500/10 disabled:opacity-30"
                          >
                            <ArrowDown className="h-3.5 w-3.5" />
                          </button>
                          <button
                            type="button"
                            disabled={caseSteps.length <= 1}
                            onClick={() =>
                              setCaseSteps((prev) =>
                                normalizeStepOrders(
                                  prev.filter((_, i) => i !== idx)
                                )
                              )
                            }
                            className="rounded p-1 text-[var(--text-muted)] hover:bg-rose-500/10 hover:text-rose-500 disabled:opacity-30"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        </div>
                      </div>

                      {step.type === "swipe" && (
                        <div className="grid grid-cols-2 gap-2 font-mono text-[11px] md:grid-cols-4">
                          <label className="flex items-center justify-between gap-1.5 rounded-lg border border-subtle bg-surface px-2.5 py-1">
                            <span className="text-[var(--text-muted)]">
                              起点 normX
                            </span>
                            <input
                              type="number"
                              step="0.01"
                              min={0}
                              max={1}
                              value={step.target?.normX ?? 0.5}
                              aria-label={`编排步骤 ${idx + 1} 起点 normX`}
                              onChange={(e) => {
                                const nx = clampNorm(
                                  Number.parseFloat(e.target.value || "0.5")
                                );
                                const ny = step.target?.normY ?? 0.75;
                                const ex = step.endNormX ?? 0.5;
                                const ey = step.endNormY ?? 0.25;
                                updateEditorStep(idx, {
                                  strategy: "coordinates",
                                  target: {
                                    ...(step.target ?? {}),
                                    normX: nx,
                                    normY: ny,
                                  },
                                  selector: `${nx},${ny}->${ex},${ey}`,
                                });
                              }}
                              className="w-16 bg-transparent text-right text-[var(--text-primary)] focus:outline-none"
                            />
                          </label>
                          <label className="flex items-center justify-between gap-1.5 rounded-lg border border-subtle bg-surface px-2.5 py-1">
                            <span className="text-[var(--text-muted)]">
                              起点 normY
                            </span>
                            <input
                              type="number"
                              step="0.01"
                              min={0}
                              max={1}
                              value={step.target?.normY ?? 0.75}
                              aria-label={`编排步骤 ${idx + 1} 起点 normY`}
                              onChange={(e) => {
                                const nx = step.target?.normX ?? 0.5;
                                const ny = clampNorm(
                                  Number.parseFloat(e.target.value || "0.75")
                                );
                                const ex = step.endNormX ?? 0.5;
                                const ey = step.endNormY ?? 0.25;
                                updateEditorStep(idx, {
                                  strategy: "coordinates",
                                  target: {
                                    ...(step.target ?? {}),
                                    normX: nx,
                                    normY: ny,
                                  },
                                  selector: `${nx},${ny}->${ex},${ey}`,
                                });
                              }}
                              className="w-16 bg-transparent text-right text-[var(--text-primary)] focus:outline-none"
                            />
                          </label>
                          <label className="flex items-center justify-between gap-1.5 rounded-lg border border-subtle bg-surface px-2.5 py-1">
                            <span className="text-[var(--text-muted)]">
                              终点 endNormX
                            </span>
                            <input
                              type="number"
                              step="0.01"
                              min={0}
                              max={1}
                              value={step.endNormX ?? 0.5}
                              aria-label={`编排步骤 ${idx + 1} 终点 endNormX`}
                              onChange={(e) => {
                                const nx = step.target?.normX ?? 0.5;
                                const ny = step.target?.normY ?? 0.75;
                                const ex = clampNorm(
                                  Number.parseFloat(e.target.value || "0.5")
                                );
                                const ey = step.endNormY ?? 0.25;
                                updateEditorStep(idx, {
                                  strategy: "coordinates",
                                  endNormX: ex,
                                  selector: `${nx},${ny}->${ex},${ey}`,
                                });
                              }}
                              className="w-16 bg-transparent text-right text-[var(--text-primary)] focus:outline-none"
                            />
                          </label>
                          <label className="flex items-center justify-between gap-1.5 rounded-lg border border-subtle bg-surface px-2.5 py-1">
                            <span className="text-[var(--text-muted)]">
                              终点 endNormY
                            </span>
                            <input
                              type="number"
                              step="0.01"
                              min={0}
                              max={1}
                              value={step.endNormY ?? 0.25}
                              aria-label={`编排步骤 ${idx + 1} 终点 endNormY`}
                              onChange={(e) => {
                                const nx = step.target?.normX ?? 0.5;
                                const ny = step.target?.normY ?? 0.75;
                                const ex = step.endNormX ?? 0.5;
                                const ey = clampNorm(
                                  Number.parseFloat(e.target.value || "0.25")
                                );
                                updateEditorStep(idx, {
                                  strategy: "coordinates",
                                  endNormY: ey,
                                  selector: `${nx},${ny}->${ex},${ey}`,
                                });
                              }}
                              className="w-16 bg-transparent text-right text-[var(--text-primary)] focus:outline-none"
                            />
                          </label>
                        </div>
                      )}

                      {needsLocator(step.type) && (
                        <div className="grid grid-cols-1 gap-2 md:grid-cols-12">
                          <select
                            value={step.elementId || ""}
                            onChange={(e) =>
                              handlePickSavedElementForStep(idx, e.target.value)
                            }
                            className="h-7 rounded-lg border border-subtle bg-surface px-2 text-[11px] text-[var(--text-secondary)] md:col-span-3"
                          >
                            <option value="">(从元素库引用控件...)</option>
                            {elements.map((el) => (
                              <option key={el.id} value={el.id}>
                                [{el.platform}] {el.name}
                              </option>
                            ))}
                          </select>

                          <select
                            value={step.strategy || "id"}
                            onChange={(e) =>
                              updateEditorStep(idx, {
                                strategy: e.target.value as LocatorStrategy,
                              })
                            }
                            className="h-7 rounded-lg border border-subtle bg-surface px-2 text-[11px] text-[var(--text-secondary)] md:col-span-3"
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
                              updateEditorStep(idx, {
                                selector: e.target.value,
                              })
                            }
                            placeholder="输入定位符 (如 btn_login / 立即登录 / //Button[@name='pay'])..."
                            data-testid={`step-selector-input-${idx}`}
                            className="h-7 rounded-lg border border-subtle bg-surface px-2.5 font-mono text-[11px] text-[var(--text-primary)] md:col-span-6"
                          />
                        </div>
                      )}

                      {(step.type === "inputText" ||
                        step.type === "assertTextContains") && (
                        <input
                          type="text"
                          value={step.text || ""}
                          onChange={(e) =>
                            updateEditorStep(idx, { text: e.target.value })
                          }
                          placeholder={
                            step.type === "assertTextContains"
                              ? "输入断言期望包含的文本..."
                              : "输入需注入的文本内容..."
                          }
                          className="h-7 w-full rounded-lg border border-subtle bg-surface px-2.5 text-xs text-[var(--text-primary)]"
                        />
                      )}

                      {(step.type === "launchApp" ||
                        step.type === "stopApp") && (
                        <input
                          type="text"
                          value={step.packageName || ""}
                          onChange={(e) =>
                            updateEditorStep(idx, {
                              packageName: e.target.value,
                            })
                          }
                          placeholder="输入 Android packageName 或 iOS bundleId..."
                          className="h-7 w-full rounded-lg border border-subtle bg-surface px-2.5 font-mono text-xs text-[var(--text-primary)]"
                        />
                      )}

                      {(step.type === "waitMs" ||
                        step.type === "longPress" ||
                        step.type === "swipe") && (
                        <div className="flex items-center gap-2">
                          <span className="text-[11px] text-[var(--text-muted)]">
                            持续时间 (ms):
                          </span>
                          <input
                            type="number"
                            min={50}
                            max={60000}
                            value={step.durationMs ?? 1000}
                            onChange={(e) =>
                              updateEditorStep(idx, {
                                durationMs:
                                  Number.parseInt(e.target.value || "1000", 10) ||
                                  1000,
                              })
                            }
                            className="h-7 w-28 rounded-lg border border-subtle bg-surface px-2 font-mono text-xs text-[var(--text-primary)]"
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
                              updateEditorStep(idx, {
                                keyCode:
                                  Number.parseInt(e.target.value || "4", 10) || 4,
                              })
                            }
                            className="h-7 w-28 rounded-lg border border-subtle bg-surface px-2 font-mono text-xs text-[var(--text-primary)]"
                          />
                        </div>
                      )}
                    </div>
                  ))}
                </div>
              </div>
            </form>
          </section>
        </div>
      )}

      {/* SUB-VIEW 2: Element Library */}
      {subView === "elements" && (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
          <section className="rounded-xl border border-subtle bg-surface p-4 shadow-sm lg:col-span-4">
            <h2 className="text-sm font-semibold text-[var(--text-primary)]">
              新增可复用控件元素
            </h2>
            <form onSubmit={handleSaveNewElement} className="mt-3 space-y-3 text-xs">
              <div>
                <label className="block font-medium text-[var(--text-secondary)]">
                  元素名称
                </label>
                <input
                  type="text"
                  value={elName}
                  onChange={(e) => setElName(e.target.value)}
                  placeholder="例如：首页立即支付按钮"
                  className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 text-[var(--text-primary)]"
                />
              </div>

              <div className="grid grid-cols-2 gap-2">
                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    平台
                  </label>
                  <select
                    value={elPlatform}
                    onChange={(e) => setElPlatform(e.target.value)}
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2 text-[var(--text-primary)]"
                  >
                    <option value="android">Android</option>
                    <option value="ios">iOS</option>
                  </select>
                </div>
                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    首选定位策略
                  </label>
                  <select
                    value={elStrategy}
                    onChange={(e) =>
                      setElStrategy(e.target.value as LocatorStrategy)
                    }
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2 text-[var(--text-primary)]"
                  >
                    {LOCATOR_STRATEGY_OPTIONS.map((opt) => (
                      <option key={opt.value} value={opt.value}>
                        {opt.label}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              <div>
                <label className="block font-medium text-[var(--text-secondary)]">
                  主定位符 (Selector)
                </label>
                <input
                  type="text"
                  value={elSelector}
                  onChange={(e) => setElSelector(e.target.value)}
                  placeholder="如 com.demo:id/btn_pay 或 btn_pay"
                  className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 font-mono text-[var(--text-primary)]"
                />
              </div>

              <div className="grid grid-cols-2 gap-2">
                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    语义 Resource-ID (可选)
                  </label>
                  <input
                    type="text"
                    value={elResourceId}
                    onChange={(e) => setElResourceId(e.target.value)}
                    placeholder="btn_pay"
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2 font-mono text-[var(--text-primary)]"
                  />
                </div>
                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    语义文本 (可选)
                  </label>
                  <input
                    type="text"
                    value={elText}
                    onChange={(e) => setElText(e.target.value)}
                    placeholder="立即支付"
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2 text-[var(--text-primary)]"
                  />
                </div>
              </div>

              <button
                type="submit"
                disabled={savingElement || !elName.trim() || !elSelector.trim()}
                className="flex h-8 w-full items-center justify-center gap-1.5 rounded-lg bg-blue-600 px-3 font-semibold text-white hover:bg-blue-500 disabled:opacity-50"
              >
                <Save className="h-3.5 w-3.5" />
                <span>保存至元素库</span>
              </button>
            </form>
          </section>

          <section className="space-y-3 rounded-xl border border-subtle bg-surface p-4 shadow-sm lg:col-span-8">
            <div className="flex items-center justify-between">
              <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                跨平台元素库 ({filteredElements.length})
              </h2>
              <div className="inline-flex rounded-lg border border-subtle bg-canvas p-0.5 text-xs">
                {(
                  [
                    ["ALL", "全部"],
                    ["android", "Android"],
                    ["ios", "iOS"],
                  ] as const
                ).map(([val, label]) => (
                  <button
                    key={val}
                    type="button"
                    onClick={() => setElPlatformFilter(val)}
                    className={`rounded-md px-2.5 py-1 font-medium ${
                      elPlatformFilter === val
                        ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                        : "text-[var(--text-secondary)]"
                    }`}
                  >
                    {label}
                  </button>
                ))}
              </div>
            </div>

            {filteredElements.length === 0 ? (
              <div className="rounded-xl border border-dashed border-subtle bg-canvas/40 py-12 text-center text-xs text-[var(--text-muted)]">
                元素库为空。可在远控工作台「UI 检视」面板一键存入控件，或在左侧手动录入。
              </div>
            ) : (
              <div className="grid grid-cols-1 gap-2.5 md:grid-cols-2">
                {filteredElements.map((el) => (
                  <div
                    key={el.id}
                    className="flex items-start justify-between gap-2 rounded-xl border border-subtle bg-canvas/45 p-3 text-xs"
                  >
                    <div className="min-w-0 flex-1 space-y-1">
                      <div className="flex items-center gap-1.5">
                        <span className="truncate font-semibold text-[var(--text-primary)]">
                          {el.name}
                        </span>
                        <span className="rounded bg-slate-500/15 px-1.5 py-0.5 font-mono text-[10px] uppercase">
                          {el.platform}
                        </span>
                        <span className="rounded bg-blue-500/10 px-1.5 py-0.5 font-mono text-[10px] text-blue-600 dark:text-blue-400">
                          {el.strategy}
                        </span>
                      </div>
                      <div className="truncate font-mono text-[11px] text-[var(--text-secondary)]">
                        {el.selector}
                      </div>
                    </div>
                    <button
                      type="button"
                      aria-label={`删除元素 ${el.name}`}
                      onClick={() => void handleDeleteSavedElement(el.id)}
                      className="rounded p-1 text-[var(--text-muted)] hover:bg-rose-500/10 hover:text-rose-500"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                ))}
              </div>
            )}
          </section>
        </div>
      )}

      {/* SUB-VIEW 3: Execution Reports & Step Timeline */}
      {subView === "runs" && (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
          {/* Left: TestRun List */}
          <section className="space-y-3 rounded-xl border border-subtle bg-surface p-4 shadow-sm lg:col-span-4">
            <div className="flex items-center justify-between">
              <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                执行记录 ({runs.length})
              </h2>
              {hasRunningRuns && (
                <span className="inline-flex items-center gap-1 rounded-full bg-blue-500/15 px-2 py-0.5 text-[10px] font-semibold text-blue-600 dark:text-blue-300">
                  <Loader2 className="h-3 w-3 animate-spin" />
                  <span>实时刷新中</span>
                </span>
              )}
            </div>

            {runs.length === 0 ? (
              <div className="rounded-xl border border-dashed border-subtle bg-canvas/40 py-12 text-center text-xs text-[var(--text-muted)]">
                暂无自动化执行报告，选择一个测试用例点击「执行」启动真机回放。
              </div>
            ) : (
              <div className="space-y-2">
                {runs.map((run) => {
                  const selected = selectedRunDetail?.id === run.id;
                  const durationSec =
                    run.finishedAt > run.startedAt
                      ? ((run.finishedAt - run.startedAt) / 1000).toFixed(1)
                      : null;
                  return (
                    <button
                      key={run.id}
                      type="button"
                      onClick={() => void handleSelectRun(run)}
                      data-testid={`test-run-item-${run.id}`}
                      className={`flex w-full flex-col items-start gap-1 rounded-xl border p-3 text-left text-xs transition-colors ${
                        selected
                          ? "border-blue-500 bg-blue-500/10"
                          : "border-subtle bg-canvas/45 hover:border-blue-500/40"
                      }`}
                    >
                      <div className="flex w-full items-center justify-between gap-2">
                        <span className="truncate font-semibold text-[var(--text-primary)]">
                          {run.caseName || run.caseId}
                        </span>
                        <span
                          className={`shrink-0 rounded-full px-2 py-0.5 font-mono text-[10px] font-bold ${
                            run.status === "PASSED"
                              ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300"
                              : run.status === "FAILED"
                                ? "bg-rose-500/15 text-rose-700 dark:text-rose-300"
                                : "bg-blue-500/15 text-blue-700 dark:text-blue-300"
                          }`}
                        >
                          {run.status}
                        </span>
                      </div>
                      <div className="w-full truncate font-mono text-[11px] text-[var(--text-secondary)]">
                        {run.deviceModel || run.deviceSerial} ({run.deviceSerial})
                      </div>
                      <div className="flex w-full items-center justify-between font-mono text-[10px] text-[var(--text-muted)]">
                        <span>
                          通过 {run.passedSteps}/{run.totalSteps}
                          {run.healedSteps > 0
                            ? ` · 自愈 ${run.healedSteps}`
                            : ""}
                        </span>
                        <span>{durationSec ? `${durationSec}s` : "执行中..."}</span>
                      </div>
                    </button>
                  );
                })}
              </div>
            )}
          </section>

          {/* Right: Step-by-Step Timeline & AI Summary */}
          <section className="space-y-4 rounded-xl border border-subtle bg-surface p-4 shadow-sm lg:col-span-8">
            {!selectedRunDetail ? (
              <div className="py-16 text-center text-xs text-[var(--text-muted)]">
                请在左侧选择一条执行记录查看分步时间线与失败截图
              </div>
            ) : (
              <>
                <div className="flex flex-wrap items-center justify-between gap-3 border-b border-subtle pb-3">
                  <div>
                    <div className="flex flex-wrap items-center gap-2">
                      <h2 className="text-base font-semibold text-[var(--text-primary)]">
                        {selectedRunDetail.caseName}
                      </h2>
                      <span
                        data-testid="selected-run-status-badge"
                        className={`rounded-full px-2.5 py-0.5 font-mono text-xs font-bold ${
                          selectedRunDetail.status === "PASSED"
                            ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300"
                            : selectedRunDetail.status === "FAILED"
                              ? "bg-rose-500/15 text-rose-700 dark:text-rose-300"
                              : "bg-blue-500/15 text-blue-700 dark:text-blue-300"
                        }`}
                      >
                        {selectedRunDetail.status}
                      </span>
                      {selectedRunDetail.healedSteps > 0 && (
                        <span
                          data-testid="selected-run-healed-badge"
                          className="inline-flex items-center gap-1 rounded-full border border-amber-500/40 bg-amber-500/15 px-2.5 py-0.5 font-mono text-[11px] font-semibold text-amber-700 dark:text-amber-300"
                        >
                          <Wrench className="h-3 w-3" />
                          <span>
                            AI 自愈 {selectedRunDetail.healedSteps} 步
                          </span>
                        </span>
                      )}
                    </div>
                    <div className="mt-1 font-mono text-xs text-[var(--text-secondary)]">
                      真机: {selectedRunDetail.deviceModel} (
                      {selectedRunDetail.deviceSerial}) · 总步数{" "}
                      {selectedRunDetail.totalSteps} · 通过{" "}
                      {selectedRunDetail.passedSteps} · 失败{" "}
                      {selectedRunDetail.failedSteps}
                      {selectedRunDetail.healedSteps > 0
                        ? ` · 自愈 ${selectedRunDetail.healedSteps}`
                        : ""}
                    </div>
                  </div>

                  <button
                    type="button"
                    disabled={
                      selectedRunDetail.status === "RUNNING" ||
                      analyzingRunId === selectedRunDetail.id
                    }
                    onClick={() => void handleAnalyzeRunAI(selectedRunDetail)}
                    data-testid="ai-analyze-run-btn"
                    title={
                      selectedRunDetail.status === "RUNNING"
                        ? "请等待测试执行完成后再启动 AI 根因诊断"
                        : "结合失败步骤截图、自愈轨迹与机型系统版本生成根因诊断"
                    }
                    className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-indigo-600 px-3 text-xs font-semibold text-white shadow-sm transition-colors hover:bg-indigo-500 disabled:cursor-not-allowed disabled:opacity-50"
                  >
                    {analyzingRunId === selectedRunDetail.id ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Sparkles className="h-3.5 w-3.5" />
                    )}
                    <span>AI 根因诊断</span>
                  </button>
                </div>

                {(selectedRunDetail.aiSummary ||
                  aiRunAnalysisByRunId[selectedRunDetail.id]) && (
                  <div
                    data-testid="run-ai-summary-card"
                    className="space-y-2.5 rounded-xl border border-indigo-500/35 bg-indigo-500/10 p-3.5 text-xs"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex items-center gap-1.5 font-semibold text-indigo-700 dark:text-indigo-300">
                        <Sparkles className="h-4 w-4" />
                        <span>AI 诊断与根因摘要</span>
                      </div>
                      {aiRunAnalysisByRunId[selectedRunDetail.id]
                        ?.engineUsed && (
                        <span className="rounded-full bg-indigo-500/15 px-2 py-0.5 font-mono text-[10px] font-semibold text-indigo-700 dark:text-indigo-300">
                          {aiRunAnalysisByRunId[selectedRunDetail.id]
                            ?.engineUsed === "llm"
                            ? "LLM 大模型诊断"
                            : "离线启发式规则引擎"}
                        </span>
                      )}
                    </div>
                    <p className="whitespace-pre-wrap leading-relaxed text-[var(--text-primary)]">
                      {aiRunAnalysisByRunId[selectedRunDetail.id]?.summary ||
                        selectedRunDetail.aiSummary}
                    </p>
                    {aiRunAnalysisByRunId[selectedRunDetail.id]?.rootCause && (
                      <div className="rounded-lg border border-indigo-500/25 bg-surface/80 p-2.5 text-[11px] leading-relaxed text-[var(--text-primary)]">
                        <span className="font-semibold text-indigo-700 dark:text-indigo-300">
                          深层根因：
                        </span>
                        {aiRunAnalysisByRunId[selectedRunDetail.id]?.rootCause}
                      </div>
                    )}
                    {(
                      aiRunAnalysisByRunId[selectedRunDetail.id]
                        ?.recommendations ?? []
                    ).length > 0 && (
                      <ol className="space-y-1 rounded-lg border border-subtle bg-surface/80 p-2.5 text-[11px] text-[var(--text-primary)]">
                        {aiRunAnalysisByRunId[
                          selectedRunDetail.id
                        ]!.recommendations.map((rec, idx) => (
                          <li
                            key={`${idx}-${rec.slice(0, 16)}`}
                            className="flex items-start gap-1.5"
                          >
                            <span className="font-mono font-bold text-indigo-600 dark:text-indigo-400">
                              {idx + 1}.
                            </span>
                            <span>{rec}</span>
                          </li>
                        ))}
                      </ol>
                    )}
                  </div>
                )}

                {/* Step Timeline */}
                <div className="space-y-2.5">
                  {(selectedRunDetail.steps || []).map((st) => (
                    <div
                      key={`${st.stepId}-${st.order}`}
                      data-testid={`run-step-row-${st.order}`}
                      className="space-y-2 rounded-xl border border-subtle bg-canvas/45 p-3 text-xs"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="flex items-center gap-2">
                          {st.status === "PASS" ? (
                            <CheckCircle2 className="h-4 w-4 text-emerald-500" />
                          ) : st.status === "HEALED" ? (
                            <Wrench className="h-4 w-4 text-amber-500" />
                          ) : st.status === "FAIL" ? (
                            <XCircle className="h-4 w-4 text-rose-500" />
                          ) : (
                            <Clock className="h-4 w-4 text-slate-400" />
                          )}
                          <span className="font-mono text-[11px] font-bold text-[var(--text-muted)]">
                            #{st.order}
                          </span>
                          <span className="font-semibold text-[var(--text-primary)]">
                            {st.name}
                          </span>
                          <span className="rounded bg-slate-500/15 px-1.5 py-0.5 font-mono text-[10px]">
                            {st.type}
                          </span>
                        </div>

                        <div className="flex items-center gap-2">
                          {st.matchedBy && (
                            <span className="rounded-full border border-blue-500/30 bg-blue-500/10 px-2 py-0.5 font-mono text-[10px] font-semibold text-blue-700 dark:text-blue-300">
                              命中: {st.matchedBy}
                            </span>
                          )}
                          <span
                            className={`rounded px-1.5 py-0.5 font-mono text-[10px] font-bold ${
                              st.status === "PASS"
                                ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300"
                                : st.status === "HEALED"
                                  ? "bg-amber-500/15 text-amber-700 dark:text-amber-300"
                                  : st.status === "FAIL"
                                    ? "bg-rose-500/15 text-rose-700 dark:text-rose-300"
                                    : "bg-slate-500/15 text-[var(--text-muted)]"
                            }`}
                          >
                            {st.status}
                          </span>
                          <span className="font-mono text-[11px] text-[var(--text-muted)] tabular-nums">
                            {st.durationMs} ms
                          </span>
                        </div>
                      </div>

                      {st.healingReason && (
                        <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-2.5 py-1.5 text-[11px] text-amber-800 dark:text-amber-200">
                          自愈说明: {st.healingReason}
                        </div>
                      )}

                      {st.error && (
                        <div className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-2.5 py-1.5 font-mono text-[11px] text-rose-700 dark:text-rose-300">
                          {st.error}
                        </div>
                      )}

                      {st.screenshotBase64 && (
                        <div className="pt-1">
                          <button
                            type="button"
                            onClick={() =>
                              setPreviewImageSrc(
                                formatScreenshotDataUri(st.screenshotBase64!)
                              )
                            }
                            className="group inline-flex flex-col items-start gap-1 rounded-lg border border-subtle bg-surface p-1.5 hover:border-blue-500/50"
                          >
                            <span className="inline-flex items-center gap-1 text-[10px] font-medium text-blue-600 dark:text-blue-400">
                              <ImageIcon className="h-3 w-3" />
                              <span>查看现场截图 (点击放大)</span>
                            </span>
                            <img
                              src={formatScreenshotDataUri(st.screenshotBase64)}
                              alt={`步骤 ${st.order} 截图`}
                              className="max-h-36 rounded object-contain"
                            />
                          </button>
                        </div>
                      )}
                    </div>
                  ))}
                </div>
              </>
            )}
          </section>
        </div>
      )}

      {/* Multi-Device Matrix Execution Modal */}
      {runModalCase && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="选择真机并发执行矩阵"
          data-testid="run-matrix-modal"
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4 backdrop-blur-sm"
        >
          <div className="w-full max-w-lg overflow-hidden rounded-2xl border border-subtle bg-surface shadow-2xl">
            <div className="flex items-center justify-between border-b border-subtle bg-canvas/70 px-5 py-3.5">
              <div>
                <h3 className="text-sm font-semibold text-[var(--text-primary)]">
                  选择真机并发执行 · {runModalCase.name}
                </h3>
                <p className="text-[11px] text-[var(--text-muted)]">
                  支持勾选 1..N 台在线真机同时并发回放并独立生成分步报告
                </p>
              </div>
              <button
                type="button"
                onClick={() => setRunModalCase(null)}
                className="rounded-lg p-1 text-[var(--text-muted)] hover:bg-slate-500/15"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="space-y-3 p-5">
              {onlineRunnableDevices.length === 0 ? (
                <div className="rounded-xl border border-dashed border-subtle py-8 text-center text-xs text-[var(--text-muted)]">
                  当前没有空闲或可控制的在线真机
                </div>
              ) : (
                <div className="max-h-64 space-y-2 overflow-y-auto">
                  {onlineRunnableDevices.map((dev) => {
                    const checked = selectedRunSerials.includes(dev.serial);
                    return (
                      <label
                        key={dev.serial}
                        className={`flex cursor-pointer items-center justify-between rounded-xl border p-3 text-xs ${
                          checked
                            ? "border-blue-500 bg-blue-500/10"
                            : "border-subtle bg-canvas/45"
                        }`}
                      >
                        <div className="flex items-center gap-2.5">
                          <input
                            type="checkbox"
                            checked={checked}
                            onChange={() =>
                              setSelectedRunSerials((prev) =>
                                prev.includes(dev.serial)
                                  ? prev.filter((s) => s !== dev.serial)
                                  : [...prev, dev.serial]
                              )
                            }
                            className="h-3.5 w-3.5 rounded text-blue-600"
                          />
                          <div>
                            <div className="font-semibold text-[var(--text-primary)]">
                              {dev.alias || formatDeviceDisplayName(dev)}
                            </div>
                            <div className="font-mono text-[10px] text-[var(--text-muted)]">
                              {dev.serial} ·{" "}
                              {dev.platform === "ios" ? "iOS" : "Android"}{" "}
                              {dev.androidVersion}
                            </div>
                          </div>
                        </div>
                        <span className="font-mono text-[10px] text-[var(--text-secondary)]">
                          {dev.width}×{dev.height}
                        </span>
                      </label>
                    );
                  })}
                </div>
              )}

              <div className="flex items-center justify-between pt-2">
                <button
                  type="button"
                  onClick={() =>
                    setSelectedRunSerials(
                      onlineRunnableDevices.map((d) => d.serial)
                    )
                  }
                  className="text-xs font-medium text-blue-600 hover:underline dark:text-blue-400"
                >
                  全选在线真机 ({onlineRunnableDevices.length})
                </button>

                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => setRunModalCase(null)}
                    className="h-8 rounded-lg border border-subtle bg-canvas px-3 text-xs font-medium text-[var(--text-secondary)]"
                  >
                    取消
                  </button>
                  <button
                    type="button"
                    disabled={selectedRunSerials.length === 0 || launchingRun}
                    onClick={() => void handleLaunchMatrixRun()}
                    data-testid="confirm-launch-run-btn"
                    className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-emerald-600 px-3.5 text-xs font-semibold text-white hover:bg-emerald-500 disabled:opacity-50"
                  >
                    {launchingRun ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Play className="h-3.5 w-3.5" />
                    )}
                    <span>立即并发执行 ({selectedRunSerials.length} 台)</span>
                  </button>
                </div>
              </div>
            </div>
          </div>
        </div>
      )}

      {/* AI Natural-Language + Live UI Tree Case Generation Modal */}
      {aiGenOpen && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="AI 智能生成自动化用例"
          data-testid="ai-generate-case-modal"
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4 backdrop-blur-sm"
        >
          <div className="w-full max-w-xl overflow-hidden rounded-2xl border border-subtle bg-surface shadow-2xl">
            <div className="flex items-center justify-between border-b border-subtle bg-canvas/70 px-5 py-3.5">
              <div className="flex items-center gap-2.5">
                <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-indigo-600/15 text-indigo-600 dark:text-indigo-400">
                  <Sparkles className="h-4 w-4" />
                </div>
                <div>
                  <h3 className="text-sm font-semibold text-[var(--text-primary)]">
                    AI 智能生成自动化用例
                  </h3>
                  <p className="text-[11px] text-[var(--text-muted)]">
                    输入自然语言测试意图，可选绑定在线真机实时控件树精准合成可执行步骤流
                  </p>
                </div>
              </div>
              <button
                type="button"
                onClick={() => setAiGenOpen(false)}
                className="rounded-lg p-1 text-[var(--text-muted)] hover:bg-slate-500/15"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <form
              onSubmit={handleGenerateAICase}
              className="space-y-3.5 p-5 text-xs"
            >
              <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    用例名称 (可选，留空自动提取)
                  </label>
                  <input
                    type="text"
                    value={aiGenName}
                    onChange={(e) => setAiGenName(e.target.value)}
                    placeholder="例如：登录并校验首页余额"
                    aria-label="AI 用例名称"
                    data-testid="ai-gen-name-input"
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 text-xs text-[var(--text-primary)] focus:border-indigo-500 focus:outline-none"
                  />
                </div>

                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    目标平台
                  </label>
                  <select
                    value={aiGenPlatform}
                    aria-label="AI 用例目标平台"
                    onChange={(e) => setAiGenPlatform(e.target.value)}
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 text-xs text-[var(--text-primary)] focus:border-indigo-500 focus:outline-none"
                  >
                    <option value="android">Android</option>
                    <option value="ios">iOS (WDA)</option>
                  </select>
                </div>
              </div>

              <div>
                <label className="block font-medium text-[var(--text-secondary)]">
                  关联在线真机实时 UI 控件树 (可选 · 推荐开启以自动绑定真实 Resource-ID)
                </label>
                <select
                  value={aiGenSerial}
                  aria-label="关联在线真机"
                  data-testid="ai-gen-device-select"
                  onChange={(e) => setAiGenSerial(e.target.value)}
                  className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 text-xs text-[var(--text-primary)] focus:border-indigo-500 focus:outline-none"
                >
                  <option value="">不绑定真机（纯自然语言语义合成）</option>
                  {onlineRunnableDevices.map((dev) => (
                    <option key={dev.serial} value={dev.serial}>
                      {dev.alias || formatDeviceDisplayName(dev)} ({dev.serial})
                    </option>
                  ))}
                </select>
              </div>

              <div>
                <label className="block font-medium text-[var(--text-secondary)]">
                  自然语言测试需求描述
                </label>
                <textarea
                  rows={4}
                  value={aiGenPrompt}
                  onChange={(e) => setAiGenPrompt(e.target.value)}
                  placeholder="例如：打开 com.demo.shop 应用，在账号框输入 tester@aerotest.dev，点击立即登录按钮，等待 1500ms 后断言页面包含 欢迎回来 并截图"
                  aria-label="自然语言测试需求描述"
                  data-testid="ai-gen-prompt-input"
                  className="mt-1 w-full rounded-xl border border-subtle bg-canvas p-3 text-xs leading-relaxed text-[var(--text-primary)] focus:border-indigo-500 focus:outline-none"
                />
              </div>

              <div className="flex items-center justify-end gap-2 pt-1">
                <button
                  type="button"
                  onClick={() => setAiGenOpen(false)}
                  className="h-8 rounded-lg border border-subtle bg-canvas px-3 text-xs font-medium text-[var(--text-secondary)]"
                >
                  取消
                </button>
                <button
                  type="submit"
                  disabled={!aiGenPrompt.trim() || aiGenerating}
                  data-testid="confirm-ai-generate-btn"
                  className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 text-xs font-semibold text-white hover:bg-indigo-500 disabled:opacity-50"
                >
                  {aiGenerating ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <Sparkles className="h-3.5 w-3.5" />
                  )}
                  <span>立即生成并载入编排器</span>
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      <AIConfigModal
        open={aiConfigOpen}
        onClose={() => setAiConfigOpen(false)}
      />

      {/* Screenshot Lightbox Modal */}
      {previewImageSrc && (
        <div
          role="dialog"
          aria-modal="true"
          onClick={() => setPreviewImageSrc(null)}
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/80 p-6 backdrop-blur-sm"
        >
          <img
            src={previewImageSrc}
            alt="现场高清截图"
            className="max-h-[88vh] max-w-[88vw] rounded-2xl border border-slate-700 object-contain shadow-2xl"
          />
        </div>
      )}
    </main>
  );
};
