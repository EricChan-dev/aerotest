import { describe, expect, it, vi } from "vitest";
import {
  ScrollEventPayload,
  TouchAction,
  TouchEventPayload,
} from "@aerotest/protocol";
import {
  computeStageRect,
  mapClientToCodedPoint,
  normalizeWheelDeltaPx,
  TouchSurfaceBinder,
} from "./touchMapper";

describe("computeStageRect & mapClientToCodedPoint", () => {
  it("computes exact letterboxed stage rect for Qin 2 Pro 576x1440 portrait in wide desktop stage", () => {
    const stage = computeStageRect(1000, 800, 576, 1440);
    // scale = min(1000/576, 800/1440) = 800/1440 = 5/9 -> width=320, height=800, left=340, top=0
    expect(stage.width).toBeCloseTo(320, 5);
    expect(stage.height).toBeCloseTo(800, 5);
    expect(stage.left).toBeCloseTo(340, 5);
    expect(stage.top).toBeCloseTo(0, 5);

    // Top-left inside video surface
    const tl = mapClientToCodedPoint(340, 0, stage, 576, 1440);
    expect(tl).toEqual({
      x: 0,
      y: 0,
      inside: true,
      screenWidth: 576,
      screenHeight: 1440,
    });

    // Exact center (clientX=500, clientY=400) -> (288, 720)
    const center = mapClientToCodedPoint(500, 400, stage, 576, 1440);
    expect(center).toEqual({
      x: 288,
      y: 720,
      inside: true,
      screenWidth: 576,
      screenHeight: 1440,
    });

    // Bottom-right boundary clamps cleanly to [575, 1439]
    const br = mapClientToCodedPoint(660, 800, stage, 576, 1440);
    expect(br).toEqual({
      x: 575,
      y: 1439,
      inside: true,
      screenWidth: 576,
      screenHeight: 1440,
    });

    // Click in left letterbox black bar -> inside=false, clamped x=0
    const leftBar = mapClientToCodedPoint(120, 400, stage, 576, 1440);
    expect(leftBar.inside).toBe(false);
    expect(leftBar.x).toBe(0);
    expect(leftBar.y).toBe(720);
  });

  it("computes pillarboxed/letterboxed stage rect for rotated 1440x576 landscape", () => {
    const stage = computeStageRect(720, 900, 1440, 576);
    // scale = min(720/1440, 900/576) = 0.5 -> width=720, height=288, left=0, top=306
    expect(stage.width).toBeCloseTo(720, 5);
    expect(stage.height).toBeCloseTo(288, 5);
    expect(stage.left).toBeCloseTo(0, 5);
    expect(stage.top).toBeCloseTo(306, 5);

    const topBar = mapClientToCodedPoint(360, 100, stage, 1440, 576);
    expect(topBar.inside).toBe(false);
    expect(topBar.y).toBe(0);

    const mid = mapClientToCodedPoint(360, 306 + 144, stage, 1440, 576);
    expect(mid).toEqual({
      x: 720,
      y: 288,
      inside: true,
      screenWidth: 1440,
      screenHeight: 576,
    });
  });

  it("handles zero or invalid dimensions safely", () => {
    expect(computeStageRect(0, 800, 576, 1440)).toEqual({
      left: 0,
      top: 0,
      width: 0,
      height: 0,
      scale: 0,
    });
    expect(
      mapClientToCodedPoint(10, 10, { left: 0, top: 0, width: 0, height: 0 }, 576, 1440)
    ).toEqual({
      x: 0,
      y: 0,
      inside: false,
      screenWidth: 576,
      screenHeight: 1440,
    });
  });
});

describe("TouchSurfaceBinder", () => {
  function dispatchPointer(
    target: HTMLElement,
    type: string,
    init: {
      pointerId?: number;
      clientX: number;
      clientY: number;
      button?: number;
      pointerType?: string;
      pressure?: number;
    }
  ) {
    const ev = new Event(type, { bubbles: true, cancelable: true }) as Event & {
      pointerId: number;
      clientX: number;
      clientY: number;
      button: number;
      pointerType: string;
      pressure: number;
    };
    Object.assign(ev, {
      pointerId: init.pointerId ?? 1,
      clientX: init.clientX,
      clientY: init.clientY,
      button: init.button ?? 0,
      pointerType: init.pointerType ?? "mouse",
      pressure: init.pressure ?? 0.5,
    });
    target.dispatchEvent(ev);
    return ev;
  }

  it("captures pointer, coalesces high-Hz pointermove via rAF, clamps outside drag, and cleans up on destroy()", () => {
    const el = document.createElement("div");
    el.getBoundingClientRect = () =>
      ({
        left: 100,
        top: 50,
        width: 288,
        height: 720,
        right: 388,
        bottom: 770,
        x: 100,
        y: 50,
        toJSON: () => ({}),
      }) as DOMRect;

    const setCaptureSpy = vi.fn();
    const releaseCaptureSpy = vi.fn();
    el.setPointerCapture = setCaptureSpy;
    el.releasePointerCapture = releaseCaptureSpy;

    const touches: TouchEventPayload[] = [];
    const scrolls: ScrollEventPayload[] = [];

    let nextRafHandle = 1;
    const rafQueue = new Map<number, FrameRequestCallback>();
    const requestFrame = vi.fn((cb: FrameRequestCallback) => {
      const id = nextRafHandle++;
      rafQueue.set(id, cb);
      return id;
    });
    const cancelFrame = vi.fn((id: number) => {
      rafQueue.delete(id);
    });
    const flushRaf = () => {
      const entries = Array.from(rafQueue.entries());
      rafQueue.clear();
      for (const [, cb] of entries) {
        cb(16.6);
      }
    };

    const binder = new TouchSurfaceBinder({
      element: el,
      getCodedSize: () => ({ width: 576, height: 1440 }),
      onTouch: (t) => touches.push(t),
      onScroll: (s) => scrolls.push(s),
      requestFrame,
      cancelFrame,
    });

    // Hover move without pointerdown must be ignored
    dispatchPointer(el, "pointermove", { clientX: 200, clientY: 200 });
    flushRaf();
    expect(touches).toHaveLength(0);

    // Click outside surface rect must be ignored
    dispatchPointer(el, "pointerdown", { clientX: 20, clientY: 200 });
    expect(touches).toHaveLength(0);

    // Valid pointerdown inside surface (100 + 144 = 244 -> x=288, 50 + 360 = 410 -> y=720)
    dispatchPointer(el, "pointerdown", { pointerId: 7, clientX: 244, clientY: 410, pressure: 1 });
    expect(setCaptureSpy).toHaveBeenCalledWith(7);
    expect(touches).toHaveLength(1);
    expect(touches[0]).toEqual({
      action: TouchAction.Down,
      pointerId: 7,
      x: 288,
      y: 720,
      screenWidth: 576,
      screenHeight: 1440,
      pressure: 65535,
    });

    // 5 high-frequency gaming mouse moves within a single animation frame -> at most 1 rAF scheduled & 1 Move emitted!
    for (let i = 1; i <= 5; i++) {
      dispatchPointer(el, "pointermove", {
        pointerId: 7,
        clientX: 244 + i * 50, // i=5 -> 494 > right edge 388 -> clamps to x=575!
        clientY: 410 + i * 100, // i=5 -> 910 > bottom edge 770 -> clamps to y=1439!
        pressure: 0.8,
      });
    }
    expect(requestFrame).toHaveBeenCalledTimes(1);
    expect(touches).toHaveLength(1); // Not emitted until rAF fires

    flushRaf();
    expect(touches).toHaveLength(2);
    expect(touches[1]?.action).toBe(TouchAction.Move);
    expect(touches[1]?.x).toBe(575);
    expect(touches[1]?.y).toBe(1439);

    // Pointerup outside surface still delivers clamped UP thanks to pointer capture
    dispatchPointer(el, "pointerup", { pointerId: 7, clientX: 500, clientY: 950 });
    expect(touches).toHaveLength(3);
    expect(touches[2]).toEqual({
      action: TouchAction.Up,
      pointerId: 7,
      x: 575,
      y: 1439,
      screenWidth: 576,
      screenHeight: 1440,
      pressure: 0,
    });

    // Wheel inside surface prevents default and emits ScrollEventPayload
    const wheelEv = new WheelEvent("wheel", {
      bubbles: true,
      cancelable: true,
      clientX: 244,
      clientY: 410,
      deltaY: 120,
    });
    el.dispatchEvent(wheelEv);
    expect(wheelEv.defaultPrevented).toBe(true);
    expect(scrolls).toHaveLength(1);
    expect(scrolls[0]?.x).toBe(288);
    expect(scrolls[0]?.y).toBe(720);
    expect(scrolls[0]?.vScroll).toBeLessThan(0);

    // Start a drag with pending rAF, then call destroy() -> pending rAF must be canceled and all listeners detached!
    dispatchPointer(el, "pointerdown", { pointerId: 9, clientX: 200, clientY: 200 });
    dispatchPointer(el, "pointermove", { pointerId: 9, clientX: 220, clientY: 240 });
    expect(rafQueue.size).toBe(1);

    const countBeforeDestroy = touches.length;
    binder.destroy();
    expect(cancelFrame).toHaveBeenCalledTimes(1);
    expect(rafQueue.size).toBe(0);

    // Subsequent events after destroy() must do nothing
    dispatchPointer(el, "pointerdown", { pointerId: 10, clientX: 200, clientY: 200 });
    el.dispatchEvent(
      new WheelEvent("wheel", { bubbles: true, cancelable: true, clientX: 200, clientY: 200, deltaY: 120 })
    );
    expect(touches).toHaveLength(countBeforeDestroy);
    expect(scrolls).toHaveLength(1);
  });

  it("applies Safari touchAction/userSelect lockdown and normalizes Firefox DOM_DELTA_LINE / DOM_DELTA_PAGE wheel events", () => {
    expect(normalizeWheelDeltaPx(40, 0)).toBe(40);
    expect(normalizeWheelDeltaPx(6, 1)).toBe(192);
    expect(normalizeWheelDeltaPx(-1, 2)).toBe(-320);

    const el = document.createElement("div");
    el.getBoundingClientRect = () =>
      ({
        left: 0,
        top: 0,
        width: 288,
        height: 720,
        right: 288,
        bottom: 720,
        x: 0,
        y: 0,
        toJSON: () => ({}),
      }) as DOMRect;

    const scrolls: ScrollEventPayload[] = [];
    const binder = new TouchSurfaceBinder({
      element: el,
      getCodedSize: () => ({ width: 576, height: 1440 }),
      onTouch: () => {},
      onScroll: (s) => scrolls.push(s),
    });

    expect(el.style.touchAction).toBe("none");
    expect(el.style.userSelect).toBe("none");

    // Firefox line-mode wheel: deltaY=6, deltaMode=1 (6 * 32 = 192px -> round(192/60) = 3 steps -> -3)
    const lineWheel = new WheelEvent("wheel", {
      bubbles: true,
      cancelable: true,
      clientX: 144,
      clientY: 360,
      deltaY: 6,
      deltaMode: 1,
    });
    el.dispatchEvent(lineWheel);
    expect(scrolls).toHaveLength(1);
    expect(scrolls[0]?.vScroll).toBe(-3);

    // Page-mode wheel: deltaY=-1, deltaMode=2 (-320px -> round(320/60) = 5 steps -> +5)
    const pageWheel = new WheelEvent("wheel", {
      bubbles: true,
      cancelable: true,
      clientX: 144,
      clientY: 360,
      deltaY: -1,
      deltaMode: 2,
    });
    el.dispatchEvent(pageWheel);
    expect(scrolls).toHaveLength(2);
    expect(scrolls[1]?.vScroll).toBe(5);

    binder.destroy();
  });
});
