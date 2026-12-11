# REST API & 12-Byte Wire Protocol Reference

This reference documents AeroTest v0.2.0's complete HTTP REST / WebSocket API catalog and the byte-level 12-byte Big-Endian binary streaming and input wire protocol for CI/CD integration, custom tooling, and platform extensions.

---

## 1. Authentication & Request Conventions

1. **Base Prefix**: All endpoints reside under `/api/v1` and exchange UTF-8 `application/json` unless otherwise noted.
2. **Authentication Modes**:
   - **`local` Loopback Passwordless Mode**: When `aerotest-server` binds strictly to `127.0.0.1` / `localhost` / `::1` with `--mode=auto` or `local`, requests run under a local admin principal without tokens.
   - **`server` JWT Bearer Mode**: Authenticate via `POST /api/v1/auth/login` (or SSO) and pass `Authorization: Bearer <jwt>` on subsequent HTTP calls (pass header `X-AeroTest-Workspace: <wsId>` or query fallback `?workspaceId=<wsId>` to scope multi-tenant workspace calls).
   - **Browser WebSocket One-Time Ticket (`ws-ticket`)**: Exchange your JWT via `POST /api/v1/auth/ws-ticket` for a short-lived single-use `ticket`, then connect WebSockets with `?ticket=<ticket>`.
   - **CI Webhook Token**: `POST /api/v1/webhooks/suites/{id}/trigger` authenticates without a user JWT via constant-time verification of header `X-AeroTest-Webhook-Token` or query parameter `?token=<webhookToken>`.

---

## 2. HTTP REST & WebSocket Endpoint Catalog

### 1. System Health, Authentication & Lifecycle

| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` | `/api/v1/health` | Liveness & readiness probe returning `ok`, `version`, `mode`, `storageDriver` (`sqlite`/`postgres`), and `coordinatorDriver` (`memory`/`redis`) |
| `GET` | `/api/v1/auth/mode` | Query active auth mode contract (`mode`: `"loopback"` / `"password"`, `setupRequired`, `authenticated`) |
| `POST` | `/api/v1/auth/setup` | Bootstrap the initial `super_admin` account on first `server`-mode boot |
| `POST` | `/api/v1/auth/login` | Authenticate with username/password and receive a signed JWT |
| `POST` | `/api/v1/auth/logout` | Invalidate current auth session |
| `POST` | `/api/v1/auth/ws-ticket` | Issue a short-lived one-time ticket for browser WebSocket upgrades |
| `GET` | `/api/v1/events` | **[WebSocket]** Real-time workspace device hot-plug, lease state, and cluster event feed |
| `GET` | `/api/v1/system/update/status` | Inspect current binary version and hot-updater state |
| `POST` | `/api/v1/system/update/check` | Check trusted update manifest with mandatory SHA-256 digest verification |
| `POST` | `/api/v1/system/update/apply` | Verify SHA-256 digest and apply component update |
| `GET` | `/api/v1/diagnostics/bundle.zip` | Download an auto-redacted `.zip` diagnostic bundle (scrubs tokens, passwords, keys, and DSN credentials) |

### 2. Tri-Platform Devices, Direct File Push & Debug Dock

| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` | `/api/v1/devices` | List workspace device snapshots (`platform`, `osVersion`, `touchFallback`, `lease`, etc.) |
| `PATCH` | `/api/v1/devices/{serial}` | Update human-readable device alias (`{"alias": "HarmonyOS Mate60 QA"}`) |
| `POST` | `/api/v1/devices/{serial}/files` | **Direct `multipart/form-data` File Push** (`file` field + optional `targetDir`, up to `512 MiB`; pushes to Android `/sdcard/Download` or HarmonyOS NEXT `/data/local/tmp/Download`) |
| `GET` | `/api/v1/devices/{serial}/apps` | List installed packages (Android `pm` / iOS / HarmonyOS NEXT `bm dump -a`) |
| `POST` | `/api/v1/devices/{serial}/apps/install` | Streamed upload & installation for Android **`.apk`** and HarmonyOS NEXT **`.hap`** bundles |
| `POST` | `/api/v1/devices/{serial}/apps/{pkg}/launch` | Launch target package/bundle (auto-starts `EntryAbility` on HarmonyOS NEXT) |
| `POST` | `/api/v1/devices/{serial}/apps/{pkg}/stop` | Force-stop target package/bundle |
| `DELETE` | `/api/v1/devices/{serial}/apps/{pkg}` | Uninstall target package/bundle |
| `GET` | `/api/v1/devices/{serial}/ui-hierarchy` | Capture unified `UINode` hierarchy (Android Accessibility / iOS WDA / HarmonyOS `uitest dumpLayout`) |
| `GET` | `/api/v1/devices/{serial}/logcat` | **[WebSocket]** Live log stream (Android `logcat` / HarmonyOS NEXT **`hilog`**) |
| `POST` | `/api/v1/devices/{serial}/logcat/clear` | Clear on-device log buffer |
| `GET` | `/api/v1/devices/{serial}/shell` | **[WebSocket]** Interactive shell session (Android `adb shell` / HarmonyOS NEXT **`hdc shell`**) |
| `GET` | `/api/v1/devices/{serial}/webviews` | Discover active Android WebView DevTools Unix sockets or iOS WebKit targets |
| `POST` | `/api/v1/devices/{serial}/webviews/eval` | Evaluate JavaScript expressions inside a target hybrid WebView page |
| `GET` | `/api/v1/devices/{serial}/webview/cdp` | **[WebSocket]** Bidirectional Chrome DevTools Protocol (`CDP`) proxy tunnel |
| `POST` | `/api/v1/devices/{serial}/ios/wda` | Configure custom WebDriverAgent endpoint for an iOS device |
| `GET` / `POST` | `/api/v1/devices/{serial}/ios/ddi` | Inspect or verify/mount iOS Developer Disk Image (`DDI`) |

### 3. Exclusive Remote Sessions, Binary Media Stream & WebRTC P2P

| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `POST` | `/api/v1/sessions` | Acquire exclusive device lease (`serial`, `qualityPreset`: `"fluent"\|"hd"\|"original"`, `takeover`: `bool`) |
| `DELETE` | `/api/v1/sessions/{sessionId}` | Release active session lease (also aliased at `POST /api/v1/sessions/{sessionId}/release`) |
| `GET` | `/api/v1/sessions/{sessionId}/stream` | **[Binary WebSocket]** Multiplexed 12-byte audio/video/control frame stream (see Section 3) |
| `POST` | `/api/v1/sessions/{sessionId}/webrtc/offer` | Exchange SDP Offer/Answer for pure-Go `pion/webrtc` H.264 RTP video + `RTCDataChannel` P2P transport |
| `GET` | `/api/v1/agent/control` | **[Internal Agent WS]** Persistent outbound registration & control signaling channel for `aerotest-agent` |
| `GET` | `/api/v1/agent/stream/{sessionId}` | **[Internal Agent WS]** On-demand per-session binary media upstream pipe from `aerotest-agent` |

### 4. Automation Projects, Test Suites, CI Webhooks & 1-to-N Sync

| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` / `POST` | `/api/v1/automation/projects` | List or create automation projects (with `variables` dictionary & `popupWatchers`) |
| `GET` / `PUT` / `DELETE` | `/api/v1/automation/projects/{id}` | Get, update (variables, Popup Watchers, archive state), or delete a project |
| `GET` | `/api/v1/automation/projects/{id}/export` | Export portable `ProjectBundle` (`?format=yaml` or `?format=json`) |
| `POST` | `/api/v1/automation/projects/import` | Import YAML or JSON `ProjectBundle` with automatic internal ID remapping |
| `GET` / `POST` / `DELETE` | `/api/v1/elements` (`/api/v1/elements/{id}`) | Manage shared project UI Element Library |
| `GET` / `POST` | `/api/v1/test-cases` | List or create test cases (`folder`, `priority`, `tags`, and `extractText`/`ifExistsTap`/`includeCase` steps) |
| `GET` / `PUT` / `DELETE` | `/api/v1/test-cases/{id}` | Get, update, or delete a test case |
| `POST` | `/api/v1/test-cases/{id}/clone` | Deep-clone an existing test case |
| `POST` | `/api/v1/test-cases/{id}/run` | Execute a single test case concurrently across one or more devices |
| `GET` | `/api/v1/test-runs` (`/api/v1/test-runs/{id}`) | Query test run results, step timings, extracted variables, dismissed popups, and screenshots |
| `GET` / `POST` | `/api/v1/automation/suites` | List or create Test Suites (`setupCaseId`, `caseIds`, `teardownCaseId`) |
| `GET` / `PUT` / `DELETE` | `/api/v1/automation/suites/{id}` | Inspect (including `webhookToken`), update, or delete a Test Suite |
| `POST` | `/api/v1/automation/suites/{id}/run` | Run a full Test Suite concurrently across target `deviceSerials` |
| `GET` | `/api/v1/automation/suite-runs` (`/{id}`) | Query Test Suite execution status and aggregated pass/fail/healed counts |
| `GET` | `/api/v1/automation/suite-runs/{id}/report.html` | **Render standalone offline single-file HTML multi-device matrix report** |
| `POST` | `/api/v1/webhooks/suites/{id}/trigger` | **JWT-free CI/CD Webhook trigger**: authenticates via `X-AeroTest-Webhook-Token` or `?token=`, accepting explicit `deviceSerials` or auto-selecting idle devices by `platform` & `maxDevices` |
| `GET` / `POST` / `DELETE` | `/api/v1/sync-groups` (`/{id}`) | Create or tear down a 1-to-N cross-platform semantic sync group |
| `POST` | `/api/v1/sync-groups/{id}/dispatch` | Broadcast a semantic master action across all follower devices in a sync group |

### 5. AI Suite & Enterprise Governance (EE)

| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` / `PUT` | `/api/v1/ai/config` | Read or update AI gateway settings (OpenAI-compatible / Ollama / Offline Heuristic, masked API keys) |
| `POST` | `/api/v1/ai/generate-case` | Generate executable `TestStep` sequences from natural language + live device UI tree |
| `POST` | `/api/v1/test-runs/{id}/ai-analyze` | Run AI root-cause analysis on a failed or self-healed `TestRun` |
| `POST` | `/api/v1/ai/diagnose-logs` | Diagnose raw Logcat / Hilog / Sidecar crash logs into severity + remediation steps |
| `GET` / `POST` | `/api/v1/ee/workspaces` | List or create isolated multi-tenant workspaces |
| `GET` / `POST` / `DELETE` | `/api/v1/ee/workspaces/{id}/members` (`/{userId}`) | Manage workspace members and 5-tier RBAC role assignments |
| `GET` / `PUT` / `POST` | `/api/v1/ee/sso/config` (`/api/v1/ee/sso/login`) | Configure OIDC / LDAP SSO policies and perform SSO login |
| `GET` / `POST` | `/api/v1/ee/approvals` (`/{id}/review`, `/policy`) | Submit/review device borrowing requests and toggle mandatory approval policy |
| `GET` / `PUT` | `/api/v1/ee/watermark` | Read or update dynamic anti-leak blind screen watermark settings |
| `GET` | `/api/v1/ee/audit-logs` | Query immutable security audit logs |
| `GET` / `PUT` | `/api/v1/ee/billing/usage` (`/api/v1/ee/billing/plan`) | Inspect concurrency slots, device minutes, AI Credits usage, and update workspace billing tier |

---

## 3. 12-Byte Binary Frame Wire Specification (v1)

Every binary frame transmitted over `/api/v1/sessions/{sessionId}/stream` (and WebRTC `RTCDataChannel`) starts with a fixed **12-byte Big-Endian (`BE`) header** followed immediately by `Payload`:

### 1. Common 12-Byte Header Layout

| Byte Offset | Field | Type | Description |
| :--- | :--- | :--- | :--- |
| `0` | `Version` | `uint8` | Wire protocol version; fixed at `0x01` |
| `1` | `FrameType` | `uint8` | Frame type opcode: upstream `0x01..0x09`, downstream `0x10..0x17` |
| `2..3` | `Flags` | `uint16` (BE) | Type-specific compact metadata (rotation angle, touch/key action, target FPS, or device command enum) |
| `4..11` | `TimestampUs` | `uint64` (BE) | Microsecond timestamp (capture PTS or client monotonic timestamp in `μs`) |
| `12..N` | `Payload` | `[]byte` | Type-specific binary payload bounded by the WebSocket message frame |

---

### 2. Upstream Frames (`Agent -> Server -> Browser`, `0x01` – `0x09`)

| `FrameType` | Identifier | `Flags` | `Payload` Byte Layout & Semantics |
| :--- | :--- | :--- | :--- |
| **`0x01`** | `FrameVideoConfig` | `0` | H.264 Annex-B `SPS/PPS` parameter sets (cached in `Relay` for instant viewer startup) |
| **`0x02`** | `FrameVideoKeyframe` | `0` | H.264 Annex-B **IDR Keyframe** NALU bytes |
| **`0x03`** | `FrameVideoPFrame` | `0` | H.264 Annex-B non-key predicted (`P-Frame`) NALU bytes |
| **`0x04`** | `FrameScreenMeta` | `Rotation` (`0`/`90`/`180`/`270`) | **Fixed 8 bytes**: `CodedWidth(u16)` + `CodedHeight(u16)` + `PhysicalWidth(u16)` + `PhysicalHeight(u16)` |
| **`0x05`** | `FrameClipboardEvent` | `0` | UTF-8 clipboard text emitted on device clipboard change |
| **`0x06`** | `FramePong` | `0` | **0 bytes**; `TimestampUs` echoes client `0x16 FramePing` timestamp for exact RTT measurement |
| **`0x07`** | `FrameVideoJPEG` | `0` | Complete JPEG image frame (used by iOS WDA, **HarmonyOS NEXT `hdc`**, and Android Level 4 `screencap` fallback) |
| **`0x08`** | `FrameAudioConfig` | `0` | **Fixed 8 bytes** *(new in v0.2.0)*: `SampleRate(u32, default 48000)` + `Channels(u16, default 2)` + `Codec(u16: 1=PCM_S16LE, 2=OPUS)` |
| **`0x09`** | `FrameAudioPacket` | `0` | **Audio Sample Packet** *(new in v0.2.0)*: Raw interleaved `PCM_S16LE` or Opus audio frame bytes |

---

### 3. Downstream Control Frames (`Browser -> Server -> Agent`, `0x10` – `0x17`)

| `FrameType` | Identifier | `Flags` | `Payload` Byte Layout & Semantics |
| :--- | :--- | :--- | :--- |
| **`0x10`** | `FrameTouchEvent` | `TouchAction` (`0`=Down, `1`=Up, `2`=Move, `3`=Cancel) | **Fixed 14 bytes**: `PointerID(u32)` + `X(u16)` + `Y(u16)` + `ScreenWidth(u16)` + `ScreenHeight(u16)` + `Pressure(u16, 0..65535)` |
| **`0x11`** | `FrameScrollEvent` | `0` | **Fixed 16 bytes**: `X(u16)` + `Y(u16)` + `ScreenWidth(u16)` + `ScreenHeight(u16)` + `HScroll(i32)` + `VScroll(i32)` |
| **`0x12`** | `FrameKeyEvent` | `KeyAction` (`0`=Down, `1`=Up, `2`=Click) | **Fixed 8 bytes**: `KeyCode(u32)` (Android standard keycode, mapped natively on iOS/HarmonyOS) + `MetaState(u32)` |
| **`0x13`** | `FrameTextInject` | `0` | UTF-8 text string injected directly into the focused input field |
| **`0x14`** | `FrameSetClipboard` | `1`=Set & auto-paste, `0`=Set only | UTF-8 text string written to the device clipboard |
| **`0x15`** | `FrameSetQuality` | `MaxFPS` (`uint16`, e.g., `30` / `60`) | **Fixed 6 bytes**: `MaxSize(u16, max long-edge px)` + `BitRate(u32, bps)` |
| **`0x16`** | `FramePing` | `0` | **0 bytes**; periodic client heartbeat for RTT telemetry |
| **`0x17`** | `FrameDeviceCommand` | `DeviceCommandType` (`1..7`, below) | **0 bytes**; executes immediate hardware/system shortcut specified in `Flags` |

#### `0x17 FrameDeviceCommand` Opcode Enum (`Flags` Value)

| `Flags` Value | Constant | Action |
| :--- | :--- | :--- |
| `1` | `DeviceCmdRotate` | Toggle device portrait / landscape orientation |
| `2` | `DeviceCmdScreenPowerOff` | Turn off physical display backlight while keeping stream active |
| `3` | `DeviceCmdScreenPowerOn` | Wake physical display backlight |
| `4` | `DeviceCmdExpandNotifications` | Expand system notification shade |
| `5` | `DeviceCmdVolumeUp` | *(new in v0.2.0)* Increase device media/system volume (`VOLUME_UP`) |
| `6` | `DeviceCmdVolumeDown` | *(new in v0.2.0)* Decrease device media/system volume (`VOLUME_DOWN`) |
| `7` | `DeviceCmdVolumeMute` | *(new in v0.2.0)* Toggle device mute (`VOLUME_MUTE`) |
