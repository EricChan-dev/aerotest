# AeroTest 3rd-Pane UI & Tool Plugins

AeroTest Studio provides an isolated, sandboxed `iframe` slot in the right-hand pane of the `1:1:1` workspace (`Extensions` & `Omni-Workbench`) so QA and mobile teams can build domain-specific helper tools in under 10 minutes—even with a single AI-generated HTML file.

## Design & Security Principles

1. **Sandboxed `postMessage` Bridge**: UI plugins run inside a restricted `iframe` (`sandbox="allow-scripts"`) and communicate exclusively over the typed `aerotest-plugin-v1` message channel defined in [`../sdk/plugin-runtime.d.ts`](../sdk/plugin-runtime.d.ts).
2. **Least-Privilege Permissions**: Every `plugin.json` explicitly declares required permissions (`device:read`, `ui-tree:read`, `screenshot:read`, `device:act`, `network:read`, `clipboard:write`, `storage:plugin`). Unlisted RPC calls are rejected by the host.
3. **Precision Studio Visual Harmony**:
   - Support both **Paper Light** (`#FAFAFA` / `#FFFFFF`) and **Matte Dark** (`#0C0C0D` / `#111113`) themes via `aerotest:plugin:theme-changed`.
   - Use crisp monochrome SVG line icons and `JetBrains Mono` for coordinates, element handles (`#E1`), and status counters.
   - Avoid decorative emojis or intrusive modal alerts; use inline feedback (e.g. switching a copy button to a monochrome check icon + `Copied` / `已复制`).

## Directory Layout of a Plugin

```text
plugins/<your-plugin-id>/
├── plugin.json       # Plugin metadata, permissions & 3rd-pane slot config
└── index.html        # Self-contained HTML/CSS/JS entry (zero build step required)
```

## Official Reference Plugin

- **[`i18n-inspector`](./i18n-inspector/)**: Audits visible UI-tree strings on the active Android / iOS / HarmonyOS screen for hardcoded untranslated keys, pseudo-localization expansion overflow, and narrow bounding-box truncation risks, with 1-click TSV/JSON report copy.

## Local Installation & Hot Reload

1. Copy your plugin directory into `<aerotest-data-dir>/plugins/<your-plugin-id>/`.
2. Open AeroTest Studio -> **Extensions (`Cmd+6`)** -> click **Reload Local Plugins** (`reloadDiskPlugins`).
3. Toggle the plugin in the 3rd-pane tab switcher during live device debugging.
