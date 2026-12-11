import type { QualityPresetName } from "@aerotest/protocol";
import {
  Activity,
  Camera,
  CircleDot,
  Cpu,
  Gauge,
  LogOut,
  PanelRightClose,
  PanelRightOpen,
  RadioTower,
  RotateCw,
  Upload,
  Volume1,
  Volume2,
  VolumeX,
} from "lucide-react";
import React from "react";
import type {
  SessionConnectionState,
  SessionHudStats,
  SessionTransportMode,
} from "../features/remote/sessionController";
import type { RecorderMode } from "./RecorderDrawer";

export interface HudCapsuleProps {
  stats: SessionHudStats;
  connectionState: SessionConnectionState;
  panelOpen: boolean;
  transportMode?: SessionTransportMode;
  switchingTransport?: boolean;
  recorderMode?: RecorderMode;
  recordedStepsCount?: number;
  activeSyncFollowersCount?: number;
  audioMuted?: boolean;
  audioActive?: boolean;
  harmonyBadgeLabel?: string | null;
  onToggleAudioMute?: () => void;
  onTriggerFileUpload?: () => void;
  onRotateScreen?: () => void;
  onVolumeUp?: () => void;
  onVolumeDown?: () => void;
  onScreenshot?: () => void;
  onQuickRecordAction?: () => void;
  onOpenSyncPanel?: () => void;
  onSwitchTransportMode?: (mode: SessionTransportMode) => void;
  onSelectQuality: (preset: QualityPresetName) => void;
  onTogglePanel: () => void;
  onExit: () => void;
}

const QUALITY_OPTIONS: Array<{
  value: QualityPresetName;
  label: string;
  hint: string;
}> = [
  {
    value: "fluent",
    label: "流畅 540p",
    hint: "流畅 540p · 低带宽弱网省流模式",
  },
  {
    value: "hd",
    label: "高清 720p",
    hint: "高清 720p · 60fps 日常研发远控推荐档位",
  },
  {
    value: "original",
    label: "原画 1080p",
    hint: "原画 1080p · 像素级 UI 视觉验收模式",
  },
];

export function formatBitrate(kbps: number): string {
  if (!Number.isFinite(kbps) || kbps <= 0) {
    return "0 kbps";
  }
  if (kbps >= 1000) {
    return `${(kbps / 1000).toFixed(2)} Mbps`;
  }
  return `${Math.round(kbps)} kbps`;
}

export const HudCapsule: React.FC<HudCapsuleProps> = ({
  stats,
  connectionState,
  panelOpen,
  transportMode,
  switchingTransport = false,
  recorderMode = "idle",
  recordedStepsCount = 0,
  activeSyncFollowersCount = 0,
  audioMuted,
  audioActive,
  harmonyBadgeLabel,
  onToggleAudioMute,
  onTriggerFileUpload,
  onRotateScreen,
  onVolumeUp,
  onVolumeDown,
  onScreenshot,
  onQuickRecordAction,
  onOpenSyncPanel,
  onSwitchTransportMode,
  onSelectQuality,
  onTogglePanel,
  onExit,
}) => {
  const effectiveAudioMuted = audioMuted ?? stats.audioMuted ?? false;
  const effectiveAudioActive = audioActive ?? stats.audioActive ?? false;
  const effectiveTransport: SessionTransportMode =
    transportMode ?? stats.transportMode ?? "ws";
  const rtt = stats.rttMs;
  let rttDotClass = "bg-slate-400";
  let rttTextClass = "text-[var(--text-secondary)]";
  if (rtt !== null) {
    if (rtt < 35) {
      rttDotClass = "bg-emerald-500";
      rttTextClass = "text-emerald-600 dark:text-emerald-400";
    } else if (rtt <= 90) {
      rttDotClass = "bg-amber-500";
      rttTextClass = "text-amber-600 dark:text-amber-400";
    } else {
      rttDotClass = "bg-rose-500";
      rttTextClass = "text-rose-600 dark:text-rose-400";
    }
  }

  return (
    <div className="flex flex-wrap items-center justify-between gap-3 border-b border-subtle bg-chrome/90 px-4 py-2 backdrop-blur-md">
      {/* Left Telemetry Pill */}
      <div className="flex flex-wrap items-center gap-2">
        <div className="flex items-center gap-3 rounded-full border border-subtle bg-surface px-3.5 py-1 text-xs shadow-sm">
          {/* FPS */}
          <div className="flex items-center gap-1.5 font-mono tabular-nums">
            <Activity className="h-3.5 w-3.5 text-blue-500" />
            <span className="font-semibold text-[var(--text-primary)]">
              {stats.fps}
            </span>
            <span className="text-[11px] text-[var(--text-muted)]">FPS</span>
          </div>

          <span className="h-3.5 w-px bg-[var(--border-subtle)]" />

          {/* Bitrate */}
          <div className="flex items-center gap-1.5 font-mono tabular-nums">
            <Gauge className="h-3.5 w-3.5 text-indigo-500" />
            <span className="font-semibold text-[var(--text-primary)]">
              {formatBitrate(stats.kbps)}
            </span>
          </div>

          <span className="h-3.5 w-px bg-[var(--border-subtle)]" />

          {/* RTT */}
          <div className="flex items-center gap-1.5 font-mono tabular-nums">
            <span className={`h-2 w-2 rounded-full ${rttDotClass}`} />
            <span className={`font-semibold ${rttTextClass}`}>
              {rtt !== null ? `${rtt < 10 ? rtt.toFixed(1) : Math.round(rtt)} ms` : "-- ms"}
            </span>
            <span className="text-[11px] text-[var(--text-muted)]">RTT</span>
          </div>
        </div>

        {harmonyBadgeLabel && (
          <span
            data-testid="hud-harmony-badge"
            className="inline-flex items-center gap-1 rounded-full border border-cyan-500/40 bg-cyan-500/15 px-2.5 py-1 font-mono text-[11px] font-semibold text-cyan-700 ring-1 ring-amber-400/30 dark:text-cyan-300"
          >
            <span>◎ {harmonyBadgeLabel}</span>
          </span>
        )}

        {/* Active Decoder Engine Badge */}
        <span
          data-testid="hud-decoder-engine-badge"
          className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 font-mono text-[11px] font-semibold ${
            stats.engineName === "WebRTC H.264"
              ? "border-emerald-500/35 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300"
              : stats.engineName === "WebCodecs GPU"
                ? "border-blue-500/30 bg-blue-500/10 text-blue-700 dark:text-blue-300"
                : stats.engineName === "MJPEG Canvas"
                  ? "border-purple-500/30 bg-purple-500/10 text-purple-700 dark:text-purple-300"
                  : "border-teal-500/30 bg-teal-500/10 text-teal-700 dark:text-teal-300"
          }`}
          title={
            stats.engineName === "WebRTC H.264"
              ? "纯 Go pion/webrtc 零转码 H.264 RTP + DataChannel P2P 传输"
              : stats.engineName === "WebCodecs GPU"
                ? "浏览器硬件加速 WebCodecs H.264 零缓冲直解"
                : stats.engineName === "MJPEG Canvas"
                  ? "iOS WDA createImageBitmap 零泄漏 Canvas 渲染引擎"
                  : "JMuxer MediaSource 低延迟兼容解码 (支持非 HTTPS 局域网)"
          }
        >
          <Cpu className="h-3 w-3" />
          {stats.engineName}
        </span>

        {/* Transport Mode Pill Selector: WS 中继 / WebRTC P2P */}
        {onSwitchTransportMode && stats.engineName !== "MJPEG Canvas" && (
          <div
            role="group"
            aria-label="传输引擎切换"
            data-testid="hud-transport-selector"
            className="inline-flex items-center rounded-full border border-subtle bg-canvas p-0.5 text-[11px]"
          >
            <button
              type="button"
              disabled={switchingTransport}
              onClick={() => onSwitchTransportMode("ws")}
              data-testid="hud-transport-ws-btn"
              title="通过 WebSocket 二进制多路复用通道传输音视频与触控指令 (稳定穿透复杂内网防火墙)"
              className={`rounded-full px-2.5 py-0.5 font-semibold transition-all ${
                effectiveTransport === "ws"
                  ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                  : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
              }`}
            >
              WS 中继
            </button>
            <button
              type="button"
              disabled={switchingTransport}
              onClick={() => onSwitchTransportMode("webrtc")}
              data-testid="hud-transport-webrtc-btn"
              title="切换至纯 Go Pion WebRTC H.264 RTP + DataChannel 点对点低延迟传输"
              className={`rounded-full px-2.5 py-0.5 font-semibold transition-all ${
                effectiveTransport === "webrtc"
                  ? "bg-emerald-600 text-white shadow-sm"
                  : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
              }`}
            >
              WebRTC P2P
            </button>
          </div>
        )}

        {activeSyncFollowersCount > 0 && (
          <button
            type="button"
            onClick={onOpenSyncPanel}
            title="点击打开 1 控 N 跨平台控件语义群控面板"
            className="inline-flex items-center gap-1.5 rounded-full border border-emerald-500/35 bg-emerald-500/10 px-2.5 py-1 text-[11px] font-semibold text-emerald-700 hover:bg-emerald-500/20 dark:text-emerald-300"
          >
            <RadioTower className="h-3 w-3 animate-pulse" />
            <span>1控{activeSyncFollowersCount} 语义同步中</span>
          </button>
        )}

        {connectionState === "connecting" && (
          <span className="rounded-full bg-amber-500/15 px-2.5 py-0.5 text-[11px] font-medium text-amber-700 dark:text-amber-300">
            正在握手视频流...
          </span>
        )}
      </div>

      {/* Right Controls: Quick File Push / Audio / Volume / Rotate / Screenshot + Recorder + Quality + Sidebar Toggle + Exit */}
      <div className="flex flex-wrap items-center gap-1.5">
        {onTriggerFileUpload && (
          <button
            type="button"
            onClick={onTriggerFileUpload}
            data-testid="hud-upload-file-btn"
            title="上传安装包 (.apk/.hap/.ipa) 或直传任意文件至真机下载目录"
            className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-subtle bg-surface px-2.5 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:border-cyan-500/45 hover:text-cyan-600 dark:hover:text-cyan-300"
          >
            <Upload className="h-3.5 w-3.5" />
            <span>传文件</span>
          </button>
        )}

        {onToggleAudioMute && (
          <button
            type="button"
            onClick={onToggleAudioMute}
            data-testid="hud-audio-toggle-btn"
            title={
              effectiveAudioMuted
                ? "点击恢复真机实时音频播放"
                : "真机实时音频同传已开启 (点击静音)"
            }
            className={`inline-flex h-8 items-center gap-1.5 rounded-lg border px-2.5 text-xs font-medium transition-colors ${
              effectiveAudioMuted
                ? "border-subtle bg-surface text-[var(--text-muted)] hover:text-[var(--text-primary)]"
                : "border-emerald-500/35 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300"
            }`}
          >
            {effectiveAudioMuted ? (
              <VolumeX className="h-3.5 w-3.5" />
            ) : (
              <Volume2 className="h-3.5 w-3.5" />
            )}
            <span>{effectiveAudioMuted ? "静音" : "声音"}</span>
            {effectiveAudioActive && !effectiveAudioMuted && (
              <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-500" />
            )}
          </button>
        )}

        {(onVolumeDown || onVolumeUp) && (
          <div
            role="group"
            aria-label="真机音量调节"
            className="inline-flex h-8 items-center rounded-lg border border-subtle bg-surface px-0.5 text-xs"
          >
            {onVolumeDown && (
              <button
                type="button"
                onClick={onVolumeDown}
                data-testid="hud-volume-down-btn"
                title="音量 -"
                aria-label="音量减"
                className="inline-flex h-7 items-center gap-0.5 rounded-md px-1.5 font-mono font-semibold text-[var(--text-secondary)] transition-colors hover:bg-canvas hover:text-[var(--text-primary)]"
              >
                <Volume1 className="h-3 w-3" />
                <span>-</span>
              </button>
            )}
            {onVolumeUp && (
              <button
                type="button"
                onClick={onVolumeUp}
                data-testid="hud-volume-up-btn"
                title="音量 +"
                aria-label="音量加"
                className="inline-flex h-7 items-center gap-0.5 rounded-md px-1.5 font-mono font-semibold text-[var(--text-secondary)] transition-colors hover:bg-canvas hover:text-[var(--text-primary)]"
              >
                <Volume2 className="h-3 w-3" />
                <span>+</span>
              </button>
            )}
          </div>
        )}

        {onRotateScreen && (
          <button
            type="button"
            onClick={onRotateScreen}
            data-testid="hud-rotate-btn"
            title="旋转屏幕方向 (Ctrl/Cmd + R)"
            className="inline-flex h-8 items-center gap-1 rounded-lg border border-subtle bg-surface px-2.5 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:border-blue-500/40 hover:text-[var(--text-primary)]"
          >
            <RotateCw className="h-3.5 w-3.5" />
            <span>旋转</span>
          </button>
        )}

        {onScreenshot && (
          <button
            type="button"
            onClick={onScreenshot}
            data-testid="hud-screenshot-btn"
            title="截取高清 PNG 画面并立即下载"
            className="inline-flex h-8 items-center gap-1 rounded-lg border border-subtle bg-surface px-2.5 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:border-blue-500/40 hover:text-[var(--text-primary)]"
          >
            <Camera className="h-3.5 w-3.5" />
            <span>截屏</span>
          </button>
        )}

        {onQuickRecordAction && (
          <button
            type="button"
            onClick={onQuickRecordAction}
            data-testid="hud-record-btn"
            title="开启 12px 无阻塞控件语义动作录制，一键沉淀自动化回归用例"
            className={`inline-flex h-8 items-center gap-1.5 rounded-lg border px-2.5 text-xs font-semibold transition-colors ${
              recorderMode === "recording"
                ? "border-rose-500/45 bg-rose-500/15 text-rose-700 dark:text-rose-300"
                : recorderMode === "paused"
                  ? "border-amber-500/45 bg-amber-500/15 text-amber-700 dark:text-amber-300"
                  : "border-subtle bg-surface text-[var(--text-secondary)] hover:border-rose-500/40 hover:text-rose-600 dark:hover:text-rose-400"
            }`}
          >
            <CircleDot
              className={`h-3.5 w-3.5 ${
                recorderMode === "recording"
                  ? "animate-pulse text-rose-500"
                  : recorderMode === "paused"
                    ? "text-amber-500"
                    : ""
              }`}
            />
            <span>
              {recorderMode === "recording"
                ? `录制中 (${recordedStepsCount})`
                : recorderMode === "paused"
                  ? `已暂停 (${recordedStepsCount})`
                  : "语义录制"}
            </span>
          </button>
        )}

        <div
          className="inline-flex items-center rounded-lg border border-subtle bg-canvas p-0.5"
          role="group"
          aria-label="画质档位切换"
        >
          {QUALITY_OPTIONS.map((opt) => {
            const active = stats.qualityPreset === opt.value;
            return (
              <button
                key={opt.value}
                type="button"
                title={opt.hint}
                onClick={() => onSelectQuality(opt.value)}
                className={`rounded-md px-2.5 py-1 text-xs font-medium transition-all ${
                  active
                    ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                    : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                }`}
              >
                {opt.label}
              </button>
            );
          })}
        </div>

        <button
          type="button"
          onClick={onTogglePanel}
          data-testid="hud-toggle-sidebar-btn"
          title={panelOpen ? "收起右侧效率面板以放大画布" : "展开右侧效率面板"}
          className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-subtle bg-surface px-2.5 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:border-blue-500/40 hover:text-[var(--text-primary)]"
        >
          {panelOpen ? (
            <PanelRightClose className="h-3.5 w-3.5" />
          ) : (
            <PanelRightOpen className="h-3.5 w-3.5" />
          )}
          <span>{panelOpen ? "收起侧栏" : "展开侧栏"}</span>
        </button>

        <button
          type="button"
          onClick={onExit}
          title="释放当前设备独占租约并返回真机设备矩阵"
          className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-rose-500/35 bg-rose-500/10 px-3 text-xs font-semibold text-rose-700 transition-colors hover:bg-rose-600 hover:text-white dark:text-rose-300 dark:hover:bg-rose-600 dark:hover:text-white"
        >
          <LogOut className="h-3.5 w-3.5" />
          <span>退出远控</span>
        </button>
      </div>
    </div>
  );
};
