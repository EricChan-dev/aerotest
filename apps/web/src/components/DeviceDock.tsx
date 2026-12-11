import { AndroidKeyCode, DeviceCommandType } from "@aerotest/protocol";
import {
  Bell,
  Camera,
  Check,
  Circle,
  CornerUpLeft,
  Eye,
  EyeOff,
  Power,
  RotateCw,
  Square,
  Sun,
  Volume1,
  Volume2,
} from "lucide-react";
import React, { useState } from "react";

export interface DeviceDockProps {
  disabled?: boolean;
  onSendKey: (keyCode: AndroidKeyCode) => void;
  onSendDeviceCommand: (cmd: DeviceCommandType) => void;
  onScreenshot: () => Promise<boolean>;
}

interface DockButtonWithTooltipProps {
  id: string;
  ariaLabel: string;
  tooltipTitle: string;
  tooltipSubtitle: string;
  shortcut?: string;
  disabled?: boolean;
  extraClassName?: string;
  onClick: () => void;
  children: React.ReactNode;
}

const DockButtonWithTooltip: React.FC<DockButtonWithTooltipProps> = ({
  id,
  ariaLabel,
  tooltipTitle,
  tooltipSubtitle,
  shortcut,
  disabled = false,
  extraClassName = "",
  onClick,
  children,
}) => {
  return (
    <button
      type="button"
      disabled={disabled}
      onClick={onClick}
      aria-label={ariaLabel}
      data-testid={`dock-btn-${id}`}
      className={`group relative flex h-10 w-10 items-center justify-center rounded-xl border border-transparent text-[var(--text-secondary)] transition-all hover:border-subtle hover:bg-canvas hover:text-[var(--text-primary)] active:scale-95 disabled:cursor-not-allowed disabled:opacity-45 ${extraClassName}`}
    >
      {children}

      {/* Instant <50ms Left-Popping Glassmorphic Hardware Popover Tooltip */}
      <span
        role="tooltip"
        data-testid={`dock-tooltip-${id}`}
        className="pointer-events-none absolute right-full top-1/2 mr-3 -translate-y-1/2 z-50 whitespace-nowrap rounded-lg border border-slate-700/90 bg-slate-900/95 px-2.5 py-1.5 text-left opacity-0 scale-95 shadow-xl backdrop-blur-md transition-all duration-75 group-hover:opacity-100 group-hover:scale-100 group-focus-visible:opacity-100 group-focus-visible:scale-100"
      >
        <span className="flex items-center gap-1.5 text-xs font-semibold text-slate-100">
          <span>{tooltipTitle}</span>
          {shortcut && (
            <kbd className="rounded border border-slate-700 bg-slate-800 px-1.5 py-0.2 font-mono text-[10px] font-medium text-sky-300">
              {shortcut}
            </kbd>
          )}
        </span>
        <span className="mt-0.5 block text-[11px] font-normal text-slate-300">
          {tooltipSubtitle}
        </span>
        {/* Right-pointing caret diamond */}
        <span
          aria-hidden="true"
          className="absolute -right-1 top-1/2 h-2 w-2 -translate-y-1/2 rotate-45 border-r border-t border-slate-700/90 bg-slate-900/95"
        />
      </span>
    </button>
  );
};

export const DeviceDock: React.FC<DeviceDockProps> = ({
  disabled = false,
  onSendKey,
  onSendDeviceCommand,
  onScreenshot,
}) => {
  const [screenOffMirrored, setScreenOffMirrored] = useState(false);
  const [capturing, setCapturing] = useState(false);
  const [capturedOk, setCapturedOk] = useState(false);

  const handleToggleScreenPower = () => {
    const nextOff = !screenOffMirrored;
    setScreenOffMirrored(nextOff);
    onSendDeviceCommand(
      nextOff
        ? DeviceCommandType.ScreenPowerOff
        : DeviceCommandType.ScreenPowerOn
    );
  };

  const handleWakeScreen = () => {
    if (screenOffMirrored) {
      setScreenOffMirrored(false);
      onSendDeviceCommand(DeviceCommandType.ScreenPowerOn);
    }
    onSendKey(AndroidKeyCode.Wakeup);
  };

  const handleScreenshotClick = async () => {
    if (capturing || disabled) {
      return;
    }
    setCapturing(true);
    try {
      const ok = await onScreenshot();
      if (ok) {
        setCapturedOk(true);
        setTimeout(() => setCapturedOk(false), 1400);
      }
    } finally {
      setCapturing(false);
    }
  };

  return (
    <aside
      aria-label="真机硬件按键坞"
      data-testid="studio-hardware-dock"
      className="relative z-30 flex flex-col items-center justify-between gap-2 rounded-2xl border border-subtle bg-surface/95 p-2 shadow-lg backdrop-blur-sm select-none"
    >
      {/* Top Hardware & Utility Controls */}
      <div className="flex flex-col items-center gap-1">
        <DockButtonWithTooltip
          id="power"
          disabled={disabled}
          ariaLabel="电源键"
          tooltipTitle="电源锁屏键"
          tooltipSubtitle="短按锁屏或亮屏 (KEYCODE_POWER)"
          onClick={() => onSendKey(AndroidKeyCode.Power)}
          extraClassName="hover:text-rose-600 dark:hover:text-rose-400"
        >
          <Power className="h-4 w-4" />
        </DockButtonWithTooltip>

        <DockButtonWithTooltip
          id="wake"
          disabled={disabled}
          ariaLabel="唤醒屏幕"
          tooltipTitle="唤醒点亮屏幕"
          tooltipSubtitle="点亮真机屏幕并恢复物理显示"
          onClick={handleWakeScreen}
        >
          <Sun className="h-4 w-4" />
        </DockButtonWithTooltip>

        <DockButtonWithTooltip
          id="screen-mirror"
          disabled={disabled}
          ariaLabel="熄屏镜像"
          tooltipTitle={screenOffMirrored ? "恢复物理屏幕" : "熄屏镜像"}
          tooltipSubtitle={
            screenOffMirrored
              ? "重新点亮真机物理屏幕背光"
              : "关闭真机物理背光，省电防窥继续远控"
          }
          onClick={handleToggleScreenPower}
          extraClassName={
            screenOffMirrored
              ? "border-amber-500/40 bg-amber-500/15 text-amber-600 dark:text-amber-300"
              : ""
          }
        >
          {screenOffMirrored ? (
            <EyeOff className="h-4 w-4" />
          ) : (
            <Eye className="h-4 w-4" />
          )}
        </DockButtonWithTooltip>

        <div className="my-0.5 h-px w-6 bg-[var(--border-subtle)]" />

        <DockButtonWithTooltip
          id="volume-up"
          disabled={disabled}
          ariaLabel="音量加"
          tooltipTitle="音量 +"
          tooltipSubtitle="调高真机系统媒体与通话音量"
          onClick={() => onSendKey(AndroidKeyCode.VolumeUp)}
        >
          <Volume2 className="h-4 w-4" />
        </DockButtonWithTooltip>

        <DockButtonWithTooltip
          id="volume-down"
          disabled={disabled}
          ariaLabel="音量减"
          tooltipTitle="音量 -"
          tooltipSubtitle="调低真机系统媒体与通话音量"
          onClick={() => onSendKey(AndroidKeyCode.VolumeDown)}
        >
          <Volume1 className="h-4 w-4" />
        </DockButtonWithTooltip>

        <div className="my-0.5 h-px w-6 bg-[var(--border-subtle)]" />

        <DockButtonWithTooltip
          id="rotate"
          disabled={disabled}
          ariaLabel="旋转屏幕"
          tooltipTitle="旋转屏幕方向"
          shortcut="⌘/Ctrl+R"
          tooltipSubtitle="一键切换真机横屏与竖屏视窗"
          onClick={() => onSendDeviceCommand(DeviceCommandType.Rotate)}
        >
          <RotateCw className="h-4 w-4" />
        </DockButtonWithTooltip>

        <DockButtonWithTooltip
          id="notifications"
          disabled={disabled}
          ariaLabel="展开通知栏"
          tooltipTitle="展开系统通知栏"
          tooltipSubtitle="下拉查看推送消息、验证码与快捷开关"
          onClick={() =>
            onSendDeviceCommand(DeviceCommandType.ExpandNotifications)
          }
        >
          <Bell className="h-4 w-4" />
        </DockButtonWithTooltip>

        <DockButtonWithTooltip
          id="screenshot"
          disabled={disabled || capturing}
          ariaLabel="高清截图"
          tooltipTitle={capturedOk ? "截图已下载" : "高清无损截图"}
          shortcut="PNG"
          tooltipSubtitle={
            capturedOk
              ? "已保存原始分辨率 PNG 至本机"
              : "抓取 100% 原始分辨率无损画面并下载"
          }
          onClick={() => void handleScreenshotClick()}
          extraClassName={
            capturedOk
              ? "border-emerald-500/40 bg-emerald-500/15 text-emerald-600 dark:text-emerald-400"
              : "text-blue-600 dark:text-blue-400"
          }
        >
          {capturedOk ? (
            <Check className="h-4 w-4" />
          ) : (
            <Camera className="h-4 w-4" />
          )}
        </DockButtonWithTooltip>
      </div>

      {/* Bottom Android Navigation Triad */}
      <div className="flex flex-col items-center gap-1 border-t border-subtle pt-2">
        <DockButtonWithTooltip
          id="back"
          disabled={disabled}
          ariaLabel="返回键"
          tooltipTitle="返回上一级"
          shortcut="Esc"
          tooltipSubtitle="触发系统导航返回键 (Back)"
          onClick={() => onSendKey(AndroidKeyCode.Back)}
        >
          <CornerUpLeft className="h-4 w-4" />
        </DockButtonWithTooltip>

        <DockButtonWithTooltip
          id="home"
          disabled={disabled}
          ariaLabel="主页键"
          tooltipTitle="返回桌面主页"
          tooltipSubtitle="回到系统主屏幕桌面 (Home)"
          onClick={() => onSendKey(AndroidKeyCode.Home)}
        >
          <Circle className="h-4 w-4" />
        </DockButtonWithTooltip>

        <DockButtonWithTooltip
          id="recent-apps"
          disabled={disabled}
          ariaLabel="多任务键"
          tooltipTitle="最近运行任务"
          tooltipSubtitle="呼出后台多任务卡片切换或清理应用"
          onClick={() => onSendKey(AndroidKeyCode.AppSwitch)}
        >
          <Square className="h-3.5 w-3.5" />
        </DockButtonWithTooltip>
      </div>
    </aside>
  );
};
