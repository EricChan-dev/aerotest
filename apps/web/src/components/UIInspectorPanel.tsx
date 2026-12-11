import {
  DEFAULT_PROJECT_ID,
  type UIHierarchyResult,
  type UINode,
} from "@aerotest/protocol";
import {
  AlertCircle,
  BookmarkPlus,
  Check,
  ChevronDown,
  ChevronRight,
  Copy,
  Hand,
  Layers,
  Loader2,
  MousePointerClick,
  ScanSearch,
  Search,
  X,
} from "lucide-react";
import React, { useEffect, useMemo, useRef, useState } from "react";
import { extractNodeSemanticBinding } from "../features/automation/recorderEngine";
import { listProjects, saveElement } from "../lib/api";
import { safeCopyText } from "../lib/clipboard";
import {
  collectAncestorIds,
  countUINodes,
  findUINodeById,
  formatShortClassName,
  formatShortResourceId,
} from "./InspectorOverlay";

export interface UIInspectorPanelProps {
  hierarchy: UIHierarchyResult | null;
  loading: boolean;
  error: string | null;
  pickMode: boolean;
  hoveredNodeId: string | null;
  selectedNodeId: string | null;
  platform?: string;
  onCapture: () => void;
  onTogglePickMode: (enabled: boolean) => void;
  onHoverNode: (nodeId: string | null) => void;
  onSelectNode: (nodeId: string) => void;
}

function nodeMatchesQuery(node: UINode, q: string): boolean {
  return (
    node.className.toLowerCase().includes(q) ||
    node.resourceId.toLowerCase().includes(q) ||
    node.text.toLowerCase().includes(q) ||
    node.contentDesc.toLowerCase().includes(q) ||
    node.locators.xpath.toLowerCase().includes(q)
  );
}

function buildMatchingIdSet(
  root: UINode | null | undefined,
  query: string
): Set<string> | null {
  const q = query.trim().toLowerCase();
  if (!q || !root) {
    return null;
  }
  const visible = new Set<string>();
  const dfs = (node: UINode): boolean => {
    let hit = nodeMatchesQuery(node, q);
    if (Array.isArray(node.children)) {
      for (const child of node.children) {
        if (dfs(child)) {
          hit = true;
        }
      }
    }
    if (hit) {
      visible.add(node.id);
    }
    return hit;
  };
  dfs(root);
  return visible;
}

function collectDefaultExpandedIds(
  node: UINode | null | undefined,
  maxDepth = 3
): Set<string> {
  const expanded = new Set<string>();
  if (!node) {
    return expanded;
  }
  const visit = (cur: UINode, depth: number) => {
    if (depth <= maxDepth && cur.children && cur.children.length > 0) {
      expanded.add(cur.id);
      for (const ch of cur.children) {
        visit(ch, depth + 1);
      }
    }
  };
  visit(node, 0);
  return expanded;
}

interface LocatorItem {
  key: string;
  label: string;
  value: string;
}

export const UIInspectorPanel: React.FC<UIInspectorPanelProps> = ({
  hierarchy,
  loading,
  error,
  pickMode,
  hoveredNodeId,
  selectedNodeId,
  platform = "android",
  onCapture,
  onTogglePickMode,
  onHoverNode,
  onSelectNode,
}) => {
  const [searchQuery, setSearchQuery] = useState("");
  const [expandedIds, setExpandedIds] = useState<Set<string>>(() =>
    collectDefaultExpandedIds(hierarchy?.root)
  );
  const [copyFeedback, setCopyFeedback] = useState<{
    key: string;
    status: "copied" | "failed";
  } | null>(null);
  const [savingElement, setSavingElement] = useState(false);
  const [savedElementOk, setSavedElementOk] = useState<string | null>(null);

  const rowRefs = useRef<Map<string, HTMLDivElement>>(new Map());
  const copyTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current) {
        clearTimeout(copyTimerRef.current);
      }
    };
  }, []);

  // Reset default expansion whenever a fresh hierarchy snapshot arrives
  useEffect(() => {
    if (hierarchy?.root) {
      setExpandedIds(collectDefaultExpandedIds(hierarchy.root, 3));
    }
  }, [hierarchy]);

  // Auto-expand ancestor path and scroll selected tree row into view on screen click
  useEffect(() => {
    if (!hierarchy?.root || !selectedNodeId) {
      return;
    }
    const ancestors = collectAncestorIds(hierarchy.root, selectedNodeId);
    if (ancestors.length > 0) {
      setExpandedIds((prev) => {
        let changed = false;
        const next = new Set(prev);
        for (const id of ancestors) {
          if (!next.has(id)) {
            next.add(id);
            changed = true;
          }
        }
        return changed ? next : prev;
      });
    }

    const raf = requestAnimationFrame(() => {
      const el = rowRefs.current.get(selectedNodeId);
      if (el && typeof el.scrollIntoView === "function") {
        el.scrollIntoView({ block: "nearest" });
      }
    });
    return () => cancelAnimationFrame(raf);
  }, [hierarchy, selectedNodeId]);

  const totalNodes = useMemo(
    () => countUINodes(hierarchy?.root),
    [hierarchy]
  );

  const matchingSet = useMemo(
    () => buildMatchingIdSet(hierarchy?.root, searchQuery),
    [hierarchy, searchQuery]
  );

  const selectedNode = useMemo(
    () =>
      findUINodeById(hierarchy?.root, selectedNodeId) ??
      hierarchy?.root ??
      null,
    [hierarchy, selectedNodeId]
  );

  const toggleExpand = (nodeId: string) => {
    setExpandedIds((prev) => {
      const next = new Set(prev);
      if (next.has(nodeId)) {
        next.delete(nodeId);
      } else {
        next.add(nodeId);
      }
      return next;
    });
  };

  const handleCopyLocator = async (key: string, value: string) => {
    if (!value) {
      return;
    }
    const ok = await safeCopyText(value);
    if (copyTimerRef.current) {
      clearTimeout(copyTimerRef.current);
    }
    setCopyFeedback({ key, status: ok ? "copied" : "failed" });
    copyTimerRef.current = setTimeout(() => {
      setCopyFeedback(null);
      copyTimerRef.current = null;
    }, 1600);
  };

  const handleSaveToElementLibrary = async () => {
    if (!selectedNode || savingElement) {
      return;
    }
    setSavingElement(true);
    setSavedElementOk(null);
    try {
      const w = Math.max(1, hierarchy?.width || 1080);
      const h = Math.max(1, hierarchy?.height || 1920);
      const cx = (selectedNode.bounds.left + selectedNode.bounds.right) / 2 / w;
      const cy = (selectedNode.bounds.top + selectedNode.bounds.bottom) / 2 / h;
      const binding = extractNodeSemanticBinding(selectedNode, cx, cy);
      const elName =
        selectedNode.text.trim() ||
        selectedNode.contentDesc.trim() ||
        formatShortResourceId(selectedNode.resourceId) ||
        formatShortClassName(selectedNode.className);
      const effectivePlatform =
        hierarchy?.dumpSource === "wda"
          ? "ios"
          : hierarchy?.dumpSource === "harmony_uitest"
            ? "harmonyos"
            : platform;
      const projList = await listProjects().catch(() => []);
      const resolvedProjectId =
        projList.find(
          (p) => p.id === DEFAULT_PROJECT_ID || p.id === "default"
        )?.id ??
        projList[0]?.id ??
        DEFAULT_PROJECT_ID;
      const saved = await saveElement({
        projectId: resolvedProjectId,
        name: elName,
        platform: effectivePlatform,
        strategy: binding.strategy,
        selector: binding.selector,
        semantic: binding.target,
      });
      setSavedElementOk(`已存入元素库: ${saved.name}`);
      setTimeout(() => setSavedElementOk(null), 2000);
    } catch {
      setSavedElementOk("存入元素库失败");
    } finally {
      setSavingElement(false);
    }
  };

  const locatorItems: LocatorItem[] = useMemo(() => {
    if (!selectedNode) {
      return [];
    }
    return [
      {
        key: "xpath",
        label: "Unique XPath",
        value: selectedNode.locators.xpath || "",
      },
      {
        key: "byId",
        label: "resource-id",
        value: selectedNode.locators.byId || selectedNode.resourceId || "",
      },
      {
        key: "accessibilityId",
        label: "accessibilityId",
        value:
          selectedNode.locators.byAccessibilityId ||
          selectedNode.contentDesc ||
          "",
      },
      {
        key: "text",
        label: "text",
        value: selectedNode.locators.byText || selectedNode.text || "",
      },
      {
        key: "fingerprint",
        label: "Semantic Fingerprint",
        value: selectedNode.locators.semanticFingerprint || "",
      },
    ];
  }, [selectedNode]);

  const renderTreeNode = (node: UINode, depth: number): React.ReactNode => {
    if (matchingSet && !matchingSet.has(node.id)) {
      return null;
    }

    const children = node.children ?? [];
    const hasChildren = children.length > 0;
    const isExpanded = Boolean(matchingSet) || expandedIds.has(node.id);
    const isSelected = selectedNode?.id === node.id;
    const isHovered = hoveredNodeId === node.id && !isSelected;

    const shortClass = formatShortClassName(node.className);
    const shortResId = formatShortResourceId(node.resourceId);
    const previewText = node.text.trim() || node.contentDesc.trim();

    return (
      <React.Fragment key={node.id}>
        <div
          ref={(el) => {
            if (el) {
              rowRefs.current.set(node.id, el);
            } else {
              rowRefs.current.delete(node.id);
            }
          }}
          role="treeitem"
          aria-selected={isSelected}
          onMouseEnter={() => onHoverNode(node.id)}
          onMouseLeave={() => {
            if (hoveredNodeId === node.id) {
              onHoverNode(null);
            }
          }}
          onClick={() => onSelectNode(node.id)}
          style={{ paddingLeft: `${Math.min(depth * 12 + 6, 150)}px` }}
          className={`flex cursor-pointer items-center gap-1 py-1 pr-2 font-mono text-[11px] transition-colors select-none ${
            isSelected
              ? "bg-blue-600/15 font-semibold text-blue-700 dark:bg-blue-500/20 dark:text-blue-300"
              : isHovered
                ? "bg-cyan-500/10 text-[var(--text-primary)]"
                : "text-[var(--text-secondary)] hover:bg-surface/80 hover:text-[var(--text-primary)]"
          }`}
        >
          {hasChildren ? (
            <button
              type="button"
              aria-label={isExpanded ? "折叠子节点" : "展开子节点"}
              onClick={(e) => {
                e.stopPropagation();
                toggleExpand(node.id);
              }}
              className="flex h-4 w-4 shrink-0 items-center justify-center rounded text-[var(--text-muted)] hover:bg-slate-500/15 hover:text-[var(--text-primary)]"
            >
              {isExpanded ? (
                <ChevronDown className="h-3 w-3" />
              ) : (
                <ChevronRight className="h-3 w-3" />
              )}
            </button>
          ) : (
            <span className="inline-block h-4 w-4 shrink-0" />
          )}

          <span className="shrink-0 text-[var(--text-primary)]">
            {shortClass}
          </span>

          {shortResId && (
            <span className="truncate text-indigo-600 dark:text-indigo-400">
              #{shortResId}
            </span>
          )}

          {previewText && (
            <span className="truncate text-emerald-700 dark:text-emerald-400">
              &quot;{previewText}&quot;
            </span>
          )}

          {node.clickable && (
            <span
              title="clickable=true"
              className="ml-auto h-1.5 w-1.5 shrink-0 rounded-full bg-blue-500"
            />
          )}
        </div>

        {hasChildren &&
          isExpanded &&
          children.map((child) => renderTreeNode(child, depth + 1))}
      </React.Fragment>
    );
  };

  return (
    <div className="flex h-full min-h-0 flex-col gap-2.5">
      {/* 1. Inspector Toolbar: Capture + Screen Pick Mode Toggle + Source/Node Badges */}
      <div className="space-y-2 rounded-xl border border-subtle bg-canvas/50 p-2.5">
        <div className="flex items-center gap-2">
          <button
            type="button"
            disabled={loading}
            onClick={onCapture}
            className="inline-flex h-8 flex-1 items-center justify-center gap-1.5 rounded-lg bg-blue-600 px-3 text-xs font-semibold text-white transition-colors hover:bg-blue-500 disabled:cursor-not-allowed disabled:opacity-60"
          >
            {loading ? (
              <>
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
                <span>正在抓取控件树...</span>
              </>
            ) : (
              <>
                <ScanSearch className="h-3.5 w-3.5" />
                <span>抓取当前控件树</span>
              </>
            )}
          </button>

          {/* Segmented Screen Pick vs Live Touch Toggle */}
          <div
            role="group"
            aria-label="屏幕交互模式切换"
            className="inline-flex h-8 shrink-0 items-center rounded-lg border border-subtle bg-surface p-0.5 text-[11px]"
          >
            <button
              type="button"
              onClick={() => onTogglePickMode(true)}
              className={`inline-flex h-full items-center gap-1 rounded-md px-2 font-medium transition-colors ${
                pickMode
                  ? "bg-cyan-500/15 text-cyan-700 dark:text-cyan-300"
                  : "text-[var(--text-muted)] hover:text-[var(--text-primary)]"
              }`}
            >
              <MousePointerClick className="h-3 w-3" />
              <span>屏幕点选联动</span>
            </button>
            <button
              type="button"
              onClick={() => onTogglePickMode(false)}
              className={`inline-flex h-full items-center gap-1 rounded-md px-2 font-medium transition-colors ${
                !pickMode
                  ? "bg-blue-500/15 text-blue-700 dark:text-blue-300"
                  : "text-[var(--text-muted)] hover:text-[var(--text-primary)]"
              }`}
            >
              <Hand className="h-3 w-3" />
              <span>实时触控</span>
            </button>
          </div>
        </div>

        {hierarchy && (
          <div className="flex flex-wrap items-center justify-between gap-1.5 text-[11px]">
            <div className="flex items-center gap-1.5">
              <span
                className={`rounded px-1.5 py-0.5 font-mono text-[10px] font-semibold ${
                  hierarchy.dumpSource === "uiautomator"
                    ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300"
                    : hierarchy.dumpSource === "wda"
                      ? "bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900"
                      : hierarchy.dumpSource === "harmony_uitest"
                        ? "bg-cyan-500/15 text-cyan-700 dark:text-cyan-300"
                        : "bg-amber-500/15 text-amber-700 dark:text-amber-300"
                }`}
              >
                {hierarchy.dumpSource === "uiautomator"
                  ? "UIA2"
                  : hierarchy.dumpSource === "wda"
                    ? "WDA XCUITest"
                    : hierarchy.dumpSource === "harmony_uitest"
                      ? "Harmony UITest"
                      : "ActivityView"}
              </span>
              <span className="font-mono text-[10px] text-[var(--text-secondary)] tabular-nums">
                {totalNodes} 节点
              </span>
              <span className="font-mono text-[10px] text-[var(--text-muted)] tabular-nums">
                {hierarchy.width}×{hierarchy.height}
              </span>
            </div>
            {hierarchy.windowTitle && (
              <span
                title={hierarchy.windowTitle}
                className="max-w-[170px] truncate font-mono text-[10px] text-[var(--text-muted)]"
              >
                {hierarchy.windowTitle}
              </span>
            )}
          </div>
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

      {!hierarchy ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-2 rounded-xl border border-dashed border-subtle bg-canvas/35 px-5 py-10 text-center">
          <Layers className="h-6 w-6 text-[var(--text-muted)] opacity-60" />
          <div className="text-xs font-medium text-[var(--text-secondary)]">
            尚未抓取当前屏幕 UI 层级树
          </div>
          <p className="text-[11px] leading-relaxed text-[var(--text-muted)]">
            点击上方「抓取当前控件树」，自动通过 UIAutomator2 或 ActivityView
            双引擎解析全部控件坐标与唯一定位符，并在左侧手机画面直接悬停点选元素。
          </p>
        </div>
      ) : (
        <>
          {/* 2. Searchable Collapsible UINode Tree */}
          <div className="relative flex shrink-0 items-center">
            <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-[var(--text-muted)]" />
            <input
              type="text"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder="搜索类名、#id、文本或 XPath..."
              aria-label="搜索 UI 控件树"
              className="h-7 w-full rounded-lg border border-subtle bg-canvas/70 pl-8 pr-7 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:border-blue-500 focus:bg-surface focus:outline-none"
            />
            {searchQuery && (
              <button
                type="button"
                aria-label="清除控件搜索"
                onClick={() => setSearchQuery("")}
                className="absolute right-2 text-[var(--text-muted)] hover:text-[var(--text-primary)]"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            )}
          </div>

          <div
            role="tree"
            aria-label="UI 控件层级树"
            className="min-h-[150px] flex-1 overflow-auto rounded-xl border border-subtle bg-canvas/40 py-1"
          >
            {matchingSet && matchingSet.size === 0 ? (
              <div className="py-6 text-center text-xs text-[var(--text-muted)]">
                未匹配到符合条件的控件节点
              </div>
            ) : (
              renderTreeNode(hierarchy.root, 0)
            )}
          </div>

          {/* 3. Selected Node Detail & One-Click Locator Copy Card */}
          {selectedNode && (
            <section
              aria-label="选中控件详情与定位符"
              className="max-h-[46%] shrink-0 space-y-2.5 overflow-y-auto rounded-xl border border-subtle bg-canvas/55 p-2.5"
            >
              <div className="flex items-center justify-between gap-2">
                <span className="truncate font-mono text-xs font-semibold text-[var(--text-primary)]">
                  {formatShortClassName(selectedNode.className)}
                </span>
                <div className="flex shrink-0 items-center gap-1.5">
                  <button
                    type="button"
                    disabled={savingElement}
                    onClick={() => void handleSaveToElementLibrary()}
                    data-testid="save-node-to-library-btn"
                    className="inline-flex items-center gap-1 rounded border border-blue-500/35 bg-blue-500/10 px-2 py-0.5 text-[10px] font-semibold text-blue-700 hover:bg-blue-600 hover:text-white dark:text-blue-300 dark:hover:bg-blue-600 dark:hover:text-white disabled:opacity-50"
                  >
                    <BookmarkPlus className="h-2.5 w-2.5" />
                    <span>{savingElement ? "保存中..." : "存入元素库"}</span>
                  </button>
                  <span className="font-mono text-[10px] text-[var(--text-muted)] tabular-nums">
                    [{selectedNode.bounds.left},{selectedNode.bounds.top}][
                    {selectedNode.bounds.right},{selectedNode.bounds.bottom}]
                  </span>
                </div>
              </div>
              {savedElementOk && (
                <div className="text-[10px] font-medium text-emerald-600 dark:text-emerald-400">
                  {savedElementOk}
                </div>
              )}

              {/* Boolean Flags Row */}
              <div className="flex flex-wrap items-center gap-1 text-[10px] font-mono">
                {(
                  [
                    ["clickable", selectedNode.clickable],
                    ["scrollable", selectedNode.scrollable],
                    ["enabled", selectedNode.enabled],
                    ["focusable", selectedNode.focusable],
                  ] as const
                ).map(([flagName, active]) => (
                  <span
                    key={flagName}
                    className={`rounded px-1.5 py-0.5 font-medium ${
                      active
                        ? "bg-blue-500/15 text-blue-700 dark:text-blue-300"
                        : "bg-slate-500/10 text-[var(--text-muted)] opacity-75"
                    }`}
                  >
                    {flagName}:{active ? "true" : "false"}
                  </span>
                ))}
              </div>

              {/* One-Click Copy Locator Pills */}
              <div className="space-y-1.5">
                {locatorItems.map((item) => {
                  const hasVal = item.value.trim().length > 0;
                  const fb =
                    copyFeedback?.key === item.key ? copyFeedback.status : null;

                  return (
                    <div
                      key={item.key}
                      className="rounded-lg border border-subtle bg-surface px-2 py-1.5"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="font-mono text-[10px] font-semibold text-[var(--text-secondary)]">
                          {item.label}
                        </span>
                        <button
                          type="button"
                          disabled={!hasVal}
                          aria-label={`复制 ${item.label}`}
                          onClick={() =>
                            void handleCopyLocator(item.key, item.value)
                          }
                          className="inline-flex items-center gap-1 rounded border border-subtle bg-canvas px-1.5 py-0.5 text-[10px] font-medium text-[var(--text-secondary)] transition-colors hover:border-blue-500/40 hover:text-[var(--text-primary)] disabled:cursor-not-allowed disabled:opacity-40"
                        >
                          {fb === "copied" ? (
                            <>
                              <Check className="h-2.5 w-2.5 text-emerald-500" />
                              <span className="text-emerald-600 dark:text-emerald-400">
                                已复制
                              </span>
                            </>
                          ) : fb === "failed" ? (
                            <span className="text-rose-600 dark:text-rose-400">
                              复制失败
                            </span>
                          ) : (
                            <>
                              <Copy className="h-2.5 w-2.5" />
                              <span>复制</span>
                            </>
                          )}
                        </button>
                      </div>
                      <div className="mt-0.5 truncate font-mono text-[11px] text-[var(--text-primary)]">
                        {hasVal ? (
                          <span title={item.value}>{item.value}</span>
                        ) : (
                          <span className="text-[var(--text-muted)]">--</span>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            </section>
          )}
        </>
      )}
    </div>
  );
};
