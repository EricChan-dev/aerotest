import {
  type DeviceSnapshot,
  effectiveDevicePlatform,
  type ScreenMeta,
} from "@aerotest/protocol";
import {
  AlertCircle,
  Check,
  ClipboardCheck,
  ClipboardCopy,
  ClipboardPaste,
  Cpu,
  Keyboard,
  Send,
  Type,
} from "lucide-react";
import React, { useCallback, useEffect, useRef, useState } from "react";
import type { RemoteSessionController } from "../features/remote/sessionController";
import {
  DEFAULT_STUDIO_EXTENSION_SLOTS,
  type StudioTabDescriptor,
  type StudioTabId,
} from "../features/workspace/studioTabs";
import { safeCopyText } from "../lib/clipboard";
import { formatDeviceDisplayName } from "./DeviceCard";

export const STUDIO_PANEL_WIDTH_STORAGE_KEY = "aerotest.studioRightPanelWidth";
export const STUDIO_PANEL_MIN_WIDTH = 280;
export const STUDIO_PANEL_MAX_WIDTH = 760;

function clampPanelWidth(width: number): number {
  return Math.min(
    STUDIO_PANEL_MAX_WIDTH,
    Math.max(STUDIO_PANEL_MIN_WIDTH, Math.round(width))
  );
}

function readStoredPanelWidth(): number | null {
  if (typeof window === "undefined") {
    return null;
  }
  try {
    const raw = window.localStorage?.getItem(STUDIO_PANEL_WIDTH_STORAGE_KEY);
    if (!raw) {
      return null;
    }
    const parsed = Number.parseInt(raw.trim(), 10);
    if (
      Number.isFinite(parsed) &&
      parsed >= STUDIO_PANEL_MIN_WIDTH &&
      parsed <= STUDIO_PANEL_MAX_WIDTH
    ) {
      return parsed;
    }
  } catch {
    // Ignore storage access restrictions
  }
  return null;
}

export interface ControlPanelProps {
  device: DeviceSnapshot;
  sessionId: string;
  screenMeta: ScreenMeta | null;
  controller: RemoteSessionController | null;
  directKeyboardEnabled: boolean;
  onToggleDirectKeyboard: (enabled: boolean) => void;
  incomingClipboard: string;
  incomingClipboardAt: number | null;
  onSendText: (text: string) => void;
  onPushClipboard: (text: string, autoPaste: boolean) => void;
  extensionTabs?: StudioTabDescriptor[];
  activeTab?: StudioTabId;
  onTabChange?: (tab: StudioTabId) => void;
}

export const ControlPanel: React.FC<ControlPanelProps> = ({
  device,
  sessionId,
  screenMeta,
  controller,
  directKeyboardEnabled,
  onToggleDirectKeyboard,
  incomingClipboard,
  incomingClipboardAt,
  onSendText,
  onPushClipboard,
  extensionTabs = DEFAULT_STUDIO_EXTENSION_SLOTS,
  activeTab: controlledTab,
  onTabChange,
}) => {
  const [internalTab, setInternalTab] = useState<StudioTabId>("control");
  const activeTab = controlledTab ?? internalTab;

  const handleSelectTab = (nextTab: StudioTabId) => {
    if (controlledTab === undefined) {
      setInternalTab(nextTab);
    }
    onTabChange?.(nextTab);
  };
  const [textInput, setTextInput] = useState("");
  const [outboundClipboard, setOutboundClipboard] = useState("");
  const [autoPasteOnPhone, setAutoPasteOnPhone] = useState(true);
  const [copiedHostStatus, setCopiedHostStatus] = useState<
    "idle" | "copied" | "failed"
  >("idle");
  const [pushedPhoneOk, setPushedPhoneOk] = useState(false);

  const handleInjectText = (e?: React.FormEvent) => {
    e?.preventDefault();
    if (!textInput) {
      return;
    }
    onSendText(textInput);
    setTextInput("");
  };

  const handleCopyIncomingToHost = async () => {
    if (!incomingClipboard) {
      return;
    }
    const ok = await safeCopyText(incomingClipboard);
    setCopiedHostStatus(ok ? "copied" : "failed");
    setTimeout(() => setCopiedHostStatus("idle"), 1600);
  };

  const handlePushToPhoneClipboard = () => {
    if (!outboundClipboard) {
      return;
    }
    onPushClipboard(outboundClipboard, autoPasteOnPhone);
    setPushedPhoneOk(true);
    setTimeout(() => setPushedPhoneOk(false), 1500);
  };

  const activeExtension = extensionTabs.find((t) => t.id === activeTab);
  const physW = screenMeta?.physicalWidth || device.width || 0;
  const physH = screenMeta?.physicalHeight || device.height || 0;
  const codedW = screenMeta?.codedWidth || 0;
  const codedH = screenMeta?.codedHeight || 0;
  const rotationDeg = ((screenMeta?.rotation ?? 0) % 4) * 90;

  const isWideInspector =
    activeTab === "inspector" ||
    activeTab === "webview" ||
    activeTab === "recorder" ||
    activeTab === "sync";

  const smartDefaultWidth = isWideInspector ? 440 : 340;
  const [customWidth, setCustomWidth] = useState<number | null>(() =>
    readStoredPanelWidth()
  );
  const [isDragging, setIsDragging] = useState(false);
  const activeDragCleanupRef = useRef<(() => void) | null>(null);
  const effectiveWidth = customWidth ?? smartDefaultWidth;

  useEffect(() => {
    return () => {
      activeDragCleanupRef.current?.();
      activeDragCleanupRef.current = null;
    };
  }, []);

  const startResizeDrag = useCallback(
    (startX: number) => {
      if (activeDragCleanupRef.current || typeof window === "undefined") {
        return;
      }
      const startWidth = effectiveWidth;
      let latestWidth = startWidth;
      const prevBodyCursor = document.body?.style.cursor ?? "";
      const prevBodyUserSelect = document.body?.style.userSelect ?? "";

      setIsDragging(true);
      if (document.body) {
        document.body.style.cursor = "col-resize";
        document.body.style.userSelect = "none";
      }

      const handleMove = (ev: MouseEvent | PointerEvent) => {
        const nextWidth = clampPanelWidth(startWidth + (startX - ev.clientX));
        latestWidth = nextWidth;
        setCustomWidth(nextWidth);
      };

      const finishDrag = () => {
        cleanup();
        try {
          window.localStorage?.setItem(
            STUDIO_PANEL_WIDTH_STORAGE_KEY,
            String(latestWidth)
          );
        } catch {
          // Ignore storage write errors
        }
      };

      const cleanup = () => {
        window.removeEventListener("mousemove", handleMove);
        window.removeEventListener("pointermove", handleMove);
        window.removeEventListener("mouseup", finishDrag);
        window.removeEventListener("pointerup", finishDrag);
        window.removeEventListener("pointercancel", finishDrag);
        if (document.body) {
          document.body.style.cursor = prevBodyCursor;
          document.body.style.userSelect = prevBodyUserSelect;
        }
        activeDragCleanupRef.current = null;
        setIsDragging(false);
      };

      activeDragCleanupRef.current = cleanup;
      window.addEventListener("mousemove", handleMove);
      window.addEventListener("pointermove", handleMove);
      window.addEventListener("mouseup", finishDrag);
      window.addEventListener("pointerup", finishDrag);
      window.addEventListener("pointercancel", finishDrag);
    },
    [effectiveWidth]
  );

  const handleResetDefaultWidth = useCallback(() => {
    activeDragCleanupRef.current?.();
    setCustomWidth(null);
    if (typeof window !== "undefined") {
      try {
        window.localStorage?.removeItem(STUDIO_PANEL_WIDTH_STORAGE_KEY);
      } catch {
        // Ignore storage errors
      }
    }
  }, []);

  return (
    <aside
      data-testid="studio-right-panel"
      style={{ width: `${effectiveWidth}px` }}
      className={`relative flex h-full shrink-0 flex-col border-l border-subtle bg-surface ${
        isDragging ? "" : "transition-[width] duration-150"
      } ${customWidth !== null ? "" : isWideInspector ? "w-[440px]" : "w-80"}`}
    >
      {/* Interactive Drag-to-Resize Splitter Handle */}
      <div
        data-testid="studio-panel-resizer"
        role="separator"
        aria-orientation="vertical"
        aria-label="拖拽调整右侧面板宽度"
        aria-valuemin={STUDIO_PANEL_MIN_WIDTH}
        aria-valuemax={STUDIO_PANEL_MAX_WIDTH}
        aria-valuenow={effectiveWidth}
        title="拖拽调整右侧面板宽度（双击恢复默认宽度）"
        onMouseDown={(e) => {
          if (e.button !== 0) {
            return;
          }
          e.preventDefault();
          startResizeDrag(e.clientX);
        }}
        onPointerDown={(e) => {
          if (e.button !== 0 && e.pointerType === "mouse") {
            return;
          }
          startResizeDrag(e.clientX);
        }}
        onDoubleClick={handleResetDefaultWidth}
        className="group/resizer absolute inset-y-0 left-0 z-20 -ml-1 flex w-2 cursor-col-resize items-center justify-center select-none touch-none"
      >
        <div
          className={`h-10 w-1 rounded-full transition-colors ${
            isDragging
              ? "bg-blue-500 shadow-[0_0_8px_rgba(59,130,246,0.65)]"
              : "bg-slate-400/35 group-hover/resizer:bg-blue-500/85"
          }`}
        />
      </div>

      {/* Extensible Studio Module Tab Strip (M1 Control + M2 Apps / UI Inspector + Phase 2/3 Hooks) */}
      <div className="flex items-center gap-1 border-b border-subtle bg-canvas/60 px-2.5 py-1.5 overflow-x-auto">
        {extensionTabs.map((tab) => {
          const isCurrent = tab.id === activeTab;
          return (
            <button
              key={tab.id}
              type="button"
              disabled={tab.disabled}
              onClick={() => handleSelectTab(tab.id)}
              title={
                tab.disabled && tab.badge
                  ? `${tab.label}将在 ${tab.badge} 里程碑开放接入`
                  : tab.label
              }
              className={`inline-flex shrink-0 items-center gap-1 rounded-md px-2.5 py-1 text-xs font-medium transition-colors ${
                isCurrent
                  ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                  : tab.disabled
                    ? "cursor-not-allowed text-[var(--text-muted)] opacity-65"
                    : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
              }`}
            >
              <span>{tab.label}</span>
              {tab.badge && (
                <span className="rounded bg-slate-500/15 px-1 py-0.2 font-mono text-[9px] font-semibold text-[var(--text-muted)]">
                  {tab.badge}
                </span>
              )}
            </button>
          );
        })}
      </div>

      {activeTab !== "control" && activeExtension?.render ? (
        <div className="flex min-h-0 flex-1 flex-col overflow-y-auto p-3.5">
          {activeExtension.render({
            device,
            sessionId,
            screenMeta,
            controller,
          })}
        </div>
      ) : (
        <div className="flex-1 space-y-4 overflow-y-auto p-3.5">
          {/* 1. Direct Keyboard Capture Toggle */}
          <section className="rounded-xl border border-subtle bg-canvas/45 p-3">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Keyboard className="h-4 w-4 text-blue-500" />
                <span className="text-xs font-semibold text-[var(--text-primary)]">
                  键盘直输模式
                </span>
              </div>
              <button
                type="button"
                role="switch"
                aria-checked={directKeyboardEnabled}
                aria-label="键盘直输开关"
                onClick={() => onToggleDirectKeyboard(!directKeyboardEnabled)}
                className={`relative inline-flex h-5 w-9 shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors ${
                  directKeyboardEnabled ? "bg-blue-600" : "bg-slate-400/50"
                }`}
              >
                <span
                  className={`pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow transition-transform ${
                    directKeyboardEnabled ? "translate-x-4" : "translate-x-0"
                  }`}
                />
              </button>
            </div>
            <p className="mt-1.5 text-[11px] leading-relaxed text-[var(--text-muted)]">
              开启后点击左侧手机屏幕画布即可直接敲击键盘输入英文数字、回车、退格、Tab 与方向键。
            </p>
          </section>

          {/* 2. Multi-Language / IME Text Injection */}
          <section className="rounded-xl border border-subtle bg-canvas/45 p-3">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2">
                <Type className="h-4 w-4 text-indigo-500" />
                <span className="text-xs font-semibold text-[var(--text-primary)]">
                  多语言文本快捷注入
                </span>
              </div>
              <span className="font-mono text-[10px] text-[var(--text-muted)]">
                ⌘/Ctrl + Enter
              </span>
            </div>
            <form onSubmit={handleInjectText} className="mt-2 space-y-2">
              <textarea
                rows={2}
                value={textInput}
                onChange={(e) => setTextInput(e.target.value)}
                onKeyDown={(e) => {
                  if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
                    e.preventDefault();
                    handleInjectText();
                  }
                }}
                placeholder="输入中文、测试账号或特殊字符注入当前焦点输入框..."
                className="w-full resize-none rounded-lg border border-subtle bg-surface px-2.5 py-1.5 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:border-blue-500 focus:outline-none"
              />
              <button
                type="submit"
                disabled={!textInput}
                className="flex h-8 w-full items-center justify-center gap-1.5 rounded-lg bg-blue-600 px-3 text-xs font-semibold text-white transition-colors hover:bg-blue-500 disabled:cursor-not-allowed disabled:opacity-50"
              >
                <Send className="h-3.5 w-3.5" />
                <span>发送至手机焦点处</span>
              </button>
            </form>
          </section>

          {/* 3. Bidirectional Clipboard Sync */}
          <section className="rounded-xl border border-subtle bg-canvas/45 p-3 space-y-3">
            <div className="flex items-center gap-2">
              <ClipboardPaste className="h-4 w-4 text-emerald-500" />
              <span className="text-xs font-semibold text-[var(--text-primary)]">
                双向剪贴板同步
              </span>
            </div>

            {/* Incoming: Phone -> Host */}
            <div className="rounded-lg border border-subtle bg-surface p-2.5">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[11px] font-medium text-[var(--text-secondary)]">
                  手机端最新复制
                  {incomingClipboardAt && (
                    <span className="ml-1 font-mono text-[10px] text-[var(--text-muted)] tabular-nums">
                      {new Date(incomingClipboardAt).toLocaleTimeString("zh-CN", {
                        hour12: false,
                      })}
                    </span>
                  )}
                </span>
                <button
                  type="button"
                  disabled={!incomingClipboard}
                  onClick={() => void handleCopyIncomingToHost()}
                  className="inline-flex items-center gap-1 rounded-md border border-subtle bg-canvas px-2 py-0.5 text-[11px] font-medium text-[var(--text-secondary)] transition-colors hover:border-blue-500/40 hover:text-[var(--text-primary)] disabled:cursor-not-allowed disabled:opacity-45"
                >
                  {copiedHostStatus === "copied" ? (
                    <>
                      <Check className="h-3 w-3 text-emerald-500" />
                      <span className="text-emerald-600 dark:text-emerald-400">
                        已复制
                      </span>
                    </>
                  ) : copiedHostStatus === "failed" ? (
                    <>
                      <AlertCircle className="h-3 w-3 text-rose-500" />
                      <span className="text-rose-600 dark:text-rose-400">
                        复制失败
                      </span>
                    </>
                  ) : (
                    <>
                      <ClipboardCopy className="h-3 w-3" />
                      <span>复制到本机</span>
                    </>
                  )}
                </button>
              </div>
              <div className="mt-1.5 max-h-20 overflow-y-auto break-all rounded bg-canvas/70 px-2 py-1.5 font-mono text-[11px] text-[var(--text-primary)]">
                {incomingClipboard ? (
                  incomingClipboard
                ) : (
                  <span className="font-sans text-[var(--text-muted)]">
                    在手机上执行复制操作后，内容将实时推送至此处
                  </span>
                )}
              </div>
            </div>

            {/* Outgoing: Host -> Phone */}
            <div className="space-y-2 pt-0.5">
              <textarea
                rows={2}
                value={outboundClipboard}
                onChange={(e) => setOutboundClipboard(e.target.value)}
                placeholder="输入需写入真机剪贴板的文本 / 链接 / Token..."
                className="w-full resize-none rounded-lg border border-subtle bg-surface px-2.5 py-1.5 text-xs text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:border-blue-500 focus:outline-none"
              />
              <label className="flex cursor-pointer items-center gap-2 text-xs text-[var(--text-secondary)] select-none">
                <input
                  type="checkbox"
                  checked={autoPasteOnPhone}
                  onChange={(e) => setAutoPasteOnPhone(e.target.checked)}
                  className="h-3.5 w-3.5 rounded border-subtle text-blue-600 focus:ring-blue-500"
                />
                <span>写入后自动在手机粘贴</span>
              </label>
              <button
                type="button"
                disabled={!outboundClipboard}
                onClick={handlePushToPhoneClipboard}
                className="flex h-8 w-full items-center justify-center gap-1.5 rounded-lg border border-subtle bg-surface px-3 text-xs font-semibold text-[var(--text-primary)] transition-colors hover:border-blue-500/45 hover:text-blue-600 dark:hover:text-blue-400 disabled:cursor-not-allowed disabled:opacity-50"
              >
                {pushedPhoneOk ? (
                  <>
                    <ClipboardCheck className="h-3.5 w-3.5 text-emerald-500" />
                    <span className="text-emerald-600 dark:text-emerald-400">
                      已同步至手机剪贴板
                    </span>
                  </>
                ) : (
                  <>
                    <ClipboardPaste className="h-3.5 w-3.5" />
                    <span>写入手机剪贴板</span>
                  </>
                )}
              </button>
            </div>
          </section>

          {/* 4. Device Hardware & Stream Details Card */}
          <section className="rounded-xl border border-subtle bg-canvas/45 p-3">
            <div className="flex items-center gap-2">
              <Cpu className="h-4 w-4 text-[var(--text-secondary)]" />
              <span className="text-xs font-semibold text-[var(--text-primary)]">
                设备硬件与流规格
              </span>
            </div>
            <dl className="mt-2.5 space-y-1.5 text-xs">
              <div className="flex items-center justify-between gap-2">
                <dt className="text-[var(--text-muted)]">型号</dt>
                <dd className="truncate font-medium text-[var(--text-primary)]">
                  {formatDeviceDisplayName(device)}
                </dd>
              </div>
              <div className="flex items-center justify-between gap-2">
                <dt className="text-[var(--text-muted)]">序列号</dt>
                <dd className="truncate font-mono text-[11px] text-[var(--text-secondary)]">
                  {device.serial}
                </dd>
              </div>
              <div className="flex items-center justify-between gap-2">
                <dt className="text-[var(--text-muted)]">系统 / SDK</dt>
                <dd className="font-medium text-[var(--text-primary)] tabular-nums">
                  {device.osVersion?.trim() ? (
                    <>
                      {device.osVersion.trim()}
                      {effectiveDevicePlatform(device) === "android" &&
                        device.sdkInt > 0 && <> · API {device.sdkInt}</>}
                    </>
                  ) : effectiveDevicePlatform(device) === "harmonyos" ? (
                    <>HarmonyOS NEXT {device.androidVersion || "5.0"}</>
                  ) : effectiveDevicePlatform(device) === "ios" ? (
                    <>iOS {device.androidVersion || "--"}</>
                  ) : (
                    <>
                      Android {device.androidVersion || "--"} · API{" "}
                      {device.sdkInt || "--"}
                    </>
                  )}
                </dd>
              </div>
              <div className="flex items-center justify-between gap-2">
                <dt className="text-[var(--text-muted)]">ABI 架构</dt>
                <dd className="font-mono text-[11px] text-[var(--text-secondary)]">
                  {device.abi || "arm64-v8a"}
                </dd>
              </div>
              <div className="flex items-center justify-between gap-2">
                <dt className="text-[var(--text-muted)]">物理尺寸</dt>
                <dd className="font-mono text-[11px] text-[var(--text-primary)] tabular-nums">
                  {physW > 0 && physH > 0 ? `${physW}×${physH}` : "--"}
                </dd>
              </div>
              <div className="flex items-center justify-between gap-2">
                <dt className="text-[var(--text-muted)]">编码流尺寸</dt>
                <dd className="font-mono text-[11px] text-[var(--text-primary)] tabular-nums">
                  {codedW > 0 && codedH > 0 ? `${codedW}×${codedH}` : "握手同步中"}
                </dd>
              </div>
              <div className="flex items-center justify-between gap-2">
                <dt className="text-[var(--text-muted)]">屏幕方向</dt>
                <dd className="font-mono text-[11px] text-[var(--text-secondary)] tabular-nums">
                  {rotationDeg}°
                </dd>
              </div>
              <div className="flex items-center justify-between gap-2">
                <dt className="text-[var(--text-muted)]">Agent 节点</dt>
                <dd className="max-w-[165px] truncate font-mono text-[11px] text-[var(--text-secondary)]">
                  {device.agentId || "local-embedded"}
                </dd>
              </div>
            </dl>
          </section>
        </div>
      )}
    </aside>
  );
};
