# CLI, MCP & Dual-Habitat Skills

AeroTest v1.3.0 connects external AI coding agents (**Cursor, Claude Code, OpenAI Codex, Trae, Antigravity**) and CI pipelines to physical Android, iOS, and HarmonyOS NEXT devices through three unified interfaces:

1. **Tiered Mobile MCP Server** (`34` built-in real-device & WebView CDP tools via Streamable HTTP or `aerotest mcp` stdio + inbound external connectors).
2. **Unified `aerotest --json` CLI** for deterministic scripts and shell-capable agents.
3. **Dual-Habitat `SKILL.md` Catalog** shared losslessly between external coding agents and AeroTest's internal AI Workbench.

---

## 60-Second Quick Setup (Cursor / Claude Code / Antigravity)

Keep `aerotest up` running with a phone connected over USB, then wire up Mobile MCP in **60 seconds**:

### Step 1: Register AeroTest MCP (1 Command or Copy-Paste JSON)

**One-command auto setup (recommended, with automatic backup)**:

```bash
aerotest mcp install --client cursor
aerotest mcp install --client claude-code
aerotest mcp install --client antigravity
```

**Or copy-paste JSON directly into your MCP client**:

- **Streamable HTTP Mode (recommended, zero proxy — Cursor, Antigravity & universal HTTP MCP clients)**:

```json
{
  "mcpServers": {
    "aerotest": {
      "url": "http://127.0.0.1:8080/api/v1/mcp"
    }
  }
}
```

- **Local `stdio` Mode (Claude Code & generic stdio MCP clients)**:

```json
{
  "mcpServers": {
    "aerotest": {
      "command": "aerotest",
      "args": ["mcp"]
    }
  }
}
```

### Step 2: Install the Dual-Habitat Skill (Optional, Highly Recommended)

```bash
aerotest skill install --target cursor        # or claude-code / antigravity / codex / trae
```

### Step 3: Run the 3-Step Real-Device Loop in Natural Language

Ask your AI coding agent — e.g. *"Install the newly built APK on my phone, walk through login and checkout, and check for errors"* — and it automatically executes:

1. **Install & Launch**: Calls `install_app` + `launch_app` to deploy and launch your `.apk` / `.ipa` / `.hap`;
2. **Read Real UI Tree / Screenshot**: Calls `dump_ui_hierarchy` first for compact button numbers (`#E1`, `#E2`) and `snapshotId` stale-page protection (calling `capture_screenshot` only when visual verification is needed);
3. **Test, Triage & Fix**: Drives the flow via `tap` / `input_text` / `batch_actions`, pulls `read_device_logs` and `capture_bug_triage_pack` on failure, patches the bug, and re-verifies right away.

![Dual-Habitat Skills Library](/screenshots/06-skills-library.png)

---

## 1. Unified `aerotest --json` CLI

Every core device and testing command is exposed via the single `aerotest` binary with structured `--json` output:

```bash
# List connected Android / iOS / HarmonyOS NEXT devices
aerotest devices --json

# Diagnose local USB drivers, toolchains, and server health
aerotest doctor --json

# Inspect live UI tree with compact button numbers & screen-change verification
aerotest ui-tree <serial> --json

# Execute deterministic YAML test cases in CI with JUnit output
aerotest run ./tests/checkout-smoke.yaml --wait --junit ./reports/junit.xml

# Manage Dual-Habitat skills
aerotest skill list --json
```

---

## 2. Install External `SKILL.md` in One Command

Instead of writing long prompts from scratch, install the official `aerotest-cli-mcp` master skill (or any built-in patrol skill) directly into your AI coding agent:

```bash
# Install for Cursor, Claude Code, Codex, Trae, or Antigravity
aerotest skill install --target cursor
aerotest skill install --target claude-code
aerotest skill install --target codex
aerotest skill install --target trae
aerotest skill install --target antigravity

# Install a specific Dual-Habitat QA patrol skill
aerotest skill install pre-release-multi-persona-patrol
aerotest skill install first-screen-popup-cleaner
```

Every Dual-Habitat `SKILL.md` in [`skills/`](https://github.com/yingshuaichen/aerotest/tree/main/skills) works in both worlds:
- **External AI Coding Agents**: Automatically teaches Cursor, Claude Code, Codex, Trae, and Antigravity how to drive real phones with compact button numbering, anti-popup mis-click protection, `--json` CLI commands, MCP tool tiers, and 3-state suite verdicts (`passed / failed / not_tested`).
- **Internal AeroTest Studio**: Captures reusable team QA flows and release patrol templates with one-click `fork`, workspace isolation, `secret: true` parameter masking (`***REDACTED***`), and lossless Markdown import/export (`POST /api/v1/skills/import-md`, `GET /api/v1/skills/{id}/export-md`).

---

## 3. Connect MCP to Your AI IDE

Make sure `aerotest up` is running, then register AeroTest MCP automatically:

```bash
# Auto-detect config, back up safely, and register AeroTest MCP
aerotest mcp install --client cursor
aerotest mcp install --client claude-code
aerotest mcp install --client claude-desktop
aerotest mcp install --client trae
aerotest mcp install --client antigravity

# Preview changes without writing, or cleanly uninstall
aerotest mcp install --client cursor --dry-run
aerotest mcp install --client cursor --uninstall
```

::: tip Streamable HTTP Mode (No Local CLI Proxy Required)
Clients supporting Streamable HTTP MCP can connect directly to:
`http://127.0.0.1:8080/api/v1/mcp?profile=standard`
:::

---

## 4. MCP 3-Tier Safety Gating & 5-Tier RBAC

### MCP Permission Profiles (`?profile=`)

Control tool exposure in **Extensions → MCP (`⌘6`)** or via `?profile=`:

| Tier Profile | Built-in Tools | Best For |
| :--- | :--- | :--- |
| **`readonly`** | **12** read-only tools *(devices, screenshot, UI tree, logs, perf, network list, bug triage pack, WebView list/DOM/redacted storage, visual baseline compare & patrol list)* | Triage assistants & read-only observers |
| **`standard`** *(Default)* | **32** tools *(all native + WebView interaction, install, capture, weak-net, mock, visual diff, Cron patrol trigger, batch actions, human takeover & YAML export)* | Everyday AI coding & mobile verification |
| **`full`** | **34** tools *(`standard` + `run_device_shell` + `webview_cdp_command`)* | Deep ADB / HDC shell & raw CDP diagnostics |
| **`custom`** | Explicit allowlist | Strict least-privilege environments |

### 5-Tier Workspace RBAC (`Enterprise`)

In multi-user `Enterprise` deployments, MCP tokens and CLI sessions are further constrained by **5-tier Role-Based Access Control**:

| Role | Scope & Permissions |
| :--- | :--- |
| **`viewer`** | Read-only access to reports, device status, and `readonly` MCP tools |
| **`tester`** | Remote control, Diagnostics Lab, test authoring, and `standard` MCP execution |
| **`developer`** | Full debugging, WebView CDP, network mocking, and CI/CLI integration |
| **`operator`** | Device lab fleet management, thermal/PDU policies, Cron patrols, and `full` MCP |
| **`admin`** | Workspace & SSO governance, 5-tier RBAC assignment, license management, and audit logs |

---

## 5. Built-in MCP Tools Reference

| Group | Tools | What They Do |
| :--- | :--- | :--- |
| **Devices & Leases** | `list_devices`, `acquire_device_lease`, `release_device_lease` | Discover phones and claim/release exclusive 4-state control locks |
| **Observe & Triage** | `capture_screenshot`, `dump_ui_hierarchy`, `read_device_logs`, **`capture_bug_triage_pack`** | Inspect screens, live UI trees with compact button numbers, crash logs & redacted bug packs |
| **Diagnostics Lab** | `get_device_performance`, `list_network_requests`, `control_network_capture`, `set_network_throttle`, `upsert_network_mock` | Read live metrics, start capture, switch weak networks & inject API mocks |
| **Control & Batch** | `install_app`, `launch_app`, `tap`, `swipe`, `input_text`, `press_key`, **`batch_actions`**, `push_file` | Install `.apk`/`.ipa`/`.hap`, click by button number, or batch 1–20 actions in 1 RPC |
| **WebView / H5 CDP** | `list_webviews`, `webview_get_dom`, `webview_inspect_storage`, `webview_click`, `webview_fill`, `webview_navigate`, `webview_eval` | Inspect & drive Hybrid H5/WebView pages across Android, iOS & HarmonyOS NEXT |
| **Visual & Patrols** | `compare_visual_baseline`, `list_scheduled_patrols`, `trigger_scheduled_patrol` | Pixel/heatmap visual regression comparison & on-demand Cron patrol execution |
| **Human & CI** | `request_human_takeover`, `export_session_to_testcase` | Trigger 60fps human takeover on OTP/CAPTCHA; crystallize runs as YAML |
| **Privileged (`full`)** | `run_device_shell`, `webview_cdp_command` | Bounded ADB / HDC shell commands & raw Chrome DevTools Protocol JSON-RPC |

### Inbound External MCP Connectors (`ext_<slug>__<tool>`)
In **Extensions → MCP (`⌘6`)**, mount external HTTP or local MCP servers (such as Jira, GitHub, or internal test-data APIs) so AeroTest's AI Omni-Workbench can file issues or fetch test accounts alongside real-device actions.
