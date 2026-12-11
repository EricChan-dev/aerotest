import {
  ScrollEventPayload,
  TouchAction,
  TouchEventPayload,
} from "@aerotest/protocol";

export interface SurfaceRectLike {
  left: number;
  top: number;
  width: number;
  height: number;
}

export interface StageRect extends SurfaceRectLike {
  scale: number;
}

export interface MappedCodedPoint {
  x: number;
  y: number;
  inside: boolean;
  screenWidth: number;
  screenHeight: number;
}

export function computeStageRect(
  containerW: number,
  containerH: number,
  codedW: number,
  codedH: number
): StageRect {
  if (
    !Number.isFinite(containerW) ||
    !Number.isFinite(containerH) ||
    !Number.isFinite(codedW) ||
    !Number.isFinite(codedH) ||
    containerW <= 0 ||
    containerH <= 0 ||
    codedW <= 0 ||
    codedH <= 0
  ) {
    return { left: 0, top: 0, width: 0, height: 0, scale: 0 };
  }

  const scale = Math.min(containerW / codedW, containerH / codedH);
  const width = codedW * scale;
  const height = codedH * scale;
  const left = (containerW - width) / 2;
  const top = (containerH - height) / 2;

  return { left, top, width, height, scale };
}

export function mapClientToCodedPoint(
  clientX: number,
  clientY: number,
  canvasRect: SurfaceRectLike,
  codedW: number,
  codedH: number
): MappedCodedPoint {
  const safeW = Math.max(0, Math.trunc(codedW));
  const safeH = Math.max(0, Math.trunc(codedH));

  if (
    safeW <= 0 ||
    safeH <= 0 ||
    canvasRect.width <= 0 ||
    canvasRect.height <= 0 ||
    !Number.isFinite(clientX) ||
    !Number.isFinite(clientY)
  ) {
    return {
      x: 0,
      y: 0,
      inside: false,
      screenWidth: safeW,
      screenHeight: safeH,
    };
  }

  const relX = clientX - canvasRect.left;
  const relY = clientY - canvasRect.top;
  const inside =
    relX >= 0 &&
    relX <= canvasRect.width &&
    relY >= 0 &&
    relY <= canvasRect.height;

  const normX = relX / canvasRect.width;
  const normY = relY / canvasRect.height;

  const x = Math.min(safeW - 1, Math.max(0, Math.floor(normX * safeW)));
  const y = Math.min(safeH - 1, Math.max(0, Math.floor(normY * safeH)));

  return {
    x,
    y,
    inside,
    screenWidth: safeW,
    screenHeight: safeH,
  };
}

function normalizePointerId(pointerId: number): number {
  return (Math.trunc(pointerId) >>> 0) || 1;
}

function normalizePressure(rawPressure: number | undefined): number {
  if (typeof rawPressure !== "number" || !Number.isFinite(rawPressure) || rawPressure <= 0) {
    return 65535;
  }
  return Math.min(65535, Math.max(1, Math.round(Math.min(1, rawPressure) * 65535)));
}

export function normalizeWheelDeltaPx(delta: number, deltaMode = 0): number {
  if (!Number.isFinite(delta) || delta === 0) {
    return 0;
  }
  if (deltaMode === 1) {
    // DOM_DELTA_LINE (Firefox default) -> 32px per line
    return delta * 32;
  }
  if (deltaMode === 2) {
    // DOM_DELTA_PAGE -> 320px per page
    return delta * 320;
  }
  // DOM_DELTA_PIXEL (0)
  return delta;
}

function wheelDeltaToScrollSteps(delta: number, deltaMode = 0): number {
  const pxDelta = normalizeWheelDeltaPx(delta, deltaMode);
  if (!Number.isFinite(pxDelta) || Math.abs(pxDelta) < 1) {
    return 0;
  }
  const steps = Math.max(1, Math.min(8, Math.round(Math.abs(pxDelta) / 60)));
  return pxDelta > 0 ? -steps : steps;
}

export interface TouchSurfaceBinderOptions {
  element: HTMLElement;
  getCodedSize: () => { width: number; height: number } | null;
  getSurfaceRect?: () => SurfaceRectLike;
  onTouch: (ev: TouchEventPayload) => void;
  onScroll: (ev: ScrollEventPayload) => void;
  requestFrame?: (cb: FrameRequestCallback) => number;
  cancelFrame?: (handle: number) => void;
}

/**
 * Binds Pointer Events (with setPointerCapture and requestAnimationFrame move coalescing)
 * and non-passive wheel scrolling onto a remote screen stage element.
 */
export class TouchSurfaceBinder {
  private readonly element: HTMLElement;
  private readonly getCodedSize: () => { width: number; height: number } | null;
  private readonly getSurfaceRect: () => SurfaceRectLike;
  private readonly onTouch: (ev: TouchEventPayload) => void;
  private readonly onScroll: (ev: ScrollEventPayload) => void;
  private readonly requestFrame: (cb: FrameRequestCallback) => number;
  private readonly cancelFrame: (handle: number) => void;

  private readonly activePointers = new Set<number>();
  private readonly pendingMoves = new Map<number, TouchEventPayload>();
  private rafHandle: number | null = null;
  private destroyed = false;

  constructor(opts: TouchSurfaceBinderOptions) {
    this.element = opts.element;
    this.getCodedSize = opts.getCodedSize;
    this.getSurfaceRect =
      opts.getSurfaceRect ?? (() => this.element.getBoundingClientRect());
    this.onTouch = opts.onTouch;
    this.onScroll = opts.onScroll;
    this.requestFrame =
      opts.requestFrame ??
      ((cb: FrameRequestCallback) => window.requestAnimationFrame(cb));
    this.cancelFrame =
      opts.cancelFrame ?? ((id: number) => window.cancelAnimationFrame(id));

    this.element.style.touchAction = "none";
    this.element.style.userSelect = "none";
    (
      this.element.style as CSSStyleDeclaration & { webkitUserSelect?: string }
    ).webkitUserSelect = "none";

    this.element.addEventListener("pointerdown", this.handlePointerDown);
    this.element.addEventListener("pointermove", this.handlePointerMove);
    this.element.addEventListener("pointerup", this.handlePointerUp);
    this.element.addEventListener("pointercancel", this.handlePointerCancel);
    this.element.addEventListener("wheel", this.handleWheel, { passive: false });
  }

  private resolvePoint(clientX: number, clientY: number): MappedCodedPoint | null {
    const coded = this.getCodedSize();
    if (!coded || coded.width <= 0 || coded.height <= 0) {
      return null;
    }
    return mapClientToCodedPoint(
      clientX,
      clientY,
      this.getSurfaceRect(),
      coded.width,
      coded.height
    );
  }

  private readonly handlePointerDown = (e: PointerEvent): void => {
    if (this.destroyed) {
      return;
    }
    if (e.pointerType === "mouse" && e.button !== 0) {
      return;
    }
    const pt = this.resolvePoint(e.clientX, e.clientY);
    if (!pt || !pt.inside) {
      return;
    }

    e.preventDefault();
    this.activePointers.add(e.pointerId);
    if (typeof this.element.setPointerCapture === "function") {
      try {
        this.element.setPointerCapture(e.pointerId);
      } catch {
        // Synthetic events in jsdom may not register active hardware pointer IDs
      }
    }

    this.onTouch({
      action: TouchAction.Down,
      pointerId: normalizePointerId(e.pointerId),
      x: pt.x,
      y: pt.y,
      screenWidth: pt.screenWidth,
      screenHeight: pt.screenHeight,
      pressure: normalizePressure(e.pressure),
    });
  };

  private readonly handlePointerMove = (e: PointerEvent): void => {
    if (this.destroyed || !this.activePointers.has(e.pointerId)) {
      return;
    }
    const pt = this.resolvePoint(e.clientX, e.clientY);
    if (!pt) {
      return;
    }

    this.pendingMoves.set(e.pointerId, {
      action: TouchAction.Move,
      pointerId: normalizePointerId(e.pointerId),
      x: pt.x,
      y: pt.y,
      screenWidth: pt.screenWidth,
      screenHeight: pt.screenHeight,
      pressure: normalizePressure(e.pressure),
    });

    if (this.rafHandle === null) {
      this.rafHandle = this.requestFrame(this.flushPendingMoves);
    }
  };

  private readonly flushPendingMoves = (): void => {
    this.rafHandle = null;
    if (this.destroyed || this.pendingMoves.size === 0) {
      this.pendingMoves.clear();
      return;
    }
    const batch = Array.from(this.pendingMoves.values());
    this.pendingMoves.clear();
    for (const move of batch) {
      this.onTouch(move);
    }
  };

  private finishPointer(e: PointerEvent, action: TouchAction.Up | TouchAction.Cancel): void {
    if (this.destroyed || !this.activePointers.has(e.pointerId)) {
      return;
    }
    this.activePointers.delete(e.pointerId);

    const pendingMove = this.pendingMoves.get(e.pointerId);
    this.pendingMoves.delete(e.pointerId);
    if (this.pendingMoves.size === 0 && this.rafHandle !== null) {
      this.cancelFrame(this.rafHandle);
      this.rafHandle = null;
    }

    if (action === TouchAction.Up && pendingMove) {
      this.onTouch(pendingMove);
    }

    if (typeof this.element.releasePointerCapture === "function") {
      try {
        this.element.releasePointerCapture(e.pointerId);
      } catch {
        // Ignore if pointer capture was already released
      }
    }

    const pt = this.resolvePoint(e.clientX, e.clientY);
    if (!pt) {
      return;
    }

    this.onTouch({
      action,
      pointerId: normalizePointerId(e.pointerId),
      x: pt.x,
      y: pt.y,
      screenWidth: pt.screenWidth,
      screenHeight: pt.screenHeight,
      pressure: 0,
    });
  }

  private readonly handlePointerUp = (e: PointerEvent): void => {
    this.finishPointer(e, TouchAction.Up);
  };

  private readonly handlePointerCancel = (e: PointerEvent): void => {
    this.finishPointer(e, TouchAction.Cancel);
  };

  private readonly handleWheel = (e: WheelEvent): void => {
    if (this.destroyed) {
      return;
    }
    const pt = this.resolvePoint(e.clientX, e.clientY);
    if (!pt || !pt.inside) {
      return;
    }

    e.preventDefault();
    const mode = typeof e.deltaMode === "number" ? e.deltaMode : 0;
    const hScroll = wheelDeltaToScrollSteps(e.deltaX, mode);
    const vScroll = wheelDeltaToScrollSteps(e.deltaY, mode);
    if (hScroll === 0 && vScroll === 0) {
      return;
    }

    this.onScroll({
      x: pt.x,
      y: pt.y,
      screenWidth: pt.screenWidth,
      screenHeight: pt.screenHeight,
      hScroll,
      vScroll,
    });
  };

  destroy(): void {
    if (this.destroyed) {
      return;
    }
    this.destroyed = true;

    if (this.rafHandle !== null) {
      this.cancelFrame(this.rafHandle);
      this.rafHandle = null;
    }
    this.pendingMoves.clear();
    this.activePointers.clear();

    this.element.removeEventListener("pointerdown", this.handlePointerDown);
    this.element.removeEventListener("pointermove", this.handlePointerMove);
    this.element.removeEventListener("pointerup", this.handlePointerUp);
    this.element.removeEventListener("pointercancel", this.handlePointerCancel);
    this.element.removeEventListener("wheel", this.handleWheel);
  }
}
