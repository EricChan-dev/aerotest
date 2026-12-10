import { contextBridge, ipcRenderer } from "electron";
import type {
  DesktopConfig,
  SidecarLogEntry,
  SidecarStatus,
} from "./sidecar/processManager";

export interface AerotestDesktopBridge {
  readonly isDesktop: true;
  readonly platform: NodeJS.Platform;
  getStatus: () => Promise<SidecarStatus>;
  getConfig: () => Promise<DesktopConfig>;
  updateConfigAndRestart: (
    partial: Partial<DesktopConfig>
  ) => Promise<SidecarStatus>;
  restartSidecar: () => Promise<SidecarStatus>;
  getLogs: () => Promise<SidecarLogEntry[]>;
  clearLogs: () => Promise<void>;
  onStatusChange: (cb: (status: SidecarStatus) => void) => () => void;
  onLogLine: (cb: (entry: SidecarLogEntry) => void) => () => void;
  onOpenHostModal: (cb: () => void) => () => void;
}

const desktopBridge: AerotestDesktopBridge = {
  isDesktop: true,
  platform: process.platform,
  getStatus: () => ipcRenderer.invoke("desktop:get-status"),
  getConfig: () => ipcRenderer.invoke("desktop:get-config"),
  updateConfigAndRestart: (partial) =>
    ipcRenderer.invoke("desktop:update-config-and-restart", partial),
  restartSidecar: () => ipcRenderer.invoke("desktop:restart-sidecar"),
  getLogs: () => ipcRenderer.invoke("desktop:get-logs"),
  clearLogs: () => ipcRenderer.invoke("desktop:clear-logs"),
  onStatusChange: (cb) => {
    const listener = (
      _event: Electron.IpcRendererEvent,
      status: SidecarStatus
    ) => {
      cb(status);
    };
    ipcRenderer.on("desktop:status-changed", listener);
    return () => {
      ipcRenderer.removeListener("desktop:status-changed", listener);
    };
  },
  onLogLine: (cb) => {
    const listener = (
      _event: Electron.IpcRendererEvent,
      entry: SidecarLogEntry
    ) => {
      cb(entry);
    };
    ipcRenderer.on("desktop:log-line", listener);
    return () => {
      ipcRenderer.removeListener("desktop:log-line", listener);
    };
  },
  onOpenHostModal: (cb) => {
    const listener = () => {
      cb();
    };
    ipcRenderer.on("desktop:open-host-modal", listener);
    return () => {
      ipcRenderer.removeListener("desktop:open-host-modal", listener);
    };
  },
};

contextBridge.exposeInMainWorld("aerotestDesktop", desktopBridge);
