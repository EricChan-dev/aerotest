import { afterEach, describe, expect, it, vi } from "vitest";
import {
  ApiError,
  buildAuthenticatedWsUrl,
  createSession,
  getAuthMode,
  releaseSessionBeacon,
  setAccessToken,
  setCachedAuthMode,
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
});
