# Agentic Harness & Zero-Compile Plugin System

To make mobile AI agents **production-reliable, token-efficient, and safe inside regulated enterprise networks**, **AeroTest v0.3.0** embeds an **Agentic Harness** execution engine and a **Zero-Compile Declarative Plugin System** directly inside the same `CGO_ENABLED=0` single binary.

---

## 1. AeroTest Agentic Harness Architecture

The Harness is a state-machine-driven execution loop tailored for physical mobile devices. Every step follows a strict **`Observe -> Plan -> Act -> Verify`** cycle:

```text
+------------------------------------------------------------------------+
|                     AeroTest Agentic Harness Loop                      |
|                                                                        |
|  1. Observe : Compact Semantic UI Tree + optional vision frame + state |
|       ↓                                                                |
|  2. Plan    : LLM Planner (OpenAI/Anthropic/vLLM/Ollama)               |
|               or Zero-Config Offline Heuristic Planner (Fallback)      |
|       ↓                                                                |
|  3. Guard   : Payment/Destructive Guardrails + CAPTCHA/FaceID + Loop   |
|       ↓                                                                |
|  4. Act     : Built-in device tools / plugin_* tools / ext_* MCP tools |
|       ↓                                                                |
|  5. Verify  : Validate action result, screen delta & logs; push SSE    |
+------------------------------------------------------------------------+
```

### 1. Semantic UI Tree Compression
Raw accessibility trees from Android `uiautomator`, iOS `WDA`, and HarmonyOS NEXT `uitest` contain hundreds of nested layout wrappers that bloat LLM context windows. The built-in **UI Tree Compressor**:
- Prunes invisible, empty, non-interactive container nodes automatically;
- Assigns compact numeric indices (`[1]`, `[2]`, ...) and normalized center coordinates to actionable elements, **cutting LLM input tokens by 75%+ on average**;
- Dramatically improves click accuracy even on smaller self-hosted intranet models (`vLLM` / `Ollama`).

### 2. Three-Layer Production Guardrails
Every planned action passes deterministic safety checks before touching a physical device:

| Guardrail | Trigger Condition | Default Behavior |
| :--- | :--- | :--- |
| **Human-Gate / Biometric Guardrail** | UI text/content-desc matches `captcha`, `verify you are human`, `face id`, `拖动滑块`, `图形验证码`, `人脸识别`, etc. | Automatically pauses in `WAITING_HUMAN` and triggers the 60fps Human Takeover banner |
| **High-Risk Payment & System Guardrail** | Target element matches `Pay Now`, `Confirm Payment`, `Factory Reset`, `确认支付`, `确认转账`, `恢复出厂设置`, or attempts to uninstall `com.android.*` / `com.apple.*` / `com.ohos.*` system packages | **Hard-blocked** and transitioned to `WAITING_HUMAN` for explicit human confirmation or manual execution |
| **Loop Breaker** | `3` consecutive identical ineffective actions without meaningful UI state progress | Halts blind retries and surfaces control to the operator (`Steer` or stop) to prevent runaway token burn |

### 3. LLM + Zero-Config Offline Heuristic Fallback
- **LLM Planner**: Works with any OpenAI-compatible endpoint (OpenAI, DeepSeek, Qwen, or on-premise `vLLM` / `Ollama`) configured per workspace;
- **Offline Heuristic Fallback**: When no LLM API key is configured—or during air-gapped CI validation—the Harness automatically falls back to a deterministic heuristic planner (permission popup dismissal, semantic text tap, app launch, and scroll exploration) with zero external dependencies.

---

## 2. Zero-Compile Pluggable Plugins

Extend AeroTest without recompiling Go or restarting the server. Plugins can be loaded in two ways:
1. **Directory Auto-Discovery**: Drop a manifest at `plugins/<plugin-id>/plugin.json` or `plugin.yaml` (override scan root with `AEROTEST_PLUGINS_DIR`; defaults to `./plugins` when present);
2. **Web UI Hot Management**: Install, enable/disable, uninstall, and hot-reload (`POST /api/v1/plugins/reload`) live via the **Plugins** view or `/api/v1/plugins` REST API.

### Three Supported Plugin Kinds (`kind`)

#### 1. `preset-skill` (Preset Skills & Composite Steps — Safe by Default)
Ideal for QA teams packaging repeatable test recipes and domain instructions in a single JSON/YAML manifest:
- **`systemPromptSnippet`**: Domain rules automatically appended to the Harness system prompt;
- **`presets`**: 1-click preset task cards rendered inside the AI Agent Workbench;
- **`tools` (`compositeSteps`)**: Composes deterministic device steps (e.g., `stopApp` -> `launchApp` -> `waitMs`) into a callable `plugin_<pluginId>__<toolName>` tool, optionally exposed to external MCP clients via `exposeToMcp: true`.

See the bundled example at `plugins/official-qa-presets/plugin.json` (*Release First-Screen Check*, *Permission Popup Sweep*, and the `relaunch_and_wait` composite tool).

```json
{
  "id": "qa-smoke-pack",
  "name": "Release Smoke & First-Screen Pack",
  "version": "0.3.0",
  "kind": "preset-skill",
  "enabled": true,
  "exposeToMcp": true,
  "systemPromptSnippet": "Dismiss OS permission prompts first and verify primary navigation visibility.",
  "presets": [
    {
      "id": "release-first-screen-check",
      "title": "Release First-Screen Health Check",
      "prompt": "Launch target app, dismiss first-run permission dialogs, and verify primary navigation renders cleanly with zero crashes.",
      "category": "smoke",
      "suggestedMaxSteps": 12
    }
  ]
}
```

#### 2. `webhook-tool` (Enterprise HTTP Webhook Tools — HMAC-SHA256 + SSRF Hardening)
Wrap internal test-data generators, account pools, risk-control toggles, Jira/Linear ticket creation, or Slack/Feishu alerts as callable `plugin_*` tools:
- **HMAC-SHA256 Signing**: When `hmacSecret` is set, AeroTest signs payloads with `X-AeroTest-Signature` so internal receivers can verify authenticity;
- **Defense-in-Depth SSRF Protection**:
  - **Unconditionally blocks** cloud metadata and link-local ranges (`169.254.0.0/16`, `fe80::/10`, Alibaba Cloud `100.100.100.200`, `0.0.0.0`, multicast);
  - Blocks loopback, RFC1918 private, and CGNAT (`100.64.0.0/10`) addresses by default. To permit specific intranet services, explicitly allowlist their CIDRs:
    ```bash
    export AEROTEST_WEBHOOK_ALLOW_PRIVATE_CIDRS="10.0.0.0/8,192.168.10.0/24"
    ```

#### 3. `script-runner` (Security-Gated Local Script Tools — Disabled by Default)
Designed for specialized hardware lab integrations (RF attenuators, custom signing CLIs, or offline fixture validators):
- **Fail-Closed by Default**: Refuses execution unless explicitly opted in on trusted lab hosts:
  ```bash
  export AEROTEST_ALLOW_SCRIPT_PLUGINS=true
  ```
- Enforces strict stdout/stderr byte caps (`1 MiB`) and execution timeouts to protect the host machine.

---

## Further Reading

- [AI Agent Workbench & Precision Studio Guide](/en/guide/agent-workbench)
- [Bidirectional Flexible MCP Guide (Outbound Profiles & Inbound Connectors)](/en/guide/mcp-server)
- [Financial & High-Security App Testing Best Practices](/en/guide/financial-security)
