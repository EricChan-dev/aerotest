import * as fs from "node:fs";
import * as path from "node:path";
import {
  BrowserWindow,
  Menu,
  type MenuItemConstructorOptions,
  Tray,
  app,
  clipboard,
  ipcMain,
  nativeImage,
  screen,
  session,
  shell,
} from "electron";
import {
  type DesktopConfig,
  type DesktopMode,
  type SidecarLogEntry,
  SidecarProcessManager,
  type SidecarStatus,
  isTrustedRendererUrl,
} from "./sidecar/processManager";
import { createTrayIconDataUrl } from "./trayIcon";

let sidecar: SidecarProcessManager | null = null;
let mainWindow: BrowserWindow | null = null;
let tray: Tray | null = null;
let isQuitting = false;
let sidecarStoppedForQuit = false;
let quitStopPromise: Promise<void> | null = null;
let pendingOpenHostModal = false;

function resolveSidecarBinDir(): string {
  if (app.isPackaged) {
    return path.join(process.resourcesPath, "bin");
  }
  const stagedDir = path.resolve(__dirname, "../resources/bin");
  const serverExe =
    process.platform === "win32" ? "aerotest-server.exe" : "aerotest-server";
  if (fs.existsSync(path.join(stagedDir, serverExe))) {
    return stagedDir;
  }
  return path.resolve(__dirname, "../../../bin");
}

function formatModeLabel(mode: DesktopMode): string {
  switch (mode) {
    case "local":
      return "本地极速自用 (127.0.0.1 免登)";
    case "lan_share":
      return "局域网共享 (0.0.0.0 密码鉴权)";
    case "cluster_agent":
      return "企业集群节点 (aerotest-agent)";
  }
}

function formatStateLabel(status: SidecarStatus): string {
  switch (status.state) {
    case "running":
      return `● 引擎运行中${status.pid ? ` (PID ${status.pid})` : ""}`;
    case "starting":
      return "◐ 引擎正在启动...";
    case "stopping":
      return "◑ 引擎正在停止...";
    case "error":
      return `✕ 引擎异常${status.lastError ? `: ${status.lastError.slice(0, 36)}` : ""}`;
    case "stopped":
      return "○ 引擎已停止";
  }
}

function buildFallbackDataUrl(status: SidecarStatus): string {
  const escapedError = (
    status.lastError ||
    `无法连接目标工作台地址：${status.targetWebUrl || "(未配置)"}`
  )
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;");

  const html = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8" />
  <title>AeroTest 桌面宿主控制台</title>
  <style>
    :root { color-scheme: dark; }
    body {
      margin: 0; min-height: 100vh; display: flex; align-items: center; justify-content: center;
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
      background: #0b1120; color: #e2e8f0; padding: 24px; box-sizing: border-box;
    }
    .card {
      width: 100%; max-width: 560px; background: #111827; border: 1px solid #1e293b;
      border-radius: 16px; padding: 28px; box-shadow: 0 20px 50px rgba(0,0,0,0.45);
    }
    h1 { margin: 0 0 8px; font-size: 18px; font-weight: 600; color: #f8fafc; }
    p { margin: 0 0 16px; font-size: 13px; color: #94a3b8; line-height: 1.6; }
    .err {
      font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px;
      background: rgba(244, 63, 94, 0.1); border: 1px solid rgba(244, 63, 94, 0.3);
      color: #fda4af; padding: 12px; border-radius: 10px; margin-bottom: 18px; word-break: break-all;
    }
    .actions { display: flex; gap: 10px; flex-wrap: wrap; }
    button {
      cursor: pointer; border-radius: 8px; border: 1px solid #334155; background: #1e293b;
      color: #f1f5f9; font-size: 13px; font-weight: 500; padding: 8px 14px;
    }
    button.primary { background: #2563eb; border-color: #3b82f6; color: #fff; }
  </style>
</head>
<body>
  <div class="card">
    <h1>AeroTest 桌面引擎连接受阻</h1>
    <p>当前运行模式：<strong>${formatModeLabel(status.mode)}</strong>。您可以一键切回「本地极速自用」模式，或重试启动当前引擎。</p>
    <div class="err">${escapedError}</div>
    <div class="actions">
      <button class="primary" id="btn-local">切回本地极速自用 (127.0.0.1)</button>
      <button id="btn-retry">重启当前引擎</button>
    </div>
  </div>
  <script>
    document.getElementById("btn-local")?.addEventListener("click", async () => {
      if (window.aerotestDesktop) {
        await window.aerotestDesktop.updateConfigAndRestart({ mode: "local" });
      }
    });
    document.getElementById("btn-retry")?.addEventListener("click", async () => {
      if (window.aerotestDesktop) {
        await window.aerotestDesktop.restartSidecar();
      }
    });
  </script>
</body>
</html>`;

  return `data:text/html;charset=utf-8,${encodeURIComponent(html)}`;
}

function showAndFocusMainWindow(openHostModal = false): void {
  if (!mainWindow || mainWindow.isDestroyed()) {
    if (openHostModal) {
      pendingOpenHostModal = true;
    }
    createMainWindow();
    if (sidecar) {
      void navigateWindowToSidecarTarget(sidecar.getStatus());
    }
    return;
  }

  if (mainWindow.isMinimized()) {
    mainWindow.restore();
  }
  if (!mainWindow.isVisible()) {
    mainWindow.show();
  }
  mainWindow.focus();

  if (openHostModal) {
    if (mainWindow.webContents.isLoading()) {
      pendingOpenHostModal = true;
    } else {
      mainWindow.webContents.send("desktop:open-host-modal");
    }
  }
}

async function navigateWindowToSidecarTarget(
  status: SidecarStatus
): Promise<void> {
  if (!mainWindow || mainWindow.isDestroyed()) {
    return;
  }
  if (status.state === "error" || !status.targetWebUrl) {
    await mainWindow.loadURL(buildFallbackDataUrl(status));
    return;
  }
  try {
    await mainWindow.loadURL(status.targetWebUrl);
  } catch {
    if (mainWindow && !mainWindow.isDestroyed()) {
      await mainWindow.loadURL(buildFallbackDataUrl(status));
    }
  }
}

function refreshTrayMenu(): void {
  if (!tray || !sidecar) {
    return;
  }
  const status = sidecar.getStatus();
  tray.setToolTip(`AeroTest · ${formatModeLabel(status.mode)}`);

  const lanItems: MenuItemConstructorOptions[] =
    status.mode === "lan_share" && status.lanUrls.length > 0
      ? [
          { type: "separator" },
          ...status.lanUrls.map(
            (url): MenuItemConstructorOptions => ({
              label: `局域网访问: ${url} (点击复制)`,
              click: () => {
                clipboard.writeText(url);
              },
            })
          ),
        ]
      : [];

  const template: MenuItemConstructorOptions[] = [
    { label: formatStateLabel(status), enabled: false },
    { label: `模式: ${formatModeLabel(status.mode)}`, enabled: false },
    ...(status.targetWebUrl
      ? [{ label: `工作台: ${status.targetWebUrl}`, enabled: false }]
      : []),
    ...lanItems,
    { type: "separator" },
    {
      label: "打开主工作台",
      click: () => {
        showAndFocusMainWindow(false);
      },
    },
    {
      label: "打开桌面节点与日志面板",
      click: () => {
        showAndFocusMainWindow(true);
      },
    },
    {
      label: "重启本地引擎",
      click: () => {
        if (!sidecar) return;
        void sidecar
          .restart()
          .then((nextStatus) => navigateWindowToSidecarTarget(nextStatus))
          .catch(() => {
            if (sidecar) {
              void navigateWindowToSidecarTarget(sidecar.getStatus());
            }
          });
      },
    },
    { type: "separator" },
    {
      label: "退出 AeroTest",
      click: () => {
        isQuitting = true;
        app.quit();
      },
    },
  ];

  tray.setContextMenu(Menu.buildFromTemplate(template));
}

function setupTray(): void {
  try {
    const icon = nativeImage.createFromDataURL(createTrayIconDataUrl());
    if (process.platform === "darwin") {
      icon.setTemplateImage(true);
    }
    tray = new Tray(icon);
    tray.on("double-click", () => {
      showAndFocusMainWindow(false);
    });
    refreshTrayMenu();
  } catch (err) {
    tray = null;
    console.warn(
      "[AeroTest] System tray unavailable on current desktop environment (e.g. Wayland/GNOME without AppIndicator):",
      err
    );
  }
}

function createMainWindow(): BrowserWindow {
  const workArea = screen.getPrimaryDisplay().workAreaSize;
  const width = Math.min(
    1440,
    Math.max(900, Math.floor(workArea.width * 0.88))
  );
  const height = Math.min(
    920,
    Math.max(600, Math.floor(workArea.height * 0.88))
  );

  const win = new BrowserWindow({
    width,
    height,
    minWidth: 900,
    minHeight: 600,
    title: "AeroTest 真机云测工作台",
    backgroundColor: "#0b1120",
    show: false,
    webPreferences: {
      preload: path.join(__dirname, "preload.js"),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: true,
    },
  });

  win.once("ready-to-show", () => {
    win.show();
  });

  win.webContents.on("did-finish-load", () => {
    if (pendingOpenHostModal && !win.isDestroyed()) {
      pendingOpenHostModal = false;
      win.webContents.send("desktop:open-host-modal");
    }
  });

  win.webContents.on("will-navigate", (event, url) => {
    const targetWebUrl = sidecar?.getStatus().targetWebUrl ?? "";
    if (isTrustedRendererUrl(url, targetWebUrl)) {
      return;
    }
    event.preventDefault();
    if (url.startsWith("http://") || url.startsWith("https://")) {
      void shell.openExternal(url);
    }
  });

  win.webContents.setWindowOpenHandler(({ url }) => {
    if (url.startsWith("http://") || url.startsWith("https://")) {
      void shell.openExternal(url);
    }
    return { action: "deny" };
  });

  win.on("close", (event) => {
    if (process.platform === "darwin" && !isQuitting) {
      event.preventDefault();
      win.hide();
    }
  });

  win.on("closed", () => {
    if (mainWindow === win) {
      mainWindow = null;
    }
  });

  mainWindow = win;
  return win;
}

function registerIpcHandlers(manager: SidecarProcessManager): void {
  const assertTrustedIpcSender = (
    event: Electron.IpcMainInvokeEvent
  ): void => {
    const senderUrl = event.senderFrame?.url;
    if (!isTrustedRendererUrl(senderUrl, manager.getStatus().targetWebUrl)) {
      throw new Error(
        `Blocked desktop IPC invocation from untrusted frame URL: ${senderUrl || "<empty>"}`
      );
    }
  };

  ipcMain.handle("desktop:get-status", (event) => {
    assertTrustedIpcSender(event);
    return manager.getStatus();
  });
  ipcMain.handle("desktop:get-config", (event) => {
    assertTrustedIpcSender(event);
    return manager.getConfig();
  });
  ipcMain.handle("desktop:get-logs", (event) => {
    assertTrustedIpcSender(event);
    return manager.getLogs();
  });
  ipcMain.handle("desktop:clear-logs", (event) => {
    assertTrustedIpcSender(event);
    manager.clearLogs();
  });

  ipcMain.handle("desktop:restart-sidecar", async (event) => {
    assertTrustedIpcSender(event);
    try {
      const nextStatus = await manager.restart();
      await navigateWindowToSidecarTarget(nextStatus);
      return nextStatus;
    } catch (err) {
      await navigateWindowToSidecarTarget(manager.getStatus());
      throw err;
    }
  });

  ipcMain.handle(
    "desktop:update-config-and-restart",
    async (event, partial: Partial<DesktopConfig>) => {
      assertTrustedIpcSender(event);
      const prevUrl = manager.getStatus().targetWebUrl;
      try {
        const nextStatus = await manager.updateConfigAndRestart(partial);
        if (
          nextStatus.targetWebUrl &&
          (nextStatus.targetWebUrl !== prevUrl ||
            mainWindow?.webContents.getURL().startsWith("data:"))
        ) {
          await navigateWindowToSidecarTarget(nextStatus);
        } else if (mainWindow && !mainWindow.isDestroyed()) {
          mainWindow.webContents.reload();
        }
        return nextStatus;
      } catch (err) {
        await navigateWindowToSidecarTarget(manager.getStatus());
        throw err;
      }
    }
  );

  manager.on("status", (status: SidecarStatus) => {
    refreshTrayMenu();
    if (mainWindow && !mainWindow.isDestroyed()) {
      mainWindow.webContents.send("desktop:status-changed", status);
      if (
        status.state === "running" &&
        status.targetWebUrl &&
        mainWindow.webContents.getURL().startsWith("data:")
      ) {
        void navigateWindowToSidecarTarget(status);
      }
    }
  });

  manager.on("log", (entry: SidecarLogEntry) => {
    if (mainWindow && !mainWindow.isDestroyed()) {
      mainWindow.webContents.send("desktop:log-line", entry);
    }
  });
}

const gotSingleInstanceLock = app.requestSingleInstanceLock();
if (!gotSingleInstanceLock) {
  app.quit();
} else {
  app.on("second-instance", () => {
    showAndFocusMainWindow(false);
  });

  app.on("activate", () => {
    showAndFocusMainWindow(false);
  });

  app.on("window-all-closed", () => {
    if (process.platform !== "darwin") {
      isQuitting = true;
      app.quit();
    }
  });

  app.on("before-quit", (event) => {
    isQuitting = true;
    if (sidecarStoppedForQuit || !sidecar) {
      return;
    }
    event.preventDefault();
    if (!quitStopPromise) {
      quitStopPromise = sidecar
        .stop()
        .then(
          () => undefined,
          () => undefined
        )
        .finally(() => {
          sidecarStoppedForQuit = true;
          app.quit();
        });
    }
  });

  void app.whenReady().then(async () => {
    await session.defaultSession
      .setProxy({ proxyBypassRules: "<local>,127.0.0.1,localhost,[::1]" })
      .catch(() => undefined);

    const manager = new SidecarProcessManager({
      binDir: resolveSidecarBinDir(),
      userDataDir: app.getPath("userData"),
      autoRestartOnCrash: true,
    });
    sidecar = manager;

    registerIpcHandlers(manager);
    setupTray();
    createMainWindow();

    try {
      const status = await manager.start();
      await navigateWindowToSidecarTarget(status);
    } catch {
      await navigateWindowToSidecarTarget(manager.getStatus());
    }
  });
}
