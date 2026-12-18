<div align="center">

<img src="./docs-site/public/logo.svg" width="56" height="56" alt="AeroTest Logo" />

# AeroTest

**Real-Device Verification Infrastructure for the AI Era**

*AI has dramatically accelerated coding, yet mobile testing and verification still rely heavily on manual effort. AeroTest closes the verification loop on real **Android, iOS & HarmonyOS NEXT** devices with a single zero-dependency binary.*

[![Release](https://img.shields.io/github/v/release/yingshuaichen/aerotest?color=18181b&label=Release)](https://github.com/yingshuaichen/aerotest/releases/latest)
[![Docs](https://img.shields.io/badge/Docs-Official%20Portal-2563eb.svg)](https://yingshuaichen.github.io/aerotest/)
[![Platforms](https://img.shields.io/badge/Platforms-Android%20%7C%20iOS%20%7C%20HarmonyOS-0ea5e9.svg)](#what-is-aerotest--core-philosophy)
[![MCP & CLI](https://img.shields.io/badge/AI-Native%20MCP%20%26%20CLI-16a34a.svg)](#connect-real-phones-to-your-ai-coding-agent-in-60s-mobile-mcp)
[![Offline & Zero Telemetry](https://img.shields.io/badge/100%25%20Offline-Zero%20Telemetry-0f172a.svg)](#privacy--security-100-offline-zero-telemetry-verifiable-by-packet-capture)
[![License](https://img.shields.io/badge/Ecosystem-MIT%20Open-6366f1.svg)](./LICENSE)

**`English`** | [**`简体中文`**](./README.zh-CN.md)

[**Official Docs**](https://yingshuaichen.github.io/aerotest/) · [**60s Mobile MCP**](#connect-real-phones-to-your-ai-coding-agent-in-60s-mobile-mcp) · [**Offline & Privacy**](#privacy--security-100-offline-zero-telemetry-verifiable-by-packet-capture) · [**Product Preview**](#product-preview) · [**Quick Start**](#quick-start) · [**Editions & Downloads**](#editions--downloads) · [**Open Ecosystem**](#open-ecosystem)

</div>

---

## What is AeroTest & Core Philosophy

**AeroTest** is a single-binary, zero-dependency real-device testing and diagnostics platform built for the AI era. It is grounded in four architectural principles:

- **The bottleneck is real-device execution, not code generation** — Large models write mobile code in seconds; the real gap is giving AI and engineers a safe, stable, auditable execution layer over physical Android, iOS, and HarmonyOS NEXT hardware, complete with 4-state control mutex locks and 60fps human takeover on OTP/CAPTCHA flows.
- **Real UI trees first — no blind screenshot token burn** — **Automatically assigns compact numeric labels (like `#E1`, `#E2`) to every button on screen** so AI taps accurately by number without uploading full screenshots every step; verifies the screen hasn't changed right before each click to block popup mis-clicks instantly; protected password and payment screens automatically render a 1:1 interactive overlay for safe clicks.
- **Explore once, crystallize into deterministic engineering assets** — Once an AI exploration succeeds, freeze the verified path into declarative YAML cases and multi-device suites governed by a 4-stage Test Engineering Studio and strict 3-state release gates (`passed / failed / not_tested`).
- **Single zero-dependency binary × open ecosystem** — No external runtimes or databases; start in 30 seconds from one executable while building on an MIT-open TypeScript Plugin SDK and Dual-Habitat `SKILL.md` catalog.

> Read the full architectural thesis in [What is AeroTest](https://yingshuaichen.github.io/aerotest/guide/why-aerotest).

---

## Connect Real Phones to Your AI Coding Agent in 60s (Mobile MCP)

Give **Cursor, Claude Code, Antigravity, and Trae** direct, deterministic control over physical Android, iOS, and HarmonyOS NEXT phones plugged into your machine. Keep `aerotest up` running and connect in 60 seconds:

### Option A: One-Command Auto Setup (Recommended)

```bash
# Auto-detect config, back up safely, and register AeroTest MCP (cursor / claude-code / antigravity / trae)
aerotest mcp install --client cursor
aerotest mcp install --client claude-code
aerotest mcp install --client antigravity
```

### Option B: Copy-Paste MCP JSON Configuration

**Streamable HTTP Mode (Recommended, zero proxy — works with Cursor, Antigravity & any Streamable HTTP MCP client)**:

```json
{
  "mcpServers": {
    "aerotest": {
      "url": "http://127.0.0.1:8080/api/v1/mcp"
    }
  }
}
```

> Defaults to the `standard` profile (32 device & diagnostics tools). Append `?profile=readonly` (12 read-only tools) or `?profile=full` (34 full tools) if needed.

**Local `stdio` Mode (Works with Claude Code & any stdio MCP client)**:

```json
{
  "mcpServers": {
    "aerotest": {
      "command": "aerotest",
      "args": ["mcp"]
    }
  }
}
```

### Typical 3-Step Loop: Code → Verify on Real Phone → Fix

1. **Install & Launch**: Call `install_app` + `launch_app` to push your freshly built `.apk` / `.ipa` / `.hap` onto a real device and open it.
2. **Inspect Real UI Tree / Screenshot**: Call `dump_ui_hierarchy` for compact button numbers (`#E1`, `#E2`) and `snapshotId` stale-page protection (only call `capture_screenshot` when visual inspection is needed).
3. **Test, Triage & Fix**: Drive the flow via `tap` / `input_text` / `batch_actions`, pull crash logs and redacted network evidence with `read_device_logs` / `capture_bug_triage_pack`, patch your code, and re-verify immediately.

> Explore all 34 built-in MCP tools, 3-tier safety profiles, and Dual-Habitat `SKILL.md` guides in [CLI, MCP & Dual-Habitat Skills](https://yingshuaichen.github.io/aerotest/guide/mcp-server).

---

## Privacy & Security: 100% Offline, Zero Telemetry, Verifiable by Packet Capture

> **Keep your physical devices, source code, and test artifacts 100% on your own machine or private intranet.**

- **100% Offline & Air-Gapped Ready**: A single standalone binary with an embedded SQLite database runs device control, 60fps streaming, recording/playback, UI-tree inspection, and reporting completely locally — even with no internet connection at all. Pair with local `Ollama` or `vLLM` for air-gapped AI.
- **Zero Telemetry & Zero Silent Phone-Home**: No device serials, package names, screenshots, UI trees, captured traffic, or usage analytics are ever collected or uploaded, and no cloud account login is required.
- **Verifiable by Packet Capture**: Inspect traffic with Wireshark, Charles, or your corporate egress firewall — unless you explicitly configure an external LLM API or manually run `aerotest upgrade`, AeroTest makes **zero outbound internet requests**.

---

## Product Preview

### 1. AI Omni-Workbench & High-Freedom Workspace
Drive real phones in natural language with live execution traces, mid-run steering, compact button numbering with instant anti-popup mis-click protection, 4-state mutex takeover on login/CAPTCHA, 1-click YAML export, and a sandboxed 3rd-pane plugin slot.

Built for high-freedom ergonomics: progressive split-pane expansion, centered-handle stepless resizing, double-click equal-split reset, edge-dock panel minimize, secondary-display pop-out windows, and instant switching between AI Workbench and Classic Mode.

![AI Omni-Workbench](./docs-site/public/screenshots/01-ai-workbench.png)

### 2. Script Automation Recording, Dual-Mode Playback & 4-Stage Studio *(Foundation for 1-to-N & Batch Automation)*
**Record once on 1 device → reuse your Page & Element Library → replay deterministically across N devices.** Script recording and dual-mode playback form the core foundation for AeroTest's 1-to-N multi-device orchestration, batch operations, and unattended batch automation:
- **Zero-code 15+ event recording on real devices**: Operate one physical phone naturally on the live 60fps right-hand canvas while AeroTest captures semantic steps on the left — including **smart Launcher-to-`launchApp` upgrade**, **continuous `inputText` + backspace aggregation**, swipe/longPress/keyEvent, **drag-and-drop step reordering**, and **one-click visibility/text assertions** — alongside manual YAML editing or 1-click export from AI explorations.
- **Element-Library-First reuse & batch save**: Every tap and input automatically queries your Project's **Page Library & Element Library** first (reusing existing elements with an inline badge) and crops snapshots for newly discovered controls so they can be batch-saved into Pages in one click.
- **Deterministic Dual-Mode Playback (3-tier resilience)**: Replay on any single phone or fan out in parallel across a **1-to-N device matrix** using **Structured Locator → Pure-Go Element Snapshot Image Fallback → AI Self-Healing** (zero CGo/OpenCV dependency).
- **From one recording to batch automation & CI gates**: One recorded YAML workflow immediately drives **parallel multi-device batch regression** (with "Run From This Step" and step disable toggles), **24/7 scheduled Cron patrols**, **strict 3-state release gates** (`passed / failed / not_tested`), pure-Go visual baselines, and Feishu/DingTalk/WeCom/Slack alerts.

![4-Stage Test Engineering Studio](./docs-site/public/screenshots/02-engineering-studio.png)

### 3. Multi-Platform Device Hub & Adaptive Live Wall
Manage physical Android (4.4–15+), iOS (mainstream legacy models through the latest iOS), and HarmonyOS NEXT devices in one workspace with sub-40ms H.264 remote control, **persistent screenshot & screen-recording capture with 1-click sharing**, **built-in remote-control troubleshooting guidance**, concurrent `.apk`/`.ipa`/`.hap` installs, **an adaptive multi-device live wall with 2/3/4-column layout switching (not limited to 2×2) and 1-to-N semantic sync** powered by the same recording & playback engine, and self-healing hardware watchdogs.

![Multi-Platform Device Hub](./docs-site/public/screenshots/03-device-hub.png)

### 4. Deep Diagnostics Lab
Zero-root live CPU, PSS memory, render FPS/Jank, and battery thermal curves synchronized with USB zero-config HTTP/HTTPS capture, natural-language API mocking, 6 overseas weak-network presets, and 1-click redacted Bug Forensics bundles.

![Deep Diagnostics Lab](./docs-site/public/screenshots/04-diagnostics-lab.png)

---

## Quick Start

> Choose **any one** of the three options below. Both `Personal` and `Team` control nodes include a built-in, zero-config single-file SQLite database — all test cases, suites, run histories, screenshots/recordings, and settings are stored locally under `~/.aerotest/` with no external database required.

### Option 1: Download Native Desktop App (Recommended, Double-Click to Launch)

Download the desktop installer for your OS from the [Desktop App Installers table](#desktop-app-installers-v121) below (or [GitHub Releases](https://github.com/yingshuaichen/aerotest/releases)) and launch it directly — no terminal required.

### Option 2: 1-Line Install & Launch (`curl` / `irm`, Auto-Opens Browser)

Once `aerotest up` is ready, it **automatically opens your default browser** (pass `--no-open` on headless hosts or in CI):

```bash
# macOS & Linux (arm64 / amd64)
curl -fsSL https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.sh | sh
aerotest up
```

```powershell
# Windows (PowerShell · amd64 / arm64)
irm https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.ps1 | iex
aerotest up
```

### Option 3: Zero-Install via `npx`

Launch directly via `npx` without installing a binary (also auto-opens your browser; pass `--no-open` to disable):

```bash
npx aerotest up

# Mainland China mirror:
npx --registry=https://registry.npmmirror.com aerotest up
```

**1-Command Self-Upgrade (SHA-256 Verified)**

```bash
aerotest upgrade
```

### Plug In a Device & Start Controlling

`aerotest up` automatically opens **`http://localhost:8080`** (passwordless on localhost, or open directly in the Desktop app). The UI defaults to **Simplified Chinese** and supports **1-click language switching to English** in the top-right corner at any time. Plug in an Android, iOS, or HarmonyOS NEXT phone via USB to start controlling immediately — with **persistent screenshot & screen-recording capture and sharing**, built-in remote-control anomaly guidance right inside the canvas, and `aerotest doctor` for full environment checks anytime.

### Connect Your AI Coding Agent

```bash
# Install the Dual-Habitat AeroTest skill for Cursor, Claude Code, Codex, Trae, or Antigravity
aerotest skill install --target cursor

# Query devices or inspect UI trees from any script or agent
aerotest devices --json
```

> Looking for Docker deployment, LAN sharing, HTTPS reverse-proxy setup, or seamless system embedding (Full & Chromeless)? See the [Official Documentation](https://yingshuaichen.github.io/aerotest/guide/getting-started).

---

## Editions & Downloads

AeroTest uses a **Core-Closed, Ecosystem-Open** model: one unified binary ships all tiers and upgrades in place via offline licenses — zero reinstallation or data migration required.

| Capability | `Personal` *(Free Forever)* | `Team` *(LAN Collaboration)* | `Enterprise` *(Multi-Site HA)* |
| :--- | :--- | :--- | :--- |
| **Activation** | Free forever + **built-in 1-click 14-day Team trial** | Offline license in-place upgrade | Offline cluster license in-place upgrade |
| **Access & Devices** | Localhost (`127.0.0.1`) only · up to **5** local USB devices | LAN team collaboration · up to **2 nodes** (e.g., host + 1 Mac worker for iOS) · up to **15** online devices total | Unlimited distributed `aerotest-agent` node clusters · PG/Redis HA · K8s |
| **AI, CLI & MCP** | Full AI Workbench (free fallback + BYOK) · local CLI/MCP | Shared team models · team Skill library · LAN CLI/MCP | Private LLM gateway (`vLLM`/`Ollama`) · 5-tier RBAC / SSO / audit |
| **Test Engineering** | Full recording, page & multi-modal element library, single/multi-device concurrent playback & test suite execution | Unlocks Cron scheduled patrols, alerts/advanced notifications, 3-state release gates, media & report share links | Multi-workspace isolation · matrix sharding · pure-Go W3C WebDriver gateway |
| **Embed & Safety** | `aerotest doctor` · protected-screen interactive overlay (intranet embed & share links require `Team`+) | Intranet full-site & chromeless dual-mode embed · team share links · thermal patrol auto-pause | White-label seamless embed · smart-PDU physical power cutoff · 5-tier RBAC / SSO / audit & watermarks |

### Desktop App Installers (`v1.3.0`)

| Platform | Primary Installer | Portable / Linux Package | Checksum |
| :--- | :--- | :--- | :--- |
| **macOS Apple Silicon (`arm64`)** | [AeroTest-Desktop-1.3.0-mac-arm64.dmg](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-arm64.dmg) | [AeroTest-Desktop-1.3.0-mac-arm64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-arm64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **macOS Intel (`x64`)** | [AeroTest-Desktop-1.3.0-mac-x64.dmg](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-x64.dmg) | [AeroTest-Desktop-1.3.0-mac-x64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-x64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Windows (`x64`)** | [AeroTest-Desktop-1.3.0-win-x64.exe](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-win-x64.exe) | [AeroTest-Desktop-1.3.0-win-x64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-win-x64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Linux (`x86_64` / `amd64`)** | [AeroTest-Desktop-1.3.0-linux-x86_64.AppImage](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-linux-x86_64.AppImage) | [AeroTest-Desktop-1.3.0-linux-amd64.deb](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-linux-amd64.deb) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |

> Note: `.zip` is a portable archive (unzip and run, no installer required); `AppImage` is a universal single-file Linux format (mark executable and double-click to run); `.deb` is the standard Debian/Ubuntu system package.

### 6-Platform Single-File Binaries (`v1.3.0`)

| Platform | Binary Archive | Checksum |
| :--- | :--- | :--- |
| **macOS Apple Silicon (`arm64`)** | [aerotest-v1.3.0-darwin-arm64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-darwin-arm64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **macOS Intel (`amd64`)** | [aerotest-v1.3.0-darwin-amd64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-darwin-amd64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Linux (`amd64`)** | [aerotest-v1.3.0-linux-amd64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-linux-amd64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Linux (`arm64`)** | [aerotest-v1.3.0-linux-arm64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-linux-arm64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Windows x64 (`amd64`)** | [aerotest-v1.3.0-windows-amd64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-windows-amd64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Windows ARM64 (`arm64`)** | [aerotest-v1.3.0-windows-arm64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-windows-arm64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |

---

## Open Ecosystem

This public repository (`yingshuaichen/aerotest`) hosts the MIT-licensed open ecosystem around AeroTest:

- **UI Extension Plugin SDK** ([`sdk/`](./sdk/) & [`plugins/`](./plugins/)) — Lightweight zero-dependency TypeScript Plugin SDK (`plugin-runtime.d.ts` & `plugin-client.ts`) to build and hot-reload custom 3rd-pane sandbox panels in 10 minutes.
- **10 Official Open-Source Compatibility & Quality Plugins ([`plugins/`](./plugins/))**:

| Category | Plugin | Core Capability & Typical Use Case |
| :--- | :--- | :--- |
| **Compatibility Repair & Audit (6)** | **`rom-compat-doctor`** | Matches Xiaomi HyperOS/MIUI, Huawei EMUI, Honor MagicOS, OPPO ColorOS, vivo OriginOS, HarmonyOS NEXT & iOS 17–26 profiles to scan and dismiss blocking dialogs |
| | **`popup-guard`** | Detects and dismisses splash ads, privacy agreements, install confirmations, and OS permission popups while exporting rule JSON drafts |
| | **`foldable-dpi-guard`** | Audits foldable/cutout screen overflow clipping, notch/Dynamic Island intrusion, bottom nav overlap, and large-font text squeezing |
| | **`ios-harmony-bridge-helper`** | Audits cross-platform interactive locator stability and provides 1-click iOS 17–26 & HarmonyOS `hdc` troubleshooting commands |
| | **`deeplink-scheme-runner`** | Persists team DeepLink / Universal Link lists, launches routes across all 3 platforms, compares before/after snapshots, and exports reports |
| | **`perf-thermal-guard`** | Displays live device health with thermal, wake-lock, DPI, and secure-keyboard soak/concurrency checklists |
| **Quality & Network Diagnostics (3)** | **`i18n-inspector`** | Audits live UI trees for untranslated raw keys, multi-language expansion overflow, and narrow-box truncation with 1-click report copy |
| | **`a11y-touch-auditor`** | Flags undersized touch targets (`< 44px` logical), missing accessibility labels, overlapping hitboxes, and deep view hierarchies |
| | **`api-error-radar`** | Highlights `4xx/5xx` failures and slow requests from live traffic capture with 1-click cURL or Markdown bug summary copy |
| **Ecosystem & Rules (1)** | **`device-quirk-collector`** | Captures redacted device/ROM signatures and dialog traits to generate PR-ready `device-quirks` JSON templates |

- **12 Official Dual-Habitat `SKILL.md` Workflows ([`skills/`](./skills/))** — One `SKILL.md` format to standardize internal QA & compatibility checklists while empowering external AI coding agents (Cursor, Claude Code, Codex, Trae, Antigravity) to verify code directly on physical phones:
  - **External Master Skill (1)**: `aerotest-cli-mcp` (CLI/MCP control guide for external AI coding agents across Android, iOS & HarmonyOS NEXT)
  - **Real-Device Compatibility & OS Adaptation (5)**: `rom-install-permission-compat` (OEM ROM install & multi-layer permission popups), `harmonyos-next-compat-audit` (HarmonyOS NEXT end-to-end migration audit), `ios-17-26-compat-checklist` (iOS 17–26 permissions, safe-area & keyboard checklist), `foldable-and-font-scale-compat` (foldable states & large-font scaling patrol), `secure-screen-payment-fallback` (`FLAG_SECURE` black-screen payment UI-tree verification)
  - **Release Patrol, Fault Tolerance & Flows (4)**: `pre-release-multi-persona-patrol` (multi-device multi-persona pre-release patrol), `first-screen-popup-cleaner` (splash ads & OS permission cleaner), `weak-net-502-fault-walkthrough` (weak-network & 502/timeout resilience walkthrough), `universal-login-env-switch` (parameterized env switching & redacted login template)
  - **Crash Forensics & 1-to-N Regression Triage (2)**: `crash-network-root-cause-triage` (joint crash stack & failed API root-cause triage), `ci-smoke-regression-triage` (3-in-1 automated triage for 1-to-N CI regression failures)
- **5 Open Device Compatibility Rule Packs ([`device-quirks/`](./device-quirks/))** — Declarative compatibility packs covering Xiaomi HyperOS/MIUI, Huawei EMUI/Honor MagicOS, OPPO ColorOS/vivo OriginOS, HarmonyOS NEXT, and iOS 17–26. Supports **local hot-reload from `~/.aerotest/quirks/`** (no rebuild or restart needed) and community PR contributions.
- **CI & Embed Examples** ([`examples/`](./examples/)) — GitHub Actions CI gates, full-site & chromeless embed demo page, and declarative YAML test cases.

---

## Feedback & Community

- **Official Docs**: [https://yingshuaichen.github.io/aerotest/](https://yingshuaichen.github.io/aerotest/) ([简体中文文档](https://yingshuaichen.github.io/aerotest/zh/))
- **Issues & Device Compatibility**: Click **Copy Diagnostics** on any in-app error card or run `aerotest doctor --json`, then open an issue at [GitHub Issues](https://github.com/yingshuaichen/aerotest/issues).
- **Contributions**: Pull requests for new plugins (`plugins/`), `SKILL.md` workflows (`skills/`), and CI templates (`examples/`) are always welcome.
