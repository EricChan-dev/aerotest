# Architecture Overview

For engineers curious about what runs under the hood: AeroTest is designed for **zero runtime bloat**, **bounded memory under long sessions**, and **graceful compatibility on legacy hardware**.

---

## 1. Single-Binary Design

- **Pure Go (`CGO_ENABLED=0`)**: Compiles into a single unified `aerotest` binary (plus lightweight `aerotest-agent` for `Team` worker nodes and multi-host `Enterprise` racks) with zero external runtime dependencies (no Java, Node.js, Python, MySQL, or `libimobiledevice`).
- **Embedded Web Studio & SQLite**: The React frontend and pure-Go SQLite database are bundled directly inside the server executable.
- **In-Process Local Bridge vs. Distributed Nodes**: `Personal` runs the device agent in-process over zero-copy memory channels (up to 5 local USB devices); `Team` extends local capture with 1 remote `aerotest-agent` worker node (up to 2 nodes and 15 online devices total); `Enterprise` connects unlimited remote `aerotest-agent` nodes outbound via multiplexed WebSockets.

---

## 2. Low-Latency Media & Transport Pipeline

| Layer | Implementation |
| :--- | :--- |
| **Android Video** | Built-in hardware H.264 stream decoded via browser **WebCodecs GPU**, with **MSE/JMuxer** fallback on HTTP and **pure-Go WebRTC P2P** option |
| **iOS Video & Control** | Pure-Go `usbmuxd` USB multiplexing + managed macOS `WebDriverAgent` (MJPEG + WDA touch/UI) |
| **HarmonyOS NEXT** | Native `hdc` discovery, screen stream, `.hap` install, `uitest` hierarchy & `hilog` |
| **Backpressure Control** | Bounded frame queues drop stale non-key frames under slow networks to keep latency and RAM flat |

---

## 3. 4+1 Legacy Device Compatibility Ladder

When a device rejects modern codecs or touch APIs, AeroTest degrades gracefully instead of showing a black screen:

1. **Level 1**: Hardware H.264 60fps + native WebCodecs / WebRTC
2. **Level 2**: Resolution / bitrate step-down (`1080p → 720p → 540p`)
3. **Level 3**: MSE / JMuxer fallback on non-HTTPS origins
4. **Level 4**: Legacy `screencap` JPEG stream for Android 4.4–6.0 devices
5. **+1 Touch Recovery**: Automatic hot-fallback to ADB shell touch input on restricted Xiaomi / vivo / OPPO ROMs
