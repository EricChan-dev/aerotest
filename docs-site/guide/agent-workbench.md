# AI Omni-Workbench (`⌘2`)

The **AI Omni-Workbench** is AeroTest v1.3.0's progressive **`1:1:1` tri-pane console**: start from a clean, centered natural-language command canvas, expand the live 60fps device screen and the right-hand inspector/plugin slot on demand, and switch seamlessly between **AI Workbench** and **Classic Mode**.

![AI Omni-Workbench](/screenshots/01-ai-workbench.png)

---

## 1. Progressive `1:1:1` Tri-Pane Layout & High-Freedom Ergonomics

| Pane | Role | Key Capabilities |
| :--- | :--- | :--- |
| **Pane 1 (Left)** | **AI Conversation & Timeline** | Natural-language goals, step-by-step execution trace, live **Steer** mid-run corrections, Dual-Habitat Skill templates, and 1-click **Export YAML**. |
| **Pane 2 (Center)** | **Live 60fps Device Canvas** | Sub-40ms H.264 stream, visual button-number overlays (like `#E1`), protected-screen 1:1 interactive overlay, and instant human takeover. |
| **Pane 3 (Right)** | **UI Inspector & Sandboxed Plugin Slot** | Live compressed UI hierarchy (button numbers, bounds, resource IDs), network/log sidecar, or any third-party **sandboxed `iframe` companion plugin** built with the MIT TypeScript Plugin SDK. |

Built for all-day debugging comfort across single-screen and multi-monitor desks:

- **Progressive Split-Pane Expansion**: Starts from a clean, centered prompt canvas and unfolds the live phone and inspector panes on demand.
- **Centered Handle Stepless Resizing & Double-Click Reset**: Drag the centered divider handle smoothly to any proportion, and double-click to snap back to equal widths.
- **Edge-Dock Minimize**: Collapse side panels flush to the screen edge whenever you want maximum canvas space.
- **Secondary Display Pop-Out**: Detach the live 60fps phone canvas into an independent window and move it onto a secondary monitor alongside your IDE.
- **Instant AI / Classic Mode Switch**: Switch freely between AI Workbench and Classic remote-control mode without interrupting the active device session.
- **Global Font Size Setting**: Choose between **Compact (`92%`)**, **Standard (`100%`)**, and **Large (`112%`)** typography presets directly from the top bar (persisted locally without affecting remote canvas touch coordinates or split-pane ratios).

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

## 3. Compact Button Numbering & Anti-Popup Mis-Click Protection

Mobile screens change unpredictably — splash ads dismiss, toast banners appear, or permission dialogs pop up right between reading the screen and clicking. Pure screenshot + coordinate clicking (`tap(x, y)`) burns tokens on every step and routinely taps the wrong button.

AeroTest solves this with **compact button numbering paired with pre-click screen-change verification**:

1. **Automatic numeric labels for every button**: Each UI tree snapshot assigns short numeric labels (like `#E1`, `#E2`) to every interactive control and records the current screen snapshot ID (`snapshotId`). AI simply clicks by number without uploading full screenshots every step.
2. **Pre-click screen verification**: When AI issues an action (such as `tap(handle="#E1", snapshotId="snap_...")`), the engine verifies right before tapping that the live screen still matches what AI saw.
3. **Instant mis-click blocking on popups**: If a sudden popup alters the screen mid-step, AeroTest **immediately blocks the stale click**, refreshes the screen state, and lets AI dismiss the popup cleanly before continuing.

---

## 4. 3rd-Pane Sandboxed Plugin Slot

Pane 3 is an open extension slot powered by the MIT [`sdk/plugin-runtime.d.ts` & `sdk/plugin-client.ts`](https://github.com/yingshuaichen/aerotest/tree/main/sdk):

- Mount domain-specific QA panels (such as the official `i18n-inspector` live copy truncation auditor, test-data generators, or internal ticket drawers) inside a strict sandboxed `iframe`.
- Plugins synchronize automatically with the active device, theme mode, and selected `#E1` UI node over the `aerotest-plugin-v1` `postMessage` channel.
- See [Plugins SDK & Seamless System Embedding](/guide/plugins-and-harness) to build your own 3rd-pane plugin in 10 minutes.

---

## 5. Model Setup: Free Fallback + BYOK

- **Zero-Config Free Fallback**: Fresh AeroTest v1.3.0 installations include a built-in free fallback model quota so you can experience natural-language testing right after `aerotest up`.
- **BYOK (Bring Your Own Key)**: Open **AI Config** to connect OpenAI, DeepSeek, Qwen, Gemini, or private **Ollama / vLLM** endpoints.
- **Team & Enterprise**: `Team` unlocks shared team model profiles; `Enterprise` adds private LLM gateway routing and full audit logs.

::: tip Prefer to drive real devices from Cursor, Claude Code, or Codex?
You don't need a Workbench API key — install the official skill with `aerotest skill install --target cursor` or connect via MCP. See [CLI, MCP & Skills](/guide/mcp-server).
:::
