import type {
  LocatorStrategy,
  SemanticTarget,
  StepType,
  TestStep,
  UIHierarchyResult,
  UINode,
} from "@aerotest/protocol";
import {
  formatShortClassName,
  formatShortResourceId,
  hitTestUINode,
} from "../../components/InspectorOverlay";

export const RECORDER_TAP_DEADZONE_PX = 12;
export const RECORDER_LONG_PRESS_MS = 500;
export const UI_SETTLE_REFRESH_MS = 450;

export const STEP_TYPE_OPTIONS: Array<{ value: StepType; label: string }> = [
  { value: "tap", label: "单击 (tap)" },
  { value: "doubleTap", label: "双击 (doubleTap)" },
  { value: "longPress", label: "长按 (longPress)" },
  { value: "swipe", label: "滑动 (swipe)" },
  { value: "inputText", label: "输入文本 (inputText)" },
  { value: "clearText", label: "清空文本 (clearText)" },
  { value: "keyEvent", label: "按键事件 (keyEvent)" },
  { value: "launchApp", label: "启动应用 (launchApp)" },
  { value: "stopApp", label: "停止应用 (stopApp)" },
  { value: "waitMs", label: "固定等待 (waitMs)" },
  { value: "assertExists", label: "断言控件存在 (assertExists)" },
  { value: "assertTextContains", label: "断言文本包含 (assertTextContains)" },
  { value: "screenshot", label: "截取屏幕 (screenshot)" },
  { value: "extractText", label: "提取控件文本 -> 变量 (extractText)" },
  { value: "ifExistsTap", label: "可选条件点击 (ifExistsTap)" },
  { value: "includeCase", label: "嵌套公共子用例 (includeCase)" },
];

export const LOCATOR_STRATEGY_OPTIONS: Array<{
  value: LocatorStrategy;
  label: string;
}> = [
  { value: "id", label: "ID / Resource-ID" },
  { value: "accessibilityId", label: "Accessibility ID" },
  { value: "text", label: "文本 (Text)" },
  { value: "xpath", label: "XPath" },
  { value: "semantic", label: "多维语义 (Semantic)" },
  { value: "coordinates", label: "归一化坐标 (Coordinates)" },
];

export type ClassifiedTouchGesture = "tap" | "longPress" | "swipe";

/**
 * Classifies a pointer Down->Up gesture using a strict 12 device-pixel jitter deadzone:
 * - displacement < 12px & duration < 500ms -> "tap"
 * - displacement < 12px & duration >= 500ms -> "longPress"
 * - displacement >= 12px -> "swipe"
 */
export function classifyTouchGesture(
  downX: number,
  downY: number,
  upX: number,
  upY: number,
  durationMs: number
): ClassifiedTouchGesture {
  const disp = Math.hypot(upX - downX, upY - downY);
  if (disp < RECORDER_TAP_DEADZONE_PX) {
    return durationMs >= RECORDER_LONG_PRESS_MS ? "longPress" : "tap";
  }
  return "swipe";
}

export function clampNorm(val: number): number {
  if (!Number.isFinite(val)) {
    return 0.5;
  }
  const clamped = Math.min(1, Math.max(0, val));
  return Math.round(clamped * 10000) / 10000;
}

export interface SemanticBinding {
  strategy: LocatorStrategy;
  selector: string;
  target: SemanticTarget;
  matchedNode: UINode | null;
  labelHint: string;
}

export function extractNodeSemanticBinding(
  node: UINode,
  normX?: number,
  normY?: number
): SemanticBinding {
  const resourceId = node.resourceId.trim();
  const resourceIdTail = resourceId ? formatShortResourceId(resourceId) : "";
  const text = node.text.trim();
  const contentDesc = node.contentDesc.trim();
  const className = node.className.trim();
  const xpath = node.locators?.xpath?.trim() || "";
  const semanticFingerprint = node.locators?.semanticFingerprint?.trim() || "";

  const target: SemanticTarget = {
    packageName: node.packageName.trim() || undefined,
    resourceId: resourceId || undefined,
    resourceIdTail: resourceIdTail || undefined,
    text: text || undefined,
    contentDesc: contentDesc || undefined,
    className: className || undefined,
    semanticFingerprint: semanticFingerprint || undefined,
    normX: normX !== undefined ? clampNorm(normX) : undefined,
    normY: normY !== undefined ? clampNorm(normY) : undefined,
  };

  const byId = node.locators?.byId?.trim() || resourceId;
  const byAcc = node.locators?.byAccessibilityId?.trim() || contentDesc;
  const byText = node.locators?.byText?.trim() || text;

  let strategy: LocatorStrategy = "semantic";
  let selector = semanticFingerprint || className || "View";

  if (byId) {
    strategy = "id";
    selector = byId;
  } else if (byAcc) {
    strategy = "accessibilityId";
    selector = byAcc;
  } else if (byText) {
    strategy = "text";
    selector = byText;
  } else if (xpath) {
    strategy = "xpath";
    selector = xpath;
  }

  const labelHint =
    text ||
    contentDesc ||
    (resourceIdTail ? `#${resourceIdTail}` : "") ||
    formatShortClassName(className);

  return {
    strategy,
    selector,
    target,
    matchedNode: node,
    labelHint,
  };
}

/**
 * Resolves `(x, y)` in `(screenWidth × screenHeight)` device touch space against
 * the latest background-cached `UIHierarchyResult` with zero network wait.
 */
export function extractSemanticBindingAtPoint(
  hierarchy: UIHierarchyResult | null | undefined,
  x: number,
  y: number,
  screenWidth: number,
  screenHeight: number
): SemanticBinding {
  const safeW = Math.max(1, screenWidth || hierarchy?.width || 1080);
  const safeH = Math.max(1, screenHeight || hierarchy?.height || 1920);
  const normX = clampNorm(x / safeW);
  const normY = clampNorm(y / safeH);

  if (hierarchy?.root) {
    const hierW = hierarchy.width > 0 ? hierarchy.width : safeW;
    const hierH = hierarchy.height > 0 ? hierarchy.height : safeH;
    const hit = hitTestUINode(hierarchy.root, normX * hierW, normY * hierH);
    const hasRootSemantics = Boolean(
      hit &&
        (hit.id !== hierarchy.root.id ||
          hit.resourceId.trim() ||
          hit.text.trim() ||
          hit.contentDesc.trim())
    );
    if (hit && hasRootSemantics) {
      return extractNodeSemanticBinding(hit, normX, normY);
    }
  }

  const coordLabel = `(${Math.round(normX * 100)}%, ${Math.round(normY * 100)}%)`;
  return {
    strategy: "coordinates",
    selector: `${normX},${normY}`,
    target: {
      normX,
      normY,
    },
    matchedNode: null,
    labelHint: coordLabel,
  };
}

let stepSeq = 1;
export function nextDraftStepId(): string {
  return `rec_step_${Date.now()}_${stepSeq++}`;
}

export function buildRecordedTouchStep(params: {
  order: number;
  downX: number;
  downY: number;
  upX: number;
  upY: number;
  screenWidth: number;
  screenHeight: number;
  durationMs: number;
  hierarchy: UIHierarchyResult | null;
}): TestStep {
  const {
    order,
    downX,
    downY,
    upX,
    upY,
    screenWidth,
    screenHeight,
    durationMs,
    hierarchy,
  } = params;

  const gesture = classifyTouchGesture(downX, downY, upX, upY, durationMs);
  const binding = extractSemanticBindingAtPoint(
    hierarchy,
    downX,
    downY,
    screenWidth,
    screenHeight
  );

  const safeW = Math.max(1, screenWidth || hierarchy?.width || 1080);
  const safeH = Math.max(1, screenHeight || hierarchy?.height || 1920);
  const endNormX = clampNorm(upX / safeW);
  const endNormY = clampNorm(upY / safeH);

  if (gesture === "swipe") {
    return {
      id: nextDraftStepId(),
      order,
      name: `滑动 ${binding.labelHint}`,
      type: "swipe",
      strategy: "coordinates",
      selector: `${binding.target.normX ?? 0.5},${binding.target.normY ?? 0.5}->${endNormX},${endNormY}`,
      target: binding.target,
      endNormX,
      endNormY,
      durationMs: Math.min(3000, Math.max(180, Math.round(durationMs))),
      onError: "abort",
    };
  }

  if (gesture === "longPress") {
    return {
      id: nextDraftStepId(),
      order,
      name: `长按 ${binding.labelHint}`,
      type: "longPress",
      strategy: binding.strategy,
      selector: binding.selector,
      target: binding.target,
      durationMs: Math.min(4000, Math.max(600, Math.round(durationMs))),
      onError: "abort",
    };
  }

  return {
    id: nextDraftStepId(),
    order,
    name: `点击 ${binding.labelHint}`,
    type: "tap",
    strategy: binding.strategy,
    selector: binding.selector,
    target: binding.target,
    onError: "abort",
  };
}

const NO_LOCATOR_STEP_TYPES = new Set<StepType>([
  "waitMs",
  "keyEvent",
  "launchApp",
  "stopApp",
  "screenshot",
  "includeCase",
]);

/**
 * Normalizes `step.strategy` and companion fields whenever `step.type` changes in visual editors:
 * - "swipe" -> strategy: "coordinates" with default/editable target.normX/normY & endNormX/endNormY
 * - "assertTextContains" with empty selector -> strategy: "text"
 * - "waitMs" | "keyEvent" | "launchApp" | "stopApp" | "screenshot" -> clear strategy/selector/elementId/target
 */
export function normalizeStepOnTypeChange(
  step: TestStep,
  nextType: StepType
): TestStep {
  if (NO_LOCATOR_STEP_TYPES.has(nextType)) {
    return {
      ...step,
      type: nextType,
      strategy: undefined,
      selector: undefined,
      elementId: undefined,
      target: undefined,
      saveAs: undefined,
      extractPattern: undefined,
      refCaseId: nextType === "includeCase" ? step.refCaseId : undefined,
      durationMs:
        nextType === "waitMs"
          ? step.durationMs && step.durationMs > 0
            ? step.durationMs
            : 1000
          : step.durationMs,
      keyCode:
        nextType === "keyEvent" ? (step.keyCode ?? 4) : step.keyCode,
    };
  }

  if (nextType === "swipe") {
    const startX =
      typeof step.target?.normX === "number" &&
      Number.isFinite(step.target.normX)
        ? clampNorm(step.target.normX)
        : 0.5;
    const startY =
      typeof step.target?.normY === "number" &&
      Number.isFinite(step.target.normY)
        ? clampNorm(step.target.normY)
        : 0.75;
    const endX =
      typeof step.endNormX === "number" && Number.isFinite(step.endNormX)
        ? clampNorm(step.endNormX)
        : 0.5;
    const endY =
      typeof step.endNormY === "number" && Number.isFinite(step.endNormY)
        ? clampNorm(step.endNormY)
        : 0.25;
    return {
      ...step,
      type: "swipe",
      strategy: "coordinates",
      elementId: undefined,
      target: {
        ...(step.target ?? {}),
        normX: startX,
        normY: startY,
      },
      endNormX: endX,
      endNormY: endY,
      selector: `${startX},${startY}->${endX},${endY}`,
      durationMs:
        step.durationMs && step.durationMs > 0 ? step.durationMs : 350,
    };
  }

  if (nextType === "assertTextContains") {
    const hasSelector = Boolean(step.selector?.trim());
    return {
      ...step,
      type: "assertTextContains",
      strategy: hasSelector ? step.strategy || "text" : "text",
      target: hasSelector ? step.target : undefined,
    };
  }

  if (nextType === "ifExistsTap") {
    return {
      ...step,
      type: "ifExistsTap",
      strategy: step.strategy || "text",
      refCaseId: undefined,
      saveAs: undefined,
      extractPattern: undefined,
    };
  }

  return {
    ...step,
    type: nextType,
    strategy: step.strategy || "id",
    refCaseId: undefined,
    saveAs: nextType === "extractText" ? step.saveAs : undefined,
    extractPattern:
      nextType === "extractText" ? step.extractPattern : undefined,
  };
}

/**
 * Normalizes step orders and locator fields right before persisting a TestCase:
 * - Re-indexes `order: idx + 1`
 * - Clears `strategy`/`selector` on non-locator step types
 * - Clears `strategy` on `inputText` | `clearText` when both `selector` and `elementId` are empty
 * - Ensures `strategy: "text"` on `assertTextContains` when `selector` is empty
 */
export function normalizeStepsForSave(list: TestStep[]): TestStep[] {
  return list.map((raw, idx) => {
    const step: TestStep = {
      ...raw,
      order: idx + 1,
    };

    if (step.type !== "includeCase") {
      delete step.refCaseId;
    } else if (step.refCaseId) {
      step.refCaseId = step.refCaseId.trim();
    }

    if (step.type !== "extractText") {
      delete step.saveAs;
      delete step.extractPattern;
    } else {
      if (step.saveAs) {
        step.saveAs = step.saveAs.trim();
      }
      if (step.extractPattern?.trim()) {
        step.extractPattern = step.extractPattern.trim();
      } else {
        delete step.extractPattern;
      }
    }

    if (NO_LOCATOR_STEP_TYPES.has(step.type)) {
      delete step.strategy;
      delete step.selector;
      delete step.elementId;
      delete step.target;
      return step;
    }

    if (step.type === "swipe") {
      const startX = clampNorm(step.target?.normX ?? 0.5);
      const startY = clampNorm(step.target?.normY ?? 0.75);
      const endX = clampNorm(step.endNormX ?? 0.5);
      const endY = clampNorm(step.endNormY ?? 0.25);
      step.strategy = step.strategy || "coordinates";
      if (step.strategy === "coordinates") {
        step.target = {
          ...(step.target ?? {}),
          normX: startX,
          normY: startY,
        };
        step.endNormX = endX;
        step.endNormY = endY;
        step.selector = `${startX},${startY}->${endX},${endY}`;
      }
      return step;
    }

    if (step.type === "assertTextContains" && !step.selector?.trim()) {
      step.strategy = "text";
      delete step.target;
      return step;
    }

    if (
      (step.type === "inputText" || step.type === "clearText") &&
      !step.selector?.trim() &&
      !step.elementId?.trim()
    ) {
      delete step.strategy;
      delete step.selector;
      delete step.target;
      return step;
    }

    return step;
  });
}
