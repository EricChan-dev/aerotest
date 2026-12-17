# Plugins SDK & Seamless System Embedding

AeroTest v1.0.1 follows a **Core-Closed, Ecosystem-Open** philosophy: you can extend the **3rd-pane companion slot** inside the AI Omni-Workbench using the MIT TypeScript Plugin SDK, or integrate AeroTest directly into your company's R&D portal or issue tracker via **Seamless System Embedding (Full & Chromeless)**.

![Sandboxed 3rd-Pane Plugin Slot](/screenshots/05-plugin-sandbox.png)

---

## 1. TypeScript Plugin SDK (`plugin-runtime.d.ts` & `plugin-client.ts`)

Build a sandboxed 3rd-pane `iframe` companion panel in 10 minutes with zero runtime dependencies using the MIT-licensed SDK in [`sdk/`](https://github.com/yingshuaichen/aerotest/tree/main/sdk):

- [`sdk/plugin-runtime.d.ts`](https://github.com/yingshuaichen/aerotest/blob/main/sdk/plugin-runtime.d.ts) — Complete TypeScript type definitions for the `aerotest-plugin-v1` host-to-plugin protocol, UI snapshots (`#E1` + `snapshotId`), device context, and RPC calls.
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

### Reference Plugin & Zero-Compile Hot-Loading

- Explore the official reference plugin [`plugins/i18n-inspector/`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/i18n-inspector) (live multi-language copy truncation and overflow audit).
- Plain JSON/YAML plugin manifests can also add AI Workbench presets and internal HTTP tools, and expose them to external AI IDEs under `plugin_<pluginId>__<toolName>` by setting `"exposeToMcp": true`.

---

## 2. Seamless System Embedding (Full & Chromeless)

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

- **`Personal`**: Localhost (`127.0.0.1`) embed preview for development and testing.
- **`Team`**: Intranet `full` & `chromeless` embedding with scoped `at_emb_...` tokens and configurable `Content-Security-Policy: frame-ancestors` origin allowlists.
- **`Enterprise`**: White-label `hideBranding=1`, SSO session bridging, blind watermarks, and 5-tier RBAC audit trails.
