# What is AeroTest

**AeroTest** is an **AI-native real-device testing and diagnostics infrastructure** built in a single, zero-dependency binary for physical **Android, iOS, and HarmonyOS NEXT** phones.

Rather than treating AI as a chat sidebar bolted onto a screen-mirroring viewer, AeroTest rethinks mobile testing from the hardware transport layer up — unifying real-device control, deterministic UI-tree protocols, human-in-the-loop takeover, built-in network/performance diagnostics, and 4-stage YAML test engineering in one workspace.

---

## 1. Rethinking Mobile Testing in the AI Era

Across mobile engineering and QA teams, test automation has gone through two distinct waves — and both hit structural walls when confronted with real phones in production release cycles.

### Why the Pure-Script Era Broke Down

Hand-written UI automation scripts were designed for static, predictable layouts. On modern mobile apps, they suffer from four compounding costs:

- **Fragile maintenance**: Minor layout refactors, A/B experiments, dynamic marketing banners, or localized text shifts break brittle locators and force teams to spend more time repairing scripts than testing new features.
- **Tri-platform fragmentation**: Maintaining separate device stacks, runtimes, and selector dialects across Android, iOS, and HarmonyOS NEXT multiplies infrastructure overhead.
- **Disconnected debugging**: When a script fails on a remote phone, logs alone rarely explain why. Engineers still have to reproduce the issue manually with separate proxy tools, profilers, and screen recorders.
- **Heavy lab operations**: Multi-service device labs with external databases and language runtimes are slow to deploy and fragile under 7×24 USB workloads.

### Why Pure Vision-Screenshot Agents Fall Short on Real Hardware

Large models can now write code and reason about user flows in seconds, which led to a second wave: feeding raw screenshots into a vision model and clicking raw `(x, y)` coordinates. On physical phones, that approach hits four hard limits:

- **High latency and token burn**: Sending full-resolution screenshots on every step inflates inference cost and turnaround time, making multi-device regression suites economically and operationally impractical.
- **Unpredictable mis-clicks under UI volatility**: Mobile screens change asynchronously — splash ads dismiss, permission prompts appear, and toasts animate in the milliseconds between perception and action. Blind coordinate taps routinely hit the wrong control.
- **Black screens on protected flows**: Banking, payment, and credential pages enforce `FLAG_SECURE`, returning blank frames where vision-only agents go completely blind.
- **No safe boundary for human intervention or CI repeatability**: Purely probabilistic agents stall on SMS OTPs, CAPTCHAs, or biometric checks, and re-running natural-language prompts on every PR is neither deterministic nor auditable.

---

## 2. How AeroTest Bridges the Gap: Four Architectural Pillars

AeroTest starts from a simple thesis: **in the AI era, the bottleneck is no longer writing test code — it is giving AI (and engineers) a safe, deterministic, observable real-device execution layer that crystallizes exploration into engineering assets.**

### Pillar 1: Zero-Dependency Multi-Platform Hardware Foundation

A single pure-Go binary (`aerotest`) connects directly to physical **Android, iOS, and HarmonyOS NEXT** devices with no external runtimes or databases:

- **Sub-40ms H.264 remote control** with bounded frame queues that keep latency and memory flat over long sessions.
- **6-state self-healing hardware watchdog** and a **4+1 legacy compatibility ladder** to recover gracefully from USB glitches, restricted ROMs, and older devices.
- **Built-in Deep Diagnostics Lab** right beside the live screen: zero-root CPU/PSS/FPS/thermal oscilloscopes, USB zero-config HTTP/HTTPS capture with SSL-Pinning auto-passthrough, natural-language API mocking, 6 overseas weak-network presets, and 1-click redacted Bug Forensics bundles.

### Pillar 2: Compact Button Numbering & Anti-Popup Mis-Click Protection

AeroTest prioritizes **real native UI hierarchies** (augmented by WebView CDP for hybrid H5 pages) over blind screenshot polling:

- **Automatic numeric labels for every button**: Compresses verbose accessibility trees into clean, short numeric labels (such as `#E1`, `#E2`) so AI simply taps by number — cutting token overhead dramatically without uploading full screenshots on every step.
- **Pre-click screen-change verification**: Before executing every click, the engine verifies whether the screen still matches the captured state (backed internally by a snapshot identifier). If a sudden popup, ad countdown, or system dialog alters the screen mid-step, AeroTest **immediately blocks the stale click**, refreshes the screen state, and lets AI dismiss the popup cleanly.
- **1:1 `FLAG_SECURE` interactive overlay**: On protected banking or password screens where hardware video is intentionally blacked out, AeroTest renders a synchronized 1:1 interactive overlay from the live UI tree so verification never goes blind.

### Pillar 3: Human-in-the-Loop Mutex Takeover

AI and humans should collaborate on the same physical phone without ever fighting over touch events. Every device session is governed by a strict **4-state control mutex lock**:

| Lock State | Touch Ownership | Operational Role |
| :--- | :--- | :--- |
| **`IDLE`** | Unlocked | Ready for manual debugging, AI sessions, or CLI/MCP leases. |
| **`AI_DRIVING`** | AI Agent (Exclusive) | Canvas mis-touch protection is active; engineers can send mid-run **Steer** instructions or preempt at any time. |
| **`WAITING_HUMAN`** | Paused for Human | Automatically triggered on SMS OTPs, CAPTCHAs, biometric prompts, payment confirmations, or detected action loops. |
| **`HUMAN_MANUAL`** | Human Engineer (Exclusive) | Full 60fps manual control; click **Hand Back to AI** once cleared to resume remaining steps without restarting. |

### Pillar 4: From Exploration to 4-Stage Deterministic Engineering

Exploratory AI runs are ideal for discovering paths and diagnosing edge cases, while release pipelines demand repeatability and auditability. AeroTest connects both in one continuous loop:

1. **Explore**: Run tasks from the `1:1:1` AI Omni-Workbench, or connect external coding agents (**Cursor, Claude Code, Codex, Trae, Antigravity**) via unified `aerotest --json` CLI, 34 tiered MCP tools, and Dual-Habitat `SKILL.md` workflows.
2. **Diagnose**: Inspect live network waterfalls, inject natural-language Mock rules or weak-network profiles, and export redacted Bug Forensics bundles whenever anomalies surface.
3. **Crystallize**: Freeze any verified AI or manual session into declarative YAML test cases with one click.
4. **Gate**: Manage cases inside the **4-Stage Test Engineering Studio** with live device preview, multi-device suites, strict 3-state release verdicts (`passed` / `failed` / `not_tested`), pure-Go visual regression baselines, scheduled Cron patrols, ChatOps alerts, and CI JUnit gates (`aerotest run --wait --junit`).

---

## 3. Core-Closed, Ecosystem-Open

AeroTest ships as **one unified binary** across `Personal` (free forever + 1-click 14-day Team trial), `Team` (LAN collaboration), and `Enterprise` (multi-site HA clusters), unlocking tiers in place via offline Ed25519 `AERO1` licenses with zero reinstallation.

Around the core engine, the **TypeScript Plugin SDK** (for sandboxed 3rd-pane `iframe` panels), **official plugins**, **Dual-Habitat `SKILL.md` catalog**, and **CI & Seamless System Embedding examples** are fully **MIT open source**.

---

## Next Steps

- Launch your local studio in 30 seconds: [30-Second Quick Start](/guide/getting-started)
- Explore the `1:1:1` console and mutex takeover: [AI Omni-Workbench](/guide/agent-workbench)
- Connect Cursor, Claude Code, Codex, Trae, or Antigravity: [CLI, MCP & Skills](/guide/mcp-server)
