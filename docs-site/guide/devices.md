# Connect Devices (Android · iOS · HarmonyOS NEXT)

AeroTest automatically discovers connected USB devices across all three mobile platforms — no manual daemon juggling required — unlocking sub-40ms remote control, **persistent screenshot & screen-recording capture with 1-click sharing**, concurrent installs, and an **adaptive multi-device live wall (not capped at 2×2) with 1-to-N semantic sync**.

![Multi-Platform Device Hub](/screenshots/03-device-hub.png)

---

## Android (4.4 – 15+)

1. Open **Settings → Developer Options** and enable **USB Debugging**.
2. Connect the phone via USB and tap **Always allow from this computer**.
3. The device appears automatically in **Device Matrix (`⌘1`)**.

::: tip Xiaomi / HyperOS, vivo & OPPO Touch Permission
If screen streaming works but touch taps do not respond:
- **Xiaomi / HyperOS**: Enable **USB Debugging (Security Settings)** in Developer Options.
- **vivo / iQOO / OPPO / OnePlus**: Enable **Disable Permission Monitoring** / allow simulated clicks.
- Even if restricted, AeroTest automatically falls back to ADB shell touch input and shows a notice banner.
:::

---

## iOS (Physical iPhone & iPad)

AeroTest natively discovers USB-connected iOS devices — compatible with mainstream legacy models through the latest iOS releases — and includes a **1-click managed WebDriverAgent (WDA) launcher** on macOS.

1. Connect your iPhone/iPad via USB and tap **Trust This Computer**.
2. On iOS 16+, enable **Settings → Privacy & Security → Developer Mode**.
3. Click **WDA Setup** on the iOS device card in AeroTest:
   - **Recommended (macOS with Xcode)**: Click **Launch WDA via Local Xcode** to start `WebDriverAgentRunner` automatically.
   - **Custom / Pre-signed WDA**: Point AeroTest to an existing WDA endpoint or copy the generated `xcodebuild` command.

::: info Why doesn't AeroTest list nearby Wi-Fi iPhones by default?
Only physically USB-attached iOS devices are listed by default so nearby macOS Continuity devices never pollute your lab pool. Set `AEROTEST_IOS_INCLUDE_WIFI_PAIRED=true` if you explicitly want Wi-Fi paired devices included.
:::

---

## HarmonyOS NEXT (`hdc`)

1. Enable **Developer Options → USB Debugging** on the HarmonyOS NEXT device.
2. Ensure `hdc` (from Command Line Tools / DevEco Studio) is available in your host `PATH`, then plug in the phone over USB.
3. AeroTest automatically discovers the device and unlocks:
   - Live screen control & touch/key injection
   - `.hap` / `.hsp` package installation & app launching
   - Unified UI hierarchy inspection (`uitest`)
   - ArkWeb WebView CDP inspection, Browser F12 DevTools & AI/MCP H5 automation
   - Transparent remote HDC port tunneling (`aerotest connect <udid> --target harmony_hdc`)
   - Real-time `hilog` logs and interactive `hdc shell`

---

## Quick Troubleshooting

| Symptom | Quick Fix |
| :--- | :--- |
| Device not appearing | Re-plug USB cable, check cable supports data transfer, and confirm trust prompt on phone |
| Black screen on banking/payment page | App set `FLAG_SECURE` — see [Financial App Testing](/guide/financial-security) |
| Older Android 4.4–6.0 won't stream H.264 | AeroTest automatically falls back to JPEG screencap streaming |
