# Native MCP Server Guide (Let Claude Code, Cursor, Trae & Antigravity Control Physical Phones)

AI Coding Agents can write an entire mobile feature in 60 seconds, yet until now they have lacked **hands and eyes in the physical world**—unable to install freshly compiled packages onto real Android, iPhone, or **HarmonyOS NEXT** hardware, inspect live accessibility trees, read crash logs, or verify multi-ROM rendering.

**AeroTest v0.2.0+** ships a standards-compliant **Model Context Protocol (MCP) JSON-RPC 2.0 Server** (supporting both `2024-11-05` and `2025-03-26` Streamable HTTP) directly inside the `CGO_ENABLED=0` `aerotest-server` single binary—requiring zero Python or Node.js wrapper scripts to connect **Claude Code, Cursor, Trae, and Antigravity** to physical devices.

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

## Further Reading

- [Why AeroTest? (Architectural Generational Gap vs. OpenSTF, Sonic & Appium)](/en/guide/why-aerotest)
- [AI Self-Healing & Enterprise Test Suites](/en/guide/automation-ai)
- [REST API & 12-Byte Binary Wire Protocol Reference](/en/reference/api-protocol)
