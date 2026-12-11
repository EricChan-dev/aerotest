export type DeviceState = "OFFLINE" | "IDLE" | "BUSY";

export type DevicePlatform = "android" | "ios" | "harmonyos";
export type DeviceConnectionType = "usb" | "wifi";
export type DeviceHealthAlert = "" | "high_temp" | "prolonged_full_charge";

export interface LeaseInfo {
  sessionId: string;
  leaseId: string;
  ownerUserId: string;
  ownerName: string;
  acquiredAt: number;
  lastActiveAt: number;
}

export interface DeviceSnapshot {
  serial: string;
  workspaceId: string;
  agentId: string;
  alias: string;
  platform?: DevicePlatform;
  connectionType?: DeviceConnectionType;
  wdaUrl?: string;
  brand: string;
  model: string;
  androidVersion: string;
  osVersion?: string;
  sdkInt: number;
  abi: string;
  width: number;
  height: number;
  battery: number;
  batteryTempC?: number;
  fullChargeSince?: number;
  healthAlert?: DeviceHealthAlert | string;
  flagSecure?: boolean;
  humanTakeoverReason?: string;
  humanTakeoverAt?: number;
  touchFallback?: boolean;
  state: DeviceState;
  lease?: LeaseInfo;
  lastOnlineAt: number;
}

export function effectiveDevicePlatform(
  d: Pick<DeviceSnapshot, "platform" | "brand">
): DevicePlatform {
  const p = (d.platform ?? "").trim().toLowerCase();
  if (p === "harmonyos") {
    return "harmonyos";
  }
  if (p === "ios") {
    return "ios";
  }
  if (p === "android") {
    return "android";
  }
  if ((d.brand ?? "").trim().toLowerCase() === "apple") {
    return "ios";
  }
  return "android";
}

export function isHarmonyOSDevice(
  d: Pick<DeviceSnapshot, "platform" | "brand" | "osVersion">
): boolean {
  return (
    effectiveDevicePlatform(d) === "harmonyos" ||
    (d.osVersion ?? "").toLowerCase().includes("harmonyos")
  );
}

export type QualityPresetName = "fluent" | "hd" | "original";

export interface QualityConfig {
  maxSize: number;
  bitRate: number;
  maxFps: number;
}

export const QUALITY_PRESETS: Record<QualityPresetName, QualityConfig> = {
  fluent: { maxSize: 544, bitRate: 1_500_000, maxFps: 30 },
  hd: { maxSize: 720, bitRate: 3_000_000, maxFps: 60 },
  original: { maxSize: 1088, bitRate: 6_000_000, maxFps: 60 },
};

export interface AuthUser {
  id: string;
  name: string;
  role: string;
  workspaceId: string;
}

export interface AuthModeResponse {
  mode: "loopback" | "password";
  setupRequired?: boolean;
  authenticated: boolean;
  user?: AuthUser;
}

export type HubEventType = "devices.snapshot" | "device.updated" | "device.offline";

export interface HubEvent {
  type: HubEventType;
  ts: number;
  devices?: DeviceSnapshot[];
  device?: DeviceSnapshot;
  serial?: string;
}

export const PROTOCOL_VERSION = 1;
export const FRAME_HEADER_SIZE = 12;

export enum FrameType {
  VideoConfig = 0x01,
  VideoKeyframe = 0x02,
  VideoPFrame = 0x03,
  ScreenMeta = 0x04,
  ClipboardEvent = 0x05,
  Pong = 0x06,
  VideoJpeg = 0x07,
  AudioConfig = 0x08,
  AudioPacket = 0x09,

  TouchEvent = 0x10,
  ScrollEvent = 0x11,
  KeyEvent = 0x12,
  TextInject = 0x13,
  SetClipboard = 0x14,
  SetQuality = 0x15,
  Ping = 0x16,
  DeviceCommand = 0x17,
}

export const AUDIO_CODEC_PCM_S16LE = 1;
export const AUDIO_CODEC_OPUS = 2;

export enum AudioCodec {
  PCMS16LE = 1,
  Opus = 2,
}

export interface AudioConfig {
  sampleRate: number;
  channels: number;
  codec: number;
}

export enum TouchAction {
  Down = 0,
  Up = 1,
  Move = 2,
  Cancel = 3,
}

export enum KeyAction {
  Down = 0,
  Up = 1,
  Click = 2,
}

export enum DeviceCommandType {
  Rotate = 1,
  ScreenPowerOff = 2,
  ScreenPowerOn = 3,
  ExpandNotifications = 4,
  VolumeUp = 5,
  VolumeDown = 6,
  VolumeMute = 7,
}

export enum AndroidKeyCode {
  Home = 3,
  Back = 4,
  VolumeUp = 24,
  VolumeDown = 25,
  Power = 26,
  Enter = 66,
  Backspace = 67,
  VolumeMute = 164,
  AppSwitch = 187,
  Wakeup = 224,
}

export interface FrameHeader {
  version: number;
  type: FrameType;
  flags: number;
  timestampUs: number;
}

export interface ScreenMeta {
  rotation: number;
  codedWidth: number;
  codedHeight: number;
  physicalWidth: number;
  physicalHeight: number;
}

export interface TouchEventPayload {
  action: TouchAction;
  pointerId: number;
  x: number;
  y: number;
  screenWidth: number;
  screenHeight: number;
  pressure: number;
}

export interface ScrollEventPayload {
  x: number;
  y: number;
  screenWidth: number;
  screenHeight: number;
  hScroll: number;
  vScroll: number;
}

export interface KeyEventPayload {
  action: KeyAction;
  keyCode: number;
  metaState?: number;
}

export interface AppPackageInfo {
  packageName: string;
  versionName?: string;
  isSystem: boolean;
  isRunning: boolean;
}

export interface UIBounds {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

export interface UILocators {
  byId?: string;
  byAccessibilityId?: string;
  byText?: string;
  xpath: string;
  semanticFingerprint: string;
}

export interface UINode {
  id: string;
  index: number;
  className: string;
  packageName: string;
  resourceId: string;
  text: string;
  contentDesc: string;
  checkable: boolean;
  checked: boolean;
  clickable: boolean;
  enabled: boolean;
  focusable: boolean;
  scrollable: boolean;
  selected: boolean;
  bounds: UIBounds;
  locators: UILocators;
  children?: UINode[];
}

export type UIDumpSource = "uiautomator" | "dumpsys_activity" | "wda" | "harmony_uitest";

export interface FilePushPayload {
  serial: string;
  fileName: string;
  targetDir?: string;
  localPath?: string;
  dataBase64?: string;
  transferId?: string;
}

export interface FilePushResult {
  remotePath: string;
  sizeBytes: number;
}

export interface UIHierarchyResult {
  serial: string;
  windowTitle?: string;
  width: number;
  height: number;
  dumpSource: UIDumpSource;
  capturedAt: number;
  root: UINode;
}

export interface WebViewTarget {
  id: string;
  socketName: string;
  packageName?: string;
  type: string;
  title: string;
  url: string;
  devtoolsFrontendUrl?: string;
  webSocketDebuggerUrl?: string;
  inspectable: boolean;
}

export interface WebViewEvalResult {
  result: string;
  type?: string;
  isError: boolean;
}

export interface IOSWDAStatus {
  serial: string;
  wdaUrl: string;
  mjpegPort: number;
  reachable: boolean;
  sessionId?: string;
  osVersion?: string;
  message?: string;
}

export interface IOSDDIStatus {
  serial: string;
  productVersion: string;
  ready: boolean;
  source?: string;
  path?: string;
  coreDevice?: boolean;
  message?: string;
}

export type LocatorStrategy =
  | "id"
  | "accessibilityId"
  | "text"
  | "xpath"
  | "semantic"
  | "coordinates";

export interface SemanticTarget {
  packageName?: string;
  resourceId?: string;
  resourceIdTail?: string;
  text?: string;
  contentDesc?: string;
  className?: string;
  semanticFingerprint?: string;
  normX?: number;
  normY?: number;
}

export interface SavedElement {
  id: string;
  workspaceId: string;
  projectId: string;
  name: string;
  platform: string;
  strategy: LocatorStrategy;
  selector: string;
  semantic: SemanticTarget;
  createdAt: number;
  updatedAt: number;
}

export type StepType =
  | "tap"
  | "doubleTap"
  | "longPress"
  | "swipe"
  | "inputText"
  | "clearText"
  | "keyEvent"
  | "launchApp"
  | "stopApp"
  | "waitMs"
  | "assertExists"
  | "assertTextContains"
  | "screenshot"
  | "extractText"
  | "ifExistsTap"
  | "includeCase";

export type StepErrorPolicy = "abort" | "continue";

export interface TestStep {
  id: string;
  order: number;
  name: string;
  type: StepType;
  strategy?: LocatorStrategy;
  selector?: string;
  elementId?: string;
  target?: SemanticTarget;
  text?: string;
  keyCode?: number;
  packageName?: string;
  durationMs?: number;
  endNormX?: number;
  endNormY?: number;
  timeoutMs?: number;
  onError?: StepErrorPolicy;
  saveAs?: string;
  extractPattern?: string;
  refCaseId?: string;
}

export interface TestCase {
  id: string;
  workspaceId: string;
  projectId: string;
  name: string;
  description: string;
  platform: string;
  folder?: string;
  priority?: string;
  tags?: string[];
  steps: TestStep[];
  createdAt: number;
  updatedAt: number;
}

export const DEFAULT_PROJECT_ID = "proj_default";
export const DEFAULT_PROJECT_NAME = "默认测试项目";

export interface PopupWatcherRule {
  id: string;
  name: string;
  matchText: string;
  action?: string;
  enabled: boolean;
}

export interface Project {
  id: string;
  workspaceId: string;
  name: string;
  description: string;
  variables?: Record<string, string>;
  popupWatchers?: PopupWatcherRule[];
  archived?: boolean;
  createdAt: number;
  updatedAt?: number;
}

export type StepRunStatus = "PASS" | "FAIL" | "HEALED" | "SKIPPED";

export interface StepRunResult {
  stepId: string;
  order: number;
  name: string;
  type: StepType;
  status: StepRunStatus;
  matchedBy?: string;
  resolvedBounds?: UIBounds;
  healingReason?: string;
  error?: string;
  screenshotBase64?: string;
  extractedVar?: string;
  extractedValue?: string;
  dismissedPopups?: string[];
  durationMs: number;
}

export type TestRunStatus = "RUNNING" | "PASSED" | "FAILED";

export interface TestSuite {
  id: string;
  workspaceId: string;
  projectId: string;
  name: string;
  description: string;
  setupCaseId?: string;
  caseIds: string[];
  teardownCaseId?: string;
  webhookToken?: string;
  createdAt: number;
  updatedAt: number;
}

export interface TestSuiteRun {
  id: string;
  workspaceId: string;
  projectId: string;
  suiteId: string;
  suiteName: string;
  triggerSource: string;
  deviceSerials: string[];
  status: TestRunStatus;
  totalRuns: number;
  passedRuns: number;
  failedRuns: number;
  healedSteps: number;
  runIds: string[];
  startedAt: number;
  finishedAt: number;
}

export interface ProjectBundle {
  version: string;
  exportedAt: number;
  project: Project;
  elements: SavedElement[];
  cases: TestCase[];
  suites: TestSuite[];
}

export interface TestRun {
  id: string;
  workspaceId: string;
  projectId: string;
  caseId: string;
  caseName: string;
  deviceSerial: string;
  deviceModel: string;
  status: TestRunStatus;
  totalSteps: number;
  passedSteps: number;
  failedSteps: number;
  healedSteps: number;
  steps: StepRunResult[];
  aiSummary?: string;
  startedAt: number;
  finishedAt: number;
}

export type AutomationActionType =
  | "tap"
  | "doubleTap"
  | "longPress"
  | "swipe"
  | "inputText"
  | "clearText"
  | "keyEvent"
  | "screenshot";

export interface AutomationActionPayload {
  serial: string;
  action: AutomationActionType;
  x?: number;
  y?: number;
  endX?: number;
  endY?: number;
  durationMs?: number;
  keyCode?: number;
  text?: string;
}

export interface AutomationActionResult {
  screenshotBase64?: string;
}

export interface SyncGroup {
  id: string;
  workspaceId: string;
  ownerUserId: string;
  masterSerial: string;
  followerSerials: string[];
  coordinateFallback: boolean;
  createdAt: number;
}

export type SyncDispatchAction =
  | "tap"
  | "longPress"
  | "swipe"
  | "inputText"
  | "keyEvent";

export interface SyncDispatchRequest {
  action: SyncDispatchAction;
  target?: SemanticTarget;
  normX?: number;
  normY?: number;
  endNormX?: number;
  endNormY?: number;
  durationMs?: number;
  text?: string;
  keyCode?: number;
}

export type FollowerMatchedBy =
  | "resourceId"
  | "resourceIdTail"
  | "text"
  | "contentDesc"
  | "semantic"
  | "coordinateFallback"
  | "directAction"
  | "notFound";

export interface FollowerSyncOutcome {
  serial: string;
  ok: boolean;
  matchedBy: FollowerMatchedBy;
  matchedNode?: string;
  clickedX?: number;
  clickedY?: number;
  latencyMs: number;
  error?: string;
}

export type UpdateComponent = "web" | "agent" | "scrcpy-server";

export interface UpdateManifestItem {
  component: UpdateComponent;
  version: string;
  downloadUrl: string;
  sha256: string;
  releaseNotes?: string;
}

export type UpdateState =
  | "idle"
  | "checking"
  | "downloading"
  | "verifying"
  | "ready"
  | "failed";

export interface UpdateStatus {
  state: UpdateState;
  component?: UpdateComponent | string;
  version?: string;
  progressPct: number;
  message?: string;
  updatedAt: number;
}

// --- Phase 3: AI Suite Types ---

export type AIProviderType =
  | "openai"
  | "deepseek"
  | "qwen"
  | "gemini"
  | "custom";

export const AI_CLEAR_API_KEY_SENTINEL = "__CLEAR__";

export interface AIConfig {
  workspaceId: string;
  provider: AIProviderType;
  baseUrl: string;
  model: string;
  visionModel: string;
  apiKeyMasked: string;
  hasApiKey: boolean;
  enableSelfHealing: boolean;
  updatedAt: number;
}

export interface AIConfigUpdateRequest {
  provider: AIProviderType;
  baseUrl: string;
  model: string;
  visionModel?: string;
  apiKey?: string;
  enableSelfHealing: boolean;
}

export interface AIGenerateCaseRequest {
  projectId?: string;
  name?: string;
  prompt: string;
  platform?: string;
  serial?: string;
}

export type AICaseEngineUsed = "llm" | "heuristic_dom";

export interface AIGenerateCaseResponse {
  testCase: TestCase;
  engineUsed: AICaseEngineUsed | string;
  notes: string;
}

export type AILogSource = "logcat" | "sidecar" | "server" | "test_run";
export type AILogSeverity = "info" | "warning" | "critical";
export type AILogEngineUsed = "llm" | "heuristic_rules";

export interface AILogDiagnosisRequest {
  source: AILogSource | string;
  deviceModel?: string;
  logs: string;
}

export interface AILogDiagnosisResponse {
  summary: string;
  rootCause: string;
  severity: AILogSeverity | string;
  category: string;
  recommendations: string[];
  engineUsed: AILogEngineUsed | string;
  analyzedAt: number;
}

export interface AIRunAnalysisResponse {
  runId: string;
  summary: string;
  rootCause: string;
  recommendations: string[];
  engineUsed: string;
}

// --- Phase 3: Enterprise Multi-Tenant RBAC, SSO, Approval, Audit, Watermark & Cloud Billing / WebRTC Types ---

export type WorkspacePlan = "community" | "cloud_pro" | "enterprise";

export interface WorkspaceInfo {
  id: string;
  name: string;
  plan: WorkspacePlan | string;
  defaultEntryMode?: WorkspaceEntryMode | string;
  maxConcurrentRuns: number;
  monthlyAiCredits: number;
  usedAiCredits: number;
  usedDeviceMinutes: number;
  createdAt: number;
}

export type WorkspaceRole =
  | "super_admin"
  | "workspace_admin"
  | "qa_engineer"
  | "developer"
  | "viewer";

export interface WorkspaceMember {
  workspaceId: string;
  userId: string;
  username: string;
  role: WorkspaceRole;
  addedAt: number;
}

export type SSOProtocol = "oidc" | "ldap";

export interface SSOConfig {
  workspaceId: string;
  enabled: boolean;
  protocol: SSOProtocol | string;
  issuerUrl: string;
  clientId: string;
  hasClientSecret: boolean;
  allowedDomains: string[];
  defaultRole: WorkspaceRole;
  updatedAt: number;
}

export type DeviceApprovalStatus = "PENDING" | "APPROVED" | "REJECTED";

export interface DeviceApproval {
  id: string;
  workspaceId: string;
  serial: string;
  requesterUserId: string;
  requesterName: string;
  reason: string;
  durationMinutes: number;
  status: DeviceApprovalStatus | string;
  reviewerName?: string;
  reviewedAt?: number;
  expiresAt?: number;
  createdAt: number;
}

export interface AuditLogEntry {
  id: string;
  workspaceId: string;
  actorUserId: string;
  actorName: string;
  actorRole: string;
  action: string;
  targetType: string;
  targetId: string;
  detail: string;
  remoteIp: string;
  createdAt: number;
}

export interface WatermarkPolicy {
  workspaceId: string;
  enabled: boolean;
  showUsername: boolean;
  showIp: boolean;
  showTimestamp: boolean;
  customText: string;
  opacity: number;
}

export interface WebRTCICEServer {
  urls: string[];
  username?: string;
  credential?: string;
}

export interface WebRTCOfferRequest {
  sdp: string;
  type: string;
}

export interface WebRTCAnswerResponse {
  sdp: string;
  type: string;
  iceServers: WebRTCICEServer[];
}

// --- v0.3.0: Workspace Entry Mode, Bidirectional MCP, Pluggable Plugins & Agentic Harness ---

export type WorkspaceEntryMode =
  | "workbench"
  | "hub"
  | "automation"
  | "extensions";

export const ENTRY_MODE_WORKBENCH: WorkspaceEntryMode = "workbench";
export const ENTRY_MODE_HUB: WorkspaceEntryMode = "hub";
export const ENTRY_MODE_AUTOMATION: WorkspaceEntryMode = "automation";
export const ENTRY_MODE_EXTENSIONS: WorkspaceEntryMode = "extensions";

export function normalizeWorkspaceEntryMode(
  raw?: string | null
): WorkspaceEntryMode {
  const mode = (raw ?? "").trim().toLowerCase();
  if (
    mode === "workbench" ||
    mode === "hub" ||
    mode === "automation" ||
    mode === "extensions"
  ) {
    return mode;
  }
  return "workbench";
}

export type MCPProfileMode = "readonly" | "standard" | "full" | "custom";

export const MCP_PROFILE_READONLY: MCPProfileMode = "readonly";
export const MCP_PROFILE_STANDARD: MCPProfileMode = "standard";
export const MCP_PROFILE_FULL: MCPProfileMode = "full";
export const MCP_PROFILE_CUSTOM: MCPProfileMode = "custom";

export function normalizeMCPProfileMode(raw?: string | null): MCPProfileMode {
  const mode = (raw ?? "").trim().toLowerCase();
  if (
    mode === "readonly" ||
    mode === "standard" ||
    mode === "full" ||
    mode === "custom"
  ) {
    return mode;
  }
  return "standard";
}

export interface MCPOutboundProfile {
  workspaceId: string;
  mode: MCPProfileMode;
  allowedTools?: string[];
  exposePluginTools: boolean;
  updatedAt: number;
}

export type ExternalMCPTransport = "http" | "stdio";

export interface ExternalToolSummary {
  name: string;
  description: string;
  inputSchema?: Record<string, unknown>;
}

export interface ExternalMCPConnector {
  id: string;
  workspaceId: string;
  name: string;
  description?: string;
  enabled: boolean;
  transport: ExternalMCPTransport;
  endpointUrl?: string;
  headers?: Record<string, string>;
  command?: string;
  args?: string[];
  env?: Record<string, string>;
  timeoutMs: number;
  cachedTools?: ExternalToolSummary[];
  lastSyncAt?: number;
  lastError?: string;
  createdAt: number;
  updatedAt: number;
}

export type PluginKind = "preset-skill" | "webhook-tool" | "script-runner";

export type PluginHookEvent =
  | "onTaskStart"
  | "onStepError"
  | "onCrashDetected"
  | "onThermalAlert"
  | "afterTaskComplete";

export interface PluginPresetSpec {
  id: string;
  title: string;
  description?: string;
  prompt: string;
  category?: string;
  suggestedMaxSteps?: number;
}

export interface PluginToolSpec {
  name: string;
  description: string;
  inputSchema?: Record<string, unknown>;
  endpointUrl?: string;
  method?: string;
  headers?: Record<string, string>;
  runtime?: string;
  scriptPath?: string;
  compositeSteps?: TestStep[];
}

export interface PluginHookSpec {
  event: PluginHookEvent;
  endpointUrl?: string;
  secret?: string;
  runtime?: string;
  scriptPath?: string;
}

export interface PluginManifest {
  id: string;
  name: string;
  version: string;
  author?: string;
  kind: PluginKind;
  description?: string;
  enabled: boolean;
  exposeToMcp: boolean;
  systemPromptSnippet?: string;
  presets?: PluginPresetSpec[];
  tools?: PluginToolSpec[];
  hooks?: PluginHookSpec[];
}

export type InstalledPluginSource = "disk" | "store";

export interface InstalledPluginRecord {
  workspaceId: string;
  pluginId: string;
  source: InstalledPluginSource | string;
  dirPath?: string;
  enabled: boolean;
  manifest: PluginManifest;
  installedAt: number;
  updatedAt: number;
}

export type HarnessSessionStatus =
  | "PENDING"
  | "RUNNING"
  | "WAITING_HUMAN"
  | "PAUSED"
  | "COMPLETED"
  | "FAILED"
  | "CANCELLED";

export interface HarnessPreset {
  id: string;
  title: string;
  description?: string;
  prompt: string;
  category?: string;
  suggestedMaxSteps: number;
  sourcePluginId?: string;
}

export interface HarnessStep {
  index: number;
  phase: string;
  thought: string;
  toolName?: string;
  toolSource?: string;
  toolInput?: Record<string, unknown>;
  toolOutput?: string;
  status: string;
  error?: string;
  screenshotBase64?: string;
  recordedStep?: TestStep;
  startedAt: number;
  durationMs: number;
}

export interface HarnessMessage {
  role: string;
  content: string;
  timestamp: number;
}

export interface HarnessSession {
  id: string;
  workspaceId: string;
  projectId?: string;
  primarySerial: string;
  secondarySerials?: string[];
  presetId?: string;
  goal: string;
  status: HarnessSessionStatus;
  waitReason?: string;
  summary?: string;
  maxSteps: number;
  currentStep: number;
  plannerMode: string;
  messages?: HarnessMessage[];
  steps?: HarnessStep[];
  exportedCaseId?: string;
  createdBy?: string;
  startedAt: number;
  updatedAt: number;
  finishedAt?: number;
}

export interface HarnessEvent {
  seq: number;
  type: string;
  timestamp: number;
  session?: HarnessSession;
  step?: HarnessStep;
  message?: string;
}
