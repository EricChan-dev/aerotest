# REST API, CLI & Binary Wire Protocol

Quick technical reference for integrating AeroTest `v1.1.0` into scripts, CI pipelines, and internal platforms.

---

## 1. Authentication

- **Local Loopback (`127.0.0.1`)**: Passwordless local admin mode by default.
- **Server / LAN Mode**: Authenticate via `POST /api/v1/auth/login` and pass `Authorization: Bearer <jwt>` (plus optional `X-AeroTest-Workspace: <wsId>`).
- **WebSocket Connections**: Exchange your JWT via `POST /api/v1/auth/ws-ticket` for a one-time `?ticket=` parameter.
- **CI Webhooks**: Authenticate `POST /api/v1/webhooks/suites/{id}/trigger` with `X-AeroTest-Webhook-Token`.

---

## 2. Core REST & WebSocket Endpoints (`/api/v1`)

### System & Auth
| Method | Endpoint | Purpose |
| :--- | :--- | :--- |
| `GET` | `/api/v1/health` | Server health, version, edition & storage driver |
| `GET` | `/api/v1/auth/mode` | Auth mode (`loopback`/`password`), edition & setup status |
| `POST` | `/api/v1/auth/setup` · `/login` · `/logout` · `/ws-ticket` | Account bootstrap, JWT auth & WS ticket exchange |
| `GET` | `/api/v1/events` | **[WS]** Live device hot-plug and lease updates |
| `GET` | `/api/v1/diagnostics/bundle.zip` | Download redacted system diagnostics archive |

### Devices, Apps, Tunnels & Remote Sessions
| Method | Endpoint | Purpose |
| :--- | :--- | :--- |
| `GET` / `PATCH` | `/api/v1/devices` (`/{serial}`) | List devices or update device alias |
| `GET` / `POST` | `/api/v1/devices/{serial}/preview` | Read or refresh live thumbnail |
| `GET` / `POST` / `DELETE` | `/api/v1/devices/{serial}/apps` (`/install`, `/{pkg}/launch`, `/{pkg}/stop`, `/{pkg}`) | List, install (`.apk`/`.ipa`/`.hap`), launch, stop & uninstall apps |
| `POST` | `/api/v1/devices/{serial}/files` | Upload files directly to device Downloads |
| `GET` | `/api/v1/devices/{serial}/ui-hierarchy` | Unified Android / iOS / HarmonyOS UI tree |
| `GET` | `/api/v1/devices/{serial}/logcat` · `/shell` · `/webview/cdp` | **[WS]** Live logs (`logcat`/`hilog`), Shell & WebView CDP |
| `POST` | `/api/v1/devices/{serial}/ios/wda/launch` | Managed macOS iOS WDA launcher |
| `GET` | `/api/v1/devices/{serial}/tunnel` | **[WS]** Transparent remote tunnel (`adb` / `ios_wda` / `harmony_hdc`) |
| `POST` / `DELETE` | `/api/v1/sessions` (`/{sessionId}`) | Acquire or release exclusive device session |
| `GET` | `/api/v1/sessions/{sessionId}/stream` | **[Binary WS]** 12-byte audio/video/control stream |
| `POST` | `/api/v1/sessions/{sessionId}/webrtc/offer` | WebRTC P2P SDP Offer/Answer exchange |

### Fleet Matrix, Sync & Diagnostics Lab
| Method | Endpoint | Purpose |
| :--- | :--- | :--- |
| `POST` | `/api/v1/fleet/batch` · `/batch-install` | Concurrent multi-device ops & package installs |
| `GET` / `POST` / `DELETE` | `/api/v1/sync-groups` (`/{id}`, `/{id}/dispatch`, `/{id}/health`) | 1-to-N sync groups & live anomaly health |
| `GET` | `/api/v1/diagnostics/devices/{serial}/state` · `/events` | Diagnostics snapshot & **[SSE]** live stream |
| `POST` / `GET` | `/api/v1/diagnostics/devices/{serial}/perf/{start,stop,clear,export}` | Control live profiler & export CSV/JSON |
| `POST` / `PUT` / `GET` | `/api/v1/diagnostics/devices/{serial}/net/{start,stop,config,har}` | Capture, weak-network throttling, Mock rules & HAR export |
| `POST` | `/api/v1/devices/{serial}/forensics-bundle` | 1-click redacted Bug Forensics JSON or `?format=zip` |

### Automation, AI Harness, MCP & Plugins
| Method | Endpoint | Purpose |
| :--- | :--- | :--- |
| `GET` / `POST` / `PUT` / `DELETE` | `/api/v1/automation/projects` · `/suites` · `/test-cases` · `/elements` | Manage automation projects, suites, cases & elements |
| `GET` | `/api/v1/automation/cases/{id}/yaml` · `/projects/{id}/export` | Export deterministic YAML cases or project bundles |
| `POST` | `/api/v1/test-cases/{id}/run` · `/automation/suites/{id}/run` | Execute cases or suites across devices |
| `POST` | `/api/v1/webhooks/suites/{id}/trigger` | CI Webhook trigger |
| `GET` / `PUT` | `/api/v1/ai/config` | Configure BYOK / private LLM gateway |
| `POST` | `/api/v1/ai/generate-case` · `/generate-mock` · `/diagnose-logs` | AI case generation, NL Mock & log diagnosis |
| `GET` / `POST` | `/api/v1/harness/sessions` (`/presets`, `/{id}/events`, `/steer`, `/export-case`) | AI Workbench sessions & YAML export |
| `GET` / `POST` / `DELETE` | `/api/v1/visual/baselines` (`/{id}`, `/compare`, `/{id}/approve`, `/diffs`) | Visual regression baselines, pure-Go heatmap diffs & baseline approval |
| `GET` / `POST` / `PUT` / `DELETE` | `/api/v1/alerts/channels` (`/{id}`, `/{id}/test`, `/deliveries`) | Feishu / DingTalk / WeCom / Slack / Webhook alerting & delivery history |
| `GET` / `POST` / `PUT` / `DELETE` | `/api/v1/patrols` (`/{id}`, `/{id}/trigger`, `/{id}/runs`, `/cron-preview`) | Scheduled Cron patrols, immediate triggers & execution history |
| `POST` | `/api/v1/mcp` | Streamable HTTP MCP JSON-RPC 2.0 endpoint (`?profile=readonly\|standard\|full`, 12/32/34 built-in tools) |
| `GET` / `PUT` / `POST` / `DELETE` | `/api/v1/mcp/profile` · `/mcp/connectors` · `/plugins` | Manage MCP profiles, inbound connectors & sandboxed plugins |
| `GET` / `POST` | `/api/v1/skills` (`/import-md`, `/{id}/export-md`, `/{id}/fork`) | Manage Dual-Habitat `SKILL.md` templates, Markdown import/export & team forks |
| `POST` | `/api/v1/embed/tokens` | Issue scoped, short-lived `at_emb_...` tokens for seamless system embedding (Full & Chromeless) |

### Enterprise (`AERO1` Cluster License)
| Method | Endpoint | Purpose |
| :--- | :--- | :--- |
| `*` | `/api/v1/ee/{workspaces,sso,approvals,watermark,audit-logs,license}` | Multi-tenant RBAC, SSO, approvals, blind watermarks, audit logs & Ed25519 license |
| `*` | `/wd/hub/*` | Pure-Go W3C WebDriver compatibility gateway for existing WebDriver suites |

---

## 3. Unified CLI Subcommands (`aerotest`)

| Command | Usage |
| :--- | :--- |
| **`up`** | `aerotest up [--listen 127.0.0.1:8080]` *(start AeroTest Studio; use `--listen 0.0.0.0:8080` for `Team` LAN sharing)* |
| **`doctor`** | `aerotest doctor [--json]` *(diagnose USB drivers, ADB/iOS/HDC toolchains, and host health)* |
| **`devices`** | `aerotest devices [--json]` *(query connected tri-platform devices as structured JSON)* |
| **`skill install`** | `aerotest skill install [--target cursor\|claude-code\|codex\|trae\|antigravity] [<slug>]` *(install Dual-Habitat `SKILL.md`)* |
| **`run`** | `aerotest run <file.yaml> [--server URL] [--token TOK] [--serial s1,s2] [--wait] [--junit report.xml]` *(exits `0` pass, `1` fail, `2` error)* |
| **`mcp`** | `aerotest mcp [--server URL] [--token TOK] [--workspace WS]` *(stdio JSON-RPC proxy)* |
| **`mcp install`** | `aerotest mcp install --client cursor\|claude-code\|claude-desktop\|trae\|antigravity\|print [--scope user\|project] [--dry-run] [--uninstall]` |
| **`connect`** | `aerotest connect <serial> [--target auto\|adb\|ios_wda\|harmony_hdc] [--port 0]` *(transparent remote device tunnel)* |

---

## 4. 12-Byte Binary Wire Frame Layout (v1)

Frames over `/api/v1/sessions/{sessionId}/stream` start with a 12-byte Big-Endian header:

| Offset | Field | Type | Notes |
| :--- | :--- | :--- | :--- |
| `0` | `Version` | `uint8` | Fixed `0x01` |
| `1` | `FrameType` | `uint8` | Upstream `0x01..0x09` · Downstream `0x10..0x17` |
| `2..3` | `Flags` | `uint16` | Rotation, action type, FPS, or command enum |
| `4..11` | `TimestampUs` | `uint64` | Microsecond timestamp |
| `12..N` | `Payload` | `[]byte` | Frame-specific binary payload |

- **Upstream (`0x01`–`0x09`)**: `0x01` H.264 SPS/PPS · `0x02` IDR Keyframe · `0x03` P-Frame · `0x04` ScreenMeta · `0x05` Clipboard · `0x06` Pong · `0x07` JPEG Frame · `0x08` AudioConfig · `0x09` AudioPacket.
- **Downstream (`0x10`–`0x17`)**: `0x10` Touch · `0x11` Scroll · `0x12` Key · `0x13` TextInject · `0x14` SetClipboard · `0x15` SetQuality · `0x16` Ping · `0x17` DeviceCommand (`1` Rotate, `2` ScreenOff, `3` ScreenOn, `4` Notifications, `5` VolUp, `6` VolDown, `7` Mute).
