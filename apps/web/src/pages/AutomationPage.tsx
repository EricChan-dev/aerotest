import {
  type AIRunAnalysisResponse,
  type AuthUser,
  DEFAULT_PROJECT_ID,
  DEFAULT_PROJECT_NAME,
  effectiveDevicePlatform,
  isHarmonyOSDevice,
  type LocatorStrategy,
  type PopupWatcherRule,
  type Project,
  type SavedElement,
  type StepErrorPolicy,
  type StepType,
  type TestCase,
  type TestRun,
  type TestStep,
  type TestSuite,
  type TestSuiteRun,
} from "@aerotest/protocol";
import {
  AlertCircle,
  ArrowDown,
  ArrowUp,
  Bookmark,
  Bot,
  Check,
  CheckCircle2,
  Clock,
  Copy,
  CopyPlus,
  Download,
  ExternalLink,
  FileCheck2,
  FileCode2,
  FlaskConical,
  FolderOpen,
  Image as ImageIcon,
  Layers,
  Loader2,
  Play,
  Plus,
  RefreshCw,
  Save,
  Search,
  Settings2,
  ShieldCheck,
  Sparkles,
  Trash2,
  Upload,
  Webhook,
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
  cloneTestCase,
  createProject,
  createTestCase,
  createTestSuite,
  deleteElement,
  deleteProject,
  deleteTestCase,
  deleteTestSuite,
  exportProjectBundle,
  fetchSuiteRunHtmlReport,
  generateAICase,
  getSuiteRunHtmlReportUrl,
  getTestRun,
  importProjectBundle,
  listElements,
  listProjects,
  listTestCases,
  listTestRuns,
  listTestSuiteRuns,
  listTestSuites,
  runTestCase,
  runTestSuite,
  saveElement,
  updateProject,
  updateTestCase,
  updateTestSuite,
} from "../lib/api";
import { safeCopyText } from "../lib/clipboard";
import { useDeviceStore } from "../stores/deviceStore";
import { useWorkspaceStore } from "../stores/workspaceStore";

export interface AutomationPageProps {
  currentUser: AuthUser | null;
}

type SubViewTab = "cases" | "suites" | "elements" | "runs";

interface ProjectVarDraftRow {
  id: string;
  key: string;
  value: string;
}

const RECOMMENDED_POPUP_WATCHERS: ReadonlyArray<{
  name: string;
  matchText: string;
}> = [
  { name: "系统权限允许", matchText: "允许" },
  { name: "系统权限始终允许", matchText: "始终允许" },
  { name: "开屏广告跳过", matchText: "跳过" },
  { name: "引导提示确认", matchText: "我知道了" },
  { name: "iOS/英文权限允许", matchText: "Allow" },
  { name: "英文引导跳过", matchText: "Skip" },
];

const PRIORITY_BADGE_STYLES: Record<string, string> = {
  P0: "border-rose-500/40 bg-rose-500/15 text-rose-700 dark:text-rose-300",
  P1: "border-amber-500/40 bg-amber-500/15 text-amber-700 dark:text-amber-300",
  P2: "border-blue-500/40 bg-blue-500/15 text-blue-700 dark:text-blue-300",
  P3: "border-slate-500/35 bg-slate-500/15 text-[var(--text-secondary)]",
};

function resolveDefaultProjectId(list: Project[]): string {
  return (
    list.find((p) => p.id === DEFAULT_PROJECT_ID || p.id === "default")?.id ??
    list[0]?.id ??
    DEFAULT_PROJECT_ID
  );
}

function isSeededDefaultProjectId(id: string): boolean {
  return id === DEFAULT_PROJECT_ID || id === "default";
}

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

function triggerTextDownload(
  content: string,
  filename: string,
  mimeType: string
): void {
  if (
    typeof document === "undefined" ||
    typeof URL === "undefined" ||
    typeof URL.createObjectURL !== "function"
  ) {
    return;
  }
  const blob = new Blob([content], { type: mimeType });
  const objUrl = URL.createObjectURL(blob);
  try {
    const anchor = document.createElement("a");
    anchor.href = objUrl;
    anchor.download = filename;
    anchor.style.display = "none";
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
  } finally {
    if (typeof URL.revokeObjectURL === "function") {
      URL.revokeObjectURL(objUrl);
    }
  }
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
  const [suites, setSuites] = useState<TestSuite[]>([]);
  const [elements, setElements] = useState<SavedElement[]>([]);
  const [runs, setRuns] = useState<TestRun[]>([]);
  const [suiteRuns, setSuiteRuns] = useState<TestSuiteRun[]>([]);
  const [selectedRunDetail, setSelectedRunDetail] = useState<TestRun | null>(
    null
  );
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  // Case Inventory Filter State
  const [caseSearchQuery, setCaseSearchQuery] = useState("");
  const [casePriorityFilter, setCasePriorityFilter] = useState<string>("ALL");
  const [casePlatformFilter, setCasePlatformFilter] = useState<string>("ALL");

  // Case Editor State
  const [editingCaseId, setEditingCaseId] = useState<string | null>(null);
  const [editingCaseProjectId, setEditingCaseProjectId] = useState<string>("");
  const [caseName, setCaseName] = useState("新自动化用例");
  const [caseDesc, setCaseDesc] = useState("");
  const [casePlatform, setCasePlatform] = useState<string>("android");
  const [caseFolder, setCaseFolder] = useState<string>("");
  const [casePriority, setCasePriority] = useState<string>("P1");
  const [caseTagsInput, setCaseTagsInput] = useState<string>("");
  const [caseSteps, setCaseSteps] = useState<TestStep[]>(() => [
    createDefaultStep(1),
  ]);
  const [savingCase, setSavingCase] = useState(false);
  const [cloningCaseId, setCloningCaseId] = useState<string | null>(null);

  // Suite Editor State
  const [editingSuiteId, setEditingSuiteId] = useState<string | null>(null);
  const [editingSuiteProjectId, setEditingSuiteProjectId] =
    useState<string>("");
  const [suiteName, setSuiteName] = useState("");
  const [suiteDesc, setSuiteDesc] = useState("");
  const [suiteSetupCaseId, setSuiteSetupCaseId] = useState<string>("");
  const [suiteCaseIds, setSuiteCaseIds] = useState<string[]>([]);
  const [suiteTeardownCaseId, setSuiteTeardownCaseId] = useState<string>("");
  const [suiteWebhookToken, setSuiteWebhookToken] = useState<string>("");
  const [suitePickCaseId, setSuitePickCaseId] = useState<string>("");
  const [savingSuite, setSavingSuite] = useState(false);
  const [regeneratingToken, setRegeneratingToken] = useState(false);
  const [copiedWebhookOk, setCopiedWebhookOk] = useState(false);
  const [openingReportSuiteRunId, setOpeningReportSuiteRunId] = useState<
    string | null
  >(null);

  // Project Settings & YAML/JSON Import/Export Modal State
  const [projectModalOpen, setProjectModalOpen] = useState(false);
  const [settingsProjectId, setSettingsProjectId] =
    useState<string>(DEFAULT_PROJECT_ID);
  const [projEditName, setProjEditName] =
    useState<string>(DEFAULT_PROJECT_NAME);
  const [projEditDesc, setProjEditDesc] = useState("");
  const [projEditArchived, setProjEditArchived] = useState(false);
  const [projVarRows, setProjVarRows] = useState<ProjectVarDraftRow[]>([]);
  const [projWatchers, setProjWatchers] = useState<PopupWatcherRule[]>([]);
  const [savingProjSettings, setSavingProjSettings] = useState(false);
  const [exportingFormat, setExportingFormat] = useState<
    "yaml" | "json" | null
  >(null);
  const [importBundleText, setImportBundleText] = useState("");
  const [importBundleFormat, setImportBundleFormat] = useState<"yaml" | "json">(
    "yaml"
  );
  const [importOverrideName, setImportOverrideName] = useState("");
  const [importingBundle, setImportingBundle] = useState(false);
  const bundleFileInputRef = useRef<HTMLInputElement | null>(null);

  // Unified Matrix Run Modal State (supports running either a single TestCase or a full TestSuite)
  const [runModalCase, setRunModalCase] = useState<TestCase | null>(null);
  const [runModalSuite, setRunModalSuite] = useState<TestSuite | null>(null);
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
  const editingSuiteIdRef = useRef<string | null>(null);
  editingSuiteIdRef.current = editingSuiteId;

  const activeReportBlobUrlRef = useRef<string | null>(null);
  const reportBlobRevokeTimerRef = useRef<ReturnType<typeof setTimeout> | null>(
    null
  );

  const revokeActiveReportBlobUrl = useCallback(() => {
    if (reportBlobRevokeTimerRef.current !== null) {
      clearTimeout(reportBlobRevokeTimerRef.current);
      reportBlobRevokeTimerRef.current = null;
    }
    const prevUrl = activeReportBlobUrlRef.current;
    if (prevUrl) {
      activeReportBlobUrlRef.current = null;
      if (
        typeof URL !== "undefined" &&
        typeof URL.revokeObjectURL === "function"
      ) {
        URL.revokeObjectURL(prevUrl);
      }
    }
  }, []);

  useEffect(() => {
    return () => {
      revokeActiveReportBlobUrl();
    };
  }, [revokeActiveReportBlobUrl]);

  const resetEditorToBlank = useCallback(() => {
    setEditingCaseId(null);
    setEditingCaseProjectId("");
    setCaseName("新自动化用例");
    setCaseDesc("");
    setCasePlatform("android");
    setCaseFolder("");
    setCasePriority("P1");
    setCaseTagsInput("");
    setCaseSteps([createDefaultStep(1)]);
    setLastAiEngineBadge(null);
  }, []);

  const resetSuiteEditorToBlank = useCallback(() => {
    setEditingSuiteId(null);
    setEditingSuiteProjectId("");
    setSuiteName("");
    setSuiteDesc("");
    setSuiteSetupCaseId("");
    setSuiteCaseIds([]);
    setSuiteTeardownCaseId("");
    setSuiteWebhookToken("");
    setSuitePickCaseId("");
  }, []);

  const selectSuiteIntoEditor = useCallback((suite: TestSuite) => {
    setEditingSuiteId(suite.id);
    setEditingSuiteProjectId(suite.projectId || "");
    setSuiteName(suite.name);
    setSuiteDesc(suite.description || "");
    setSuiteSetupCaseId(suite.setupCaseId || "");
    setSuiteCaseIds(Array.isArray(suite.caseIds) ? [...suite.caseIds] : []);
    setSuiteTeardownCaseId(suite.teardownCaseId || "");
    setSuiteWebhookToken(suite.webhookToken || "");
    setNotice(null);
  }, []);

  const loadAll = useCallback(
    async (projFilter: string, isCancelled?: () => boolean) => {
      setLoading(true);
      setError(null);
      try {
        const [projList, caseList, elList, runList, suiteList, suiteRunList] =
          await Promise.all([
            listProjects(),
            listTestCases(projFilter || undefined),
            listElements(projFilter || undefined),
            listTestRuns({ limit: 50 }),
            listTestSuites(projFilter || undefined).catch(
              () => [] as TestSuite[]
            ),
            listTestSuiteRuns({
              projectId: projFilter || undefined,
              limit: 30,
            }).catch(() => [] as TestSuiteRun[]),
          ]);
        if (isCancelled?.()) {
          return;
        }
        setProjects(projList);
        setCases(caseList);
        setElements(elList);
        setRuns(runList);
        setSuites(suiteList);
        setSuiteRuns(suiteRunList);

        if (
          editingCaseIdRef.current &&
          !caseList.some((c) => c.id === editingCaseIdRef.current)
        ) {
          resetEditorToBlank();
        }
        if (
          editingSuiteIdRef.current &&
          !suiteList.some((s) => s.id === editingSuiteIdRef.current)
        ) {
          resetSuiteEditorToBlank();
        } else if (!editingSuiteIdRef.current && suiteList[0]) {
          selectSuiteIntoEditor(suiteList[0]);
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
    [resetEditorToBlank, resetSuiteEditorToBlank, selectSuiteIntoEditor]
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
      setSuites([]);
      setElements([]);
      setRuns([]);
      setSuiteRuns([]);
      setSelectedRunDetail(null);
      setAiRunAnalysisByRunId({});
      setAnalyzingRunId(null);
      setRunModalCase(null);
      setRunModalSuite(null);
      setPreviewImageSrc(null);
      setNotice(null);
      setError(null);
      resetEditorToBlank();
      resetSuiteEditorToBlank();
    }

    void loadAll(effectiveProjectId, () => cancelled);
    return () => {
      cancelled = true;
    };
  }, [
    selectedProjectId,
    activeWorkspaceId,
    loadAll,
    resetEditorToBlank,
    resetSuiteEditorToBlank,
  ]);

  const selectCaseIntoEditor = (tc: TestCase) => {
    setEditingCaseId(tc.id);
    setEditingCaseProjectId(tc.projectId || "");
    setCaseName(tc.name);
    setCaseDesc(tc.description || "");
    setCasePlatform(tc.platform || "android");
    setCaseFolder(tc.folder || "");
    setCasePriority(tc.priority || "");
    setCaseTagsInput(Array.isArray(tc.tags) ? tc.tags.join(", ") : "");
    setCaseSteps(
      tc.steps && tc.steps.length > 0
        ? tc.steps.map((s, idx) => ({ ...s, order: idx + 1 }))
        : [createDefaultStep(1)]
    );
    setNotice(null);
  };

  const handleStartNewCase = () => {
    setEditingCaseId(null);
    setEditingCaseProjectId("");
    setCaseName("");
    setCaseDesc("");
    setCasePlatform("android");
    setCaseFolder("");
    setCasePriority("P1");
    setCaseTagsInput("");
    setCaseSteps([createDefaultStep(1)]);
    setNotice(null);
  };

  // Live auto-refresh runs & suite runs every 1.8s when any run is RUNNING
  const hasRunningRuns = useMemo(
    () =>
      runs.some((r) => r.status === "RUNNING") ||
      suiteRuns.some((sr) => sr.status === "RUNNING") ||
      selectedRunDetail?.status === "RUNNING",
    [runs, suiteRuns, selectedRunDetail]
  );

  useEffect(() => {
    if (!hasRunningRuns) {
      return;
    }
    let cancelled = false;
    const timer = setInterval(() => {
      void Promise.all([
        listTestRuns({ limit: 50 }),
        listTestSuiteRuns({
          projectId: selectedProjectId || undefined,
          limit: 30,
        }).catch(() => [] as TestSuiteRun[]),
      ])
        .then(([nextRuns, nextSuiteRuns]) => {
          if (cancelled) {
            return;
          }
          setRuns(nextRuns);
          setSuiteRuns(nextSuiteRuns);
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
  }, [
    hasRunningRuns,
    selectedRunDetail?.id,
    selectedProjectId,
    activeWorkspaceId,
  ]);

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

  // --- Project Settings & YAML/JSON Import/Export Handlers ---

  const populateProjectSettingsForm = useCallback(
    (projId: string) => {
      const targetId = projId || resolveDefaultProjectId(projects);
      setSettingsProjectId(targetId);
      const found = projects.find((p) => p.id === targetId);
      setProjEditName(
        found?.name ||
          (isSeededDefaultProjectId(targetId) ? DEFAULT_PROJECT_NAME : targetId)
      );
      setProjEditDesc(found?.description || "");
      setProjEditArchived(Boolean(found?.archived));
      const varEntries = Object.entries(found?.variables ?? {});
      setProjVarRows(
        varEntries.map(([k, v], idx) => ({
          id: `pv_${idx}_${Date.now()}`,
          key: k,
          value: v,
        }))
      );
      setProjWatchers(
        Array.isArray(found?.popupWatchers)
          ? found!.popupWatchers!.map((w) => ({ ...w }))
          : []
      );
    },
    [projects]
  );

  const handleOpenProjectSettingsModal = () => {
    const targetId = selectedProjectId || resolveDefaultProjectId(projects);
    populateProjectSettingsForm(targetId);
    setProjectModalOpen(true);
  };

  const handleLoadRecommendedWatchers = () => {
    setProjWatchers((prev) => {
      const existingTexts = new Set(
        prev.map((w) => w.matchText.trim().toLowerCase())
      );
      const next = [...prev];
      for (const item of RECOMMENDED_POPUP_WATCHERS) {
        if (!existingTexts.has(item.matchText.toLowerCase())) {
          existingTexts.add(item.matchText.toLowerCase());
          next.push({
            id: `pw_${Date.now()}_${next.length}`,
            name: item.name,
            matchText: item.matchText,
            action: "click",
            enabled: true,
          });
        }
      }
      return next;
    });
  };

  const handleSaveProjectSettings = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!projEditName.trim() || savingProjSettings) {
      return;
    }
    setSavingProjSettings(true);
    setError(null);
    try {
      const varsMap: Record<string, string> = {};
      for (const row of projVarRows) {
        const k = row.key.trim();
        if (k) {
          varsMap[k] = row.value;
        }
      }
      const cleanedWatchers = projWatchers
        .filter((w) => w.matchText.trim().length > 0)
        .map((w) => ({
          ...w,
          name: w.name.trim() || w.matchText.trim(),
          matchText: w.matchText.trim(),
        }));

      const updated = await updateProject(settingsProjectId, {
        name: projEditName.trim(),
        description: projEditDesc.trim(),
        variables: varsMap,
        popupWatchers: cleanedWatchers,
        archived: projEditArchived,
      });

      setProjects((prev) => {
        const exists = prev.some((p) => p.id === updated.id);
        return exists
          ? prev.map((p) => (p.id === updated.id ? updated : p))
          : [...prev, updated];
      });
      setNotice(
        `工程「${updated.name}」配置已保存（环境变量 ${Object.keys(varsMap).length} 项 · 弹窗守护 ${cleanedWatchers.length} 条）`
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存工程设置失败");
    } finally {
      setSavingProjSettings(false);
    }
  };

  const handleDeleteCurrentProject = async () => {
    if (isSeededDefaultProjectId(settingsProjectId) || savingProjSettings) {
      return;
    }
    setSavingProjSettings(true);
    setError(null);
    try {
      await deleteProject(settingsProjectId);
      setProjects((prev) => prev.filter((p) => p.id !== settingsProjectId));
      if (selectedProjectId === settingsProjectId) {
        setSelectedProjectId("");
      }
      setProjectModalOpen(false);
      setNotice(`已删除项目 ${settingsProjectId}`);
      void loadAll("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "删除项目失败");
    } finally {
      setSavingProjSettings(false);
    }
  };

  const handleExportProject = async (format: "yaml" | "json") => {
    if (exportingFormat) {
      return;
    }
    setExportingFormat(format);
    setError(null);
    try {
      const content = await exportProjectBundle(settingsProjectId, format);
      const ext = format === "json" ? "json" : "yaml";
      const mime =
        format === "json"
          ? "application/json;charset=utf-8"
          : "application/x-yaml;charset=utf-8";
      triggerTextDownload(content, `${settingsProjectId}-bundle.${ext}`, mime);
      setImportBundleText(content);
      setImportBundleFormat(format);
      setNotice(
        `已导出 ${settingsProjectId} ${format.toUpperCase()} 工程包`
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : "导出工程包失败");
    } finally {
      setExportingFormat(null);
    }
  };

  const handleImportBundleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const raw = importBundleText.trim();
    if (!raw || importingBundle) {
      return;
    }
    setImportingBundle(true);
    setError(null);
    try {
      const autoFmt: "yaml" | "json" = raw.startsWith("{")
        ? "json"
        : importBundleFormat;
      const imported = await importProjectBundle(
        raw,
        autoFmt,
        importOverrideName.trim() || undefined
      );
      setProjectModalOpen(false);
      setImportBundleText("");
      setImportOverrideName("");
      setSelectedProjectId(imported.project.id);
      await loadAll(imported.project.id);
      setNotice(
        `已成功导入工程「${imported.project.name}」（用例 ${imported.cases?.length ?? 0} 条 · 套件 ${imported.suites?.length ?? 0} 个 · 元素 ${imported.elements?.length ?? 0} 项）`
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : "导入工程包失败");
    } finally {
      setImportingBundle(false);
    }
  };

  // --- Case & Step Orchestration Handlers ---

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
      const parsedTags = caseTagsInput
        .split(/[,，]/)
        .map((t) => t.trim())
        .filter(Boolean);
      const existingCaseProjId = editingCaseId
        ? cases.find((c) => c.id === editingCaseId)?.projectId ||
          editingCaseProjectId
        : "";
      const targetCaseProjId = editingCaseId
        ? existingCaseProjId ||
          selectedProjectId ||
          resolveDefaultProjectId(projects)
        : selectedProjectId || resolveDefaultProjectId(projects);
      const payload = {
        projectId: targetCaseProjId,
        name: trimmed,
        description: caseDesc.trim(),
        platform: casePlatform,
        folder: caseFolder.trim() || undefined,
        priority: casePriority || undefined,
        tags: parsedTags.length > 0 ? parsedTags : undefined,
        steps: normalizeStepsForSave(caseSteps),
      };
      const saved = editingCaseId
        ? await updateTestCase(editingCaseId, payload)
        : await createTestCase(payload);

      setEditingCaseId(saved.id);
      setEditingCaseProjectId(saved.projectId || targetCaseProjId);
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

  const handleCloneCase = async (id: string) => {
    if (cloningCaseId) {
      return;
    }
    setCloningCaseId(id);
    setError(null);
    try {
      const cloned = await cloneTestCase(id);
      setCases((prev) => [cloned, ...prev]);
      selectCaseIntoEditor(cloned);
      setNotice(`已克隆生成新用例「${cloned.name}」`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "克隆测试用例失败");
    } finally {
      setCloningCaseId(null);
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

  // --- Test Suites Handlers ---

  const handleSaveSuite = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = suiteName.trim();
    if (!trimmed) {
      setError("请输入测试套件名称");
      return;
    }
    if (suiteCaseIds.length === 0) {
      setError("请至少添加 1 条业务用例到测试套件");
      return;
    }
    setSavingSuite(true);
    setError(null);
    setNotice(null);
    try {
      const existingSuiteProjId = editingSuiteId
        ? suites.find((s) => s.id === editingSuiteId)?.projectId ||
          editingSuiteProjectId
        : "";
      const targetSuiteProjId = editingSuiteId
        ? existingSuiteProjId ||
          selectedProjectId ||
          resolveDefaultProjectId(projects)
        : selectedProjectId || resolveDefaultProjectId(projects);
      const payload = {
        projectId: targetSuiteProjId,
        name: trimmed,
        description: suiteDesc.trim(),
        setupCaseId: suiteSetupCaseId || undefined,
        caseIds: suiteCaseIds,
        teardownCaseId: suiteTeardownCaseId || undefined,
      };
      const saved = editingSuiteId
        ? await updateTestSuite(editingSuiteId, payload, false)
        : await createTestSuite(payload);

      selectSuiteIntoEditor(saved);
      setSuites((prev) => {
        const exists = prev.some((s) => s.id === saved.id);
        return exists
          ? prev.map((s) => (s.id === saved.id ? saved : s))
          : [saved, ...prev];
      });
      setNotice(`测试套件「${saved.name}」已保存`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存测试套件失败");
    } finally {
      setSavingSuite(false);
    }
  };

  const handleRegenerateSuiteWebhookToken = async () => {
    if (!editingSuiteId || regeneratingToken) {
      return;
    }
    setRegeneratingToken(true);
    setError(null);
    try {
      const existingSuiteProjId =
        suites.find((s) => s.id === editingSuiteId)?.projectId ||
        editingSuiteProjectId;
      const targetSuiteProjId =
        existingSuiteProjId ||
        selectedProjectId ||
        resolveDefaultProjectId(projects);
      const updated = await updateTestSuite(
        editingSuiteId,
        {
          projectId: targetSuiteProjId,
          name: suiteName.trim() || "测试套件",
          description: suiteDesc.trim(),
          setupCaseId: suiteSetupCaseId || undefined,
          caseIds: suiteCaseIds,
          teardownCaseId: suiteTeardownCaseId || undefined,
        },
        true
      );
      selectSuiteIntoEditor(updated);
      setSuites((prev) =>
        prev.map((s) => (s.id === updated.id ? updated : s))
      );
      setNotice("已重新生成 CI Webhook 触发密钥");
    } catch (err) {
      setError(err instanceof Error ? err.message : "重置 Webhook 密钥失败");
    } finally {
      setRegeneratingToken(false);
    }
  };

  const handleDeleteSuite = async (id: string) => {
    setError(null);
    try {
      await deleteTestSuite(id);
      setSuites((prev) => prev.filter((s) => s.id !== id));
      if (editingSuiteId === id) {
        resetSuiteEditorToBlank();
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "删除测试套件失败");
    }
  };

  const webhookCurlCommand = useMemo(() => {
    if (!editingSuiteId) {
      return "";
    }
    const origin =
      typeof window !== "undefined" && window.location?.origin
        ? window.location.origin
        : "http://127.0.0.1:8080";
    const tokenPart = suiteWebhookToken
      ? `?token=${encodeURIComponent(suiteWebhookToken)}`
      : "";
    return `curl -X POST "${origin}/api/v1/webhooks/suites/${editingSuiteId}/trigger${tokenPart}"`;
  }, [editingSuiteId, suiteWebhookToken]);

  const handleCopyWebhookCurl = async () => {
    if (!webhookCurlCommand) {
      return;
    }
    const ok = await safeCopyText(webhookCurlCommand);
    if (ok) {
      setCopiedWebhookOk(true);
      setTimeout(() => setCopiedWebhookOk(false), 1600);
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
      (d) => effectiveDevicePlatform(d) === (casePlatform || "android")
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
        projectId: selectedProjectId || resolveDefaultProjectId(projects),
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
    setRunModalSuite(null);
    setRunModalCase(tc);
    const matching = onlineRunnableDevices
      .filter((d) => {
        if (!tc.platform) {
          return true;
        }
        if (tc.platform === "harmonyos") {
          return isHarmonyOSDevice(d);
        }
        return effectiveDevicePlatform(d) === tc.platform;
      })
      .map((d) => d.serial);
    setSelectedRunSerials(
      matching.length > 0
        ? [matching[0]!]
        : onlineRunnableDevices[0]
          ? [onlineRunnableDevices[0].serial]
          : []
    );
  };

  const openSuiteRunMatrixModal = (suite: TestSuite) => {
    setRunModalCase(null);
    setRunModalSuite(suite);
    setSelectedRunSerials(
      onlineRunnableDevices.length > 0
        ? onlineRunnableDevices.map((d) => d.serial)
        : []
    );
  };

  const handleLaunchMatrixRun = async () => {
    if (
      (!runModalCase && !runModalSuite) ||
      selectedRunSerials.length === 0 ||
      launchingRun
    ) {
      return;
    }
    setLaunchingRun(true);
    setError(null);
    try {
      if (runModalSuite) {
        const suiteRun = await runTestSuite(
          runModalSuite.id,
          selectedRunSerials
        );
        setRunModalSuite(null);
        setSuiteRuns((prev) => [
          suiteRun,
          ...prev.filter((sr) => sr.id !== suiteRun.id),
        ]);
        const [allRuns, allSuiteRuns] = await Promise.all([
          listTestRuns({ limit: 50 }),
          listTestSuiteRuns({
            projectId: selectedProjectId || undefined,
            limit: 30,
          }).catch(() => [suiteRun]),
        ]);
        setRuns(allRuns);
        setSuiteRuns(
          allSuiteRuns.some((sr) => sr.id === suiteRun.id)
            ? allSuiteRuns
            : [suiteRun, ...allSuiteRuns]
        );
        if (allRuns[0]) {
          await handleSelectRun(allRuns[0]);
        }
        setSubView("runs");
        setNotice(
          `测试套件「${suiteRun.suiteName}」已在 ${selectedRunSerials.length} 台真机启动并发回归`
        );
      } else if (runModalCase) {
        const launched = await runTestCase(
          runModalCase.id,
          selectedRunSerials
        );
        setRunModalCase(null);
        const allRuns = await listTestRuns({ limit: 50 });
        setRuns(allRuns);
        const firstRun = launched[0] ?? allRuns[0] ?? null;
        if (firstRun) {
          await handleSelectRun(firstRun);
        }
        setSubView("runs");
      }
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
        projectId: selectedProjectId || resolveDefaultProjectId(projects),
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

  const handleOpenSuiteHtmlReport = async (
    e: React.MouseEvent<HTMLAnchorElement>,
    sr: TestSuiteRun
  ) => {
    e.preventDefault();
    if (openingReportSuiteRunId === sr.id) {
      return;
    }
    setOpeningReportSuiteRunId(sr.id);
    setError(null);
    try {
      const html = await fetchSuiteRunHtmlReport(sr.id);
      if (
        typeof URL === "undefined" ||
        typeof URL.createObjectURL !== "function"
      ) {
        return;
      }
      revokeActiveReportBlobUrl();
      const blob = new Blob([html], { type: "text/html;charset=utf-8" });
      const blobUrl = URL.createObjectURL(blob);
      activeReportBlobUrlRef.current = blobUrl;

      let openedWindow: Window | null = null;
      if (typeof window !== "undefined" && typeof window.open === "function") {
        try {
          openedWindow = window.open(blobUrl, "_blank");
          if (openedWindow) {
            try {
              openedWindow.opener = null;
            } catch {
              // Ignore cross-origin opener assignment errors
            }
          }
        } catch {
          openedWindow = null;
        }
      }
      if (!openedWindow && typeof document !== "undefined") {
        const anchor = document.createElement("a");
        anchor.href = blobUrl;
        anchor.download = `aerotest-suite-report-${sr.id}.html`;
        anchor.style.display = "none";
        document.body.appendChild(anchor);
        anchor.click();
        anchor.remove();
      }
      reportBlobRevokeTimerRef.current = setTimeout(() => {
        reportBlobRevokeTimerRef.current = null;
        if (activeReportBlobUrlRef.current === blobUrl) {
          activeReportBlobUrlRef.current = null;
          if (typeof URL.revokeObjectURL === "function") {
            URL.revokeObjectURL(blobUrl);
          }
        }
      }, 60_000);
    } catch (err) {
      setError(
        err instanceof Error ? err.message : "加载套件 HTML 矩阵报告失败"
      );
    } finally {
      setOpeningReportSuiteRunId(null);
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

  const filteredCases = useMemo(() => {
    const q = caseSearchQuery.trim().toLowerCase();
    return cases.filter((tc) => {
      const plat = (tc.platform || "android").toLowerCase();
      if (casePlatformFilter !== "ALL" && plat !== casePlatformFilter) {
        return false;
      }
      if (casePriorityFilter !== "ALL") {
        if ((tc.priority || "").toUpperCase() !== casePriorityFilter) {
          return false;
        }
      }
      if (!q) {
        return true;
      }
      const hay = [
        tc.name,
        tc.description,
        tc.folder ?? "",
        tc.priority ?? "",
        ...(tc.tags ?? []),
      ]
        .join(" ")
        .toLowerCase();
      return hay.includes(q);
    });
  }, [cases, caseSearchQuery, casePriorityFilter, casePlatformFilter]);

  const filteredElements = useMemo(
    () =>
      elements.filter(
        (el) => elPlatformFilter === "ALL" || el.platform === elPlatformFilter
      ),
    [elements, elPlatformFilter]
  );

  const casesMapById = useMemo(() => {
    const m = new Map<string, TestCase>();
    for (const tc of cases) {
      m.set(tc.id, tc);
    }
    return m;
  }, [cases]);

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

  const activeMatrixTitle = runModalSuite
    ? `套件多机并发回归 · ${runModalSuite.name}`
    : runModalCase
      ? `选择真机并发执行 · ${runModalCase.name}`
      : "";

  return (
    <main
      data-testid="automation-page"
      className="mx-auto max-w-[1920px] space-y-4 px-5 py-5"
    >
      {/* Top Workspace Sub-Navigation & Project Engineering Bar */}
      <section className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-subtle bg-surface px-4 py-3 shadow-sm">
        <div className="flex flex-wrap items-center gap-3">
          <div
            role="tablist"
            aria-label="自动化中心子视图"
            className="inline-flex flex-wrap items-center rounded-lg border border-subtle bg-canvas p-0.5"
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
              <span>用例库</span>
              <span className="rounded bg-slate-500/10 px-1.5 py-0.2 font-mono text-[10px] tabular-nums">
                {cases.length}
              </span>
            </button>

            <button
              type="button"
              role="tab"
              aria-selected={subView === "suites"}
              data-testid="automation-tab-suites"
              onClick={() => setSubView("suites")}
              className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-semibold transition-all ${
                subView === "suites"
                  ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                  : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
              }`}
            >
              <Layers className="h-3.5 w-3.5" />
              <span>测试套件</span>
              <span className="rounded bg-slate-500/10 px-1.5 py-0.2 font-mono text-[10px] tabular-nums">
                {suites.length}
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
              <span className="rounded bg-slate-500/10 px-1.5 py-0.2 font-mono text-[10px] tabular-nums">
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
              <span>执行报告</span>
              <span className="rounded bg-slate-500/10 px-1.5 py-0.2 font-mono text-[10px] tabular-nums">
                {suiteRuns.length + runs.length}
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

          <form
            onSubmit={handleCreateProject}
            className="flex items-center gap-1.5"
          >
            <input
              type="text"
              value={newProjName}
              onChange={(e) => setNewProjName(e.target.value)}
              placeholder="新建项目名称..."
              className="h-8 w-32 rounded-lg border border-subtle bg-canvas px-2.5 text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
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
            onClick={handleOpenProjectSettingsModal}
            data-testid="open-project-settings-btn"
            className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-cyan-500/40 bg-cyan-500/10 px-2.5 text-xs font-semibold text-cyan-700 transition-colors hover:bg-cyan-500/20 dark:text-cyan-300"
          >
            <FileCode2 className="h-3.5 w-3.5" />
            <span>工程设置 &amp; YAML</span>
          </button>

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
        <div className="flex items-center justify-between gap-2 rounded-xl border border-emerald-500/35 bg-emerald-500/10 px-4 py-2.5 text-xs font-medium text-emerald-700 dark:text-emerald-300">
          <div className="flex items-center gap-2">
            <CheckCircle2 className="h-4 w-4 shrink-0" />
            <span>{notice}</span>
          </div>
          <button
            type="button"
            onClick={() => setNotice(null)}
            className="rounded p-0.5 hover:bg-emerald-500/15"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {/* SUB-VIEW 1: Test Cases & Visual Step Orchestration */}
      {subView === "cases" && (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
          {/* Left: Cases Inventory & Multi-Dimension Filters */}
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

            {/* Filter Bar: Keyword/Folder + Priority (P0-P3) + Platform */}
            <div className="space-y-2 rounded-xl border border-subtle bg-canvas/50 p-2.5 text-xs">
              <div className="relative flex items-center">
                <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-[var(--text-muted)]" />
                <input
                  type="text"
                  value={caseSearchQuery}
                  onChange={(e) => setCaseSearchQuery(e.target.value)}
                  placeholder="搜索用例名、目录分组或标签..."
                  aria-label="搜索测试用例"
                  data-testid="case-filter-search-input"
                  className="h-7 w-full rounded-lg border border-subtle bg-surface pl-8 pr-7 text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                />
                {caseSearchQuery && (
                  <button
                    type="button"
                    onClick={() => setCaseSearchQuery("")}
                    className="absolute right-2 text-[var(--text-muted)] hover:text-[var(--text-primary)]"
                  >
                    <X className="h-3 w-3" />
                  </button>
                )}
              </div>

              <div className="flex flex-wrap items-center justify-between gap-2">
                <div
                  role="group"
                  aria-label="优先级筛选"
                  className="inline-flex items-center rounded-lg border border-subtle bg-surface p-0.5 text-[11px]"
                >
                  {(["ALL", "P0", "P1", "P2", "P3"] as const).map((prio) => (
                    <button
                      key={prio}
                      type="button"
                      data-testid={`case-filter-priority-${prio}`}
                      onClick={() => setCasePriorityFilter(prio)}
                      className={`rounded-md px-2 py-0.5 font-mono font-semibold transition-colors ${
                        casePriorityFilter === prio
                          ? "bg-blue-600 text-white"
                          : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                      }`}
                    >
                      {prio === "ALL" ? "全部" : prio}
                    </button>
                  ))}
                </div>

                <select
                  value={casePlatformFilter}
                  aria-label="用例平台筛选"
                  data-testid="case-filter-platform-select"
                  onChange={(e) => setCasePlatformFilter(e.target.value)}
                  className="h-7 rounded-lg border border-subtle bg-surface px-2 text-[11px] text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                >
                  <option value="ALL">全部平台</option>
                  <option value="android">Android</option>
                  <option value="ios">iOS</option>
                  <option value="harmonyos">HarmonyOS</option>
                </select>
              </div>
            </div>

            {filteredCases.length === 0 ? (
              <div className="rounded-xl border border-dashed border-subtle bg-canvas/40 px-4 py-10 text-center text-xs text-[var(--text-muted)]">
                {cases.length === 0
                  ? "当前暂无测试用例，可在右侧可视化编排创建，或在远控工作台开启「语义录制」一键生成。"
                  : "没有匹配当前目录、优先级或平台筛选条件的测试用例。"}
              </div>
            ) : (
              <div className="max-h-[680px] space-y-2 overflow-y-auto pr-0.5">
                {filteredCases.map((tc) => {
                  const selected = editingCaseId === tc.id;
                  const prio = (tc.priority || "").toUpperCase();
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
                          <div className="flex flex-wrap items-center gap-1.5">
                            {prio && (
                              <span
                                className={`shrink-0 rounded border px-1.5 py-0.2 font-mono text-[10px] font-bold ${
                                  PRIORITY_BADGE_STYLES[prio] ??
                                  PRIORITY_BADGE_STYLES.P3
                                }`}
                              >
                                {prio}
                              </span>
                            )}
                            <span className="truncate text-xs font-semibold text-[var(--text-primary)]">
                              {tc.name}
                            </span>
                            <span
                              className={`shrink-0 rounded px-1.5 py-0.5 font-mono text-[10px] uppercase ${
                                tc.platform === "harmonyos"
                                  ? "bg-cyan-500/15 text-cyan-700 dark:text-cyan-300"
                                  : "bg-slate-500/15 text-[var(--text-secondary)]"
                              }`}
                            >
                              {tc.platform || "android"}
                            </span>
                          </div>

                          {tc.folder && (
                            <div className="mt-1 inline-flex items-center gap-1 rounded bg-slate-500/10 px-1.5 py-0.5 font-mono text-[10px] text-[var(--text-secondary)]">
                              <FolderOpen className="h-2.5 w-2.5" />
                              <span>{tc.folder}</span>
                            </div>
                          )}

                          {tc.tags && tc.tags.length > 0 && (
                            <div className="mt-1 flex flex-wrap items-center gap-1">
                              {tc.tags.map((tag) => (
                                <span
                                  key={tag}
                                  className="rounded bg-indigo-500/10 px-1.5 py-0.2 text-[10px] text-indigo-700 dark:text-indigo-300"
                                >
                                  #{tag}
                                </span>
                              ))}
                            </div>
                          )}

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
                            disabled={cloningCaseId === tc.id}
                            onClick={() => void handleCloneCase(tc.id)}
                            data-testid={`clone-case-btn-${tc.id}`}
                            title="克隆此用例副本"
                            className="inline-flex h-7 items-center gap-1 rounded-lg border border-subtle bg-surface px-2 text-[11px] font-medium text-[var(--text-secondary)] hover:border-blue-500/40 hover:text-blue-600 dark:hover:text-blue-400 disabled:opacity-50"
                          >
                            <CopyPlus className="h-3 w-3" />
                            <span>克隆</span>
                          </button>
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
                <div className="flex flex-wrap items-center gap-2">
                  {editingCaseId && (
                    <>
                      <button
                        type="button"
                        disabled={cloningCaseId === editingCaseId}
                        onClick={() => void handleCloneCase(editingCaseId)}
                        data-testid="editor-clone-case-btn"
                        className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-subtle bg-canvas px-3 text-xs font-medium text-[var(--text-secondary)] hover:border-blue-500/40 hover:text-[var(--text-primary)] disabled:opacity-50"
                      >
                        <CopyPlus className="h-3.5 w-3.5" />
                        <span>克隆</span>
                      </button>
                      <button
                        type="button"
                        onClick={() => {
                          const found = cases.find(
                            (c) => c.id === editingCaseId
                          );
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
                    </>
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

              <div className="grid grid-cols-1 gap-3 md:grid-cols-4">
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
                    data-testid="case-editor-platform-select"
                    onChange={(e) => setCasePlatform(e.target.value)}
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                  >
                    <option value="android">Android</option>
                    <option value="ios">iOS (WDA)</option>
                    <option value="harmonyos">HarmonyOS NEXT (HDC)</option>
                  </select>
                </div>
                <div>
                  <label className="block text-xs font-medium text-[var(--text-secondary)]">
                    优先级 (Priority)
                  </label>
                  <select
                    value={casePriority}
                    aria-label="用例优先级"
                    data-testid="case-editor-priority-select"
                    onChange={(e) => setCasePriority(e.target.value)}
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 font-mono text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                  >
                    <option value="">未分级</option>
                    <option value="P0">P0 · 核心阻断</option>
                    <option value="P1">P1 · 主干回归</option>
                    <option value="P2">P2 · 常规功能</option>
                    <option value="P3">P3 · 边缘长尾</option>
                  </select>
                </div>
              </div>

              <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
                <div>
                  <label className="block text-xs font-medium text-[var(--text-secondary)]">
                    目录分组 (Folder)
                  </label>
                  <input
                    type="text"
                    value={caseFolder}
                    onChange={(e) => setCaseFolder(e.target.value)}
                    placeholder="如：核心链路/登录认证"
                    aria-label="目录分组"
                    data-testid="case-editor-folder-input"
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-3 text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium text-[var(--text-secondary)]">
                    标签 (Tags，逗号分隔)
                  </label>
                  <input
                    type="text"
                    value={caseTagsInput}
                    onChange={(e) => setCaseTagsInput(e.target.value)}
                    placeholder="如：冒烟, 三端通用, 支付"
                    aria-label="用例标签"
                    data-testid="case-editor-tags-input"
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-3 text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium text-[var(--text-secondary)]">
                    用例说明 (可选)
                  </label>
                  <input
                    type="text"
                    value={caseDesc}
                    onChange={(e) => setCaseDesc(e.target.value)}
                    placeholder="描述业务断言或 ${var} 变量约定..."
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-3 text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                  />
                </div>
              </div>

              {/* Step List Builder */}
              <div className="space-y-2.5">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-semibold text-[var(--text-primary)]">
                    步骤编排流 ({caseSteps.length} 步 · 支持变量提取{" "}
                    <code className="font-mono text-[11px] text-cyan-600 dark:text-cyan-400">
                      {"${var}"}
                    </code>
                    、条件防弹窗与公共子用例嵌套)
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
                            data-testid={`step-type-select-${idx}`}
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
                            placeholder="输入定位符 (支持 ${var} 变量，如 btn_login / 立即登录)..."
                            data-testid={`step-selector-input-${idx}`}
                            className="h-7 rounded-lg border border-subtle bg-surface px-2.5 font-mono text-[11px] text-[var(--text-primary)] md:col-span-6"
                          />
                        </div>
                      )}

                      {step.type === "extractText" && (
                        <div className="grid grid-cols-1 gap-2 md:grid-cols-2">
                          <div>
                            <label className="block text-[11px] text-[var(--text-muted)]">
                              保存变量名 (saveAs · 后续步骤用 {"${var}"} 引用)
                            </label>
                            <input
                              type="text"
                              value={step.saveAs || ""}
                              onChange={(e) =>
                                updateEditorStep(idx, {
                                  saveAs: e.target.value,
                                })
                              }
                              placeholder="如 orderId 或 verifyCode"
                              data-testid={`step-saveas-input-${idx}`}
                              className="mt-0.5 h-7 w-full rounded-lg border border-subtle bg-surface px-2.5 font-mono text-xs text-[var(--text-primary)]"
                            />
                          </div>
                          <div>
                            <label className="block text-[11px] text-[var(--text-muted)]">
                              正则提取子串 (extractPattern · 可选)
                            </label>
                            <input
                              type="text"
                              value={step.extractPattern || ""}
                              onChange={(e) =>
                                updateEditorStep(idx, {
                                  extractPattern: e.target.value,
                                })
                              }
                              placeholder="如 (\d+) 提取纯数字订单号"
                              data-testid={`step-pattern-input-${idx}`}
                              className="mt-0.5 h-7 w-full rounded-lg border border-subtle bg-surface px-2.5 font-mono text-xs text-[var(--text-primary)]"
                            />
                          </div>
                        </div>
                      )}

                      {step.type === "ifExistsTap" && (
                        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-cyan-500/25 bg-cyan-500/8 px-2.5 py-1.5 text-[11px] text-cyan-800 dark:text-cyan-200">
                          <span>
                            可选条件点击：超时内命中控件则自动点击，未出现则静默通过不报错（专治随机广告/青少年模式弹窗）
                          </span>
                          <label className="inline-flex items-center gap-1.5 font-mono">
                            <span>探测超时(ms):</span>
                            <input
                              type="number"
                              min={300}
                              max={15000}
                              value={step.timeoutMs ?? 2500}
                              onChange={(e) =>
                                updateEditorStep(idx, {
                                  timeoutMs:
                                    Number.parseInt(
                                      e.target.value || "2500",
                                      10
                                    ) || 2500,
                                })
                              }
                              className="h-6 w-20 rounded border border-subtle bg-surface px-1.5 text-right text-[var(--text-primary)]"
                            />
                          </label>
                        </div>
                      )}

                      {step.type === "includeCase" && (
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="text-[11px] font-medium text-[var(--text-secondary)]">
                            引用公共子用例 (最大嵌套 3 层防环):
                          </span>
                          <select
                            value={step.refCaseId || ""}
                            aria-label={`编排步骤 ${idx + 1} 引用公共子用例`}
                            data-testid={`step-refcase-select-${idx}`}
                            onChange={(e) => {
                              const pickedId = e.target.value;
                              const refTc = cases.find(
                                (c) => c.id === pickedId
                              );
                              updateEditorStep(idx, {
                                refCaseId: pickedId || undefined,
                                name: refTc
                                  ? `嵌套子用例 · ${refTc.name}`
                                  : step.name,
                              });
                            }}
                            className="h-7 min-w-[240px] flex-1 rounded-lg border border-subtle bg-surface px-2.5 text-xs text-[var(--text-primary)]"
                          >
                            <option value="">请选择要复用的项目子用例...</option>
                            {cases
                              .filter((c) => c.id !== editingCaseId)
                              .map((c) => (
                                <option key={c.id} value={c.id}>
                                  {c.folder ? `[${c.folder}] ` : ""}
                                  {c.name} ({c.steps?.length || 0} 步)
                                </option>
                              ))}
                          </select>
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
                              ? "输入断言期望包含的文本 (支持 ${var} 变量)..."
                              : "输入需注入的文本内容 (支持 ${var} 变量)..."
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
                          placeholder="输入 Android packageName / HarmonyOS bundleName / iOS bundleId (支持 ${APP_PKG})..."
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

      {/* SUB-VIEW 2: Enterprise Test Suites & CI Webhook Orchestration */}
      {subView === "suites" && (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
          {/* Left: Suites List */}
          <section className="space-y-3 rounded-xl border border-subtle bg-surface p-4 shadow-sm lg:col-span-4">
            <div className="flex items-center justify-between">
              <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                测试套件列表
              </h2>
              <button
                type="button"
                onClick={resetSuiteEditorToBlank}
                data-testid="new-suite-btn"
                className="inline-flex h-7 items-center gap-1 rounded-lg bg-blue-600 px-2.5 text-xs font-semibold text-white hover:bg-blue-500"
              >
                <Plus className="h-3.5 w-3.5" />
                <span>新建套件</span>
              </button>
            </div>

            {suites.length === 0 ? (
              <div className="rounded-xl border border-dashed border-subtle bg-canvas/40 px-4 py-10 text-center text-xs text-[var(--text-muted)]">
                暂无测试套件。可在右侧将「全局前置登录 + 多条核心业务用例 + 后置清理」组装成标准冒烟/回归套件，并一键生成 CI Webhook 流水线触发命令。
              </div>
            ) : (
              <div className="space-y-2">
                {suites.map((suite) => {
                  const selected = editingSuiteId === suite.id;
                  return (
                    <div
                      key={suite.id}
                      onClick={() => selectSuiteIntoEditor(suite)}
                      className={`cursor-pointer rounded-xl border p-3 transition-colors ${
                        selected
                          ? "border-blue-500 bg-blue-500/10"
                          : "border-subtle bg-canvas/45 hover:border-blue-500/40"
                      }`}
                    >
                      <div className="flex items-start justify-between gap-2">
                        <div className="min-w-0 flex-1">
                          <div className="truncate text-xs font-semibold text-[var(--text-primary)]">
                            {suite.name}
                          </div>
                          {suite.description && (
                            <p className="mt-1 truncate text-[11px] text-[var(--text-muted)]">
                              {suite.description}
                            </p>
                          )}
                          <div className="mt-1.5 flex flex-wrap items-center gap-1.5 font-mono text-[10px] text-[var(--text-secondary)]">
                            <span>{suite.caseIds?.length || 0} 条业务用例</span>
                            {suite.setupCaseId && (
                              <span className="rounded bg-blue-500/10 px-1.5 py-0.2 text-blue-600 dark:text-blue-400">
                                +Setup
                              </span>
                            )}
                            {suite.teardownCaseId && (
                              <span className="rounded bg-amber-500/10 px-1.5 py-0.2 text-amber-600 dark:text-amber-400">
                                +Teardown
                              </span>
                            )}
                          </div>
                        </div>

                        <div
                          className="flex shrink-0 items-center gap-1"
                          onClick={(e) => e.stopPropagation()}
                        >
                          <button
                            type="button"
                            onClick={() => openSuiteRunMatrixModal(suite)}
                            data-testid={`open-suite-run-modal-${suite.id}`}
                            className="inline-flex h-7 items-center gap-1 rounded-lg bg-emerald-600 px-2.5 text-[11px] font-semibold text-white hover:bg-emerald-500"
                          >
                            <Play className="h-3 w-3" />
                            <span>执行套件</span>
                          </button>
                          <button
                            type="button"
                            aria-label={`删除套件 ${suite.name}`}
                            onClick={() => void handleDeleteSuite(suite.id)}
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

          {/* Right: Suite Composer & CI Webhook Trigger Card */}
          <section className="space-y-4 rounded-xl border border-subtle bg-surface p-4 shadow-sm lg:col-span-8">
            <form onSubmit={handleSaveSuite} className="space-y-4 text-xs">
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-subtle pb-3">
                <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                  {editingSuiteId
                    ? `编辑测试套件 · ${suiteName || editingSuiteId}`
                    : "新建测试套件 (Setup / 业务序列 / Teardown)"}
                </h2>
                <div className="flex items-center gap-2">
                  {editingSuiteId && (
                    <button
                      type="button"
                      onClick={() => {
                        const found = suites.find(
                          (s) => s.id === editingSuiteId
                        );
                        if (found) {
                          openSuiteRunMatrixModal(found);
                        }
                      }}
                      data-testid="editor-run-suite-btn"
                      className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-emerald-600 px-3 text-xs font-semibold text-white hover:bg-emerald-500"
                    >
                      <Play className="h-3.5 w-3.5" />
                      <span>选择多机矩阵并发执行</span>
                    </button>
                  )}
                  <button
                    type="submit"
                    disabled={savingSuite}
                    data-testid="save-suite-btn"
                    className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-blue-600 px-3.5 text-xs font-semibold text-white hover:bg-blue-500 disabled:opacity-50"
                  >
                    {savingSuite ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Save className="h-3.5 w-3.5" />
                    )}
                    <span>保存套件</span>
                  </button>
                </div>
              </div>

              <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    套件名称
                  </label>
                  <input
                    type="text"
                    value={suiteName}
                    onChange={(e) => setSuiteName(e.target.value)}
                    placeholder="例如：发版前核心交易三端冒烟套件"
                    aria-label="套件名称"
                    data-testid="suite-name-input"
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-3 text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    套件描述 (可选)
                  </label>
                  <input
                    type="text"
                    value={suiteDesc}
                    onChange={(e) => setSuiteDesc(e.target.value)}
                    placeholder="说明适用发版阶段、设备要求或回归范围..."
                    data-testid="suite-desc-input"
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-3 text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                  />
                </div>
              </div>

              <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    前置用例 (Setup · 可选，每台设备首先执行一次)
                  </label>
                  <select
                    value={suiteSetupCaseId}
                    aria-label="前置用例 Setup"
                    data-testid="suite-setup-select"
                    onChange={(e) => setSuiteSetupCaseId(e.target.value)}
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 text-[var(--text-primary)]"
                  >
                    <option value="">无全局前置用例</option>
                    {cases.map((tc) => (
                      <option key={tc.id} value={tc.id}>
                        [{tc.platform || "android"}] {tc.name}
                      </option>
                    ))}
                  </select>
                </div>
                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    后置清理用例 (Teardown · 可选，套件结束时执行)
                  </label>
                  <select
                    value={suiteTeardownCaseId}
                    aria-label="后置清理用例 Teardown"
                    data-testid="suite-teardown-select"
                    onChange={(e) => setSuiteTeardownCaseId(e.target.value)}
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 text-[var(--text-primary)]"
                  >
                    <option value="">无全局后置清理用例</option>
                    {cases.map((tc) => (
                      <option key={tc.id} value={tc.id}>
                        [{tc.platform || "android"}] {tc.name}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              {/* Ordered Business Cases Selector */}
              <div className="space-y-2 rounded-xl border border-subtle bg-canvas/45 p-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="font-semibold text-[var(--text-primary)]">
                    有序业务用例列表 ({suiteCaseIds.length} 条)
                  </span>
                  <div className="flex items-center gap-1.5">
                    <select
                      value={suitePickCaseId}
                      aria-label="选择业务用例加入套件"
                      data-testid="suite-add-case-select"
                      onChange={(e) => setSuitePickCaseId(e.target.value)}
                      className="h-7 rounded-lg border border-subtle bg-surface px-2 text-xs text-[var(--text-primary)]"
                    >
                      <option value="">选择用例加入序列...</option>
                      {cases.map((tc) => (
                        <option key={tc.id} value={tc.id}>
                          {tc.priority ? `[${tc.priority}] ` : ""}[
                          {tc.platform || "android"}] {tc.name}
                        </option>
                      ))}
                    </select>
                    <button
                      type="button"
                      disabled={!suitePickCaseId}
                      data-testid="suite-add-case-btn"
                      onClick={() => {
                        if (!suitePickCaseId) {
                          return;
                        }
                        setSuiteCaseIds((prev) => [...prev, suitePickCaseId]);
                        setSuitePickCaseId("");
                      }}
                      className="inline-flex h-7 items-center gap-1 rounded-lg border border-subtle bg-surface px-2.5 text-xs font-semibold text-blue-600 hover:border-blue-500/40 dark:text-blue-400 disabled:opacity-45"
                    >
                      <Plus className="h-3 w-3" />
                      <span>加入套件</span>
                    </button>
                  </div>
                </div>

                {suiteCaseIds.length === 0 ? (
                  <div className="rounded-lg border border-dashed border-subtle py-6 text-center text-[11px] text-[var(--text-muted)]">
                    请从右上角下拉列表选择业务用例加入套件执行序列（支持多选排序）
                  </div>
                ) : (
                  <div className="space-y-1.5">
                    {suiteCaseIds.map((cid, idx) => {
                      const tc = casesMapById.get(cid);
                      return (
                        <div
                          key={`${cid}-${idx}`}
                          className="flex items-center justify-between gap-2 rounded-lg border border-subtle bg-surface px-3 py-1.5"
                        >
                          <div className="flex min-w-0 items-center gap-2">
                            <span className="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-blue-600/15 font-mono text-[10px] font-bold text-blue-600 dark:text-blue-400">
                              {idx + 1}
                            </span>
                            <span className="truncate font-medium text-[var(--text-primary)]">
                              {tc ? tc.name : cid}
                            </span>
                            {tc && (
                              <span className="rounded bg-slate-500/15 px-1.5 py-0.2 font-mono text-[10px] uppercase">
                                {tc.platform || "android"} ·{" "}
                                {tc.steps?.length || 0} 步
                              </span>
                            )}
                          </div>
                          <div className="flex shrink-0 items-center gap-1">
                            <button
                              type="button"
                              disabled={idx === 0}
                              onClick={() => {
                                const copy = [...suiteCaseIds];
                                const [picked] = copy.splice(idx, 1);
                                if (picked) {
                                  copy.splice(idx - 1, 0, picked);
                                  setSuiteCaseIds(copy);
                                }
                              }}
                              className="rounded p-1 text-[var(--text-muted)] hover:bg-slate-500/10 disabled:opacity-30"
                            >
                              <ArrowUp className="h-3.5 w-3.5" />
                            </button>
                            <button
                              type="button"
                              disabled={idx === suiteCaseIds.length - 1}
                              onClick={() => {
                                const copy = [...suiteCaseIds];
                                const [picked] = copy.splice(idx, 1);
                                if (picked) {
                                  copy.splice(idx + 1, 0, picked);
                                  setSuiteCaseIds(copy);
                                }
                              }}
                              className="rounded p-1 text-[var(--text-muted)] hover:bg-slate-500/10 disabled:opacity-30"
                            >
                              <ArrowDown className="h-3.5 w-3.5" />
                            </button>
                            <button
                              type="button"
                              onClick={() =>
                                setSuiteCaseIds((prev) =>
                                  prev.filter((_, i) => i !== idx)
                                )
                              }
                              className="rounded p-1 text-[var(--text-muted)] hover:bg-rose-500/10 hover:text-rose-500"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </button>
                          </div>
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            </form>

            {/* CI Webhook Trigger Card */}
            {editingSuiteId && (
              <div
                data-testid="suite-webhook-card"
                className="space-y-2 rounded-xl border border-indigo-500/35 bg-indigo-500/8 p-3.5 text-xs"
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-1.5 font-semibold text-indigo-700 dark:text-indigo-300">
                    <Webhook className="h-4 w-4" />
                    <span>CI / CD Webhook 免登一键触发流水线命令</span>
                  </div>
                  <div className="flex items-center gap-1.5">
                    <button
                      type="button"
                      onClick={() => void handleCopyWebhookCurl()}
                      data-testid="copy-suite-webhook-btn"
                      className="inline-flex h-7 items-center gap-1 rounded-lg border border-indigo-500/35 bg-surface px-2.5 text-[11px] font-semibold text-indigo-700 hover:bg-indigo-500/15 dark:text-indigo-300"
                    >
                      {copiedWebhookOk ? (
                        <>
                          <Check className="h-3 w-3 text-emerald-500" />
                          <span>已复制命令</span>
                        </>
                      ) : (
                        <>
                          <Copy className="h-3 w-3" />
                          <span>复制命令</span>
                        </>
                      )}
                    </button>
                    <button
                      type="button"
                      disabled={regeneratingToken}
                      onClick={() => void handleRegenerateSuiteWebhookToken()}
                      data-testid="regen-suite-token-btn"
                      className="inline-flex h-7 items-center gap-1 rounded-lg border border-subtle bg-surface px-2.5 text-[11px] font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)] disabled:opacity-50"
                    >
                      <RefreshCw
                        className={`h-3 w-3 ${
                          regeneratingToken ? "animate-spin" : ""
                        }`}
                      />
                      <span>重置密钥</span>
                    </button>
                  </div>
                </div>
                <pre
                  data-testid="suite-webhook-curl"
                  className="overflow-x-auto rounded-lg border border-subtle bg-slate-950 px-3 py-2 font-mono text-[11px] text-emerald-300"
                >
                  {webhookCurlCommand}
                </pre>
                <p className="text-[11px] text-[var(--text-muted)]">
                  可直接嵌入 GitHub Actions、GitLab CI 或 Jenkins 构建流水线末尾；默认自动挑选空闲真机并发执行且绝不抢占人工远控中的设备。
                </p>
              </div>
            )}
          </section>
        </div>
      )}

      {/* SUB-VIEW 3: Element Library */}
      {subView === "elements" && (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
          <section className="rounded-xl border border-subtle bg-surface p-4 shadow-sm lg:col-span-4">
            <h2 className="text-sm font-semibold text-[var(--text-primary)]">
              新增可复用控件元素
            </h2>
            <form
              onSubmit={handleSaveNewElement}
              className="mt-3 space-y-3 text-xs"
            >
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
                    <option value="harmonyos">HarmonyOS</option>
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
                disabled={
                  savingElement || !elName.trim() || !elSelector.trim()
                }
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
                    ["harmonyos", "HarmonyOS"],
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

      {/* SUB-VIEW 4: Suite Matrix Regression Reports & Single-Device Step Timeline */}
      {subView === "runs" && (
        <div className="space-y-4">
          {/* Suite Matrix Regression Summary Section */}
          <section
            data-testid="suite-runs-section"
            className="space-y-3 rounded-xl border border-subtle bg-surface p-4 shadow-sm"
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Layers className="h-4 w-4 text-blue-500" />
                <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                  套件多机矩阵回归报告 ({suiteRuns.length})
                </h2>
              </div>
              <span className="text-[11px] text-[var(--text-muted)]">
                支持一键导出独立单文件离线 HTML 聚合报告（含多机型通过率矩阵、耗时对比与内嵌现场截图）
              </span>
            </div>

            {suiteRuns.length === 0 ? (
              <div className="rounded-xl border border-dashed border-subtle bg-canvas/35 px-4 py-5 text-center text-xs text-[var(--text-muted)]">
                暂无套件矩阵执行记录。可在「测试套件」标签页组装用例序列并发起多机回归或通过 CI Webhook 触发。
              </div>
            ) : (
              <div className="grid grid-cols-1 gap-2.5 md:grid-cols-2 xl:grid-cols-3">
                {suiteRuns.map((sr) => {
                  const durationSec =
                    sr.finishedAt > sr.startedAt
                      ? ((sr.finishedAt - sr.startedAt) / 1000).toFixed(1)
                      : null;
                  return (
                    <div
                      key={sr.id}
                      data-testid={`suite-run-card-${sr.id}`}
                      className="flex flex-col justify-between gap-2.5 rounded-xl border border-subtle bg-canvas/45 p-3.5 text-xs"
                    >
                      <div className="space-y-1.5">
                        <div className="flex items-center justify-between gap-2">
                          <span className="truncate font-semibold text-[var(--text-primary)]">
                            {sr.suiteName || sr.suiteId}
                          </span>
                          <span
                            className={`shrink-0 rounded-full px-2 py-0.5 font-mono text-[10px] font-bold ${
                              sr.status === "PASSED"
                                ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300"
                                : sr.status === "FAILED"
                                  ? "bg-rose-500/15 text-rose-700 dark:text-rose-300"
                                  : "bg-blue-500/15 text-blue-700 dark:text-blue-300"
                            }`}
                          >
                            {sr.status}
                          </span>
                        </div>

                        <div className="flex flex-wrap items-center gap-1.5 font-mono text-[11px] text-[var(--text-secondary)]">
                          <span className="rounded bg-slate-500/15 px-1.5 py-0.2 text-[10px]">
                            {sr.triggerSource === "webhook"
                              ? "CI Webhook"
                              : "手动触发"}
                          </span>
                          <span>
                            {sr.deviceSerials?.length || 0} 台真机
                          </span>
                          <span>·</span>
                          <span className="text-emerald-600 dark:text-emerald-400">
                            通过 {sr.passedRuns}/{sr.totalRuns}
                          </span>
                          {sr.failedRuns > 0 && (
                            <span className="text-rose-600 dark:text-rose-400">
                              · 失败 {sr.failedRuns}
                            </span>
                          )}
                          {sr.healedSteps > 0 && (
                            <span className="text-amber-600 dark:text-amber-400">
                              · 自愈 {sr.healedSteps}
                            </span>
                          )}
                        </div>
                      </div>

                      <div className="flex items-center justify-between gap-2 border-t border-subtle/60 pt-2">
                        <span className="font-mono text-[10px] text-[var(--text-muted)]">
                          {durationSec ? `总耗时 ${durationSec}s` : "并发执行中..."}
                        </span>
                        <a
                          href={getSuiteRunHtmlReportUrl(sr.id)}
                          target="_blank"
                          rel="noreferrer"
                          onClick={(e) => void handleOpenSuiteHtmlReport(e, sr)}
                          data-testid={`suite-report-html-link-${sr.id}`}
                          className="inline-flex items-center gap-1 rounded-lg border border-blue-500/35 bg-blue-500/10 px-2.5 py-1 text-[11px] font-semibold text-blue-700 transition-colors hover:bg-blue-600 hover:text-white dark:text-blue-300 dark:hover:bg-blue-600 dark:hover:text-white"
                        >
                          {openingReportSuiteRunId === sr.id ? (
                            <Loader2 className="h-3 w-3 animate-spin" />
                          ) : (
                            <ExternalLink className="h-3 w-3" />
                          )}
                          <span>查看 / 下载 HTML 矩阵报告</span>
                        </a>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </section>

          {/* Individual Device TestRun Split Timeline */}
          <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
            {/* Left: TestRun List */}
            <section className="space-y-3 rounded-xl border border-subtle bg-surface p-4 shadow-sm lg:col-span-4">
              <div className="flex items-center justify-between">
                <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                  单机用例执行报告 ({runs.length})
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
                <div className="max-h-[620px] space-y-2 overflow-y-auto pr-0.5">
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
                          {run.deviceModel || run.deviceSerial} (
                          {run.deviceSerial})
                        </div>
                        <div className="flex w-full items-center justify-between font-mono text-[10px] text-[var(--text-muted)]">
                          <span>
                            通过 {run.passedSteps}/{run.totalSteps}
                            {run.healedSteps > 0
                              ? ` · 自愈 ${run.healedSteps}`
                              : ""}
                          </span>
                          <span>
                            {durationSec ? `${durationSec}s` : "执行中..."}
                          </span>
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
                      {aiRunAnalysisByRunId[selectedRunDetail.id]
                        ?.rootCause && (
                        <div className="rounded-lg border border-indigo-500/25 bg-surface/80 p-2.5 text-[11px] leading-relaxed text-[var(--text-primary)]">
                          <span className="font-semibold text-indigo-700 dark:text-indigo-300">
                            深层根因：
                          </span>
                          {
                            aiRunAnalysisByRunId[selectedRunDetail.id]
                              ?.rootCause
                          }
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
                          <div className="flex flex-wrap items-center gap-2">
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

                          <div className="flex flex-wrap items-center gap-2">
                            {st.extractedVar && (
                              <span
                                data-testid={`step-extracted-var-${st.order}`}
                                className="rounded-full border border-cyan-500/35 bg-cyan-500/12 px-2 py-0.5 font-mono text-[10px] font-semibold text-cyan-700 dark:text-cyan-300"
                              >
                                ${"{"}
                                {st.extractedVar}
                                {"}"}={st.extractedValue ?? ""}
                              </span>
                            )}
                            {st.dismissedPopups &&
                              st.dismissedPopups.length > 0 && (
                                <span
                                  data-testid={`step-dismissed-popups-${st.order}`}
                                  className="inline-flex items-center gap-1 rounded-full border border-emerald-500/35 bg-emerald-500/12 px-2 py-0.5 font-mono text-[10px] font-semibold text-emerald-700 dark:text-emerald-300"
                                >
                                  <ShieldCheck className="h-3 w-3" />
                                  <span>
                                    已消弹窗: {st.dismissedPopups.join(", ")}
                                  </span>
                                </span>
                              )}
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
                                src={formatScreenshotDataUri(
                                  st.screenshotBase64
                                )}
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
        </div>
      )}

      {/* Project Engineering Settings & YAML/JSON Import/Export Modal */}
      {projectModalOpen && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="工程设置与 YAML 导入导出"
          data-testid="project-settings-yaml-modal"
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/65 p-4 backdrop-blur-sm"
        >
          <div className="flex max-h-[90vh] w-full max-w-3xl flex-col overflow-hidden rounded-2xl border border-subtle bg-surface shadow-2xl">
            <div className="flex items-center justify-between border-b border-subtle bg-canvas/70 px-5 py-3.5">
              <div className="flex items-center gap-2.5">
                <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-cyan-500/15 text-cyan-600 dark:text-cyan-400">
                  <FileCode2 className="h-4 w-4" />
                </div>
                <div>
                  <h3 className="text-sm font-semibold text-[var(--text-primary)]">
                    工程设置 &amp; YAML / JSON 工程包导入导出
                  </h3>
                  <p className="text-[11px] text-[var(--text-muted)]">
                    统一管理项目环境变量 {"${var}"}、异常弹窗自动守护规则，或将全套元素/用例/套件打包迁移至 Git 仓库
                  </p>
                </div>
              </div>
              <button
                type="button"
                aria-label="关闭工程设置弹窗"
                onClick={() => setProjectModalOpen(false)}
                className="rounded-lg p-1 text-[var(--text-muted)] hover:bg-slate-500/15"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="flex-1 space-y-5 overflow-y-auto p-5 text-xs">
              {/* Target Project Switcher + Export Buttons */}
              <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-subtle bg-canvas/55 p-3">
                <div className="flex items-center gap-2">
                  <span className="font-medium text-[var(--text-secondary)]">
                    当前配置项目:
                  </span>
                  <select
                    value={settingsProjectId}
                    aria-label="选择需配置或导出的项目"
                    data-testid="proj-settings-select"
                    onChange={(e) =>
                      populateProjectSettingsForm(e.target.value)
                    }
                    className="h-8 rounded-lg border border-subtle bg-surface px-2.5 text-xs text-[var(--text-primary)]"
                  >
                    {projects.length === 0 ? (
                      <option value={DEFAULT_PROJECT_ID}>
                        {DEFAULT_PROJECT_NAME} ({DEFAULT_PROJECT_ID})
                      </option>
                    ) : (
                      projects.map((p) => (
                        <option key={p.id} value={p.id}>
                          {p.name} ({p.id})
                        </option>
                      ))
                    )}
                  </select>
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  <button
                    type="button"
                    disabled={exportingFormat !== null}
                    onClick={() => void handleExportProject("yaml")}
                    data-testid="export-project-yaml-btn"
                    className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-cyan-600 px-3 text-xs font-semibold text-white hover:bg-cyan-500 disabled:opacity-50"
                  >
                    <Download className="h-3.5 w-3.5" />
                    <span>导出 YAML 工程包</span>
                  </button>
                  <button
                    type="button"
                    disabled={exportingFormat !== null}
                    onClick={() => void handleExportProject("json")}
                    data-testid="export-project-json-btn"
                    className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-subtle bg-surface px-3 text-xs font-semibold text-[var(--text-primary)] hover:border-cyan-500/45 disabled:opacity-50"
                  >
                    <Download className="h-3.5 w-3.5" />
                    <span>导出 JSON 工程包</span>
                  </button>
                </div>
              </div>

              {/* Project Metadata, Variables & Popup Watchers Form */}
              <form
                onSubmit={handleSaveProjectSettings}
                className="space-y-4 rounded-xl border border-subtle bg-canvas/35 p-4"
              >
                <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                  <div>
                    <label className="block font-medium text-[var(--text-secondary)]">
                      项目名称
                    </label>
                    <input
                      type="text"
                      value={projEditName}
                      onChange={(e) => setProjEditName(e.target.value)}
                      data-testid="proj-settings-name-input"
                      className="mt-1 h-8 w-full rounded-lg border border-subtle bg-surface px-2.5 text-[var(--text-primary)]"
                    />
                  </div>
                  <div>
                    <label className="block font-medium text-[var(--text-secondary)]">
                      项目描述
                    </label>
                    <input
                      type="text"
                      value={projEditDesc}
                      onChange={(e) => setProjEditDesc(e.target.value)}
                      placeholder="项目业务线、负责人或基准版本说明..."
                      data-testid="proj-settings-desc-input"
                      className="mt-1 h-8 w-full rounded-lg border border-subtle bg-surface px-2.5 text-[var(--text-primary)]"
                    />
                  </div>
                </div>

                {/* Environment Variables ${var} */}
                <div className="space-y-2">
                  <div className="flex items-center justify-between">
                    <span className="font-semibold text-[var(--text-primary)]">
                      项目环境变量 (
                      <code className="font-mono text-cyan-600 dark:text-cyan-400">
                        {"${var}"}
                      </code>
                      )
                    </span>
                    <button
                      type="button"
                      data-testid="add-proj-var-btn"
                      onClick={() =>
                        setProjVarRows((prev) => [
                          ...prev,
                          {
                            id: `pv_${Date.now()}_${prev.length}`,
                            key: "",
                            value: "",
                          },
                        ])
                      }
                      className="inline-flex h-7 items-center gap-1 rounded-lg border border-subtle bg-surface px-2.5 text-[11px] font-medium text-[var(--text-secondary)] hover:border-blue-500/40 hover:text-blue-600 dark:hover:text-blue-400"
                    >
                      <Plus className="h-3 w-3" />
                      <span>添加变量</span>
                    </button>
                  </div>

                  {projVarRows.length === 0 ? (
                    <div className="rounded-lg border border-dashed border-subtle py-3 text-center text-[11px] text-[var(--text-muted)]">
                      暂无项目级环境变量（例如 APP_PKG = com.demo.app 或 LOGIN_USER = qa01）
                    </div>
                  ) : (
                    <div className="space-y-1.5">
                      {projVarRows.map((row, idx) => (
                        <div key={row.id} className="flex items-center gap-2">
                          <input
                            type="text"
                            value={row.key}
                            placeholder="变量名 (如 LOGIN_USER)"
                            data-testid={`proj-var-key-${idx}`}
                            onChange={(e) =>
                              setProjVarRows((prev) =>
                                prev.map((r, i) =>
                                  i === idx ? { ...r, key: e.target.value } : r
                                )
                              )
                            }
                            className="h-7 w-44 rounded-lg border border-subtle bg-surface px-2.5 font-mono text-[11px] text-[var(--text-primary)]"
                          />
                          <span className="font-mono text-[var(--text-muted)]">
                            =
                          </span>
                          <input
                            type="text"
                            value={row.value}
                            placeholder="变量值..."
                            data-testid={`proj-var-val-${idx}`}
                            onChange={(e) =>
                              setProjVarRows((prev) =>
                                prev.map((r, i) =>
                                  i === idx
                                    ? { ...r, value: e.target.value }
                                    : r
                                )
                              )
                            }
                            className="h-7 flex-1 rounded-lg border border-subtle bg-surface px-2.5 font-mono text-[11px] text-[var(--text-primary)]"
                          />
                          <button
                            type="button"
                            onClick={() =>
                              setProjVarRows((prev) =>
                                prev.filter((_, i) => i !== idx)
                              )
                            }
                            className="rounded p-1 text-[var(--text-muted)] hover:text-rose-500"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        </div>
                      ))}
                    </div>
                  )}
                </div>

                {/* Popup Watchers */}
                <div className="space-y-2">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-1.5">
                      <ShieldCheck className="h-4 w-4 text-emerald-500" />
                      <span className="font-semibold text-[var(--text-primary)]">
                        异常弹窗自动守护 (PopupWatchers · {projWatchers.length}{" "}
                        条)
                      </span>
                    </div>
                    <div className="flex items-center gap-1.5">
                      <button
                        type="button"
                        onClick={handleLoadRecommendedWatchers}
                        data-testid="load-recommended-watchers-btn"
                        className="inline-flex h-7 items-center gap-1 rounded-lg border border-emerald-500/35 bg-emerald-500/10 px-2.5 text-[11px] font-semibold text-emerald-700 hover:bg-emerald-500/20 dark:text-emerald-300"
                      >
                        <Sparkles className="h-3 w-3" />
                        <span>加载推荐守护规则</span>
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          setProjWatchers((prev) => [
                            ...prev,
                            {
                              id: `pw_${Date.now()}_${prev.length}`,
                              name: "自定义守护",
                              matchText: "",
                              action: "click",
                              enabled: true,
                            },
                          ])
                        }
                        className="inline-flex h-7 items-center gap-1 rounded-lg border border-subtle bg-surface px-2.5 text-[11px] font-medium text-[var(--text-secondary)]"
                      >
                        <Plus className="h-3 w-3" />
                        <span>新增规则</span>
                      </button>
                    </div>
                  </div>

                  {projWatchers.length === 0 ? (
                    <div className="rounded-lg border border-dashed border-subtle py-3 text-center text-[11px] text-[var(--text-muted)]">
                      未配置弹窗守护。点击「加载推荐守护规则」可一键自动拦截「允许 / 始终允许 / 跳过 / 我知道了 / Allow / Skip」系统及广告弹窗。
                    </div>
                  ) : (
                    <div className="grid grid-cols-1 gap-1.5 md:grid-cols-2">
                      {projWatchers.map((w, idx) => (
                        <div
                          key={w.id}
                          className="flex items-center gap-2 rounded-lg border border-subtle bg-surface px-2.5 py-1.5"
                        >
                          <input
                            type="checkbox"
                            checked={w.enabled}
                            onChange={(e) =>
                              setProjWatchers((prev) =>
                                prev.map((item, i) =>
                                  i === idx
                                    ? { ...item, enabled: e.target.checked }
                                    : item
                                )
                              )
                            }
                            className="h-3.5 w-3.5 rounded text-emerald-600"
                          />
                          <input
                            type="text"
                            value={w.matchText}
                            placeholder="匹配按钮词条 (如 允许)"
                            onChange={(e) =>
                              setProjWatchers((prev) =>
                                prev.map((item, i) =>
                                  i === idx
                                    ? {
                                        ...item,
                                        matchText: e.target.value,
                                        name: item.name || e.target.value,
                                      }
                                    : item
                                )
                              )
                            }
                            className="h-6 min-w-0 flex-1 rounded border border-subtle bg-canvas px-2 font-mono text-[11px] text-[var(--text-primary)]"
                          />
                          <button
                            type="button"
                            onClick={() =>
                              setProjWatchers((prev) =>
                                prev.filter((_, i) => i !== idx)
                              )
                            }
                            className="rounded p-0.5 text-[var(--text-muted)] hover:text-rose-500"
                          >
                            <Trash2 className="h-3 w-3" />
                          </button>
                        </div>
                      ))}
                    </div>
                  )}
                </div>

                <div className="flex flex-wrap items-center justify-between gap-2 border-t border-subtle pt-3">
                  <div className="flex items-center gap-3">
                    <label className="inline-flex cursor-pointer items-center gap-1.5 text-[var(--text-secondary)]">
                      <input
                        type="checkbox"
                        checked={projEditArchived}
                        onChange={(e) => setProjEditArchived(e.target.checked)}
                        className="h-3.5 w-3.5 rounded"
                      />
                      <span>归档此项目</span>
                    </label>
                    {!isSeededDefaultProjectId(settingsProjectId) && (
                      <button
                        type="button"
                        onClick={() => void handleDeleteCurrentProject()}
                        className="text-rose-600 hover:underline dark:text-rose-400"
                      >
                        删除此项目
                      </button>
                    )}
                  </div>

                  <button
                    type="submit"
                    disabled={savingProjSettings || !projEditName.trim()}
                    data-testid="save-project-settings-btn"
                    className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-blue-600 px-3.5 text-xs font-semibold text-white hover:bg-blue-500 disabled:opacity-50"
                  >
                    {savingProjSettings ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Save className="h-3.5 w-3.5" />
                    )}
                    <span>保存工程设置</span>
                  </button>
                </div>
              </form>

              {/* Import YAML / JSON Engineering Bundle */}
              <form
                onSubmit={handleImportBundleSubmit}
                className="space-y-3 rounded-xl border border-subtle bg-canvas/35 p-4"
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="font-semibold text-[var(--text-primary)]">
                    导入 YAML / JSON 工程包 (生成独立新项目副本)
                  </div>
                  <div className="flex items-center gap-2">
                    <input
                      ref={bundleFileInputRef}
                      type="file"
                      accept=".yaml,.yml,.json"
                      data-testid="import-bundle-file-input"
                      className="hidden"
                      onChange={(e) => {
                        const file = e.target.files?.[0];
                        if (!file) {
                          return;
                        }
                        const isJson = file.name.toLowerCase().endsWith(".json");
                        setImportBundleFormat(isJson ? "json" : "yaml");
                        void file.text().then((txt) => {
                          setImportBundleText(txt);
                        });
                      }}
                    />
                    <button
                      type="button"
                      onClick={() => bundleFileInputRef.current?.click()}
                      className="inline-flex h-7 items-center gap-1 rounded-lg border border-subtle bg-surface px-2.5 text-[11px] font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                    >
                      <Upload className="h-3 w-3" />
                      <span>选择 .yaml / .json 文件</span>
                    </button>
                  </div>
                </div>

                <input
                  type="text"
                  value={importOverrideName}
                  onChange={(e) => setImportOverrideName(e.target.value)}
                  placeholder="可选：覆盖导入后的项目名称（留空则沿用工程包内原项目名）..."
                  data-testid="import-bundle-name-input"
                  className="h-8 w-full rounded-lg border border-subtle bg-surface px-3 text-xs text-[var(--text-primary)]"
                />

                <textarea
                  rows={5}
                  value={importBundleText}
                  onChange={(e) => setImportBundleText(e.target.value)}
                  placeholder="在此粘贴导出的 YAML 或 JSON 工程包内容..."
                  aria-label="YAML 或 JSON 工程包内容"
                  data-testid="import-bundle-textarea"
                  className="w-full rounded-xl border border-subtle bg-surface p-3 font-mono text-[11px] leading-relaxed text-[var(--text-primary)]"
                />

                <div className="flex items-center justify-end gap-2">
                  <button
                    type="button"
                    onClick={() => setProjectModalOpen(false)}
                    className="h-8 rounded-lg border border-subtle bg-surface px-3 text-xs font-medium text-[var(--text-secondary)]"
                  >
                    关闭
                  </button>
                  <button
                    type="submit"
                    disabled={!importBundleText.trim() || importingBundle}
                    data-testid="confirm-import-bundle-btn"
                    className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-emerald-600 px-3.5 text-xs font-semibold text-white hover:bg-emerald-500 disabled:opacity-50"
                  >
                    {importingBundle ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Upload className="h-3.5 w-3.5" />
                    )}
                    <span>立即导入工程包</span>
                  </button>
                </div>
              </form>
            </div>
          </div>
        </div>
      )}

      {/* Multi-Device Matrix Execution Modal (Single Case or Full Suite) */}
      {(runModalCase || runModalSuite) && (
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
                  {activeMatrixTitle}
                </h3>
                <p className="text-[11px] text-[var(--text-muted)]">
                  支持勾选 1..N 台在线 Android / iOS / HarmonyOS 真机同时并发执行
                </p>
              </div>
              <button
                type="button"
                onClick={() => {
                  setRunModalCase(null);
                  setRunModalSuite(null);
                }}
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
                    const devPlat = effectiveDevicePlatform(dev);
                    const sysLabel =
                      dev.osVersion ||
                      (devPlat === "harmonyos"
                        ? `HarmonyOS NEXT ${dev.androidVersion || "5.0"}`
                        : devPlat === "ios"
                          ? `iOS ${dev.androidVersion}`
                          : `Android ${dev.androidVersion}`);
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
                              {dev.serial} · {sysLabel}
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
                    onClick={() => {
                      setRunModalCase(null);
                      setRunModalSuite(null);
                    }}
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
                    <option value="harmonyos">HarmonyOS NEXT (HDC)</option>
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
