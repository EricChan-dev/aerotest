# Zero-CGO Architecture & Full-Stack Compatibility

From day one, AeroTest has enforced three non-negotiable architectural invariants: **100% `CGO_ENABLED=0` static cross-compilation, 100% Apache-2.0 clean-room licensing, and zero black-screen failures across legacy or heavily customized OEM devices**. This guide details the systems engineering behind AeroTest v0.2.0.

---

## 1. 100% Zero-CGO Pure-Go Static Binary Design

Legacy device farm tools are notoriously fragile to install because they depend on native C/C++ shared libraries (`mattn/go-sqlite3`, `libimobiledevice`, C FFmpeg/WebRTC bindings, or precompiled NDK `minicap.so` blobs). A single `glibc` mismatch or missing system header breaks deployment.

AeroTest replaces every native C dependency with a **pure-Go protocol implementation**:

| Subsystem | Pure-Go Technology in AeroTest | Engineering Benefit |
| :--- | :--- | :--- |
| **Embedded Web Studio** | Go `embed.FS` bundling the production React 19 SPA | No separate Nginx static hosting needed; one binary serves UI + API + WS |
| **Embedded Relational Store** | Pure-Go SQLite engine (default out of the box) | Persists device aliases, projects, suites, and audit logs with zero external DB |
| **Enterprise HA Store & Coordinator** | `jackc/pgx/v5` + `redis/go-redis/v9` | Pure network drivers; upgrade to stateless HA replicas via two CLI flags |
| **WebRTC Media & Control Engine** | Pure-Go `pion/webrtc` H.264 Annex-B RTP + `RTCDataChannel` | Delivers sub-30ms P2P streaming inside a 17MB binary without `libwebrtc` |
| **iOS Device Stack** | Pure-Go Unix/TCP `usbmuxd` socket multiplexer + WDA client | Drives physical iPhones & iPads on macOS and Linux without `libimobiledevice` |
| **HarmonyOS NEXT & Android Stack** | Pure-Go ADB Smart Socket client + `HDCExecutor` abstraction | Cleanly manages Android 4.4–15+ and HarmonyOS NEXT 5.0+ side by side |

Because `CGO_ENABLED=0` holds across the entire workspace, a single Linux CI runner cross-compiles production binaries for `linux/amd64`, `linux/arm64`, `darwin/arm64`, `darwin/amd64`, and `windows/amd64` in seconds.

---

## 2. Dual Transport Topology: Zero-Copy Memory Bridge vs. Reverse WS Mux Tunnel

`aerotest-server` decouples control/media routing from `agentcore` via a unified bridge interface supporting both single-node and distributed cluster deployments:

```mermaid
flowchart TB
  subgraph ControlPlane["aerotest-server Control Plane"]
    Hub["Device & Lease Hub<br/>(Memory / Redis Coordinator)"]
    Relay["Stream Relay & Slow-Consumer Dropper<br/>(Caches SPS/PPS + ScreenMeta + AudioConfig)"]
    WebRTC["Pion WebRTC Bridge<br/>(H.264 RTP + DataChannel)"]
  end

  subgraph LocalMode["All-in-One Mode (--embed-agent=true)"]
    MemBridge["In-Process Zero-Copy Memory Bridge<br/>(Direct Go channels, zero loopback socket copy)"]
    LocalCore["Embedded agentcore"]
    MemBridge <--> LocalCore
  end

  subgraph ClusterMode["Distributed Cluster Mode (aerotest-agent)"]
    WSTunnel["Reverse Binary WS Tunnel<br/>(/api/v1/agent/control + /api/v1/agent/stream/{sid})"]
    RemoteCore["Remote aerotest-agent (7.3MB)"]
    WSTunnel <--> RemoteCore
  end

  Hub <--> MemBridge
  Relay <--> MemBridge
  Hub <--> WSTunnel
  Relay <--> WSTunnel
  Relay --> WebRTC
```

1. **In-Process Zero-Copy Memory Bridge**:
   When `--embed-agent=true` (default), H.264 NALUs, JPEG frames, and PCM audio slices read from USB devices pass directly into the Server `Relay` in memory—**zero loopback TCP serialization and zero extra latency**.
2. **Outbound Reverse WS Mux Tunnel**:
   Remote `aerotest-agent` nodes maintain one persistent `/api/v1/agent/control` signaling socket for hot-plug heartbeats and automation commands, and open dedicated `/api/v1/agent/stream/{sessionId}` binary pipes **on demand** only while an interactive viewing session is active.
3. **Slow-Consumer Backpressure Protection (`Relay`)**:
   `Relay` caches the latest `0x01 FrameVideoConfig (SPS/PPS)`, `0x04 FrameScreenMeta`, and `0x08 FrameAudioConfig` so newly connected or reconnecting browsers initialize `VideoDecoder` and `AudioContext` instantaneously. If a viewer on a congested Wi-Fi link falls behind, `Relay` atomically drains stale queued P-frames and stale `0x09 FrameAudioPacket` chunks while preserving control frames—keeping audio/video locked to real time without stalling other viewers.

---

## 3. Unified 12-Byte Big-Endian Binary Wire Protocol

To eliminate the 33% bandwidth inflation of Base64 JSON framing and GC pauses during high-FPS streaming, AeroTest encapsulates all media, audio, telemetry, and input events in a compact **12-byte fixed-header Big-Endian binary frame**:

```text
 0                   1                   2                   3
 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|  Version (1)  |  FrameType    |          Flags (uint16)       |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                                                               |
+                     TimestampUs (uint64, μs)                  +
|                                                               |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                        Payload (N bytes...)                   |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

- **Upstream Frames (`0x01` – `0x09`)**: Carry H.264 `SPS/PPS` config (`0x01`), IDR keyframes (`0x02`), P-frames (`0x03`), screen dimensions & rotation (`0x04`), device clipboard updates (`0x05`), RTT `Pong` echoes (`0x06`), MJPEG frames (`0x07` shared across iOS WDA, HarmonyOS NEXT `hdc`, and Android Level 4 fallback), plus v0.2.0 **Audio Config (`0x08`)** and **Live Audio Packets (`0x09`)**.
- **Downstream Control Frames (`0x10` – `0x17`)**: Carry multi-touch pointers (`0x10`), normalized wheel scroll (`0x11`), hardware key events (`0x12`), UTF-8 text injection (`0x13`), clipboard write/paste (`0x14`), live quality presets (`0x15`), RTT `Ping` (`0x16`), and device commands (`0x17`: rotate, screen power, notifications, and **volume up/down/mute**).

See the complete byte-offset specification in [REST API & 12-Byte Wire Protocol Reference](/en/reference/api-protocol).

---

## 4. The 4+1 Legacy Device & Chinese ROM Self-Healing Ladder

Real enterprise QA racks rarely contain only pristine Pixel flagships; they include Android 4.4–6.0 industrial/automotive units, low-cost set-top boxes lacking hardware H.264 encoders, legacy iPhones, and Xiaomi MIUI/HyperOS, vivo, or OPPO phones with aggressive input security guards. AeroTest provides an automatic **4+1 fallback and self-healing matrix**:

### 1. 4+1 Video & Audio Acquisition Fallback Ladder

```mermaid
flowchart TD
  Start["Start Android Remote Session"] --> CheckSDK{"SDKInt >= 21<br/>(Android 5.0+)?"}
  CheckSDK -- "Yes" --> L1["Level 1: Scrcpy 2.7 Default HW H.264 + Audio (Android 11+)"]
  L1 -- "Codec/Resolution Rejected" --> L2["Level 2: Downscale Resolution & Bitrate on HW H.264"]
  L2 -- "HW Encoder Fails" --> L3["Level 3: Force Software OMX.google.h264.encoder"]
  L3 -- "SW Encoder Fails" --> L4["Level 4: Minimal Safe Profile (Video-Only)"]
  CheckSDK -- "No (Android 4.4 KitKat)" --> L5["Level 4+1 Ultimate Floor: legacyScreencapLoop"]
  L4 -- "All H.264 Profiles Exhausted" --> L5
  L5 --> OutJPEG["Continuous exec-out screencap -> JPEG Stream (0x07 FrameVideoJPEG)"]
```

- **Non-Disruptive Audio Downgrade**: On Android 11+ (`SDKInt >= 30`), Scrcpy 2.7 starts with `audio=true audio_codec=raw` (`48000Hz, 2ch, PCM_S16LE`). If the OEM ROM blocks internal audio capture (`0x00000000` header) or runs Android `< 11`, AeroTest cleanly disables only the audio goroutine (or restarts with `audio=false`) **without interrupting video or touch control**.
- **Legacy iOS WDA Stream Recovery**: If an older iPhone (e.g., iPhone 6s / iOS 12–15) drops its WDA MJPEG socket, the Agent seamlessly transitions to adaptive 8–12 FPS WDA `GET /screenshot` polling over `0x07 FrameVideoJPEG`.

### 2. Chinese ROM `SecurityException` Touch Self-Healing

On Xiaomi (MIUI / HyperOS), vivo, and OPPO phones, injecting touch events without first signing into a vendor account to enable *"USB debugging (Security settings)"* triggers `java.lang.SecurityException: Injecting input events requires the caller to have the INJECT_EVENTS permission`—leaving conventional tools stuck with a visible screen that ignores every click.

AeroTest continuously monitors the device `shellLog` stream in real time:
- The instant `SecurityException` or `INJECT_EVENTS` rejection is detected, the Agent flips `touchFallback = true` and notifies the Web Studio UI;
- All subsequent `Touch`, `Scroll`, `Key`, and `Text` frames automatically route through an asynchronous `adb shell input tap / swipe / keyevent` pipeline (with safe clipboard/Unicode handling for non-ASCII text);
- Similarly, if `uiautomator dump` fails with `could not get idle state` on animated screens, AeroTest automatically retries with `uiautomator dump --compressed`.

---

## 5. Multi-Engine Browser Decoding & Intranet Resilience

In the browser and Desktop Studio, AeroTest dynamically selects the optimal media renderer and hardens cross-browser edge cases:

```mermaid
flowchart LR
  Stream["Upstream Media<br/>(Binary WS or WebRTC P2P)"] --> Router{"Frame Type & Capability"}
  Router -->|"H.264 + WebRTC Active"| RTC["Native WebRTC Video Track<br/>(Ultra-low-latency P2P)"]
  Router -->|"0x01/0x02/0x03 + WebCodecs"| WC["WebCodecs VideoDecoder<br/>(GPU Hardware Canvas Render)"]
  Router -->|"0x01/0x02/0x03 + Plain HTTP / Legacy"| MSE["JMuxer MSE Engine<br/>(fMP4 MediaSource Fallback)"]
  Router -->|"0x07 FrameVideoJPEG"| IMG["Canvas 2D Bitmap Renderer<br/>(iOS / HarmonyOS / Legacy Android)"]
  Router -->|"0x08/0x09 PCM Audio"| Audio["WebAudio API AudioContext<br/>(Low-latency Stereo Playback)"]
```

- **Plain-HTTP Intranet Clipboard Fallback**: Browsers disable `navigator.clipboard` on non-HTTPS LAN URLs like `http://192.168.1.50:8080`. AeroTest's `safeCopyText()` transparently falls back to a hidden DOM selection copy so copying locators, shell commands, and CI Webhook URLs always works on internal IPs.
- **Cross-Browser Input Normalization**: Normalizes Firefox `WheelEvent.deltaMode` line units to pixels and prevents Safari elastic rubber-band bounce via strict `touch-action: none`.
- **10-Second Wi-Fi Drop Auto-Reconnect**: Transient network blips trigger exponential-backoff WebSocket reconnection within a 10-second window and automatically re-prime `SPS/PPS` keyframes alongside `<50ms` background-tab frame catch-up.
