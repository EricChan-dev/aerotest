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

  const btnBase =
    "group relative flex h-10 w-10 items-center justify-center rounded-xl border border-transparent text-[var(--text-secondary)] transition-all hover:border-subtle hover:bg-canvas hover:text-[var(--text-primary)] active:scale-95 disabled:cursor-not-allowed disabled:opacity-45";

  return (
    <aside
      aria-label="真机硬件按键坞"
      className="flex flex-col items-center justify-between gap-2 rounded-2xl border border-subtle bg-surface/95 p-2 shadow-lg backdrop-blur-sm select-none"
    >
      {/* Top Hardware & Utility Controls */}
      <div className="flex flex-col items-center gap-1">
        <button
          type="button"
          disabled={disabled}
          onClick={() => onSendKey(AndroidKeyCode.Power)}
          title="电源键 (KEYCODE_POWER)"
          aria-label="电源键"
          className={`${btnBase} hover:text-rose-600 dark:hover:text-rose-400`}
        >
          <Power className="h-4 w-4" />
        </button>

        <button
          type="button"
          disabled={disabled}
          onClick={handleWakeScreen}
          title="唤醒点亮屏幕 (KEYCODE_WAKEUP)"
          aria-label="唤醒屏幕"
          className={btnBase}
        >
          <Sun className="h-4 w-4" />
        </button>

        <button
          type="button"
          disabled={disabled}
          onClick={handleToggleScreenPower}
          title={
            screenOffMirrored
              ? "恢复真机物理屏幕显示"
              : "熄屏镜像 (关闭物理屏幕背光但继续远控)"
          }
          aria-label="熄屏镜像"
          className={`${btnBase} ${
            screenOffMirrored
              ? "border-amber-500/40 bg-amber-500/15 text-amber-600 dark:text-amber-300"
              : ""
          }`}
        >
          {screenOffMirrored ? (
            <EyeOff className="h-4 w-4" />
          ) : (
            <Eye className="h-4 w-4" />
          )}
        </button>

        <div className="my-0.5 h-px w-6 bg-[var(--border-subtle)]" />

        <button
          type="button"
          disabled={disabled}
          onClick={() => onSendKey(AndroidKeyCode.VolumeUp)}
          title="音量 + (KEYCODE_VOLUME_UP)"
          aria-label="音量加"
          className={btnBase}
        >
          <Volume2 className="h-4 w-4" />
        </button>

        <button
          type="button"
          disabled={disabled}
          onClick={() => onSendKey(AndroidKeyCode.VolumeDown)}
          title="音量 - (KEYCODE_VOLUME_DOWN)"
          aria-label="音量减"
          className={btnBase}
        >
          <Volume1 className="h-4 w-4" />
        </button>

        <div className="my-0.5 h-px w-6 bg-[var(--border-subtle)]" />

        <button
          type="button"
          disabled={disabled}
          onClick={() => onSendDeviceCommand(DeviceCommandType.Rotate)}
          title="旋转屏幕方向"
          aria-label="旋转屏幕"
          className={btnBase}
        >
          <RotateCw className="h-4 w-4" />
        </button>

        <button
          type="button"
          disabled={disabled}
          onClick={() =>
            onSendDeviceCommand(DeviceCommandType.ExpandNotifications)
          }
          title="展开系统通知栏"
          aria-label="展开通知栏"
          className={btnBase}
        >
          <Bell className="h-4 w-4" />
        </button>

        <button
          type="button"
          disabled={disabled || capturing}
          onClick={() => void handleScreenshotClick()}
          title="高清无损截图 (PNG)"
          aria-label="高清截图"
          className={`${btnBase} ${
            capturedOk
              ? "border-emerald-500/40 bg-emerald-500/15 text-emerald-600 dark:text-emerald-400"
              : "text-blue-600 dark:text-blue-400"
          }`}
        >
          {capturedOk ? (
            <Check className="h-4 w-4" />
          ) : (
            <Camera className="h-4 w-4" />
          )}
        </button>
      </div>

      {/* Bottom Android Navigation Triad */}
      <div className="flex flex-col items-center gap-1 border-t border-subtle pt-2">
        <button
          type="button"
          disabled={disabled}
          onClick={() => onSendKey(AndroidKeyCode.Back)}
          title="返回 (Back)"
          aria-label="返回键"
          className={btnBase}
        >
          <CornerUpLeft className="h-4 w-4" />
        </button>

        <button
          type="button"
          disabled={disabled}
          onClick={() => onSendKey(AndroidKeyCode.Home)}
          title="桌面主页 (Home)"
          aria-label="主页键"
          className={btnBase}
        >
          <Circle className="h-4 w-4" />
        </button>

        <button
          type="button"
          disabled={disabled}
          onClick={() => onSendKey(AndroidKeyCode.AppSwitch)}
          title="最近任务 (AppSwitch)"
          aria-label="多任务键"
          className={btnBase}
        >
          <Square className="h-3.5 w-3.5" />
        </button>
      </div>
    </aside>
  );
};
