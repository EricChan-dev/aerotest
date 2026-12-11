# AI Agent Workbench & Precision Studio

**AeroTest v0.3.0** elevates the traditional mobile device farm console into an **AI-Native Precision Studio** purpose-built for agentic mobile engineering. From the first second you open the browser, you can dispatch natural-language testing goals to physical Android, iOS, and HarmonyOS NEXT phones in a unified split-screen canvas—or toggle seamlessly into Classic Device Cloud mode—completing the full **AI Discovery -> 60fps Human-in-the-Loop Takeover -> Zero-Token Regression `TestCase`** loop.

---

## 1. Precision Studio Frameless Design Language

Replacing heavy nested cards and saturated dark dashboards, AeroTest v0.3.0 ships **Paper Light** as its default visual theme with 1-click **Matte Graphite Dark** switching:

| Visual Element | Design Specification & Engineering Value |
| :--- | :--- |
| **Paper Light (Default)** | `#FAFAFA` canvas, `#FFFFFF` panels, crisp `1px` `#E4E4E7` hairline dividers, restrained `#18181B` (Zinc-900) primary ink, and a single `#2563EB` (Blue-600) brand accent—engineered for bright hardware labs and long debugging sessions |
| **Matte Graphite Dark** | Low-glare graphite surfaces and subtle hairlines, toggled in 1 click and persisted automatically |
| **Frameless Single-Screen Shell** | Left `44px` Activity Rail + compact headerless canvas + bottom `24px` Status Bar (live latency, active device, and mode indicators), dedicating **>92% of viewport area** to the 60fps device canvas and live Agent timeline |
| **`⌘K / Ctrl+K` Command Palette** | Instant fuzzy jump to any physical device, AI Preset Skill, TestCase, Plugin, theme switch, or workspace mode without lifting your hands off the keyboard |

---

## 2. Dual-Mode Architecture & 3-Tier Entry Priority

AeroTest serves both **AI Agent-driven exploratory verification** and **fleet-scale enterprise QA operations**. Switch between the two modes at any time via the `44px` Activity Rail or `⌘K`:

1. **AI Agent Workbench**: Left pane for natural-language prompts, Preset Skills, and live SSE step timelines; right pane for the live 60fps device stage (Single-device focus or `2×2` Multi-Device Wall).
2. **Classic Device Cloud**: Full access to the Device Hub live thumbnail grid, hardware debug dock, 12px semantic recorder, `TestSuite` orchestration, RBAC, and audit logs.

### 3-Tier Default Entry Resolution

Workspace admins can set a team default while still honoring each engineer's personal workflow. AeroTest resolves the landing view strictly in this order:

```text
1. Personal Local Override (localStorage: aerotest_entry_mode_override)  [Highest Priority]
        ↓ fallback when unset
2. Workspace Policy (Workspace.defaultEntryMode: "workbench" | "classic")
        ↓ fallback when unset
3. Global Built-In Default ("workbench")                                 [Default]
```

> [!TIP]
> Admins can configure `defaultEntryMode` under **Settings -> Workspace**; individual engineers can lock their personal preference or reset it to inherit the workspace policy at any time.

---

## 3. End-to-End AI Agent Workbench Workflow

### 1. Preset Skills & Natural-Language Runs
Type any natural-language goal into the Workbench prompt box (e.g., *"Cold-launch the shopping app, dismiss onboarding permission dialogs, search for wireless earbuds, and verify the product detail page renders with zero crash logs"*) or pick a **Preset Skill** from installed plugins (such as the bundled *Release First-Screen Check* or *Permission Popup Sweep*):

- Select one or more online Android, iOS, or HarmonyOS NEXT devices;
- Optionally configure `maxSteps` (default `15`, max `100`) and target package/bundle ID;
- Click **Run**: `POST /api/v1/agent/runs` acquires device leases and starts the **AeroTest Agentic Harness**, streaming every `Observe -> Plan -> Act -> Verify` step over **SSE (`GET /api/v1/agent/runs/{id}/events`)** with real-time reasoning, tool arguments, latency, and verification outcomes.

### 2. Mid-Run Steering (`Steer`)
No need to cancel and restart when an agent takes a detour. Send a live **Steer** instruction (`POST /api/v1/agent/runs/{id}/steer`) while the run is active:

- Example: *"Ignore the promo banner, tap Skip in the top-right corner, and log in using test account 13800138000"*;
- Steering messages are injected at high priority into the very next Planner cycle to redirect execution immediately.

### 3. `WAITING_HUMAN` 60fps Human-in-the-Loop Takeover
Whenever the Agent encounters a **slider CAPTCHA, SMS OTP, FaceID / biometric check**, or triggers a **high-risk payment/system guardrail**, the run automatically pauses in `WAITING_HUMAN`:

1. Both the timeline and the device stage top bar highlight the takeover banner with the exact trigger reason;
2. The engineer interacts directly on the live **60fps physical device stream** on the right pane to complete the CAPTCHA, OTP, or confirmation dialog (preserving the active lease with zero reconnect latency);
3. Click **Resume** (`POST /api/v1/agent/runs/{id}/resume`) to hand control back—the Harness immediately re-observes the updated screen and continues the remaining goal.

### 4. Single `60fps` Focus vs. `2×2` Multi-Device Wall
Toggle the right-hand device stage between:
- **Single `60fps` Focus View**: Full-scale H.264 / WebRTC stream with hardware key dock, semantic highlight overlays, and instant direct touch/keyboard control;
- **`2×2` Multi-Device Wall**: Monitor up to 4 heterogeneous devices (e.g., Android + iOS + HarmonyOS NEXT simultaneously) with live run-status badges; click any tile to expand for immediate takeover.

### 5. 1-Click Export to Zero-Token Regression `TestCase`
Once an AI run verifies a flow, click **Export to TestCase** (`POST /api/v1/agent/runs/{id}/export-testcase`):

- AeroTest crystallizes every successful `launchApp`, `tap`, `swipe`, `inputText`, and `pressKey` action into a deterministic `TestCase` complete with semantic selectors (`byId` / `byText` / `byAccessibilityId` plus normalized coordinate fallback);
- Drop the exported `TestCase` directly into a `TestSuite` for nightly CI/CD regression—**running thousands of future checks in milliseconds at zero LLM token cost**.

---

## Further Reading

- [Agentic Harness & Zero-Compile Plugin System](/en/guide/plugins-and-harness)
- [Bidirectional Flexible MCP Guide (Tool Profiles & External Connectors)](/en/guide/mcp-server)
- [AI Self-Healing & Enterprise Test Suites](/en/guide/automation-ai)
