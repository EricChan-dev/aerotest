import { type ChildProcess, spawn } from "node:child_process";
import { EventEmitter } from "node:events";
import * as fs from "node:fs";
import * as http from "node:http";
import * as net from "node:net";
import * as os from "node:os";
import * as path from "node:path";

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

export interface CustomSpawnSpec {
  command: string;
  args: string[];
  env?: NodeJS.ProcessEnv;
  skipHealthCheck?: boolean;
}

export interface SidecarManagerOptions {
  binDir: string;
  userDataDir: string;
  forceKillTimeoutMs?: number;
  healthTimeoutMs?: number;
  healthPollIntervalMs?: number;
  clusterSettleMs?: number;
  maxLogLines?: number;
  maxLogFileBytes?: number;
  autoRestartOnCrash?: boolean;
  crashBackoffBaseMs?: number;
  maxCrashRestarts?: number;
  crashWindowMs?: number;
  customCommandResolver?: (
    config: DesktopConfig,
    resolvedPort: number | null
  ) => CustomSpawnSpec;
}

export interface ToolchainFsAdapter {
  readdirSync: (dirPath: string) => string[];
  isDirectory: (dirPath: string) => boolean;
}

export const DEFAULT_LOCAL_PORT = 18080;
export const DEFAULT_FORCE_KILL_TIMEOUT_MS = 4000;
export const DEFAULT_HEALTH_TIMEOUT_MS = 8000;
export const DEFAULT_HEALTH_POLL_INTERVAL_MS = 40;
export const DEFAULT_CLUSTER_SETTLE_MS = 180;
export const DEFAULT_MAX_LOG_LINES = 600;
export const DEFAULT_MAX_LOG_FILE_BYTES = 5 * 1024 * 1024; // 5 MiB
export const DEFAULT_CRASH_BACKOFF_BASE_MS = 300;
export const DEFAULT_MAX_CRASH_RESTARTS = 3;
export const DEFAULT_CRASH_WINDOW_MS = 60_000;

function defaultNodeName(): string {
  const host = os.hostname().trim();
  return host || "AeroTest-Desktop-Node";
}

export function createDefaultDesktopConfig(): DesktopConfig {
  return {
    mode: "local",
    localPort: DEFAULT_LOCAL_PORT,
    remoteServerUrl: "http://127.0.0.1:8080",
    agentToken: "",
    nodeName: defaultNodeName(),
  };
}

function isValidMode(v: unknown): v is DesktopMode {
  return v === "local" || v === "lan_share" || v === "cluster_agent";
}

function normalizePort(v: unknown, fallback = DEFAULT_LOCAL_PORT): number {
  const num = typeof v === "number" ? v : Number(v);
  if (Number.isInteger(num) && num >= 0 && num <= 65535) {
    return num;
  }
  return fallback;
}

export function normalizeDesktopConfig(
  partial: Partial<DesktopConfig> | null | undefined,
  base: DesktopConfig = createDefaultDesktopConfig()
): DesktopConfig {
  if (!partial) {
    return { ...base };
  }
  const mode = isValidMode(partial.mode) ? partial.mode : base.mode;
  const localPort =
    partial.localPort !== undefined
      ? normalizePort(partial.localPort, base.localPort)
      : base.localPort;
  const remoteServerUrl =
    typeof partial.remoteServerUrl === "string"
      ? partial.remoteServerUrl.trim()
      : base.remoteServerUrl;
  const agentToken =
    typeof partial.agentToken === "string"
      ? partial.agentToken.trim()
      : base.agentToken;
  const rawName =
    typeof partial.nodeName === "string"
      ? partial.nodeName.trim()
      : base.nodeName;

  return {
    mode,
    localPort,
    remoteServerUrl,
    agentToken,
    nodeName: rawName || defaultNodeName(),
  };
}

export function resolveClusterTargetWebUrl(remoteServerUrl: string): string {
  const trimmed = remoteServerUrl.trim();
  if (!trimmed) {
    return "";
  }
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol === "ws:") {
      parsed.protocol = "http:";
    } else if (parsed.protocol === "wss:") {
      parsed.protocol = "https:";
    }
    const ctrlSuffix = "/api/v1/agent/control";
    const cleanPathname = parsed.pathname.replace(/\/+$/, "");
    if (cleanPathname.endsWith(ctrlSuffix)) {
      parsed.pathname = cleanPathname.slice(0, -ctrlSuffix.length) || "/";
      return parsed.toString().replace(/\/$/, "");
    }
    return parsed.toString().replace(/\/$/, "");
  } catch {
    return trimmed;
  }
}

export function isTrustedRendererUrl(
  candidateUrl: string | null | undefined,
  targetWebUrl: string
): boolean {
  const raw = typeof candidateUrl === "string" ? candidateUrl.trim() : "";
  if (!raw) {
    return false;
  }
  if (raw.startsWith("data:")) {
    return true;
  }
  const target = targetWebUrl.trim();
  if (!target) {
    return false;
  }
  try {
    const parsedCandidate = new URL(raw);
    const parsedTarget = new URL(target);
    if (
      parsedCandidate.protocol !== "http:" &&
      parsedCandidate.protocol !== "https:"
    ) {
      return false;
    }
    return parsedCandidate.origin === parsedTarget.origin;
  } catch {
    return false;
  }
}

export function detectLanIPv4Addresses(): string[] {
  const nets = os.networkInterfaces();
  const seen = new Set<string>();
  const candidates: string[] = [];

  for (const entries of Object.values(nets)) {
    if (!entries) continue;
    for (const info of entries) {
      const isIPv4 =
        info.family === "IPv4" || (info.family as unknown as number) === 4;
      if (!isIPv4 || info.internal) {
        continue;
      }
      const addr = info.address.trim();
      if (!addr || addr.startsWith("169.254.") || addr.startsWith("127.")) {
        continue;
      }
      if (!seen.has(addr)) {
        seen.add(addr);
        candidates.push(addr);
      }
    }
  }

  const rankIp = (ip: string): number => {
    if (ip.startsWith("192.168.")) return 0;
    if (ip.startsWith("10.")) return 1;
    if (/^172\.(1[6-9]|2\d|3[0-1])\./.test(ip)) return 2;
    return 3;
  };

  candidates.sort((a, b) => {
    const ra = rankIp(a);
    const rb = rankIp(b);
    return ra !== rb ? ra - rb : a.localeCompare(b);
  });

  return candidates;
}

function tryBindPortOnce(port: number, host: string): Promise<number | null> {
  return new Promise((resolve) => {
    const srv = net.createServer();
    srv.unref();
    srv.once("error", () => {
      resolve(null);
    });
    srv.listen({ port, host, exclusive: true }, () => {
      const addr = srv.address();
      const boundPort =
        typeof addr === "object" && addr ? addr.port : null;
      srv.close(() => {
        resolve(boundPort);
      });
    });
  });
}

function isTcpPortAcceptingOnLoopback(port: number): Promise<boolean> {
  return new Promise((resolve) => {
    const socket = net.connect({ host: "127.0.0.1", port });
    const timer = setTimeout(() => {
      socket.destroy();
      resolve(false);
    }, 150);
    socket.once("connect", () => {
      clearTimeout(timer);
      socket.destroy();
      resolve(true);
    });
    socket.once("error", () => {
      clearTimeout(timer);
      socket.destroy();
      resolve(false);
    });
  });
}

export async function resolveAvailablePort(
  preferredPort: number,
  bindHost: "127.0.0.1" | "0.0.0.0"
): Promise<{ port: number; fellBack: boolean }> {
  if (preferredPort > 0) {
    // When binding 0.0.0.0 on macOS/BSD, another process bound to 127.0.0.1:port may coexist
    // without EADDRINUSE and hijack loopback health checks; ensure loopback has no active listener first.
    const loopbackBusy =
      bindHost === "0.0.0.0"
        ? await isTcpPortAcceptingOnLoopback(preferredPort)
        : false;
    if (!loopbackBusy) {
      const bound = await tryBindPortOnce(preferredPort, bindHost);
      if (bound === preferredPort) {
        return { port: bound, fellBack: false };
      }
    }
  }

  const ephemeral = await tryBindPortOnce(0, bindHost);
  if (!ephemeral || ephemeral <= 0) {
    throw new Error(`Unable to allocate an available TCP port on ${bindHost}`);
  }
  return {
    port: ephemeral,
    fellBack: preferredPort > 0 && ephemeral !== preferredPort,
  };
}

function checkHealthOnce(urlStr: string, timeoutMs = 800): Promise<boolean> {
  return new Promise((resolve) => {
    const req = http.get(urlStr, { timeout: timeoutMs }, (res) => {
      res.resume();
      resolve(res.statusCode === 200);
    });
    req.once("timeout", () => {
      req.destroy();
      resolve(false);
    });
    req.once("error", () => {
      resolve(false);
    });
  });
}

function createDefaultToolchainFsAdapter(
  targetPlatform: NodeJS.Platform
): ToolchainFsAdapter {
  const toHostFsPath = (p: string): string => {
    if (
      process.platform !== "win32" &&
      targetPlatform === "win32" &&
      p.startsWith("/")
    ) {
      return p.replace(/\\/g, "/");
    }
    return p;
  };

  return {
    readdirSync: (dirPath: string): string[] => {
      try {
        return fs.readdirSync(toHostFsPath(dirPath)).sort();
      } catch {
        return [];
      }
    },
    isDirectory: (dirPath: string): boolean => {
      try {
        return fs.statSync(toHostFsPath(dirPath)).isDirectory();
      } catch {
        return false;
      }
    },
  };
}

/**
 * Deterministically collects Android `adb` and HarmonyOS `hdc` toolchain directories
 * across Windows (`win32`), macOS (`darwin`), and Linux (`linux`).
 */
export function collectToolchainSearchDirs(
  platform: NodeJS.Platform,
  homeDir: string,
  env: NodeJS.ProcessEnv = {},
  fsAdapter?: ToolchainFsAdapter
): string[] {
  const p = platform === "win32" ? path.win32 : path.posix;
  const fsOps = fsAdapter ?? createDefaultToolchainFsAdapter(platform);
  const home = (homeDir || "").trim();
  const seen = new Set<string>();
  const dirs: string[] = [];

  const pushUnique = (candidate: string) => {
    const trimmed = candidate.trim();
    if (!trimmed) {
      return;
    }
    const key = platform === "win32" ? trimmed.toLowerCase() : trimmed;
    if (!seen.has(key)) {
      seen.add(key);
      dirs.push(trimmed);
    }
  };

  const expandWildcardSubdirs = (baseDir: string, tailSegments: string[]) => {
    const cleanBase = baseDir.trim();
    if (!cleanBase || !fsOps.isDirectory(cleanBase)) {
      return;
    }
    const entries = fsOps.readdirSync(cleanBase);
    for (const child of entries) {
      if (!child || child.startsWith(".")) {
        continue;
      }
      const candidate = p.join(cleanBase, child, ...tailSegments);
      if (fsOps.isDirectory(candidate)) {
        pushUnique(candidate);
      }
    }
  };

  if (platform === "win32") {
    const localAppData = (
      env.LOCALAPPDATA ??
      env.LocalAppData ??
      (home ? p.join(home, "AppData", "Local") : "")
    ).trim();
    const programFiles = (
      env.ProgramFiles ??
      env.PROGRAMFILES ??
      "C:\\Program Files"
    ).trim();

    if (localAppData) {
      pushUnique(p.join(localAppData, "Android", "Sdk", "platform-tools"));
    }
    if (home) {
      pushUnique(
        p.join(home, "AppData", "Local", "Android", "Sdk", "platform-tools")
      );
    }

    if (localAppData) {
      expandWildcardSubdirs(p.join(localAppData, "Huawei", "Sdk"), [
        "toolchains",
      ]);
    }
    if (home) {
      expandWildcardSubdirs(
        p.join(home, "AppData", "Local", "Huawei", "Sdk"),
        ["toolchains"]
      );
    }
    if (programFiles) {
      const devEcoSdkRoot = p.join(
        programFiles,
        "Huawei",
        "DevEco Studio",
        "sdk"
      );
      expandWildcardSubdirs(devEcoSdkRoot, ["openharmony", "toolchains"]);
      expandWildcardSubdirs(devEcoSdkRoot, ["hms", "toolchains"]);
    }
  } else {
    pushUnique("/opt/homebrew/bin");
    pushUnique("/usr/local/bin");
    if (home) {
      pushUnique(p.join(home, "Library", "Android", "sdk", "platform-tools"));
      pushUnique(p.join(home, "Android", "Sdk", "platform-tools"));
    }

    const devEcoAppSdkRoot = (
      env.AEROTEST_DEVECO_SDK_ROOT ??
      "/Applications/DevEco-Studio.app/Contents/sdk"
    ).trim();
    expandWildcardSubdirs(devEcoAppSdkRoot, ["openharmony", "toolchains"]);
    expandWildcardSubdirs(devEcoAppSdkRoot, ["hms", "toolchains"]);

    if (home) {
      expandWildcardSubdirs(p.join(home, "Library", "Huawei", "Sdk"), [
        "toolchains",
      ]);
      expandWildcardSubdirs(p.join(home, "Huawei", "Sdk"), ["toolchains"]);
    }
  }

  return dirs;
}

export function buildAugmentedEnv(extra?: NodeJS.ProcessEnv): NodeJS.ProcessEnv {
  const env: NodeJS.ProcessEnv = {
    ...process.env,
    ...extra,
  };

  const isWin = process.platform === "win32";
  const delimiter = isWin ? ";" : path.delimiter;
  const fallbackPath = isWin ? "" : "/usr/bin:/bin:/usr/sbin:/sbin";
  const rawPath = env.PATH ?? env.Path ?? fallbackPath;
  const currentParts = rawPath.split(delimiter).filter(Boolean);
  const existingSet = new Set(
    currentParts.map((part) => (isWin ? part.toLowerCase() : part))
  );

  const extraDirs = collectToolchainSearchDirs(
    process.platform,
    os.homedir(),
    env
  );
  for (const dir of extraDirs) {
    const key = isWin ? dir.toLowerCase() : dir;
    if (!existingSet.has(key)) {
      existingSet.add(key);
      currentParts.push(dir);
    }
  }

  const joined = currentParts.join(delimiter);
  env.PATH = joined;
  if ("Path" in env) {
    env.Path = joined;
  }

  return env;
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

/**
 * Pure Node.js Sidecar lifecycle, health-probe, atomic config persistence, and ring-buffer log manager.
 * Zero dependency on `electron` APIs so it can be unit and integration tested directly under Vitest.
 *
 * Events emitted:
 * - `"status"`: `(status: SidecarStatus) => void`
 * - `"log"`: `(entry: SidecarLogEntry) => void`
 */
export class SidecarProcessManager extends EventEmitter {
  private readonly binDir: string;
  private readonly userDataDir: string;
  private readonly configPath: string;
  private readonly dataDir: string;
  private readonly logDir: string;
  private readonly logFilePath: string;
  private readonly forceKillTimeoutMs: number;
  private readonly healthTimeoutMs: number;
  private readonly healthPollIntervalMs: number;
  private readonly clusterSettleMs: number;
  private readonly maxLogLines: number;
  private readonly maxLogFileBytes: number;
  private readonly autoRestartOnCrash: boolean;
  private readonly crashBackoffBaseMs: number;
  private readonly maxCrashRestarts: number;
  private readonly crashWindowMs: number;
  private readonly customCommandResolver?: SidecarManagerOptions["customCommandResolver"];

  private config: DesktopConfig;
  private child: ChildProcess | null = null;
  private state: SidecarState = "stopped";
  private activePort: number | null = null;
  private targetWebUrl = "";
  private lanUrls: string[] = [];
  private binaryPath: string | null = null;
  private startedAt: number | null = null;
  private lastError: string | null = null;

  private logs: SidecarLogEntry[] = [];
  private nextLogSeq = 1;
  private currentLogFileBytes = 0;
  private opChain: Promise<unknown> = Promise.resolve();
  private autoRestartTimer: ReturnType<typeof setTimeout> | null = null;
  private crashTimestamps: number[] = [];

  constructor(options: SidecarManagerOptions) {
    super();
    this.binDir = options.binDir;
    this.userDataDir = options.userDataDir;
    this.configPath = path.join(this.userDataDir, "desktop-config.json");
    this.dataDir = path.join(this.userDataDir, "data");
    this.logDir = path.join(this.userDataDir, "logs");
    this.logFilePath = path.join(this.logDir, "sidecar.log");

    this.forceKillTimeoutMs =
      options.forceKillTimeoutMs ?? DEFAULT_FORCE_KILL_TIMEOUT_MS;
    this.healthTimeoutMs =
      options.healthTimeoutMs ?? DEFAULT_HEALTH_TIMEOUT_MS;
    this.healthPollIntervalMs =
      options.healthPollIntervalMs ?? DEFAULT_HEALTH_POLL_INTERVAL_MS;
    this.clusterSettleMs =
      options.clusterSettleMs ?? DEFAULT_CLUSTER_SETTLE_MS;
    this.maxLogLines = options.maxLogLines ?? DEFAULT_MAX_LOG_LINES;
    this.maxLogFileBytes =
      options.maxLogFileBytes ?? DEFAULT_MAX_LOG_FILE_BYTES;
    this.autoRestartOnCrash = options.autoRestartOnCrash ?? false;
    this.crashBackoffBaseMs =
      options.crashBackoffBaseMs ?? DEFAULT_CRASH_BACKOFF_BASE_MS;
    this.maxCrashRestarts =
      options.maxCrashRestarts ?? DEFAULT_MAX_CRASH_RESTARTS;
    this.crashWindowMs = options.crashWindowMs ?? DEFAULT_CRASH_WINDOW_MS;
    this.customCommandResolver = options.customCommandResolver;

    fs.mkdirSync(this.userDataDir, { recursive: true });
    fs.mkdirSync(this.logDir, { recursive: true });
    try {
      const st = fs.statSync(this.logFilePath);
      this.currentLogFileBytes = st.size;
    } catch {
      this.currentLogFileBytes = 0;
    }

    this.config = this.loadConfigFromDisk();
    this.refreshUrlsForIdleState();
  }

  public getConfig(): DesktopConfig {
    return { ...this.config };
  }

  public getStatus(): SidecarStatus {
    return {
      state: this.state,
      mode: this.config.mode,
      pid: this.child?.pid ?? null,
      activePort: this.activePort,
      targetWebUrl: this.targetWebUrl,
      lanUrls: [...this.lanUrls],
      binaryPath: this.binaryPath,
      startedAt: this.startedAt,
      lastError: this.lastError,
      logFilePath: this.logFilePath,
    };
  }

  public getLogs(): SidecarLogEntry[] {
    return [...this.logs];
  }

  public clearLogs(): void {
    this.logs = [];
  }

  public start(): Promise<SidecarStatus> {
    this.cancelPendingAutoRestart(false);
    return this.enqueueOp(() => this.startInternal());
  }

  public stop(): Promise<SidecarStatus> {
    this.cancelPendingAutoRestart(true);
    return this.enqueueOp(() => this.stopInternal());
  }

  public restart(): Promise<SidecarStatus> {
    this.cancelPendingAutoRestart(true);
    return this.enqueueOp(async () => {
      await this.stopInternal();
      return this.startInternal();
    });
  }

  public updateConfigAndRestart(
    partial: Partial<DesktopConfig>
  ): Promise<SidecarStatus> {
    this.cancelPendingAutoRestart(true);
    return this.enqueueOp(async () => {
      const next = normalizeDesktopConfig(partial, this.config);
      this.validateConfigBeforeSave(next);
      this.saveConfigAtomically(next);
      this.config = next;
      await this.stopInternal();
      return this.startInternal();
    });
  }

  private cancelPendingAutoRestart(resetHistory: boolean): void {
    if (this.autoRestartTimer !== null) {
      clearTimeout(this.autoRestartTimer);
      this.autoRestartTimer = null;
    }
    if (resetHistory) {
      this.crashTimestamps = [];
    }
  }

  private scheduleCrashAutoRestart(): void {
    this.cancelPendingAutoRestart(false);
    const now = Date.now();
    this.crashTimestamps = this.crashTimestamps.filter(
      (ts) => now - ts <= this.crashWindowMs
    );
    if (this.crashTimestamps.length >= this.maxCrashRestarts) {
      this.appendLog(
        "system",
        `Watchdog auto-restart limit reached (${this.maxCrashRestarts} attempts within ${Math.round(
          this.crashWindowMs / 1000
        )}s); remaining in error state`
      );
      return;
    }

    this.crashTimestamps.push(now);
    const attempt = this.crashTimestamps.length;
    const delayMs = this.crashBackoffBaseMs * Math.pow(2, attempt - 1);
    this.appendLog(
      "system",
      `Watchdog scheduling sidecar auto-restart attempt ${attempt}/${this.maxCrashRestarts} in ${delayMs}ms`
    );

    this.autoRestartTimer = setTimeout(() => {
      this.autoRestartTimer = null;
      void this.enqueueOp(async () => {
        if (this.state === "stopped" || this.state === "stopping") {
          return;
        }
        try {
          await this.startInternal();
        } catch {
          if (this.autoRestartOnCrash && this.state === "error") {
            this.scheduleCrashAutoRestart();
          }
        }
      });
    }, delayMs);
  }

  public saveConfig(partial: Partial<DesktopConfig>): DesktopConfig {
    const next = normalizeDesktopConfig(partial, this.config);
    this.validateConfigBeforeSave(next);
    this.saveConfigAtomically(next);
    this.config = next;
    if (this.state === "stopped") {
      this.refreshUrlsForIdleState();
      this.emitStatus();
    }
    return this.getConfig();
  }

  private enqueueOp<T>(fn: () => Promise<T>): Promise<T> {
    const next = this.opChain.then(fn, fn);
    this.opChain = next.then(
      () => undefined,
      () => undefined
    );
    return next;
  }

  private validateConfigBeforeSave(cfg: DesktopConfig): void {
    if (cfg.mode === "cluster_agent") {
      if (!cfg.remoteServerUrl) {
        throw new Error("接入集中 Server 模式下必须填写 Server URL");
      }
      let parsed: URL;
      try {
        parsed = new URL(cfg.remoteServerUrl);
      } catch {
        throw new Error(`无效的 Server URL: ${cfg.remoteServerUrl}`);
      }
      if (!["http:", "https:", "ws:", "wss:"].includes(parsed.protocol)) {
        throw new Error(
          `不支持的 Server URL 协议 ${parsed.protocol}（请使用 http/https/ws/wss）`
        );
      }
    }
  }

  private loadConfigFromDisk(): DesktopConfig {
    const defaults = createDefaultDesktopConfig();
    if (!fs.existsSync(this.configPath)) {
      this.saveConfigAtomically(defaults);
      return defaults;
    }
    try {
      const raw = fs.readFileSync(this.configPath, "utf8");
      const parsed = JSON.parse(raw) as Partial<DesktopConfig>;
      return normalizeDesktopConfig(parsed, defaults);
    } catch (err) {
      this.appendLog(
        "system",
        `Failed to parse desktop-config.json, restoring defaults: ${String(err)}`
      );
      return defaults;
    }
  }

  private saveConfigAtomically(cfg: DesktopConfig): void {
    fs.mkdirSync(this.userDataDir, { recursive: true });
    const tmpPath = `${this.configPath}.tmp.${process.pid}.${Date.now()}`;
    fs.writeFileSync(tmpPath, `${JSON.stringify(cfg, null, 2)}\n`, "utf8");
    fs.renameSync(tmpPath, this.configPath);
  }

  private refreshUrlsForIdleState(): void {
    if (this.config.mode === "cluster_agent") {
      this.activePort = null;
      this.targetWebUrl = resolveClusterTargetWebUrl(
        this.config.remoteServerUrl
      );
      this.lanUrls = [];
    } else {
      const port = this.config.localPort || DEFAULT_LOCAL_PORT;
      this.activePort = null;
      this.targetWebUrl = `http://127.0.0.1:${port}`;
      this.lanUrls =
        this.config.mode === "lan_share"
          ? detectLanIPv4Addresses().map((ip) => `http://${ip}:${port}`)
          : [];
    }
  }

  private resolveBinaryPath(baseName: "aerotest-server" | "aerotest-agent"): string {
    const exeName =
      process.platform === "win32" ? `${baseName}.exe` : baseName;
    return path.join(this.binDir, exeName);
  }

  private async startInternal(): Promise<SidecarStatus> {
    if (this.child && this.state === "running") {
      return this.getStatus();
    }
    if (this.child) {
      await this.stopInternal();
    }

    const cfg = this.config;
    this.lastError = null;
    this.startedAt = null;
    this.state = "starting";

    let resolvedPort: number | null = null;
    if (cfg.mode === "local" || cfg.mode === "lan_share") {
      const bindHost = cfg.mode === "lan_share" ? "0.0.0.0" : "127.0.0.1";
      const portResult = await resolveAvailablePort(cfg.localPort, bindHost);
      resolvedPort = portResult.port;
      if (portResult.fellBack) {
        this.appendLog(
          "system",
          `Configured port ${cfg.localPort} is busy; auto-selected free port ${resolvedPort}`
        );
      }
      this.activePort = resolvedPort;
      this.targetWebUrl = `http://127.0.0.1:${resolvedPort}`;
      this.lanUrls =
        cfg.mode === "lan_share"
          ? detectLanIPv4Addresses().map((ip) => `http://${ip}:${resolvedPort}`)
          : [];
    } else {
      this.validateConfigBeforeSave(cfg);
      this.activePort = null;
      this.targetWebUrl = resolveClusterTargetWebUrl(cfg.remoteServerUrl);
      this.lanUrls = [];
    }

    let command: string;
    let args: string[];
    let extraEnv: NodeJS.ProcessEnv | undefined;
    let skipHealthCheck = false;

    if (this.customCommandResolver) {
      const spec = this.customCommandResolver(cfg, resolvedPort);
      command = spec.command;
      args = spec.args;
      extraEnv = spec.env;
      skipHealthCheck = Boolean(spec.skipHealthCheck);
    } else if (cfg.mode === "local") {
      fs.mkdirSync(this.dataDir, { recursive: true });
      command = this.resolveBinaryPath("aerotest-server");
      args = [
        "--listen",
        `127.0.0.1:${resolvedPort}`,
        "--mode=local",
        "--embed-agent=true",
        "--data-dir",
        this.dataDir,
      ];
    } else if (cfg.mode === "lan_share") {
      fs.mkdirSync(this.dataDir, { recursive: true });
      command = this.resolveBinaryPath("aerotest-server");
      args = [
        "--listen",
        `0.0.0.0:${resolvedPort}`,
        "--mode=server",
        "--embed-agent=true",
        "--data-dir",
        this.dataDir,
      ];
    } else {
      command = this.resolveBinaryPath("aerotest-agent");
      args = [
        "--server",
        cfg.remoteServerUrl,
        "--name",
        cfg.nodeName,
      ];
      extraEnv = {
        AEROTEST_AGENT_TOKEN: cfg.agentToken,
      };
      skipHealthCheck = true;
    }

    this.binaryPath = command;
    this.emitStatus();

    if (!this.customCommandResolver && !fs.existsSync(command)) {
      const msg = `Sidecar binary not found at ${command}`;
      this.state = "error";
      this.lastError = msg;
      this.appendLog("system", msg);
      this.emitStatus();
      throw new Error(msg);
    }

    this.appendLog(
      "system",
      `Spawning sidecar [${cfg.mode}]: ${command} ${args.join(" ")}`
    );

    const proc = spawn(command, args, {
      env: buildAugmentedEnv(extraEnv),
      stdio: ["ignore", "pipe", "pipe"],
      windowsHide: true,
    });
    this.child = proc;

    this.attachStreamLogger(proc, "stdout");
    this.attachStreamLogger(proc, "stderr");

    let startupFailure: Error | null = null;
    const onSpawnError = (err: Error) => {
      startupFailure = err;
      this.appendLog("system", `Sidecar process error: ${err.message}`);
      if (this.child === proc) {
        this.child = null;
        this.state = "error";
        this.lastError = err.message;
        this.emitStatus();
      }
    };
    proc.on("error", onSpawnError);

    proc.on("exit", (code, signal) => {
      if (this.child === proc) {
        const wasRunning = this.state === "running";
        this.child = null;
        const detail = `Sidecar exited unexpectedly (code=${code ?? "null"}, signal=${signal ?? "null"})`;
        this.state = "error";
        this.lastError = detail;
        this.appendLog("system", detail);
        this.emitStatus();
        if (wasRunning && this.autoRestartOnCrash) {
          this.scheduleCrashAutoRestart();
        }
      }
    });

    try {
      if (!skipHealthCheck && (cfg.mode === "local" || cfg.mode === "lan_share")) {
        const healthUrl = `http://127.0.0.1:${resolvedPort}/api/v1/health`;
        await this.waitForServerHealthy(proc, healthUrl, () => startupFailure);
      } else {
        await this.waitForAgentSettled(proc, () => startupFailure);
      }
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err);
      await this.stopInternal();
      this.state = "error";
      this.lastError = message;
      this.appendLog("system", `Sidecar startup failed: ${message}`);
      this.emitStatus();
      throw err;
    }

    this.state = "running";
    this.startedAt = Date.now();
    this.lastError = null;
    this.appendLog(
      "system",
      `Sidecar ready in [${cfg.mode}] mode (PID=${proc.pid ?? "unknown"}, target=${this.targetWebUrl})`
    );
    this.emitStatus();
    return this.getStatus();
  }

  private async waitForServerHealthy(
    proc: ChildProcess,
    healthUrl: string,
    getSpawnError: () => Error | null
  ): Promise<void> {
    const deadline = Date.now() + this.healthTimeoutMs;
    while (Date.now() < deadline) {
      const spawnErr = getSpawnError();
      if (spawnErr) {
        throw spawnErr;
      }
      if (proc.exitCode !== null || proc.signalCode !== null) {
        throw new Error(
          `aerotest-server exited prematurely before health check passed (code=${proc.exitCode}, signal=${proc.signalCode})`
        );
      }
      const ok = await checkHealthOnce(healthUrl);
      if (ok) {
        return;
      }
      await sleep(this.healthPollIntervalMs);
    }
    throw new Error(
      `Timed out after ${this.healthTimeoutMs}ms waiting for ${healthUrl}`
    );
  }

  private async waitForAgentSettled(
    proc: ChildProcess,
    getSpawnError: () => Error | null
  ): Promise<void> {
    const deadline = Date.now() + this.clusterSettleMs;
    while (Date.now() < deadline) {
      const spawnErr = getSpawnError();
      if (spawnErr) {
        throw spawnErr;
      }
      if (proc.exitCode !== null || proc.signalCode !== null) {
        throw new Error(
          `aerotest-agent exited during startup (code=${proc.exitCode}, signal=${proc.signalCode})`
        );
      }
      await sleep(25);
    }
  }

  /**
   * Bulletproof process termination:
   * - Captures `const proc = this.child; this.child = null;` BEFORE scheduling the force-kill timer.
   * - Sends SIGTERM (or taskkill on win32), escalating to `proc.kill("SIGKILL")` after `forceKillTimeoutMs` (4000ms).
   * - NEVER runs `adb kill-server`.
   */
  private async stopInternal(): Promise<SidecarStatus> {
    this.cancelPendingAutoRestart(false);
    const proc = this.child;
    this.child = null;

    if (!proc || proc.exitCode !== null || proc.signalCode !== null) {
      this.state = "stopped";
      this.startedAt = null;
      this.emitStatus();
      return this.getStatus();
    }

    this.state = "stopping";
    this.emitStatus();
    this.appendLog(
      "system",
      `Stopping sidecar PID ${proc.pid ?? "unknown"}...`
    );

    await new Promise<void>((resolve) => {
      let settled = false;
      const finish = () => {
        if (settled) return;
        settled = true;
        clearTimeout(forceKillTimer);
        resolve();
      };

      proc.once("exit", finish);
      proc.once("close", finish);

      const forceKillTimer = setTimeout(() => {
        if (!settled && proc.exitCode === null && proc.signalCode === null) {
          this.appendLog(
            "system",
            `Sidecar PID ${proc.pid ?? "unknown"} ignored SIGTERM for ${this.forceKillTimeoutMs}ms; sending SIGKILL`
          );
          try {
            proc.kill("SIGKILL");
          } catch {
            // Process exited concurrently
          }
        }
      }, this.forceKillTimeoutMs);

      try {
        if (process.platform === "win32" && proc.pid) {
          const killer = spawn(
            "taskkill",
            ["/PID", String(proc.pid), "/T", "/F"],
            { stdio: "ignore", windowsHide: true }
          );
          killer.once("error", () => {
            try {
              proc.kill();
            } catch {
              finish();
            }
          });
        } else {
          proc.kill("SIGTERM");
        }
      } catch {
        finish();
      }
    });

    this.state = "stopped";
    this.startedAt = null;
    this.appendLog("system", "Sidecar stopped cleanly");
    this.emitStatus();
    return this.getStatus();
  }

  private attachStreamLogger(
    proc: ChildProcess,
    streamName: "stdout" | "stderr"
  ): void {
    const readable = streamName === "stdout" ? proc.stdout : proc.stderr;
    if (!readable) return;

    readable.setEncoding("utf8");
    let carry = "";

    readable.on("data", (chunk: string) => {
      carry += chunk;
      const lines = carry.split(/\r?\n/);
      carry = lines.pop() ?? "";
      for (const line of lines) {
        if (line.length > 0) {
          this.appendLog(streamName, line);
        }
      }
    });

    readable.on("end", () => {
      const tail = carry.trim();
      carry = "";
      if (tail.length > 0) {
        this.appendLog(streamName, tail);
      }
    });
  }

  private appendLog(
    stream: "stdout" | "stderr" | "system",
    text: string
  ): void {
    const entry: SidecarLogEntry = {
      seq: this.nextLogSeq++,
      ts: Date.now(),
      stream,
      text,
    };
    this.logs.push(entry);
    if (this.logs.length > this.maxLogLines) {
      this.logs.splice(0, this.logs.length - this.maxLogLines);
    }

    this.writeLogToFile(entry);
    this.emit("log", entry);
  }

  private writeLogToFile(entry: SidecarLogEntry): void {
    try {
      const formatted = `[${new Date(entry.ts).toISOString()}] [${entry.stream.toUpperCase()}] ${entry.text}\n`;
      const byteLen = Buffer.byteLength(formatted, "utf8");
      if (this.currentLogFileBytes + byteLen > this.maxLogFileBytes) {
        const rotated = `${this.logFilePath}.1`;
        if (fs.existsSync(this.logFilePath)) {
          fs.renameSync(this.logFilePath, rotated);
        }
        this.currentLogFileBytes = 0;
      }
      fs.appendFileSync(this.logFilePath, formatted, "utf8");
      this.currentLogFileBytes += byteLen;
    } catch {
      // Never crash host process if disk log append fails
    }
  }

  private emitStatus(): void {
    this.emit("status", this.getStatus());
  }
}
