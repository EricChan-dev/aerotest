# AI Omni-Workbench (`⌘2`)

The **AI Omni-Workbench** is AeroTest v1.0.1's progressive **`1:1:1` tri-pane console**: start from a clean, centered natural-language command canvas, expand the live 60fps device screen and the right-hand inspector/plugin slot on demand, and switch seamlessly between **AI Workbench** and **Classic Mode**.

![AI Omni-Workbench](/screenshots/01-ai-workbench.png)

---

## 1. Progressive `1:1:1` Tri-Pane Layout & High-Freedom Ergonomics

| Pane | Role | Key Capabilities |
| :--- | :--- | :--- |
| **Pane 1 (Left)** | **AI Conversation & Timeline** | Natural-language goals, step-by-step execution trace, live **Steer** mid-run corrections, Dual-Habitat Skill templates, and 1-click **Export YAML**. |
| **Pane 2 (Center)** | **Live 60fps Device Canvas** | Sub-40ms H.264 stream, visual `#E1` element overlays, protected-screen 1:1 interactive overlay, and instant human takeover. |
| **Pane 3 (Right)** | **UI Inspector & Sandboxed Plugin Slot** | Live compressed UI hierarchy (`#E1`, bounds, resource IDs), network/log sidecar, or any third-party **sandboxed `iframe` companion plugin** built with the MIT TypeScript Plugin SDK. |

Built for all-day debugging comfort across single-screen and multi-monitor desks:

- **Progressive Split-Pane Expansion**: Starts from a clean, centered prompt canvas and unfolds the live phone and inspector panes on demand.
- **Centered Handle Stepless Resizing & Double-Click Reset**: Drag the centered divider handle smoothly to any proportion, and double-click to snap back to equal widths.
- **Edge-Dock Minimize**: Collapse side panels flush to the screen edge whenever you want maximum canvas space.
- **Secondary Display Pop-Out**: Detach the live 60fps phone canvas into an independent window and move it onto a secondary monitor alongside your IDE.
- **Instant AI / Classic Mode Switch**: Switch freely between AI Workbench and Classic remote-control mode without interrupting the active device session.

---

## 2. 4-State Device Control Mutex Lock & Human Takeover

To guarantee that an AI agent and a human engineer never fight over touch events on the same phone, every device session is governed by a strict **4-state control mutex lock**:

| Lock State | Who Owns Touch Input | Behavior |
| :--- | :--- | :--- |
| **`IDLE`** | Unlocked | Device is free for manual inspection, AI runs, or CLI/MCP leases. |
| **`AI_DRIVING`** | AI Agent (Exclusive) | Human clicks on the canvas are safely guarded; you can send **Steer** instructions or click **Take Over** to preempt immediately. |
| **`WAITING_HUMAN`** | Paused for Human | Automatically triggered on SMS OTP, CAPTCHA, biometric prompts, payment confirmations, or detected action loops. |
| **`HUMAN_MANUAL`** | Human Engineer (Exclusive) | Full 60fps manual touch/keyboard control; once finished, click **Hand Back to AI** to resume the remaining assertions without restarting. |

---

## 3. Deterministic `#E1` + `snapshotId` Mis-Click Guardrail

Mobile screens change unpredictably — splash ads dismiss, toast banners appear, or permission dialogs pop up right between perception and click. Pure coordinate clicking (`tap(x, y)`) routinely taps the wrong button.

AeroTest solves this with **deterministic `#E1` element handles bound to a `snapshotId` fingerprint**:

1. Every UI tree capture assigns compact handles (`#E1`, `#E2`, ...) and a cryptographic/monotonic `snapshotId`.
2. When the agent issues `tap(handle="#E1", snapshotId="snap_...")`, the engine verifies that the current screen still matches `snapshotId` (or that the target node's identity and bounds remain valid).
3. If a sudden popup alters the page mid-step, AeroTest **rejects the stale action instead of mis-clicking**, refreshes the snapshot, and lets the agent handle the popup cleanly.

---

## 4. 3rd-Pane Sandboxed Plugin Slot

Pane 3 is an open extension slot powered by the MIT [`sdk/plugin-runtime.d.ts` & `sdk/plugin-client.ts`](https://github.com/yingshuaichen/aerotest/tree/main/sdk):

- Mount domain-specific QA panels (such as the official `i18n-inspector` live copy truncation auditor, test-data generators, or internal ticket drawers) inside a strict sandboxed `iframe`.
- Plugins synchronize automatically with the active device, theme mode, and selected `#E1` UI node over the `aerotest-plugin-v1` `postMessage` channel.
- See [Plugins SDK & Seamless System Embedding](/guide/plugins-and-harness) to build your own 3rd-pane plugin in 10 minutes.

---

## 5. Model Setup: Free Fallback + BYOK

- **Zero-Config Free Fallback**: Fresh AeroTest v1.0.1 installations include a built-in free fallback model quota so you can experience natural-language testing right after `aerotest up`.
- **BYOK (Bring Your Own Key)**: Open **AI Config** to connect OpenAI, DeepSeek, Qwen, Gemini, or private **Ollama / vLLM** endpoints.
- **Team & Enterprise**: `Team` unlocks shared team model profiles; `Enterprise` adds private LLM gateway routing and full audit logs.

::: tip Prefer to drive real devices from Cursor, Claude Code, or Codex?
You don't need a Workbench API key — install the official skill with `aerotest skill install --target cursor` or connect via MCP. See [CLI, MCP & Skills](/guide/mcp-server).
:::
