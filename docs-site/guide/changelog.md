# Changelog

Track official AeroTest releases, new capabilities, and reliability hardening. Upgrade in place anytime with `aerotest upgrade`, or download offline archives and `SHA256SUMS.txt` from [GitHub Releases](https://github.com/yingshuaichen/aerotest/releases).

---

## v1.3.0

**Theme: Major Edition Entitlement Upgrade, Enhanced Native iOS & File Manager, 10 Official MIT Plugins, 12 Dual-Habitat Skills & 5 Device-Quirks Rule Packs**

### Key Highlights & Capabilities
- **Major Edition Entitlement Upgrade**:
  - **`Personal` (Free Forever)**: Online physical device limit raised to **5 devices**, with **Test Suites and multi-device parallel execution permanently unlocked** so individual developers and QA engineers can run multi-device regression suites out of the box.
  - **`Team`**: Upgraded to support up to **2 nodes** (e.g., a primary host plus 1 heterogeneous secondary node such as a Mac hosting iOS devices) and up to **15 concurrent online devices**. Scheduled patrols, alert notifications, LAN collaboration, and team sharing continue to be unlocked in `Team` and above.
- **Native iOS & Simulator Enhancements, Device File Manager & Seamless Multi-Tab Stream Pooling**:
  - Strengthened native iOS 17–26 device session handling and iOS Simulator support for higher reliability and smoother responsiveness.
  - Added a built-in **Device File Manager & Transfer Panel** to browse, upload, and download device files directly inside the console.
  - Introduced **multi-tab seamless stream pooling**, smooth multi-viewer control arbitration, and low-latency rendering hardening so multiple browser tabs or teammates viewing the same device stay fluid without stream contention.
- **Open-Source Device Compatibility Rules (5 `device-quirks` Packs) & Hot-Reload Engine**:
  - Published 5 declarative compatibility rule packs in the public repository covering Xiaomi, Huawei/Honor, OPPO/vivo, HarmonyOS NEXT, and iOS 17–26.
  - Loaded **100% offline by default** on the server, with live local override support under `<dataDir>/quirks/` and optional safe on-demand sync to adapt quickly to OEM ROM and OS quirks.
- **10 Official Open-Source Plugins + Automatic `<dataDir>/plugins` Discovery**:
  - Expanded the official zero-build, dual-theme MIT plugin suite to **10 plugins**: **6 compatibility repair & audit plugins** (`rom-compat-doctor`, `popup-guard`, `foldable-dpi-guard`, `ios-harmony-bridge-helper`, `deeplink-scheme-runner`, `perf-thermal-guard`), **3 quality & network diagnostics plugins** (`i18n-inspector`, `a11y-touch-auditor`, `api-error-radar`), and **1 ecosystem rule collector** (`device-quirk-collector`).
  - Added native server support for `ui-panel` and `hybrid` plugin protocols alongside automatic directory scanning of `~/.aerotest/plugins/` (`<dataDir>/plugins`) for drop-in extensibility.
- **12 Official Dual-Habitat `SKILL.md` Workflows for Real-Device Compatibility & Triage**:
  - Shipped **12** MIT Dual-Habitat `SKILL.md` workflows covering **1 external coding-agent master skill** (`aerotest-cli-mcp`), **5 real-device compatibility & OS adaptation skills** (OEM ROM install & multi-layer permission popups, HarmonyOS NEXT migration audits, iOS 17–26 safe-area/permission/keyboard checklists, foldable & large-font scaling patrols, and `FLAG_SECURE` black-screen payment UI-tree verification), **4 release patrol & fault walkthrough skills** (multi-persona patrol, first-screen popup cleanup, weak-net & 502 resilience, and redacted env-switch login), and **2 forensics & 1-to-N CI regression triage skills** (joint crash-stack & API root-cause attribution and 3-in-1 1-to-N regression triage).
- **60-Second Mobile MCP Onboarding & 100% Offline Zero-Telemetry Pledge**:
  - Added a **60-second real-device MCP setup guide** on the homepage and docs for AI coding assistants (Cursor, Claude Code, Antigravity).
  - Published a transparent **100% offline, zero-telemetry, zero-silent-egress** security commitment with self-verification steps for air-gapped and privacy-sensitive environments.

---

## v1.2.1

**Theme: Project Page & Multi-Mode Element Library, Element-First Recorder Reuse, Global Font Size & Real-Device QA Polish**

> Supersedes `v1.2.0` — bundles all 28 real-device QA stability fixes and UX upgrades since `v1.1.0` together with `v1.2.1`'s new Page & Multi-Mode Element Library and Global Font Size capabilities.

### New Features
- **Project → Page Library → Multi-Mode Element Library**:
  - **Manual & One-Click AI Page Capture**: Organize reusable UI pages manually (create, edit, mark common pages, and safely delete pages by moving elements into **Ungrouped** without data loss) or capture an entire live screen in one click — automatically saving a page cover, filtering interactive elements, cropping element thumbnails, generating semantic names via AI (with zero-config heuristic fallback), previewing deduplication (`New / Existing / Update`), and batch-saving into the project.
  - **Multi-Mode Element Persistence & Execution**: Save elements as Structured Locators (`id` / `accessibilityId` / `text` / `xpath`), **Pure-Go Cropped Element Snapshot Image Matching** (`image_only`, zero CGo/OpenCV dependency), or **Dual-Mode Resilience** (`locator_first` with automatic cropped-snapshot image fallback before invoking the AI healer).
- **Automation Recorder Element-Library-First Reuse**: Automatically matches recorded taps and inputs against the active project's Element Library first (displaying a reuse badge inline), crops snapshots for unmatched new elements, and offers one-click batch-saving of newly captured elements into the Page Library when saving a test case.
- **Global Font Size Setting**: Added 3 global typography presets in the top bar — **Compact (`92%`)**, **Standard (`100%`)**, and **Large (`112%`)** — persisted locally without affecting remote-control canvas touch coordinates or split-pane layout ratios.

### Studio, UX & Stability Upgrades (since v1.1.0)
- **Simplified Chinese Default & Light/Dark Theme Polish**: Fresh startups now default to Simplified Chinese with a 1-click EN/ZH toggle in the top-right header, paired with refined Light/Dark contrast and readability across the console.
- **Upgraded Live Automation Recorder**: Expanded coverage to 15+ event types with **automatic app-launch detection**, **continuous text-input aggregation**, **drag-and-drop step reordering**, and **full assertion event recording**.
- **Live 60fps Device Canvas Linked in Test Studio**: The right-hand pane of the 4-Stage Test Engineering Studio stays linked to a live 60fps real-device screen for true WYSIWYG authoring, recording, and breakpoint debugging.
- **Persistent Screen Recording & Media History Library**: Capture screenshots and screen recordings directly from the remote-control canvas with automatic persistence under `~/.aerotest/` (or Docker `/data` volume), browsable history, and 1-click download/sharing.
- **Auto-Open Browser on `aerotest up` & 28 Real-Device QA Fixes**: Automatically opens your default browser once the local server is ready (pass `--no-open` in headless or CI environments), along with 28 real-device stability, streaming, and workflow fixes.

---

## v1.1.0

**Theme: Native Desktop App Distribution, `npx` Zero-Install, English-First i18n & Remote-Control UX Polish**

### New Features & Distribution
- **Native Desktop App Installers (macOS / Windows / Linux)**: Official signed-ready desktop bundles for macOS Apple Silicon (`AeroTest-Desktop-1.1.0-mac-arm64.dmg` / `.zip`), macOS Intel (`AeroTest-Desktop-1.1.0-mac-x64.dmg` / `.zip`), Windows x64 (`AeroTest-Desktop-1.1.0-win-x64.exe` / `.zip`), and Linux (`AeroTest-Desktop-1.1.0-linux-x86_64.AppImage` / `AeroTest-Desktop-1.1.0-linux-amd64.deb`).
- **6-Platform Single-File Binaries & `npx aerotest up`**: Unified versioned release archives (`aerotest-v1.1.0-{darwin,linux,windows}-{arm64,amd64}`) with `SHA256SUMS.txt`, plus official npm package `aerotest@1.1.0` for zero-install startup (`npx aerotest up` and `npx --registry=https://registry.npmmirror.com aerotest up`).
- **English-First UI with 1-Click Chinese Toggle**: Defaults to English on fresh startup for global teams, with a 1-click switch to Simplified Chinese in the top-right header.
- **In-Canvas Remote-Control Anomaly Guidance**: Detects stream stalls, unauthorized USB debugging, WDA/HDC disconnects, and secure-screen conditions directly inside the remote-control canvas and displays step-by-step recovery guidance.
- **Multi-Device Wall 2 / 3 / 4-Column Switching**: Added 1-click 2-column, 3-column, and 4-column density controls on the adaptive multi-device live wall so teams can inspect any number of physical phones comfortably across laptop and ultrawide screens.

### Fixes & Installer Improvements
- **Installer Script Alignment**: Updated `scripts/install.sh` and `scripts/install.ps1` to resolve the latest GitHub Release tag automatically, verify against authoritative `SHA256SUMS.txt`, and guarantee the unified `aerotest` CLI entry point.

---

## v1.0.1

**Theme: Production Reliability Hardening, Zero-Config AI Onboarding & Workbench Polish**

### New Features & Experience Upgrades
- **Progressive `1 → 2 → 3` Tri-Pane Workbench**: Starts in a clean, centered AI prompt view and smoothly expands into a 60fps device canvas and 3rd-column inspector/plugin slot on demand. Includes centered drag handles, double-click equal-split reset, edge-docked panel minimize, pop-out secondary window, and 1-click toggle between **AI Workbench Mode** and **Classic Mode**.
- **Built-In Free Fallback Model & First-Run Onboarding**: Start driving devices in natural language and using 1-click AI auto-diagnosis right after `aerotest up` without configuring an API key first, while retaining instant BYOK and on-prem `Ollama / vLLM` switching.
- **Site-Wide 3-Tier Error Cards & 1-Click AI Auto-Diagnosis**: Unified error experience across the entire platform — plain-language explanation & guidance, collapsible sanitized raw stack with 1-click copy, and 1-click AI root-cause diagnosis.
- **1-Click Health Check & Atomic Self-Update**: Added `aerotest doctor` (with `--json`) for full-stack host/device diagnostics and `aerotest upgrade` for SHA-256 verified, mirror-accelerated atomic in-place upgrades.
- **Built-In 14-Day Team Free Trial**: Activate a 14-day `Team` trial directly inside the UI to evaluate LAN multi-user sharing and the complete 4-Stage Studio.
- **Minimal Handle-Based Control & Popup Drift Guard**: Assigns compact numeric handles (`#E1`, `#E2`) to live UI trees and verifies `snapshotId` consistency before every tap so surprise ads or OS dialogs are intercepted before causing misclicks.
- **Unlimited Adaptive Multi-Device Live Wall & 1-to-N Sync**: Lifts fixed 2×2 grid limits to monitor arbitrary device counts with semantic 1-to-N control and red-pulse anomaly alerts on crashes or `5xx` errors.

### Stability & Hardening
- **1:1 Simulated Interactive Overlay for `FLAG_SECURE` Black Screens**: Automatically detects protected password/payment windows on Android and renders a clickable 1:1 transparent overlay (toggleable in settings).
- **Disconnect Debounce, Single-Device Self-Healing & Frontend Black-Screen Watchdog**: Silently absorbs brief USB jitter, recovers stalled single-device services without affecting sibling devices, and automatically revives suspended browser decoders with fresh IDR keyframes.
- **Automatic Plain-HTTP LAN Stream Fallback**: Automatically switches to a compatible streaming decoder on non-HTTPS LAN origins while unlocking full WebCodecs 60fps hardware decoding over HTTPS.
- **HarmonyOS NEXT Enhancements**: Hardened `hdc` discovery, ArkWeb WebView CDP inspection, transparent remote HDC tunnels, and latest-frame-first queue management.
- **3-State Release Gate Hardening**: Strictly separates `Pass / Fail / Untested` with automatic zero-traffic and all-skipped guards to eliminate false-green CI runs.

---

## v1.0.0 (Initial Unified Release)

**Theme: Single-Binary Multi-Platform Engine, AI-Native Workbench & Open Ecosystem**

### Core Capabilities
- **Unified Single-File Binary**: Native builds for macOS, Linux, and Windows (`arm64` / `amd64`) with zero external runtime dependencies, embedded local storage, and seamless Enterprise scaling to PostgreSQL + Redis HA clusters.
- **Unified Android, iOS & HarmonyOS NEXT Coverage**: Sub-40ms 60fps remote control, batch installs (`.apk` / `.ipa` / `.hap`), transparent remote device tunnels (`aerotest connect`), and macOS 1-click managed iOS WDA launch.
- **4-State Device Mutex Lock & Human Takeover**: Full `IDLE` / `AI_DRIVING` / `WAITING_HUMAN` / `HUMAN_MANUAL` state machine with seamless human intervention for OTPs, CAPTCHAs, and biometrics.
- **4-Stage Test Engineering Studio & CI Gates**: Visual + declarative YAML editing, manual + AI dual-track assertions, step disable & "Run From Here", pure-Go visual regression (`assertVisual`), Cron patrols, multi-channel ChatOps alerts (Feishu, DingTalk, WeCom, Slack, Webhook), and JUnit XML reporting.
- **Deep Diagnostics Lab**: Real-time performance curves (CPU, memory, FPS, battery temperature), zero-proxy network capture with natural-language Mock, network throttling, and 1-click sanitized forensics bundle export.
- **Open Plugin & Dual-Habitat Skill Ecosystem (MIT)**: TypeScript sandbox plugin SDK (`aerotest-plugin-v1`), Streamable HTTP & stdio MCP Server (12/32/34 tools across 3 permission profiles), dual-habitat `SKILL.md` installer (Cursor, Claude Code, Codex, Trae, Antigravity), and full-app/frameless system embedding.
- **Editions & Enterprise Security**: Single-binary in-place `Personal` / `Team` / `Enterprise` unlocking via offline Ed25519 `AERO1` licenses, 5-tier RBAC, pure-Go `/wd/hub` W3C WebDriver gateway, and `≥ 42°C` thermal battery protection.
