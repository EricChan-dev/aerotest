# Why AeroTest? (Architectural Generational Gap vs. OpenSTF, Sonic & Appium)

In an era where AI Coding Agents generate thousands of lines of mobile application code in minutes, the engineering bottleneck has shifted decisively from **writing application code** to **interacting with real physical hardware and verifying deterministic regressions**.

Emulators cannot reproduce OEM ROM permission quirks, native **HarmonyOS NEXT (`hdc`)** behavior, overseas physical SIM carrier networks (bank SMS OTPs, USSD payment menus), financial security keyboards, or custom automotive/POS hardware rigs. Yet most teams building internal device labs remain trapped by decade-old architectural baggage.

This whitepaper breaks down the four foundational systems-engineering differences between **AeroTest** and legacy stacks (**OpenSTF**, **Sonic Cloud**, and standalone **Appium / `uiautomator2`**).

---

## 1. Zero-VM Static Binaries vs. the 4-Runtime Jenga Stack

### Legacy Multi-Runtime Sprawl (`500MB ~ 2GB+`)
Deploying first- and second-generation open-source device farms typically requires assembling **four heavyweight runtime ecosystems** on control and agent hosts:
- **Java JVM / Spring Boot** (`300~500MB+` heap footprint plus brokers or registries);
- **Node.js + Appium `node_modules`** (`400~800MB` pinned to brittle Node versions);
- **External Databases & Messaging** (MySQL or RethinkDB + ZeroMQ + Protobuf);
- **Native C/C++/Python Dynamic Libraries** (`libimobiledevice`, `GraphicsMagick`, precompiled NDK `.so` binaries).

Whenever a host macOS or Linux upgrade breaks `glibc` or dynamic library ABI compatibility, agent nodes crash—forcing companies to dedicate 1–2 full-time SDETs just to keep the farm alive.

### AeroTest's Zero-CGO Single-Binary Discipline (`~17–28MB` Server / `7.5MB` Agent)
AeroTest enforces **`CGO_ENABLED=0` pure-Go static compilation (`-ldflags="-s -w"`)** across every package:
- **Zero External Runtime Pollution**: The full-stack control plane (`aerotest-server`) compiles into a single self-contained static executable (`~17–28MB` stripped), while the standalone distributed collector (`aerotest-agent`) weighs just **`7.5MB`**, delegating H.264 video decoding directly to the engineer's existing Chrome / Edge / Safari GPU;
- **Pure-Go Wire Protocols**: Hand-crafted pure-Go implementations of `usbmuxd` (iOS), ADB Smart Sockets (Android), and `hdc` (HarmonyOS NEXT), bundled with pure-Go SQLite and an embedded React 19 Web Studio—**1-second startup with zero Java, Node.js, MySQL, or `libimobiledevice` installation**;
- **Progressive HA Scaling**: Upgrade to stateless multi-replica Enterprise HA simply by passing `--database-url postgres://...` and `--redis-url redis://...` (pure-Go `pgx/v5` + `go-redis/v9`) using the exact same static binary.

---

## 2. `context.Context` Cascade Cleanup vs. 6-Hop Zombie Process Chains

### Why Legacy Farms Suffer Port Deadlocks After USB Replugs
In traditional multi-hop bridge architectures, a single tap in the browser traverses **5–6 cross-language process boundaries**:

```text
Browser -> Java Gateway -> Java Agent -> Node.js Appium -> ADB Server -> On-Device Java Server / minicap(.so)
```

- **Orphaned Zombie Processes**: Any transient USB cable jiggle or Wi-Fi drop that fails to propagate teardown signals across every language boundary leaves orphaned `adb forward` ports and zombie daemons on the host, locking the device in perpetual "connection timeout."
- **`minicap.so` Private Symbol Breakage**: OpenSTF-era `minicap` hooks undocumented private Android C++ `SurfaceComposerClient` symbols—causing immediate `SIGSEGV` crashes whenever Android ships a new major OS release.

### AeroTest Direct Pipes & Sub-Millisecond Teardown
AeroTest eliminates Node.js intermediaries and `minicap.so` completely:

```mermaid
flowchart LR
  Web["Browser WebCodecs / WebRTC"] <-->|"12-Byte Binary Frame"| Server["aerotest-server<br/>(Relay + Lease Hub)"]
  Server <-->|"Zero-Copy Bridge / Reverse WS"| Agent["agentcore (7.5MB)<br/>Go context.Context Tree"]
  Agent <-->|"Native Socket / scrcpy / WDA / hdc"| Phone["Android · iOS · HarmonyOS Hardware"]
```

Every streaming session, port tunnel, and Logcat/Hilog reader is bound to a hierarchical Go `context.Context` cancellation tree. The instant a lease is released, a browser tab closes, or a USB cable is unplugged, `ctx.Done()` deterministically tears down every underlying socket, pipe, and goroutine within milliseconds—**zero zombie processes and zero port leaks**.

---

## 3. H.264 WebCodecs + Constant-Memory Backpressure vs. MJPEG OOM Floods

When streaming 20–50 concurrent physical devices, media pipeline backpressure determines whether your server runs for months or crashes with an Out-Of-Memory panic:

| Dimension | Legacy MJPEG Image Streams | **AeroTest 12-Byte H.264 + Slow-Consumer Dropper** |
| :--- | :--- | :--- |
| **Per-Device Bandwidth** | **15 ~ 30 Mbps / device** (saturates Gigabit LAN at ~30 devices) | **1 ~ 3 Mbps / device** (on-device HW H.264 + browser `WebCodecs` GPU decode) |
| **Background Tab / Weak WAN Memory** | Unbounded frame queues buffer thousands of JPEGs when a browser tab backgrounds, **triggering server OOM crashes** | `Relay` caches the latest `0x01 SPS/PPS` & `0x08 AudioConfig` and runs `drainStaleVideoFramesLocked` to drop stale queued frames—**server memory stays `O(1)` constant** |
| **Foreground Catch-Up Latency** | Replays seconds of buffered historical frames in fast-forward | Drops stale P-frames to align with the next IDR keyframe—**50ms instant real-time audio/video resync** |
| **Low-Latency P2P Option** | Requires external C++ Janus / Mediasoup clusters | Built-in pure-Go `pion/webrtc` H.264 RTP + `RTCDataChannel` hot-switching |

---

## 4. "Ceiling Maxed, Floor Guaranteed": 4-Level Legacy Fallback & Transparent Boundaries

Real enterprise hardware labs house flagship Snapdragon / HarmonyOS NEXT phones alongside **Android 4.4–7.0 retail POS terminals, automotive head units lacking hardware H.264 encoders, and OEM ROMs blocking synthetic input**.

AeroTest keeps modern stack requirements (Go 1.24, React 19, WebCodecs) strictly on the host and browser—imposing **zero modern SDK burden on target phones**—backed by an automatic **4-Level Encoding & Input Fallback Ladder**:

1. **`Level 1` (Modern Devices)**: H.264 Baseline 60fps hardware encoding + Android 11+ (`SDK >= 30`) 48kHz stereo live audio forwarding;
2. **`Level 2` (Android 5.0–10 or Audio-Restricted ROMs)**: Silently disables audio capture and falls back to default hardware H.264 video without interrupting control;
3. **`Level 3` (Headless IVI / Set-Top Boxes Without HW Encoders)**: Automatically downscales to `720p` and engages system software encoders (`OMX.google.h264.encoder` / `c2.android.avc.encoder`);
4. **`Level 4` (Android 4.4 `SDK < 21` or Total Encoder Failure)**: Never exits with a black screen—seamlessly falls back to the built-in `screencap` JPEG stream (`0x07`) + `adb shell input`. When MIUI/HyperOS, vivo, or OPPO ROMs throw `INJECT_EVENTS SecurityException`, AeroTest **hot-switches touch/key injection to asynchronous `adb shell input` mid-stream**.

> [!NOTE]
> **Transparent Physical Hardware Boundaries**
> AeroTest documents objective physical hardware ceilings transparently for enterprise architects:
> - Devices falling back to **`Level 4` (Android 4.4 KitKat)** render at **3 ~ 8 fps** due to OS `screencap` overhead, and native Android 4.4 `input text` only accepts ASCII characters;
> - **Legacy iOS 12 / 13 devices** dropped by modern Xcode require a pre-signed legacy WDA `.ipa` installed beforehand (AeroTest's pure-Go `usbmuxd` layer remains 100% compatible and auto-falls back from MJPEG to `/screenshot` polling on 2.5s timeout);
> - **1GB RAM entry-level legacy devices** take **1.5 ~ 3s** to execute `uiautomator dump`, reflecting physical device CPU limits.

---

## 5. Beyond Standalone Appium: The "Explore -> Standardize -> Self-Heal" Golden Loop

Appium and `uiautomator2` are single-host scripting libraries—they lack cross-host device lease arbitration, lack 60fps live visual streams, and leave AI Agents stranded whenever an SMS OTP or biometric prompt appears.

AeroTest unifies **60fps Remote Studio + Deterministic `TestSuite` Orchestration + Native `MCP Server` / 3-Tier AI Self-Healing** into one closed loop:

```mermaid
flowchart LR
  Explore["1. Explore<br/>Human 12px Semantic Recorder<br/>or AI Agent via Native MCP"] -->|"export_session_to_testcase<br/>1-Click Crystallize"| Standardize["2. Standardize<br/>CI Webhook Multi-Device TestSuite<br/>Millisecond · Zero-Token · Deterministic"]
  Standardize -->|"UI Redesign Breaks Locator"| Heal["3. Self-Heal<br/>DOM Similarity -> LLM UI Tree<br/>-> Multimodal Vision 3-Tier Healing"]
  Heal -->|"Auto-Updates Saved Selector"| Standardize
```

- **Explore once with AI or human touch**: Let Claude Code / Cursor explore a new feature over [AeroTest's Native MCP Server](/en/guide/mcp-server)—or record manually with 12px jitter-debounced semantic binding—and crystallize the trace into a structured `TestCase`;
- **Run 10,000 times in CI at zero token cost**: Nightly CI Webhooks execute deterministic `TestSuite` matrices across dozens of Android, iOS, and HarmonyOS devices and emit standalone offline HTML reports;
- **60fps Human-in-the-Loop hot takeover**: Whenever an AI Agent hits a CAPTCHA, physical SIM OTP, or FaceID check, `request_human_takeover` illuminates the Web Studio banner so a human engineer resolves the blocker in 5 seconds and hands control right back.

---

## Further Reading

- [Native MCP Server Guide (Connect Claude Code, Cursor, Trae & Antigravity)](/en/guide/mcp-server)
- [Enterprise Device Lab Hardware BOM & Anti-Swelling Guide](/en/guide/hardware-lab-bom)
- [Financial & High-Security App Testing Best Practices (`FLAG_SECURE` & Air-Gap)](/en/guide/financial-security)
