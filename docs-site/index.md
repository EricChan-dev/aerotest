---
layout: home

hero:
  name: "AeroTest"
  text: "AI-Native Real-Device Cloud Testing Platform"
  tagline: "One standalone binary for Android, iOS (15–26) & HarmonyOS NEXT — featuring a 1:1:1 AI Omni-Workbench, 4-stage Test Engineering Studio, built-in diagnostics, dual-mode ?embed=1 iframes, and Dual-Habitat Skills."
  actions:
    - theme: brand
      text: 30-Second Quick Start →
      link: /guide/getting-started
    - theme: alt
      text: Download v1.0.0
      link: https://github.com/yingshuaichen/aerotest/releases

features:
  - title: 1:1:1 AI Omni-Workbench
    details: Progressive tri-pane AI console with 4-state device control mutex locks, 60fps human takeover on OTP/CAPTCHA, deterministic #E1 + snapshotId mis-click protection, and a sandboxed 3rd-pane plugin slot.
  - title: Zero-Dependency Tri-Platform Engine
    details: Plug in physical Android, iOS (15–26), and HarmonyOS NEXT phones for sub-40ms H.264 remote control, self-healing hardware watchdogs, dual UI-tree capture, and 1:1 FLAG_SECURE overlays.
  - title: 4-Stage Test Engineering Studio
    details: Author YAML cases with live device preview, orchestrate multi-device suites with 3-state gates (passed / failed / not_tested), schedule Cron patrols, and push ChatOps alerts.
  - title: Built-in Diagnostics & Bug Forensics
    details: Monitor live CPU, memory, FPS, and battery thermal curves alongside HTTP/HTTPS waterfall capture, natural-language API mocking, weak-network presets, and 1-click redacted bug bundles.
  - title: Dual-Mode ?embed=1 & Plugin SDK
    details: Embed the full portal or a chromeless single-device/report view via scoped ?embed=1 iframes, and build 3rd-pane companion tools in 10 minutes with the MIT TypeScript Plugin SDK.
  - title: Unified CLI, MCP & Dual-Habitat Skills
    details: Connect Cursor, Claude Code, Codex, Trae, or Antigravity via aerotest --json CLI, 34 tiered MCP tools, and lossless SKILL.md workflows shared across external coding agents and internal QA studios.
---

## Launch in 30 Seconds

```bash
# 1. Install and start the standalone AeroTest v1.0.0 studio (http://127.0.0.1:8080)
curl -fsSL https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.sh | sh
aerotest up

# 2. Check USB drivers, ADB/iOS/HDC readiness, and local health
aerotest doctor

# 3. Install the Dual-Habitat Skill for Cursor, Claude Code, Codex, Trae, or Antigravity
aerotest skill install --target cursor

# 4. Query connected real devices as structured JSON
aerotest devices --json
```

👉 Need Windows PowerShell (`irm`), zero-install `npx`, or Docker deployment? See [30-Second Quick Start](/guide/getting-started).

---

## Inside AeroTest v1.0.0

### AI Omni-Workbench (`1:1:1` Progressive Tri-Pane)

Drive real devices in natural language, switch seamlessly between **AI Workbench** and **Classic Mode**, and inspect live UI trees or 3rd-pane companion plugins side by side.

![AI Omni-Workbench](/screenshots/01-ai-workbench.png)

### Tri-Platform Device Matrix & 60fps Remote Studio

Manage Android, iOS, and HarmonyOS NEXT phones in one view with batch app install, 1-to-N sync control, element inspection, and a collapsible Logcat / Shell / Performance / Network dock.

![Physical Device Matrix](/screenshots/03-device-hub.png)

![60fps Remote Studio](/screenshots/04-remote-studio.png)

### Built-in Diagnostics Lab

Correlate live CPU, memory, FPS, and battery temperature curves with HTTP/HTTPS capture waterfalls, natural-language Mock rules, and overseas weak-network presets.

![Diagnostics Lab](/screenshots/02-diagnostics-lab.png)

---

## Editions (Core-Closed, Ecosystem-Open)

AeroTest v1.0.0 ships a **Core-Closed, Ecosystem-Open** architecture: one unified binary delivers all tiers and unlocks features in place via offline Ed25519 licenses (`AERO1`) — zero reinstallation or data migration. Meanwhile, the [TypeScript Plugin SDK, official plugins, Dual-Habitat `SKILL.md` catalog, and CI/embed examples](https://github.com/yingshuaichen/aerotest) are MIT open source.

| Capability | `Personal` *(Free Forever)* | `Team` *(LAN Collaboration)* | `Enterprise` *(Multi-Site HA)* |
| :--- | :--- | :--- | :--- |
| **Activation** | Free forever + **1-click 14-day Team trial** | Offline Ed25519 `AERO1` license | Offline Ed25519 `AERO1` cluster license |
| **Access & Quota** | `127.0.0.1` localhost · up to **2** USB devices | `0.0.0.0` LAN sharing · up to **15** devices/host | Unlimited multi-host clusters · PG/Redis HA · K8s |
| **AI, CLI & MCP** | Full AI Workbench (free fallback + BYOK) · local CLI/MCP | Shared team models · team Skill library · LAN CLI/MCP | Private LLM gateway (`vLLM`/`Ollama`) · 5-tier RBAC · audit logs |
| **Test Engineering** | Single YAML case authoring & local runs | Full 4-stage Studio · 3-state gates · Cron patrols · ChatOps | Multi-workspace isolation · matrix sharding · `/wd/hub` Appium gateway |
| **Embed & Hardware Safety** | Localhost `?embed=1` preview · `doctor` · `FLAG_SECURE` overlay | Intranet `full`/`chromeless` iframe · thermal patrol pause | White-label `hideBranding` · smart-PDU power cutoff · SSO & watermarks |

::: tip Evaluating Team or Enterprise?
Click **Start 14-Day Team Trial** directly inside AeroTest, read [Editions & Enterprise HA](/guide/enterprise-ha), or contact [chenyingshuaieric@gmail.com](mailto:chenyingshuaieric@gmail.com).
:::
