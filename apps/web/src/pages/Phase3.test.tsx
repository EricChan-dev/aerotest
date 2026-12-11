import {
  decodeFrame,
  encodeFrame,
  FrameType,
  type ScreenMeta,
  TouchAction,
} from "@aerotest/protocol";
import React, { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import { AILogDiagnosisModal } from "../components/AILogDiagnosisModal";
import { WatermarkOverlay } from "../components/WatermarkOverlay";
import {
  RemoteSessionController,
  type SessionHudStats,
} from "../features/remote/sessionController";
import { createVideoDecoderEngine } from "../features/remote/videoDecoder";
import {
  setAccessToken,
  setActiveWorkspaceId,
  setCachedAuthMode,
  WORKSPACE_HEADER_NAME,
} from "../lib/api";
import { EnterpriseCloudPage } from "./EnterpriseCloudPage";
import { useAuthStore } from "../stores/authStore";
import { useDeviceStore } from "../stores/deviceStore";
import { useWorkspaceStore } from "../stores/workspaceStore";

(
  globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

class FakePhase3WebSocket {
  static instances: FakePhase3WebSocket[] = [];

  readonly url: string;
  binaryType: BinaryType = "blob";
  readyState = 0;
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;
  readonly sentFrames: Uint8Array[] = [];

  constructor(url: string) {
    this.url = url;
    FakePhase3WebSocket.instances.push(this);
  }

  send(data: unknown): void {
    if (ArrayBuffer.isView(data)) {
      this.sentFrames.push(
        new Uint8Array(data.buffer, data.byteOffset, data.byteLength).slice()
      );
    } else if (data instanceof ArrayBuffer) {
      this.sentFrames.push(new Uint8Array(data).slice());
    }
  }

  close(): void {
    this.readyState = 3;
  }

  emitOpen(): void {
    this.readyState = 1;
    this.onopen?.(new Event("open"));
  }
}

class FakeRTCDataChannel {
  readonly label: string;
  binaryType: BinaryType = "arraybuffer";
  readyState: RTCDataChannelState = "connecting";
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  onclose: ((ev: Event) => void) | null = null;
  readonly sentFrames: Uint8Array[] = [];
  closed = false;

  constructor(label: string) {
    this.label = label;
  }

  send(data: unknown): void {
    if (ArrayBuffer.isView(data)) {
      this.sentFrames.push(
        new Uint8Array(data.buffer, data.byteOffset, data.byteLength).slice()
      );
    } else if (data instanceof ArrayBuffer) {
      this.sentFrames.push(new Uint8Array(data).slice());
    }
  }

  close(): void {
    this.closed = true;
    this.readyState = "closed";
  }

  emitOpen(): void {
    this.readyState = "open";
    this.onopen?.(new Event("open"));
  }

  emitBinary(frame: Uint8Array): void {
    const ab = frame.buffer.slice(
      frame.byteOffset,
      frame.byteOffset + frame.byteLength
    );
    this.onmessage?.({ data: ab } as MessageEvent);
  }
}

class FakeRTCPeerConnection {
  iceGatheringState: RTCIceGatheringState = "complete";
  iceConnectionState: RTCIceConnectionState = "new";
  connectionState: RTCPeerConnectionState = "new";
  localDescription: RTCSessionDescription | null = null;
  remoteDescription: RTCSessionDescriptionInit | null = null;
  ontrack: ((ev: RTCTrackEvent) => void) | null = null;
  oniceconnectionstatechange: (() => void) | null = null;
  onconnectionstatechange: (() => void) | null = null;
  readonly channels: FakeRTCDataChannel[] = [];
  readonly transceivers: Array<{ kind: string; init?: RTCRtpTransceiverInit }> =
    [];
  closed = false;

  createDataChannel(label: string): RTCDataChannel {
    const ch = new FakeRTCDataChannel(label);
    this.channels.push(ch);
    return ch as unknown as RTCDataChannel;
  }

  addTransceiver(
    kind: string,
    init?: RTCRtpTransceiverInit
  ): RTCRtpTransceiver {
    this.transceivers.push({ kind, init });
    return {} as RTCRtpTransceiver;
  }

  async createOffer(): Promise<RTCSessionDescriptionInit> {
    return { type: "offer", sdp: "v=0\r\na=fake-offer\r\n" };
  }

  async setLocalDescription(desc: RTCSessionDescriptionInit): Promise<void> {
    this.localDescription = {
      type: desc.type || "offer",
      sdp: desc.sdp || "",
      toJSON: () => desc,
    };
  }

  async setRemoteDescription(desc: RTCSessionDescriptionInit): Promise<void> {
    this.remoteDescription = desc;
  }

  close(): void {
    this.closed = true;
    this.connectionState = "closed";
  }
}

function encodeTestScreenMeta(meta: ScreenMeta): Uint8Array {
  const pl = new Uint8Array(8);
  const view = new DataView(pl.buffer);
  view.setUint16(0, meta.codedWidth, false);
  view.setUint16(2, meta.codedHeight, false);
  view.setUint16(4, meta.physicalWidth, false);
  view.setUint16(6, meta.physicalHeight, false);
  return encodeFrame(FrameType.ScreenMeta, meta.rotation, 200, pl);
}

async function flushUi(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await new Promise((r) => setTimeout(r, 15));
  });
}

function setNativeInputValue(
  el: HTMLInputElement | HTMLTextAreaElement,
  value: string
): void {
  const proto =
    el instanceof HTMLTextAreaElement
      ? HTMLTextAreaElement.prototype
      : HTMLInputElement.prototype;
  const setter = Object.getOwnPropertyDescriptor(proto, "value")?.set;
  setter?.call(el, value);
  el.dispatchEvent(new Event("input", { bubbles: true }));
  el.dispatchEvent(new Event("change", { bubbles: true }));
}

describe("Phase 3 React 19 Frontend: AI Suite, WebRTC P2P, Watermark & Enterprise/Cloud Console", () => {
  let container: HTMLDivElement;
  let root: Root | null = null;
  const OriginalWebSocket = globalThis.WebSocket;

  const qinDevice = {
    serial: "Qin2Pro1911000823",
    workspaceId: "ws_fintech",
    agentId: "agent-1",
    alias: "金融核心回归真机",
    platform: "android" as const,
    connectionType: "usb" as const,
    brand: "Qin",
    model: "Qin 2 Pro",
    androidVersion: "13",
    sdkInt: 33,
    abi: "arm64-v8a",
    width: 1080,
    height: 2400,
    battery: 95,
    state: "IDLE" as const,
    lastOnlineAt: Date.now(),
  };

  beforeEach(() => {
    FakePhase3WebSocket.instances = [];
    globalThis.WebSocket = FakePhase3WebSocket as unknown as typeof WebSocket;

    setAccessToken(null);
    setCachedAuthMode(null);
    setActiveWorkspaceId("default", false);
    useDeviceStore.getState().reset();
    useWorkspaceStore.getState().reset();
    useAuthStore.setState({
      mode: "loopback",
      setupRequired: false,
      authenticated: true,
      user: {
        id: "u_admin",
        name: "admin_lead",
        role: "super_admin",
        workspaceId: "default",
      },
      initialized: true,
      loading: false,
      error: null,
    });

    container = document.createElement("div");
    document.body.appendChild(container);
  });

  afterEach(async () => {
    if (root) {
      await act(async () => {
        root?.unmount();
      });
      root = null;
    }
    useDeviceStore.getState().reset();
    useWorkspaceStore.getState().reset();
    container.remove();
    globalThis.WebSocket = OriginalWebSocket;
    vi.restoreAllMocks();
  });

  it("supports AI Case Generation into visual editor, AI Run Root-Cause Diagnosis, and AI Log Diagnosis modal", async () => {
    const capturedWorkspaceHeaders: string[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input.toString();
      const hdrs = new Headers(init?.headers);
      const wsHdr = hdrs.get(WORKSPACE_HEADER_NAME);
      if (wsHdr) {
        capturedWorkspaceHeaders.push(wsHdr);
      }

      if (url.endsWith("/api/v1/auth/mode")) {
        return new Response(
          JSON.stringify({
            mode: "loopback",
            authenticated: true,
            user: {
              id: "u_admin",
              name: "admin_lead",
              role: "super_admin",
              workspaceId: "default",
            },
          }),
          { status: 200 }
        );
      }
      if (url.includes("/api/v1/ee/workspaces")) {
        return new Response(
          JSON.stringify({
            workspaces: [
              {
                id: "default",
                name: "默认工作区",
                plan: "enterprise",
                maxConcurrentRuns: 50,
                monthlyAiCredits: 50000,
                usedAiCredits: 12,
                usedDeviceMinutes: 45,
                createdAt: Date.now(),
              },
            ],
            activeWorkspaceId: "default",
            role: "super_admin",
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/devices")) {
        return new Response(JSON.stringify({ devices: [qinDevice] }), {
          status: 200,
        });
      }
      if (url.includes("/api/v1/projects")) {
        return new Response(JSON.stringify({ projects: [] }), { status: 200 });
      }
      if (url.includes("/api/v1/test-cases")) {
        return new Response(JSON.stringify({ testCases: [] }), { status: 200 });
      }
      if (url.includes("/api/v1/elements")) {
        return new Response(JSON.stringify({ elements: [] }), { status: 200 });
      }
      if (url.endsWith("/api/v1/test-runs?limit=50")) {
        return new Response(
          JSON.stringify({
            runs: [
              {
                id: "run_healed_01",
                workspaceId: "default",
                projectId: "proj_default",
                caseId: "tc_1",
                caseName: "收银台自愈回归",
                deviceSerial: qinDevice.serial,
                deviceModel: "Qin 2 Pro",
                status: "PASSED",
                totalSteps: 2,
                passedSteps: 1,
                failedSteps: 0,
                healedSteps: 1,
                steps: [
                  {
                    stepId: "s1",
                    order: 1,
                    name: "点击新版立即支付按钮",
                    type: "tap",
                    status: "HEALED",
                    matchedBy: "healed",
                    healingReason: "[llm 94%] 匹配新版资源 ID btn_pay_v2",
                    durationMs: 420,
                  },
                ],
                startedAt: 1000,
                finishedAt: 2500,
              },
            ],
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/test-runs/run_healed_01/ai-analyze")) {
        return new Response(
          JSON.stringify({
            runId: "run_healed_01",
            summary: "全部步骤执行通过，其中步骤 #1 通过 AI 视觉语义自愈成功定位新版支付按钮",
            rootCause: "客户端 v2.4 将 btn_pay 重命名为 btn_pay_v2",
            recommendations: ["建议同步更新元素库中支付按钮的 Resource-ID"],
            engineUsed: "llm",
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/test-runs/run_healed_01")) {
        return new Response(
          JSON.stringify({
            id: "run_healed_01",
            workspaceId: "default",
            projectId: "proj_default",
            caseId: "tc_1",
            caseName: "收银台自愈回归",
            deviceSerial: qinDevice.serial,
            deviceModel: "Qin 2 Pro",
            status: "PASSED",
            totalSteps: 2,
            passedSteps: 1,
            failedSteps: 0,
            healedSteps: 1,
            aiSummary:
              "全部步骤执行通过，其中步骤 #1 通过 AI 视觉语义自愈成功定位新版支付按钮",
            steps: [],
            startedAt: 1000,
            finishedAt: 2500,
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/ai/generate-case") && init?.method === "POST") {
        return new Response(
          JSON.stringify({
            testCase: {
              id: "tc_ai_001",
              workspaceId: "default",
              projectId: "proj_default",
              name: "AI 生成收银台登录回归",
              description: "由 AI 结合实时 UI 控件树自动生成",
              platform: "android",
              steps: [
                {
                  id: "st_1",
                  order: 1,
                  name: "输入测试账号",
                  type: "inputText",
                  strategy: "id",
                  selector: "com.demo.pay:id/et_account",
                  text: "qa@aerotest.dev",
                  onError: "abort",
                },
                {
                  id: "st_2",
                  order: 2,
                  name: "点击登录按钮",
                  type: "tap",
                  strategy: "id",
                  selector: "com.demo.pay:id/btn_login",
                  onError: "abort",
                },
              ],
              createdAt: Date.now(),
              updatedAt: Date.now(),
            },
            engineUsed: "heuristic_dom",
            notes: "已结合真机 Qin2Pro1911000823 实时 UI 树提取 14 个交互控件",
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/ai/diagnose-logs") && init?.method === "POST") {
        return new Response(
          JSON.stringify({
            summary: "检测到主线程 NullPointerException 导致收银台 Activity 崩溃",
            rootCause:
              "CheckoutActivity.kt:88 在 orderDTO 为空时直接解引用引发 FATAL EXCEPTION",
            severity: "critical",
            category: "APP_CRASH",
            recommendations: [
              "在 CheckoutActivity.onCreate 对 intent extra 增加空安全守卫",
              "补充断网弱网下订单参数为空的回归断言用例",
            ],
            engineUsed: "llm",
            analyzedAt: Date.now(),
          }),
          { status: 200 }
        );
      }
      return new Response(JSON.stringify({}), { status: 200 });
    });

    await act(async () => {
      root = createRoot(container);
      root.render(<App />);
    });
    await flushUi();

    expect(capturedWorkspaceHeaders).toContain("default");

    // Navigate to AutomationPage
    const navAutoBtn = container.querySelector(
      '[data-testid="rail-nav-automation"]'
    ) as HTMLButtonElement;
    await act(async () => {
      navAutoBtn.click();
    });
    await flushUi();

    // Open AI Case Generator Modal
    const openAiGenBtn = container.querySelector(
      '[data-testid="open-ai-generate-btn"]'
    ) as HTMLButtonElement;
    expect(openAiGenBtn).not.toBeNull();
    await act(async () => {
      openAiGenBtn.click();
    });
    await flushUi();

    const promptInput = container.querySelector(
      '[data-testid="ai-gen-prompt-input"]'
    ) as HTMLTextAreaElement;
    expect(promptInput).not.toBeNull();
    await act(async () => {
      setNativeInputValue(
        promptInput,
        "在账号输入框输入 qa@aerotest.dev 并点击登录按钮"
      );
    });

    const confirmGenBtn = container.querySelector(
      '[data-testid="confirm-ai-generate-btn"]'
    ) as HTMLButtonElement;
    await act(async () => {
      confirmGenBtn.click();
    });
    await flushUi();

    // Verify generated steps and engine badge populated straight into visual editor
    const nameInput = container.querySelector(
      '[data-testid="case-editor-name-input"]'
    ) as HTMLInputElement;
    expect(nameInput.value).toBe("AI 生成收银台登录回归");
    expect(container.textContent).toContain("实时控件树智能合成");
    const step0Selector = container.querySelector(
      '[data-testid="step-selector-input-0"]'
    ) as HTMLInputElement;
    expect(step0Selector.value).toBe("com.demo.pay:id/et_account");

    // Switch to Test Reports sub-view and run AI Root-Cause Diagnosis
    const runsTabBtn = container.querySelector(
      '[data-testid="automation-tab-runs"]'
    ) as HTMLButtonElement;
    await act(async () => {
      runsTabBtn.click();
    });
    await flushUi();

    expect(container.textContent).toContain("AI 自愈 1 步");
    const analyzeBtn = container.querySelector(
      '[data-testid="ai-analyze-run-btn"]'
    ) as HTMLButtonElement;
    await act(async () => {
      analyzeBtn.click();
    });
    await flushUi();

    expect(container.textContent).toContain("客户端 v2.4 将 btn_pay 重命名为 btn_pay_v2");
    expect(container.textContent).toContain("建议同步更新元素库中支付按钮的 Resource-ID");

    // Render AILogDiagnosisModal and verify severity, category, root cause & recommendations
    await act(async () => {
      root?.render(
        <AILogDiagnosisModal
          open={true}
          onClose={() => {}}
          source="logcat"
          deviceModel="Qin 2 Pro"
          logs="E/AndroidRuntime: FATAL EXCEPTION: main\njava.lang.NullPointerException at CheckoutActivity.kt:88"
        />
      );
    });
    await flushUi();

    const diagModal = container.querySelector(
      '[data-testid="ai-log-diagnosis-modal"]'
    );
    expect(diagModal).not.toBeNull();
    expect(container.textContent).toContain("CRITICAL");
    expect(container.textContent).toContain("APP_CRASH");
    expect(container.textContent).toContain("CheckoutActivity.kt:88");
    expect(container.textContent).toContain("补充断网弱网下订单参数为空的回归断言用例");
  });

  it("renders EnterpriseCloudPage tabs (Workspaces/RBAC, Approvals review, SSO/Watermark, Audit, Billing)", async () => {
    let approvalStatus = "PENDING";
    let activePlan = "cloud_pro";

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input.toString();

      if (url.endsWith("/api/v1/ee/workspaces") && init?.method === "GET") {
        return new Response(
          JSON.stringify({
            workspaces: [
              {
                id: "default",
                name: "默认工作区",
                plan: activePlan,
                maxConcurrentRuns: 10,
                monthlyAiCredits: 5000,
                usedAiCredits: 320,
                usedDeviceMinutes: 128,
                createdAt: Date.now(),
              },
            ],
            activeWorkspaceId: "default",
            role: "super_admin",
          }),
          { status: 200 }
        );
      }
      if (url.includes("/api/v1/ee/workspaces/default/members")) {
        return new Response(
          JSON.stringify({
            members: [
              {
                workspaceId: "default",
                userId: "usr_qa_lin",
                username: "qa_lin",
                role: "qa_engineer",
                addedAt: Date.now(),
              },
            ],
          }),
          { status: 200 }
        );
      }
      if (url.startsWith("/api/v1/ee/approvals") && init?.method === "GET") {
        return new Response(
          JSON.stringify({
            approvals: [
              {
                id: "apr_001",
                workspaceId: "default",
                serial: "Qin2Pro1911000823",
                requesterUserId: "usr_dev_bob",
                requesterName: "dev_bob",
                reason: "紧急修复线上银联支付崩溃",
                durationMinutes: 60,
                status: approvalStatus,
                createdAt: Date.now(),
              },
            ],
            requireBorrowApproval: true,
          }),
          { status: 200 }
        );
      }
      if (
        url.endsWith("/api/v1/ee/approvals/apr_001/review") &&
        init?.method === "POST"
      ) {
        approvalStatus = "APPROVED";
        return new Response(
          JSON.stringify({
            id: "apr_001",
            workspaceId: "default",
            serial: "Qin2Pro1911000823",
            requesterUserId: "usr_dev_bob",
            requesterName: "dev_bob",
            reason: "紧急修复线上银联支付崩溃",
            durationMinutes: 60,
            status: "APPROVED",
            reviewerName: "admin_lead",
            reviewedAt: Date.now(),
            createdAt: Date.now(),
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/ee/sso/config")) {
        return new Response(
          JSON.stringify({
            workspaceId: "default",
            enabled: true,
            protocol: "oidc",
            issuerUrl: "https://sso.fintech.corp",
            clientId: "aerotest-portal",
            hasClientSecret: true,
            clientSecretMasked: "secr****2026",
            allowedDomains: ["fintech.corp"],
            defaultRole: "developer",
            updatedAt: Date.now(),
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/ee/watermark")) {
        return new Response(
          JSON.stringify({
            workspaceId: "default",
            enabled: true,
            showUsername: true,
            showIp: true,
            showTimestamp: true,
            customText: "Fintech Confidential",
            opacity: 0.22,
          }),
          { status: 200 }
        );
      }
      if (url.startsWith("/api/v1/ee/audit-logs")) {
        return new Response(
          JSON.stringify({
            logs: [
              {
                id: "aud_1",
                workspaceId: "default",
                actorUserId: "u_admin",
                actorName: "admin_lead",
                actorRole: "super_admin",
                action: "watermark.update",
                targetType: "watermark",
                targetId: "default",
                detail: "enabled=true opacity=0.22",
                remoteIp: "10.18.2.9",
                createdAt: Date.now(),
              },
            ],
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/ee/billing/usage")) {
        return new Response(
          JSON.stringify({
            id: "default",
            workspaceId: "default",
            name: "默认工作区",
            plan: activePlan,
            maxConcurrentRuns: 10,
            monthlyAiCredits: 5000,
            usedAiCredits: 320,
            remainingAiCredits: 4680,
            usedDeviceMinutes: 128,
            usedDeviceSeconds: 7680,
            requireBorrowApproval: true,
            createdAt: Date.now(),
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/ee/billing/plan") && init?.method === "PUT") {
        activePlan = "enterprise";
        return new Response(
          JSON.stringify({
            id: "default",
            workspaceId: "default",
            name: "默认工作区",
            plan: "enterprise",
            maxConcurrentRuns: 50,
            monthlyAiCredits: 50000,
            usedAiCredits: 320,
            remainingAiCredits: 49680,
            usedDeviceMinutes: 128,
            usedDeviceSeconds: 7680,
            requireBorrowApproval: true,
            createdAt: Date.now(),
          }),
          { status: 200 }
        );
      }
      return new Response(JSON.stringify({}), { status: 200 });
    });

    await act(async () => {
      root = createRoot(container);
      root.render(
        <EnterpriseCloudPage
          currentUser={{
            id: "u_admin",
            name: "admin_lead",
            role: "super_admin",
            workspaceId: "default",
          }}
        />
      );
    });
    await flushUi();

    // 1. Workspaces & RBAC tab
    expect(container.textContent).toContain("默认工作区");
    expect(container.textContent).toContain("qa_lin");

    // 2. Device Borrowing Approvals tab + review action
    const approvalsTab = container.querySelector(
      '[data-testid="ee-tab-approvals"]'
    ) as HTMLButtonElement;
    await act(async () => {
      approvalsTab.click();
    });
    await flushUi();

    expect(container.textContent).toContain("紧急修复线上银联支付崩溃");
    expect(
      container.querySelector('[data-testid="approval-status-apr_001"]')
        ?.textContent
    ).toBe("PENDING");

    const approveBtn = container.querySelector(
      '[data-testid="approve-btn-apr_001"]'
    ) as HTMLButtonElement;
    await act(async () => {
      approveBtn.click();
    });
    await flushUi();

    expect(
      container.querySelector('[data-testid="approval-status-apr_001"]')
        ?.textContent
    ).toBe("APPROVED");

    // 3. Security (SSO & Dynamic Watermark Live Preview) tab
    const securityTab = container.querySelector(
      '[data-testid="ee-tab-security"]'
    ) as HTMLButtonElement;
    await act(async () => {
      securityTab.click();
    });
    await flushUi();

    expect(
      (container.querySelector('[data-testid="sso-issuer-input"]') as HTMLInputElement)
        .value
    ).toBe("https://sso.fintech.corp");
    expect(
      container.querySelector('[data-testid="watermark-overlay"]')
    ).not.toBeNull();

    // 4. Audit Logs tab
    const auditTab = container.querySelector(
      '[data-testid="ee-tab-audit"]'
    ) as HTMLButtonElement;
    await act(async () => {
      auditTab.click();
    });
    await flushUi();

    expect(container.textContent).toContain("watermark.update");
    expect(container.textContent).toContain("10.18.2.9");

    // 5. Cloud Billing & Plan Tier Switcher tab
    const billingTab = container.querySelector(
      '[data-testid="ee-tab-billing"]'
    ) as HTMLButtonElement;
    await act(async () => {
      billingTab.click();
    });
    await flushUi();

    expect(container.textContent).toContain("320 / 5000 Credits");
    expect(container.textContent).toContain("128 分钟");

    const switchEnterpriseBtn = container.querySelector(
      '[data-testid="switch-plan-btn-enterprise"]'
    ) as HTMLButtonElement;
    await act(async () => {
      switchEnterpriseBtn.click();
    });
    await flushUi();

    expect(container.textContent).toContain("320 / 50000 Credits");
  });

  it("renders WatermarkOverlay grid when enabled and negotiates WebRTC P2P + DataChannel transport cleanly", async () => {
    // 1. Verify WatermarkOverlay when enabled vs disabled
    await act(async () => {
      root = createRoot(container);
      root.render(
        <WatermarkOverlay
          policy={{
            workspaceId: "default",
            enabled: false,
            showUsername: true,
            showIp: true,
            showTimestamp: false,
            customText: "Internal Secret",
            opacity: 0.25,
          }}
          username="alice_sec"
          clientIp="192.168.10.5"
        />
      );
    });
    expect(
      container.querySelector('[data-testid="watermark-overlay"]')
    ).toBeNull();

    await act(async () => {
      root?.render(
        <WatermarkOverlay
          policy={{
            workspaceId: "default",
            enabled: true,
            showUsername: true,
            showIp: true,
            showTimestamp: false,
            customText: "Internal Secret",
            opacity: 0.25,
          }}
          username="alice_sec"
          clientIp="192.168.10.5"
        />
      );
    });
    const overlayEl = container.querySelector(
      '[data-testid="watermark-overlay"]'
    ) as HTMLElement;
    expect(overlayEl).not.toBeNull();
    expect(overlayEl.textContent).toContain(
      "alice_sec · 192.168.10.5 · Internal Secret"
    );

    // 2. Verify RemoteSessionController WebRTC P2P negotiation, DataChannel control routing & clean dispose
    const canvas = document.createElement("canvas");
    const video = document.createElement("video");
    const webrtcVideo = document.createElement("video");
    const decoder = createVideoDecoderEngine({
      canvas,
      video,
      forceJMuxer: true,
    });

    const statsHistory: SessionHudStats[] = [];
    const metaHistory: ScreenMeta[] = [];
    const pcHistory: FakeRTCPeerConnection[] = [];

    const ctrl = new RemoteSessionController({
      sessionId: "sess_rtc_01",
      serial: "Qin2Pro1911000823",
      decoder,
      webrtcVideoElement: webrtcVideo,
      buildWsUrl: async (p) => `ws://127.0.0.1:8080${p}`,
      createWebSocket: (u) => new FakePhase3WebSocket(u),
      createPeerConnection: () => {
        const pc = new FakeRTCPeerConnection();
        pcHistory.push(pc);
        return pc as unknown as RTCPeerConnection;
      },
      negotiateWebRTCFn: async (_sid, offer) => {
        expect(offer.type).toBe("offer");
        expect(offer.sdp).toContain("a=fake-offer");
        return {
          type: "answer",
          sdp: "v=0\r\na=fake-answer\r\n",
          iceServers: [],
        };
      },
      releaseSessionFn: async () => ({ ok: true }),
      onStats: (st) => {
        statsHistory.push(st);
      },
      onScreenMeta: (m) => {
        metaHistory.push(m);
      },
    });

    await ctrl.connect();
    const wsInst =
      FakePhase3WebSocket.instances[FakePhase3WebSocket.instances.length - 1]!;
    wsInst.emitOpen();
    expect(ctrl.transportMode).toBe("ws");

    // Switch dynamically to WebRTC P2P mode
    const switched = await ctrl.switchTransportMode("webrtc");
    expect(switched).toBe(true);
    expect(ctrl.transportMode).toBe("webrtc");
    expect(statsHistory[statsHistory.length - 1]?.engineName).toBe(
      "WebRTC H.264"
    );
    const createdPc = pcHistory[pcHistory.length - 1]!;
    expect(createdPc).toBeDefined();
    expect(createdPc.transceivers[0]).toEqual({
      kind: "video",
      init: { direction: "recvonly" },
    });

    const controlDc = createdPc.channels[0]!;
    expect(controlDc.label).toBe("control");
    controlDc.emitOpen();

    // Receive SCREEN_META over WebRTC DataChannel
    controlDc.emitBinary(
      encodeTestScreenMeta({
        rotation: 0,
        codedWidth: 720,
        codedHeight: 1600,
        physicalWidth: 1080,
        physicalHeight: 2400,
      })
    );
    expect(metaHistory[metaHistory.length - 1]?.codedWidth).toBe(720);

    // Send downstream TouchEvent over WebRTC DataChannel
    const dcSentBefore = controlDc.sentFrames.length;
    ctrl.sendTouch({
      action: TouchAction.Down,
      pointerId: 0,
      x: 360,
      y: 800,
      screenWidth: 720,
      screenHeight: 1600,
      pressure: 1,
    });
    expect(controlDc.sentFrames.length).toBe(dcSentBefore + 1);
    const decodedTouch = decodeFrame(
      controlDc.sentFrames[controlDc.sentFrames.length - 1]!
    );
    expect(decodedTouch.header.type).toBe(FrameType.TouchEvent);

    // Simulate ICE connection failure -> seamless automatic fallback to Binary WS
    createdPc.iceConnectionState = "failed";
    createdPc.oniceconnectionstatechange?.();
    expect(ctrl.transportMode).toBe("ws");
    expect(statsHistory[statsHistory.length - 1]?.engineName).toBe(
      "JMuxer MSE"
    );

    // Switch to WebRTC again and verify dispose() closes RTCPeerConnection cleanly
    await ctrl.switchTransportMode("webrtc");
    const activePcBeforeDispose = pcHistory[pcHistory.length - 1]!;
    ctrl.dispose(false);
    expect(activePcBeforeDispose.closed).toBe(true);
  });

  it("opens Device Borrowing Approval dialog automatically when createSession returns 403 APPROVAL_REQUIRED", async () => {
    let submittedApprovalBody: Record<string, unknown> | null = null;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url.endsWith("/api/v1/auth/mode")) {
        return new Response(
          JSON.stringify({
            mode: "password",
            authenticated: true,
            user: {
              id: "u_dev",
              name: "dev_zhang",
              role: "developer",
              workspaceId: "default",
            },
          }),
          { status: 200 }
        );
      }
      if (url.endsWith("/api/v1/auth/ws-ticket")) {
        return new Response(JSON.stringify({ ticket: "t_1" }), { status: 200 });
      }
      if (url.endsWith("/api/v1/devices")) {
        return new Response(JSON.stringify({ devices: [qinDevice] }), {
          status: 200,
        });
      }
      if (url.endsWith("/api/v1/sessions") && init?.method === "POST") {
        return new Response(
          JSON.stringify({
            error: "device borrowing approval required",
            code: "APPROVAL_REQUIRED",
            serial: qinDevice.serial,
          }),
          { status: 403 }
        );
      }
      if (url.endsWith("/api/v1/ee/approvals") && init?.method === "POST") {
        submittedApprovalBody = JSON.parse(
          String(init.body || "{}")
        ) as Record<string, unknown>;
        return new Response(
          JSON.stringify({
            id: "apr_new_99",
            workspaceId: "default",
            serial: qinDevice.serial,
            requesterUserId: "u_dev",
            requesterName: "dev_zhang",
            reason: String(submittedApprovalBody.reason || ""),
            durationMinutes: Number(submittedApprovalBody.durationMinutes || 60),
            status: "PENDING",
            createdAt: Date.now(),
          }),
          { status: 201 }
        );
      }
      return new Response(JSON.stringify({}), { status: 200 });
    });

    await act(async () => {
      root = createRoot(container);
      root.render(<App />);
    });
    await flushUi();

    // Switch to Device Hub via ActivityRail, then click "立即远控" -> receives 403 APPROVAL_REQUIRED -> opens borrow-approval-modal
    const hubNavBtn = container.querySelector(
      '[data-testid="rail-nav-hub"]'
    ) as HTMLButtonElement;
    await act(async () => {
      hubNavBtn.click();
    });
    await flushUi();

    const connectBtn = Array.from(container.querySelectorAll("button")).find(
      (b) => b.textContent?.includes("立即远控")
    ) as HTMLButtonElement;
    expect(connectBtn).toBeDefined();
    await act(async () => {
      connectBtn.click();
    });
    await flushUi();

    const modal = container.querySelector(
      '[data-testid="borrow-approval-modal"]'
    );
    expect(modal).not.toBeNull();

    const submitBorrowBtn = container.querySelector(
      '[data-testid="submit-borrow-approval-btn"]'
    ) as HTMLButtonElement;
    await act(async () => {
      submitBorrowBtn.click();
    });
    await flushUi();

    expect(submittedApprovalBody).toMatchObject({
      serial: qinDevice.serial,
      durationMinutes: 60,
    });
    expect(
      container.querySelector('[data-testid="borrow-approval-toast"]')
    ).not.toBeNull();
  });

  it("does NOT re-trigger /api/v1/ai/diagnose-logs when logs prop updates 5 times while AILogDiagnosisModal is open", async () => {
    let diagnoseCalls = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url.endsWith("/api/v1/ai/diagnose-logs") && init?.method === "POST") {
        diagnoseCalls += 1;
        return new Response(
          JSON.stringify({
            summary: `AI 锁定快照诊断结论 #${diagnoseCalls}`,
            rootCause: "MediaCodec configure failed with 0xffffec77",
            severity: "critical",
            category: "MEDIACODEC_ERROR",
            recommendations: ["降级分辨率至 720p 并开启软编码回退"],
            engineUsed: "heuristic_log",
            analyzedAt: Date.now(),
          }),
          { status: 200 }
        );
      }
      return new Response(JSON.stringify({}), { status: 200 });
    });

    await act(async () => {
      root = createRoot(container);
      root.render(
        <AILogDiagnosisModal
          open={true}
          onClose={() => {}}
          source="logcat"
          deviceModel="Qin 2 Pro"
          logs="E/MediaCodec: configure failed with err 0xffffec77"
        />
      );
    });
    await flushUi();

    expect(diagnoseCalls).toBe(1);
    expect(container.textContent).toContain("AI 锁定快照诊断结论 #1");

    // Simulate 5 live incoming Logcat / Sidecar prop updates while modal stays open
    for (let i = 1; i <= 5; i++) {
      await act(async () => {
        root?.render(
          <AILogDiagnosisModal
            open={true}
            onClose={() => {}}
            source="logcat"
            deviceModel="Qin 2 Pro"
            logs={`E/MediaCodec: configure failed\nI/LiveStream: heartbeat tick ${i}`}
          />
        );
      });
      await flushUi();
    }

    // Must NOT re-trigger API and MUST preserve displayed diagnosis result & textarea draft
    expect(diagnoseCalls).toBe(1);
    expect(
      container.querySelector('[data-testid="ai-log-diagnosis-result"]')
        ?.textContent
    ).toContain("AI 锁定快照诊断结论 #1");
    const textarea = container.querySelector(
      'textarea[aria-label="待诊断日志文本"]'
    ) as HTMLTextAreaElement;
    expect(textarea.value).toBe(
      "E/MediaCodec: configure failed with err 0xffffec77"
    );

    // Closing and reopening (false -> true) triggers a fresh diagnosis on the new snapshot
    await act(async () => {
      root?.render(
        <AILogDiagnosisModal
          open={false}
          onClose={() => {}}
          source="logcat"
          deviceModel="Qin 2 Pro"
          logs="new snapshot"
        />
      );
    });
    await flushUi();

    await act(async () => {
      root?.render(
        <AILogDiagnosisModal
          open={true}
          onClose={() => {}}
          source="logcat"
          deviceModel="Qin 2 Pro"
          logs="E/AndroidRuntime: ANR in com.demo.app"
        />
      );
    });
    await flushUi();

    expect(diagnoseCalls).toBe(2);
    expect(container.textContent).toContain("AI 锁定快照诊断结论 #2");
  });

  it("recovers from stale localStorage 403 workspace lockout and isolates AutomationPage tenant state on workspace switch", async () => {
    const requestedWorkspaces: string[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input.toString();
      const hdrs = new Headers(init?.headers);
      const wsHdr = hdrs.get(WORKSPACE_HEADER_NAME) || "default";

      if (url.endsWith("/api/v1/ee/workspaces")) {
        requestedWorkspaces.push(wsHdr);
        if (wsHdr === "ws_revoked") {
          return new Response(
            JSON.stringify({
              error: "workspace access revoked",
              code: "FORBIDDEN",
            }),
            { status: 403 }
          );
        }
        return new Response(
          JSON.stringify({
            workspaces: [
              {
                id: "default",
                name: "默认工作区",
                plan: "enterprise",
                maxConcurrentRuns: 50,
                monthlyAiCredits: 50000,
                usedAiCredits: 0,
                usedDeviceMinutes: 0,
                createdAt: Date.now(),
              },
              {
                id: "ws_tenant_b",
                name: "租户 B 隔离空间",
                plan: "cloud_pro",
                maxConcurrentRuns: 10,
                monthlyAiCredits: 5000,
                usedAiCredits: 0,
                usedDeviceMinutes: 0,
                createdAt: Date.now(),
              },
            ],
            activeWorkspaceId: "default",
            role: "super_admin",
          }),
          { status: 200 }
        );
      }

      if (url.endsWith("/api/v1/auth/mode")) {
        return new Response(
          JSON.stringify({
            mode: "loopback",
            authenticated: true,
            user: {
              id: "u_admin",
              name: "admin_lead",
              role: "super_admin",
              workspaceId: "default",
            },
          }),
          { status: 200 }
        );
      }

      if (url.endsWith("/api/v1/devices")) {
        return new Response(JSON.stringify({ devices: [] }), { status: 200 });
      }

      if (url.includes("/api/v1/projects")) {
        return new Response(
          JSON.stringify({
            projects:
              wsHdr === "default"
                ? [{ id: "proj_a", name: "租户A核心项目", createdAt: 1 }]
                : [],
          }),
          { status: 200 }
        );
      }

      if (url.includes("/api/v1/test-cases")) {
        return new Response(
          JSON.stringify({
            testCases:
              wsHdr === "default"
                ? [
                    {
                      id: "tc_tenant_a",
                      workspaceId: "default",
                      projectId: "proj_a",
                      name: "租户A专属机密用例",
                      platform: "android",
                      steps: [
                        {
                          id: "s1",
                          order: 1,
                          name: "点击机密按钮",
                          type: "tap",
                          strategy: "id",
                          selector: "com.tenant.a:id/secret",
                          onError: "abort",
                        },
                      ],
                      createdAt: 1,
                      updatedAt: 1,
                    },
                  ]
                : [],
          }),
          { status: 200 }
        );
      }

      if (url.includes("/api/v1/elements")) {
        return new Response(JSON.stringify({ elements: [] }), { status: 200 });
      }

      if (url.includes("/api/v1/test-runs")) {
        if (url.endsWith("/ai-analyze")) {
          return new Response(
            JSON.stringify({
              runId: "run_tenant_a",
              summary: "租户A专属机密根因报告",
              rootCause: "租户A内部网关超时",
              recommendations: ["检查租户A专线"],
              engineUsed: "heuristic",
            }),
            { status: 200 }
          );
        }
        const tenantARun = {
          id: "run_tenant_a",
          workspaceId: "default",
          projectId: "proj_a",
          caseId: "tc_tenant_a",
          caseName: "租户A专属机密用例",
          deviceSerial: "SER_A",
          deviceModel: "TenantA Phone",
          status: "FAILED",
          totalSteps: 1,
          passedSteps: 0,
          failedSteps: 1,
          steps: [],
          startedAt: 1000,
          finishedAt: 2000,
        };
        if (url.endsWith("/api/v1/test-runs/run_tenant_a") && wsHdr === "default") {
          return new Response(JSON.stringify(tenantARun), { status: 200 });
        }
        if (wsHdr === "default") {
          return new Response(JSON.stringify({ runs: [tenantARun] }), {
            status: 200,
          });
        }
        return new Response(JSON.stringify({ runs: [] }), { status: 200 });
      }

      return new Response(JSON.stringify({}), { status: 200 });
    });

    // 1. Simulate stale revoked workspace in localStorage -> auto-recovers to "default" & retries once
    useWorkspaceStore.getState().setWorkspaceId("ws_revoked", true);
    expect(window.localStorage.getItem("aerotest_workspace_id")).toBe(
      "ws_revoked"
    );

    await useWorkspaceStore.getState().loadWorkspaces();
    expect(requestedWorkspaces).toEqual(["ws_revoked", "default"]);
    expect(useWorkspaceStore.getState().workspaceId).toBe("default");
    expect(window.localStorage.getItem("aerotest_workspace_id")).toBe(
      "default"
    );

    // 2. Render App -> navigate to AutomationPage in Tenant A ("default")
    await act(async () => {
      root = createRoot(container);
      root.render(<App />);
    });
    await flushUi();

    const navAutoBtn = container.querySelector(
      '[data-testid="rail-nav-automation"]'
    ) as HTMLButtonElement;
    await act(async () => {
      navAutoBtn.click();
    });
    await flushUi();

    // Select Tenant A's case into editor
    const tenantACaseTitle = Array.from(
      container.querySelectorAll("span")
    ).find(
      (el) => el.textContent === "租户A专属机密用例"
    ) as HTMLElement;
    expect(tenantACaseTitle).toBeDefined();
    await act(async () => {
      tenantACaseTitle.click();
    });
    await flushUi();

    const editorNameInput = container.querySelector(
      '[data-testid="case-editor-name-input"]'
    ) as HTMLInputElement;
    expect(editorNameInput.value).toBe("租户A专属机密用例");

    // Switch to Runs sub-view in Tenant A and trigger AI analysis
    const runsTabBtn = container.querySelector(
      '[data-testid="automation-tab-runs"]'
    ) as HTMLButtonElement;
    await act(async () => {
      runsTabBtn.click();
    });
    await flushUi();
    expect(container.textContent).toContain("TenantA Phone");

    const analyzeRunBtn = container.querySelector(
      '[data-testid="ai-analyze-run-btn"]'
    ) as HTMLButtonElement;
    expect(analyzeRunBtn).not.toBeNull();
    await act(async () => {
      analyzeRunBtn.click();
    });
    await flushUi();
    expect(container.textContent).toContain("租户A专属机密根因报告");

    // 3. Switch workspace to Tenant B ("ws_tenant_b") -> zero Tenant A data may remain!
    await act(async () => {
      useWorkspaceStore.getState().setWorkspaceId("ws_tenant_b", true);
    });
    await flushUi();

    expect(container.textContent).not.toContain("TenantA Phone");
    expect(container.textContent).not.toContain("租户A专属机密用例");
    expect(container.textContent).not.toContain("租户A专属机密根因报告");

    // Switch back to Cases sub-view in Tenant B and verify editor was reset cleanly
    const casesTabBtn = container.querySelector(
      '[data-testid="automation-tab-cases"]'
    ) as HTMLButtonElement;
    await act(async () => {
      casesTabBtn.click();
    });
    await flushUi();

    const editorNameAfterSwitch = container.querySelector(
      '[data-testid="case-editor-name-input"]'
    ) as HTMLInputElement;
    expect(editorNameAfterSwitch.value).toBe("新自动化用例");

    // 4. Verify reset() clears persisted storage back to "default"
    await act(async () => {
      useWorkspaceStore.getState().reset();
    });
    expect(window.localStorage.getItem("aerotest_workspace_id")).toBe(
      "default"
    );
  });
});
