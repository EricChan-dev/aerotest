# AeroTest

**English** | [简体中文](./README.zh-CN.md)

> **The Zero-Dependency, AI-Native Tri-Platform Real-Device Testing & Diagnostics Platform.**
> Built as a high-stability successor for the post-Sonic era and an engineering-grade mobile test workbench for the AI agent era.

AeroTest delivers **60fps low-latency remote control, deterministic UI-tree automation, MITM network diagnostics, 4-stage test engineering suites, and dual-mode `iframe` embedding** across **Android, iOS (15 to 18+), and HarmonyOS NEXT** inside a single self-contained binary—with zero JVM, zero Python, and zero external database dependencies required to start.

This repository (`EricChan-dev/aerotest`) is the official **open ecosystem and release hub** for AeroTest:
- **Official Binary Releases & Multi-Mirror Installers** (`scripts/`)
- **Sandboxed 3rd-Pane UI Plugin TypeScript SDK & Official Plugins** (`sdk/`, `plugins/`)
- **External AI Agent `SKILL.md` & Internal Co-Built Patrol Templates** (`skills/`)
- **CI/CD Pipelines, Dual-Mode `iframe` Embed & YAML Test Examples** (`examples/`)

---

## Quick Start (Under 30 Seconds)

### Option 1: Instant Launch via `npx` (Global npm & China `npmmirror`)

```bash
# Official npm registry
npx aerotest up

# Mainland China mirror acceleration
npx --registry=https://registry.npmmirror.com aerotest up
```

### Option 2: One-Line Binary Installer (Auto-Detect OS/Arch + Mirror Fallback + SHA256 Verification)

**macOS & Linux (`arm64` / `amd64`):**

```bash
curl -fsSL https://raw.githubusercontent.com/EricChan-dev/aerotest/main/scripts/install.sh | sh
aerotest up
```

**Windows PowerShell (`amd64` / `arm64`):**

```powershell
irm https://raw.githubusercontent.com/EricChan-dev/aerotest/main/scripts/install.ps1 | iex
aerotest up
```

### Option 3: Docker (GHCR & Docker Hub)

```bash
docker run -d \
  --name aerotest \
  --privileged \
  -p 8080:8080 \
  -v /dev/bus/usb:/dev/bus/usb \
  -v aerotest_data:/var/lib/aerotest \
  ghcr.io/ericchan-dev/aerotest:latest
```

Once started, open `http://127.0.0.1:8080` in your browser. Plug in any Android, iOS, or HarmonyOS device via USB to start inspecting and testing immediately.

---

## Core Architecture Highlights

1. **Zero-Dependency Tri-Platform Hardware Stack**
   - **Android**: Sub-40ms H.264 hardware streaming, `yadb` + `uiautomator` dual-engine UI hierarchy dump (never hangs on looping animations), and 1:1 wireframe keypad overlay for `FLAG_SECURE` black screens.
   - **iOS 15 – 18+**: Pure-Go `usbmuxd` / `lockdownd` / `CoreDevice` RemoteXPC tunnel watchdog and automatic WebDriverAgent lifecycle supervision without Python `tidevice` or macOS-only CLI wrappers.
   - **HarmonyOS NEXT**: Low-latency frame queue governance, automatic `hdc` reconnect, and drag-and-drop `.hap` / `.hsp` installation with UDID/Profile preflight diagnostics.
2. **UI-Tree-First Deterministic AI & Agent Control (`#E1` + `snapshotId`)**
   - Every interactive node receives a compact element handle (`#E1` / `@e1`) paired with a cryptographic `snapshotId` hierarchy fingerprint. If an unexpected ad or permission dialog appears mid-step, stale-snapshot guards block mis-clicks before touch injection.
3. **Flexible `1:1:1` Precision Studio & 3-Tier AI Error Diagnosis**
   - Universal resizable panes with centered grip-pill splitters, double-click equal reset, `28px` edge dock minimize strips, and `Pop-out` secondary monitor windows.
   - Every error across the platform renders through a 3-tier `<DiagnosticErrorCard>`: plain-language cause & steps, collapsible raw stack with 1-click inline copy, and 1-click AI root-cause diagnosis.
4. **Full Network Topology Resilience**
   - Seamless WebCodecs hardware decoding on `localhost` / HTTPS with automatic software/JPEG fallback on plain LAN HTTP (`http://192.168.x.x:8080`), plus trusted reverse-proxy `X-Forwarded-Proto/Host` WebSocket origin awareness.

---

## Edition Matrix (`Personal` / `Team` / `Enterprise`)

AeroTest distributes **one unified binary** governed offline via Ed25519 license keys—no reinstallations or migrations required when upgrading tiers.

| Capability Domain | `Personal` (Free Forever) | `Team` (Agile QA Teams) | `Enterprise` (Device Cloud & Compliance) |
| :--- | :--- | :--- | :--- |
| **Activation & Trial** | Default out-of-the-box, zero nag popups, includes **1-click 14-day `Team` trial** | Offline Ed25519 `AERO1` `team` key | Offline Ed25519 `AERO1` `enterprise` key |
| **Network & Device Quota** | `127.0.0.1` loopback only, up to **2** concurrent local USB devices | **`0.0.0.0` LAN multi-user sharing**, up to **15** concurrent devices per host | **Unlimited multi-host `aerotest-agent` clusters**, PostgreSQL + Redis HA, Kubernetes / Helm |
| **CLI & MCP Gateway** | Local `127.0.0.1` developer CLI & MCP | Remote LAN CLI & MCP team access | Admin master switch, 5-role RBAC MCP profiles & full external AI audit trail |
| **AI Workbench & Models** | Full `1:1:1` AI Workbench + free baseline text fallback + personal BYOK | Shared team LLM profiles + co-built internal team Skill library | Private intranet LLM gateway (`vLLM` / `Ollama`), zero client keys, token quotas & redaction |
| **Test Engineering Studio** | Local single-case YAML authoring & single-device trial run | **Full 4-Stage Engineering Studio** (Suites & 3-state gates, 7x24 Cron patrols, Feishu/WeCom/Slack alerts, AI self-healing) | Multi-workspace isolation, cross-host matrix sharding, pure-Go **`/wd/hub` Appium gateway** |
| **Hardware Safety & Security** | 6-state supervisor, `aerotest doctor`, `FLAG_SECURE` overlay, live battery thermal alerts | Automatic patrol pause & webhook alerts on battery overheating | **7x24 smart-PDU / USB Hub power cutoff**, device borrow approvals, dynamic blind watermarks, OIDC/SAML SSO |
| **Dual-Mode `iframe` Embed** | Local `127.0.0.1` development preview | Intranet `layout=full\|chromeless` scoped `embedToken` (with subtle `Powered by AeroTest` badge) | Cross-origin `allowedOrigins` (`CSP frame-ancestors`) + **White-label `hideBranding`** |

---

## Dual-Mode Scoped `iframe` Embedding (`?embed=1`)

AeroTest supports cookie-free, HMAC-SHA256 signed `embedToken` URLs (`at_emb_...`) across two layout modes so third-party browser cookie restrictions never break embedded views:

- **Full Portal Mode (`layout=full`, default)**: Preserves `ActivityRail`, `TopContextBar`, and `StatusBar`. Embed the complete AeroTest workspace directly inside a top-level tab of your internal DevOps or Engineering Effectiveness portal.
- **Chromeless Component Mode (`layout=chromeless`)**: Strips all outer navigation chrome and blocks cross-module keyboard shortcuts (`Cmd+1..6`), rendering a pure live device canvas or test report inside CI build pages, issue trackers, or internal docs.

### Minting a Scoped Token via REST API

```bash
curl -X POST https://aerotest.company.internal/api/v1/embed/tokens \
  -H "Authorization: Bearer $AEROTEST_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "layout": "chromeless",
    "scope": "device",
    "targetId": "PIXEL-9-PRO-001",
    "readonly": true,
    "ttlSeconds": 86400,
    "allowedOrigins": ["https://devops.company.internal"],
    "hideBranding": false
  }'
```

See [`examples/iframe-dual-mode-embed.html`](./examples/iframe-dual-mode-embed.html) for a runnable side-by-side integration page.

---

## Open Ecosystem: Plugins & Skills

### 1. 10-Minute Sandboxed 3rd-Pane UI Plugins (`sdk/` & `plugins/`)

Teams can extend the right-hand pane of AeroTest Studio with custom business tools (i18n string audit, test account generators, mock switchers, internal ticket filers) using a single HTML file and typed `postMessage` RPC:

- TypeScript definitions: [`sdk/plugin-runtime.d.ts`](./sdk/plugin-runtime.d.ts)
- Reference plugin: [`plugins/i18n-inspector/`](./plugins/i18n-inspector/)
- Developer guide: [`plugins/README.md`](./plugins/README.md)

### 2. Dual-Habitat `SKILL.md` & Patrol Templates (`skills/`)

- **External Agent Skill** ([`skills/aerotest-cli-mcp/SKILL.md`](./skills/aerotest-cli-mcp/SKILL.md)): Install into Claude Code, Codex, Cursor, Trae, or Antigravity so coding agents can inspect real UI hierarchies, drive devices safely with `snapshotId` guards, and verify mobile changes autonomously.
- **Internal Patrol Templates** ([`skills/patrol-templates/`](./skills/patrol-templates/)): Import battle-tested multi-persona exploratory testing templates (dark mode, large font scale, locale switching, weak-network jitter) directly into AeroTest Studio.

---

## Repository Structure

```text
.
├── LICENSE                                         # MIT for ecosystem assets + Binary edition notice
├── README.md                                       # English documentation
├── README.zh-CN.md                                 # Simplified Chinese documentation
├── sdk/
│   └── plugin-runtime.d.ts                         # TypeScript SDK for 3rd-pane sandboxed iframe plugins
├── plugins/
│   ├── README.md                                   # UI & tool plugin authoring guide
│   └── i18n-inspector/                             # Official Precision Studio i18n copy audit plugin
│       ├── plugin.json
│       └── index.html
├── skills/
│   ├── README.md                                   # External SKILL.md & internal patrol template guide
│   ├── aerotest-cli-mcp/
│   │   └── SKILL.md                                # External skill for Claude Code / Codex / Cursor / Trae
│   └── patrol-templates/
│       └── pre-release-multi-persona.yaml          # Pre-release multi-device multi-persona patrol template
├── examples/
│   ├── github-actions-ci.yml                       # GitHub Actions mobile regression gate workflow
│   ├── iframe-dual-mode-embed.html                 # Dual-mode (full vs chromeless) iframe embed showcase
│   └── checkout-smoke-case.yaml                    # Declarative e-commerce checkout smoke test YAML
└── scripts/
    ├── install.sh                                  # macOS / Linux installer with mirror fallback & SHA256 check
    └── install.ps1                                 # Windows PowerShell installer with mirror fallback & SHA256 check
```

---

## Feedback & Community Contributions

- **Bug Reports & Hardware Compatibility Issues**: Open an issue in [GitHub Issues](https://github.com/EricChan-dev/aerotest/issues) with the diagnostic context copied directly from AeroTest's `<DiagnosticErrorCard>` or `aerotest doctor --json`.
- **Contribute Plugins & Skills**: Submit a Pull Request adding your plugin under `plugins/` or reusable testing skill under `skills/`.
