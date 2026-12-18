# Plugins SDK & Seamless System Embedding

AeroTest v1.3.0 follows a **Core-Closed, Ecosystem-Open** philosophy built around three ecosystem pillars:

1. **UI Extension Plugins (3rd-Pane Sandbox Slot)**: Use the lightweight MIT TypeScript Plugin SDK to build and mount custom panels in 10 minutes — multi-language copy audits, test-data generators, environment switchers, and analytics validators;
2. **Community-Driven Device & Scenario Evolution**: Grow community plugins, patrol skill templates, and evolving device/ROM compatibility rule packs together under MIT;
3. **Seamless System Embedding (Full & Chromeless)**: Integrate live device views, the full studio, or test reports directly into your R&D portal, CI dashboard, or issue tracker.

![Sandboxed 3rd-Pane Plugin Slot](/screenshots/05-plugin-sandbox.png)

---

## 1. TypeScript Plugin SDK (`plugin-runtime.d.ts` & `plugin-client.ts`)

Build a sandboxed 3rd-pane `iframe` companion panel in 10 minutes with zero runtime dependencies using the MIT-licensed SDK in [`sdk/`](https://github.com/yingshuaichen/aerotest/tree/main/sdk):

- [`sdk/plugin-runtime.d.ts`](https://github.com/yingshuaichen/aerotest/blob/main/sdk/plugin-runtime.d.ts) — Complete TypeScript type definitions for the `aerotest-plugin-v1` host-to-plugin protocol, live UI snapshots (button numbers & screen state), device context, and RPC calls.
- [`sdk/plugin-client.ts`](https://github.com/yingshuaichen/aerotest/blob/main/sdk/plugin-client.ts) — Zero-dependency `createAeroTestPluginClient(pluginId, options)` wrapper over `window.parent.postMessage`.

```ts
import { createAeroTestPluginClient } from "./sdk/plugin-client";

const client = createAeroTestPluginClient("i18n-inspector");

// 1. Handshake with the AeroTest Studio host
const init = await client.ready();
console.log("Connected device:", init.device?.serial, "theme:", init.theme);

// 2. React to live UI node selection or device switches
client.onDeviceChange((device) => {
  console.log("Active device changed:", device?.serial);
});

client.onNodeSelect(({ snapshotId, node }) => {
  if (node) {
    console.log("Inspecting node:", node.handle, node.text, "snap:", snapshotId);
  }
});

// 3. Query the live UI snapshot or request safe actions through host RPC
const snapshot = await client.getUISnapshot();
console.log("Captured nodes:", snapshot.nodes.length);
```

### Official Open-Source Plugin Matrix (10 Plugins · MIT)

The public [`plugins/`](https://github.com/yingshuaichen/aerotest/tree/main/plugins) catalog ships **10** zero-build, dual-theme MIT open-source compatibility and quality companion plugins across three pillars:

#### Compatibility Repair & Audit (6 Plugins)

| Plugin | Name | Core Capability & Best For |
| :--- | :--- | :--- |
| **[`rom-compat-doctor`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/rom-compat-doctor)** | OEM ROM Compatibility Doctor | Automatically matches Xiaomi HyperOS/MIUI, Huawei EMUI, Honor MagicOS, OPPO ColorOS, vivo OriginOS, HarmonyOS NEXT, and iOS 17–26 profiles to scan and dismiss blocking dialogs |
| **[`popup-guard`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/popup-guard)** | First-Screen & OS Popup Guard | Scans the live UI tree to identify and dismiss OS permission, app install, privacy agreement, and splash-ad dialogs while copying JSON rule drafts |
| **[`foldable-dpi-guard`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/foldable-dpi-guard)** | Foldable / Cutout / Large-Font Layout Guard | Detects off-screen clipping, notch/Dynamic Island safe-area intrusion, bottom gesture-bar overlap, and large-font/narrow-container text squeezing with canvas highlights and 1-click Markdown export |
| **[`ios-harmony-bridge-helper`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/ios-harmony-bridge-helper)** | iOS / HarmonyOS Cross-Platform Bridge Helper | Detects Android / iOS / HarmonyOS NEXT automatically, audits interactive locator stability (favoring `accessibilityId`/`resourceId` over brittle XPath), and provides 1-click iOS 17–26 & HarmonyOS `hdc` troubleshooting commands |
| **[`deeplink-scheme-runner`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/deeplink-scheme-runner)** | Cross-Platform DeepLink & Route Runner | Persists team DeepLink / Universal Link lists via `storage:plugin`, generates standard launch commands across all 3 platforms, compares before/after foreground packages & snapshots, and exports verification tables |
| **[`perf-thermal-guard`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/perf-thermal-guard)** | Device Health & Soak Compatibility Guard | Displays device platform, OS version, resolution form factor, and health status alongside thermal, wake-lock, DPI, and secure-keyboard soak/concurrency checklists with 1-click baseline Markdown export |

#### Quality & Network Diagnostics (3 Plugins)

| Plugin | Name | Core Capability & Best For |
| :--- | :--- | :--- |
| **[`i18n-inspector`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/i18n-inspector)** | Multi-Language Copy & Truncation Inspector | Audits live UI-tree text nodes for untranslated raw keys, multi-language expansion overflow, and narrow-box truncation with 1-click report copy |
| **[`a11y-touch-auditor`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/a11y-touch-auditor)** | Accessibility & Touch-Target Auditor | Flags undersized clickable targets (`< 44px` logical), missing accessibility labels, overlapping hitboxes, and deep view hierarchies with severity filters and Markdown/JSON export |
| **[`api-error-radar`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/api-error-radar)** | API Error & Slow Request Radar | Reads live device traffic capture to highlight `4xx/5xx` failures and slow requests (configurable `1500ms` threshold) with 1-click cURL or Markdown bug summary export |

#### Ecosystem & Rule Contribution (1 Plugin)

| Plugin | Name | Core Capability & Best For |
| :--- | :--- | :--- |
| **[`device-quirk-collector`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/device-quirk-collector)** | Device Quirk & Rule Draft Collector | Captures device `platform`/`brand`/`model`/`osVersion`/resolution, foreground package, and selected widget signatures into a PR-ready `device-quirks` JSON template |

- **Common Team Plugins**: 1-click test-data generators, staging/canary environment switchers, real-time analytics/tracking validators, and internal bug-filing drawers.
- **Zero-Compile Hot-Loading & MCP Exposure**: Plain JSON/YAML plugin manifests can also add AI Workbench presets and internal HTTP tools, and expose them to external AI IDEs under `plugin_<pluginId>__<toolName>` by setting `"exposeToMcp": true`.

---

## 2. 12 Official Dual-Habitat `SKILL.md` Workflows & 5 `device-quirks` Rule Packs

### 12 Official Dual-Habitat `SKILL.md` Workflows ([`skills/`](https://github.com/yingshuaichen/aerotest/tree/main/skills))

The public [`skills/`](https://github.com/yingshuaichen/aerotest/tree/main/skills) catalog ships **12** production-ready Dual-Habitat `SKILL.md` workflows — installable into Cursor, Claude Code, Codex, Trae, and Antigravity via `aerotest skill install <slug>`, and forkable/importable directly inside AeroTest Studio:

| Category | Skills (Slugs) | Key Scenarios Covered |
| :--- | :--- | :--- |
| **External Master Skill (1)** | `aerotest-cli-mcp` | Guides external AI coding agents to drive Android, iOS & HarmonyOS NEXT devices safely using `#E1/@e1` + `snapshotId` guards, CLI/MCP tools, and 3-state release gates |
| **Real-Device Compatibility & OS Adaptation (5)** | `rom-install-permission-compat`, `harmonyos-next-compat-audit`, `ios-17-26-compat-checklist`, `foldable-and-font-scale-compat`, `secure-screen-payment-fallback` | Covers OEM ROM install confirmations & multi-layer permission dialogs, HarmonyOS NEXT end-to-end migration audits, iOS 17–26 safe-area/permission/keyboard checklists, foldable & large-font scaling patrols, and `FLAG_SECURE` black-screen payment UI-tree verification |
| **Release Patrol, Fault Tolerance & Flows (4)** | `pre-release-multi-persona-patrol`, `first-screen-popup-cleaner`, `weak-net-502-fault-walkthrough`, `universal-login-env-switch` | Covers multi-device multi-persona pre-release patrols, first-screen ad & permission popup cleanup, weak-network & 502/timeout fault walkthroughs, and parameterized env-switching & `secret: true` redacted login templates |
| **Crash Forensics & 1-to-N Regression Triage (2)** | `crash-network-root-cause-triage`, `ci-smoke-regression-triage` | Covers millisecond-aligned crash stack & failed API root-cause attribution, and 3-in-1 automated triage for 1-to-N CI regression failures (separating App bugs, backend failures, and ROM quirks) |

### 5 Open Device Compatibility Rule Packs ([`device-quirks/`](https://github.com/yingshuaichen/aerotest/tree/main/device-quirks))

Mobile hardware fragmentation is driven by OEM ROM customizations — permission prompts, install confirmation dialogs, display cutouts, and OS quirks. The MIT-open [`device-quirks/`](https://github.com/yingshuaichen/aerotest/tree/main/device-quirks) repository ships **5** declarative compatibility rule packs (covering Xiaomi HyperOS/MIUI, Huawei EMUI/Honor MagicOS, OPPO ColorOS/vivo OriginOS, HarmonyOS NEXT, and iOS 17–26):

- **Local Hot-Reload (`~/.aerotest/quirks/`)**: Drop custom or updated quirk rules into `~/.aerotest/quirks/` on your machine and AeroTest hot-reloads them immediately — no binary rebuild or release cycle required.
- **Collect → Verify → PR Community Loop**: When encountering a new handset or OEM dialog, open **`device-quirk-collector`** in the 3rd pane to generate a redacted rule draft, verify it locally in `~/.aerotest/quirks/`, and submit a Pull Request to `yingshuaichen/aerotest` so the entire community benefits.

---

## 3. Seamless System Embedding (Full & Chromeless)

Embed AeroTest cleanly into your internal R&D portal, CI dashboard, or Jira/Feishu ticket viewer in either Full Portal mode or distraction-free Chromeless mode. A working interactive showcase is provided in [`examples/iframe-dual-mode-embed.html`](https://github.com/yingshuaichen/aerotest/blob/main/examples/iframe-dual-mode-embed.html).

### Two Layout Modes

| Mode | Layout Option | Best For |
| :--- | :--- | :--- |
| **Full Portal Mode** | `layout=full` | Embedding the complete AeroTest Studio (Device Matrix, AI Workbench, Diagnostics Lab, Test Projects) inside a company R&D portal tab. |
| **Chromeless Mode** | `layout=chromeless` | Embedding a distraction-free single real-device screen (`scope=device`) or a single test execution report (`scope=run`) inside a bug ticket or CI detail drawer. |

### Complete Query Parameters & Security Controls

| Parameter | Values | Description |
| :--- | :--- | :--- |
| **`embed`** | `1` | Activates iframe embed mode and applies scoped embed policies. |
| **`layout`** | `full` \| `chromeless` | Chooses full studio navigation vs. chromeless single-view embedding. |
| **`scope`** | `workspace` \| `device` \| `run` | Restricts the embedded view to a workspace, a single device serial, or a single report run. |
| **`targetId`** | `<serial>` \| `<runId>` | Required when `scope=device` or `scope=run` to lock the iframe to that specific target. |
| **`readonly`** | `1` \| `0` | `1` enforces view-only observation (blocks touch/control); `0` permits interactive control if authorized by the token. |
| **`embedToken`** | `at_emb_...` | Short-lived, scope-bound embed token issued by AeroTest API — never expose admin cookies or master API keys in iframe URLs. |
| **`hideBranding`** | `1` *(Enterprise)* | Removes AeroTest branding badges for white-label OEM / enterprise portal integration. |

```html
<!-- Example: Chromeless read-only live device view locked to one serial -->
<iframe
  src="https://aerotest.internal/?embed=1&layout=chromeless&scope=device&targetId=R5CT123456&readonly=1&embedToken=at_emb_xxx"
  title="AeroTest Live Device"
  allow="clipboard-read; clipboard-write"
  loading="lazy"
  style="width: 100%; height: 680px; border: 0;"
></iframe>
```

### Edition Availability & Security Hardening

- **`Personal`**: Localhost (`127.0.0.1`) solo use; intranet embedding requires `Team` or higher (available via the built-in 1-click 14-day Team free trial).
- **`Team`**: Intranet `full` & `chromeless` dual-mode embedding with scoped `at_emb_...` tokens and configurable `Content-Security-Policy: frame-ancestors` origin allowlists.
- **`Enterprise`**: White-label seamless embedding (`hideBranding=1`), SSO session bridging, blind watermarks, and 5-tier RBAC audit trails.
