# Android & OEM ROM Troubleshooting

Android devices vary widely across OEM ROMs in how they enforce USB debugging permissions, background process freezing, and APK installation policies. This guide covers the most common real-world Android issues and how to fix them.

---

## 1. USB Shows `unauthorized`, `offline`, or No Device

Run `adb devices -l` or `aerotest doctor` first to verify low-level USB recognition:

| State | Common Cause | Resolution |
| :--- | :--- | :--- |
| **`unauthorized`** | The "Allow USB debugging" prompt was not accepted or is hidden behind the lock screen | Unlock the phone, check **"Always allow from this computer"**, and tap OK. If no prompt appears, tap **Revoke USB debugging authorizations** in Developer Options and replug the cable. |
| **`offline`** | Worn USB cable, insufficient power, unstable USB hub, or stalled `adbd` | Switch to a short, data-capable cable plugged directly into a host port. For multi-device labs, use a powered industrial USB 3.0 hub (see [Device Lab Hardware BOM](/guide/hardware-lab-bom)). |
| **Empty list** | Charge-only cable, USB mode stuck on "Charging only", or missing Windows driver | Pull down the notification shade and switch USB mode to **File Transfer (MTP)**. On Windows, install the OEM USB driver or Google USB Driver. |

::: tip Transient USB Glitches Self-Heal Automatically
AeroTest includes **USB disconnect debounce** and **per-device phantom-online self-healing**: brief cable jitter is absorbed silently, and if a single device's `adbd` hangs, AeroTest recovers only that device without disrupting other devices connected to the same host.
:::

---

## 2. OEM ROMs: Smooth Video Stream but Clicks / Swipes Do Nothing

If the 60fps video stream renders smoothly but mouse clicks or AI taps have no effect, the OEM ROM is blocking simulated touch/input injection. Enable the brand-specific toggles below:

### Xiaomi / Redmi (MIUI / HyperOS)
1. Open **Settings → Additional settings → Developer options**.
2. Ensure **USB debugging** is enabled.
3. **Required**: Scroll down and enable **"USB debugging (Security settings)"** (requires signing in to a Mi Account and confirming the countdown).
4. Also enable **"Install via USB"** if helper components fail to install.

### OPPO / OnePlus / realme (ColorOS / realme UI)
1. Open **Settings → Additional settings → Developer options**.
2. Scroll to the very bottom and enable **"Disable permission monitoring"**.
3. Ensure **USB debugging** and USB app installation are allowed.

### vivo / iQOO (OriginOS / Funtouch OS)
1. Open **Settings → System management → Developer options**.
2. Enable **USB debugging** and **"USB simulated clicking"** (sometimes labeled **"Allow simulated clicks"**).
3. Disable secondary USB installation confirmation prompts under **Security & Privacy**.

### Huawei / Honor (EMUI / MagicOS)
1. Enable **Developer options → USB debugging** and **"Allow ADB debugging in charge-only mode"** (prevents disconnects when USB mode resets).
2. Disable **"Verify apps over USB"** / **"Monitor apps installed by ADB"** to avoid blocking automated installs.

::: info AeroTest Fallback Touch Channel
Even if an OEM security toggle has not been enabled yet, AeroTest detects failed touch injection, automatically switches to a fallback touch mode, and displays a brand-specific setup banner at the top of the canvas.
:::

---

## 3. Preventing Background Freezing (Huawei / Honor / Transsion OEMs)

During long unattended test runs, aggressive OEM battery savers (Huawei, Honor, Transsion TECNO / Infinix / itel, etc.) may freeze background services after the screen dims or idles, causing:
- Video and taps to keep working while UI hierarchy fetches time out;
- Log streams or capture proxies to drop when locked.

### Recommended Lab Device Checklist
1. **Stay Awake**: Enable **Developer options → Stay awake** (screen will never sleep while charging) and set display timeout to the maximum value.
2. **Exempt from Battery Optimization**: Under **Settings → Battery / App Launch**, set both the app under test and AeroTest helper services to **Manual management** (allow auto-launch, secondary launch, and background activity).
3. **Huawei / Honor**: Enable **Battery → More battery settings → Stay connected when device sleeps**.
4. **Transsion (TECNO / Infinix / itel)**: Whitelist testing services in **Phone Master / Battery Lab** so the OEM hibernation freezer (Hiber) does not suspend the UI service. Avoid manually modifying system-wide cgroups.

---

## 4. Common APK Installation Errors

When single-device or batch APK installation fails, match the error code shown in the 3-Tier Error Card:

| Error Keyword | Meaning | Resolution |
| :--- | :--- | :--- |
| `INSTALL_FAILED_VERSION_DOWNGRADE` | Target APK `versionCode` is lower than the currently installed version | Uninstall the existing newer version first, or enable **Uninstall before install** in batch install options. |
| `INSTALL_FAILED_UPDATE_INCOMPATIBLE` | Same package name signed with a different certificate (e.g., Debug over Release) | Uninstall the existing app first, then install the target APK. |
| `INSTALL_FAILED_INSUFFICIENT_STORAGE` | Insufficient free space on `/data` | Clear app data or uninstall unused test builds via Device Hub batch actions to free at least 2 GB. |
| `INSTALL_FAILED_USER_RESTRICTED` | OEM ROM blocked USB installation or requires manual confirmation | Enable **Install via USB** and tap "Continue installing" on the phone once. |
| `INSTALL_FAILED_NO_MATCHING_ABIS` | APK lacks native libraries for the device's CPU architecture | Check `adb shell getprop ro.product.cpu.abi` and use an APK built for that ABI. |
| `INSTALL_FAILED_TEST_ONLY` | APK was built with `android:testOnly="true"` | AeroTest installs with `-t` automatically; for manual CLI installs, run `adb install -t`. |

---

## 5. Stalled `adbd` & Multiple `adb` Version Conflicts

Having multiple `adb` binaries (e.g., from Android Studio and standalone `platform-tools`) on the same host causes the `adb` server to restart repeatedly, resulting in periodic disconnects across all Android devices.

1. Inspect all `adb` binaries on your `PATH`:
   ```bash
   which -a adb
   adb version
   ```
2. Run `aerotest doctor` to check for version mismatch warnings.
3. Keep a single up-to-date `platform-tools` entry in `PATH`, or rely on AeroTest's managed driver channel.
4. If one specific device remains unresponsive, replug or soft-reboot that device instead of running a global `adb kill-server` that interrupts healthy devices.

---

## 6. Connecting Android Emulators (AVD & Desktop Emulators)

AeroTest natively supports Android emulators exposed over local ADB, making it easy to author and debug YAML cases without a physical handset:

1. Start your Android Studio AVD or desktop emulator so its ADB port is active (e.g., `emulator-5554` or `127.0.0.1:5555`).
2. For TCP-based emulators, connect via ADB first:
   ```bash
   adb connect 127.0.0.1:5555
   adb devices
   ```
3. Once listed as `device`, the emulator appears automatically in **Device Hub (`⌘1`)** with full remote control, UI hierarchy inspection, and AI driving.

::: tip Emulator Encoding Note
Emulators often lack hardware H.264 encoders or show slightly higher frame latency than physical handsets; AeroTest automatically negotiates frame rate and encoding parameters for smooth interaction.
:::
