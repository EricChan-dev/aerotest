import type {
  AuthModeResponse,
  AuthUser,
  DeviceSnapshot,
  QualityConfig,
  QualityPresetName,
} from "@aerotest/protocol";

export interface AuthSessionResponse {
  token: string;
  user: AuthUser;
}

export interface WsTicketResponse {
  ticket: string;
}

export interface CreateSessionRequest {
  serial: string;
  qualityPreset?: QualityPresetName;
  takeover?: boolean;
}

export interface CreateSessionResponse {
  sessionId: string;
  leaseId: string;
  device: DeviceSnapshot;
  quality: QualityConfig;
  qualityPreset: QualityPresetName;
}

export interface ReleaseSessionResponse {
  ok: boolean;
  released: boolean;
}

export class ApiError extends Error {
  readonly status: number;
  readonly code?: string;
  readonly ownerUserId?: string;
  readonly ownerName?: string;
  readonly serial?: string;

  constructor(
    message: string,
    status: number,
    meta?: {
      code?: string;
      ownerUserId?: string;
      ownerName?: string;
      serial?: string;
    }
  ) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = meta?.code;
    this.ownerUserId = meta?.ownerUserId;
    this.ownerName = meta?.ownerName;
    this.serial = meta?.serial;
  }
}

let bearerToken: string | null = null;
let cachedAuthMode: "loopback" | "password" | null = null;

export function setAccessToken(token: string | null): void {
  bearerToken = token && token.trim().length > 0 ? token.trim() : null;
}

export function getAccessToken(): string | null {
  return bearerToken;
}

export function setCachedAuthMode(mode: "loopback" | "password" | null): void {
  cachedAuthMode = mode;
}

async function requestJson<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  if (init.body !== undefined && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }
  if (bearerToken && !headers.has("Authorization")) {
    headers.set("Authorization", `Bearer ${bearerToken}`);
  }

  const res = await fetch(path, {
    ...init,
    credentials: init.credentials ?? "include",
    headers,
  });

  const text = await res.text();
  let parsed: Record<string, unknown> | null = null;
  if (text.length > 0) {
    try {
      parsed = JSON.parse(text) as Record<string, unknown>;
    } catch {
      parsed = null;
    }
  }

  if (!res.ok) {
    const errMsg =
      (typeof parsed?.error === "string" && parsed.error.trim().length > 0
        ? parsed.error
        : null) ?? `HTTP ${res.status} ${res.statusText || "Request Failed"}`;
    throw new ApiError(errMsg, res.status, {
      code: typeof parsed?.code === "string" ? parsed.code : undefined,
      ownerUserId:
        typeof parsed?.ownerUserId === "string" ? parsed.ownerUserId : undefined,
      ownerName:
        typeof parsed?.ownerName === "string" ? parsed.ownerName : undefined,
      serial: typeof parsed?.serial === "string" ? parsed.serial : undefined,
    });
  }

  return (parsed ?? ({} as unknown)) as T;
}

export async function getAuthMode(): Promise<AuthModeResponse> {
  const status = await requestJson<AuthModeResponse>("/api/v1/auth/mode", {
    method: "GET",
  });
  cachedAuthMode = status.mode;
  return status;
}

export async function setupAdmin(
  username: string,
  password: string
): Promise<AuthSessionResponse> {
  const resp = await requestJson<AuthSessionResponse>("/api/v1/auth/setup", {
    method: "POST",
    body: JSON.stringify({ username, password }),
  });
  setAccessToken(resp.token);
  cachedAuthMode = "password";
  return resp;
}

export async function login(
  username: string,
  password: string
): Promise<AuthSessionResponse> {
  const resp = await requestJson<AuthSessionResponse>("/api/v1/auth/login", {
    method: "POST",
    body: JSON.stringify({ username, password }),
  });
  setAccessToken(resp.token);
  cachedAuthMode = "password";
  return resp;
}

export async function logout(): Promise<{ ok: boolean }> {
  try {
    return await requestJson<{ ok: boolean }>("/api/v1/auth/logout", {
      method: "POST",
    });
  } finally {
    setAccessToken(null);
  }
}

export async function issueWsTicket(): Promise<WsTicketResponse> {
  return requestJson<WsTicketResponse>("/api/v1/auth/ws-ticket", {
    method: "POST",
  });
}

export async function listDevices(): Promise<DeviceSnapshot[]> {
  const resp = await requestJson<{ devices?: DeviceSnapshot[] }>("/api/v1/devices", {
    method: "GET",
  });
  return Array.isArray(resp.devices) ? resp.devices : [];
}

export async function updateDeviceAlias(
  serial: string,
  alias: string
): Promise<DeviceSnapshot> {
  return requestJson<DeviceSnapshot>(
    `/api/v1/devices/${encodeURIComponent(serial)}`,
    {
      method: "PATCH",
      body: JSON.stringify({ alias }),
    }
  );
}

export async function createSession(
  req: CreateSessionRequest
): Promise<CreateSessionResponse> {
  return requestJson<CreateSessionResponse>("/api/v1/sessions", {
    method: "POST",
    body: JSON.stringify({
      serial: req.serial,
      qualityPreset: req.qualityPreset ?? "hd",
      takeover: Boolean(req.takeover),
    }),
  });
}

export async function releaseSession(
  sessionId: string
): Promise<ReleaseSessionResponse> {
  return requestJson<ReleaseSessionResponse>(
    `/api/v1/sessions/${encodeURIComponent(sessionId)}`,
    {
      method: "DELETE",
    }
  );
}

export function releaseSessionBeacon(sessionId: string, ticket?: string): boolean {
  const trimmed = sessionId.trim();
  if (!trimmed) {
    return false;
  }
  const basePath = `/api/v1/sessions/${encodeURIComponent(trimmed)}/release`;
  const url =
    ticket && ticket.trim().length > 0
      ? `${basePath}?ticket=${encodeURIComponent(ticket.trim())}`
      : basePath;

  if (
    typeof navigator !== "undefined" &&
    typeof navigator.sendBeacon === "function" &&
    (!bearerToken || Boolean(ticket))
  ) {
    try {
      const queued = navigator.sendBeacon(url);
      if (queued) {
        return true;
      }
    } catch {
      // Fall through to fetch keepalive fallback
    }
  }

  if (typeof fetch === "function") {
    const headers = new Headers();
    if (bearerToken) {
      headers.set("Authorization", `Bearer ${bearerToken}`);
    }
    void fetch(url, {
      method: "POST",
      credentials: "include",
      keepalive: true,
      headers,
    }).catch(() => {});
    return true;
  }

  return false;
}

export async function buildAuthenticatedWsUrl(
  path: string,
  explicitMode?: "loopback" | "password"
): Promise<string> {
  let mode = explicitMode ?? cachedAuthMode;
  if (!mode) {
    const status = await getAuthMode();
    mode = status.mode;
  }

  const loc =
    typeof window !== "undefined" && window.location
      ? window.location
      : ({ protocol: "http:", host: "127.0.0.1:8080" } as Location);
  const wsProto = loc.protocol === "https:" ? "wss:" : "ws:";
  const normalizedPath = path.startsWith("/") ? path : `/${path}`;
  const url = new URL(normalizedPath, `${wsProto}//${loc.host}`);

  if (mode === "password") {
    const { ticket } = await issueWsTicket();
    url.searchParams.set("ticket", ticket);
  }

  return url.toString();
}
