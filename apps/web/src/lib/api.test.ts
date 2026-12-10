import { afterEach, describe, expect, it, vi } from "vitest";
import {
  ApiError,
  buildAuthenticatedWsUrl,
  buildDeviceLogcatWsUrl,
  buildDeviceShellWsUrl,
  clearLogcat,
  createSession,
  fetchUIHierarchy,
  getAuthMode,
  installApp,
  launchApp,
  listApps,
  releaseSessionBeacon,
  setAccessToken,
  setCachedAuthMode,
  stopApp,
  uninstallApp,
} from "./api";

describe("api client & buildAuthenticatedWsUrl", () => {
  afterEach(() => {
    setAccessToken(null);
    setCachedAuthMode(null);
    vi.restoreAllMocks();
  });

  it("connects directly without ws-ticket in loopback mode", async () => {
    const fetchSpy = vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          mode: "loopback",
          authenticated: true,
          user: { id: "local", name: "Local Developer", role: "admin", workspaceId: "default" },
        }),
        { status: 200 }
      )
    );

    const mode = await getAuthMode();
    expect(mode.mode).toBe("loopback");

    const wsUrl = await buildAuthenticatedWsUrl("/api/v1/events");
    expect(wsUrl).toMatch(/^ws:\/\/.+\/api\/v1\/events$/);
    expect(wsUrl).not.toContain("ticket=");
    expect(fetchSpy).toHaveBeenCalledTimes(1);
  });

  it("fetches single-use ws-ticket automatically in password mode and preserves query params", async () => {
    setCachedAuthMode("password");
    const fetchSpy = vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
      new Response(JSON.stringify({ ticket: "tkt_abc123" }), { status: 200 })
    );

    const wsUrl = await buildAuthenticatedWsUrl("/api/v1/sessions/ses_1/stream?foo=1");
    expect(fetchSpy).toHaveBeenCalledWith(
      "/api/v1/auth/ws-ticket",
      expect.objectContaining({ method: "POST" })
    );
    expect(wsUrl).toContain("/api/v1/sessions/ses_1/stream?foo=1&ticket=tkt_abc123");
  });

  it("surfaces 409 DEVICE_BUSY conflict owner metadata on ApiError", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          error: "hub: device Qin2Pro is currently in use by Alice",
          code: "DEVICE_BUSY",
          serial: "Qin2Pro",
          ownerUserId: "usr_1",
          ownerName: "Alice",
        }),
        { status: 409 }
      )
    );

    await expect(
      createSession({ serial: "Qin2Pro", qualityPreset: "hd" })
    ).rejects.toMatchObject({
      name: "ApiError",
      status: 409,
      code: "DEVICE_BUSY",
      ownerUserId: "usr_1",
      ownerName: "Alice",
    } satisfies Partial<ApiError>);
  });

  it("uses navigator.sendBeacon for releaseSessionBeacon when available", () => {
    const beaconSpy = vi.fn(() => true);
    Object.defineProperty(navigator, "sendBeacon", {
      value: beaconSpy,
      configurable: true,
      writable: true,
    });

    expect(releaseSessionBeacon("ses_beacon_1")).toBe(true);
    expect(beaconSpy).toHaveBeenCalledWith("/api/v1/sessions/ses_beacon_1/release");
  });

  it("calls M2 device app management, UI hierarchy, logcat clear, and WS URL helpers", async () => {
    setCachedAuthMode("loopback");
    const fetchSpy = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            apps: [
              {
                packageName: "com.example.pay",
                isSystem: false,
                isRunning: true,
              },
            ],
          }),
          { status: 200 }
        )
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ ok: true }), { status: 200 })
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ ok: true }), { status: 200 })
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ ok: true }), { status: 200 })
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            serial: "Qin2Pro",
            width: 576,
            height: 1440,
            dumpSource: "uiautomator",
            capturedAt: 1700000000000,
            root: {
              id: "0",
              index: 0,
              className: "android.widget.FrameLayout",
              packageName: "com.example.pay",
              resourceId: "",
              text: "",
              contentDesc: "",
              checkable: false,
              checked: false,
              clickable: false,
              enabled: true,
              focusable: false,
              scrollable: false,
              selected: false,
              bounds: { left: 0, top: 0, right: 576, bottom: 1440 },
              locators: { xpath: "//android.widget.FrameLayout", semanticFingerprint: "fp" },
            },
          }),
          { status: 200 }
        )
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ ok: true }), { status: 200 })
      );

    const apps = await listApps("Qin2Pro", true);
    expect(apps).toHaveLength(1);
    expect(apps[0]?.packageName).toBe("com.example.pay");

    await launchApp("Qin2Pro", "com.example.pay");
    await stopApp("Qin2Pro", "com.example.pay");
    await uninstallApp("Qin2Pro", "com.example.pay");
    const ui = await fetchUIHierarchy("Qin2Pro");
    expect(ui.dumpSource).toBe("uiautomator");
    await clearLogcat("Qin2Pro");

    expect(fetchSpy).toHaveBeenCalledTimes(6);

    const logcatUrl = await buildDeviceLogcatWsUrl("Qin2Pro", "*:W");
    expect(logcatUrl).toContain("/api/v1/devices/Qin2Pro/logcat?filterSpec=*%3AW");

    const shellUrl = await buildDeviceShellWsUrl("Qin2Pro");
    expect(shellUrl).toMatch(/\/api\/v1\/devices\/Qin2Pro\/shell$/);
  });

  it("streams APK upload percentage via XMLHttpRequest in installApp", async () => {
    const OrigXHR = globalThis.XMLHttpRequest;
    const progressValues: number[] = [];

    class FakeXHR {
      method = "";
      url = "";
      withCredentials = false;
      status = 200;
      statusText = "OK";
      responseText = '{"ok":true,"fileName":"demo.apk"}';
      headers: Record<string, string> = {};
      upload: { onprogress: ((ev: ProgressEvent) => void) | null } = {
        onprogress: null,
      };
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      onabort: (() => void) | null = null;

      open(method: string, url: string): void {
        this.method = method;
        this.url = url;
      }

      setRequestHeader(k: string, v: string): void {
        this.headers[k] = v;
      }

      send(_body: Document | XMLHttpRequestBodyInit | null): void {
        this.upload.onprogress?.({
          lengthComputable: true,
          loaded: 50,
          total: 100,
        } as ProgressEvent);
        this.onload?.();
      }
    }

    globalThis.XMLHttpRequest = FakeXHR as unknown as typeof XMLHttpRequest;
    try {
      setAccessToken("jwt_test");
      const file = new File(["apk-bytes"], "demo.apk", {
        type: "application/vnd.android.package-archive",
      });
      await installApp("Qin2Pro", file, (pct) => progressValues.push(pct));
      expect(progressValues).toEqual([0, 50, 100]);
    } finally {
      globalThis.XMLHttpRequest = OrigXHR;
    }
  });
});
