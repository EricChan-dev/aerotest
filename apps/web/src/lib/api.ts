import type {
  AppPackageInfo,
  AuthModeResponse,
  AuthUser,
  DeviceSnapshot,
  FollowerSyncOutcome,
  IOSDDIStatus,
  IOSWDAStatus,
  Project,
  QualityConfig,
  QualityPresetName,
  SavedElement,
  SyncDispatchRequest,
  SyncGroup,
  TestCase,
  TestRun,
  TestStep,
  UIHierarchyResult,
  UpdateComponent,
  UpdateManifestItem,
  UpdateStatus,
  WebViewEvalResult,
  WebViewTarget,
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

function parseJsonSafe(text: string): Record<string, unknown> | null {
  if (text.length === 0) {
    return null;
  }
  try {
    return JSON.parse(text) as Record<string, unknown>;
  } catch {
    return null;
  }
}

function createApiErrorFromBody(
  status: number,
  statusText: string,
  parsed: Record<string, unknown> | null
): ApiError {
  const errMsg =
    (typeof parsed?.error === "string" && parsed.error.trim().length > 0
      ? parsed.error
      : null) ?? `HTTP ${status} ${statusText || "Request Failed"}`;
  return new ApiError(errMsg, status, {
    code: typeof parsed?.code === "string" ? parsed.code : undefined,
    ownerUserId:
      typeof parsed?.ownerUserId === "string" ? parsed.ownerUserId : undefined,
    ownerName:
      typeof parsed?.ownerName === "string" ? parsed.ownerName : undefined,
    serial: typeof parsed?.serial === "string" ? parsed.serial : undefined,
  });
}

async function requestJson<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  const isFormData =
    typeof FormData !== "undefined" && init.body instanceof FormData;
  if (init.body !== undefined && !isFormData && !headers.has("Content-Type")) {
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
  const parsed = parseJsonSafe(text);

  if (!res.ok) {
    throw createApiErrorFromBody(res.status, res.statusText, parsed);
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

export async function listApps(
  serial: string,
  includeSystem = false
): Promise<AppPackageInfo[]> {
  const qs = includeSystem ? "?includeSystem=true" : "?includeSystem=false";
  const resp = await requestJson<{ apps?: AppPackageInfo[] }>(
    `/api/v1/devices/${encodeURIComponent(serial)}/apps${qs}`,
    { method: "GET" }
  );
  return Array.isArray(resp.apps) ? resp.apps : [];
}

export async function installApp(
  serial: string,
  file: File,
  onProgress?: (pct: number) => void
): Promise<void> {
  const url = `/api/v1/devices/${encodeURIComponent(serial)}/apps/install`;
  const formData = new FormData();
  formData.append("file", file, file.name || "upload.apk");

  onProgress?.(0);

  if (typeof XMLHttpRequest === "function") {
    await new Promise<void>((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      xhr.open("POST", url, true);
      xhr.withCredentials = true;
      if (bearerToken) {
        xhr.setRequestHeader("Authorization", `Bearer ${bearerToken}`);
      }

      if (xhr.upload && onProgress) {
        xhr.upload.onprogress = (ev: ProgressEvent) => {
          if (ev.lengthComputable && ev.total > 0) {
            const pct = Math.min(
              98,
              Math.max(0, Math.round((ev.loaded / ev.total) * 100))
            );
            onProgress(pct);
          }
        };
      }

      xhr.onload = () => {
        const parsed = parseJsonSafe(xhr.responseText || "");
        if (xhr.status >= 200 && xhr.status < 300) {
          onProgress?.(100);
          resolve();
          return;
        }
        reject(createApiErrorFromBody(xhr.status, xhr.statusText, parsed));
      };

      xhr.onerror = () => {
        reject(new ApiError("APK 上传网络连接异常", 0));
      };

      xhr.onabort = () => {
        reject(new ApiError("APK 上传已取消", 0));
      };

      xhr.send(formData);
    });
    return;
  }

  await requestJson<{ ok: boolean }>(url, {
    method: "POST",
    body: formData,
  });
  onProgress?.(100);
}

export async function launchApp(serial: string, pkg: string): Promise<void> {
  await requestJson<{ ok: boolean }>(
    `/api/v1/devices/${encodeURIComponent(serial)}/apps/${encodeURIComponent(pkg)}/launch`,
    { method: "POST" }
  );
}

export async function stopApp(serial: string, pkg: string): Promise<void> {
  await requestJson<{ ok: boolean }>(
    `/api/v1/devices/${encodeURIComponent(serial)}/apps/${encodeURIComponent(pkg)}/stop`,
    { method: "POST" }
  );
}

export async function uninstallApp(serial: string, pkg: string): Promise<void> {
  await requestJson<{ ok: boolean }>(
    `/api/v1/devices/${encodeURIComponent(serial)}/apps/${encodeURIComponent(pkg)}`,
    { method: "DELETE" }
  );
}

export async function fetchUIHierarchy(
  serial: string
): Promise<UIHierarchyResult> {
  return requestJson<UIHierarchyResult>(
    `/api/v1/devices/${encodeURIComponent(serial)}/ui-hierarchy`,
    { method: "GET" }
  );
}

export async function clearLogcat(serial: string): Promise<void> {
  await requestJson<{ ok: boolean }>(
    `/api/v1/devices/${encodeURIComponent(serial)}/logcat/clear`,
    { method: "POST" }
  );
}

export async function buildDeviceLogcatWsUrl(
  serial: string,
  filterSpec?: string,
  explicitMode?: "loopback" | "password"
): Promise<string> {
  const basePath = `/api/v1/devices/${encodeURIComponent(serial)}/logcat`;
  const trimmed = filterSpec?.trim();
  const path = trimmed
    ? `${basePath}?filterSpec=${encodeURIComponent(trimmed)}`
    : basePath;
  return buildAuthenticatedWsUrl(path, explicitMode);
}

export async function buildDeviceShellWsUrl(
  serial: string,
  explicitMode?: "loopback" | "password"
): Promise<string> {
  return buildAuthenticatedWsUrl(
    `/api/v1/devices/${encodeURIComponent(serial)}/shell`,
    explicitMode
  );
}

// --- Phase 2: WebView CDP / WebKit Inspector & iOS WDA/DDI ---

export async function listWebViews(serial: string): Promise<WebViewTarget[]> {
  const resp = await requestJson<{ targets?: WebViewTarget[] }>(
    `/api/v1/devices/${encodeURIComponent(serial)}/webviews`,
    { method: "GET" }
  );
  return Array.isArray(resp.targets) ? resp.targets : [];
}

export interface EvalWebViewRequest {
  socketName?: string;
  targetId: string;
  expression: string;
}

export async function evalWebView(
  serial: string,
  req: EvalWebViewRequest
): Promise<WebViewEvalResult> {
  return requestJson<WebViewEvalResult>(
    `/api/v1/devices/${encodeURIComponent(serial)}/webviews/eval`,
    {
      method: "POST",
      body: JSON.stringify(req),
    }
  );
}

export async function buildWebViewCdpWsUrl(
  serial: string,
  socketName: string,
  targetId: string,
  explicitMode?: "loopback" | "password"
): Promise<string> {
  const qs = new URLSearchParams();
  if (socketName.trim()) {
    qs.set("socket", socketName.trim());
  }
  qs.set("targetId", targetId.trim());
  const path = `/api/v1/devices/${encodeURIComponent(serial)}/webview/cdp?${qs.toString()}`;
  return buildAuthenticatedWsUrl(path, explicitMode);
}

export interface ConfigureIOSWDARequest {
  wdaUrl?: string;
  mjpegPort?: number;
}

export async function configureIOSWDA(
  serial: string,
  req?: ConfigureIOSWDARequest
): Promise<IOSWDAStatus> {
  return requestJson<IOSWDAStatus>(
    `/api/v1/devices/${encodeURIComponent(serial)}/ios/wda`,
    {
      method: "POST",
      body: req !== undefined ? JSON.stringify(req) : undefined,
    }
  );
}

export async function getIOSDDIStatus(serial: string): Promise<IOSDDIStatus> {
  return requestJson<IOSDDIStatus>(
    `/api/v1/devices/${encodeURIComponent(serial)}/ios/ddi`,
    { method: "GET" }
  );
}

export async function ensureIOSDDI(
  serial: string,
  req: { downloadUrl: string; sha256: string }
): Promise<IOSDDIStatus> {
  return requestJson<IOSDDIStatus>(
    `/api/v1/devices/${encodeURIComponent(serial)}/ios/ddi`,
    {
      method: "POST",
      body: JSON.stringify(req),
    }
  );
}

// --- Phase 2: Projects, Element Library, Test Cases & Test Runs ---

export async function listProjects(): Promise<Project[]> {
  const resp = await requestJson<{ projects?: Project[] }>("/api/v1/projects", {
    method: "GET",
  });
  return Array.isArray(resp.projects) ? resp.projects : [];
}

export async function createProject(req: {
  id?: string;
  name: string;
  description?: string;
}): Promise<Project> {
  return requestJson<Project>("/api/v1/projects", {
    method: "POST",
    body: JSON.stringify(req),
  });
}

export async function listElements(projectId?: string): Promise<SavedElement[]> {
  const qs =
    projectId && projectId.trim().length > 0
      ? `?projectId=${encodeURIComponent(projectId.trim())}`
      : "";
  const resp = await requestJson<{ elements?: SavedElement[] }>(
    `/api/v1/elements${qs}`,
    { method: "GET" }
  );
  return Array.isArray(resp.elements) ? resp.elements : [];
}

export async function saveElement(
  req: Partial<SavedElement> & { name: string }
): Promise<SavedElement> {
  return requestJson<SavedElement>("/api/v1/elements", {
    method: "POST",
    body: JSON.stringify(req),
  });
}

export async function deleteElement(id: string): Promise<{ ok: boolean }> {
  return requestJson<{ ok: boolean }>(
    `/api/v1/elements/${encodeURIComponent(id)}`,
    { method: "DELETE" }
  );
}

export async function listTestCases(projectId?: string): Promise<TestCase[]> {
  const qs =
    projectId && projectId.trim().length > 0
      ? `?projectId=${encodeURIComponent(projectId.trim())}`
      : "";
  const resp = await requestJson<{ testCases?: TestCase[] }>(
    `/api/v1/test-cases${qs}`,
    { method: "GET" }
  );
  return Array.isArray(resp.testCases) ? resp.testCases : [];
}

export async function getTestCase(id: string): Promise<TestCase> {
  return requestJson<TestCase>(`/api/v1/test-cases/${encodeURIComponent(id)}`, {
    method: "GET",
  });
}

export interface UpsertTestCaseInput {
  id?: string;
  projectId?: string;
  name: string;
  description?: string;
  platform?: string;
  steps: TestStep[];
}

export async function createTestCase(
  req: UpsertTestCaseInput
): Promise<TestCase> {
  return requestJson<TestCase>("/api/v1/test-cases", {
    method: "POST",
    body: JSON.stringify(req),
  });
}

export async function updateTestCase(
  id: string,
  req: UpsertTestCaseInput
): Promise<TestCase> {
  return requestJson<TestCase>(`/api/v1/test-cases/${encodeURIComponent(id)}`, {
    method: "PUT",
    body: JSON.stringify(req),
  });
}

export async function deleteTestCase(id: string): Promise<{ ok: boolean }> {
  return requestJson<{ ok: boolean }>(
    `/api/v1/test-cases/${encodeURIComponent(id)}`,
    { method: "DELETE" }
  );
}

export async function runTestCase(
  id: string,
  serials: string[]
): Promise<TestRun[]> {
  const resp = await requestJson<{ runs?: TestRun[] }>(
    `/api/v1/test-cases/${encodeURIComponent(id)}/run`,
    {
      method: "POST",
      body: JSON.stringify({ serials }),
    }
  );
  return Array.isArray(resp.runs) ? resp.runs : [];
}

export async function listTestRuns(opts?: {
  caseId?: string;
  limit?: number;
}): Promise<TestRun[]> {
  const params = new URLSearchParams();
  if (opts?.caseId?.trim()) {
    params.set("caseId", opts.caseId.trim());
  }
  if (opts?.limit && opts.limit > 0) {
    params.set("limit", String(opts.limit));
  }
  const qs = params.toString();
  const resp = await requestJson<{ runs?: TestRun[] }>(
    `/api/v1/test-runs${qs ? `?${qs}` : ""}`,
    { method: "GET" }
  );
  return Array.isArray(resp.runs) ? resp.runs : [];
}

export async function getTestRun(id: string): Promise<TestRun> {
  return requestJson<TestRun>(`/api/v1/test-runs/${encodeURIComponent(id)}`, {
    method: "GET",
  });
}

// --- Phase 2: 1-to-N Element-Semantic Multi-Device Sync ---

export async function listSyncGroups(): Promise<SyncGroup[]> {
  const resp = await requestJson<{ groups?: SyncGroup[] }>(
    "/api/v1/sync-groups",
    { method: "GET" }
  );
  return Array.isArray(resp.groups) ? resp.groups : [];
}

export async function createSyncGroup(req: {
  masterSerial: string;
  followerSerials: string[];
  coordinateFallback: boolean;
}): Promise<SyncGroup> {
  return requestJson<SyncGroup>("/api/v1/sync-groups", {
    method: "POST",
    body: JSON.stringify(req),
  });
}

export async function deleteSyncGroup(id: string): Promise<{ ok: boolean }> {
  return requestJson<{ ok: boolean }>(
    `/api/v1/sync-groups/${encodeURIComponent(id)}`,
    { method: "DELETE" }
  );
}

export async function dispatchSyncAction(
  groupId: string,
  req: SyncDispatchRequest
): Promise<FollowerSyncOutcome[]> {
  const resp = await requestJson<{ outcomes?: FollowerSyncOutcome[] }>(
    `/api/v1/sync-groups/${encodeURIComponent(groupId)}/dispatch`,
    {
      method: "POST",
      body: JSON.stringify(req),
    }
  );
  return Array.isArray(resp.outcomes) ? resp.outcomes : [];
}

// --- Phase 2: System Hot Updater & Desensitized Diagnostic Bundle ---

export async function getUpdateStatus(): Promise<UpdateStatus> {
  return requestJson<UpdateStatus>("/api/v1/system/update/status", {
    method: "GET",
  });
}

export interface CheckUpdatesResponse {
  items: UpdateManifestItem[];
  status: UpdateStatus;
}

export async function checkUpdates(): Promise<CheckUpdatesResponse> {
  const resp = await requestJson<{
    items?: UpdateManifestItem[];
    status: UpdateStatus;
  }>("/api/v1/system/update/check", {
    method: "POST",
  });
  return {
    items: Array.isArray(resp.items) ? resp.items : [],
    status: resp.status,
  };
}

export async function applyUpdate(req: {
  component: UpdateComponent | string;
  version?: string;
  downloadUrl?: string;
  sha256?: string;
}): Promise<UpdateStatus> {
  return requestJson<UpdateStatus>("/api/v1/system/update/apply", {
    method: "POST",
    body: JSON.stringify(req),
  });
}

export function getDiagnosticsBundleUrl(): string {
  return "/api/v1/diagnostics/bundle.zip";
}

export async function downloadDiagnosticsBundle(): Promise<Blob> {
  const headers = new Headers();
  if (bearerToken) {
    headers.set("Authorization", `Bearer ${bearerToken}`);
  }
  const res = await fetch(getDiagnosticsBundleUrl(), {
    method: "GET",
    credentials: "include",
    headers,
  });
  if (!res.ok) {
    const text = await res.text();
    throw createApiErrorFromBody(res.status, res.statusText, parseJsonSafe(text));
  }
  const blob = await res.blob();

  if (
    typeof document !== "undefined" &&
    typeof URL !== "undefined" &&
    typeof URL.createObjectURL === "function"
  ) {
    const objUrl = URL.createObjectURL(blob);
    try {
      const anchor = document.createElement("a");
      anchor.href = objUrl;
      anchor.download = `aerotest-diagnostics-${Math.floor(Date.now() / 1000)}.zip`;
      anchor.style.display = "none";
      document.body.appendChild(anchor);
      anchor.click();
      anchor.remove();
    } finally {
      if (typeof URL.revokeObjectURL === "function") {
        URL.revokeObjectURL(objUrl);
      }
    }
  }

  return blob;
}
