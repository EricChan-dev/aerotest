import type {
  AIConfig,
  AIConfigUpdateRequest,
  AIGenerateCaseRequest,
  AIGenerateCaseResponse,
  AILogDiagnosisRequest,
  AILogDiagnosisResponse,
  AIRunAnalysisResponse,
  AppPackageInfo,
  AuditLogEntry,
  AuthModeResponse,
  AuthUser,
  DeviceApproval,
  DeviceApprovalStatus,
  DeviceSnapshot,
  ExternalMCPConnector,
  FollowerSyncOutcome,
  HarnessEvent,
  HarnessPreset,
  HarnessSession,
  InstalledPluginRecord,
  IOSDDIStatus,
  IOSWDAStatus,
  MCPOutboundProfile,
  PluginManifest,
  PopupWatcherRule,
  Project,
  ProjectBundle,
  QualityConfig,
  QualityPresetName,
  SavedElement,
  SSOConfig,
  SSOProtocol,
  SyncDispatchRequest,
  SyncGroup,
  TestCase,
  TestRun,
  TestStep,
  TestSuite,
  TestSuiteRun,
  UIHierarchyResult,
  UpdateComponent,
  UpdateManifestItem,
  UpdateStatus,
  WatermarkPolicy,
  WebRTCAnswerResponse,
  WebRTCOfferRequest,
  WebViewEvalResult,
  WebViewTarget,
  WorkspaceEntryMode,
  WorkspaceInfo,
  WorkspaceMember,
  WorkspacePlan,
  WorkspaceRole,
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

export const WORKSPACE_HEADER_NAME = "X-AeroTest-Workspace";
export const WORKSPACE_STORAGE_KEY = "aerotest_workspace_id";

function readStoredWorkspaceId(): string {
  if (typeof window === "undefined") {
    return "default";
  }
  try {
    const fromSession = window.sessionStorage
      ?.getItem(WORKSPACE_STORAGE_KEY)
      ?.trim();
    if (fromSession) {
      return fromSession;
    }
    const fromLocal = window.localStorage
      ?.getItem(WORKSPACE_STORAGE_KEY)
      ?.trim();
    if (fromLocal) {
      return fromLocal;
    }
  } catch {
    // Ignore storage security errors
  }
  return "default";
}

let bearerToken: string | null = null;
let cachedAuthMode: "loopback" | "password" | null = null;
let activeWorkspaceId: string = readStoredWorkspaceId();
let detectedClientIp = "";

export function setAccessToken(token: string | null): void {
  bearerToken = token && token.trim().length > 0 ? token.trim() : null;
}

export function getAccessToken(): string | null {
  return bearerToken;
}

export function setCachedAuthMode(mode: "loopback" | "password" | null): void {
  cachedAuthMode = mode;
}

export function setActiveWorkspaceId(
  workspaceId: string | null,
  persist = true
): void {
  const next =
    workspaceId && workspaceId.trim().length > 0
      ? workspaceId.trim()
      : "default";
  activeWorkspaceId = next;
  if (persist && typeof window !== "undefined") {
    try {
      window.sessionStorage?.setItem(WORKSPACE_STORAGE_KEY, next);
      window.localStorage?.setItem(WORKSPACE_STORAGE_KEY, next);
    } catch {
      // Ignore storage write errors
    }
  }
}

export function getActiveWorkspaceId(): string {
  return activeWorkspaceId || "default";
}

export function getDetectedClientIp(): string {
  return detectedClientIp;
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
  if (activeWorkspaceId && !headers.has(WORKSPACE_HEADER_NAME)) {
    headers.set(WORKSPACE_HEADER_NAME, activeWorkspaceId);
  }

  const res = await fetch(path, {
    ...init,
    credentials: init.credentials ?? "include",
    headers,
  });

  const hdrClientIp = res.headers?.get?.("X-AeroTest-Client-IP")?.trim();
  if (hdrClientIp) {
    detectedClientIp = hdrClientIp;
  }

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

export async function fetchDevicePreviewBlob(
  serial: string,
  refresh = false
): Promise<Blob | null> {
  const trimmed = serial.trim();
  if (!trimmed || typeof fetch !== "function") {
    return null;
  }
  const headers = new Headers();
  if (bearerToken) {
    headers.set("Authorization", `Bearer ${bearerToken}`);
  }
  if (activeWorkspaceId) {
    headers.set(WORKSPACE_HEADER_NAME, activeWorkspaceId);
  }
  try {
    const res = await fetch(
      `/api/v1/devices/${encodeURIComponent(trimmed)}/preview${
        refresh ? "?refresh=1" : ""
      }`,
      {
        method: "GET",
        credentials: "include",
        headers,
      }
    );
    if (!res.ok) {
      return null;
    }
    const blob = await res.blob();
    return blob && blob.size > 0 ? blob : null;
  } catch {
    return null;
  }
}

export async function uploadDevicePreview(
  serial: string,
  imageBlob: Blob
): Promise<void> {
  const trimmed = serial.trim();
  if (
    !trimmed ||
    !imageBlob ||
    imageBlob.size <= 0 ||
    typeof fetch !== "function"
  ) {
    return;
  }
  const headers = new Headers();
  headers.set("Content-Type", imageBlob.type || "image/jpeg");
  if (bearerToken) {
    headers.set("Authorization", `Bearer ${bearerToken}`);
  }
  if (activeWorkspaceId) {
    headers.set(WORKSPACE_HEADER_NAME, activeWorkspaceId);
  }
  try {
    await fetch(`/api/v1/devices/${encodeURIComponent(trimmed)}/preview`, {
      method: "POST",
      credentials: "include",
      headers,
      body: imageBlob,
    });
  } catch {
    // Best-effort thumbnail upload; swallow transient errors
  }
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
    if (activeWorkspaceId) {
      headers.set(WORKSPACE_HEADER_NAME, activeWorkspaceId);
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
  } else if (
    activeWorkspaceId &&
    activeWorkspaceId !== "default" &&
    !url.searchParams.has("workspaceId")
  ) {
    url.searchParams.set("workspaceId", activeWorkspaceId);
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
      if (activeWorkspaceId) {
        xhr.setRequestHeader(WORKSPACE_HEADER_NAME, activeWorkspaceId);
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
        reject(new ApiError("应用安装包上传网络连接异常", 0));
      };

      xhr.onabort = () => {
        reject(new ApiError("应用安装包上传已取消", 0));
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

export const installDeviceApp = installApp;

export interface PushDeviceFileResponse {
  ok: boolean;
  fileName: string;
  remotePath: string;
  sizeBytes: number;
}

export async function pushDeviceFile(
  serial: string,
  file: File,
  targetDir?: string,
  onProgress?: (pct: number) => void
): Promise<PushDeviceFileResponse> {
  const url = `/api/v1/devices/${encodeURIComponent(serial)}/files`;
  const formData = new FormData();
  if (targetDir && targetDir.trim().length > 0) {
    formData.append("targetDir", targetDir.trim());
  }
  formData.append("file", file, file.name || "upload.bin");

  onProgress?.(0);

  if (typeof XMLHttpRequest === "function") {
    return await new Promise<PushDeviceFileResponse>((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      xhr.open("POST", url, true);
      xhr.withCredentials = true;
      if (bearerToken) {
        xhr.setRequestHeader("Authorization", `Bearer ${bearerToken}`);
      }
      if (activeWorkspaceId) {
        xhr.setRequestHeader(WORKSPACE_HEADER_NAME, activeWorkspaceId);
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
          resolve({
            ok: Boolean(parsed?.ok ?? true),
            fileName:
              typeof parsed?.fileName === "string"
                ? parsed.fileName
                : file.name,
            remotePath:
              typeof parsed?.remotePath === "string" ? parsed.remotePath : "",
            sizeBytes:
              typeof parsed?.sizeBytes === "number"
                ? parsed.sizeBytes
                : file.size,
          });
          return;
        }
        reject(createApiErrorFromBody(xhr.status, xhr.statusText, parsed));
      };

      xhr.onerror = () => {
        reject(new ApiError("文件直传网络连接异常", 0));
      };

      xhr.onabort = () => {
        reject(new ApiError("文件直传已取消", 0));
      };

      xhr.send(formData);
    });
  }

  const resp = await requestJson<PushDeviceFileResponse>(url, {
    method: "POST",
    body: formData,
  });
  onProgress?.(100);
  return resp;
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
  variables?: Record<string, string>;
  popupWatchers?: PopupWatcherRule[];
}): Promise<Project> {
  return requestJson<Project>("/api/v1/projects", {
    method: "POST",
    body: JSON.stringify(req),
  });
}

export interface UpdateProjectInput {
  name?: string;
  description?: string;
  variables?: Record<string, string>;
  popupWatchers?: PopupWatcherRule[];
  archived?: boolean;
}

export async function updateProject(
  id: string,
  patch: UpdateProjectInput
): Promise<Project> {
  return requestJson<Project>(
    `/api/v1/automation/projects/${encodeURIComponent(id)}`,
    {
      method: "PUT",
      body: JSON.stringify(patch),
    }
  );
}

export async function deleteProject(id: string): Promise<{ ok: boolean }> {
  return requestJson<{ ok: boolean }>(
    `/api/v1/automation/projects/${encodeURIComponent(id)}`,
    {
      method: "DELETE",
    }
  );
}

export async function exportProjectBundle(
  id: string,
  format: "yaml" | "json" = "yaml"
): Promise<string> {
  const headers = new Headers();
  if (bearerToken) {
    headers.set("Authorization", `Bearer ${bearerToken}`);
  }
  if (activeWorkspaceId) {
    headers.set(WORKSPACE_HEADER_NAME, activeWorkspaceId);
  }
  const res = await fetch(
    `/api/v1/automation/projects/${encodeURIComponent(id)}/export?format=${encodeURIComponent(format)}`,
    {
      method: "GET",
      credentials: "include",
      headers,
    }
  );
  const text = await res.text();
  if (!res.ok) {
    throw createApiErrorFromBody(res.status, res.statusText, parseJsonSafe(text));
  }
  return text;
}

export async function importProjectBundle(
  content: string,
  format?: "yaml" | "json",
  projectName?: string
): Promise<ProjectBundle> {
  return requestJson<ProjectBundle>("/api/v1/automation/projects/import", {
    method: "POST",
    body: JSON.stringify({
      content,
      format,
      name: projectName?.trim() || undefined,
    }),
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
  folder?: string;
  priority?: string;
  tags?: string[];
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

export async function cloneTestCase(
  id: string,
  opts?: { name?: string; folder?: string; projectId?: string }
): Promise<TestCase> {
  return requestJson<TestCase>(
    `/api/v1/test-cases/${encodeURIComponent(id)}/clone`,
    {
      method: "POST",
      body: opts ? JSON.stringify(opts) : undefined,
    }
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

// --- v0.2.0: Enterprise Test Suites, Suite Matrix Runs & Standalone HTML Report ---

export interface UpsertTestSuiteInput {
  id?: string;
  projectId?: string;
  name: string;
  description?: string;
  setupCaseId?: string;
  caseIds: string[];
  teardownCaseId?: string;
  webhookToken?: string;
}

export async function listTestSuites(projectId?: string): Promise<TestSuite[]> {
  const qs =
    projectId && projectId.trim().length > 0
      ? `?projectId=${encodeURIComponent(projectId.trim())}`
      : "";
  const resp = await requestJson<{ suites?: TestSuite[] }>(
    `/api/v1/automation/suites${qs}`,
    { method: "GET" }
  );
  return Array.isArray(resp.suites) ? resp.suites : [];
}

export async function createTestSuite(
  input: UpsertTestSuiteInput
): Promise<TestSuite> {
  return requestJson<TestSuite>("/api/v1/automation/suites", {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export async function updateTestSuite(
  id: string,
  input: Partial<UpsertTestSuiteInput>,
  regenerateToken = false
): Promise<TestSuite> {
  const qs = regenerateToken ? "?regenerateToken=true" : "";
  return requestJson<TestSuite>(
    `/api/v1/automation/suites/${encodeURIComponent(id)}${qs}`,
    {
      method: "PUT",
      body: JSON.stringify(input),
    }
  );
}

export async function deleteTestSuite(id: string): Promise<{ ok: boolean }> {
  return requestJson<{ ok: boolean }>(
    `/api/v1/automation/suites/${encodeURIComponent(id)}`,
    { method: "DELETE" }
  );
}

export async function runTestSuite(
  id: string,
  deviceSerials: string[]
): Promise<TestSuiteRun> {
  return requestJson<TestSuiteRun>(
    `/api/v1/automation/suites/${encodeURIComponent(id)}/run`,
    {
      method: "POST",
      body: JSON.stringify({ deviceSerials }),
    }
  );
}

export async function listTestSuiteRuns(params?: {
  projectId?: string;
  suiteId?: string;
  limit?: number;
}): Promise<TestSuiteRun[]> {
  const sp = new URLSearchParams();
  if (params?.projectId?.trim()) {
    sp.set("projectId", params.projectId.trim());
  }
  if (params?.suiteId?.trim()) {
    sp.set("suiteId", params.suiteId.trim());
  }
  if (params?.limit && params.limit > 0) {
    sp.set("limit", String(params.limit));
  }
  const qs = sp.toString();
  const resp = await requestJson<{ suiteRuns?: TestSuiteRun[] }>(
    `/api/v1/automation/suite-runs${qs ? `?${qs}` : ""}`,
    { method: "GET" }
  );
  return Array.isArray(resp.suiteRuns) ? resp.suiteRuns : [];
}

export async function getTestSuiteRun(id: string): Promise<TestSuiteRun> {
  return requestJson<TestSuiteRun>(
    `/api/v1/automation/suite-runs/${encodeURIComponent(id)}`,
    { method: "GET" }
  );
}

export function getSuiteRunHtmlReportUrl(id: string): string {
  const base = `/api/v1/automation/suite-runs/${encodeURIComponent(id)}/report.html`;
  const ws = getActiveWorkspaceId();
  if (ws && ws !== "default") {
    return `${base}?workspaceId=${encodeURIComponent(ws)}`;
  }
  return base;
}

export async function fetchSuiteRunHtmlReport(id: string): Promise<string> {
  const headers = new Headers();
  if (bearerToken) {
    headers.set("Authorization", `Bearer ${bearerToken}`);
  }
  if (activeWorkspaceId) {
    headers.set(WORKSPACE_HEADER_NAME, activeWorkspaceId);
  }
  const res = await fetch(getSuiteRunHtmlReportUrl(id), {
    method: "GET",
    credentials: "include",
    headers,
  });
  const text = await res.text();
  if (!res.ok) {
    throw createApiErrorFromBody(res.status, res.statusText, parseJsonSafe(text));
  }
  return text;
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
  if (activeWorkspaceId) {
    headers.set(WORKSPACE_HEADER_NAME, activeWorkspaceId);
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

// --- Phase 3: AI Suite (Config, Case Generation, Run Analysis, Log Diagnostics) ---

export async function getAIConfig(): Promise<AIConfig> {
  return requestJson<AIConfig>("/api/v1/ai/config", {
    method: "GET",
  });
}

export async function updateAIConfig(
  req: AIConfigUpdateRequest
): Promise<AIConfig> {
  return requestJson<AIConfig>("/api/v1/ai/config", {
    method: "PUT",
    body: JSON.stringify(req),
  });
}

export async function generateAICase(
  req: AIGenerateCaseRequest
): Promise<AIGenerateCaseResponse> {
  return requestJson<AIGenerateCaseResponse>("/api/v1/ai/generate-case", {
    method: "POST",
    body: JSON.stringify(req),
  });
}

export async function analyzeTestRunAI(
  runId: string
): Promise<AIRunAnalysisResponse> {
  return requestJson<AIRunAnalysisResponse>(
    `/api/v1/test-runs/${encodeURIComponent(runId)}/ai-analyze`,
    {
      method: "POST",
    }
  );
}

export async function diagnoseLogsAI(
  req: AILogDiagnosisRequest
): Promise<AILogDiagnosisResponse> {
  return requestJson<AILogDiagnosisResponse>("/api/v1/ai/diagnose-logs", {
    method: "POST",
    body: JSON.stringify(req),
  });
}

// --- Phase 3: Enterprise Multi-Tenant RBAC, SSO, Approvals, Audit, Watermark & Cloud Billing ---

export interface WorkspaceRecordView extends WorkspaceInfo {
  defaultEntryMode?: WorkspaceEntryMode | string;
  usedDeviceSeconds?: number;
  requireBorrowApproval?: boolean;
}

export interface ListWorkspacesResponse {
  workspaces: WorkspaceRecordView[];
  activeWorkspaceId: string;
  role: string;
}

export interface CreateWorkspaceInput {
  id?: string;
  name: string;
  plan?: WorkspacePlan | string;
  maxConcurrentRuns?: number;
  monthlyAiCredits?: number;
  requireBorrowApproval?: boolean;
}

export async function listWorkspaces(): Promise<ListWorkspacesResponse> {
  const resp = await requestJson<{
    workspaces?: WorkspaceRecordView[];
    activeWorkspaceId?: string;
    role?: string;
  }>("/api/v1/ee/workspaces", {
    method: "GET",
  });
  return {
    workspaces: Array.isArray(resp.workspaces) ? resp.workspaces : [],
    activeWorkspaceId: resp.activeWorkspaceId || activeWorkspaceId || "default",
    role: resp.role || "viewer",
  };
}

export async function createWorkspace(
  req: CreateWorkspaceInput
): Promise<WorkspaceRecordView> {
  return requestJson<WorkspaceRecordView>("/api/v1/ee/workspaces", {
    method: "POST",
    body: JSON.stringify(req),
  });
}

export async function listWorkspaceMembers(
  workspaceId: string
): Promise<WorkspaceMember[]> {
  const resp = await requestJson<{ members?: WorkspaceMember[] }>(
    `/api/v1/ee/workspaces/${encodeURIComponent(workspaceId)}/members`,
    { method: "GET" }
  );
  return Array.isArray(resp.members) ? resp.members : [];
}

export interface UpsertWorkspaceMemberInput {
  userId?: string;
  username?: string;
  role: WorkspaceRole;
}

export async function upsertWorkspaceMember(
  workspaceId: string,
  req: UpsertWorkspaceMemberInput
): Promise<WorkspaceMember> {
  return requestJson<WorkspaceMember>(
    `/api/v1/ee/workspaces/${encodeURIComponent(workspaceId)}/members`,
    {
      method: "POST",
      body: JSON.stringify(req),
    }
  );
}

export async function removeWorkspaceMember(
  workspaceId: string,
  userId: string
): Promise<{ ok: boolean }> {
  return requestJson<{ ok: boolean }>(
    `/api/v1/ee/workspaces/${encodeURIComponent(workspaceId)}/members/${encodeURIComponent(userId)}`,
    { method: "DELETE" }
  );
}

export interface SSOConfigView extends SSOConfig {
  clientSecretMasked?: string;
}

export interface SSOConfigUpdateInput {
  enabled: boolean;
  protocol: SSOProtocol | string;
  issuerUrl: string;
  clientId: string;
  clientSecret?: string;
  allowedDomains: string[];
  defaultRole: WorkspaceRole;
}

export async function getSSOConfig(): Promise<SSOConfigView> {
  return requestJson<SSOConfigView>("/api/v1/ee/sso/config", {
    method: "GET",
  });
}

export async function updateSSOConfig(
  req: SSOConfigUpdateInput
): Promise<SSOConfigView> {
  return requestJson<SSOConfigView>("/api/v1/ee/sso/config", {
    method: "PUT",
    body: JSON.stringify(req),
  });
}

export interface SSOLoginInput {
  workspaceId?: string;
  idToken?: string;
  accessToken?: string;
  code?: string;
  redirectUri?: string;
  email?: string;
  username?: string;
  assertion?: string;
  password?: string;
}

export interface SSOLoginResponse {
  token: string;
  user: AuthUser;
  workspaceId: string;
}

export async function ssoLogin(req: SSOLoginInput): Promise<SSOLoginResponse> {
  const resp = await requestJson<SSOLoginResponse>("/api/v1/ee/sso/login", {
    method: "POST",
    body: JSON.stringify(req),
  });
  setAccessToken(resp.token);
  cachedAuthMode = "password";
  if (resp.workspaceId || resp.user?.workspaceId) {
    setActiveWorkspaceId(resp.workspaceId || resp.user.workspaceId);
  }
  return resp;
}

export interface ListApprovalsResponse {
  approvals: DeviceApproval[];
  requireBorrowApproval: boolean;
}

export async function listApprovals(
  status?: string
): Promise<ListApprovalsResponse> {
  const qs =
    status && status.trim().length > 0
      ? `?status=${encodeURIComponent(status.trim())}`
      : "";
  const resp = await requestJson<{
    approvals?: DeviceApproval[];
    requireBorrowApproval?: boolean;
  }>(`/api/v1/ee/approvals${qs}`, {
    method: "GET",
  });
  return {
    approvals: Array.isArray(resp.approvals) ? resp.approvals : [],
    requireBorrowApproval: Boolean(resp.requireBorrowApproval),
  };
}

export interface CreateApprovalInput {
  serial: string;
  durationMinutes: number;
  reason: string;
}

export async function createApproval(
  req: CreateApprovalInput
): Promise<DeviceApproval> {
  return requestJson<DeviceApproval>("/api/v1/ee/approvals", {
    method: "POST",
    body: JSON.stringify(req),
  });
}

export interface ReviewApprovalInput {
  approved?: boolean;
  status?: DeviceApprovalStatus | string;
}

export async function reviewApproval(
  approvalId: string,
  req: ReviewApprovalInput
): Promise<DeviceApproval> {
  return requestJson<DeviceApproval>(
    `/api/v1/ee/approvals/${encodeURIComponent(approvalId)}/review`,
    {
      method: "POST",
      body: JSON.stringify(req),
    }
  );
}

export async function updateApprovalPolicy(
  requireBorrowApproval: boolean
): Promise<{
  ok: boolean;
  workspaceId: string;
  requireBorrowApproval: boolean;
}> {
  return requestJson<{
    ok: boolean;
    workspaceId: string;
    requireBorrowApproval: boolean;
  }>("/api/v1/ee/approvals/policy", {
    method: "PUT",
    body: JSON.stringify({ requireBorrowApproval }),
  });
}

export async function listAuditLogs(opts?: {
  action?: string;
  limit?: number;
}): Promise<AuditLogEntry[]> {
  const params = new URLSearchParams();
  if (opts?.action?.trim()) {
    params.set("action", opts.action.trim());
  }
  if (opts?.limit && opts.limit > 0) {
    params.set("limit", String(opts.limit));
  }
  const qs = params.toString();
  const resp = await requestJson<{ logs?: AuditLogEntry[] }>(
    `/api/v1/ee/audit-logs${qs ? `?${qs}` : ""}`,
    { method: "GET" }
  );
  return Array.isArray(resp.logs) ? resp.logs : [];
}

export async function getWatermarkPolicy(): Promise<WatermarkPolicy> {
  return requestJson<WatermarkPolicy>("/api/v1/ee/watermark", {
    method: "GET",
  });
}

export async function updateWatermarkPolicy(
  req: WatermarkPolicy
): Promise<WatermarkPolicy> {
  return requestJson<WatermarkPolicy>("/api/v1/ee/watermark", {
    method: "PUT",
    body: JSON.stringify(req),
  });
}

export interface BillingUsageResponse extends WorkspaceInfo {
  workspaceId: string;
  remainingAiCredits: number;
  usedDeviceSeconds: number;
  requireBorrowApproval: boolean;
}

export async function getBillingUsage(): Promise<BillingUsageResponse> {
  return requestJson<BillingUsageResponse>("/api/v1/ee/billing/usage", {
    method: "GET",
  });
}

export interface UpdateBillingPlanInput {
  plan?: WorkspacePlan | string;
  maxConcurrentRuns?: number;
  monthlyAiCredits?: number;
  resetUsedCredits?: boolean;
}

export async function updateBillingPlan(
  req: UpdateBillingPlanInput
): Promise<BillingUsageResponse> {
  return requestJson<BillingUsageResponse>("/api/v1/ee/billing/plan", {
    method: "PUT",
    body: JSON.stringify(req),
  });
}

// --- Phase 3: WebRTC P2P / HTTP Signaling ---

export async function negotiateWebRTCOffer(
  sessionId: string,
  offer: WebRTCOfferRequest
): Promise<WebRTCAnswerResponse> {
  return requestJson<WebRTCAnswerResponse>(
    `/api/v1/sessions/${encodeURIComponent(sessionId)}/webrtc/offer`,
    {
      method: "POST",
      body: JSON.stringify(offer),
    }
  );
}

// --- v0.3.0: Workspace Entry Preferences, Agentic Harness, Bidirectional MCP & Plugins ---

export interface UpdateWorkspacePreferencesInput {
  defaultEntryMode?: WorkspaceEntryMode;
  requireBorrowApproval?: boolean;
}

export async function updateWorkspacePreferences(
  workspaceId: string,
  req: UpdateWorkspacePreferencesInput
): Promise<WorkspaceRecordView> {
  return requestJson<WorkspaceRecordView>(
    `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/preferences`,
    {
      method: "PATCH",
      body: JSON.stringify(req),
    }
  );
}

export interface StartHarnessSessionInput {
  projectId?: string;
  primarySerial: string;
  secondarySerials?: string[];
  presetId?: string;
  goal: string;
  maxSteps?: number;
}

export async function listHarnessPresets(): Promise<HarnessPreset[]> {
  const resp = await requestJson<{ presets?: HarnessPreset[] }>(
    "/api/v1/harness/presets",
    { method: "GET" }
  );
  return Array.isArray(resp.presets) ? resp.presets : [];
}

export async function listHarnessSessions(
  limit?: number
): Promise<HarnessSession[]> {
  const qs =
    typeof limit === "number" && limit > 0
      ? `?limit=${encodeURIComponent(String(limit))}`
      : "";
  const resp = await requestJson<{ sessions?: HarnessSession[] }>(
    `/api/v1/harness/sessions${qs}`,
    { method: "GET" }
  );
  return Array.isArray(resp.sessions) ? resp.sessions : [];
}

export async function startHarnessSession(
  req: StartHarnessSessionInput
): Promise<HarnessSession> {
  return requestJson<HarnessSession>("/api/v1/harness/sessions", {
    method: "POST",
    body: JSON.stringify(req),
  });
}

export async function getHarnessSession(
  sessionId: string
): Promise<HarnessSession> {
  return requestJson<HarnessSession>(
    `/api/v1/harness/sessions/${encodeURIComponent(sessionId)}`,
    { method: "GET" }
  );
}

export async function steerHarnessSession(
  sessionId: string,
  instruction: string,
  autoResume = true
): Promise<HarnessSession> {
  return requestJson<HarnessSession>(
    `/api/v1/harness/sessions/${encodeURIComponent(sessionId)}/steer`,
    {
      method: "POST",
      body: JSON.stringify({ instruction, autoResume }),
    }
  );
}

export async function pauseHarnessSession(
  sessionId: string
): Promise<HarnessSession> {
  return requestJson<HarnessSession>(
    `/api/v1/harness/sessions/${encodeURIComponent(sessionId)}/pause`,
    { method: "POST" }
  );
}

export async function resumeHarnessSession(
  sessionId: string
): Promise<HarnessSession> {
  return requestJson<HarnessSession>(
    `/api/v1/harness/sessions/${encodeURIComponent(sessionId)}/resume`,
    { method: "POST" }
  );
}

export async function cancelHarnessSession(
  sessionId: string
): Promise<HarnessSession> {
  return requestJson<HarnessSession>(
    `/api/v1/harness/sessions/${encodeURIComponent(sessionId)}/cancel`,
    { method: "POST" }
  );
}

export async function exportHarnessSessionToCase(
  sessionId: string,
  req?: { projectId?: string; caseName?: string }
): Promise<{ testCase: TestCase; session: HarnessSession }> {
  const resp = await requestJson<
    TestCase | { testCase: TestCase; session?: HarnessSession }
  >(
    `/api/v1/harness/sessions/${encodeURIComponent(sessionId)}/export-case`,
    {
      method: "POST",
      body: JSON.stringify({
        projectId: req?.projectId,
        name: req?.caseName,
      }),
    }
  );
  const testCase = "testCase" in resp ? resp.testCase : resp;
  const session =
    "session" in resp && resp.session
      ? resp.session
      : await getHarnessSession(sessionId);
  return { testCase, session };
}

export function subscribeHarnessEvents(
  sessionId: string,
  handlers: {
    onEvent: (ev: HarnessEvent) => void;
    onError?: (err: unknown) => void;
  }
): () => void {
  const controller = new AbortController();
  const headers = new Headers();
  headers.set("Accept", "text/event-stream");
  if (bearerToken) {
    headers.set("Authorization", `Bearer ${bearerToken}`);
  }
  if (activeWorkspaceId) {
    headers.set(WORKSPACE_HEADER_NAME, activeWorkspaceId);
  }

  const url = `/api/v1/harness/sessions/${encodeURIComponent(sessionId)}/events`;

  void (async () => {
    try {
      const res = await fetch(url, {
        method: "GET",
        credentials: "include",
        headers,
        signal: controller.signal,
      });
      if (!res.ok) {
        const text = await res.text().catch(() => "");
        throw createApiErrorFromBody(
          res.status,
          res.statusText,
          parseJsonSafe(text)
        );
      }
      if (!res.body) {
        return;
      }
      const reader = res.body.getReader();
      const decoder = new TextDecoder("utf-8");
      let buffer = "";

      while (!controller.signal.aborted) {
        const { done, value } = await reader.read();
        if (done) {
          break;
        }
        buffer += decoder.decode(value, { stream: true });
        const lines = buffer.split(/\r?\n/);
        buffer = lines.pop() ?? "";
        for (const line of lines) {
          const trimmed = line.trim();
          if (!trimmed || trimmed.startsWith(":")) {
            continue;
          }
          if (trimmed.startsWith("data:")) {
            const payload = trimmed.slice(5).trim();
            if (!payload) {
              continue;
            }
            try {
              const ev = JSON.parse(payload) as HarnessEvent;
              handlers.onEvent(ev);
            } catch {
              // Ignore malformed SSE payload line
            }
          }
        }
      }
    } catch (err) {
      if (!controller.signal.aborted) {
        handlers.onError?.(err);
      }
    }
  })();

  return () => {
    controller.abort();
  };
}

// --- v0.3.0: Bidirectional MCP ---

export async function getMCPOutboundProfile(): Promise<MCPOutboundProfile> {
  return requestJson<MCPOutboundProfile>("/api/v1/mcp/profile", {
    method: "GET",
  });
}

export async function updateMCPOutboundProfile(
  profile: Partial<MCPOutboundProfile>
): Promise<MCPOutboundProfile> {
  return requestJson<MCPOutboundProfile>("/api/v1/mcp/profile", {
    method: "PUT",
    body: JSON.stringify(profile),
  });
}

export async function listExternalMCPConnectors(): Promise<{
  connectors: ExternalMCPConnector[];
  allowStdio: boolean;
}> {
  const resp = await requestJson<{
    connectors?: ExternalMCPConnector[];
    allowStdio?: boolean;
  }>("/api/v1/mcp/connectors", { method: "GET" });
  return {
    connectors: Array.isArray(resp.connectors) ? resp.connectors : [],
    allowStdio: Boolean(resp.allowStdio),
  };
}

export async function createExternalMCPConnector(
  input: Partial<ExternalMCPConnector>
): Promise<ExternalMCPConnector> {
  return requestJson<ExternalMCPConnector>("/api/v1/mcp/connectors", {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export async function updateExternalMCPConnector(
  id: string,
  input: Partial<ExternalMCPConnector>
): Promise<ExternalMCPConnector> {
  return requestJson<ExternalMCPConnector>(
    `/api/v1/mcp/connectors/${encodeURIComponent(id)}`,
    {
      method: "PUT",
      body: JSON.stringify(input),
    }
  );
}

export async function deleteExternalMCPConnector(id: string): Promise<void> {
  await requestJson<{ ok?: boolean }>(
    `/api/v1/mcp/connectors/${encodeURIComponent(id)}`,
    { method: "DELETE" }
  );
}

export async function syncExternalMCPConnector(
  id: string
): Promise<ExternalMCPConnector> {
  return requestJson<ExternalMCPConnector>(
    `/api/v1/mcp/connectors/${encodeURIComponent(id)}/sync`,
    { method: "POST" }
  );
}

// --- v0.3.0: Zero-Compile Pluggable Plugins ---

export async function listPlugins(): Promise<{
  plugins: InstalledPluginRecord[];
  allowScriptPlugins: boolean;
}> {
  const resp = await requestJson<{
    plugins?: InstalledPluginRecord[];
    allowScriptPlugins?: boolean;
  }>("/api/v1/plugins", { method: "GET" });
  return {
    plugins: Array.isArray(resp.plugins) ? resp.plugins : [],
    allowScriptPlugins: Boolean(resp.allowScriptPlugins),
  };
}

export async function installPluginManifest(
  manifestTextOrObj: string | PluginManifest
): Promise<InstalledPluginRecord> {
  const body =
    typeof manifestTextOrObj === "string"
      ? JSON.stringify({ manifest: manifestTextOrObj })
      : JSON.stringify(manifestTextOrObj);
  return requestJson<InstalledPluginRecord>("/api/v1/plugins", {
    method: "POST",
    body,
  });
}

export async function setPluginEnabled(
  pluginId: string,
  enabled: boolean
): Promise<InstalledPluginRecord> {
  return requestJson<InstalledPluginRecord>(
    `/api/v1/plugins/${encodeURIComponent(pluginId)}`,
    {
      method: "PATCH",
      body: JSON.stringify({ enabled }),
    }
  );
}

export async function uninstallPlugin(pluginId: string): Promise<void> {
  await requestJson<{ ok?: boolean }>(
    `/api/v1/plugins/${encodeURIComponent(pluginId)}`,
    { method: "DELETE" }
  );
}

export async function reloadDiskPlugins(): Promise<{
  plugins: InstalledPluginRecord[];
  allowScriptPlugins: boolean;
}> {
  const resp = await requestJson<{
    plugins?: InstalledPluginRecord[];
    allowScriptPlugins?: boolean;
  }>("/api/v1/plugins/reload", { method: "POST" });
  return {
    plugins: Array.isArray(resp.plugins) ? resp.plugins : [],
    allowScriptPlugins: Boolean(resp.allowScriptPlugins),
  };
}

export async function testPluginTool(
  pluginId: string,
  toolName: string,
  args: Record<string, unknown>
): Promise<{ output: string }> {
  const resp = await requestJson<{ output?: string }>(
    `/api/v1/plugins/${encodeURIComponent(pluginId)}/test-tool`,
    {
      method: "POST",
      body: JSON.stringify({ toolName, arguments: args }),
    }
  );
  return {
    output: typeof resp.output === "string" ? resp.output : "",
  };
}
