---
layout: home

hero:
  name: "AeroTest"
  text: "Zero-Dependency Tri-Platform Device Cloud & AI Test Studio"
  tagline: "One ~17MB static Go binary unifying physical Android, iOS, and HarmonyOS NEXT remote control, real-time audio streaming, cross-platform semantic sync, Test Suites, and PostgreSQL + Redis Enterprise HA."
  actions:
    - theme: brand
      text: Get Started in 30s →
      link: /en/guide/getting-started
    - theme: alt
      text: Architecture & Compatibility
      link: /en/guide/architecture
    - theme: alt
      text: API & Binary Protocol
      link: /en/reference/api-protocol
    - theme: alt
      text: GitHub Repository
      link: https://github.com/EricChan-dev/aerotest

features:
  - icon: ⚡
    title: ~17MB Single Binary, Zero Dependencies
    details: 100% CGO_ENABLED=0 static Go executable embedding a React 19 studio, pure-Go SQLite, and an in-process zero-copy memory bridge. No Java, Node.js, MySQL, or RethinkDB required.
  - icon: 📱
    title: Android · iOS · HarmonyOS NEXT Unified
    details: Native protocol stacks for Android ADB + Scrcpy 2.7, pure-Go iOS usbmuxd + WDA, and HarmonyOS NEXT hdc (.hap install, uitest layout dump, Hilog) plus HarmonyOS 2.0–4.2 dual-stack detection.
  - icon: 🔊
    title: Live Audio + WebCodecs / WebRTC Streaming
    details: Unified 12-byte binary wire protocol (0x01..0x17) powering WebCodecs GPU decoding, Scrcpy 2.7 48kHz stereo audio forwarding, pure-Go Pion WebRTC P2P hot-switching, and 512MiB drag-and-drop file push.
  - icon: 🛡️
    title: 4+1 Legacy & Chinese ROM Self-Healing
    details: Automatic fallback from H.264 to Android 4.4+ screencap JPEG, instant adb shell input recovery on MIUI/vivo/OPPO SecurityException, legacy iOS WDA screenshot polling, and HTTP intranet/HiDPI resilience.
  - icon: 🤖
    title: Enterprise Test Suites & 3-Tier AI Healing
    details: 12px non-blocking semantic recorder, Setup -> Cases -> Teardown suites, ${var} regex extraction, Popup Watchers, 1-to-N cross-platform semantic sync, YAML GitOps, and CI Webhook offline HTML matrix reports.
  - icon: 🏢
    title: Pure-Go PostgreSQL + Redis Enterprise HA
    details: Scale seamlessly to stateless multi-replica clusters with Redis Lua atomic device lease locks, Kubernetes Helm Charts, 5-tier RBAC, OIDC/LDAP SSO, borrowing approvals, and blind screen watermarks.
---

## One-Line Quick Start

Plug in any physical Android, iOS, or HarmonyOS device and launch a complete remote lab in seconds—no external databases or microservice sprawl required:

```bash
# Option 1: Zero-config local single binary (opens http://127.0.0.1:8080 with loopback passwordless auth)
./bin/aerotest-server

# Option 2: All-in-One Docker container (persists SQLite state in /data/aerotest.db)
docker run -d --name aerotest -p 8080:8080 -v aerotest_data:/data ghcr.io/ericchan-dev/aerotest:v0.2.0

# Option 3: Production multi-replica PostgreSQL + Redis + Nginx HA cluster
docker compose -f docker-compose.ha.yml up -d
```

---

## Competitor Comparison Matrix (AeroTest v0.2.0 vs. Alternatives)

Engineering and QA teams building private mobile device farms often face an uncomfortable trade-off between heavyweight, unmaintained open-source stacks and closed-source consumer cloud phones lacking QA automation tooling. Here is how **AeroTest v0.2.0** compares technically:

| Evaluation Dimension | **AeroTest v0.2.0** | **OpenSTF / DeviceFarmer** | **Sonic Cloud** | **Legacy Consumer Cloud Phones (e.g., YunShuai / 云帅云手机)** |
| :--- | :--- | :--- | :--- | :--- |
| **Deployment Footprint & Dependencies** | **Single ~17MB static binary** (`CGO_ENABLED=0`); built-in pure-Go SQLite & memory coordinator out of the box | Heavyweight (requires specific Node.js, RethinkDB, ZeroMQ, Protobuf, GraphicsMagick, ADB) | Multi-service stack (requires Java Spring Boot, MySQL, message broker/registry, separate Agents) | Proprietary SaaS or locked vendor ARM board appliances; no lightweight self-hosted binary |
| **Tri-Platform Physical Devices**<br>*(Android + iOS + HarmonyOS)* | **Native Tri-Platform**: Android + pure-Go iOS (`usbmuxd` + `WDA`) + **HarmonyOS NEXT (`hdc` / `.hap` / `uitest` / `hilog`)** & HarmonyOS 2.0–4.2 | Android only (no unified native iOS or HarmonyOS NEXT architecture) | Android & iOS (via external driver bridges; lacks native HarmonyOS NEXT `hdc` + `uitest` unified UI tree) | Virtualized cloud ARM Android containers only; **cannot host physical iOS or HarmonyOS devices** |
| **Legacy Android 4.4+ & Chinese ROM Compatibility** | **4+1 encoder fallback ladder + `screencap` JPEG floor**; auto-detects MIUI/HyperOS/vivo/OPPO `SecurityException` and hot-switches to `adb shell input` | Relies on precompiled NDK `minicap`/`minitouch` `.so` binaries that frequently break on newer OS releases and custom ROMs | Requires Scrcpy / companion APK permissions; headless IVI units, set-top boxes, or devices without HW H.264 encoders often fail | Fixed cloud AOSP ROM images; cannot reproduce real OEM ROM bugs, hardware sensors, or vendor permission dialogs |
| **Live Audio & Streaming Latency** | **Scrcpy 2.7 48kHz stereo audio (`0x08`/`0x09`)** + **WebCodecs GPU / JMuxer MSE / Pion WebRTC P2P** (`<35ms` LAN latency) | MJPEG screenshot stream only; no audio forwarding; high CPU & bandwidth overhead | H.264 / Scrcpy video streaming (no embedded single-binary Pion WebRTC P2P hot-switch) | Cloud WebRTC streaming optimized for idle gaming; public WAN latency & bitrate throttled by subscription tier |
| **1-to-N Multi-Device Sync** | **Element-Semantic 1-to-N Sync**: matches target business controls by `id / text / accessibilityId` across heterogeneous screen sizes and OSes, with optional normalized coordinate fallback | No built-in cross-resolution semantic sync (third-party forks only mirror raw coordinates) | Basic single-device remote control; lacks real-time cross-OS Android/iOS/HarmonyOS semantic control broadcast | **Raw pixel/percentage coordinate mirroring** (built for game farming; breaks immediately on differing aspect ratios or popups) |
| **AI Self-Healing & Test Engineering** | **12px non-blocking recorder** + **Test Suites (`Setup/Cases/Teardown`)** + `${var}` regex capture + Popup Watchers + **3-Tier AI Self-Healing** + **YAML GitOps & CI Webhook HTML Matrix Reports** | None built-in (must integrate and maintain external Appium / Airtest frameworks) | Built-in step orchestration & suites, but lacks BYOK/Ollama 3-tier multimodal locator self-healing and single-file YAML GitOps bundles | No UI Hierarchy Inspector, no structured test suites, no assertions, and no CI/CD Webhook matrix reports |
| **Enterprise HA & Security Governance** | **Pure-Go `pgx/v5` PostgreSQL + `go-redis/v9` Lua atomic lease locks**, `docker-compose.ha.yml`, **K8s Helm Chart**, 5-tier RBAC, OIDC/LDAP, Borrowing Approvals & Blind Watermarks | Single-cluster RethinkDB design; lacks modern workspace RBAC, borrowing approvals, and dynamic anti-leak blind watermarks | Supports distributed deployment & basic auth, without zero-dependency single-binary progressive scaling | Closed black-box hosting; uploading unreleased `.apk`/`.hap`/`.ipa` builds violates financial & enterprise air-gap policies |
| **Open-Source License** | **100% Apache-2.0** (permissive, commercial-friendly, zero AGPL dependencies) | Apache-2.0 (upstream largely in maintenance-only status) | LGPL / slower community release cadence | Closed-source proprietary commercial subscription |

---

## Documentation Hub

| Guide | Audience | Highlights |
| :--- | :--- | :--- |
| **[Getting Started (4 Run Modes)](/en/guide/getting-started)** | Developers & QA | Single binary, Desktop Client (`AeroTest.app` / `.exe` / `.AppImage`), Docker Compose, and distributed multi-site Agent nodes. |
| **[Zero-CGO Architecture & Compatibility](/en/guide/architecture)** | Architects & Core Engineers | In-process zero-copy memory bridge vs. reverse WS mux tunnel, 12-byte wire protocol, 4+1 compatibility ladder, and WebCodecs/WebRTC pipeline. |
| **[Tri-Platform Device Setup](/en/guide/devices)** | QA & Lab Admins | Step-by-step physical setup for Android (including MIUI/vivo/OPPO tips), iOS (`usbmuxd` + `WDA` + `DDI`), and **HarmonyOS NEXT (`hdc` + `.hap` + `uitest`)**. |
| **[AI Self-Healing & Test Suites](/en/guide/automation-ai)** | SDETs & DevOps | 12px recorder, `TestSuite` lifecycle, `${var}` & `extractText`, Popup Watchers, YAML GitOps, CI Webhooks, 1-to-N sync, and 3-tier AI healing. |
| **[Enterprise HA & Security](/en/guide/enterprise-ha)** | SRE & SecOps | PostgreSQL + Redis Lua lease locks, `docker-compose.ha.yml`, Kubernetes Helm Chart, 5-tier RBAC, OIDC/LDAP SSO, approvals, and blind watermarks. |
| **[REST API & Binary Protocol Reference](/en/reference/api-protocol)** | Platform Integrators | Complete `/api/v1/*` endpoint catalog, Webhook trigger payloads, and byte-level `0x01..0x17` Big-Endian frame layouts. |
