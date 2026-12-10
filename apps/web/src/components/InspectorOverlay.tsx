import type { UIBounds, UIHierarchyResult, UINode } from "@aerotest/protocol";
import React, { useMemo, useRef } from "react";

export interface StageBoxRect {
  left: number;
  top: number;
  width: number;
  height: number;
}

export function formatShortClassName(className: string): string {
  const trimmed = className.trim();
  if (!trimmed) {
    return "View";
  }
  const parts = trimmed.split(".");
  return parts[parts.length - 1] || trimmed;
}

export function formatShortResourceId(resourceId: string): string {
  const trimmed = resourceId.trim();
  if (!trimmed) {
    return "";
  }
  const slashIdx = trimmed.indexOf("/");
  return slashIdx >= 0 ? trimmed.slice(slashIdx + 1) : trimmed;
}

export function countUINodes(root: UINode | null | undefined): number {
  if (!root) {
    return 0;
  }
  let count = 1;
  if (Array.isArray(root.children)) {
    for (const child of root.children) {
      count += countUINodes(child);
    }
  }
  return count;
}

export function findUINodeById(
  root: UINode | null | undefined,
  targetId: string | null | undefined
): UINode | null {
  if (!root || !targetId) {
    return null;
  }
  if (root.id === targetId) {
    return root;
  }
  if (Array.isArray(root.children)) {
    for (const child of root.children) {
      const found = findUINodeById(child, targetId);
      if (found) {
        return found;
      }
    }
  }
  return null;
}

export function collectAncestorIds(
  root: UINode | null | undefined,
  targetId: string | null | undefined
): string[] {
  if (!root || !targetId) {
    return [];
  }
  const trail: string[] = [];

  const dfs = (node: UINode): boolean => {
    if (node.id === targetId) {
      return true;
    }
    if (Array.isArray(node.children)) {
      for (const child of node.children) {
        if (dfs(child)) {
          trail.push(node.id);
          return true;
        }
      }
    }
    return false;
  };

  dfs(root);
  return trail;
}

export function mapBoundsToStage(
  bounds: UIBounds,
  hierarchyWidth: number,
  hierarchyHeight: number,
  stageWidth: number,
  stageHeight: number
): StageBoxRect {
  const safeHW = Math.max(1, hierarchyWidth);
  const safeHH = Math.max(1, hierarchyHeight);
  const safeSW = Math.max(1, stageWidth);
  const safeSH = Math.max(1, stageHeight);

  const scaleX = safeSW / safeHW;
  const scaleY = safeSH / safeHH;

  const left = Math.max(0, Math.min(safeSW, bounds.left * scaleX));
  const top = Math.max(0, Math.min(safeSH, bounds.top * scaleY));
  const right = Math.max(left, Math.min(safeSW, bounds.right * scaleX));
  const bottom = Math.max(top, Math.min(safeSH, bounds.bottom * scaleY));

  return {
    left,
    top,
    width: Math.max(0, right - left),
    height: Math.max(0, bottom - top),
  };
}

function isMeaningfulLeafSemantics(node: UINode): boolean {
  return Boolean(
    node.clickable ||
      node.resourceId.trim() ||
      node.text.trim() ||
      node.contentDesc.trim()
  );
}

/**
 * Hit-tests `(x, y)` in `hierarchy.width × hierarchy.height` device coordinate space,
 * returning the deepest, smallest-area matching UI node.
 */
export function hitTestUINode(
  root: UINode | null | undefined,
  x: number,
  y: number
): UINode | null {
  if (!root || !Number.isFinite(x) || !Number.isFinite(y)) {
    return null;
  }

  let bestNode: UINode | null = null;
  let bestArea = Number.POSITIVE_INFINITY;
  let bestDepth = -1;

  const visit = (node: UINode, depth: number) => {
    const b = node.bounds;
    const w = b.right - b.left;
    const h = b.bottom - b.top;
    const contains =
      w > 0 &&
      h > 0 &&
      x >= b.left &&
      x <= b.right &&
      y >= b.top &&
      y <= b.bottom;

    if (contains) {
      const area = w * h;
      if (area < bestArea) {
        bestNode = node;
        bestArea = area;
        bestDepth = depth;
      } else if (area === bestArea && depth >= bestDepth) {
        // When an empty decorative overlay shares identical bounds with a clickable parent,
        // keep the clickable parent unless the deeper node carries its own semantics.
        const keepClickableParent =
          bestNode !== null &&
          bestNode.clickable &&
          !isMeaningfulLeafSemantics(node);
        if (!keepClickableParent) {
          bestNode = node;
          bestDepth = depth;
        }
      }
    }

    if (Array.isArray(node.children)) {
      for (const child of node.children) {
        visit(child, depth + 1);
      }
    }
  };

  visit(root, 0);
  return bestNode;
}

export interface InspectorOverlayProps {
  hierarchy: UIHierarchyResult | null;
  stageWidth: number;
  stageHeight: number;
  fallbackWidth?: number;
  fallbackHeight?: number;
  pickMode: boolean;
  hoveredNodeId: string | null;
  selectedNodeId: string | null;
  onHoverNode: (nodeId: string | null) => void;
  onSelectNode: (nodeId: string) => void;
}

export const InspectorOverlay: React.FC<InspectorOverlayProps> = ({
  hierarchy,
  stageWidth,
  stageHeight,
  fallbackWidth = 576,
  fallbackHeight = 1440,
  pickMode,
  hoveredNodeId,
  selectedNodeId,
  onHoverNode,
  onSelectNode,
}) => {
  const overlayRef = useRef<HTMLDivElement | null>(null);

  const hierarchyW =
    hierarchy && hierarchy.width > 0 ? hierarchy.width : fallbackWidth;
  const hierarchyH =
    hierarchy && hierarchy.height > 0 ? hierarchy.height : fallbackHeight;

  const hoveredNode = useMemo(
    () => findUINodeById(hierarchy?.root, hoveredNodeId),
    [hierarchy, hoveredNodeId]
  );

  const selectedNode = useMemo(
    () => findUINodeById(hierarchy?.root, selectedNodeId),
    [hierarchy, selectedNodeId]
  );

  const resolveNodeAtClientPoint = (
    clientX: number,
    clientY: number
  ): UINode | null => {
    if (!hierarchy?.root) {
      return null;
    }
    const rect = overlayRef.current?.getBoundingClientRect();
    const effLeft = rect ? rect.left : 0;
    const effTop = rect ? rect.top : 0;
    const effW = rect && rect.width > 0 ? rect.width : stageWidth;
    const effH = rect && rect.height > 0 ? rect.height : stageHeight;
    if (effW <= 0 || effH <= 0) {
      return null;
    }

    const relX = clientX - effLeft;
    const relY = clientY - effTop;
    if (relX < 0 || relY < 0 || relX > effW || relY > effH) {
      return null;
    }

    const deviceX = (relX / effW) * hierarchyW;
    const deviceY = (relY / effH) * hierarchyH;
    return hitTestUINode(hierarchy.root, deviceX, deviceY);
  };

  const hoveredRect =
    hoveredNode && hoveredNode.id !== selectedNodeId
      ? mapBoundsToStage(
          hoveredNode.bounds,
          hierarchyW,
          hierarchyH,
          stageWidth,
          stageHeight
        )
      : null;

  const selectedRect = selectedNode
    ? mapBoundsToStage(
        selectedNode.bounds,
        hierarchyW,
        hierarchyH,
        stageWidth,
        stageHeight
      )
    : null;

  const selectedBoundsW = selectedNode
    ? Math.max(0, selectedNode.bounds.right - selectedNode.bounds.left)
    : 0;
  const selectedBoundsH = selectedNode
    ? Math.max(0, selectedNode.bounds.bottom - selectedNode.bounds.top)
    : 0;

  return (
    <div
      ref={overlayRef}
      data-testid="ui-inspector-overlay"
      aria-label="UI 控件屏幕点选覆盖层"
      onMouseMove={(e) => {
        if (!pickMode) {
          return;
        }
        e.stopPropagation();
        const hit = resolveNodeAtClientPoint(e.clientX, e.clientY);
        const nextId = hit?.id ?? null;
        if (nextId !== hoveredNodeId) {
          onHoverNode(nextId);
        }
      }}
      onMouseLeave={() => {
        if (pickMode && hoveredNodeId !== null) {
          onHoverNode(null);
        }
      }}
      onClick={(e) => {
        if (!pickMode) {
          return;
        }
        e.preventDefault();
        e.stopPropagation();
        const hit = resolveNodeAtClientPoint(e.clientX, e.clientY);
        if (hit) {
          onSelectNode(hit.id);
        }
      }}
      onPointerDown={(e) => {
        if (pickMode) {
          e.stopPropagation();
        }
      }}
      onPointerMove={(e) => {
        if (pickMode) {
          e.stopPropagation();
        }
      }}
      onPointerUp={(e) => {
        if (pickMode) {
          e.stopPropagation();
        }
      }}
      onWheel={(e) => {
        if (pickMode) {
          e.stopPropagation();
        }
      }}
      className={`absolute inset-0 z-20 overflow-hidden rounded-[22px] select-none ${
        pickMode
          ? "pointer-events-auto cursor-crosshair"
          : "pointer-events-none"
      }`}
    >
      {/* Mode indicator pill at top of phone screen when pickMode is active */}
      {pickMode && (
        <div className="pointer-events-none absolute left-1/2 top-2.5 z-30 -translate-x-1/2 whitespace-nowrap rounded-full border border-cyan-400/45 bg-slate-950/80 px-2.5 py-0.5 text-[10px] font-medium text-cyan-200 shadow backdrop-blur-sm">
          {hierarchy
            ? "点选检视模式 · 悬停高亮 / 点击锁定控件"
            : "点选检视模式 · 请先点击右侧「抓取当前控件树」"}
        </div>
      )}

      {/* Hovered Node Dashed Cyan Box */}
      {hoveredNode && hoveredRect && (
        <div
          data-testid="inspector-hover-box"
          style={{
            left: `${hoveredRect.left}px`,
            top: `${hoveredRect.top}px`,
            width: `${hoveredRect.width}px`,
            height: `${hoveredRect.height}px`,
          }}
          className="pointer-events-none absolute border-2 border-dashed border-cyan-400 bg-cyan-400/15 transition-[left,top,width,height] duration-75"
        >
          <span
            className={`pointer-events-none absolute left-0 max-w-[200px] truncate rounded bg-cyan-950/90 px-1.5 py-0.5 font-mono text-[9px] font-medium text-cyan-200 shadow ${
              hoveredRect.top >= 18 ? "-top-4" : "top-0.5"
            }`}
          >
            {formatShortClassName(hoveredNode.className)}
            {hoveredNode.resourceId
              ? `#${formatShortResourceId(hoveredNode.resourceId)}`
              : ""}
          </span>
        </div>
      )}

      {/* Selected Node Crisp Solid Blue Box + Dimension Tag */}
      {selectedNode && selectedRect && (
        <div
          data-testid="inspector-selected-box"
          style={{
            left: `${selectedRect.left}px`,
            top: `${selectedRect.top}px`,
            width: `${selectedRect.width}px`,
            height: `${selectedRect.height}px`,
          }}
          className="pointer-events-none absolute border-2 border-blue-500 bg-blue-500/18 shadow-[0_0_0_1px_rgba(37,99,235,0.45)]"
        >
          <span
            data-testid="inspector-selected-tag"
            className={`pointer-events-none absolute left-0 z-10 whitespace-nowrap rounded bg-blue-600 px-1.5 py-0.5 font-mono text-[9px] font-semibold text-white shadow ${
              selectedRect.top >= 20 ? "-top-5" : "top-0.5"
            }`}
          >
            {formatShortClassName(selectedNode.className)} · {selectedBoundsW}×
            {selectedBoundsH}
          </span>
        </div>
      )}
    </div>
  );
};
