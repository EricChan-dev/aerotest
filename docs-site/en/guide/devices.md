# Tri-Platform Device Setup (Android · iOS · HarmonyOS)

AeroTest v0.2.0 unifies physical **Android, iOS, and HarmonyOS (both pure HarmonyOS NEXT and dual-framework HarmonyOS 2.0–4.2)** devices under a single control plane. All three platforms share the exact same exclusive lease manager, remote studio, UI Hierarchy Inspector, 12px semantic recorder, Test Suite runner, 1-to-N semantic sync, and 3-tier AI self-healing engine.

---

## 1. Android Physical Devices (Android 4.4 – 15+)

### 1. Host Prerequisites
- Install Android SDK `platform-tools` (`adb`).
- **Zero-PATH Desktop Convenience**: The native Desktop Client (`AeroTest.app` / Windows `.exe`) automatically scans standard SDK installation paths (`%LOCALAPPDATA%\Android\Sdk\platform-tools`, `~/Library/Android/sdk/platform-tools`), so manual `PATH` edits are optional.

### 2. Device Preparation
1. Open **Settings → About phone** and tap **Build number** 7 times to unlock **Developer options**.
2. In **Developer options**:
   - Enable **USB debugging**;
   - Recommended: enable **Stay awake** while charging and **Install via USB**.
3. Connect via a data-capable USB cable, check **Always allow from this computer**, and tap **Allow**.

### 3. OEM & Custom ROM Tuning Guide

| Brand / ROM | Recommended Developer Settings | AeroTest Self-Healing Behavior |
| :--- | :--- | :--- |
| **Xiaomi / Redmi** (`MIUI` / `HyperOS`) | Enable *USB debugging* + ***USB debugging (Security settings)*** + *Install via USB* | If you cannot sign into a Mi Account to toggle *Security settings*, AeroTest catches `SecurityException` and **automatically switches to ADB Shell touch fallback** so clicks and swipes still work! |
| **vivo / iQOO** (`OriginOS` / `FuntouchOS`) | Enable *USB debugging* + ***USB simulated input*** | Automatically falls back to ADB Shell touch injection and flags `touchFallback` in the UI if disabled. |
| **OPPO / Realme / OnePlus** (`ColorOS`) | Enable *USB debugging* + ***Disable permission monitoring*** (at the bottom of Developer options) | Prevents OEM package installer blocks and input injection restrictions. |
| **Honor** (`MagicOS`) | Enable *USB debugging* + ***Allow ADB debugging in charge-only mode*** | Prevents device disconnects when USB mode resets to charging. |
| **Automotive IVI / Set-Top Boxes / Android 4.4–6.0** | Connect via USB or `adb connect <ip>:5555` over LAN | Devices without hardware H.264 codecs or `SDKInt < 21` automatically enter **Level 4 `screencap` JPEG streaming**, guaranteeing 100% visibility and control. |

### 4. Android Remote Studio Enhancements
- **Scrcpy 2.7 Real-Time Audio**: On Android 11 (`API 30`) and newer, click the speaker button in the session toolbar to stream 48kHz stereo device audio directly through WebAudio.
- **Drag-and-Drop Direct File Push**: Drag files from your desktop onto the live device canvas:
  - `.apk` files trigger streamed package installation;
  - Any other file (up to `512 MiB`) pushes directly to `/sdcard/Download/<safeName>`.

---

## 2. HarmonyOS Dual-Stack Physical Devices

To support Huawei's transition from AOSP-compatible dual-framework releases to pure single-framework HarmonyOS NEXT, AeroTest implements a **Dual-Stack HarmonyOS Engine**:

| HarmonyOS Generation | Underlying Protocol | Streaming & Input Pipeline | App Package | Studio Badge |
| :--- | :--- | :--- | :--- | :--- |
| **HarmonyOS NEXT (5.0+)**<br>*Pure Single-Framework* | Native **`hdc`** (`HarmonyOS Device Connector`) | `hdc` high-speed JPEG stream (`0x07`) + `uitest uiInput` click/longClick/swipe/keyEvent/inputText | **`.hap`** (`bm install`) | HarmonyOS Ring Badge · `HarmonyOS NEXT 5.x (HDC)` |
| **HarmonyOS 2.0 – 4.2**<br>*Dual-Framework Devices* | High-speed **`adb`** + Scrcpy 2.7 | 60fps H.264 GPU-decoded video + live audio + Scrcpy control socket | **`.apk`** | HarmonyOS Ring Badge · `HarmonyOS 4.x (ADB)` |

### 1. HarmonyOS NEXT (`hdc`) Host & Device Setup

1. **Install `hdc` Toolchain**:
   Install **DevEco Studio** or Huawei Command Line Tools. AeroTest automatically locates `hdc` in this order without requiring manual `PATH` setup:
   - `AEROTEST_HDC_PATH` environment variable (if set)
   - `hdc` / `hdc.exe` on system `PATH`
   - **macOS**: `/Applications/DevEco-Studio.app/Contents/sdk/*/openharmony/toolchains/hdc` and `.../hms/toolchains/hdc`
   - **Windows**: `%LOCALAPPDATA%\Huawei\Sdk\*\toolchains\hdc.exe` and `%ProgramFiles%\Huawei\DevEco Studio\sdk\*\toolchains\hdc.exe`
   > [!NOTE]
   > When `hdc` is absent on a host, the HarmonyOS watcher idles silently with zero errors and zero CPU overhead.
2. **Enable USB Debugging on Device**:
   On your HarmonyOS NEXT phone or tablet, navigate to **Settings → System → Developer options**, enable **USB debugging**, connect via USB, and tap **Allow**.
3. **Verify Connectivity**:
   ```bash
   hdc list targets -v
   ```
   Once listed as `Connected`, AeroTest automatically extracts brand, model, `const.ohos.fullname` OS version, display dimensions (`hidumper -s RenderService`), and battery level (`hidumper -s 3302`).

### 2. Full HarmonyOS NEXT Debugging & Automation Capabilities

- **Native `.hap` App Management**:
  Upload or drag-and-drop `.hap` bundles onto the canvas. AeroTest stages the bundle to `/data/local/tmp/`, executes `bm install -p`, cleans up temporary files, lists bundles via `bm dump -a`, and supports 1-click launch (`aa start -b <bundle> -a EntryAbility`), force-stop (`aa force-stop`), and uninstall (`bm uninstall`).
- **Direct File Push**: Drag any test asset onto a HarmonyOS NEXT screen to push it directly to `/data/local/tmp/Download/<safeName>`.
- **Unified `uitest dumpLayout` UI Hierarchy**:
  Opening the UI Inspector or running automation executes `uitest dumpLayout` and recursively normalizes ArkUI attributes (`id`, `text`, `type`, `description`, `bounds`, `clickable`, `scrollable`, etc.) into AeroTest's canonical `UINode` tree—**enabling HarmonyOS NEXT devices to participate natively in 1-to-N cross-platform semantic sync, Test Suites, and 3-tier AI locator self-healing**!
- **Live `Hilog` & Interactive `HDC Shell`**:
  The Bottom Debug Dock automatically binds the log viewer to `hdc -t <udid> shell hilog` and opens an interactive `hdc shell` terminal complete with HarmonyOS quick-command chips.

---

## 3. iOS Physical Devices (Pure-Go `usbmuxd` + `WDA`)

AeroTest communicates directly with `usbmuxd` over Unix/TCP sockets in pure Go—driving physical iPhones and iPads on **macOS** and **Linux** with zero `libimobiledevice` CGO dependencies.

### 1. Host Prerequisites
- **macOS**: `usbmuxd` is built into macOS (`/var/run/usbmuxd`); no extra daemon installation is needed.
- **Linux**: Install and start `usbmuxd` via your package manager (e.g., `sudo apt install usbmuxd` on Ubuntu/Debian).

### 2. Developer Disk Image (`DDI`) & WebDriverAgent (`WDA`)

Full-screen remote control and XCUITest touch injection on physical iOS devices require a signed **WebDriverAgentRunner (`WDA`)** active on the handset:

1. **Ensure Developer Disk Image (`DDI`)**:
   Mount automatically via Xcode or verify/mount through AeroTest's SHA-256 verified DDI endpoints (`GET` / `POST /api/v1/devices/{serial}/ios/ddi`).
2. **Build & Run `WDA`**:
   Sign `WebDriverAgentRunner` with your Apple Developer team certificate and launch it on the device (listening on `:8100` for HTTP control and `:9100` for MJPEG streaming by default):
   ```bash
   xcodebuild -project WebDriverAgent.xcodeproj \
     -scheme WebDriverAgentRunner \
     -destination "id=<DEVICE_UDID>" \
     USE_PORT=8100 MJPEG_SERVER_PORT=9100 \
     test
   ```
3. **Automatic `usbmuxd` Tunneling & Stream Resilience**:
   AeroTest automatically tunnels `:8100` and `:9100` over `usbmuxd` (or connects to a custom WDA endpoint configured via `POST /api/v1/devices/{serial}/ios/wda`):
   - **Video Pipeline**: Streams `:9100` MJPEG frames as `0x07 FrameVideoJPEG`; if an older iOS 12–15 handset drops its MJPEG socket, AeroTest **transparently falls back to adaptive 8–12 FPS WDA `GET /screenshot` polling**.
   - **Control & Inspection**: Touch gestures, swipes, hardware Home/Volume buttons, text input, and real-time `XCUITest` UI hierarchy snapshots run over pooled HTTP keep-alive tunnels.
   - **Safari / WKWebView Inspection**: Discover and evaluate JavaScript against live iOS WebKit targets via `/api/v1/devices/{serial}/webviews`.

---

## 4. Troubleshooting FAQ

### Q1: My phone is plugged in via USB, why doesn't it appear in the workspace?
1. Verify you are using a **data-capable USB cable** rather than a charge-only cable.
2. Run `adb devices` (Android) or `hdc list targets` (HarmonyOS NEXT) on the host. If `unauthorized`, unlock the phone screen and accept the RSA/debugging trust prompt.
3. If running inside Docker on macOS or Windows, ensure `adb -a nodaemon server start` is running on the host machine.

### Q2: Why did my Xiaomi / vivo screen ignore my very first click, then start working?
When *"USB debugging (Security settings)"* is turned off on Xiaomi/vivo ROMs, Scrcpy's initial input injection raises a `SecurityException`. AeroTest detects that exception within milliseconds and **automatically activates ADB Shell touch fallback** so subsequent taps and swipes execute seamlessly. For full 60Hz multi-touch responsiveness, enable *"USB debugging (Security settings)"* in Developer options.
