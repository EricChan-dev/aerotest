# Native MCP Server Guide (Let Claude Code, Cursor, Trae & Antigravity Control Physical Phones)

AI Coding Agents can write an entire mobile feature in 60 seconds, yet until now they have lacked **hands and eyes in the physical world**—unable to install freshly compiled packages onto real Android, iPhone, or **HarmonyOS NEXT** hardware, inspect live accessibility trees, read crash logs, or verify multi-ROM rendering.

**AeroTest v0.3.0** ships a **Bidirectional Flexible Model Context Protocol (MCP) JSON-RPC 2.0** runtime (supporting both `2024-11-05` and `2025-03-26` Streamable HTTP) directly inside the `CGO_ENABLED=0` `aerotest-server` single binary—operating both as an **Outbound MCP Server** (with tiered Tool Profiles and dynamic `plugin_*` exposure) for **Claude Code, Cursor, Trae, and Antigravity**, and as an **Inbound MCP Client** mounting external enterprise MCP servers into the built-in AI Agent Harness.

---

## 1. Copy-Paste Client Configuration (`stdio` & Streamable HTTP)

Prerequisite: Ensure `aerotest-server` is running locally (default `http://127.0.0.1:8080`) or on your shared lab server.

### Option A: Zero-Config CLI `stdio` Subcommand (Recommended for Local IDEs)
`aerotest-server mcp` reads newline-delimited JSON-RPC 2.0 frames from `stdin` and proxies them to your local or remote AeroTest Server (writing diagnostics strictly to `stderr` and automatically base64-uploading local `filePath` arguments for `install_app` / `push_file` when targeting a remote server).

Add this entry to `mcpServers` in **Cursor** (`~/.cursor/mcp.json`), **Claude Desktop / Claude Code**, **Trae**, or **Antigravity**:

```json
{
  "mcpServers": {
    "aerotest": {
      "command": "/path/to/aerotest-server",
      "args": [
        "mcp",
        "--server",
        "http://127.0.0.1:8080",
        "--workspace",
        "default"
      ]
    }
  }
}
```

> [!TIP]
> **Connecting to a Shared Authenticated Enterprise Device Lab**
> When targeting a remote LAN/intranet `aerotest-server` running in password/JWT mode, pass `--token` or `AEROTEST_API_TOKEN`:
> ```json
> {
>   "mcpServers": {
>     "aerotest-lab": {
>       "command": "/usr/local/bin/aerotest-server",
>       "args": ["mcp", "--server", "http://192.168.10.20:8080", "--workspace", "ws_mobile_qa"],
>       "env": {
>         "AEROTEST_API_TOKEN": "eyJhbGciOiJIUzI1NiIs..."
>       }
>     }
>   }
> }
> ```

### Option B: Direct Streamable HTTP Endpoint (`/api/v1/mcp`)
For AI clients supporting native **Streamable HTTP MCP**, point directly to `/api/v1/mcp` with zero local CLI binary required:

```json
{
  "mcpServers": {
    "aerotest-http": {
      "url": "http://127.0.0.1:8080/api/v1/mcp",
      "headers": {
        "X-AeroTest-Workspace": "default"
      }
    }
  }
}
```
*(Include `"Authorization": "Bearer <your-jwt-token>"` in `headers` when connecting to a non-loopback server.)*

---

## 2. Complete Reference of All 15 Native MCP Tools

Every MCP tool call enforces workspace tenant isolation, 5-tier RBAC permissions, and device borrowing approval policies:

| Category | Tool Name | Key Arguments | Purpose & Engineering Highlights |
| :--- | :--- | :--- | :--- |
| **Devices & Leases** | `list_devices` | `platform?` (`android`/`ios`/`harmonyos`), `state?` (`IDLE`/`BUSY`/`OFFLINE`) | Lists physical devices with battery %, `batteryTempC`, thermal `healthAlert`, `flagSecure`, and `humanTakeoverReason` |
| **Devices & Leases** | `acquire_device_lease` | `serial` (required), `takeover?` (bool) | Acquires an exclusive control lease and initializes the in-memory **MCP Action Trace** recorder for that device |
| **Devices & Leases** | `release_device_lease` | `sessionId?`, `serial?` | Releases an active device lease and clears any active human takeover callout |
| **Perception & Diagnostics** | `capture_screenshot` | `serial` (required) | Captures a live frame downscaled to an LLM-friendly JPEG (max `1080px` edge), returning an MCP `image` content block + physical resolution metadata while updating the Device Hub thumbnail |
| **Perception & Diagnostics** | `dump_ui_hierarchy` | `serial` (required), `compact?` (default `true`), `maxNodes?` (default `180`) | Dumps unified Android (`uiautomator`), iOS (`WDA`), or HarmonyOS NEXT (`uitest`) accessibility trees, pruning empty layout wrappers to save 75%+ LLM context tokens |
| **Perception & Diagnostics** | `read_device_logs` | `serial` (required), `lines?` (default `80`), `filter?`, `errorsOnly?` | Reads recent Android `logcat` or HarmonyOS `hilog` output; `errorsOnly: true` isolates `Fatal / Exception / ANR / Crash` traces |
| **Control & Delivery** | `install_app` | `serial` (required), `filePath?` or `fileName` + `dataBase64` | Installs `.apk` (Android), `.hap`/`.hsp` (HarmonyOS NEXT), or `.ipa` (iOS) packages onto physical hardware |
| **Control & Delivery** | `launch_app` | `serial` (required), `packageName` (required) | Launches an installed app by package/bundle identifier and records a `launchApp` step in the MCP Action Trace |
| **Control & Delivery** | `tap` | `serial` (required), semantic (`text?` / `resourceId?` / `accessibilityId?`) or (`x?`, `y?`) | **Semantic-first tap**: locates and taps UI elements by visible text or resource/accessibility ID—or taps physical/normalized `[0..1]` coordinates—recording the step |
| **Control & Delivery** | `swipe` | `serial`, `startX`, `startY`, `endX`, `endY`, `durationMs?` | Executes scroll/swipe gestures using physical pixels or normalized `[0..1]` coordinates and records the step |
| **Control & Delivery** | `input_text` | `serial`, `text`, `resourceId?`, `targetText?` | Optionally focuses an input field by `resourceId`/`targetText` before injecting UTF-8 / Chinese / Unicode text |
| **Control & Delivery** | `press_key` | `serial`, `key` (`HOME`/`BACK`/`ENTER`/`POWER`/`VOLUME_UP`/`VOLUME_DOWN`, etc.) | Sends hardware or navigation key events across Android, iOS, and HarmonyOS |
| **Control & Delivery** | `push_file` | `serial`, `filePath?` or `fileName` + `dataBase64`, `targetDir?` | Pushes QR images, media fixtures, or test files directly into the device Downloads directory |
| **Human-in-the-Loop** | `request_human_takeover` | `serial` (required), `reason` (required), `clear?` (bool) | **60fps Human Takeover Alert**: triggers a high-visibility pulsing banner on Device Hub & Remote Studio so an engineer can assist with OTPs, CAPTCHAs, or biometrics |
| **CI Crystallization** | `export_session_to_testcase` | `serial` (required), `name` (required), `projectId?`, `description?`, `steps?` | **Zero-Token CI Export**: persists the recorded MCP Action Trace as a deterministic AeroTest `TestCase` |

---

## 3. Signature Workflows

### Workflow 1: Human-in-the-Loop 60fps Hot Takeover (`request_human_takeover`)
Headless CLI automation breaks down whenever an app hits **carrier SMS OTPs, slider CAPTCHAs, FaceID/3D liveness checks, or OEM install confirmation dialogs**.

With AeroTest, AI and human engineers collaborate on the same physical screen:
1. The AI Agent inspects `dump_ui_hierarchy` / `capture_screenshot` and detects an SMS OTP or biometric verification gate;
2. The Agent calls `request_human_takeover({"serial": "HM_NEXT_MATE70_001", "reason": "Please enter the live carrier SMS OTP to proceed with checkout verification"})`;
3. Both the **Device Hub card** and **Remote Studio top bar** immediately light up with a pulsing callout banner:
   `🤖 AI 请求人工热接管：Please enter the live carrier SMS OTP to proceed with checkout verification`;
4. A human engineer clicks into the 60fps browser stream, completes the OTP/biometric prompt in 5 seconds, and tells the Agent to continue;
5. The Agent calls `request_human_takeover(..., "clear": true)` and finishes verifying downstream order state and logs!

### Workflow 2: Zero-Token CI Crystallization (`export_session_to_testcase`)
Running multimodal LLM agents on every commit wastes tokens and minutes. Instead, use AI for **discovery** and AeroTest `TestSuite` for **regression**:

```text
Example Prompt:
"Install ./build/entry-default.hap on our idle HarmonyOS NEXT phone, launch com.aerotest.shop,
walk through 'Search Product -> Add to Cart -> Submit Order', verify zero Hilog crashes,
and export the verified flow via export_session_to_testcase as 'HarmonyOS Checkout Smoke'."
```

- Every `launch_app`, `tap`, `input_text`, `swipe`, and `press_key` executed during the lease is recorded with semantic selectors (`byId` / `byText` / `byAccessibilityId` + normalized coordinate fallback) in the **MCP Action Trace**;
- `export_session_to_testcase` saves a deterministic `TestCase` ready to drop into a multi-device `TestSuite` and trigger from GitHub Actions / GitLab CI Webhooks—**running thousands of future regression builds in milliseconds at zero LLM token cost**.

---

## 4. v0.3.0 Bidirectional Flexible MCP (Outbound Profiles & Inbound Connectors)

### 1. Outbound MCP Tool Profiles (Tiered Exposure & Dynamic Plugins)
Different AI workflows require different trust boundaries. AeroTest v0.3.0 introduces **4 Outbound Tool Profiles** per workspace with per-request narrowing:

| Profile Mode | Built-In Tools Exposed | Dynamic `plugin_*` Tools | Recommended Use Case |
| :--- | :--- | :--- | :--- |
| **`readonly`** | `4` read-only perception tools (`list_devices`, `capture_screenshot`, `dump_ui_hierarchy`, `read_device_logs`) | Never exposed | Read-only triage agents & production incident observers |
| **`standard`** *(Default)* | All `15` standard AeroTest MCP tools (excluding `run_device_shell`), 100% backward compatible with v0.2.0 clients | Exposed when `exposePluginTools: true` | Everyday AI coding verification & test crystallization |
| **`full`** | All `15` standard tools + `run_device_shell` (`16` built-in tools) | Exposed when `exposePluginTools: true` | Deep ADB/HDC shell diagnostics & lab automation |
| **`custom`** | Exact allowlist via `allowedTools` | Exposed via `exposePluginTools` or explicit `plugin_*` allowlist entries | Strict least-privilege compliance environments |

#### Per-Request Profile Selection (`?profile=` & `X-AeroTest-MCP-Profile`)
Clients can select or narrow their profile per connection via query parameter or HTTP header (requests may only narrow—never escalate above—the workspace policy):

```json
{
  "mcpServers": {
    "aerotest-readonly": {
      "url": "http://127.0.0.1:8080/api/v1/mcp?profile=readonly",
      "headers": {
        "X-AeroTest-Workspace": "default",
        "X-AeroTest-MCP-Profile": "readonly"
      }
    }
  }
}
```

> [!TIP]
> When a plugin manifest sets `"exposeToMcp": true` and the active workspace profile enables `exposePluginTools`, its tools are dynamically registered under `plugin_<pluginId>__<toolName>` in MCP `tools/list` and callable via `tools/call`.

---

### 2. Inbound External MCP Client Connectors (`ext_<slug>__<tool>`)
AeroTest v0.3.0 also embeds an **Inbound MCP Client Connector Manager**, allowing your workspace to mount external MCP servers (Jira, GitHub, internal test-data APIs, knowledge bases) so the **AI Agent Workbench / Harness** can orchestrate device actions alongside external enterprise tools:

- **Supported Transports**:
  - **`http` (Streamable HTTP / SSE, recommended)**: Connects to remote or intranet HTTP MCP servers with the same SSRF guardrails and `AEROTEST_WEBHOOK_ALLOW_PRIVATE_CIDRS` allowlist used by webhook plugins;
  - **`stdio` (Security-Gated Local Subprocess)**: Disabled by default (fail-closed); enable only on trusted hosts via `AEROTEST_ALLOW_STDIO_MCP_CONNECTORS=true`.
- **Conflict-Free Namespacing**: Discovered external tools are automatically mounted as **`ext_<connectorSlug>__<toolName>`** (e.g., `ext_jira__create_issue`), cleanly separated from built-in tools and `plugin_*` tools.
- **Live Discovery & Management**: Add connectors, probe connectivity, and refresh cached tool catalogs from the **MCP & Connectors** settings view or `/api/v1/mcp/connectors`.

---

## Further Reading

- [AI Agent Workbench & Precision Studio Guide](/en/guide/agent-workbench)
- [Agentic Harness & Zero-Compile Plugin System](/en/guide/plugins-and-harness)
- [Why AeroTest? (Architectural Generational Gap vs. OpenSTF, Sonic & Appium)](/en/guide/why-aerotest)
- [AI Self-Healing & Enterprise Test Suites](/en/guide/automation-ai)
- [REST API & 12-Byte Binary Wire Protocol Reference](/en/reference/api-protocol)
