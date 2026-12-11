import {
  AndroidKeyCode,
  type AuthUser,
  type DeviceCommandType,
  effectiveDevicePlatform,
  isHarmonyOSDevice,
  KeyAction,
  type QualityPresetName,
  type ScreenMeta,
  type SyncDispatchRequest,
  type SyncGroup,
  type TestStep,
  TouchAction,
  type UIHierarchyResult,
} from "@aerotest/protocol";
import {
  AlertTriangle,
  ArrowLeft,
  CheckCircle2,
  Keyboard,
  Loader2,
  ShieldAlert,
  Upload,
  X,
} from "lucide-react";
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
import {
  RecorderDrawer,
  type RecorderMode,
} from "../components/RecorderDrawer";
import {
  type SyncActionLogEntry,
  SyncGroupPanel,
} from "../components/SyncGroupPanel";
import { UIInspectorPanel } from "../components/UIInspectorPanel";
import { WatermarkOverlay } from "../components/WatermarkOverlay";
import { WebViewPanel } from "../components/WebViewPanel";
import {
  buildRecordedTouchStep,
  classifyTouchGesture,
  clampNorm,
  extractSemanticBindingAtPoint,
  nextDraftStepId,
  UI_SETTLE_REFRESH_MS,
} from "../features/automation/recorderEngine";
import {
  RemoteSessionController,
  type SessionConnectionState,
  type SessionHudStats,
  type SessionTransportMode,
} from "../features/remote/sessionController";
import { computeStageRect } from "../features/remote/touchMapper";
import {
  createVideoDecoderEngine,
  type VideoDecoderEngine,
} from "../features/remote/videoDecoder";
import {
  DEFAULT_STUDIO_EXTENSION_SLOTS,
  type StudioTabDescriptor,
  type StudioTabId,
} from "../features/workspace/studioTabs";
import {
  type CreateSessionResponse,
  deleteSyncGroup,
  dispatchSyncAction,
  fetchUIHierarchy,
  installDeviceApp,
  pushDeviceFile,
  releaseSession,
  uploadDevicePreview,
} from "../lib/api";
import { useDeviceStore } from "../stores/deviceStore";

const FINGER_TOUCH_CURSOR_HOVER = `url("data:image/svg+xml,${encodeURIComponent(
  '<svg xmlns="http://www.w3.org/2000/svg" width="28" height="28" viewBox="0 0 28 28" fill="none"><circle cx="10" cy="4.5" r="3.5" fill="#38bdf8" fill-opacity="0.22"/><path d="M10 3.2c1.16 0 2.1.94 2.1 2.1v6.25l.88-.32a2.1 2.1 0 0 1 2.52 1.07l.35.7.92-.22a2.05 2.05 0 0 1 2.42 1.42l.3.98.65-.1a1.95 1.95 0 0 1 2.22 1.72l.32 2.88c.26 2.38-1.36 5.12-4.18 5.68-2.98.58-5.94-.36-7.75-2.66l-2.88-3.68a1.95 1.95 0 0 1 .28-2.72 1.95 1.95 0 0 1 2.66.22l1.09 1.24V5.3c0-1.16.94-2.1 2.1-2.1Z" fill="#f8fafc" stroke="#0f172a" stroke-width="1.45" stroke-linejoin="round"/></svg>'
)}") 10 4, pointer`;

const FINGER_TOUCH_CURSOR_PRESSED = `url("data:image/svg+xml,${encodeURIComponent(
  '<svg xmlns="http://www.w3.org/2000/svg" width="28" height="28" viewBox="0 0 28 28" fill="none"><circle cx="10" cy="4.5" r="6.2" fill="#2563eb" fill-opacity="0.32" stroke="#38bdf8" stroke-width="1.35"/><path d="M10 3.8c1.1 0 2 .9 2 2v5.9l.86-.3a2.05 2.05 0 0 1 2.46 1.05l.34.68.9-.2a2 2 0 0 1 2.36 1.38l.28.94.64-.1a1.9 1.9 0 0 1 2.16 1.68l.3 2.78c.25 2.3-1.32 4.96-4.08 5.5-2.9.56-5.8-.35-7.56-2.58l-2.8-3.58a1.9 1.9 0 0 1 .28-2.64 1.9 1.9 0 0 1 2.58.22l1.08 1.2V5.8c0-1.1.9-2 2-2Z" fill="#e0f2fe" stroke="#0f172a" stroke-width="1.5" stroke-linejoin="round"/></svg>'
)}") 10 4, pointer`;

export interface RemoteStudioPageProps {
  activeSession: CreateSessionResponse;
  currentUser?: AuthUser | null;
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
  currentUser = null,
  onExit,
  extensionTabs,
}) => {
  const liveDeviceFromStore = useDeviceStore(
    (s) => s.devices[activeSession.device.serial]
  );
  const device = liveDeviceFromStore ?? activeSession.device;
  const effectivePlatform = effectiveDevicePlatform(device);
  const isHarmonyDevice = isHarmonyOSDevice(device);

  const stageContainerRef = useRef<HTMLDivElement | null>(null);
  const touchSurfaceRef = useRef<HTMLDivElement | null>(null);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const webrtcVideoRef = useRef<HTMLVideoElement | null>(null);
  const toolbarFileInputRef = useRef<HTMLInputElement | null>(null);
  const decoderRef = useRef<VideoDecoderEngine | null>(null);
  const dragDepthRef = useRef(0);

  const controllerRef = useRef<RemoteSessionController | null>(null);
  const mountedSessionIdRef = useRef<string | null>(null);
  const serverReleasedRef = useRef(false);
  const sessionDeviceRef = useRef(activeSession.device);
  sessionDeviceRef.current = activeSession.device;

  const [controllerInstance, setControllerInstance] =
    useState<RemoteSessionController | null>(null);
  const [connectionState, setConnectionState] =
    useState<SessionConnectionState>("connecting");
  const [switchingTransport, setSwitchingTransport] = useState(false);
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

  // M2 UI Hierarchy Inspector shared state (synced between right panel, screen overlay & non-blocking recorder/sync)
  const [uiHierarchy, setUiHierarchy] = useState<UIHierarchyResult | null>(null);
  const [uiLoading, setUiLoading] = useState(false);
  const [uiError, setUiError] = useState<string | null>(null);
  const [inspectorPickMode, setInspectorPickMode] = useState(true);
  const [hoveredNodeId, setHoveredNodeId] = useState<string | null>(null);
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null);

  // Phase 2: Non-Blocking 12px-Debounced Semantic Recorder & 1-to-N Semantic Sync State
  const [recorderMode, setRecorderMode] = useState<RecorderMode>("idle");
  const [recordedSteps, setRecordedSteps] = useState<TestStep[]>([]);
  const [activeSyncGroup, setActiveSyncGroup] = useState<SyncGroup | null>(null);
  const [syncLogs, setSyncLogs] = useState<SyncActionLogEntry[]>([]);

  // v0.2.0: Audio mute state, stage drag-and-drop file transfer, security & touch visual feedback
  const [audioMuted, setAudioMuted] = useState(false);
  const [touchFallbackDismissed, setTouchFallbackDismissed] = useState(false);
  const [flagSecureDismissed, setFlagSecureDismissed] = useState(false);
  const [stageDragActive, setStageDragActive] = useState(false);
  const [fileTransferState, setFileTransferState] = useState<{
    status: "uploading" | "done" | "error";
    kind: "app" | "file";
    fileName: string;
    progress: number;
    message: string;
  } | null>(null);
  const [touchContact, setTouchContact] = useState<{
    downX: number;
    downY: number;
    currX: number;
    currY: number;
    isPressed: boolean;
  } | null>(null);
  const [fadingRipple, setFadingRipple] = useState<{
    id: number;
    downX: number;
    downY: number;
    endX: number;
    endY: number;
    isSwipe: boolean;
  } | null>(null);
  const rippleFadeTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const touchContactRef = useRef(touchContact);
  touchContactRef.current = touchContact;

  const uiHierarchyRef = useRef<UIHierarchyResult | null>(null);
  uiHierarchyRef.current = uiHierarchy;
  const recorderModeRef = useRef<RecorderMode>("idle");
  recorderModeRef.current = recorderMode;
  const activeSyncGroupRef = useRef<SyncGroup | null>(null);
  activeSyncGroupRef.current = activeSyncGroup;
  const settleTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const bgFetchInFlightRef = useRef(false);

  const [hudStats, setHudStats] = useState<SessionHudStats>({
    fps: 0,
    kbps: 0,
    rttMs: null,
    engineName:
      effectivePlatform === "ios" || effectivePlatform === "harmonyos"
        ? "MJPEG Canvas"
        : "WebCodecs GPU",
    qualityPreset: activeSession.qualityPreset || "hd",
    codedWidth: 0,
    codedHeight: 0,
    physicalWidth: device.width || 576,
    physicalHeight: device.height || 1440,
    rotation: 0,
  });

  // Reset UI inspector snapshot & banners when switching to a different device serial
  useEffect(() => {
    setUiHierarchy(null);
    setUiError(null);
    setHoveredNodeId(null);
    setSelectedNodeId(null);
    setTouchFallbackDismissed(false);
    setFlagSecureDismissed(false);
    setFileTransferState(null);
    setTouchContact(null);
    setFadingRipple(null);
  }, [device.serial]);

  const refreshHierarchySilently = useCallback(async () => {
    if (bgFetchInFlightRef.current || !device.serial) {
      return;
    }
    const targetSerial = device.serial;
    bgFetchInFlightRef.current = true;
    try {
      const res = await fetchUIHierarchy(targetSerial);
      if (targetSerial === sessionDeviceRef.current.serial) {
        uiHierarchyRef.current = res;
        setUiHierarchy(res);
      }
    } catch {
      // Background semantic cache refresh is best-effort and never interrupts user interaction
    } finally {
      bgFetchInFlightRef.current = false;
    }
  }, [device.serial]);

  const scheduleBackgroundHierarchyRefresh = useCallback(() => {
    if (settleTimerRef.current) {
      clearTimeout(settleTimerRef.current);
    }
    settleTimerRef.current = setTimeout(() => {
      settleTimerRef.current = null;
      void refreshHierarchySilently();
    }, UI_SETTLE_REFRESH_MS);
  }, [refreshHierarchySilently]);

  useEffect(() => {
    return () => {
      if (settleTimerRef.current) {
        clearTimeout(settleTimerRef.current);
        settleTimerRef.current = null;
      }
      if (rippleFadeTimerRef.current) {
        clearTimeout(rippleFadeTimerRef.current);
        rippleFadeTimerRef.current = null;
      }
      if (activeSyncGroupRef.current) {
        const gid = activeSyncGroupRef.current.id;
        activeSyncGroupRef.current = null;
        void deleteSyncGroup(gid).catch(() => {});
      }
    };
  }, []);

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

    const currentPlatform = effectiveDevicePlatform(currentDevice);
    const decoder = createVideoDecoderEngine({
      canvas: canvasEl,
      video: videoEl,
      preferJpeg:
        currentPlatform === "ios" || currentPlatform === "harmonyos",
      onFrameRendered: () => {
        if (controllerRef.current === ctrl) {
          setHasFirstFrame(true);
        }
      },
    });
    decoderRef.current = decoder;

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
      webrtcVideoElement: webrtcVideoRef.current,
      maxReconnectAttempts: 3,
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

    // Attach zero-delay input observer for 12px-debounced Recorder & 1-to-N Semantic Sync
    let activeTouch: {
      pointerId: number;
      downX: number;
      downY: number;
      lastX: number;
      lastY: number;
      screenW: number;
      screenH: number;
      downAtMs: number;
    } | null = null;

    const fireSyncDispatch = (
      summary: string,
      req: SyncDispatchRequest
    ) => {
      const grp = activeSyncGroupRef.current;
      if (!grp) {
        return;
      }
      void dispatchSyncAction(grp.id, req)
        .then((outcomes) => {
          setSyncLogs((prev) => [
            {
              id: Date.now() + Math.random(),
              actionSummary: summary,
              outcomes,
              ts: Date.now(),
            },
            ...prev.slice(0, 24),
          ]);
        })
        .catch(() => undefined);
    };

    const detachObserver = ctrl.addInputObserver({
      onTouch: (ev) => {
        const isRecording = recorderModeRef.current === "recording";
        const hasSync = Boolean(activeSyncGroupRef.current);
        if (!isRecording && !hasSync) {
          if (
            ev.action === TouchAction.Up ||
            ev.action === TouchAction.Cancel
          ) {
            activeTouch = null;
          }
          return;
        }

        if (ev.action === TouchAction.Down) {
          activeTouch = {
            pointerId: ev.pointerId,
            downX: ev.x,
            downY: ev.y,
            lastX: ev.x,
            lastY: ev.y,
            screenW: ev.screenWidth,
            screenH: ev.screenHeight,
            downAtMs: Date.now(),
          };
          return;
        }

        if (ev.action === TouchAction.Move) {
          if (activeTouch && activeTouch.pointerId === ev.pointerId) {
            activeTouch.lastX = ev.x;
            activeTouch.lastY = ev.y;
            if (ev.screenWidth > 0) {
              activeTouch.screenW = ev.screenWidth;
            }
            if (ev.screenHeight > 0) {
              activeTouch.screenH = ev.screenHeight;
            }
          }
          return;
        }

        if (ev.action === TouchAction.Cancel) {
          activeTouch = null;
          return;
        }

        if (ev.action === TouchAction.Up) {
          const downX = activeTouch ? activeTouch.downX : ev.x;
          const downY = activeTouch ? activeTouch.downY : ev.y;
          const upX = ev.x;
          const upY = ev.y;
          const sw = ev.screenWidth || activeTouch?.screenW || 1080;
          const sh = ev.screenHeight || activeTouch?.screenH || 1920;
          const durationMs = activeTouch
            ? Math.max(0, Date.now() - activeTouch.downAtMs)
            : 40;
          activeTouch = null;

          const cachedHier = uiHierarchyRef.current;

          if (isRecording) {
            setRecordedSteps((prev) => [
              ...prev,
              buildRecordedTouchStep({
                order: prev.length + 1,
                downX,
                downY,
                upX,
                upY,
                screenWidth: sw,
                screenHeight: sh,
                durationMs,
                hierarchy: cachedHier,
              }),
            ]);
          }

          if (hasSync) {
            const gesture = classifyTouchGesture(
              downX,
              downY,
              upX,
              upY,
              durationMs
            );
            const binding = extractSemanticBindingAtPoint(
              cachedHier,
              downX,
              downY,
              sw,
              sh
            );
            const normX = clampNorm(downX / Math.max(1, sw));
            const normY = clampNorm(downY / Math.max(1, sh));
            const endNormX = clampNorm(upX / Math.max(1, sw));
            const endNormY = clampNorm(upY / Math.max(1, sh));

            if (gesture === "swipe") {
              fireSyncDispatch(`滑动 ${binding.labelHint}`, {
                action: "swipe",
                target: binding.target,
                normX,
                normY,
                endNormX,
                endNormY,
                durationMs: Math.min(3000, Math.max(180, durationMs)),
              });
            } else if (gesture === "longPress") {
              fireSyncDispatch(`长按 ${binding.labelHint}`, {
                action: "longPress",
                target: binding.target,
                normX,
                normY,
                durationMs: Math.min(4000, Math.max(600, durationMs)),
              });
            } else {
              fireSyncDispatch(`点击 ${binding.labelHint}`, {
                action: "tap",
                target: binding.target,
                normX,
                normY,
              });
            }
          }

          scheduleBackgroundHierarchyRefresh();
        }
      },
      onKey: (keyCode, action) => {
        if (action === KeyAction.Up) {
          return;
        }
        const isRecording = recorderModeRef.current === "recording";
        const hasSync = Boolean(activeSyncGroupRef.current);
        if (!isRecording && !hasSync) {
          return;
        }
        if (isRecording) {
          setRecordedSteps((prev) => [
            ...prev,
            {
              id: nextDraftStepId(),
              order: prev.length + 1,
              name: `按键 KeyCode ${keyCode}`,
              type: "keyEvent",
              keyCode,
              onError: "abort",
            },
          ]);
        }
        if (hasSync) {
          fireSyncDispatch(`按键 KeyCode ${keyCode}`, {
            action: "keyEvent",
            keyCode,
          });
        }
        scheduleBackgroundHierarchyRefresh();
      },
      onText: (text) => {
        const isRecording = recorderModeRef.current === "recording";
        const hasSync = Boolean(activeSyncGroupRef.current);
        if (!isRecording && !hasSync) {
          return;
        }
        if (isRecording) {
          setRecordedSteps((prev) => [
            ...prev,
            {
              id: nextDraftStepId(),
              order: prev.length + 1,
              name: `输入 "${text.slice(0, 16)}"`,
              type: "inputText",
              text,
              onError: "abort",
            },
          ]);
        }
        if (hasSync) {
          fireSyncDispatch(`输入 "${text.slice(0, 16)}"`, {
            action: "inputText",
            text,
          });
        }
        scheduleBackgroundHierarchyRefresh();
      },
    });

    void ctrl.connect().catch(() => {
      // Connection error state is surfaced via onStateChange("error", ...)
    });

    return () => {
      detachObserver();
      if (decoderRef.current === decoder) {
        decoderRef.current = null;
      }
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

  const captureAndUploadPreview = useCallback(async () => {
    const targetSerial = device.serial;
    if (!targetSerial || device.state === "OFFLINE" || device.flagSecure) {
      return;
    }
    const isUnmockedJsdomCanvas =
      typeof navigator !== "undefined" &&
      /jsdom/i.test(navigator.userAgent || "") &&
      typeof HTMLCanvasElement !== "undefined" &&
      !(
        HTMLCanvasElement.prototype.toBlob as unknown as {
          mock?: unknown;
        }
      )?.mock;
    if (isUnmockedJsdomCanvas) {
      return;
    }
    try {
      const blob = (await decoderRef.current?.capturePngBlob()) ?? null;
      if (blob && blob.size > 0) {
        await uploadDevicePreview(targetSerial, blob);
      }
    } catch {
      // Best-effort Device Hub thumbnail refresh
    }
  }, [device.serial, device.state, device.flagSecure]);

  useEffect(() => {
    if (
      !hasFirstFrame ||
      connectionState !== "connected" ||
      device.state === "OFFLINE"
    ) {
      return;
    }
    const initialTimer = setTimeout(() => {
      void captureAndUploadPreview();
    }, 1200);
    const periodicTimer = setInterval(() => {
      void captureAndUploadPreview();
    }, 15000);
    return () => {
      clearTimeout(initialTimer);
      clearInterval(periodicTimer);
    };
  }, [
    hasFirstFrame,
    connectionState,
    device.state,
    captureAndUploadPreview,
  ]);

  const handleExplicitExit = useCallback(() => {
    if (hasFirstFrame) {
      void captureAndUploadPreview();
    }
    if (activeSyncGroupRef.current) {
      const gid = activeSyncGroupRef.current.id;
      activeSyncGroupRef.current = null;
      void deleteSyncGroup(gid).catch(() => {});
    }
    serverReleasedRef.current = true;
    if (controllerRef.current) {
      const ctrl = controllerRef.current;
      controllerRef.current = null;
      ctrl.dispose(true);
    } else {
      void releaseSession(activeSession.sessionId).catch(() => {});
    }
    onExit();
  }, [
    activeSession.sessionId,
    captureAndUploadPreview,
    hasFirstFrame,
    onExit,
  ]);

  const handleToggleAudioMute = useCallback(() => {
    const nextMuted = !audioMuted;
    setAudioMuted(nextMuted);
    const ctrl = controllerRef.current;
    if (ctrl) {
      ctrl.unlockAudio();
      ctrl.setAudioMuted(nextMuted);
    }
  }, [audioMuted]);

  const handleRotateScreen = useCallback(() => {
    controllerRef.current?.rotateScreen();
  }, []);

  const handleToolbarScreenshot = useCallback(async () => {
    const safeSerial = device.serial.replace(/[^a-zA-Z0-9._-]+/g, "_");
    const filename = `aerotest-${safeSerial}-${Date.now()}.png`;
    if (controllerRef.current) {
      await controllerRef.current.downloadScreenshot(device.serial, filename);
      return;
    }
    const blob = (await decoderRef.current?.capturePngBlob()) ?? null;
    if (!blob) {
      return;
    }
    if (
      typeof document !== "undefined" &&
      typeof URL !== "undefined" &&
      typeof URL.createObjectURL === "function"
    ) {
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
  }, [device.serial]);

  const handleStudioFileTransfer = useCallback(
    async (file: File | null | undefined) => {
      if (!file || device.state === "OFFLINE") {
        return;
      }
      const lower = file.name.toLowerCase();
      const isAppPkg = [".apk", ".hap", ".hsp", ".ipa"].some((ext) =>
        lower.endsWith(ext)
      );

      setFileTransferState({
        status: "uploading",
        kind: isAppPkg ? "app" : "file",
        fileName: file.name,
        progress: 0,
        message: isAppPkg
          ? `正在上传并安装应用包 ${file.name}...`
          : `正在直传文件 ${file.name} 至真机下载目录...`,
      });

      try {
        if (isAppPkg) {
          await installDeviceApp(device.serial, file, (pct) => {
            setFileTransferState((prev) =>
              prev ? { ...prev, progress: pct } : null
            );
          });
          setFileTransferState({
            status: "done",
            kind: "app",
            fileName: file.name,
            progress: 100,
            message: `应用包安装完成：${file.name}`,
          });
        } else {
          const res = await pushDeviceFile(
            device.serial,
            file,
            undefined,
            (pct) => {
              setFileTransferState((prev) =>
                prev ? { ...prev, progress: pct } : null
              );
            }
          );
          const remoteTarget =
            res.remotePath ||
            (effectivePlatform === "harmonyos"
              ? `/data/local/tmp/Download/${res.fileName || file.name}`
              : `/sdcard/Download/${res.fileName || file.name}`);
          setFileTransferState({
            status: "done",
            kind: "file",
            fileName: file.name,
            progress: 100,
            message: `已直传真机：${remoteTarget}`,
          });
        }
      } catch (err) {
        const msg = err instanceof Error ? err.message : "文件传输失败";
        setFileTransferState({
          status: "error",
          kind: isAppPkg ? "app" : "file",
          fileName: file.name,
          progress: 0,
          message: `${isAppPkg ? "安装失败" : "传输失败"}：${msg}`,
        });
      } finally {
        if (toolbarFileInputRef.current) {
          toolbarFileInputRef.current.value = "";
        }
      }
    },
    [device.serial, device.state, effectivePlatform]
  );

  // Global Ctrl/Cmd + R shortcut for screen rotation when focus is not inside an editable input/textarea
  useEffect(() => {
    const onGlobalKeyDown = (e: KeyboardEvent) => {
      if (
        (e.ctrlKey || e.metaKey) &&
        !e.shiftKey &&
        !e.altKey &&
        e.key.toLowerCase() === "r"
      ) {
        const target = (e.target ??
          document.activeElement) as HTMLElement | null;
        const tag = target?.tagName?.toLowerCase() ?? "";
        if (
          tag === "input" ||
          tag === "textarea" ||
          tag === "select" ||
          target?.isContentEditable
        ) {
          return;
        }
        e.preventDefault();
        controllerRef.current?.rotateScreen();
      }
    };
    window.addEventListener("keydown", onGlobalKeyDown);
    return () => window.removeEventListener("keydown", onGlobalKeyDown);
  }, []);

  const handleStartRecording = useCallback(() => {
    setRecorderMode("recording");
    if (!uiHierarchyRef.current) {
      void refreshHierarchySilently();
    }
  }, [refreshHierarchySilently]);

  const handleQuickRecordToggle = useCallback(() => {
    setPanelOpen(true);
    setActiveRightTab("recorder");
    if (recorderModeRef.current === "idle") {
      handleStartRecording();
    }
  }, [handleStartRecording]);

  const handleSyncGroupChange = useCallback(
    (grp: SyncGroup | null) => {
      setActiveSyncGroup(grp);
      if (grp && !uiHierarchyRef.current) {
        void refreshHierarchySilently();
      }
    },
    [refreshHierarchySilently]
  );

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
  const isWebRTCEngine = hudStats.engineName === "WebRTC H.264";
  const isCanvasEngine =
    hudStats.engineName === "WebCodecs GPU" ||
    hudStats.engineName === "MJPEG Canvas";
  const isInspectorTabActive = panelOpen && activeRightTab === "inspector";
  const isInspectorPickCursor = isInspectorTabActive && inspectorPickMode;
  const studioTakeoverReason = device.humanTakeoverReason?.trim() || "";

  const resolveTouchSurfacePoint = useCallback(
    (clientX: number, clientY: number) => {
      const el = touchSurfaceRef.current;
      if (!el) {
        return { x: clientX, y: clientY };
      }
      const rect = el.getBoundingClientRect();
      if (rect.width > 0 && rect.height > 0) {
        return {
          x: Math.max(0, Math.min(rect.width, clientX - rect.left)),
          y: Math.max(0, Math.min(rect.height, clientY - rect.top)),
        };
      }
      return {
        x: Math.max(0, Math.min(screenW, clientX - rect.left)),
        y: Math.max(0, Math.min(screenH, clientY - rect.top)),
      };
    },
    [screenW, screenH]
  );

  const startTouchVisualFeedback = useCallback(
    (clientX: number, clientY: number) => {
      touchSurfaceRef.current?.focus();
      if (isInspectorPickCursor || isDeviceUnplugged) {
        return;
      }
      if (rippleFadeTimerRef.current) {
        clearTimeout(rippleFadeTimerRef.current);
        rippleFadeTimerRef.current = null;
      }
      const pt = resolveTouchSurfacePoint(clientX, clientY);
      setTouchContact({
        downX: pt.x,
        downY: pt.y,
        currX: pt.x,
        currY: pt.y,
        isPressed: true,
      });
    },
    [isInspectorPickCursor, isDeviceUnplugged, resolveTouchSurfacePoint]
  );

  const moveTouchVisualFeedback = useCallback(
    (clientX: number, clientY: number) => {
      const cur = touchContactRef.current;
      if (!cur?.isPressed) {
        return;
      }
      const pt = resolveTouchSurfacePoint(clientX, clientY);
      setTouchContact((prev) =>
        prev?.isPressed ? { ...prev, currX: pt.x, currY: pt.y } : prev
      );
    },
    [resolveTouchSurfacePoint]
  );

  const finishTouchVisualFeedback = useCallback(
    (clientX?: number, clientY?: number) => {
      const cur = touchContactRef.current;
      if (!cur?.isPressed) {
        return;
      }
      const endPt =
        typeof clientX === "number" && typeof clientY === "number"
          ? resolveTouchSurfacePoint(clientX, clientY)
          : { x: cur.currX, y: cur.currY };
      const dist = Math.hypot(endPt.x - cur.downX, endPt.y - cur.downY);
      setTouchContact(null);
      setFadingRipple({
        id: Date.now(),
        downX: cur.downX,
        downY: cur.downY,
        endX: endPt.x,
        endY: endPt.y,
        isSwipe: dist > 12,
      });
      if (rippleFadeTimerRef.current) {
        clearTimeout(rippleFadeTimerRef.current);
      }
      rippleFadeTimerRef.current = setTimeout(() => {
        rippleFadeTimerRef.current = null;
        setFadingRipple(null);
      }, 380);
    },
    [resolveTouchSurfacePoint]
  );

  useEffect(() => {
    if (!touchContact?.isPressed || typeof window === "undefined") {
      return;
    }
    const onGlobalUp = (ev: MouseEvent | PointerEvent) => {
      finishTouchVisualFeedback(ev.clientX, ev.clientY);
    };
    window.addEventListener("mouseup", onGlobalUp);
    window.addEventListener("pointerup", onGlobalUp);
    window.addEventListener("pointercancel", onGlobalUp);
    return () => {
      window.removeEventListener("mouseup", onGlobalUp);
      window.removeEventListener("pointerup", onGlobalUp);
      window.removeEventListener("pointercancel", onGlobalUp);
    };
  }, [touchContact?.isPressed, finishTouchVisualFeedback]);

  const handleSwitchTransportMode = useCallback(
    async (mode: SessionTransportMode) => {
      const ctrl = controllerRef.current;
      if (!ctrl || switchingTransport) {
        return;
      }
      setSwitchingTransport(true);
      try {
        await ctrl.switchTransportMode(mode);
      } finally {
        setSwitchingTransport(false);
      }
    },
    [switchingTransport]
  );

  const resolvedExtensionTabs = useMemo<StudioTabDescriptor[]>(() => {
    const base = extensionTabs ?? DEFAULT_STUDIO_EXTENSION_SLOTS;
    return base.map((slot) => {
      if (slot.id === "apps" && !slot.render) {
        return {
          ...slot,
          disabled: false,
          render: () => (
            <AppsPanel
              serial={device.serial}
              platform={effectivePlatform}
              disabled={isDeviceUnplugged}
            />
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
              platform={effectivePlatform}
              onCapture={() => void handleCaptureUIHierarchy()}
              onTogglePickMode={setInspectorPickMode}
              onHoverNode={setHoveredNodeId}
              onSelectNode={setSelectedNodeId}
            />
          ),
        };
      }
      if (slot.id === "webview" && !slot.render) {
        return {
          ...slot,
          disabled: false,
          render: () => (
            <WebViewPanel
              serial={device.serial}
              platform={effectivePlatform}
              disabled={isDeviceUnplugged}
            />
          ),
        };
      }
      if (slot.id === "recorder" && !slot.render) {
        return {
          ...slot,
          disabled: false,
          badge:
            recordedSteps.length > 0 ? String(recordedSteps.length) : undefined,
          render: () => (
            <RecorderDrawer
              mode={recorderMode}
              steps={recordedSteps}
              platform={effectivePlatform}
              defaultCaseName={`${formatDeviceDisplayName(device)} 回归测试`}
              onStart={handleStartRecording}
              onPause={() => setRecorderMode("paused")}
              onResume={() => setRecorderMode("recording")}
              onStop={() => setRecorderMode("idle")}
              onChangeSteps={setRecordedSteps}
            />
          ),
        };
      }
      if (slot.id === "sync" && !slot.render) {
        return {
          ...slot,
          disabled: false,
          badge: activeSyncGroup
            ? `${activeSyncGroup.followerSerials.length}台`
            : undefined,
          render: () => (
            <SyncGroupPanel
              masterDevice={device}
              currentUser={currentUser}
              activeGroup={activeSyncGroup}
              recentLogs={syncLogs}
              onGroupChange={handleSyncGroupChange}
            />
          ),
        };
      }
      return slot;
    });
  }, [
    extensionTabs,
    device,
    isDeviceUnplugged,
    uiHierarchy,
    uiLoading,
    uiError,
    inspectorPickMode,
    hoveredNodeId,
    selectedNodeId,
    handleCaptureUIHierarchy,
    recorderMode,
    recordedSteps,
    handleStartRecording,
    currentUser,
    activeSyncGroup,
    syncLogs,
    handleSyncGroupChange,
  ]);

  return (
    <div className="flex h-[calc(100vh-3.5rem)] w-full flex-col overflow-hidden bg-canvas">
      <input
        ref={toolbarFileInputRef}
        type="file"
        data-testid="studio-file-input"
        aria-label="上传安装包或直传文件至真机"
        className="hidden"
        onChange={(e) => {
          const selected = e.target.files?.[0];
          void handleStudioFileTransfer(selected);
        }}
      />

      {/* Top HUD Telemetry & Quality Bar */}
      <HudCapsule
        stats={hudStats}
        connectionState={connectionState}
        panelOpen={panelOpen}
        transportMode={hudStats.transportMode ?? "ws"}
        switchingTransport={switchingTransport}
        recorderMode={recorderMode}
        recordedStepsCount={recordedSteps.length}
        activeSyncFollowersCount={
          activeSyncGroup ? activeSyncGroup.followerSerials.length : 0
        }
        audioMuted={audioMuted}
        audioActive={hudStats.audioActive}
        harmonyBadgeLabel={
          effectivePlatform === "harmonyos"
            ? "HarmonyOS NEXT"
            : isHarmonyDevice
              ? "HarmonyOS"
              : null
        }
        onToggleAudioMute={handleToggleAudioMute}
        onTriggerFileUpload={() => toolbarFileInputRef.current?.click()}
        onRotateScreen={handleRotateScreen}
        onVolumeUp={() => controllerRef.current?.volumeUp()}
        onVolumeDown={() => controllerRef.current?.volumeDown()}
        onScreenshot={() => void handleToolbarScreenshot()}
        onQuickRecordAction={handleQuickRecordToggle}
        onOpenSyncPanel={() => {
          setPanelOpen(true);
          setActiveRightTab("sync");
        }}
        onSwitchTransportMode={
          effectivePlatform === "ios" || effectivePlatform === "harmonyos"
            ? undefined
            : (mode) => void handleSwitchTransportMode(mode)
        }
        onSelectQuality={(preset: QualityPresetName) =>
          controllerRef.current?.setQuality(preset)
        }
        onTogglePanel={() => setPanelOpen((v) => !v)}
        onExit={handleExplicitExit}
      />

      {/* AI MCP Human-in-the-Loop Live Takeover Request Banner */}
      {studioTakeoverReason && (
        <div
          role="status"
          data-testid="studio-mcp-takeover-banner"
          className="flex items-center justify-between gap-3 border-b border-violet-500/45 bg-gradient-to-r from-violet-500/15 via-indigo-500/15 to-cyan-500/15 px-5 py-1.5 text-xs font-medium text-violet-900 dark:text-cyan-100"
        >
          <div className="flex items-center gap-2">
            <span className="h-2 w-2 shrink-0 animate-pulse rounded-full bg-cyan-400 ring-2 ring-violet-500/50" />
            <span>🤖 AI Agent 正在请求人工协助：{studioTakeoverReason}</span>
          </div>
        </div>
      )}

      {/* Financial Security FLAG_SECURE Detection & Blind Watermark Advisory Banner */}
      {device.flagSecure && !flagSecureDismissed && (
        <div
          role="status"
          data-testid="flag-secure-banner"
          className="flex items-center justify-between gap-3 border-b border-indigo-500/40 bg-indigo-500/12 px-5 py-1.5 text-xs text-indigo-900 dark:text-indigo-200"
        >
          <div className="flex items-center gap-2">
            <span className="leading-snug">
              🔒 检测到当前窗口启用了系统防截屏保护 (FLAG_SECURE)，画面已被系统隐藏（触控与指令仍可交互）；内网测试包建议关闭该标志并开启 AeroTest 动态盲水印保护
            </span>
          </div>
          <button
            type="button"
            aria-label="关闭防截屏保护提示"
            onClick={() => setFlagSecureDismissed(true)}
            className="shrink-0 rounded p-0.5 text-indigo-700 hover:bg-indigo-500/20 dark:text-indigo-300"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {/* Automatic ADB Shell Touch Compatibility Banner */}
      {device.touchFallback && !touchFallbackDismissed && (
        <div
          role="status"
          data-testid="touch-fallback-banner"
          className="flex items-center justify-between gap-3 border-b border-amber-500/35 bg-amber-500/12 px-5 py-1.5 text-xs text-amber-800 dark:text-amber-200"
        >
          <div className="flex items-center gap-2">
            <ShieldAlert className="h-3.5 w-3.5 shrink-0 text-amber-600 dark:text-amber-400" />
            <span>
              已自动启用 ADB Shell 触控兼容通道（检测到系统限制模拟点击或低版本兼容模式）
            </span>
          </div>
          <button
            type="button"
            aria-label="关闭触控兼容提示"
            onClick={() => setTouchFallbackDismissed(true)}
            className="rounded p-0.5 text-amber-700 hover:bg-amber-500/20 dark:text-amber-300"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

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
          {/* Center Responsive Screen Stage (with Drag-and-Drop File & Package Transfer) */}
          <div
            ref={stageContainerRef}
            data-testid="remote-phone-stage"
            onDragEnter={(e) => {
              e.preventDefault();
              if (isDeviceUnplugged) {
                return;
              }
              dragDepthRef.current += 1;
              setStageDragActive(true);
            }}
            onDragOver={(e) => {
              e.preventDefault();
              if (!isDeviceUnplugged && !stageDragActive) {
                setStageDragActive(true);
              }
            }}
            onDragLeave={(e) => {
              e.preventDefault();
              dragDepthRef.current = Math.max(0, dragDepthRef.current - 1);
              if (dragDepthRef.current === 0) {
                setStageDragActive(false);
              }
            }}
            onDrop={(e) => {
              e.preventDefault();
              dragDepthRef.current = 0;
              setStageDragActive(false);
              const dropped = e.dataTransfer?.files?.[0];
              void handleStudioFileTransfer(dropped);
            }}
            className="studio-dot-stage relative flex min-h-0 min-w-0 flex-1 items-center justify-center overflow-hidden p-4"
          >
            {/* Floating File Transfer / Package Install Progress Banner */}
            {fileTransferState && (
              <div
                role="status"
                data-testid="studio-file-transfer-banner"
                className={`absolute left-1/2 top-3 z-30 flex w-full max-w-md -translate-x-1/2 flex-col gap-1.5 rounded-xl border px-3.5 py-2.5 text-xs shadow-xl backdrop-blur-md ${
                  fileTransferState.status === "error"
                    ? "border-rose-500/45 bg-surface/95 text-rose-700 dark:text-rose-300"
                    : fileTransferState.status === "done"
                      ? "border-emerald-500/45 bg-surface/95 text-emerald-700 dark:text-emerald-300"
                      : "border-cyan-500/45 bg-surface/95 text-[var(--text-primary)]"
                }`}
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-1.5 font-medium">
                    {fileTransferState.status === "uploading" ? (
                      <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-cyan-500" />
                    ) : fileTransferState.status === "done" ? (
                      <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-500" />
                    ) : (
                      <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-rose-500" />
                    )}
                    <span className="truncate">{fileTransferState.message}</span>
                  </div>
                  {fileTransferState.status === "uploading" ? (
                    <span className="shrink-0 font-mono text-[11px] font-semibold text-cyan-600 dark:text-cyan-300 tabular-nums">
                      {fileTransferState.progress}%
                    </span>
                  ) : (
                    <button
                      type="button"
                      aria-label="关闭文件传输提示"
                      onClick={() => setFileTransferState(null)}
                      className="shrink-0 rounded p-0.5 opacity-75 hover:opacity-100"
                    >
                      <X className="h-3.5 w-3.5" />
                    </button>
                  )}
                </div>
                {fileTransferState.status === "uploading" && (
                  <div className="h-1.5 w-full overflow-hidden rounded-full bg-slate-200 dark:bg-slate-800">
                    <div
                      className="h-full rounded-full bg-cyan-500 transition-all duration-150"
                      style={{ width: `${fileTransferState.progress}%` }}
                    />
                  </div>
                )}
              </div>
            )}

            {/* Glassmorphic Drag-and-Drop Overlay */}
            {stageDragActive && (
              <div
                data-testid="stage-file-drop-overlay"
                className="pointer-events-none absolute inset-3 z-40 flex flex-col items-center justify-center gap-3 rounded-2xl border-2 border-dashed border-cyan-400/80 bg-slate-950/75 p-6 text-center text-slate-100 backdrop-blur-md"
              >
                <div className="flex h-12 w-12 items-center justify-center rounded-2xl bg-cyan-500/20 text-cyan-300 ring-1 ring-cyan-400/40">
                  <Upload className="h-6 w-6" />
                </div>
                <div className="text-sm font-semibold">
                  释放文件以安装应用 (.apk/.hap/.ipa) 或直传真机下载目录
                </div>
                <div className="text-xs text-slate-300">
                  安装包自动调用系统安装器，其他任意文件自动直传真机 Download 目录
                </div>
              </div>
            )}
            <div className="flex items-center gap-3.5">
              {/* Tactile Rounded Phone Bezel */}
              <div
                className={`relative rounded-[28px] border-[6px] bg-black shadow-2xl transition-shadow ${
                  isInspectorTabActive && inspectorPickMode
                    ? "border-cyan-500/80 ring-4 ring-cyan-500/20"
                    : stageFocused && directKeyboardEnabled
                      ? "border-blue-500/80 ring-4 ring-blue-500/20"
                      : "border-zinc-800 dark:border-zinc-700"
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
                    data-testid="remote-touch-surface"
                    data-cursor-mode={
                      isInspectorPickCursor
                        ? "crosshair"
                        : touchContact?.isPressed
                          ? "finger-pressed"
                          : "finger-hover"
                    }
                    aria-label={`${formatDeviceDisplayName(device)} 远控触控画布`}
                    onFocus={() => setStageFocused(true)}
                    onBlur={() => setStageFocused(false)}
                    onPointerDown={(e) => {
                      if (e.button !== 0 && e.pointerType === "mouse") {
                        return;
                      }
                      startTouchVisualFeedback(e.clientX, e.clientY);
                    }}
                    onPointerMove={(e) =>
                      moveTouchVisualFeedback(e.clientX, e.clientY)
                    }
                    onPointerUp={(e) =>
                      finishTouchVisualFeedback(e.clientX, e.clientY)
                    }
                    onPointerCancel={() => finishTouchVisualFeedback()}
                    onMouseDown={(e) => {
                      if (e.button !== 0) {
                        return;
                      }
                      if (!touchContactRef.current?.isPressed) {
                        startTouchVisualFeedback(e.clientX, e.clientY);
                      }
                    }}
                    onMouseMove={(e) =>
                      moveTouchVisualFeedback(e.clientX, e.clientY)
                    }
                    onMouseUp={(e) =>
                      finishTouchVisualFeedback(e.clientX, e.clientY)
                    }
                    onKeyDown={handleStageKeyDown}
                    style={{
                      width: `${screenW}px`,
                      height: `${screenH}px`,
                      touchAction: "none",
                      cursor: isInspectorPickCursor
                        ? undefined
                        : touchContact?.isPressed
                          ? FINGER_TOUCH_CURSOR_PRESSED
                          : FINGER_TOUCH_CURSOR_HOVER,
                    }}
                    className={`relative overflow-hidden rounded-[22px] bg-slate-950 outline-none select-none ${
                      isInspectorPickCursor ? "cursor-crosshair" : ""
                    }`}
                  >
                    <canvas
                      ref={canvasRef}
                      className={
                        isCanvasEngine
                          ? "block h-full w-full pointer-events-none"
                          : "hidden"
                      }
                    />
                    <video
                      ref={videoRef}
                      muted
                      playsInline
                      className={
                        !isCanvasEngine && !isWebRTCEngine
                          ? "block h-full w-full object-fill pointer-events-none"
                          : "hidden"
                      }
                    />
                    <video
                      ref={webrtcVideoRef}
                      autoPlay
                      playsInline
                      muted
                      data-testid="webrtc-video-surface"
                      onLoadedData={() => setHasFirstFrame(true)}
                      className={
                        isWebRTCEngine
                          ? "block h-full w-full object-fill pointer-events-none"
                          : "hidden"
                      }
                    />

                    {/* Dynamic Anti-Leakage Enterprise Screen Watermark */}
                    <WatermarkOverlay username={currentUser?.name} />

                    {/* Live Touch Ripple & Directional Swipe Trail Feedback Overlay */}
                    <div
                      data-testid="touch-gesture-feedback-overlay"
                      aria-hidden="true"
                      className="pointer-events-none absolute inset-0 z-20 overflow-hidden rounded-[22px]"
                    >
                      {((touchContact?.isPressed &&
                        Math.hypot(
                          touchContact.currX - touchContact.downX,
                          touchContact.currY - touchContact.downY
                        ) > 12) ||
                        (!touchContact?.isPressed &&
                          fadingRipple?.isSwipe)) && (
                        <svg
                          data-testid="touch-swipe-trail"
                          width={screenW}
                          height={screenH}
                          viewBox={`0 0 ${screenW} ${screenH}`}
                          className={`absolute inset-0 h-full w-full ${
                            touchContact?.isPressed
                              ? "opacity-95"
                              : "opacity-60 transition-opacity duration-300"
                          }`}
                        >
                          <defs>
                            <marker
                              id="aerotest-swipe-arrowhead"
                              markerWidth="8"
                              markerHeight="8"
                              refX="6.5"
                              refY="4"
                              orient="auto"
                            >
                              <path
                                d="M 1 1 L 7 4 L 1 7 z"
                                fill="#38bdf8"
                              />
                            </marker>
                          </defs>
                          <circle
                            cx={
                              touchContact?.isPressed
                                ? touchContact.downX
                                : (fadingRipple?.downX ?? 0)
                            }
                            cy={
                              touchContact?.isPressed
                                ? touchContact.downY
                                : (fadingRipple?.downY ?? 0)
                            }
                            r="4"
                            fill="#38bdf8"
                            fillOpacity="0.65"
                          />
                          <line
                            x1={
                              touchContact?.isPressed
                                ? touchContact.downX
                                : (fadingRipple?.downX ?? 0)
                            }
                            y1={
                              touchContact?.isPressed
                                ? touchContact.downY
                                : (fadingRipple?.downY ?? 0)
                            }
                            x2={
                              touchContact?.isPressed
                                ? touchContact.currX
                                : (fadingRipple?.endX ?? 0)
                            }
                            y2={
                              touchContact?.isPressed
                                ? touchContact.currY
                                : (fadingRipple?.endY ?? 0)
                            }
                            stroke="#38bdf8"
                            strokeWidth="2.4"
                            strokeLinecap="round"
                            strokeDasharray="1 0"
                            markerEnd="url(#aerotest-swipe-arrowhead)"
                          />
                        </svg>
                      )}

                      {touchContact?.isPressed && (
                        <div
                          data-testid="touch-contact-indicator"
                          style={{
                            left: `${touchContact.currX}px`,
                            top: `${touchContact.currY}px`,
                          }}
                          className="absolute h-9 w-9 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-sky-300/90 bg-sky-400/25 shadow-[0_0_16px_rgba(56,189,248,0.55)]"
                        />
                      )}

                      {!touchContact?.isPressed && fadingRipple && (
                        <div
                          key={fadingRipple.id}
                          data-testid="touch-tap-ripple"
                          style={{
                            left: `${fadingRipple.endX}px`,
                            top: `${fadingRipple.endY}px`,
                          }}
                          className="absolute h-10 w-10 -translate-x-1/2 -translate-y-1/2 animate-ping rounded-full border-2 border-sky-300/80 bg-sky-400/20"
                        />
                      )}
                    </div>

                    {/* First-frame handshake overlay */}
                    {!hasFirstFrame && !isStreamInterrupted && (
                      <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center gap-2.5 bg-slate-950/85 text-slate-200">
                        <Loader2 className="h-6 w-6 animate-spin text-blue-400" />
                        <span className="text-xs font-medium">
                          {effectivePlatform === "ios"
                            ? "正在同步首帧 iOS WDA 画面..."
                            : effectivePlatform === "harmonyos"
                              ? "正在同步首帧 HarmonyOS HDC 画面..."
                              : "正在同步首帧 H.264 画面..."}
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

          {/* Bottom Collapsible Live Logcat / Hilog + Interactive ADB / HDC Shell Dock */}
          <BottomDebugDock
            serial={device.serial}
            platform={effectivePlatform}
            isHarmony={effectivePlatform === "harmonyos"}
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
