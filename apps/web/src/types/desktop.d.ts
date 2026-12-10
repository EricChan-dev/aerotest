export type DesktopMode = "local" | "lan_share" | "cluster_agent";

export type SidecarState =
  | "stopped"
  | "starting"
  | "running"
  | "stopping"
  | "error";

export interface DesktopConfig {
  mode: DesktopMode;
  localPort: number;
  remoteServerUrl: string;
  agentToken: string;
  nodeName: string;
}

export interface SidecarLogEntry {
  seq: number;
  ts: number;
  stream: "stdout" | "stderr" | "system";
  text: string;
}

export interface SidecarStatus {
  state: SidecarState;
  mode: DesktopMode;
  pid: number | null;
  activePort: number | null;
  targetWebUrl: string;
  lanUrls: string[];
  binaryPath: string | null;
  startedAt: number | null;
  lastError: string | null;
  logFilePath: string;
}

export interface AerotestDesktopBridge {
  readonly isDesktop: true;
  readonly platform: string;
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
  onOpenHostModal?: (cb: () => void) => () => void;
}

declare global {
  interface Window {
    aerotestDesktop?: AerotestDesktopBridge;
  }
}
