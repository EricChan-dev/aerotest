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
