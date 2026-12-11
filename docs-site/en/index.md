---
layout: home

hero:
  name: "AeroTest"
  text: "Zero-Dependency Tri-Platform Device Cloud & Native AI MCP Runtime"
  tagline: "One ~17–28MB static pure-Go binary (7.5MB agent, CGO_ENABLED=0) · 1-second Android / iOS / HarmonyOS NEXT device sharing · Native MCP Server for Claude Code, Cursor, Trae & Antigravity with 60fps Human-in-the-Loop hot takeover · Open-Core Enterprise Security & HA."
  actions:
    - theme: brand
      text: Get Started in 30s →
      link: /en/guide/getting-started
    - theme: alt
      text: AI Agent Workbench (v0.3.0)
      link: /en/guide/agent-workbench
    - theme: alt
      text: Bidirectional MCP
      link: /en/guide/mcp-server
    - theme: alt
      text: Why AeroTest?
      link: /en/guide/why-aerotest

features:
  - icon: ⚡
    title: ~17–28MB Single Binary, 7.5MB Agent, Zero Dependencies
    details: 100% CGO_ENABLED=0 static Go executable embedding a React 19 studio, pure-Go SQLite, and an in-process zero-copy memory bridge. No Java, Node.js, MySQL, or RethinkDB—share physical devices in 1 second.
  - icon: 🤖
    title: AI Agent Workbench, Harness & Bidirectional MCP (v0.3.0)
    details: Frameless Precision Studio (Paper Light / Matte Graphite, 44px Activity Rail & ⌘K) with Observe→Plan→Act→Verify Harness, zero-compile plugins, and Bidirectional MCP (Outbound Profiles + Inbound Connectors)—featuring mid-run Steer, 60fps Human Takeover, and zero-token TestCase export.
  - icon: 📱
    title: Android · iOS · HarmonyOS NEXT Unified
    details: Native protocol stacks for Android ADB + Scrcpy 2.7 (48kHz stereo audio), low-latency tuned pure-Go iOS usbmuxd + WDA, and HarmonyOS NEXT hdc (.hap install, uitest layout dump, Hilog).
  - icon: 🛡️
    title: 4+1 Legacy Fallback & Battery Anti-Swelling Watchdog
    details: Seamless fallback to Android 4.4+ screencap JPEG, MIUI/vivo/OPPO SecurityException hot-recovery, FLAG_SECURE detection banner, plus >=42°C thermal & >72h full-charge alerts with smart-plug power cutoff webhooks.
  - icon: 🧪
    title: Explore -> Standardize -> Self-Heal Loop
    details: 12px non-blocking semantic recorder, Setup -> Cases -> Teardown TestSuites, ${var} regex capture, Popup Watchers, 1-to-N cross-OS semantic sync, YAML GitOps, and CI Webhook offline HTML matrix reports.
  - icon: 🏢
    title: Financial Air-Gap Compliance & Pure-Go PG + Redis HA
    details: Scale to stateless multi-replica clusters with dynamic anti-leakage blind screen watermarks, borrowing approvals, immutable audit logs, 5-tier RBAC, OIDC/LDAP SSO, and 30-minute air-gapped intranet delivery.
---

## One-Line Quick Start (Including Native AI MCP)

Plug in any physical Android, iOS, or HarmonyOS device and launch a complete remote lab and AI Agent runtime in seconds:

```bash
# Option 1: Zero-config local single binary (opens http://127.0.0.1:8080 with loopback passwordless auth)
./bin/aerotest-server

# Option 2: Connect Claude Code / Cursor / Trae / Antigravity via built-in MCP stdio subcommand
./bin/aerotest-server mcp --server http://127.0.0.1:8080 --workspace default

# Option 3: Production multi-replica PostgreSQL + Redis + Nginx HA cluster
docker compose -f docker-compose.ha.yml up -d
```

---

## Open-Core Community vs. Enterprise Feature Matrix

AeroTest delivers an uncrippled **100% Apache-2.0 Open-Source Community Core** for individual developers and agile squads, paired with **Enterprise Governance & High-Availability** capabilities for regulated financial institutions, global mobile teams, and large hardware labs:

| Dimension | Community Edition (`Apache-2.0`) | Enterprise / Self-Hosted Commercial (`Enterprise`) |
| :--- | :--- | :--- |
| **Primary Mission** | **Zero-friction setup, instant developer desktop & LAN sharing, and AI Agent mobile exploration** | **CISO security audit compliance, multi-site hardware fleet orchestration, and unattended CI gates** |
| **Deployment & Store** | Single-binary `aerotest-server` + embedded pure-Go SQLite + Desktop `local` / `lan_share` | **PostgreSQL + Redis multi-replica stateless HA**, `docker-compose.ha.yml`, Kubernetes Helm Chart |
| **Fleet Scale & Hardware Care** | Full Android + iOS + HarmonyOS NEXT (`hdc`) 60fps remote control, live audio, and full debug dock | Unlimited multi-site `7.5MB` `aerotest-agent` horizontal scale, **1-to-N cross-resolution semantic sync**, **Battery >=42°C / >72h anti-swelling watchdog & smart-plug power cutoff webhooks** |
| **AI MCP & Automation** | **Native `MCP Server` (`stdio` + Streamable HTTP)**, 12px semantic recorder, standard test playback, BYOK AI assistant | High-concurrency multi-device `TestSuite` matrix execution, CI/CD Webhook gates, **on-premise private LLM (`vLLM` / `Ollama`) centralized self-healing gateway** |
| **Security & Governance** | Loopback passwordless direct connect, LAN admin password protection | **Dynamic anti-leakage blind screen watermarks**, **immutable security audit logs**, **device borrowing approval workflows**, Enterprise SSO (`OIDC` / `LDAP`), multi-tenant workspaces & 5-tier RBAC |

---

## Competitor Comparison Matrix (AeroTest v0.3.0 vs. Alternatives)

| Evaluation Dimension | **AeroTest v0.3.0** | **OpenSTF / DeviceFarmer** | **Sonic Cloud** | **Legacy Consumer Cloud Phones** |
| :--- | :--- | :--- | :--- | :--- |
| **Deployment Footprint & Runtime Stack** | **Single ~17–28MB static binary** (`CGO_ENABLED=0`, `7.5MB` Agent); built-in pure-Go SQLite, zero external runtimes | Heavy 4-runtime stack (pinned Node.js + RethinkDB + ZeroMQ + Protobuf + GraphicsMagick + `minicap.so`) | Multi-service stack (Java Spring Boot + MySQL + broker/registry + external driver dependencies) | Closed SaaS or locked proprietary ARM board appliances |
| **Tri-Platform Physical Hardware**<br>*(Android + iOS + HarmonyOS)* | **Native Tri-Platform**: Android + pure-Go iOS (`usbmuxd` + `WDA`) + **HarmonyOS NEXT (`hdc` / `.hap` / `uitest` / `hilog`)** & HarmonyOS 2.0–4.2 | Android only (no unified native iOS or HarmonyOS NEXT architecture) | Android & iOS (lacks native HarmonyOS NEXT `hdc` + `uitest` unified UI hierarchy stack) | Virtualized cloud ARM Android containers only; **no iOS, no HarmonyOS, no local carrier SIMs** |
| **Native AI Coding MCP & Human-in-the-Loop** | **Built-in 15-Tool MCP Server** + **60fps live browser observation & hot takeover** + **1-click zero-token `TestCase` crystallization** | No native MCP Server or human-AI handover workflow | No native MCP Server or live human-in-the-loop takeover | No MCP runtime, no UI accessibility tree, no CI test export |
| **Legacy Android 4.4+ & Custom ROM Resilience** | **4+1 encoder fallback ladder + `screencap` floor**; auto-detects MIUI/vivo/OPPO `SecurityException` and hot-switches to `adb shell input` | Precompiled NDK `minicap.so` hooks private C++ symbols that segfault on newer Android versions | Headless IVI / set-top boxes without HW H.264 encoders frequently fail | Fixed cloud AOSP images; cannot reproduce OEM ROM bugs or hardware peripherals |
| **Backpressure & Live Audio** | **Scrcpy 2.7 48kHz stereo audio** + **WebCodecs GPU / Pion WebRTC P2P** + **constant-memory slow-consumer frame dropper** | MJPEG image flood (`15–30 Mbps/device`), no audio, unbounded queues risk server OOM | H.264 video stream without single-binary embedded Pion WebRTC P2P hot-switch | WAN WebRTC throttled by subscription tier |
| **Financial Security & Hardware Protection** | **`FLAG_SECURE` auto-detection + blind watermarks + borrowing approvals + audit logs** + **battery thermal/swelling watchdog** | No blind watermarks, no borrowing approvals, no battery thermal watchdog | Basic auth; lacks `FLAG_SECURE` CISO workflow and anti-swelling power webhooks | Uploading unreleased builds to public cloud violates financial air-gap policies |

---

## Strategic Playbooks & Documentation Hub

| Guide | Audience | Highlights |
| :--- | :--- | :--- |
| **[Why AeroTest? (Architectural Gap)](/en/guide/why-aerotest)** | VPs of Eng, Architects & QA Leads | Zero-VM static binary vs. 4-runtime Jenga stack, `context.Context` cascade cleanup vs. 6-hop zombies, constant-memory H.264 backpressure vs. MJPEG OOM, and the Explore -> Standardize -> Self-Heal loop. |
| **[AI Agent Workbench & Precision Studio (v0.3.0)](/en/guide/agent-workbench)** | AI / Mobile QA Engineers | Frameless Paper Light / Matte Graphite UI, Dual-Mode 3-tier entry priority, live SSE timeline, mid-run Steer, `WAITING_HUMAN` 60fps takeover & 2×2 device wall. |
| **[Agentic Harness & Zero-Compile Plugins (v0.3.0)](/en/guide/plugins-and-harness)** | Platform Architects / QA Leads | `Observe→Plan→Act→Verify` engine, 75%+ UI tree compression, payment/CAPTCHA/loop guardrails, offline heuristic fallback, and `preset-skill` / `webhook-tool` / `script-runner` plugins. |
| **[Bidirectional Flexible MCP Guide](/en/guide/mcp-server)** | DevEx & AI Mobile Engineers | Copy-paste configs for Claude Code, Cursor, Trae & Antigravity, 4 Outbound Tool Profiles, dynamic `plugin_*` tools & Inbound external MCP connectors (`ext_<slug>__<tool>`). |
| **[Device Lab Hardware BOM & Anti-Swelling](/en/guide/hardware-lab-bom)** | Lab Admins & Engineering Managers | 1–15 device desktop pod, 15–50 device industrial 12V USB hub rack BOM (~¥3k–5k saving ¥300k+ cabinets), multi-host `7.5MB` Agents avoiding xHCI endpoint limits, dummy batteries & thermal webhooks. |
| **[Financial & High-Security App Testing](/en/guide/financial-security)** | Fintech / Banking QA & CISO Teams | SIT/UAT `FLAG_SECURE` disable + dynamic blind watermarks & immutable audit logs, 3-tier facial liveness/QR testing, 30-minute air-gapped delivery, and on-premise `vLLM`/`Ollama` self-healing. |
| **[Getting Started (4 Run Modes)](/en/guide/getting-started)** | Developers & QA | Single binary, Desktop Client (`AeroTest.app` / `.exe` / `.AppImage`), Docker Compose, and distributed multi-site Agent nodes. |
| **[Zero-CGO Architecture & Compatibility](/en/guide/architecture)** | Core Systems Engineers | In-process zero-copy memory bridge vs. reverse WS mux tunnel, 12-byte wire protocol, 4+1 compatibility ladder, and WebCodecs/WebRTC pipeline. |
| **[Tri-Platform Device Setup](/en/guide/devices)** | QA Engineers | Physical setup for Android (including MIUI/vivo/OPPO tips), low-latency iOS (`usbmuxd` + `WDA` + `DDI`), and **HarmonyOS NEXT (`hdc` + `.hap` + `uitest`)**. |
| **[AI Self-Healing & Test Suites](/en/guide/automation-ai)** | SDETs & DevOps | 12px recorder, `TestSuite` lifecycle, `${var}` & `extractText`, Popup Watchers, YAML GitOps, CI Webhooks, 1-to-N sync, and 3-tier AI healing. |
| **[Enterprise HA & Security](/en/guide/enterprise-ha)** | SRE & SecOps | PostgreSQL + Redis Lua lease locks, `docker-compose.ha.yml`, Kubernetes Helm Chart, 5-tier RBAC, OIDC/LDAP SSO, approvals, and blind watermarks. |
| **[REST API & Binary Protocol Reference](/en/reference/api-protocol)** | Platform Integrators | Complete `/api/v1/*` endpoint catalog, live preview thumbnail cache endpoints, Webhook payloads, and byte-level `0x01..0x17` frame layouts. |
