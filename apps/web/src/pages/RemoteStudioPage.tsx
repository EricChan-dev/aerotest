import {
  AndroidKeyCode,
  type DeviceCommandType,
  type QualityPresetName,
  type ScreenMeta,
  type UIHierarchyResult,
} from "@aerotest/protocol";
import { AlertTriangle, ArrowLeft, Keyboard, Loader2 } from "lucide-react";
import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { AppsPanel } from "../components/AppsPanel";
import { BottomDebugDock } from "../components/BottomDebugDock";
import { ControlPanel } from "../components/ControlPanel";
import { formatDeviceDisplayName } from "../components/DeviceCard";
import { DeviceDock } from "../components/DeviceDock";
import { HudCapsule } from "../components/HudCapsule";
import {
  findUINodeById,
  InspectorOverlay,
} from "../components/InspectorOverlay";
import { UIInspectorPanel } from "../components/UIInspectorPanel";
import {
  RemoteSessionController,
  type SessionConnectionState,
  type SessionHudStats,
} from "../features/remote/sessionController";
import { computeStageRect } from "../features/remote/touchMapper";
import { createVideoDecoderEngine } from "../features/remote/videoDecoder";
import {
  DEFAULT_STUDIO_EXTENSION_SLOTS,
  type StudioTabDescriptor,
  type StudioTabId,
} from "../features/workspace/studioTabs";
import {
  type CreateSessionResponse,
  fetchUIHierarchy,
  releaseSession,
} from "../lib/api";
import { useDeviceStore } from "../stores/deviceStore";

export interface RemoteStudioPageProps {
  activeSession: CreateSessionResponse;
  onExit: () => void;
  extensionTabs?: StudioTabDescriptor[];
}

const KEY_CODE_MAP: Record<string, number> = {
  Enter: AndroidKeyCode.Enter,
  Backspace: AndroidKeyCode.Backspace,
  Delete: 112, // KEYCODE_FORWARD_DEL
  Tab: 61, // KEYCODE_TAB
  Escape: AndroidKeyCode.Back,
  ArrowUp: 19, // KEYCODE_DPAD_UP
  ArrowDown: 20, // KEYCODE_DPAD_DOWN
  ArrowLeft: 21, // KEYCODE_DPAD_LEFT
  ArrowRight: 22, // KEYCODE_DPAD_RIGHT
  Home: 122, // KEYCODE_MOVE_HOME
  End: 123, // KEYCODE_MOVE_END
};

export const RemoteStudioPage: React.FC<RemoteStudioPageProps> = ({
  activeSession,
  onExit,
  extensionTabs,
}) => {
  const liveDeviceFromStore = useDeviceStore(
    (s) => s.devices[activeSession.device.serial]
  );
  const device = liveDeviceFromStore ?? activeSession.device;

  const stageContainerRef = useRef<HTMLDivElement | null>(null);
  const touchSurfaceRef = useRef<HTMLDivElement | null>(null);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const videoRef = useRef<HTMLVideoElement | null>(null);

  const controllerRef = useRef<RemoteSessionController | null>(null);
  const mountedSessionIdRef = useRef<string | null>(null);
  const serverReleasedRef = useRef(false);
  const sessionDeviceRef = useRef(activeSession.device);
  sessionDeviceRef.current = activeSession.device;

  const [controllerInstance, setControllerInstance] =
    useState<RemoteSessionController | null>(null);
  const [connectionState, setConnectionState] =
    useState<SessionConnectionState>("connecting");
  const [disconnectReason, setDisconnectReason] = useState<string | null>(null);
  const [screenMeta, setScreenMeta] = useState<ScreenMeta | null>(null);
  const [hasFirstFrame, setHasFirstFrame] = useState(false);
  const [panelOpen, setPanelOpen] = useState(true);
  const [activeRightTab, setActiveRightTab] = useState<StudioTabId>("control");
  const [directKeyboardEnabled, setDirectKeyboardEnabled] = useState(true);
  const [stageFocused, setStageFocused] = useState(false);
  const [incomingClipboard, setIncomingClipboard] = useState("");
  const [incomingClipboardAt, setIncomingClipboardAt] = useState<number | null>(
    null
  );
  const [containerSize, setContainerSize] = useState<{
    width: number;
    height: number;
  }>({ width: 920, height: 740 });

  // M2 UI Hierarchy Inspector shared state (synced between right panel & screen overlay)
  const [uiHierarchy, setUiHierarchy] = useState<UIHierarchyResult | null>(null);
  const [uiLoading, setUiLoading] = useState(false);
  const [uiError, setUiError] = useState<string | null>(null);
  const [inspectorPickMode, setInspectorPickMode] = useState(true);
  const [hoveredNodeId, setHoveredNodeId] = useState<string | null>(null);
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null);

  const [hudStats, setHudStats] = useState<SessionHudStats>({
    fps: 0,
    kbps: 0,
    rttMs: null,
    engineName: "WebCodecs GPU",
    qualityPreset: activeSession.qualityPreset || "hd",
    codedWidth: 0,
    codedHeight: 0,
    physicalWidth: device.width || 576,
    physicalHeight: device.height || 1440,
    rotation: 0,
  });

  // Reset UI inspector snapshot when switching to a different device serial
  useEffect(() => {
    setUiHierarchy(null);
    setUiError(null);
    setHoveredNodeId(null);
    setSelectedNodeId(null);
  }, [device.serial]);

  // Measure stage container responsively with ResizeObserver
  useEffect(() => {
    const el = stageContainerRef.current;
    if (!el) {
      return;
    }

    const updateRect = () => {
      const rect = el.getBoundingClientRect();
      if (rect.width > 0 && rect.height > 0) {
        setContainerSize({ width: rect.width, height: rect.height });
      }
    };

    updateRect();

    if (typeof ResizeObserver === "function") {
      const observer = new ResizeObserver((entries) => {
        const entry = entries[0];
        if (!entry) {
          return;
        }
        const { width, height } = entry.contentRect;
        if (width > 0 && height > 0) {
          setContainerSize({ width, height });
        }
      });
      observer.observe(el);
      return () => observer.disconnect();
    }

    window.addEventListener("resize", updateRect);
    return () => window.removeEventListener("resize", updateRect);
  }, [panelOpen, activeRightTab]);

  // StrictMode-safe RemoteSessionController lifecycle
  useEffect(() => {
    const canvasEl = canvasRef.current;
    const videoEl = videoRef.current;
    const touchEl = touchSurfaceRef.current;
    if (!canvasEl || !videoEl || !touchEl) {
      return;
    }

    const currentSessionId = activeSession.sessionId;
    const currentDevice = sessionDeviceRef.current;
    mountedSessionIdRef.current = currentSessionId;
    serverReleasedRef.current = false;
    setHasFirstFrame(false);
    setDisconnectReason(null);

    let ctrl: RemoteSessionController | null = null;

    const decoder = createVideoDecoderEngine({
      canvas: canvasEl,
      video: videoEl,
      onFrameRendered: () => {
        if (controllerRef.current === ctrl) {
          setHasFirstFrame(true);
        }
      },
    });

    setHudStats((prev) => ({
      ...prev,
      engineName: decoder.engineName,
      qualityPreset: activeSession.qualityPreset || "hd",
    }));

    ctrl = new RemoteSessionController({
      sessionId: currentSessionId,
      serial: currentDevice.serial,
      deviceModel: formatDeviceDisplayName(currentDevice),
      initialQualityPreset: activeSession.qualityPreset || "hd",
      decoder,
      touchElement: touchEl,
      onStateChange: (st, reason) => {
        if (controllerRef.current !== ctrl) {
          return;
        }
        setConnectionState(st);
        if ((st === "closed" || st === "error") && reason !== "disposed") {
          setDisconnectReason(reason ?? "远控流连接已断开");
        }
      },
      onScreenMeta: (meta) => {
        if (controllerRef.current !== ctrl) {
          return;
        }
        setScreenMeta(meta);
        setHasFirstFrame(true);
      },
      onStats: (stats) => {
        if (controllerRef.current !== ctrl) {
          return;
        }
        setHudStats(stats);
      },
      onClipboard: (text) => {
        if (controllerRef.current !== ctrl) {
          return;
        }
        setIncomingClipboard(text);
        setIncomingClipboardAt(Date.now());
      },
    });

    controllerRef.current = ctrl;
    setControllerInstance(ctrl);
    void ctrl.connect().catch(() => {
      // Connection error state is surfaced via onStateChange("error", ...)
    });

    return () => {
      if (controllerRef.current === ctrl) {
        controllerRef.current = null;
        setControllerInstance(null);
      }
      mountedSessionIdRef.current = null;

      // Dispose local timers/decoder/socket immediately WITHOUT firing DELETE during
      // React 19 <StrictMode> synchronous unmount->remount cycle.
      ctrl?.dispose(false);

      // On genuine unmount (where remount did not immediately reclaim currentSessionId),
      // release the exclusive session lease on the server cleanly.
      queueMicrotask(() => {
        if (
          mountedSessionIdRef.current !== currentSessionId &&
          !serverReleasedRef.current
        ) {
          serverReleasedRef.current = true;
          void releaseSession(currentSessionId).catch(() => {});
        }
      });
    };
  }, [activeSession.sessionId, activeSession.qualityPreset]);

  const handleExplicitExit = useCallback(() => {
    serverReleasedRef.current = true;
    if (controllerRef.current) {
      const ctrl = controllerRef.current;
      controllerRef.current = null;
      ctrl.dispose(true);
    } else {
      void releaseSession(activeSession.sessionId).catch(() => {});
    }
    onExit();
  }, [activeSession.sessionId, onExit]);

  const handleCaptureUIHierarchy = useCallback(async () => {
    if (uiLoading || !device.serial) {
      return;
    }
    const targetSerial = device.serial;
    setUiLoading(true);
    setUiError(null);
    try {
      const res = await fetchUIHierarchy(targetSerial);
      if (targetSerial !== device.serial) {
        return;
      }
      setUiHierarchy(res);
      setHoveredNodeId(null);
      setSelectedNodeId((prev) => {
        if (prev && findUINodeById(res.root, prev)) {
          return prev;
        }
        return res.root.id;
      });
      setInspectorPickMode(true);
    } catch (err) {
      const msg =
        err instanceof Error ? err.message : "抓取设备 UI 控件层级树失败";
      setUiError(msg);
    } finally {
      setUiLoading(false);
    }
  }, [device.serial, uiLoading]);

  const handleStageKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    if (!directKeyboardEnabled || e.nativeEvent.isComposing) {
      return;
    }
    if (activeRightTab === "inspector" && inspectorPickMode) {
      return;
    }
    const ctrl = controllerRef.current;
    if (!ctrl) {
      return;
    }

    const mappedKeyCode = KEY_CODE_MAP[e.key];
    if (mappedKeyCode !== undefined) {
      e.preventDefault();
      ctrl.sendKey(mappedKeyCode);
      return;
    }

    if (
      e.key.length === 1 &&
      !e.ctrlKey &&
      !e.metaKey &&
      !e.altKey
    ) {
      e.preventDefault();
      ctrl.sendText(e.key);
    }
  };

  // Compute responsive phone bezel dimensions preserving exact coded/physical aspect ratio
  const aspectW =
    (screenMeta && screenMeta.codedWidth > 0
      ? screenMeta.codedWidth
      : device.width) || 576;
  const aspectH =
    (screenMeta && screenMeta.codedHeight > 0
      ? screenMeta.codedHeight
      : device.height) || 1440;

  // Reserve space inside stageContainer for bezel border, dock, and breathing margin
  const maxStageW = Math.max(200, containerSize.width - 120);
  const maxStageH = Math.max(220, containerSize.height - 44);
  const fittedStage = computeStageRect(maxStageW, maxStageH, aspectW, aspectH);
  const screenW = Math.max(180, Math.round(fittedStage.width || 288));
  const screenH = Math.max(220, Math.round(fittedStage.height || 640));

  const isDeviceUnplugged = device.state === "OFFLINE";
  const isStreamInterrupted =
    isDeviceUnplugged ||
    ((connectionState === "closed" || connectionState === "error") &&
      Boolean(disconnectReason));
  const isWebCodecs = hudStats.engineName === "WebCodecs GPU";
  const isInspectorTabActive = panelOpen && activeRightTab === "inspector";

  const resolvedExtensionTabs = useMemo<StudioTabDescriptor[]>(() => {
    const base = extensionTabs ?? DEFAULT_STUDIO_EXTENSION_SLOTS;
    return base.map((slot) => {
      if (slot.id === "apps" && !slot.render) {
        return {
          ...slot,
          disabled: false,
          render: () => (
            <AppsPanel serial={device.serial} disabled={isDeviceUnplugged} />
          ),
        };
      }
      if (slot.id === "inspector" && !slot.render) {
        return {
          ...slot,
          disabled: false,
          render: () => (
            <UIInspectorPanel
              hierarchy={uiHierarchy}
              loading={uiLoading}
              error={uiError}
              pickMode={inspectorPickMode}
              hoveredNodeId={hoveredNodeId}
              selectedNodeId={selectedNodeId}
              onCapture={() => void handleCaptureUIHierarchy()}
              onTogglePickMode={setInspectorPickMode}
              onHoverNode={setHoveredNodeId}
              onSelectNode={setSelectedNodeId}
            />
          ),
        };
      }
      return slot;
    });
  }, [
    extensionTabs,
    device.serial,
    isDeviceUnplugged,
    uiHierarchy,
    uiLoading,
    uiError,
    inspectorPickMode,
    hoveredNodeId,
    selectedNodeId,
    handleCaptureUIHierarchy,
  ]);

  return (
    <div className="flex h-[calc(100vh-3.5rem)] w-full flex-col overflow-hidden bg-canvas">
      {/* Top HUD Telemetry & Quality Bar */}
      <HudCapsule
        stats={hudStats}
        connectionState={connectionState}
        panelOpen={panelOpen}
        onSelectQuality={(preset: QualityPresetName) =>
          controllerRef.current?.setQuality(preset)
        }
        onTogglePanel={() => setPanelOpen((v) => !v)}
        onExit={handleExplicitExit}
      />

      {/* Mid-Session Device Unplug / Stream Disconnect Toast Banner */}
      {isStreamInterrupted && (
        <div
          role="alert"
          className="flex items-center justify-between gap-3 border-b border-amber-500/35 bg-amber-500/15 px-5 py-2 text-xs text-amber-800 dark:text-amber-200"
        >
          <div className="flex items-center gap-2">
            <AlertTriangle className="h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
            <span className="font-medium">
              {isDeviceUnplugged
                ? `设备 ${formatDeviceDisplayName(device)} (${device.serial}) 已断开 USB 连接，远控会话已终止。`
                : `远控视频流已中断 (${disconnectReason || "连接关闭"})。`}
            </span>
          </div>
          <button
            type="button"
            onClick={handleExplicitExit}
            className="inline-flex items-center gap-1 rounded-lg bg-amber-600 px-3 py-1 text-xs font-semibold text-white transition-colors hover:bg-amber-500"
          >
            <ArrowLeft className="h-3.5 w-3.5" />
            <span>返回设备矩阵</span>
          </button>
        </div>
      )}

      {/* Main Split Workbench: Left (Center Phone Stage + Hardware Dock + BottomDebugDock) | Right Panel */}
      <div className="flex min-h-0 flex-1 overflow-hidden">
        <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
          {/* Center Responsive Screen Stage */}
          <div
            ref={stageContainerRef}
            className="relative flex min-h-0 min-w-0 flex-1 items-center justify-center overflow-hidden p-4"
          >
            <div className="flex items-center gap-3.5">
              {/* Tactile Rounded Phone Bezel */}
              <div
                className={`relative rounded-[28px] border-[6px] bg-black shadow-2xl transition-shadow ${
                  isInspectorTabActive && inspectorPickMode
                    ? "border-cyan-500/80 ring-4 ring-cyan-500/20"
                    : stageFocused && directKeyboardEnabled
                      ? "border-blue-500/80 ring-4 ring-blue-500/20"
                      : "border-slate-800 dark:border-slate-700"
                }`}
              >
                <div
                  style={{
                    width: `${screenW}px`,
                    height: `${screenH}px`,
                  }}
                  className="relative overflow-hidden rounded-[22px]"
                >
                  {/* Interactive Touch & Keyboard Surface */}
                  <div
                    ref={touchSurfaceRef}
                    tabIndex={0}
                    role="application"
                    aria-label={`${formatDeviceDisplayName(device)} 远控触控画布`}
                    onFocus={() => setStageFocused(true)}
                    onBlur={() => setStageFocused(false)}
                    onMouseDown={() => touchSurfaceRef.current?.focus()}
                    onKeyDown={handleStageKeyDown}
                    style={{
                      width: `${screenW}px`,
                      height: `${screenH}px`,
                      touchAction: "none",
                    }}
                    className="relative cursor-crosshair overflow-hidden rounded-[22px] bg-slate-950 outline-none select-none"
                  >
                    <canvas
                      ref={canvasRef}
                      className={
                        isWebCodecs
                          ? "block h-full w-full pointer-events-none"
                          : "hidden"
                      }
                    />
                    <video
                      ref={videoRef}
                      muted
                      playsInline
                      className={
                        !isWebCodecs
                          ? "block h-full w-full object-fill pointer-events-none"
                          : "hidden"
                      }
                    />

                    {/* First-frame handshake overlay */}
                    {!hasFirstFrame && !isStreamInterrupted && (
                      <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center gap-2.5 bg-slate-950/85 text-slate-200">
                        <Loader2 className="h-6 w-6 animate-spin text-blue-400" />
                        <span className="text-xs font-medium">
                          正在同步首帧 H.264 画面...
                        </span>
                      </div>
                    )}
                  </div>

                  {/* Interactive Screen-Linked UI Hierarchy Inspector Overlay */}
                  {isInspectorTabActive && (
                    <InspectorOverlay
                      hierarchy={uiHierarchy}
                      stageWidth={screenW}
                      stageHeight={screenH}
                      fallbackWidth={
                        screenMeta?.physicalWidth || device.width || 576
                      }
                      fallbackHeight={
                        screenMeta?.physicalHeight || device.height || 1440
                      }
                      pickMode={inspectorPickMode}
                      hoveredNodeId={hoveredNodeId}
                      selectedNodeId={selectedNodeId}
                      onHoverNode={setHoveredNodeId}
                      onSelectNode={setSelectedNodeId}
                    />
                  )}
                </div>

                {/* Subtle Direct Keyboard Focus Indicator Badge */}
                {directKeyboardEnabled &&
                  stageFocused &&
                  !(isInspectorTabActive && inspectorPickMode) && (
                    <div className="pointer-events-none absolute -bottom-7 left-1/2 flex -translate-x-1/2 items-center gap-1 whitespace-nowrap rounded-full border border-blue-500/30 bg-surface/90 px-2.5 py-0.5 text-[10px] font-medium text-blue-600 shadow-sm dark:text-blue-400">
                      <Keyboard className="h-3 w-3" />
                      <span>键盘直输已激活</span>
                    </div>
                  )}
              </div>

              {/* Vertical Hardware Button Dock Right Beside Bezel */}
              <DeviceDock
                disabled={connectionState !== "connected" || isDeviceUnplugged}
                onSendKey={(keyCode: AndroidKeyCode) =>
                  controllerRef.current?.sendKey(keyCode)
                }
                onSendDeviceCommand={(cmd: DeviceCommandType) =>
                  controllerRef.current?.sendDeviceCommand(cmd)
                }
                onScreenshot={async () => {
                  const blob = await controllerRef.current?.downloadScreenshot(
                    formatDeviceDisplayName(device)
                  );
                  return Boolean(blob);
                }}
              />
            </div>
          </div>

          {/* Bottom Collapsible Live Logcat + Interactive ADB Shell Dock */}
          <BottomDebugDock
            serial={device.serial}
            disabled={isDeviceUnplugged}
          />
        </div>

        {/* Collapsible Right-Hand Efficiency Panel (320px Control/Apps | 440px UI Inspector) */}
        {panelOpen && (
          <ControlPanel
            device={device}
            sessionId={activeSession.sessionId}
            screenMeta={screenMeta}
            controller={controllerInstance}
            directKeyboardEnabled={directKeyboardEnabled}
            onToggleDirectKeyboard={setDirectKeyboardEnabled}
            incomingClipboard={incomingClipboard}
            incomingClipboardAt={incomingClipboardAt}
            onSendText={(txt) => controllerRef.current?.sendText(txt)}
            onPushClipboard={(txt, autoPaste) =>
              controllerRef.current?.setClipboard(txt, autoPaste)
            }
            extensionTabs={resolvedExtensionTabs}
            activeTab={activeRightTab}
            onTabChange={setActiveRightTab}
          />
        )}
      </div>
    </div>
  );
};
