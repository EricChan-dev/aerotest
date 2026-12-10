export type DeviceState = "OFFLINE" | "IDLE" | "BUSY";

export type DevicePlatform = "android" | "ios";
export type DeviceConnectionType = "usb" | "wifi";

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
  sdkInt: number;
  abi: string;
  width: number;
  height: number;
  battery: number;
  state: DeviceState;
  lease?: LeaseInfo;
  lastOnlineAt: number;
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

  TouchEvent = 0x10,
  ScrollEvent = 0x11,
  KeyEvent = 0x12,
  TextInject = 0x13,
  SetClipboard = 0x14,
  SetQuality = 0x15,
  Ping = 0x16,
  DeviceCommand = 0x17,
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

export type UIDumpSource = "uiautomator" | "dumpsys_activity" | "wda";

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
  | "screenshot";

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
}

export interface TestCase {
  id: string;
  workspaceId: string;
  projectId: string;
  name: string;
  description: string;
  platform: string;
  steps: TestStep[];
  createdAt: number;
  updatedAt: number;
}

export interface Project {
  id: string;
  workspaceId: string;
  name: string;
  description: string;
  createdAt: number;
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
  durationMs: number;
}

export type TestRunStatus = "RUNNING" | "PASSED" | "FAILED";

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
