# iOS Devices & WDA Troubleshooting

Connecting physical iPhones and iPads involves Apple's USB stack, Developer Mode, Developer Disk Images (DDI), and WebDriverAgent (WDA) signing. Use this guide to troubleshoot each stage by iOS version.

---

## 1. Device Not Detected or Repeated "Trust This Computer" Prompts

1. **Cable & Port**: Use an original or MFi-certified cable connected directly to a powered port.
2. **Unlock & Trust**: Unlock the device before plugging in, tap **Trust** on the dialog, and enter the passcode.
3. **Reset Trust Cache**: If you previously tapped "Don't Trust", go to **Settings → General → Transfer or Reset iPhone → Reset → Reset Location & Privacy**, then reconnect.
4. **Windows Hosts**: Ensure Apple Devices / iTunes core drivers are installed and the **Apple Mobile Device Service** is running.

::: info Why Nearby Wi-Fi iPhones Are Hidden by Default
To prevent colleagues' personal iPhones discovered via macOS Continuity from accidentally entering a shared device lab, AeroTest only lists physically USB-connected iOS devices by default. To include Wi-Fi paired devices, set:
```bash
export AEROTEST_IOS_INCLUDE_WIFI_PAIRED=true
aerotest up
```
:::

---

## 2. iOS 16+ Developer Mode Not Enabled

Starting with **iOS 16**, Apple requires **Developer Mode** to be turned on before mounting developer services or running WDA:

1. Connect the iPhone/iPad via USB to a host running AeroTest (or Xcode).
2. On the device, open **Settings → Privacy & Security → Developer Mode**.
3. Toggle it on and **restart** the device when prompted.
4. After rebooting and unlocking, tap **Turn On** in the confirmation dialog and enter the passcode.

::: tip Can't See "Developer Mode" in Settings?
The menu only appears after the device has been connected at least once to a development host. Trust the computer, force-close the Settings app, and reopen it.
:::

---

## 3. Legacy iOS (iOS 12 – iOS 16) Developer Disk Image (DDI) Mount Failure

Devices running iOS 16 or earlier require mounting a version-matched **Developer Disk Image (DDI)** before screenshots, debugging, or WDA can start.

- **Error contains `ImageMountFailed` or `DeveloperDiskImage not found`**:
  - Verify the host has the matching DDI for that exact iOS minor version (or update Xcode on macOS).
  - Ensure the device is **unlocked** — iOS rejects DDI mounts while locked.
- **Minor Version Mismatch** (e.g., `iOS 16.6` vs `16.7`):
  - Update Xcode on macOS or run `aerotest doctor` to verify the local DDI cache covers your device's exact iOS version.

---

## 4. iOS 17+ Xcode-Free Channel & macOS 1-Click Managed WDA

Starting with **iOS 17**, Apple moved device debugging to the `CoreDevice` / RSD tunnel protocol. AeroTest natively supports both launch modes:

### Option A: macOS 1-Click Managed WDA Launch (Recommended)
On a macOS host with Xcode installed:
1. Open **Device Hub (`⌘1`)** and click **WDA Config** on the iOS device card.
2. Click **"Launch Managed WDA with Local Xcode"** (`POST /api/v1/devices/{serial}/ios/wda/launch`).
3. On the first launch, Xcode builds and signs WDA automatically. Once the card turns Ready, 60fps remote control and UI tree inspection work immediately.

### Option B: iOS 17+ Xcode-Free Launch & Custom WDA Endpoint
- For devices that already have a signed WDA installed (including Linux hosts or remote Mac nodes), AeroTest launches WDA directly over the **iOS 17+ RSD tunnel channel** without needing Xcode open every time.
- If your team runs a dedicated remote Mac WDA node, specify its custom WDA URL in the device's **Advanced WDA Settings**.

::: warning "WebDriverAgent is running" on Screen ≠ Automation Ready
The on-screen banner only means the WDA process started. Confirm true readiness by checking that the device card is online and both live video and UI hierarchy load cleanly. If it fails to connect, check for local port conflicts or host firewall rules.
:::

---

## 5. Certificate Trust & 7-Day Free Apple ID Signing Expiry

| Symptom | Cause | Resolution |
| :--- | :--- | :--- |
| WDA crashes immediately after install with "Untrusted Developer" | Provisioning profile is not yet trusted on the device | Go to **Settings → General → VPN & Device Management**, select the developer profile, and tap **Trust**. |
| WDA worked fine, then stopped launching after 7 days | Free personal Apple ID signatures expire every **7 days** | Re-trigger a 1-click managed WDA launch to re-sign. For teams and unattended labs, use a **paid Apple Developer account (1-year validity)** or enterprise signing. |
| Error states device UDID is not in provisioning profile | New device UDID is missing from the profile | Register the UDID in Apple Developer Portal and regenerate the profile, or enable **Automatically manage signing** in Xcode and relaunch. |
| Free account error "Maximum number of apps (3) reached" | Free Apple IDs allow at most 3 self-signed apps per device | Uninstall unused dev builds so only WDA and the app under test remain. |

---

## 6. Lock Screen & Touch Coordinate Offset

- **Unresponsive controls when locked**: iOS restricts UI queries and input injection on the lock screen. For dedicated lab devices, set **Settings → Display & Brightness → Auto-Lock** to **Never**.
- **Touch coordinates are offset from the rendered screen**:
  1. Check **Settings → Display & Brightness → Display Zoom** and switch from "Larger Text / Zoomed" back to **Default (Standard)**.
  2. Disable **Accessibility → Zoom** or floating AssistiveTouch overlays that shift or intercept edge coordinates.
  3. If a rapid portrait/landscape rotation briefly desynchronizes coordinates, click **Refresh Session** on the canvas toolbar to recalibrate logical points (`pt`) and pixel scale.
