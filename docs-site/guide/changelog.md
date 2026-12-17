# Changelog

Track official AeroTest releases, new capabilities, and reliability hardening. Upgrade in place anytime with `aerotest upgrade`, or download offline archives and `SHA256SUMS.txt` from [GitHub Releases](https://github.com/yingshuaichen/aerotest/releases).

---

## v1.0.1 (Current Release)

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
