<div align="center">

# AeroTest

**AI-Native Real-Device Cloud Testing & Diagnostics Platform**

*One standalone binary for **Android, iOS (15–26) & HarmonyOS NEXT** — 60fps remote control, deterministic UI-tree automation, built-in network & performance diagnostics, and native AI Agent / MCP integration.*

[![Release](https://img.shields.io/github/v/release/yingshuaichen/aerotest?color=18181b&label=Release)](https://github.com/yingshuaichen/aerotest/releases/latest)
[![Docs](https://img.shields.io/badge/Docs-Official%20Portal-2563eb.svg)](https://yingshuaichen.github.io/aerotest/)
[![Platforms](https://img.shields.io/badge/Platforms-Android%20%7C%20iOS%20%7C%20HarmonyOS-0ea5e9.svg)](#what-is-aerotest)
[![MCP & CLI](https://img.shields.io/badge/AI-Native%20MCP%20%26%20CLI-16a34a.svg)](#open-ecosystem)
[![License](https://img.shields.io/badge/Ecosystem-MIT%20Open-6366f1.svg)](./LICENSE)

**`English`** | [**`简体中文`**](./README.zh-CN.md)

[**Official Docs**](https://yingshuaichen.github.io/aerotest/) · [**Quick Start**](#quick-start) · [**Product Preview**](#product-preview) · [**Editions & Downloads**](#editions--downloads) · [**Open Ecosystem**](#open-ecosystem)

</div>

---

## What is AeroTest?

Mobile engineering and QA teams hit the same three walls every day:

- **Device labs are fragile and heavy** — legacy platforms require Java/JVM, Python `tidevice`, databases, and constant babysitting across Android, iOS, and HarmonyOS NEXT.
- **Debugging takes too many disconnected tools** — remote control rarely ships with live HTTP/HTTPS capture, weak-network simulation, CPU/FPS profiling, and 1-click bug forensics in one place.
- **AI coding agents stop at the mobile screen** — tools like Claude Code, Codex, and Cursor can write mobile code quickly, yet lack a safe, deterministic way to inspect and operate real phones.

**AeroTest brings all three into a single, zero-dependency binary:**

- **Unified Tri-Platform Hardware Engine**: Plug in physical **Android, iOS, and HarmonyOS NEXT** devices for sub-40ms H.264 remote control, self-healing hardware watchdogs, `yadb` + `uiautomator` dual UI-tree capture, and 1:1 simulated overlays on `FLAG_SECURE` screens.
- **1:1:1 AI Omni-Workbench & Deterministic `#E1` Guardrails**: Control real devices with natural language, switch seamlessly between **AI Workbench** and **Classic Mode**, and prevent mid-step popup mis-clicks with `#E1` element handles + `snapshotId` verification.
- **4-Stage Test Engineering Studio & Built-in Diagnostics**: Author YAML cases with live device preview, run multi-device suites with 3-state gates (`passed / failed / not_tested`), monitor CPU/memory/FPS/thermal graphs, capture traffic, and export redacted bug bundles.
- **Embeddable & AI-Ready**: Embed the full studio or a single chromeless device/report view via scoped `?embed=1` iframes, and connect external AI coding tools via unified `aerotest --json` CLI, MCP, and `SKILL.md`.

---

## Product Preview

### AI Omni-Workbench (`1:1:1` Progressive Tri-Pane)
Run natural-language testing tasks from a centered AI console, smoothly expand live device control and UI/plugin panels on demand, and hand off cleanly to a human on login or CAPTCHA.

![AI Omni-Workbench](./docs-site/public/screenshots/01-ai-workbench.png)

### Tri-Platform Device Matrix & 60fps Remote Studio
Manage Android, iOS, and HarmonyOS NEXT phones in one view with live previews, batch app install, 1-to-N sync control, element inspection, and a collapsible Logcat / Shell / Performance / Network dock.

![Physical Device Matrix](./docs-site/public/screenshots/03-device-hub.png)

![60fps Remote Studio](./docs-site/public/screenshots/04-remote-studio.png)

### Built-in Diagnostics Lab
Live CPU, memory, FPS, and battery thermal curves synchronized with HTTP/HTTPS waterfall capture, natural-language API mocking, and weak-network presets.

![Diagnostics Lab](./docs-site/public/screenshots/02-diagnostics-lab.png)

---

## Quick Start

### Step 1: Launch AeroTest in 30 Seconds

**macOS & Linux (`arm64` / `amd64`)**

```bash
curl -fsSL https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.sh | sh
aerotest up
```

**Windows (PowerShell)**

```powershell
irm https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.ps1 | iex
aerotest up
```

**`npx` (Zero-Install)**

```bash
npx aerotest up
# China mirror: npx --registry=https://registry.npmmirror.com aerotest up
```

### Step 2: Open Studio & Plug In a Device

Visit **`http://127.0.0.1:8080`** (passwordless on localhost), plug in an Android, iOS, or HarmonyOS NEXT phone via USB, and start controlling immediately. Run `aerotest doctor` anytime for automated environment checks.

### Step 3: Connect Your AI Coding Agent

```bash
# Install the AeroTest skill for Cursor, Claude Code, Codex, Trae, or Antigravity
aerotest skill install --target cursor

# Query devices or inspect UI trees from any script or agent
aerotest devices --json
```

> Looking for Docker deployment, LAN sharing, HTTPS reverse-proxy setup, or dual-mode `?embed=1` iframe integration? See the [Official Documentation](https://yingshuaichen.github.io/aerotest/guide/getting-started).

---

## Editions & Downloads

AeroTest uses a **Core-Closed, Ecosystem-Open** model: one unified binary ships all tiers and unlocks features in place via offline Ed25519 licenses—no reinstallation or migration required.

| Capability | `Personal` *(Free)* | `Team` | `Enterprise` |
| :--- | :--- | :--- | :--- |
| **Activation** | Free forever, no nag popups + **1-click 14-day Team trial** | Offline `AERO1` license | Offline `AERO1` cluster license |
| **Access & Devices** | `127.0.0.1` localhost · up to **2** USB devices | `0.0.0.0` LAN collaboration · up to **15** devices/host | Unlimited multi-host clusters · PG/Redis HA · K8s |
| **AI, CLI & MCP** | Full AI Workbench (free fallback + BYOK) · local CLI/MCP | Shared team models · team Skill library · LAN CLI/MCP | Private LLM gateway (`vLLM`/`Ollama`) · 5-tier RBAC · audit logs |
| **Test Engineering** | Single YAML case authoring & local trial runs | Full 4-stage Studio · suites · Cron patrols · ChatOps alerts | Multi-workspace isolation · matrix sharding · `/wd/hub` Appium gateway |
| **Embed & Safety** | Localhost `?embed=1` preview · `doctor` · `FLAG_SECURE` overlay | Intranet `full`/`chromeless` iframe · thermal patrol pause | White-label `hideBranding` · smart-PDU power cutoff · SSO & watermarks |

### Direct Downloads (`v1.0.0`)

| Platform | Binary Archive | Checksum |
| :--- | :--- | :--- |
| **macOS Apple Silicon (`arm64`)** | [aerotest_darwin_arm64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/aerotest_darwin_arm64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/SHA256SUMS.txt) |
| **macOS Intel (`amd64`)** | [aerotest_darwin_amd64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/aerotest_darwin_amd64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/SHA256SUMS.txt) |
| **Linux (`amd64`)** | [aerotest_linux_amd64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/aerotest_linux_amd64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/SHA256SUMS.txt) |
| **Linux (`arm64`)** | [aerotest_linux_arm64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/aerotest_linux_arm64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/SHA256SUMS.txt) |
| **Windows (`amd64`)** | [aerotest_windows_amd64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/aerotest_windows_amd64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/SHA256SUMS.txt) |

---

## Open Ecosystem

This public repository (`yingshuaichen/aerotest`) hosts the MIT-licensed open ecosystem around AeroTest:

- **TypeScript Plugin SDK** ([`sdk/`](./sdk/)) — `plugin-runtime.d.ts` & zero-dependency `plugin-client.ts` for building sandboxed 3rd-pane `iframe` companion panels in 10 minutes.
- **Official Plugins** ([`plugins/`](./plugins/)) — Reference plugins such as `i18n-inspector` (live multi-language copy truncation audit).
- **Dual-Habitat Skills** ([`skills/`](./skills/)) — External coding-agent `SKILL.md` skills and built-in exploratory patrol templates (popup cleaner, weak-net 502 walkthrough, crash/network triage, pre-release multi-persona patrol).
- **CI & Embed Examples** ([`examples/`](./examples/)) — GitHub Actions CI gates, dual-mode `?embed=1` demo page, and declarative YAML test cases.

---

## Feedback & Community

- **Official Docs**: [https://yingshuaichen.github.io/aerotest/](https://yingshuaichen.github.io/aerotest/) ([简体中文文档](https://yingshuaichen.github.io/aerotest/zh/))
- **Issues & Device Compatibility**: Click **Copy Diagnostics** on any in-app error card or run `aerotest doctor --json`, then open an issue at [GitHub Issues](https://github.com/yingshuaichen/aerotest/issues).
- **Contributions**: Pull requests for new plugins (`plugins/`), `SKILL.md` workflows (`skills/`), and CI templates (`examples/`) are always welcome.
