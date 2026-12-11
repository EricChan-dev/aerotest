import { execSync } from "node:child_process";
import * as fs from "node:fs";
import * as net from "node:net";
import * as os from "node:os";
import * as path from "node:path";
import * as zlib from "node:zlib";
import { afterEach, describe, expect, it } from "vitest";
import { createTrayIconDataUrl } from "../trayIcon";
import {
  type SidecarLogEntry,
  SidecarProcessManager,
  type SidecarStatus,
  collectToolchainSearchDirs,
  isTrustedRendererUrl,
  resolveClusterTargetWebUrl,
} from "./processManager";

const REPO_ROOT = path.resolve(__dirname, "../../../..");
const REPO_BIN_DIR = path.join(REPO_ROOT, "bin");

function isProcessAlive(pid: number): boolean {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
}

describe("SidecarProcessManager", () => {
  const tempDirs: string[] = [];
  const activeManagers: SidecarProcessManager[] = [];

  function makeTempDir(prefix: string): string {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), prefix));
    tempDirs.push(dir);
    return dir;
  }

  afterEach(async () => {
    while (activeManagers.length > 0) {
      const mgr = activeManagers.pop();
      if (mgr) {
        await mgr.stop();
      }
    }
    while (tempDirs.length > 0) {
      const dir = tempDirs.pop();
      if (dir) {
        fs.rmSync(dir, { recursive: true, force: true });
      }
    }
  });

  it("persists config atomically, switches modes (local -> cluster_agent -> local), and enforces 600-line ring buffer + log file", async () => {
    const userDataDir = makeTempDir("aerotest-desktop-cfg-");

    const mgr = new SidecarProcessManager({
      binDir: REPO_BIN_DIR,
      userDataDir,
      clusterSettleMs: 60,
      maxLogLines: 600,
      customCommandResolver: (cfg, resolvedPort) => {
        const script = `
          for (let i = 1; i <= 650; i++) {
            console.log("line_" + "${cfg.mode}" + "_" + i);
          }
          setInterval(() => {}, 1000);
        `;
        return {
          command: process.execPath,
          args: ["-e", script],
          env: { TEST_PORT: String(resolvedPort ?? "") },
          skipHealthCheck: true,
        };
      },
    });
    activeManagers.push(mgr);

    const observedStates: SidecarStatus["state"][] = [];
    mgr.on("status", (st: SidecarStatus) => {
      observedStates.push(st.state);
    });
    const liveLogs: SidecarLogEntry[] = [];
    mgr.on("log", (entry: SidecarLogEntry) => {
      liveLogs.push(entry);
    });

    // 1. Start in default `local` mode
    const localStatus = await mgr.start();
    expect(localStatus.state).toBe("running");
    expect(localStatus.mode).toBe("local");
    expect(localStatus.pid).toBeTypeOf("number");
    expect(localStatus.targetWebUrl).toMatch(/^http:\/\/127\.0\.0\.1:\d+$/);
    const firstPid = localStatus.pid!;

    // Wait briefly for stdout lines to flush
    await new Promise((r) => setTimeout(r, 120));
    const bufferedLogs = mgr.getLogs();
    expect(bufferedLogs.length).toBe(600);
    expect(bufferedLogs.some((l) => l.text === "line_local_650")).toBe(true);
    expect(bufferedLogs.some((l) => l.text === "line_local_1")).toBe(false);
    expect(fs.existsSync(localStatus.logFilePath)).toBe(true);
    const fileContents = fs.readFileSync(localStatus.logFilePath, "utf8");
    expect(fileContents).toContain("line_local_1");
    expect(fileContents).toContain("line_local_650");

    // 2. Switch to `cluster_agent` mode via updateConfigAndRestart
    const clusterStatus = await mgr.updateConfigAndRestart({
      mode: "cluster_agent",
      remoteServerUrl: "http://192.168.10.50:8080",
      agentToken: "tok_enterprise_01",
      nodeName: "QA-MacBook-Pro",
    });
    expect(isProcessAlive(firstPid)).toBe(false);
    expect(clusterStatus.state).toBe("running");
    expect(clusterStatus.mode).toBe("cluster_agent");
    expect(clusterStatus.targetWebUrl).toBe("http://192.168.10.50:8080");
    expect(clusterStatus.activePort).toBeNull();

    // Verify atomic persistence on disk by instantiating a fresh manager reading desktop-config.json
    const reloaded = new SidecarProcessManager({
      binDir: REPO_BIN_DIR,
      userDataDir,
    });
    expect(reloaded.getConfig()).toEqual({
      mode: "cluster_agent",
      localPort: 18080,
      remoteServerUrl: "http://192.168.10.50:8080",
      agentToken: "tok_enterprise_01",
      nodeName: "QA-MacBook-Pro",
    });

    // 3. Switch back to `local` mode
    const backToLocal = await mgr.updateConfigAndRestart({
      mode: "local",
      localPort: 0,
    });
    expect(backToLocal.state).toBe("running");
    expect(backToLocal.mode).toBe("local");
    expect(backToLocal.activePort).toBeGreaterThan(0);
    expect(backToLocal.targetWebUrl).toBe(
      `http://127.0.0.1:${backToLocal.activePort}`
    );
    expect(observedStates).toContain("starting");
    expect(observedStates).toContain("running");
    expect(liveLogs.length).toBeGreaterThan(650);
  });

  it("escalates from SIGTERM to SIGKILL on captured proc reference when a stubborn child ignores SIGTERM", async () => {
    const userDataDir = makeTempDir("aerotest-desktop-sigkill-");

    const mgr = new SidecarProcessManager({
      binDir: REPO_BIN_DIR,
      userDataDir,
      forceKillTimeoutMs: 250,
      clusterSettleMs: 50,
      customCommandResolver: () => ({
        command: process.execPath,
        args: [
          "-e",
          // Explicitly trap and ignore SIGTERM so only SIGKILL can terminate this child!
          "process.on('SIGTERM', () => { console.log('ignored_sigterm'); }); console.log('stubborn_ready'); setInterval(() => {}, 1000);",
        ],
        skipHealthCheck: true,
      }),
    });
    activeManagers.push(mgr);

    const readyPromise = new Promise<void>((resolve) => {
      mgr.on("log", (entry) => {
        if (entry.stream === "stdout" && entry.text === "stubborn_ready") {
          resolve();
        }
      });
    });

    const started = await mgr.start();
    const stubbornPid = started.pid!;
    expect(stubbornPid).toBeGreaterThan(0);
    expect(isProcessAlive(stubbornPid)).toBe(true);
    await readyPromise;

    const t0 = Date.now();
    const stopped = await mgr.stop();
    const elapsed = Date.now() - t0;

    expect(stopped.state).toBe("stopped");
    expect(stopped.pid).toBeNull();
    expect(elapsed).toBeGreaterThanOrEqual(220);
    expect(isProcessAlive(stubbornPid)).toBe(false);

    const logText = mgr
      .getLogs()
      .map((l) => l.text)
      .join("\n");
    expect(logText).toContain("sending SIGKILL");
    expect(logText).not.toContain("adb kill-server");
  });

  it("launches the real Go aerotest-server binary in local mode, auto-picks free port when busy, passes /api/v1/health in < 1s, serves /api/v1/devices, and stops cleanly", async () => {
    const serverBinName =
      process.platform === "win32" ? "aerotest-server.exe" : "aerotest-server";
    const serverBinPath = path.join(REPO_BIN_DIR, serverBinName);
    if (!fs.existsSync(serverBinPath)) {
      fs.mkdirSync(REPO_BIN_DIR, { recursive: true });
      execSync(
        `go build -o "${serverBinPath}" ./apps/server/cmd/server`,
        { cwd: REPO_ROOT, stdio: "inherit" }
      );
    }

    // Occupy a port to also prove automatic free-port fallback when configured localPort is busy!
    const blocker = net.createServer();
    const occupiedPort = await new Promise<number>((resolve, reject) => {
      blocker.once("error", reject);
      blocker.listen(0, "127.0.0.1", () => {
        const addr = blocker.address();
        resolve(typeof addr === "object" && addr ? addr.port : 0);
      });
    });

    try {
      const userDataDir = makeTempDir("aerotest-desktop-realbin-");
      const mgr = new SidecarProcessManager({
        binDir: REPO_BIN_DIR,
        userDataDir,
      });
      activeManagers.push(mgr);

      mgr.saveConfig({
        mode: "local",
        localPort: occupiedPort,
      });

      const t0 = Date.now();
      const status = await mgr.start();
      const startupMs = Date.now() - t0;

      expect(status.state).toBe("running");
      expect(status.mode).toBe("local");
      expect(status.pid).toBeGreaterThan(0);
      expect(status.activePort).toBeGreaterThan(0);
      expect(status.activePort).not.toBe(occupiedPort);
      expect(startupMs).toBeLessThan(1000);

      const serverPid = status.pid!;

      // Verify /api/v1/health
      const healthRes = await fetch(`${status.targetWebUrl}/api/v1/health`);
      expect(healthRes.status).toBe(200);
      const healthJson = (await healthRes.json()) as {
        ok: boolean;
        mode: string;
      };
      expect(healthJson.ok).toBe(true);
      expect(healthJson.mode).toBe("local");

      // Verify /api/v1/devices works password-free in loopback local mode
      const devicesRes = await fetch(`${status.targetWebUrl}/api/v1/devices`);
      expect(devicesRes.status).toBe(200);
      const devicesJson = (await devicesRes.json()) as { devices: unknown[] };
      expect(Array.isArray(devicesJson.devices)).toBe(true);

      // Stop cleanly and verify Go process terminates completely
      const afterStop = await mgr.stop();
      expect(afterStop.state).toBe("stopped");
      expect(isProcessAlive(serverPid)).toBe(false);
    } finally {
      await new Promise<void>((resolve) => blocker.close(() => resolve()));
    }
  });

  it("generates a valid 16x16 monochrome RGBA PNG data URL for the system tray icon", () => {
    const dataUrl = createTrayIconDataUrl();
    expect(dataUrl.startsWith("data:image/png;base64,")).toBe(true);
    const buf = Buffer.from(
      dataUrl.slice("data:image/png;base64,".length),
      "base64"
    );
    // PNG magic signature
    expect(buf.subarray(0, 8).equals(Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]))).toBe(true);
    // IHDR chunk starts at offset 8: length(4) + "IHDR"(4) + width(4) + height(4)
    expect(buf.subarray(12, 16).toString("ascii")).toBe("IHDR");
    expect(buf.readUInt32BE(16)).toBe(16);
    expect(buf.readUInt32BE(20)).toBe(16);
    // IDAT chunk starts at offset 8 + 4 + 4 + 13 + 4 = 33
    const idatLen = buf.readUInt32BE(33);
    expect(buf.subarray(37, 41).toString("ascii")).toBe("IDAT");
    const inflated = zlib.inflateSync(buf.subarray(41, 41 + idatLen));
    expect(inflated.length).toBe(16 * (1 + 16 * 4));
  });

  it("normalizes bare ws/wss cluster URLs and strips trailing slashes on /api/v1/agent/control", () => {
    expect(resolveClusterTargetWebUrl("ws://192.168.10.50:8080")).toBe(
      "http://192.168.10.50:8080"
    );
    expect(resolveClusterTargetWebUrl("ws://192.168.10.50:8080/")).toBe(
      "http://192.168.10.50:8080"
    );
    expect(
      resolveClusterTargetWebUrl("wss://host/api/v1/agent/control/")
    ).toBe("https://host");
    expect(
      resolveClusterTargetWebUrl("wss://host/sub/api/v1/agent/control/")
    ).toBe("https://host/sub");
    expect(resolveClusterTargetWebUrl("http://192.168.10.50:8080/")).toBe(
      "http://192.168.10.50:8080"
    );
  });

  it("validates renderer navigation and IPC sender origins against data: and targetWebUrl", () => {
    expect(
      isTrustedRendererUrl(
        "data:text/html;charset=utf-8,%3Ch1%3EOffline%3C%2Fh1%3E",
        "http://127.0.0.1:18080"
      )
    ).toBe(true);
    expect(
      isTrustedRendererUrl(
        "http://127.0.0.1:18080/#/remote/serial1",
        "http://127.0.0.1:18080"
      )
    ).toBe(true);
    expect(
      isTrustedRendererUrl(
        "http://127.0.0.1:9999/evil",
        "http://127.0.0.1:18080"
      )
    ).toBe(false);
    expect(
      isTrustedRendererUrl(
        "https://attacker.example.com",
        "http://127.0.0.1:18080"
      )
    ).toBe(false);
    expect(isTrustedRendererUrl("", "http://127.0.0.1:18080")).toBe(false);
  });

  it.skipIf(process.platform === "win32")(
    "passes AEROTEST_AGENT_TOKEN via child env in cluster_agent mode without leaking token to CLI args or sidecar.log",
    async () => {
      const fakeBinDir = makeTempDir("aerotest-fake-bin-");
      const userDataDir = makeTempDir("aerotest-cluster-env-");
      const fakeAgentPath = path.join(fakeBinDir, "aerotest-agent");
      const secretToken = "tok_top_secret_never_leak_9981";

      fs.writeFileSync(
        fakeAgentPath,
        `#!/bin/sh
if [ "$AEROTEST_AGENT_TOKEN" = "${secretToken}" ]; then
  echo "HAS_ENV_TOKEN=true"
else
  echo "HAS_ENV_TOKEN=false"
fi
echo "ARGC=$#"
sleep 10
`,
        { mode: 0o755 }
      );

      const mgr = new SidecarProcessManager({
        binDir: fakeBinDir,
        userDataDir,
        clusterSettleMs: 80,
      });
      activeManagers.push(mgr);

      mgr.saveConfig({
        mode: "cluster_agent",
        remoteServerUrl: "ws://192.168.10.50:8080",
        agentToken: secretToken,
        nodeName: "Mac-QA-01",
      });

      const tokenLogSeen = new Promise<void>((resolve) => {
        mgr.on("log", (entry) => {
          if (entry.text.startsWith("HAS_ENV_TOKEN=")) {
            resolve();
          }
        });
      });

      const status = await mgr.start();
      expect(status.state).toBe("running");
      expect(status.targetWebUrl).toBe("http://192.168.10.50:8080");

      await tokenLogSeen;
      const logsText = mgr
        .getLogs()
        .map((l) => l.text)
        .join("\n");
      expect(logsText).toContain("HAS_ENV_TOKEN=true");
      expect(logsText).not.toContain(secretToken);
      expect(logsText).not.toContain("--token");

      const diskLog = fs.readFileSync(status.logFilePath, "utf8");
      expect(diskLog).not.toContain(secretToken);
      expect(diskLog).not.toContain("--token");
    }
  );

  it("collectToolchainSearchDirs augments Android adb and HarmonyOS hdc paths on both win32 and darwin/linux", () => {
    // 1. Deterministic win32 toolchain discovery (AppData Huawei Sdk + Program Files DevEco Studio OpenHarmony/HMS)
    const winExistingDirs = new Set(
      [
        "C:\\Users\\QA\\AppData\\Local\\Huawei\\Sdk",
        "C:\\Users\\QA\\AppData\\Local\\Huawei\\Sdk\\12\\toolchains",
        "C:\\Program Files\\Huawei\\DevEco Studio\\sdk",
        "C:\\Program Files\\Huawei\\DevEco Studio\\sdk\\default\\openharmony\\toolchains",
        "C:\\Program Files\\Huawei\\DevEco Studio\\sdk\\default\\hms\\toolchains",
      ].map((d) => d.toLowerCase())
    );
    const winEntries: Record<string, string[]> = {
      "c:\\users\\qa\\appdata\\local\\huawei\\sdk": ["12", "uninstalled"],
      "c:\\program files\\huawei\\deveco studio\\sdk": ["default"],
    };

    const winDirs = collectToolchainSearchDirs(
      "win32",
      "C:\\Users\\QA",
      {
        LOCALAPPDATA: "C:\\Users\\QA\\AppData\\Local",
        ProgramFiles: "C:\\Program Files",
      },
      {
        isDirectory: (p) => winExistingDirs.has(p.toLowerCase()),
        readdirSync: (p) => winEntries[p.toLowerCase()] ?? [],
      }
    );

    expect(winDirs).toEqual([
      "C:\\Users\\QA\\AppData\\Local\\Android\\Sdk\\platform-tools",
      "C:\\Users\\QA\\AppData\\Local\\Huawei\\Sdk\\12\\toolchains",
      "C:\\Program Files\\Huawei\\DevEco Studio\\sdk\\default\\openharmony\\toolchains",
      "C:\\Program Files\\Huawei\\DevEco Studio\\sdk\\default\\hms\\toolchains",
    ]);

    // 2. Real filesystem darwin/linux discovery using temp directories for DevEco Studio & ~/Library/Huawei/Sdk
    const fakeRoot = makeTempDir("aerotest-toolchains-");
    const fakeHome = path.join(fakeRoot, "home");
    const fakeDevEcoSdk = path.join(fakeRoot, "DevEco-Studio.app/Contents/sdk");

    const ohToolchains = path.join(
      fakeDevEcoSdk,
      "HarmonyOS-NEXT-DB1/openharmony/toolchains"
    );
    const hmsToolchains = path.join(
      fakeDevEcoSdk,
      "HarmonyOS-NEXT-DB1/hms/toolchains"
    );
    const userLibToolchains = path.join(
      fakeHome,
      "Library/Huawei/Sdk/openharmony-12/toolchains"
    );
    const userLinuxToolchains = path.join(
      fakeHome,
      "Huawei/Sdk/12/toolchains"
    );

    fs.mkdirSync(ohToolchains, { recursive: true });
    fs.mkdirSync(hmsToolchains, { recursive: true });
    fs.mkdirSync(userLibToolchains, { recursive: true });
    fs.mkdirSync(userLinuxToolchains, { recursive: true });

    const posixDirs = collectToolchainSearchDirs("darwin", fakeHome, {
      AEROTEST_DEVECO_SDK_ROOT: fakeDevEcoSdk,
    });

    expect(posixDirs).toContain("/opt/homebrew/bin");
    expect(posixDirs).toContain("/usr/local/bin");
    expect(posixDirs).toContain(
      path.posix.join(fakeHome, "Library/Android/sdk/platform-tools")
    );
    expect(posixDirs).toContain(
      path.posix.join(fakeHome, "Android/Sdk/platform-tools")
    );
    expect(posixDirs).toContain(ohToolchains);
    expect(posixDirs).toContain(hmsToolchains);
    expect(posixDirs).toContain(userLibToolchains);
    expect(posixDirs).toContain(userLinuxToolchains);
  });

  it("auto-restarts crashed sidecar with exponential backoff when autoRestartOnCrash is true and cancels pending timer on stop()", async () => {
    const userDataDir = makeTempDir("aerotest-watchdog-");
    let spawnCount = 0;

    const mgr = new SidecarProcessManager({
      binDir: REPO_BIN_DIR,
      userDataDir,
      autoRestartOnCrash: true,
      crashBackoffBaseMs: 60,
      maxCrashRestarts: 3,
      crashWindowMs: 60_000,
      clusterSettleMs: 30,
      customCommandResolver: () => {
        spawnCount += 1;
        const currentAttempt = spawnCount;
        // Spawn 1 crashes after 70ms (after startup settles); Spawn 2 stays alive until killed by test; Spawn 3 stays alive.
        const script =
          currentAttempt === 1
            ? "setTimeout(() => process.exit(137), 70);"
            : "setInterval(() => {}, 1000);";
        return {
          command: process.execPath,
          args: ["-e", script],
          skipHealthCheck: true,
        };
      },
    });
    activeManagers.push(mgr);

    const recoveredToSecondSpawn = new Promise<SidecarStatus>((resolve) => {
      mgr.on("status", (st: SidecarStatus) => {
        if (st.state === "running" && spawnCount === 2) {
          resolve(st);
        }
      });
    });

    const initial = await mgr.start();
    expect(initial.state).toBe("running");
    expect(spawnCount).toBe(1);

    const recovered = await recoveredToSecondSpawn;
    expect(recovered.state).toBe("running");
    expect(recovered.pid).not.toBe(initial.pid);

    const logsAfterFirstRecovery = mgr
      .getLogs()
      .map((l) => l.text)
      .join("\n");
    expect(logsAfterFirstRecovery).toContain(
      "Watchdog scheduling sidecar auto-restart attempt 1/3 in 60ms"
    );

    // Kill second process externally, then immediately call stop() while 120ms backoff timer is pending
    const timerScheduled = new Promise<void>((resolve) => {
      mgr.on("log", (entry) => {
        if (
          entry.text.includes(
            "Watchdog scheduling sidecar auto-restart attempt 2/3 in 120ms"
          )
        ) {
          resolve();
        }
      });
    });

    process.kill(recovered.pid!, "SIGKILL");
    await timerScheduled;

    const afterStop = await mgr.stop();
    expect(afterStop.state).toBe("stopped");

    // Wait longer than 120ms backoff to confirm stop() cancelled the pending restart!
    await new Promise((r) => setTimeout(r, 200));
    expect(spawnCount).toBe(2);
    expect(mgr.getStatus().state).toBe("stopped");
  });
});
